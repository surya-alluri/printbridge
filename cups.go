package main

// CUPS integration: printers already set up on this Linux machine
// (USB or driver-based Canon queues) appear beside network printers.

import (
	"fmt"
	"os/exec"
	"strconv"
	"strings"
)

func cupsPrinters() []Printer {
	lpstat := lookPathAny("lpstat")
	if lpstat == "" {
		return nil
	}
	out, err := exec.Command(lpstat, "-p").Output()
	if err != nil {
		return nil
	}
	var printers []Printer
	for _, line := range strings.Split(string(out), "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 && fields[0] == "printer" {
			name := fields[1]
			printers = append(printers, Printer{
				ID: "cups-" + name, Name: name, Kind: "cups", CUPSName: name,
				Model: "CUPS queue on this computer", Virtual: isVirtualQueue(name),
			})
		}
	}
	return printers
}

// isVirtualQueue reports whether a CUPS queue is a virtual/PDF printer
// rather than real hardware (Boomaga, cups-pdf, ...). The UI hides these
// by default so people only see printers that put ink on paper.
func isVirtualQueue(name string) bool {
	n := strings.ToLower(name)
	for _, v := range []string{"boomaga", "pdf", "virtual", "print-to-file", "print_to_file"} {
		if strings.Contains(n, v) {
			return true
		}
	}
	return false
}

func cupsAvailable() bool {
	return lookPathAny("lpstat") != "" && lookPathAny("lp") != ""
}

func printViaCUPS(req printRequest) (string, error) {
	lp := lookPathAny("lp")
	if lp == "" {
		return "", fmt.Errorf("CUPS is not installed on this computer")
	}
	// Normalise to PDF/images first so text/office work through CUPS too.
	pdfPath, images, cleanup, err := normaliseInputs(req)
	if err != nil {
		return "", err
	}
	defer cleanup()
	args := cupsArgs(req, pdfPath != "")
	if pdfPath != "" {
		args = append(args, pdfPath)
	} else {
		// Images: hand original files to CUPS (its filters compose pages).
		_ = images
		for _, f := range req.Files {
			args = append(args, f.Path)
		}
	}
	out, err := exec.Command(lp, args...).CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("CUPS rejected the job: %s", strings.TrimSpace(string(out)))
	}
	return "Sent through CUPS queue " + req.Printer.CUPSName, nil
}

func cupsPrinterStatus(name string) string {
	lpstat := lookPathAny("lpstat")
	if lpstat == "" {
		return "unknown"
	}
	out, err := exec.Command(lpstat, "-p", name).Output()
	if err != nil {
		return "unknown"
	}
	s := string(out)
	switch {
	case strings.Contains(s, "is idle"):
		return "idle"
	case strings.Contains(s, "now printing"):
		return "printing"
	case strings.Contains(s, "disabled"):
		return "stopped"
	default:
		return "unknown"
	}
}

func cancelCUPSJobs(name string) error {
	cancel := lookPathAny("cancel")
	if cancel == "" {
		return fmt.Errorf("CUPS cancel command not found")
	}
	out, err := exec.Command(cancel, "-a", name).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s", strings.TrimSpace(string(out)))
	}
	return nil
}

// cupsArgs builds the lp command arguments. Every option gets its own
// -o flag: comma-joining them into one -o makes CUPS drop values
// (page-ranges included), which printed whole documents instead of
// the selected pages.
func cupsArgs(req printRequest, isPDF bool) []string {
	s := req.Settings
	args := []string{"-d", req.Printer.CUPSName, "-t", req.JobName}
	if s.Copies > 1 {
		args = append(args, "-n", strconv.Itoa(s.Copies))
	}
	addOpt := func(opt string) { args = append(args, "-o", opt) }
	if s.Duplex != "" {
		addOpt("sides=" + s.Duplex)
	}
	if s.ColorMode == "monochrome" {
		addOpt("print-color-mode=monochrome")
	} else if s.ColorMode == "color" {
		addOpt("print-color-mode=color")
	}
	if s.Media != "" {
		addOpt("media=" + s.Media)
	}
	if s.PageRange != "" && isPDF {
		// Canonicalise ("2" stays "2", "1-3, 5" -> "1-3,5") so exactly
		// the requested pages print.
		if canon := canonicalPageRange(s.PageRange); canon != "" {
			addOpt("page-ranges=" + canon)
		}
	}
	if s.NumberUp > 1 {
		addOpt("number-up=" + strconv.Itoa(s.NumberUp))
	}
	if s.Orientation == "landscape" {
		addOpt("orientation-requested=4")
	}
	if s.Reverse {
		addOpt("outputorder=reverse")
	}
	switch s.Quality {
	case 3:
		addOpt("print-quality=3")
	case 5:
		addOpt("print-quality=5")
	}
	return args
}

// canonicalPageRange normalises a page range string, or "" if invalid.
func canonicalPageRange(r string) string {
	pages := parsePageRange(r, 0)
	if len(pages) == 0 {
		return ""
	}
	var parts []string
	start, prev := pages[0], pages[0]
	flush := func() {
		if start == prev {
			parts = append(parts, strconv.Itoa(start))
		} else {
			parts = append(parts, strconv.Itoa(start)+"-"+strconv.Itoa(prev))
		}
	}
	for _, p := range pages[1:] {
		if p == prev+1 {
			prev = p
		} else {
			flush()
			start, prev = p, p
		}
	}
	flush()
	return strings.Join(parts, ",")
}

// cupsCapabilities reads what a CUPS queue actually supports (duplex,
// colour, paper) from lpoptions, so the UI never offers settings the
// printer cannot do — e.g. duplex on a single-sided Canon LBP6030w.
func cupsCapabilities(name string) Capabilities {
	caps := Capabilities{PageRanges: true}
	lpoptions := lookPathAny("lpoptions")
	if lpoptions == "" {
		return caps
	}
	out, err := exec.Command(lpoptions, "-p", name, "-l").Output()
	if err != nil {
		return caps
	}
	for _, line := range strings.Split(string(out), "\n") {
		// Format: "Duplex/Double-Sided Printing: *None DuplexNoTumble DuplexTumble"
		key, rest, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		option := strings.Split(key, "/")[0]
		var values []string
		for _, v := range strings.Fields(rest) {
			values = append(values, strings.TrimPrefix(v, "*"))
		}
		switch option {
		case "Duplex":
			caps.Sides = []string{"one-sided"}
			for _, v := range values {
				switch v {
				case "DuplexNoTumble":
					caps.Sides = append(caps.Sides, "two-sided-long-edge")
				case "DuplexTumble":
					caps.Sides = append(caps.Sides, "two-sided-short-edge")
				}
			}
		case "sides":
			caps.Sides = values
		case "ColorModel", "print-color-mode":
			caps.ColorModes = []string{"color", "monochrome"}
			for _, v := range values {
				if strings.EqualFold(v, "Gray") || strings.EqualFold(v, "monochrome") {
					caps.ColorModes = []string{"monochrome"}
				}
			}
		case "PageSize", "media":
			caps.Media = values
		}
	}
	if len(caps.Sides) == 0 {
		// No duplex option in the PPD at all: single-sided printer.
		caps.Sides = []string{"one-sided"}
	}
	return caps
}
