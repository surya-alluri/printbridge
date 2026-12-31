// PrintBridge — print PDFs and photos to Wi-Fi printers from Linux.
// No ads. No cloud. Files never leave your network.
//
// A single small binary: it discovers printers (mDNS/IPP + CUPS),
// serves a graphical setup + print UI locally, and sends jobs straight
// to the printer. Open it from your app menu; no terminal needed.
package main

import (
	"context"
	"embed"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

//go:embed web
var webFS embed.FS

var version = "0.3.2"

// historyTTL: uploaded file stays re-printable (odd, then even) and
// print history stays visible for 1 hour, then both auto-delete.
// Temporary copies only — nothing is stored permanently or on disk history.
const historyTTL = time.Hour

type server struct {
	store *store
	mu    sync.Mutex
	// uploaded temp files awaiting print, by token
	uploads map[string][]uploadedFile
	expiry  map[string]time.Time // token -> auto-delete time
}

func main() {
	openUI := flag.Bool("open-ui", false, "start if needed, then open the graphical UI")
	serve := flag.Bool("serve", false, "run the PrintBridge service")
	showVersion := flag.Bool("version", false, "print version")
	portFlag := flag.Int("port", 0, "override port")
	fileFlag := flag.String("file", "", "file to open in the UI (used by Open With)")
	flag.Parse()
	// Positional arg = file from desktop "Open With".
	if *fileFlag == "" && flag.NArg() > 0 {
		*fileFlag = flag.Arg(0)
	}
	if *showVersion {
		fmt.Println("PrintBridge", version)
		return
	}
	st, err := loadStore()
	if err != nil {
		fmt.Fprintln(os.Stderr, "PrintBridge:", err)
		os.Exit(1)
	}
	cfg := st.snapshot()
	port := cfg.Port
	if *portFlag > 0 {
		port = *portFlag
	}
	url := fmt.Sprintf("http://127.0.0.1:%d/", port)
	if *fileFlag != "" {
		abs, err := filepath.Abs(*fileFlag)
		if err == nil {
			url += "?file=" + abs
		}
	}
	// Single instance: if already running, just open the UI.
	if isRunning(port) {
		if *openUI || (!*serve) {
			openBrowser(url)
		}
		return
	}
	srv := &server{store: st, uploads: map[string][]uploadedFile{}, expiry: map[string]time.Time{}}
	bind := "127.0.0.1"
	if cfg.LANAccess {
		bind = "0.0.0.0"
	}
	ln, err := net.Listen("tcp", net.JoinHostPort(bind, strconv.Itoa(port)))
	if err != nil {
		// Port taken by something else: try the next few, remember choice.
		for p := port + 1; p < port+20 && err != nil; p++ {
			ln, err = net.Listen("tcp", net.JoinHostPort(bind, strconv.Itoa(p)))
			if err == nil {
				port = p
				st.update(func(c *Config) { c.Port = p })
				url = fmt.Sprintf("http://127.0.0.1:%d/", port)
			}
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, "PrintBridge cannot start:", err)
			os.Exit(1)
		}
	}
	httpServer := &http.Server{
		Handler:           srv.routes(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	fmt.Printf("PrintBridge %s running at %s\n", version, url)
	if cfg.LANAccess {
		if ip := lanIP(); ip != "" {
			fmt.Printf("On your home Wi-Fi: http://%s:%d/\n", ip, port)
		}
	}
	if *openUI || (!*serve && runtime.GOOS == "linux") {
		go func() {
			time.Sleep(300 * time.Millisecond)
			openBrowser(url)
		}()
	}
	if err := httpServer.Serve(ln); err != nil && err != http.ErrServerClosed {
		fmt.Fprintln(os.Stderr, "PrintBridge:", err)
		os.Exit(1)
	}
}

func isRunning(port int) bool {
	client := &http.Client{Timeout: 800 * time.Millisecond}
	resp, err := client.Get(fmt.Sprintf("http://127.0.0.1:%d/api/health", port))
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 256))
	return strings.Contains(string(body), "printbridge")
}

func openBrowser(url string) {
	for _, cmd := range []string{"xdg-open", "gio"} {
		if path, err := exec.LookPath(cmd); err == nil {
			args := []string{url}
			if cmd == "gio" {
				args = []string{"open", url}
			}
			exec.Command(path, args...).Start()
			return
		}
	}
	fmt.Println("Open this address in your browser:", url)
}

func lanIP() string {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return ""
	}
	for _, a := range addrs {
		if ipnet, ok := a.(*net.IPNet); ok && !ipnet.IP.IsLoopback() && ipnet.IP.To4() != nil {
			return ipnet.IP.String()
		}
	}
	return ""
}

func (s *server) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"app": "printbridge", "version": version, "ok": true})
	})
	mux.HandleFunc("/api/status", s.auth(s.handleStatus))
	mux.HandleFunc("/api/printers", s.auth(s.handlePrinters))
	mux.HandleFunc("/api/printers/manual", s.auth(s.handleManualPrinter))
	mux.HandleFunc("/api/printers/default", s.auth(s.handleDefaultPrinter))
	mux.HandleFunc("/api/printers/remove", s.auth(s.handleRemovePrinter))
	mux.HandleFunc("/api/printers/status", s.auth(s.handlePrinterStatus))
	mux.HandleFunc("/api/scan", s.auth(s.handleScan))
	mux.HandleFunc("/api/upload", s.auth(s.handleUpload))
	mux.HandleFunc("/api/preview", s.auth(s.handlePreview))
	mux.HandleFunc("/api/print", s.auth(s.handlePrint))
	mux.HandleFunc("/api/testpage", s.auth(s.handleTestPage))
	mux.HandleFunc("/api/jobs", s.auth(s.handleJobs))
	mux.HandleFunc("/api/jobs/cancel", s.auth(s.handleCancelJob))
	mux.HandleFunc("/api/jobs/clear", s.auth(s.handleClearJobs))
	mux.HandleFunc("/api/presets", s.auth(s.handlePresets))
	mux.HandleFunc("/api/settings", s.auth(s.handleSettings))
	mux.HandleFunc("/api/setup/complete", s.auth(s.handleSetupComplete))
	mux.HandleFunc("/api/autostart", s.auth(s.handleAutostart))
	mux.HandleFunc("/api/diagnostics", s.auth(s.handleDiagnostics))
	mux.HandleFunc("/api/openfile", s.auth(s.handleOpenFile))
	sub, _ := fs.Sub(webFS, "web")
	mux.Handle("/", http.FileServer(http.FS(sub)))
	return mux
}

// keepUpload (re)arms the 1-hour auto-delete for an upload token.
// Each print refreshes it, so odd -> flip paper -> even always works.
func (s *server) keepUpload(token string) {
	s.mu.Lock()
	if s.expiry == nil {
		s.expiry = map[string]time.Time{}
	}
	deadline := time.Now().Add(historyTTL)
	s.expiry[token] = deadline
	s.mu.Unlock()
	go func() {
		time.Sleep(historyTTL)
		s.mu.Lock()
		defer s.mu.Unlock()
		if exp, ok := s.expiry[token]; ok && !exp.After(deadline) {
			if fs, ok := s.uploads[token]; ok {
				delete(s.uploads, token)
				deleteUploadFiles(token, fs)
			}
			delete(s.expiry, token)
		}
	}()
}

// auth: localhost is always allowed. LAN clients need the PIN when set.
func (s *server) auth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cfg := s.store.snapshot()
		if cfg.PIN != "" && !isLocalRequest(r) {
			pin := r.Header.Get("X-PrintBridge-PIN")
			if pin == "" {
				if c, err := r.Cookie("pb_pin"); err == nil {
					pin = c.Value
				}
			}
			if pin != cfg.PIN {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusUnauthorized)
				json.NewEncoder(w).Encode(map[string]any{"error": "PIN required", "pinRequired": true})
				return
			}
		}
		next(w, r)
	}
}

func isLocalRequest(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}
func writeErr(w http.ResponseWriter, code int, err error) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(map[string]any{"error": err.Error()})
}
func readJSON(r *http.Request, v any) error {
	defer r.Body.Close()
	return json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(v)
}

func (s *server) handleStatus(w http.ResponseWriter, r *http.Request) {
	cfg := s.store.snapshot()
	writeJSON(w, map[string]any{
		"version": version, "setupDone": cfg.SetupDone, "port": cfg.Port,
		"lanAccess": cfg.LANAccess, "lanIP": lanIP(), "pinSet": cfg.PIN != "",
		"defaultPrinter": cfg.DefaultPrinter, "defaults": cfg.Defaults,
		"presets": cfg.Presets, "theme": cfg.Theme, "textSize": cfg.TextSize,
		"cupsAvailable":        cupsAvailable(),
		"rendererAvailable":    lookPathAny("pdftoppm", "mutool", "gs") != "",
		"libreOfficeAvailable": lookPathAny("libreoffice", "soffice") != "",
		"autostart":            autostartEnabled(),
	})
}

func (s *server) handlePrinters(w http.ResponseWriter, r *http.Request) {
	discover := r.URL.Query().Get("discover") == "1"
	var lpd []discoveredPrinter
	if discover {
		for _, d := range discoverPrinters(2500 * time.Millisecond) {
			if d.LPDOnly {
				// Seen on the network but speaks no IPP/AirPrint: it needs
				// a manufacturer CUPS driver queue before it can print.
				// Report it separately so the UI can explain, not hide it.
				lpd = append(lpd, d)
				continue
			}
			kind := "ipp"
			if d.TLS {
				kind = "ipps"
			}
			s.store.upsertPrinter(Printer{
				Name: d.Name, Model: d.Model, Kind: kind, Host: d.Host, IP: d.IP,
				Port: d.Port, Resource: d.Resource,
				LastSeen: time.Now().Format(time.RFC3339),
			})
		}
		for _, cp := range cupsPrinters() {
			s.store.upsertPrinter(cp)
		}
	}
	cfg := s.store.snapshot()
	if lpd == nil {
		lpd = []discoveredPrinter{}
	}
	writeJSON(w, map[string]any{"printers": cfg.Printers, "defaultPrinter": cfg.DefaultPrinter, "lpdPrinters": lpd})
}

func (s *server) handleManualPrinter(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name     string `json:"name"`
		Host     string `json:"host"`
		Port     int    `json:"port"`
		Resource string `json:"resource"`
		TLS      bool   `json:"tls"`
	}
	if err := readJSON(r, &in); err != nil || strings.TrimSpace(in.Host) == "" {
		writeErr(w, 400, fmt.Errorf("enter the printer's IP address or hostname"))
		return
	}
	kind := "ipp"
	if in.TLS {
		kind = "ipps"
	}
	p := Printer{
		Name: in.Name, Kind: kind, Host: strings.TrimSpace(in.Host),
		Port: in.Port, Resource: strings.TrimPrefix(in.Resource, "/"), Manual: true,
	}
	if p.Name == "" {
		p.Name = p.Host
	}
	// Probe it so the user gets immediate, honest feedback.
	status, err := p.target().getPrinterAttributes()
	if err != nil {
		writeErr(w, 502, fmt.Errorf("could not reach a printer at %s — check the IP, that the printer is on, and that this computer can reach its network (%v)", in.Host, err))
		return
	}
	if status.MakeModel != "" {
		p.Model = status.MakeModel
		if in.Name == "" {
			p.Name = status.MakeModel
		}
	}
	p.LastSeen = time.Now().Format(time.RFC3339)
	saved := s.store.upsertPrinter(p)
	writeJSON(w, map[string]any{"printer": saved, "status": status})
}

func (s *server) handleDefaultPrinter(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID string `json:"id"`
	}
	readJSON(r, &in)
	s.store.update(func(c *Config) { c.DefaultPrinter = in.ID })
	writeJSON(w, map[string]any{"ok": true})
}

func (s *server) handleRemovePrinter(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID string `json:"id"`
	}
	readJSON(r, &in)
	s.store.update(func(c *Config) {
		var kept []Printer
		for _, p := range c.Printers {
			if p.ID != in.ID {
				kept = append(kept, p)
			}
		}
		c.Printers = kept
		if c.DefaultPrinter == in.ID {
			c.DefaultPrinter = ""
			if len(kept) > 0 {
				c.DefaultPrinter = kept[0].ID
			}
		}
	})
	writeJSON(w, map[string]any{"ok": true})
}

func (s *server) handlePrinterStatus(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	p, ok := s.store.printerByID(id)
	if !ok {
		writeErr(w, 404, fmt.Errorf("printer not found"))
		return
	}
	if p.Kind == "cups" {
		writeJSON(w, map[string]any{"state": cupsPrinterStatus(p.CUPSName), "accepting": true,
			"makeModel": p.Model, "ink": []InkLevel{}, "capabilities": cupsCapabilities(p.CUPSName)})
		return
	}
	status, err := p.target().getPrinterAttributes()
	if err != nil {
		writeErr(w, 502, fmt.Errorf("printer unreachable: %v", err))
		return
	}
	writeJSON(w, status)
}

// handleScan probes the local /24 for IPP port 631 (user-initiated only).
func (s *server) handleScan(w http.ResponseWriter, r *http.Request) {
	ip := lanIP()
	if ip == "" {
		writeErr(w, 400, fmt.Errorf("no local network address found"))
		return
	}
	parts := strings.Split(ip, ".")
	if len(parts) != 4 {
		writeErr(w, 400, fmt.Errorf("scan supports IPv4 home networks"))
		return
	}
	base := strings.Join(parts[:3], ".") + "."
	type result struct{ host string }
	results := make(chan string, 256)
	sem := make(chan struct{}, 64)
	var wg sync.WaitGroup
	for i := 1; i < 255; i++ {
		host := base + strconv.Itoa(i)
		if host == ip {
			continue
		}
		wg.Add(1)
		go func(host string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			conn, err := net.DialTimeout("tcp", host+":631", 350*time.Millisecond)
			if err == nil {
				conn.Close()
				results <- host
			}
		}(host)
	}
	go func() { wg.Wait(); close(results) }()
	var found []Printer
	for host := range results {
		p := Printer{Name: host, Kind: "ipp", Host: host, Port: 631, Resource: "ipp/print", Manual: true}
		if status, err := p.target().getPrinterAttributes(); err == nil {
			if status.MakeModel != "" {
				p.Name = status.MakeModel
				p.Model = status.MakeModel
			}
			p.LastSeen = time.Now().Format(time.RFC3339)
			found = append(found, s.store.upsertPrinter(p))
		}
	}
	writeJSON(w, map[string]any{"found": found})
}

const maxUpload = 200 << 20 // 200 MB

func (s *server) handleUpload(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxUpload)
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		writeErr(w, 400, fmt.Errorf("upload failed: %v", err))
		return
	}
	dir, err := os.MkdirTemp("", "printbridge-upload-")
	if err != nil {
		writeErr(w, 500, err)
		return
	}
	var files []uploadedFile
	var infos []map[string]any
	for _, fh := range r.MultipartForm.File["files"] {
		src, err := fh.Open()
		if err != nil {
			continue
		}
		head := make([]byte, 512)
		n, _ := io.ReadFull(src, head)
		head = head[:n]
		dstPath := filepath.Join(dir, filepath.Base(fh.Filename))
		dst, err := os.Create(dstPath)
		if err != nil {
			src.Close()
			continue
		}
		dst.Write(head)
		size, _ := io.Copy(dst, src)
		dst.Close()
		src.Close()
		kind := fileKind(fh.Filename, head)
		uf := uploadedFile{Name: fh.Filename, Path: dstPath, Kind: kind, Size: size + int64(n)}
		files = append(files, uf)
		info := map[string]any{"name": uf.Name, "kind": kind, "size": uf.Size}
		if kind == "pdf" {
			info["pages"] = pdfPageCount(dstPath)
		}
		infos = append(infos, info)
	}
	if len(files) == 0 {
		os.RemoveAll(dir)
		writeErr(w, 400, fmt.Errorf("no files received"))
		return
	}
	token := newID("upload")
	s.mu.Lock()
	s.uploads[token] = files
	s.mu.Unlock()
	s.keepUpload(token) // auto-delete after 1 hour
	writeJSON(w, map[string]any{"token": token, "files": infos})
}

// handleOpenFile registers a local file path (desktop Open With flow).
func (s *server) handleOpenFile(w http.ResponseWriter, r *http.Request) {
	if !isLocalRequest(r) {
		writeErr(w, 403, fmt.Errorf("local files can only be opened from this computer"))
		return
	}
	var in struct {
		Path string `json:"path"`
	}
	readJSON(r, &in)
	abs, err := filepath.Abs(in.Path)
	if err != nil {
		writeErr(w, 400, err)
		return
	}
	f, err := os.Open(abs)
	if err != nil {
		writeErr(w, 404, fmt.Errorf("cannot open file: %v", err))
		return
	}
	head := make([]byte, 512)
	n, _ := io.ReadFull(f, head)
	f.Close()
	fi, _ := os.Stat(abs)
	uf := uploadedFile{Name: filepath.Base(abs), Path: abs, Kind: fileKind(abs, head[:n])}
	if fi != nil {
		uf.Size = fi.Size()
	}
	token := newID("upload")
	s.mu.Lock()
	s.uploads[token] = []uploadedFile{uf}
	s.mu.Unlock()
	s.keepUpload(token)
	info := map[string]any{"name": uf.Name, "kind": uf.Kind, "size": uf.Size}
	if uf.Kind == "pdf" {
		info["pages"] = pdfPageCount(abs)
	}
	writeJSON(w, map[string]any{"token": token, "files": []map[string]any{info}})
}

func (s *server) handlePrint(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Token     string        `json:"token"`
		PrinterID string        `json:"printerId"`
		Settings  PrintSettings `json:"settings"`
	}
	if err := readJSON(r, &in); err != nil {
		writeErr(w, 400, err)
		return
	}
	s.mu.Lock()
	files, ok := s.uploads[in.Token]
	s.mu.Unlock()
	if ok {
		s.keepUpload(in.Token) // stays loaded for reprint, e.g. even pages next
	}
	if !ok || len(files) == 0 {
		writeErr(w, 400, fmt.Errorf("file expired — select it again"))
		return
	}
	printer, ok := s.store.printerByID(in.PrinterID)
	if !ok {
		writeErr(w, 400, fmt.Errorf("choose a printer first"))
		return
	}
	jobName := files[0].Name
	if len(files) > 1 {
		jobName = fmt.Sprintf("%d photos", len(files))
	}
	job := s.store.addJob(Job{
		ID: newID("job"), Name: jobName, PrinterID: printer.ID, Printer: printer.Name,
		Status: "sending", CreatedAt: time.Now(), UpdatedAt: time.Now(),
	})
	// Remember these settings so the next print starts where this one left off.
	s.store.update(func(c *Config) { c.Defaults = in.Settings })
	go func() {
		detail, ippID, err := executePrint(printRequest{
			Printer: printer, Settings: in.Settings, Files: files, JobName: jobName,
		})
		// Privacy: temp copy auto-deletes 1 hour after last print
		// (keepUpload). Never delete a user's original local file.
		if err != nil {
			s.store.updateJob(job.ID, func(j *Job) {
				j.Status = "failed"
				j.Detail = err.Error()
			})
			return
		}
		s.store.updateJob(job.ID, func(j *Job) {
			j.Status = "printing"
			j.Detail = detail
			j.IPPJobID = ippID
		})
		// Poll printer job state for a while.
		if ippID != 0 && printer.Kind != "cups" {
			for i := 0; i < 60; i++ {
				time.Sleep(3 * time.Second)
				state, err := ippJobState(printer, ippID)
				if err != nil {
					break
				}
				s.store.updateJob(job.ID, func(j *Job) { j.Status = state })
				if state == "done" || state == "failed" || state == "cancelled" {
					break
				}
			}
		} else {
			s.store.updateJob(job.ID, func(j *Job) { j.Status = "done" })
		}
	}()
	writeJSON(w, map[string]any{"job": job})
}

func (s *server) handleTestPage(w http.ResponseWriter, r *http.Request) {
	var in struct {
		PrinterID string `json:"printerId"`
	}
	readJSON(r, &in)
	printer, ok := s.store.printerByID(in.PrinterID)
	if !ok {
		writeErr(w, 400, fmt.Errorf("choose a printer first"))
		return
	}
	dir, err := os.MkdirTemp("", "printbridge-test-")
	if err != nil {
		writeErr(w, 500, err)
		return
	}
	path := filepath.Join(dir, "PrintBridge-test-page.pdf")
	os.WriteFile(path, testPagePDF(printer.Name), 0o600)
	job := s.store.addJob(Job{
		ID: newID("job"), Name: "PrintBridge test page", PrinterID: printer.ID,
		Printer: printer.Name, Status: "sending", CreatedAt: time.Now(), UpdatedAt: time.Now(),
	})
	go func() {
		defer os.RemoveAll(dir)
		detail, ippID, err := executePrint(printRequest{
			Printer: printer, Settings: defaultSettings(),
			Files:   []uploadedFile{{Name: "PrintBridge-test-page.pdf", Path: path, Kind: "pdf"}},
			JobName: "PrintBridge test page",
		})
		if err != nil {
			s.store.updateJob(job.ID, func(j *Job) { j.Status = "failed"; j.Detail = err.Error() })
			return
		}
		s.store.updateJob(job.ID, func(j *Job) {
			j.Status = "done"
			j.Detail = detail
			j.IPPJobID = ippID
		})
	}()
	writeJSON(w, map[string]any{"job": job})
}

func (s *server) handleJobs(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]any{"jobs": s.store.jobsSnapshot()})
}

func (s *server) handleCancelJob(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID string `json:"id"`
	}
	readJSON(r, &in)
	for _, j := range s.store.jobsSnapshot() {
		if j.ID == in.ID {
			if p, ok := s.store.printerByID(j.PrinterID); ok {
				var err error
				if p.Kind == "cups" {
					err = cancelCUPSJobs(p.CUPSName)
				} else {
					err = cancelIPPJob(p, j.IPPJobID)
				}
				if err != nil {
					writeErr(w, 502, err)
					return
				}
			}
			s.store.updateJob(j.ID, func(job *Job) { job.Status = "cancelled" })
			writeJSON(w, map[string]any{"ok": true})
			return
		}
	}
	writeErr(w, 404, fmt.Errorf("job not found"))
}

func (s *server) handleClearJobs(w http.ResponseWriter, r *http.Request) {
	s.store.clearJobs()
	writeJSON(w, map[string]any{"ok": true})
}

func (s *server) handlePresets(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		writeJSON(w, map[string]any{"presets": s.store.snapshot().Presets})
		return
	}
	var in struct {
		Action   string        `json:"action"` // save, delete
		ID       string        `json:"id"`
		Name     string        `json:"name"`
		Settings PrintSettings `json:"settings"`
	}
	readJSON(r, &in)
	cfg := s.store.update(func(c *Config) {
		switch in.Action {
		case "save":
			c.Presets = append(c.Presets, Preset{ID: newID("preset"), Name: in.Name, Settings: in.Settings})
		case "delete":
			var kept []Preset
			for _, p := range c.Presets {
				if p.ID != in.ID {
					kept = append(kept, p)
				}
			}
			c.Presets = kept
		}
	})
	writeJSON(w, map[string]any{"presets": cfg.Presets})
}

func (s *server) handleSettings(w http.ResponseWriter, r *http.Request) {
	var in struct {
		LANAccess *bool          `json:"lanAccess"`
		PIN       *string        `json:"pin"`
		Theme     *string        `json:"theme"`
		TextSize  *string        `json:"textSize"`
		Defaults  *PrintSettings `json:"defaults"`
	}
	readJSON(r, &in)
	restartNeeded := false
	cfg := s.store.update(func(c *Config) {
		if in.LANAccess != nil && *in.LANAccess != c.LANAccess {
			c.LANAccess = *in.LANAccess
			restartNeeded = true
		}
		if in.PIN != nil {
			c.PIN = *in.PIN
		}
		if in.Theme != nil {
			c.Theme = *in.Theme
		}
		if in.TextSize != nil {
			c.TextSize = *in.TextSize
		}
		if in.Defaults != nil {
			c.Defaults = *in.Defaults
		}
	})
	writeJSON(w, map[string]any{"ok": true, "restartNeeded": restartNeeded,
		"lanAccess": cfg.LANAccess, "pinSet": cfg.PIN != ""})
}

// handleDiagnostics runs plain-English health checks for the Settings
// "Check my setup" panel: what works, what does not, and what to do.
func (s *server) handleDiagnostics(w http.ResponseWriter, r *http.Request) {
	cfg := s.store.snapshot()
	type check struct {
		Name   string `json:"name"`
		OK     bool   `json:"ok"`
		Detail string `json:"detail"`
	}
	var checks []check
	add := func(name string, ok bool, detail string) {
		checks = append(checks, check{name, ok, detail})
	}
	real := 0
	for _, p := range cfg.Printers {
		if !p.Virtual {
			real++
		}
	}
	add("Printers", real > 0, fmt.Sprintf("%d real printer(s) known", real))
	if p, ok := s.store.printerByID(cfg.DefaultPrinter); ok {
		reachable, detail := false, ""
		if p.Kind == "cups" {
			reachable = cupsAvailable()
			detail = p.Name + " (CUPS queue)"
		} else {
			_, err := p.target().getPrinterAttributes()
			reachable = err == nil
			detail = p.Name
			if err != nil {
				detail += " — not reachable. Is it on, and on a network this computer can reach?"
			}
		}
		add("Default printer reachable", reachable, detail)
	} else {
		add("Default printer reachable", false, "No default printer set — open the Printers tab")
	}
	add("CUPS (driver queues)", cupsAvailable(), "Needed for printers without IPP/AirPrint, e.g. Canon LBP lasers")
	renderer := lookPathAny("pdftoppm", "mutool", "gs")
	add("PDF renderer", renderer != "", "poppler-utils renders pages for raster-only printers and previews")
	add("LibreOffice", lookPathAny("libreoffice", "soffice") != "", "Only needed to print Office documents (DOCX/XLSX/PPTX)")
	if cfg.LANAccess {
		add("Device access", true, fmt.Sprintf("On — open http://%s:%d on your home Wi-Fi", lanIP(), cfg.Port))
	} else {
		add("Device access", false, "Off — turn it on in Settings to print from other devices")
	}
	add("Start at login", autostartEnabled(), "PrintBridge starts automatically when you log in")
	writeJSON(w, map[string]any{"version": version, "checks": checks})
}

func (s *server) handleSetupComplete(w http.ResponseWriter, r *http.Request) {
	s.store.update(func(c *Config) { c.SetupDone = true })
	writeJSON(w, map[string]any{"ok": true})
}

func autostartEnabled() bool {
	if _, err := exec.LookPath("systemctl"); err != nil {
		return false
	}
	out, err := exec.Command("systemctl", "--user", "is-enabled", "printbridge").Output()
	return err == nil && strings.TrimSpace(string(out)) == "enabled"
}

func (s *server) handleAutostart(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Enabled bool `json:"enabled"`
	}
	readJSON(r, &in)
	if _, err := exec.LookPath("systemctl"); err != nil {
		// Fallback: XDG autostart desktop file.
		dir := filepath.Join(configDir(), "..", "autostart")
		os.MkdirAll(dir, 0o755)
		path := filepath.Join(dir, "printbridge.desktop")
		if in.Enabled {
			exe, _ := os.Executable()
			content := "[Desktop Entry]\nType=Application\nName=PrintBridge\nExec=" + exe + " --serve\nTerminal=false\nX-GNOME-Autostart-enabled=true\n"
			if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
				writeErr(w, 500, err)
				return
			}
		} else {
			os.Remove(path)
		}
		writeJSON(w, map[string]any{"ok": true, "autostart": in.Enabled})
		return
	}
	action := "disable"
	if in.Enabled {
		action = "enable"
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "systemctl", "--user", action, "printbridge").CombinedOutput()
	if err != nil {
		writeErr(w, 500, fmt.Errorf("could not change autostart: %s", strings.TrimSpace(string(out))))
		return
	}
	writeJSON(w, map[string]any{"ok": true, "autostart": autostartEnabled()})
}
