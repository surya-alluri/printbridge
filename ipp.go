package main

// Minimal IPP (Internet Printing Protocol) client, stdlib only.
// Speaks IPP 1.1, which every AirPrint / IPP Everywhere printer accepts.

import (
	"bytes"
	"crypto/tls"
	"encoding/binary"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"sync/atomic"
	"time"
)

// IPP operation codes
const (
	opPrintJob             = 0x0002
	opValidateJob          = 0x0004
	opCancelJob            = 0x0008
	opGetJobAttributes     = 0x0009
	opGetJobs              = 0x000A
	opGetPrinterAttributes = 0x000B
	opIdentifyPrinter      = 0x003C
)

// IPP value tags
const (
	tagInteger       = 0x21
	tagBoolean       = 0x22
	tagEnum          = 0x23
	tagResolution    = 0x32
	tagRange         = 0x33
	tagCollection    = 0x34
	tagEndCollection = 0x37
	tagText          = 0x41
	tagName          = 0x42
	tagKeyword       = 0x44
	tagURI           = 0x45
	tagCharset       = 0x47
	tagLanguage      = 0x48
	tagMime          = 0x49
	tagMemberName    = 0x4A
)

type ippValue struct {
	Str        string
	Int        int32
	Bool       bool
	Range      [2]int32
	Res        [3]int32 // x, y, units (3 = dpi)
	Collection []ippAttr
}

type ippAttr struct {
	Name   string
	Tag    byte
	Values []ippValue
}

func strAttr(name string, tag byte, vals ...string) ippAttr {
	a := ippAttr{Name: name, Tag: tag}
	for _, v := range vals {
		a.Values = append(a.Values, ippValue{Str: v})
	}
	return a
}
func intAttr(name string, tag byte, vals ...int32) ippAttr {
	a := ippAttr{Name: name, Tag: tag}
	for _, v := range vals {
		a.Values = append(a.Values, ippValue{Int: v})
	}
	return a
}
func boolAttr(name string, v bool) ippAttr {
	return ippAttr{Name: name, Tag: tagBoolean, Values: []ippValue{{Bool: v}}}
}

var requestSeq atomic.Int32

func encodeValue(buf *bytes.Buffer, tag byte, v ippValue) {
	switch tag {
	case tagInteger, tagEnum:
		binary.Write(buf, binary.BigEndian, int16(4))
		binary.Write(buf, binary.BigEndian, v.Int)
	case tagBoolean:
		binary.Write(buf, binary.BigEndian, int16(1))
		if v.Bool {
			buf.WriteByte(1)
		} else {
			buf.WriteByte(0)
		}
	case tagRange:
		binary.Write(buf, binary.BigEndian, int16(8))
		binary.Write(buf, binary.BigEndian, v.Range[0])
		binary.Write(buf, binary.BigEndian, v.Range[1])
	case tagResolution:
		binary.Write(buf, binary.BigEndian, int16(9))
		binary.Write(buf, binary.BigEndian, v.Res[0])
		binary.Write(buf, binary.BigEndian, v.Res[1])
		buf.WriteByte(byte(v.Res[2]))
	case tagCollection:
		binary.Write(buf, binary.BigEndian, int16(0)) // empty value
		for _, m := range v.Collection {
			// memberAttrName
			buf.WriteByte(tagMemberName)
			binary.Write(buf, binary.BigEndian, int16(0)) // empty name
			binary.Write(buf, binary.BigEndian, int16(len(m.Name)))
			buf.WriteString(m.Name)
			for i, mv := range m.Values {
				buf.WriteByte(m.Tag)
				binary.Write(buf, binary.BigEndian, int16(0)) // empty name
				encodeValue(buf, m.Tag, mv)
				_ = i
			}
		}
		buf.WriteByte(tagEndCollection)
		binary.Write(buf, binary.BigEndian, int16(0))
		binary.Write(buf, binary.BigEndian, int16(0))
	default: // string-like
		binary.Write(buf, binary.BigEndian, int16(len(v.Str)))
		buf.WriteString(v.Str)
	}
}

func encodeAttr(buf *bytes.Buffer, a ippAttr) {
	for i, v := range a.Values {
		buf.WriteByte(a.Tag)
		if i == 0 {
			binary.Write(buf, binary.BigEndian, int16(len(a.Name)))
			buf.WriteString(a.Name)
		} else {
			binary.Write(buf, binary.BigEndian, int16(0)) // additional value
		}
		encodeValue(buf, a.Tag, v)
	}
}

// ippResponse is a decoded IPP response: groups of attributes.
type ippResponse struct {
	Status int
	Groups []map[string]ippAttr // in wire order; job groups repeat
}

func (r *ippResponse) first(name string) (ippAttr, bool) {
	for _, g := range r.Groups {
		if a, ok := g[name]; ok {
			return a, true
		}
	}
	return ippAttr{}, false
}
func (r *ippResponse) strings(name string) []string {
	a, ok := r.first(name)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(a.Values))
	for _, v := range a.Values {
		out = append(out, v.Str)
	}
	return out
}
func (r *ippResponse) str(name string) string {
	s := r.strings(name)
	if len(s) > 0 {
		return s[0]
	}
	return ""
}
func (r *ippResponse) ints(name string) []int32 {
	a, ok := r.first(name)
	if !ok {
		return nil
	}
	out := make([]int32, 0, len(a.Values))
	for _, v := range a.Values {
		out = append(out, v.Int)
	}
	return out
}
func (r *ippResponse) integer(name string) int32 {
	v := r.ints(name)
	if len(v) > 0 {
		return v[0]
	}
	return 0
}
func (r *ippResponse) boolean(name string) bool {
	a, ok := r.first(name)
	return ok && len(a.Values) > 0 && a.Values[0].Bool
}

func decodeIPP(data []byte) (*ippResponse, error) {
	if len(data) < 8 {
		return nil, fmt.Errorf("short IPP response (%d bytes)", len(data))
	}
	resp := &ippResponse{Status: int(binary.BigEndian.Uint16(data[2:4]))}
	pos := 8
	var group map[string]ippAttr
	var lastName string
	for pos < len(data) {
		tag := data[pos]
		pos++
		if tag == 0x03 { // end of attributes
			break
		}
		if tag < 0x10 { // delimiter: new group
			group = map[string]ippAttr{}
			resp.Groups = append(resp.Groups, group)
			lastName = ""
			continue
		}
		if group == nil {
			group = map[string]ippAttr{}
			resp.Groups = append(resp.Groups, group)
		}
		if pos+2 > len(data) {
			return nil, fmt.Errorf("truncated IPP attribute")
		}
		nameLen := int(binary.BigEndian.Uint16(data[pos : pos+2]))
		pos += 2
		if pos+nameLen+2 > len(data) {
			return nil, fmt.Errorf("truncated IPP attribute name")
		}
		name := string(data[pos : pos+nameLen])
		pos += nameLen
		valLen := int(binary.BigEndian.Uint16(data[pos : pos+2]))
		pos += 2
		if pos+valLen > len(data) {
			return nil, fmt.Errorf("truncated IPP attribute value")
		}
		raw := data[pos : pos+valLen]
		pos += valLen
		if name == "" {
			name = lastName
		} else {
			lastName = name
		}
		v := decodeValue(tag, raw)
		// Collections span following member attributes; consume them.
		if tag == tagCollection {
			coll, npos, err := decodeCollection(data, pos)
			if err != nil {
				return nil, err
			}
			v.Collection = coll
			pos = npos
		}
		a := group[name]
		a.Name = name
		a.Tag = tag
		a.Values = append(a.Values, v)
		group[name] = a
	}
	return resp, nil
}

func decodeCollection(data []byte, pos int) ([]ippAttr, int, error) {
	var members []ippAttr
	var cur *ippAttr
	for pos < len(data) {
		tag := data[pos]
		pos++
		if tag == tagEndCollection {
			if pos+4 > len(data) {
				return nil, pos, fmt.Errorf("truncated collection end")
			}
			pos += 4 // empty name + empty value
			break
		}
		if pos+2 > len(data) {
			return nil, pos, fmt.Errorf("truncated collection member")
		}
		nameLen := int(binary.BigEndian.Uint16(data[pos : pos+2]))
		pos += 2 + nameLen
		if pos+2 > len(data) {
			return nil, pos, fmt.Errorf("truncated collection member value")
		}
		valLen := int(binary.BigEndian.Uint16(data[pos : pos+2]))
		pos += 2
		if pos+valLen > len(data) {
			return nil, pos, fmt.Errorf("truncated collection member data")
		}
		raw := data[pos : pos+valLen]
		pos += valLen
		if tag == tagMemberName {
			members = append(members, ippAttr{Name: string(raw)})
			cur = &members[len(members)-1]
			continue
		}
		if cur == nil {
			continue
		}
		cur.Tag = tag
		cur.Values = append(cur.Values, decodeValue(tag, raw))
	}
	return members, pos, nil
}

func decodeValue(tag byte, raw []byte) ippValue {
	switch tag {
	case tagInteger, tagEnum:
		if len(raw) == 4 {
			return ippValue{Int: int32(binary.BigEndian.Uint32(raw))}
		}
	case tagBoolean:
		return ippValue{Bool: len(raw) > 0 && raw[0] != 0}
	case tagRange:
		if len(raw) == 8 {
			return ippValue{Range: [2]int32{int32(binary.BigEndian.Uint32(raw[0:4])), int32(binary.BigEndian.Uint32(raw[4:8]))}}
		}
	case tagResolution:
		if len(raw) == 9 {
			return ippValue{Res: [3]int32{int32(binary.BigEndian.Uint32(raw[0:4])), int32(binary.BigEndian.Uint32(raw[4:8])), int32(raw[8])}}
		}
	default:
		return ippValue{Str: string(raw)}
	}
	return ippValue{}
}

// ippClient talks to one printer. LAN printers use self-signed certs for
// IPPS, so verification is skipped for the local network only; the UI
// surfaces this honestly. Nothing ever leaves the LAN.
var ippHTTPClient = &http.Client{
	Timeout: 120 * time.Second,
	Transport: &http.Transport{
		TLSClientConfig:     &tls.Config{InsecureSkipVerify: true}, // LAN printer, self-signed
		DisableKeepAlives:   true,                                  // some Canon firmware mishandles keep-alive
		TLSHandshakeTimeout: 10 * time.Second,
	},
}

type ippTarget struct {
	HTTPURL    string // http://host:631/ipp/print
	PrinterURI string // ipp://host:631/ipp/print
}

func (t ippTarget) do(op int, opAttrs, jobAttrs []ippAttr, doc io.Reader, docLen int64) (*ippResponse, error) {
	var head bytes.Buffer
	head.Write([]byte{1, 1}) // IPP 1.1
	binary.Write(&head, binary.BigEndian, int16(op))
	binary.Write(&head, binary.BigEndian, requestSeq.Add(1))
	head.WriteByte(0x01) // operation group
	base := []ippAttr{
		strAttr("attributes-charset", tagCharset, "utf-8"),
		strAttr("attributes-natural-language", tagLanguage, "en"),
		strAttr("printer-uri", tagURI, t.PrinterURI),
		strAttr("requesting-user-name", tagName, "PrintBridge"),
	}
	for _, a := range append(base, opAttrs...) {
		encodeAttr(&head, a)
	}
	if len(jobAttrs) > 0 {
		head.WriteByte(0x02) // job group
		for _, a := range jobAttrs {
			encodeAttr(&head, a)
		}
	}
	head.WriteByte(0x03) // end

	var body io.Reader = &head
	total := int64(head.Len())
	if doc != nil {
		body = io.MultiReader(&head, doc)
		if docLen >= 0 {
			total += docLen
		} else {
			total = -1
		}
	}
	req, err := http.NewRequest(http.MethodPost, t.HTTPURL, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/ipp")
	if total >= 0 {
		req.ContentLength = total
	}
	httpResp, err := ippHTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer httpResp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(httpResp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	if httpResp.StatusCode != 200 {
		return nil, fmt.Errorf("printer returned HTTP %d", httpResp.StatusCode)
	}
	resp, err := decodeIPP(data)
	if err != nil {
		return nil, err
	}
	if resp.Status >= 0x0400 {
		return resp, &ippError{Status: resp.Status, Message: resp.str("status-message")}
	}
	return resp, nil
}

type ippError struct {
	Status  int
	Message string
}

func (e *ippError) Error() string {
	if e.Message != "" {
		return fmt.Sprintf("printer error 0x%04x: %s", e.Status, e.Message)
	}
	return fmt.Sprintf("printer error 0x%04x (%s)", e.Status, ippStatusText(e.Status))
}

func ippStatusText(s int) string {
	switch s {
	case 0x0400:
		return "bad request"
	case 0x0401:
		return "not allowed"
	case 0x0402:
		return "not authenticated"
	case 0x0404:
		return "printer not found"
	case 0x040A:
		return "document format not supported"
	case 0x040B:
		return "some settings not supported"
	case 0x0500:
		return "printer internal error"
	case 0x0503:
		return "printer busy"
	case 0x0505:
		return "printer busy, try again"
	case 0x0507:
		return "printer is not accepting jobs"
	default:
		return "unknown printer error"
	}
}

// Capabilities parsed from Get-Printer-Attributes.
type Capabilities struct {
	Formats         []string `json:"formats"`
	Media           []string `json:"media"`
	MediaReady      []string `json:"mediaReady"`
	Sides           []string `json:"sides"`
	ColorModes      []string `json:"colorModes"`
	Qualities       []int32  `json:"qualities"`
	NumberUp        []int32  `json:"numberUp"`
	Orientations    []int32  `json:"orientations"`
	Scaling         []string `json:"scaling"`
	ContentOptimize []string `json:"contentOptimize"`
	CopiesMax       int32    `json:"copiesMax"`
	PageRanges      bool     `json:"pageRanges"`
	JobAttrs        []string `json:"-"`
	Operations      []int32  `json:"-"`
	Resolutions     []string `json:"resolutions"`
}

func (c *Capabilities) supportsFormat(f string) bool {
	for _, x := range c.Formats {
		if strings.EqualFold(x, f) {
			return true
		}
	}
	return false
}
func (c *Capabilities) jobAttr(name string) bool {
	if len(c.JobAttrs) == 0 {
		return true // printer didn't say; fidelity=false protects us
	}
	for _, x := range c.JobAttrs {
		if x == name {
			return true
		}
	}
	return false
}

type PrinterStatus struct {
	State        string       `json:"state"` // idle, printing, stopped, unknown
	Reasons      []string     `json:"reasons"`
	Accepting    bool         `json:"accepting"`
	QueuedJobs   int32        `json:"queuedJobs"`
	Ink          []InkLevel   `json:"ink"`
	Capabilities Capabilities `json:"capabilities"`
	MakeModel    string       `json:"makeModel"`
	AdminURL     string       `json:"adminUrl,omitempty"`
}

type InkLevel struct {
	Name    string `json:"name"`
	Color   string `json:"color"`
	Percent int32  `json:"percent"` // -1 = printer does not report a number
	Low     bool   `json:"low"`
}

func (t ippTarget) getPrinterAttributes() (*PrinterStatus, error) {
	resp, err := t.do(opGetPrinterAttributes, []ippAttr{
		strAttr("requested-attributes", tagKeyword, "all"),
	}, nil, nil, 0)
	if err != nil {
		// Some Canon firmware chokes on "all"; retry with a short list.
		resp, err = t.do(opGetPrinterAttributes, []ippAttr{
			strAttr("requested-attributes", tagKeyword,
				"printer-state", "printer-state-reasons", "printer-is-accepting-jobs",
				"queued-job-count", "document-format-supported", "media-supported",
				"media-ready", "sides-supported", "print-color-mode-supported",
				"print-quality-supported", "copies-supported", "page-ranges-supported",
				"number-up-supported", "orientation-requested-supported",
				"print-scaling-supported", "printer-make-and-model", "marker-names",
				"marker-colors", "marker-levels", "marker-low-levels",
				"job-creation-attributes-supported", "operations-supported",
				"printer-resolution-supported", "print-content-optimize-supported"),
		}, nil, nil, 0)
		if err != nil {
			return nil, err
		}
	}
	st := &PrinterStatus{Accepting: true}
	switch resp.integer("printer-state") {
	case 3:
		st.State = "idle"
	case 4:
		st.State = "printing"
	case 5:
		st.State = "stopped"
	default:
		st.State = "unknown"
	}
	st.Reasons = resp.strings("printer-state-reasons")
	if a, ok := resp.first("printer-is-accepting-jobs"); ok && len(a.Values) > 0 {
		st.Accepting = a.Values[0].Bool
	}
	st.QueuedJobs = resp.integer("queued-job-count")
	st.MakeModel = resp.str("printer-make-and-model")
	st.AdminURL = resp.str("printer-more-info")
	c := &st.Capabilities
	c.Formats = resp.strings("document-format-supported")
	c.Media = resp.strings("media-supported")
	c.MediaReady = resp.strings("media-ready")
	c.Sides = resp.strings("sides-supported")
	c.ColorModes = resp.strings("print-color-mode-supported")
	c.Qualities = resp.ints("print-quality-supported")
	c.NumberUp = resp.ints("number-up-supported")
	c.Orientations = resp.ints("orientation-requested-supported")
	c.Scaling = resp.strings("print-scaling-supported")
	c.ContentOptimize = resp.strings("print-content-optimize-supported")
	c.JobAttrs = resp.strings("job-creation-attributes-supported")
	c.Operations = resp.ints("operations-supported")
	c.PageRanges = resp.boolean("page-ranges-supported")
	if a, ok := resp.first("copies-supported"); ok && len(a.Values) > 0 {
		c.CopiesMax = a.Values[0].Range[1]
	}
	if a, ok := resp.first("printer-resolution-supported"); ok {
		for _, v := range a.Values {
			c.Resolutions = append(c.Resolutions, fmt.Sprintf("%dx%d", v.Res[0], v.Res[1]))
		}
	}
	names := resp.strings("marker-names")
	colors := resp.strings("marker-colors")
	levels := resp.ints("marker-levels")
	lows := resp.ints("marker-low-levels")
	for i, n := range names {
		ink := InkLevel{Name: n, Percent: -1}
		if i < len(colors) {
			ink.Color = colors[i]
		}
		if i < len(levels) {
			ink.Percent = levels[i]
			if ink.Percent < 0 {
				ink.Percent = -1
				ink.Low = levels[i] == -3
			} else if i < len(lows) && ink.Percent <= lows[i] {
				ink.Low = true
			}
		}
		st.Ink = append(st.Ink, ink)
	}
	sort.Strings(c.Media)
	return st, nil
}
