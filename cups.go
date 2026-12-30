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
				Model: "CUPS queue on this computer",
			})
		}
	}
	return printers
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
	s := req.Settings
	args := []string{"-d", req.Printer.CUPSName, "-t", req.JobName}
	if s.Copies > 1 {
		args = append(args, "-n", strconv.Itoa(s.Copies))
	}
	opts := []string{}
	if s.Duplex != "" {
		opts = append(opts, "sides="+s.Duplex)
	}
	if s.ColorMode == "monochrome" {
		opts = append(opts, "print-color-mode=monochrome")
	} else if s.ColorMode == "color" {
		opts = append(opts, "print-color-mode=color")
	}
	if s.Media != "" {
		opts = append(opts, "media="+s.Media)
	}
	if s.PageRange != "" && pdfPath != "" {
		opts = append(opts, "page-ranges="+s.PageRange)
	}
	if s.NumberUp > 1 {
		opts = append(opts, "number-up="+strconv.Itoa(s.NumberUp))
	}
	if s.Orientation == "landscape" {
		opts = append(opts, "orientation-requested=4")
	}
	switch s.Quality {
	case 3:
		opts = append(opts, "print-quality=3")
	case 5:
		opts = append(opts, "print-quality=5")
	}
	if len(opts) > 0 {
		args = append(args, "-o", strings.Join(opts, ","))
	}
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
