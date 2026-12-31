package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"
)

type Printer struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Model    string `json:"model,omitempty"`
	Kind     string `json:"kind"` // ipp, ipps, cups
	Host     string `json:"host,omitempty"`
	IP       string `json:"ip,omitempty"`
	Port     int    `json:"port,omitempty"`
	Resource string `json:"resource,omitempty"`
	CUPSName string `json:"cupsName,omitempty"`
	Manual   bool   `json:"manual,omitempty"`
	Virtual  bool   `json:"virtual,omitempty"` // PDF/virtual queue, hidden by default in UI
	LastSeen string `json:"lastSeen,omitempty"`
}

func (p Printer) target() ippTarget {
	host := p.IP
	if host == "" {
		host = p.Host
	}
	scheme, ippScheme := "http", "ipp"
	if p.Kind == "ipps" {
		scheme, ippScheme = "https", "ipps"
	}
	port := p.Port
	if port == 0 {
		port = 631
	}
	rp := p.Resource
	if rp == "" {
		rp = "ipp/print"
	}
	// IPv6 literal needs brackets in URLs
	h := host
	if len(h) > 0 && h[0] != '[' {
		for _, c := range h {
			if c == ':' {
				h = "[" + h + "]"
				break
			}
		}
	}
	return ippTarget{
		HTTPURL:    scheme + "://" + h + ":" + itoa(port) + "/" + rp,
		PrinterURI: ippScheme + "://" + h + ":" + itoa(port) + "/" + rp,
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	s := ""
	for n > 0 {
		s = string(rune('0'+n%10)) + s
		n /= 10
	}
	return s
}

type PrintSettings struct {
	Copies          int    `json:"copies"`
	Collate         bool   `json:"collate"`
	PageRange       string `json:"pageRange"` // "", "1-3,5"
	ColorMode       string `json:"colorMode"` // color, monochrome, auto
	Duplex          string `json:"duplex"`    // one-sided, two-sided-long-edge, two-sided-short-edge
	Media           string `json:"media"`
	MediaType       string `json:"mediaType"`
	MediaSource     string `json:"mediaSource"`
	Quality         int    `json:"quality"`     // 3 draft, 4 normal, 5 high
	Orientation     string `json:"orientation"` // portrait, landscape
	Scaling         string `json:"scaling"`     // fit, fill, none, auto
	NumberUp        int    `json:"numberUp"`
	Reverse         bool   `json:"reverse"`
	Rotate          int    `json:"rotate"`
	ContentOptimize string `json:"contentOptimize"` // auto, photo, text, text-and-graphic
	BoldText        bool   `json:"boldText"`        // thicken text on the printed paper
}

func defaultSettings() PrintSettings {
	return PrintSettings{
		Copies: 1, Collate: true, ColorMode: "color", Duplex: "one-sided",
		Media: "iso_a4_210x297mm", Quality: 4, Orientation: "portrait",
		Scaling: "fit", NumberUp: 1, ContentOptimize: "auto",
	}
}

type Preset struct {
	ID       string        `json:"id"`
	Name     string        `json:"name"`
	Settings PrintSettings `json:"settings"`
}

type Job struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	PrinterID string    `json:"printerId"`
	Printer   string    `json:"printer"`
	Status    string    `json:"status"` // queued, sending, printing, done, failed, cancelled
	Detail    string    `json:"detail,omitempty"`
	Pages     int       `json:"pages,omitempty"`
	IPPJobID  int32     `json:"ippJobId,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

type Config struct {
	ConfigVersion  int           `json:"configVersion"`
	SetupDone      bool          `json:"setupDone"`
	Port           int           `json:"port"`
	LANAccess      bool          `json:"lanAccess"`
	PIN            string        `json:"pin,omitempty"`
	DefaultPrinter string        `json:"defaultPrinter,omitempty"`
	Printers       []Printer     `json:"printers"`
	Presets        []Preset      `json:"presets"`
	Defaults       PrintSettings `json:"defaults"`
	Theme          string        `json:"theme"`
	TextSize       string        `json:"textSize,omitempty"` // normal | large | larger
}

type store struct {
	mu   sync.Mutex
	path string
	cfg  Config
	jobs []Job // live queue only: memory-only, never written to disk
}

func configDir() string {
	if x := os.Getenv("XDG_CONFIG_HOME"); x != "" {
		return filepath.Join(x, "printbridge")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config", "printbridge")
}

func loadStore() (*store, error) {
	dir := configDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	s := &store{path: filepath.Join(dir, "config.json")}
	s.cfg = Config{
		ConfigVersion: 1, Port: 8787, Defaults: defaultSettings(), Theme: "dark",
		Presets: []Preset{
			{ID: "preset-exam", Name: "Exam notes · B/W duplex", Settings: PrintSettings{Copies: 1, Collate: true, ColorMode: "monochrome", Duplex: "two-sided-long-edge", Media: "iso_a4_210x297mm", Quality: 3, Orientation: "portrait", Scaling: "fit", NumberUp: 1, ContentOptimize: "text"}},
			{ID: "preset-photo", Name: "Photo · glossy 4×6", Settings: PrintSettings{Copies: 1, Collate: true, ColorMode: "color", Duplex: "one-sided", Media: "na_index-4x6_4x6in", MediaType: "photographic-glossy", Quality: 5, Orientation: "portrait", Scaling: "fill", NumberUp: 1, ContentOptimize: "photo"}},
			{ID: "preset-handout", Name: "Handout · 2 pages/sheet", Settings: PrintSettings{Copies: 1, Collate: true, ColorMode: "monochrome", Duplex: "two-sided-long-edge", Media: "iso_a4_210x297mm", Quality: 4, Orientation: "portrait", Scaling: "fit", NumberUp: 2, ContentOptimize: "text-and-graphic"}},
		},
	}
	data, err := os.ReadFile(s.path)
	if err == nil {
		var loaded Config
		if json.Unmarshal(data, &loaded) == nil && loaded.ConfigVersion > 0 {
			s.cfg = loaded
			if s.cfg.Port == 0 {
				s.cfg.Port = 8787
			}
		}
	}
	// Never hand the UI null lists.
	if s.cfg.Printers == nil {
		s.cfg.Printers = []Printer{}
	}
	s.jobs = []Job{}
	// Privacy migration: rewrite config so any legacy retainFiles/jobs
	// fields (incl. old filenames) are erased from disk on upgrade.
	s.saveLocked()
	if s.cfg.Presets == nil {
		s.cfg.Presets = []Preset{}
	}
	return s, nil
}

func (s *store) saveLocked() {
	data, err := json.MarshalIndent(s.cfg, "", "  ")
	if err != nil {
		return
	}
	tmp := s.path + ".tmp"
	if os.WriteFile(tmp, data, 0o600) == nil {
		os.Rename(tmp, s.path)
	}
}

func (s *store) snapshot() Config {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cfg
}

func (s *store) update(fn func(*Config)) Config {
	s.mu.Lock()
	defer s.mu.Unlock()
	fn(&s.cfg)
	s.saveLocked()
	return s.cfg
}

func newID(prefix string) string {
	b := make([]byte, 6)
	rand.Read(b)
	return prefix + "-" + hex.EncodeToString(b)
}

func (s *store) upsertPrinter(p Printer) Printer {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, ex := range s.cfg.Printers {
		same := (p.ID != "" && ex.ID == p.ID) ||
			(p.Kind != "cups" && ex.Kind != "cups" && ex.Host == p.Host && ex.IP == p.IP && ex.Port == p.Port && ex.Resource == p.Resource && (p.Host != "" || p.IP != "")) ||
			(p.Kind == "cups" && ex.CUPSName == p.CUPSName && p.CUPSName != "")
		if same {
			p.ID = ex.ID
			if p.Name == "" {
				p.Name = ex.Name
			}
			s.cfg.Printers[i] = p
			s.saveLocked()
			return p
		}
	}
	if p.ID == "" {
		p.ID = newID("printer")
	}
	s.cfg.Printers = append(s.cfg.Printers, p)
	if s.cfg.DefaultPrinter == "" && !p.Virtual {
		s.cfg.DefaultPrinter = p.ID
	}
	s.saveLocked()
	return p
}

func (s *store) printerByID(id string) (Printer, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, p := range s.cfg.Printers {
		if p.ID == id {
			return p, true
		}
	}
	return Printer{}, false
}

// pruneJobsLocked deletes print history older than 1 hour.
func (s *store) pruneJobsLocked(now time.Time) {
	kept := s.jobs[:0]
	for _, j := range s.jobs {
		if now.Sub(j.CreatedAt) < historyTTL {
			kept = append(kept, j)
		}
	}
	s.jobs = kept
}

func (s *store) addJob(j Job) Job {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneJobsLocked(time.Now())
	s.jobs = append([]Job{j}, s.jobs...)
	if len(s.jobs) > 100 {
		s.jobs = s.jobs[:100]
	}
	return j
}

func (s *store) updateJob(id string, fn func(*Job)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.jobs {
		if s.jobs[i].ID == id {
			fn(&s.jobs[i])
			s.jobs[i].UpdatedAt = time.Now()
			break
		}
	}
}

func (s *store) jobsSnapshot() []Job {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneJobsLocked(time.Now()) // history auto-deletes after 1 hour
	return append([]Job{}, s.jobs...)
}
func (s *store) clearJobs() { s.mu.Lock(); defer s.mu.Unlock(); s.jobs = []Job{} }
