package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestIPPEncodeDecodeRoundTrip(t *testing.T) {
	var buf bytes.Buffer
	buf.Write([]byte{1, 1, 0, 2, 0, 0, 0, 7}) // version, op, request id
	buf.WriteByte(0x01)
	encodeAttr(&buf, strAttr("attributes-charset", tagCharset, "utf-8"))
	encodeAttr(&buf, strAttr("printer-uri", tagURI, "ipp://192.168.1.50/ipp/print"))
	buf.WriteByte(0x02)
	encodeAttr(&buf, intAttr("copies", tagInteger, 3))
	encodeAttr(&buf, strAttr("sides", tagKeyword, "two-sided-long-edge"))
	encodeAttr(&buf, ippAttr{Name: "page-ranges", Tag: tagRange,
		Values: []ippValue{{Range: [2]int32{1, 3}}, {Range: [2]int32{5, 5}}}})
	buf.WriteByte(0x03)

	resp, err := decodeIPP(buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if resp.str("printer-uri") != "ipp://192.168.1.50/ipp/print" {
		t.Errorf("printer-uri = %q", resp.str("printer-uri"))
	}
	if resp.integer("copies") != 3 {
		t.Errorf("copies = %d", resp.integer("copies"))
	}
	a, ok := resp.first("page-ranges")
	if !ok || len(a.Values) != 2 || a.Values[0].Range != [2]int32{1, 3} {
		t.Errorf("page-ranges = %+v", a)
	}
}

func TestParsePageRange(t *testing.T) {
	got := parsePageRange("1-3,5, 8-7", 0)
	want := []int{1, 2, 3, 5, 7, 8}
	if len(got) != len(want) {
		t.Fatalf("got %v want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v want %v", got, want)
		}
	}
	if parsePageRange("", 10) != nil {
		t.Error("empty range should be nil (all pages)")
	}
}

func TestTextPDFValid(t *testing.T) {
	pdf := textToPDF("Hello PrintBridge\nSecond line (with parens) and \\ slash", "t")
	if !bytes.HasPrefix(pdf, []byte("%PDF-1.4")) {
		t.Error("missing PDF header")
	}
	if !bytes.Contains(pdf, []byte("%%EOF")) {
		t.Error("missing EOF")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "t.pdf")
	os.WriteFile(path, pdf, 0o600)
	if n := pdfPageCount(path); n != 1 {
		t.Errorf("page count = %d, want 1", n)
	}
}

func TestURFHeader(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 100, 50))
	for y := 0; y < 50; y++ {
		for x := 0; x < 100; x++ {
			img.Set(x, y, color.RGBA{255, 106, 0, 255})
		}
	}
	page := &pageImage{Img: img, DPI: 300}
	var buf bytes.Buffer
	if err := encodeURF(&buf, []*pageImage{page}, "two-sided-long-edge", 4); err != nil {
		t.Fatal(err)
	}
	data := buf.Bytes()
	if string(data[:8]) != "UNIRAST\x00" {
		t.Errorf("bad URF magic %q", data[:8])
	}
	hdr := data[12:44]
	if hdr[0] != 24 || hdr[1] != 1 || hdr[2] != 3 || hdr[3] != 4 {
		t.Errorf("URF header bytes = %v", hdr[:4])
	}
	if binary.BigEndian.Uint32(hdr[12:16]) != 100 || binary.BigEndian.Uint32(hdr[16:20]) != 50 {
		t.Error("URF dimensions wrong")
	}
	if binary.BigEndian.Uint32(hdr[20:24]) != 300 {
		t.Error("URF dpi wrong")
	}
}

func TestPWGHeader(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 64, 64))
	page := &pageImage{Img: img, DPI: 300, Mono: true}
	var buf bytes.Buffer
	if err := encodePWG(&buf, []*pageImage{page}, "one-sided", 4, "iso_a4_210x297mm"); err != nil {
		t.Fatal(err)
	}
	data := buf.Bytes()
	if string(data[:4]) != "RaS2" {
		t.Errorf("bad PWG magic %q", data[:4])
	}
	hdr := data[4 : 4+1796]
	if !strings.HasPrefix(string(hdr[0:64]), "PwgRaster") {
		t.Error("missing PwgRaster media class")
	}
	if binary.BigEndian.Uint32(hdr[372:376]) != 64 {
		t.Error("PWG width wrong")
	}
	if binary.BigEndian.Uint32(hdr[400:404]) != 18 {
		t.Error("PWG mono colour space should be sGray (18)")
	}
}

func TestMDNSParse(t *testing.T) {
	// Build a response packet: PTR _ipp._tcp.local -> Canon._ipp._tcp.local
	// plus SRV and TXT and A records using compression where easy (full
	// names are also valid).
	var pkt bytes.Buffer
	pkt.Write([]byte{0, 0, 0x84, 0, 0, 0, 0, 4, 0, 0, 0, 0}) // flags, an=4
	writeRR := func(name string, rtype uint16, rdata []byte) {
		pkt.Write(dnsName(nil, name))
		binary.Write(&pkt, binary.BigEndian, rtype)
		binary.Write(&pkt, binary.BigEndian, uint16(1))
		binary.Write(&pkt, binary.BigEndian, uint32(120))
		binary.Write(&pkt, binary.BigEndian, uint16(len(rdata)))
		pkt.Write(rdata)
	}
	writeRR("_ipp._tcp.local", 12, dnsName(nil, "Canon G3000._ipp._tcp.local"))
	srv := new(bytes.Buffer)
	binary.Write(srv, binary.BigEndian, uint16(0))
	binary.Write(srv, binary.BigEndian, uint16(0))
	binary.Write(srv, binary.BigEndian, uint16(631))
	srv.Write(dnsName(nil, "canon.local"))
	writeRR("Canon G3000._ipp._tcp.local", 33, srv.Bytes())
	txt := []byte{}
	for _, kv := range []string{"rp=ipp/print", "ty=Canon G3000 series", "pdl=application/pdf,image/urf"} {
		txt = append(txt, byte(len(kv)))
		txt = append(txt, kv...)
	}
	writeRR("Canon G3000._ipp._tcp.local", 16, txt)
	writeRR("canon.local", 1, []byte{192, 168, 1, 50})

	records, err := parseDNSPacket(pkt.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	printers := assemblePrinters(records)
	if len(printers) != 1 {
		t.Fatalf("found %d printers, want 1: %+v", len(printers), printers)
	}
	p := printers[0]
	if p.IP != "192.168.1.50" || p.Port != 631 || p.Resource != "ipp/print" || p.Model != "Canon G3000 series" {
		t.Errorf("printer = %+v", p)
	}
}

// fakeIPPPrinter is an httptest server speaking enough IPP for tests.
func fakeIPPPrinter(t *testing.T, formats []string, captured *[]byte, capturedFormat *string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if len(body) < 8 {
			w.WriteHeader(400)
			return
		}
		op := binary.BigEndian.Uint16(body[2:4])
		var resp bytes.Buffer
		resp.Write([]byte{1, 1, 0, 0}) // version, status success
		resp.Write(body[4:8])          // request id
		resp.WriteByte(0x01)
		encodeAttr(&resp, strAttr("attributes-charset", tagCharset, "utf-8"))
		encodeAttr(&resp, strAttr("attributes-natural-language", tagLanguage, "en"))
		switch op {
		case opGetPrinterAttributes:
			resp.WriteByte(0x04)
			encodeAttr(&resp, intAttr("printer-state", tagEnum, 3))
			encodeAttr(&resp, boolAttr("printer-is-accepting-jobs", true))
			encodeAttr(&resp, strAttr("printer-make-and-model", tagText, "Canon TestJet"))
			encodeAttr(&resp, strAttr("document-format-supported", tagMime, formats...))
			encodeAttr(&resp, strAttr("media-supported", tagKeyword, "iso_a4_210x297mm", "na_index-4x6_4x6in"))
			encodeAttr(&resp, strAttr("sides-supported", tagKeyword, "one-sided", "two-sided-long-edge"))
			encodeAttr(&resp, strAttr("print-color-mode-supported", tagKeyword, "color", "monochrome"))
			encodeAttr(&resp, strAttr("marker-names", tagName, "Black", "Colour"))
			encodeAttr(&resp, strAttr("marker-colors", tagName, "#000000", "#ff6a00"))
			encodeAttr(&resp, intAttr("marker-levels", tagInteger, 72, -1))
		case opPrintJob:
			// Find document: everything after end-of-attributes that is
			// not part of the header. Our client sends header+doc; locate
			// the PDF/URF magic if present, else record the tail.
			*captured = body
			decoded, err := decodeIPP(body)
			if err == nil {
				*capturedFormat = decoded.str("document-format")
			}
			resp.WriteByte(0x02)
			encodeAttr(&resp, intAttr("job-id", tagInteger, 42))
			encodeAttr(&resp, intAttr("job-state", tagEnum, 5))
		case opGetJobAttributes:
			resp.WriteByte(0x02)
			encodeAttr(&resp, intAttr("job-id", tagInteger, 42))
			encodeAttr(&resp, intAttr("job-state", tagEnum, 9))
		}
		resp.WriteByte(0x03)
		w.Header().Set("Content-Type", "application/ipp")
		w.Write(resp.Bytes())
	}))
}

func printerForServer(url string) Printer {
	host := strings.TrimPrefix(url, "http://")
	h, portStr, _ := strings.Cut(host, ":")
	port := 631
	if portStr != "" {
		var p int
		for _, c := range portStr {
			if c >= '0' && c <= '9' {
				p = p*10 + int(c-'0')
			}
		}
		port = p
	}
	return Printer{ID: "test", Name: "Canon TestJet", Kind: "ipp", Host: h, Port: port, Resource: "ipp/print"}
}

func TestPrintPDFDirect(t *testing.T) {
	var captured []byte
	var format string
	srv := fakeIPPPrinter(t, []string{"application/pdf", "image/urf"}, &captured, &format)
	defer srv.Close()
	dir := t.TempDir()
	pdfPath := filepath.Join(dir, "doc.pdf")
	os.WriteFile(pdfPath, textToPDF("hello", "t"), 0o600)
	detail, jobID, err := executePrint(printRequest{
		Printer: printerForServer(srv.URL), Settings: defaultSettings(),
		Files:   []uploadedFile{{Name: "doc.pdf", Path: pdfPath, Kind: "pdf"}},
		JobName: "doc.pdf",
	})
	if err != nil {
		t.Fatal(err)
	}
	if jobID != 42 || format != "application/pdf" {
		t.Errorf("jobID=%d format=%q detail=%q", jobID, format, detail)
	}
	if !bytes.Contains(captured, []byte("%PDF-1.4")) {
		t.Error("PDF bytes not sent to printer")
	}
}

func TestPrintImageAsURF(t *testing.T) {
	var captured []byte
	var format string
	// Printer accepts only URF (typical Canon inkjet).
	srv := fakeIPPPrinter(t, []string{"image/urf", "image/jpeg"}, &captured, &format)
	defer srv.Close()
	dir := t.TempDir()
	imgPath := filepath.Join(dir, "photo.png")
	img := image.NewRGBA(image.Rect(0, 0, 80, 60))
	for y := 0; y < 60; y++ {
		for x := 0; x < 80; x++ {
			img.Set(x, y, color.RGBA{255, 106, 0, 255})
		}
	}
	f, _ := os.Create(imgPath)
	// PNG encode via stdlib through jpeg package import trick is ugly;
	// use the raster path with a PNG written by image/png in convert tests.
	f.Close()
	writePNG(t, imgPath, img)
	_, jobID, err := executePrint(printRequest{
		Printer: printerForServer(srv.URL), Settings: defaultSettings(),
		Files:   []uploadedFile{{Name: "photo.png", Path: imgPath, Kind: "image"}},
		JobName: "photo.png",
	})
	if err != nil {
		t.Fatal(err)
	}
	if jobID != 42 || format != "image/urf" {
		t.Errorf("jobID=%d format=%q", jobID, format)
	}
	if !bytes.Contains(captured, []byte("UNIRAST\x00")) {
		t.Error("URF stream not sent")
	}
}

func TestPrinterStatusInk(t *testing.T) {
	var captured []byte
	var format string
	srv := fakeIPPPrinter(t, []string{"application/pdf"}, &captured, &format)
	defer srv.Close()
	p := printerForServer(srv.URL)
	st, err := p.target().getPrinterAttributes()
	if err != nil {
		t.Fatal(err)
	}
	if st.State != "idle" || len(st.Ink) != 2 || st.Ink[0].Percent != 72 || st.Ink[1].Percent != -1 {
		t.Errorf("status = %+v", st)
	}
}

func writePNG(t *testing.T, path string, img image.Image) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
}

func TestCUPSArgsExactPages(t *testing.T) {
	req := printRequest{
		Printer:  Printer{CUPSName: "Canon-LBP6030w"},
		Settings: PrintSettings{Copies: 1, Duplex: "one-sided", ColorMode: "monochrome", Media: "iso_a4_210x297mm", PageRange: "2", Quality: 4},
		JobName:  "doc.pdf",
	}
	args := cupsArgs(req, true)
	joined := strings.Join(args, " ")
	if !strings.Contains(joined, "-o page-ranges=2") {
		t.Errorf("page-ranges missing or merged: %v", args)
	}
	for i, a := range args {
		if a == "-o" && strings.Contains(args[i+1], ",") {
			t.Errorf("comma-joined CUPS option would be dropped: %s", args[i+1])
		}
	}
	if canonicalPageRange("1-3, 5") != "1-3,5" || canonicalPageRange("2") != "2" {
		t.Error("canonical page range wrong")
	}
}

func TestMDNSLPDOnlyPrinter(t *testing.T) {
	// Canon LBP6030w-style: advertises only _printer._tcp (LPD), no IPP.
	records := []dnsRecord{
		{Name: "_printer._tcp.local", Type: 12, Target: "Canon LBP6030w._printer._tcp.local"},
		{Name: "Canon LBP6030w._printer._tcp.local", Type: 33, Target: "canon-printer.local", Port: 515},
		{Name: "Canon LBP6030w._printer._tcp.local", Type: 16, TXT: map[string]string{"product": "(CNLBP6030w/6018w)", "pdl": "application/octet-stream"}},
		{Name: "canon-printer.local", Type: 1, IP: "192.168.1.50"},
	}
	printers := assemblePrinters(records)
	if len(printers) != 1 || !printers[0].LPDOnly {
		t.Fatalf("printers = %+v, want one LPD-only", printers)
	}
	if printers[0].IP != "192.168.1.50" || printers[0].Model != "CNLBP6030w/6018w" {
		t.Errorf("printer = %+v", printers[0])
	}
	// Same host also speaking IPP: LPD entry must be dropped as duplicate.
	records = append(records,
		dnsRecord{Name: "_ipp._tcp.local", Type: 12, Target: "Canon LBP6030w._ipp._tcp.local"},
		dnsRecord{Name: "Canon LBP6030w._ipp._tcp.local", Type: 33, Target: "canon-printer.local", Port: 631},
	)
	printers = assemblePrinters(records)
	if len(printers) != 1 || printers[0].LPDOnly {
		t.Fatalf("printers = %+v, want one IPP printer only", printers)
	}
}

func TestVirtualQueueDetection(t *testing.T) {
	for _, n := range []string{"Boomaga", "CUPS-PDF", "PDF", "Virtual_Printer"} {
		if !isVirtualQueue(n) {
			t.Errorf("%q should be virtual", n)
		}
	}
	for _, n := range []string{"Canon-LBP6030w", "HP_LaserJet", "EPSON_L3250"} {
		if isVirtualQueue(n) {
			t.Errorf("%q should be real", n)
		}
	}
}

func TestBoldenImageThickensText(t *testing.T) {
	// White page with a 1px vertical black stroke.
	img := image.NewRGBA(image.Rect(0, 0, 21, 21))
	for i := range img.Pix {
		img.Pix[i] = 0xFF
	}
	for y := 0; y < 21; y++ {
		o := img.PixOffset(10, y)
		img.Pix[o], img.Pix[o+1], img.Pix[o+2] = 0, 0, 0
	}
	dark := func(im *image.RGBA) int {
		n := 0
		for x := 0; x < 21; x++ {
			if im.Pix[im.PixOffset(x, 10)] < 128 {
				n++
			}
		}
		return n
	}
	if dark(img) != 1 {
		t.Fatalf("setup: stroke width %d, want 1", dark(img))
	}
	out := boldenImage(img)
	if dark(out) != 3 {
		t.Errorf("bold stroke width %d, want 3", dark(out))
	}
	// Far from the stroke, white stays white.
	if out.Pix[out.PixOffset(0, 0)] != 0xFF {
		t.Errorf("white background changed")
	}
}

func TestPrivacyNoStoredFilesOrHistory(t *testing.T) {
	dir, err := os.MkdirTemp("", "printbridge-upload-")
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "secret.pdf")
	os.WriteFile(p, []byte("%PDF"), 0o600)
	deleteUploadFiles("tok-test", []uploadedFile{{Name: "secret.pdf", Path: p, Kind: "pdf"}})
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("temp upload not deleted")
	}
	s := &store{jobs: []Job{}}
	s.addJob(Job{ID: "j1", Name: "secret.pdf"})
	data, _ := json.Marshal(s.cfg)
	if strings.Contains(string(data), "secret") || strings.Contains(string(data), "retain") {
		t.Errorf("config persists history/retention: %s", data)
	}
}

func TestHistoryExpiresAfterOneHour(t *testing.T) {
	s := &store{jobs: []Job{}}
	s.addJob(Job{ID: "old", Name: "old.pdf", CreatedAt: time.Now().Add(-2 * time.Hour)})
	s.addJob(Job{ID: "new", Name: "new.pdf", CreatedAt: time.Now()})
	jobs := s.jobsSnapshot()
	if len(jobs) != 1 || jobs[0].ID != "new" {
		t.Errorf("history not expired after 1h: %+v", jobs)
	}
}
