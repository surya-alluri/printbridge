package main

// Minimal mDNS / DNS-SD browser (stdlib only) for printer discovery.
// Queries _ipp._tcp and _ipps._tcp on the local network. mDNS does not
// cross routers, so manual-IP entry always exists beside this.

import (
	"encoding/binary"
	"fmt"
	"net"
	"sort"
	"strings"
	"time"
)

type discoveredPrinter struct {
	Name     string            `json:"name"`
	Host     string            `json:"host"`
	IP       string            `json:"ip"`
	Port     int               `json:"port"`
	TLS      bool              `json:"tls"`
	Resource string            `json:"resource"`
	Model    string            `json:"model"`
	LPDOnly  bool              `json:"lpdOnly,omitempty"` // no IPP/AirPrint; needs a CUPS driver queue
	TXT      map[string]string `json:"-"`
}

func dnsName(buf []byte, name string) []byte {
	for _, label := range strings.Split(strings.TrimSuffix(name, "."), ".") {
		buf = append(buf, byte(len(label)))
		buf = append(buf, label...)
	}
	return append(buf, 0)
}

func buildMDNSQuery(services []string) []byte {
	buf := make([]byte, 12) // id 0, flags 0
	binary.BigEndian.PutUint16(buf[4:6], uint16(len(services)))
	for _, s := range services {
		buf = dnsName(buf, s)
		var q [4]byte
		binary.BigEndian.PutUint16(q[0:2], 12)     // PTR
		binary.BigEndian.PutUint16(q[2:4], 0x8001) // IN + unicast-response (QU) bit
		buf = append(buf, q[:]...)
	}
	return buf
}

// readDNSName reads a possibly-compressed name at pos; returns name and
// the position after the name in the original stream.
func readDNSName(data []byte, pos int) (string, int, error) {
	var labels []string
	next := -1
	hops := 0
	for {
		if pos >= len(data) {
			return "", 0, fmt.Errorf("name overruns packet")
		}
		l := int(data[pos])
		if l == 0 {
			pos++
			break
		}
		if l&0xC0 == 0xC0 {
			if pos+2 > len(data) {
				return "", 0, fmt.Errorf("truncated compression pointer")
			}
			ptr := int(binary.BigEndian.Uint16(data[pos:pos+2]) & 0x3FFF)
			if next < 0 {
				next = pos + 2
			}
			pos = ptr
			hops++
			if hops > 16 {
				return "", 0, fmt.Errorf("compression loop")
			}
			continue
		}
		pos++
		if pos+l > len(data) {
			return "", 0, fmt.Errorf("label overruns packet")
		}
		labels = append(labels, string(data[pos:pos+l]))
		pos += l
	}
	if next < 0 {
		next = pos
	}
	return strings.Join(labels, "."), next, nil
}

type dnsRecord struct {
	Name string
	Type uint16
	Data []byte
	// parsed helpers
	Target string
	Port   int
	TXT    map[string]string
	IP     string
}

func parseDNSPacket(data []byte) ([]dnsRecord, error) {
	if len(data) < 12 {
		return nil, fmt.Errorf("short DNS packet")
	}
	qd := int(binary.BigEndian.Uint16(data[4:6]))
	an := int(binary.BigEndian.Uint16(data[6:8]))
	ns := int(binary.BigEndian.Uint16(data[8:10]))
	ar := int(binary.BigEndian.Uint16(data[10:12]))
	pos := 12
	for i := 0; i < qd; i++ {
		_, npos, err := readDNSName(data, pos)
		if err != nil {
			return nil, err
		}
		pos = npos + 4
		if pos > len(data) {
			return nil, fmt.Errorf("truncated question")
		}
	}
	var records []dnsRecord
	for i := 0; i < an+ns+ar; i++ {
		name, npos, err := readDNSName(data, pos)
		if err != nil {
			return records, nil // keep what we have; mDNS packets are best-effort
		}
		pos = npos
		if pos+10 > len(data) {
			break
		}
		rtype := binary.BigEndian.Uint16(data[pos : pos+2])
		rdlen := int(binary.BigEndian.Uint16(data[pos+8 : pos+10]))
		pos += 10
		if pos+rdlen > len(data) {
			break
		}
		rdata := data[pos : pos+rdlen]
		rec := dnsRecord{Name: name, Type: rtype, Data: rdata}
		switch rtype {
		case 12: // PTR
			if t, _, err := readDNSName(data, pos); err == nil {
				rec.Target = t
			}
		case 33: // SRV
			if rdlen >= 7 {
				rec.Port = int(binary.BigEndian.Uint16(rdata[4:6]))
				if t, _, err := readDNSName(data, pos+6); err == nil {
					rec.Target = t
				}
			}
		case 16: // TXT
			rec.TXT = map[string]string{}
			p := 0
			for p < len(rdata) {
				l := int(rdata[p])
				p++
				if p+l > len(rdata) {
					break
				}
				kv := string(rdata[p : p+l])
				p += l
				if k, v, ok := strings.Cut(kv, "="); ok {
					rec.TXT[strings.ToLower(k)] = v
				} else if kv != "" {
					rec.TXT[strings.ToLower(kv)] = ""
				}
			}
		case 1: // A
			if rdlen == 4 {
				rec.IP = net.IP(rdata).String()
			}
		case 28: // AAAA
			if rdlen == 16 {
				rec.IP = net.IP(rdata).String()
			}
		}
		records = append(records, rec)
		pos += rdlen
	}
	return records, nil
}

// discoverPrinters browses mDNS for about `wait` and returns printers found.
func discoverPrinters(wait time.Duration) []discoveredPrinter {
	services := []string{"_ipp._tcp.local", "_ipps._tcp.local", "_printer._tcp.local"}
	query := buildMDNSQuery(services)
	var all []dnsRecord

	// IPv4 multicast
	if conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4zero, Port: 0}); err == nil {
		dst := &net.UDPAddr{IP: net.ParseIP("224.0.0.251"), Port: 5353}
		conn.WriteToUDP(query, dst)
		// second query halfway helps sleepy printers
		go func() {
			time.Sleep(wait / 2)
			conn.WriteToUDP(query, dst)
		}()
		deadline := time.Now().Add(wait)
		buf := make([]byte, 65536)
		for time.Now().Before(deadline) {
			conn.SetReadDeadline(deadline)
			n, _, err := conn.ReadFromUDP(buf)
			if err != nil {
				break
			}
			if recs, err := parseDNSPacket(buf[:n]); err == nil {
				all = append(all, recs...)
			}
		}
		conn.Close()
	}
	return assemblePrinters(all)
}

func assemblePrinters(records []dnsRecord) []discoveredPrinter {
	srv := map[string]dnsRecord{} // instance name -> SRV
	txt := map[string]map[string]string{}
	addrs := map[string]string{} // host -> IP (prefer IPv4)
	instances := map[string]bool{}
	for _, r := range records {
		switch r.Type {
		case 12:
			if strings.Contains(r.Name, "_ipp._tcp") || strings.Contains(r.Name, "_ipps._tcp") || strings.Contains(r.Name, "_printer._tcp") {
				if r.Target != "" {
					instances[r.Target] = true
				}
			}
		case 33:
			srv[r.Name] = r
			instances[r.Name] = true
		case 16:
			txt[r.Name] = r.TXT
		case 1:
			addrs[r.Name] = r.IP
		case 28:
			if _, ok := addrs[r.Name]; !ok {
				addrs[r.Name] = r.IP
			}
		}
	}
	// Hosts that speak IPP: their LPD advertisement is the same printer.
	ippHosts := map[string]bool{}
	for inst := range instances {
		if strings.Contains(inst, "._ipp._tcp") || strings.Contains(inst, "._ipps._tcp") {
			if s, ok := srv[inst]; ok {
				ippHosts[s.Target] = true
			}
		}
	}
	seen := map[string]bool{}
	var out []discoveredPrinter
	// IPP instances first so an LPD advertisement of the same printer
	// is recognised as a duplicate, never the other way round.
	var instList []string
	for inst := range instances {
		instList = append(instList, inst)
	}
	sort.Slice(instList, func(i, j int) bool {
		return strings.Contains(instList[j], "._printer._tcp") && !strings.Contains(instList[i], "._printer._tcp")
	})
	for _, inst := range instList {
		s, ok := srv[inst]
		if !ok || s.Target == "" {
			continue
		}
		t := txt[inst]
		rp := "ipp/print"
		if t != nil && t["rp"] != "" {
			rp = strings.TrimPrefix(t["rp"], "/")
		}
		ip := addrs[s.Target]
		key := ip + "|" + s.Target + "|" + rp
		if seen[key] {
			continue
		}
		seen[key] = true
		lpdOnly := strings.Contains(inst, "._printer._tcp")
		if lpdOnly && ippHosts[s.Target] {
			continue // same printer already found over IPP
		}
		name := inst
		for _, suf := range []string{"._ipp._tcp.local", "._ipps._tcp.local", "._printer._tcp.local", "._ipp._tcp", "._ipps._tcp", "._printer._tcp"} {
			name = strings.TrimSuffix(name, suf)
		}
		model := ""
		if t != nil {
			model = t["ty"]
			if model == "" {
				model = t["product"]
			}
		}
		port := s.Port
		if port == 0 && !lpdOnly {
			port = 631
		}
		model = strings.Trim(model, "()")
		out = append(out, discoveredPrinter{
			Name:     name,
			Host:     strings.TrimSuffix(s.Target, "."),
			IP:       ip,
			Port:     port,
			TLS:      strings.Contains(inst, "_ipps._tcp"),
			Resource: rp,
			Model:    model,
			LPDOnly:  lpdOnly,
			TXT:      t,
		})
	}
	return out
}
