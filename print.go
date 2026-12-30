package main

import (
	"bytes"
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// jobAttrsFromSettings builds IPP job attributes, gated on capabilities.
func jobAttrsFromSettings(s PrintSettings, caps *Capabilities) []ippAttr {
	var attrs []ippAttr
	add := func(a ippAttr) {
		if caps == nil || caps.jobAttr(a.Name) {
			attrs = append(attrs, a)
		}
	}
	copies := s.Copies
	if copies < 1 {
		copies = 1
	}
	if caps != nil && caps.CopiesMax > 0 && int32(copies) > caps.CopiesMax {
		copies = int(caps.CopiesMax)
	}
	add(intAttr("copies", tagInteger, int32(copies)))
	if s.Collate && copies > 1 {
		add(strAttr("multiple-document-handling", tagKeyword, "separate-documents-collated-copies"))
	}
	if s.Duplex != "" {
		add(strAttr("sides", tagKeyword, s.Duplex))
	}
	if s.ColorMode != "" {
		add(strAttr("print-color-mode", tagKeyword, s.ColorMode))
	}
	if s.Media != "" {
		// Prefer media-col when the printer supports it; media keyword is
		// the widely-supported fallback. Send keyword only to avoid
		// Canon firmware rejecting unknown collection members.
		add(strAttr("media", tagKeyword, s.Media))
	}
	if s.Quality >= 3 && s.Quality <= 5 {
		add(intAttr("print-quality", tagEnum, int32(s.Quality)))
	}
	switch s.Orientation {
	case "landscape":
		add(intAttr("orientation-requested", tagEnum, 4))
	case "portrait":
		add(intAttr("orientation-requested", tagEnum, 3))
	}
	if s.NumberUp > 1 {
		add(intAttr("number-up", tagInteger, int32(s.NumberUp)))
	}
	if s.Scaling != "" {
		scaling := s.Scaling
		if scaling == "fit" {
			scaling = "auto-fit"
		}
		add(strAttr("print-scaling", tagKeyword, scaling))
	}
	if s.ContentOptimize != "" && s.ContentOptimize != "auto" {
		add(strAttr("print-content-optimize", tagKeyword, s.ContentOptimize))
	}
	if s.PageRange != "" && caps != nil && caps.PageRanges {
		pages := parsePageRange(s.PageRange, 0)
		if len(pages) > 0 {
			// compress consecutive pages into ranges
			var ranges []ippValue
			start, prev := pages[0], pages[0]
			flush := func() {
				ranges = append(ranges, ippValue{Range: [2]int32{int32(start), int32(prev)}})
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
			add(ippAttr{Name: "page-ranges", Tag: tagRange, Values: ranges})
		}
	}
	return attrs
}

type printRequest struct {
	Printer  Printer
	Settings PrintSettings
	Files    []uploadedFile // 1+ files; images may be grouped
	JobName  string
}

type uploadedFile struct {
	Name string
	Path string
	Kind string
	Size int64
}

// executePrint runs the format ladder and sends the job. Returns a
// human-readable detail line and the IPP job id (0 for CUPS).
func executePrint(req printRequest) (string, int32, error) {
	if req.Printer.Kind == "cups" {
		detail, err := printViaCUPS(req)
		return detail, 0, err
	}
	target := req.Printer.target()
	status, err := target.getPrinterAttributes()
	if err != nil {
		return "", 0, fmt.Errorf("cannot reach printer %s: %w", req.Printer.Name, err)
	}
	caps := &status.Capabilities
	s := req.Settings

	// Normalise inputs to either a PDF path or a list of images.
	pdfPath, images, cleanup, err := normaliseInputs(req)
	if err != nil {
		return "", 0, err
	}
	defer cleanup()

	mono := s.ColorMode == "monochrome"
	landscape := s.Orientation == "landscape"
	dpi := dpiForQuality(s.Quality)

	// --- PDF input ---
	if pdfPath != "" {
		// Send the PDF untouched only when the printer can honour the
		// exact page selection itself. If the user picked specific
		// pages (or reverse order) and the printer cannot apply that,
		// render only those pages locally — never print extra pages.
		exactPages := s.PageRange == "" || caps.PageRanges
		if caps.supportsFormat("application/pdf") && exactPages && !s.Reverse && !s.BoldText {
			f, err := os.Open(pdfPath)
			if err != nil {
				return "", 0, err
			}
			defer f.Close()
			fi, _ := f.Stat()
			return sendIPPJob(target, req, caps, "application/pdf", f, fi.Size(),
				"PDF sent directly to printer")
		}
		// Printer cannot take PDF: render pages locally, encode raster.
		format := pickRasterFormat(caps)
		if format == "" && !caps.supportsFormat("image/jpeg") {
			return "", 0, fmt.Errorf("this printer accepts %s — none of which PrintBridge can produce for a PDF. Add the printer in CUPS (Settings → Printers) so its driver renders, then pick the CUPS queue in PrintBridge", strings.Join(caps.Formats, ", "))
		}
		dir, err := os.MkdirTemp("", "printbridge-render-")
		if err != nil {
			return "", 0, err
		}
		defer os.RemoveAll(dir)
		pageRange := s.PageRange
		if caps.PageRanges {
			pageRange = "" // printer applies ranges; but we render, so apply here instead
			pageRange = s.PageRange
		}
		rendered, err := renderPDFPages(pdfPath, dir, dpi, pageRange)
		if err != nil {
			return "", 0, err
		}
		if s.Reverse {
			reverseStrings(rendered)
		}
		// Page range already applied during rendering; don't send it again.
		s2 := s
		s2.PageRange = ""
		req2 := req
		req2.Settings = s2
		var pages []*pageImage
		for _, rp := range rendered {
			img, err := decodeImageFile(rp)
			if err != nil {
				return "", 0, err
			}
			// Rendered pages are already page-sized; compose to exact paper.
			pages = append(pages, composePage(img, s.Media, dpi, landscape, "fill", mono, 0))
		}
		pages = applyNumberUp(pages, s)
		return sendRaster(target, req2, caps, format, boldenPages(pages, s.BoldText))
	}

	// --- Image input ---
	if len(images) == 0 {
		return "", 0, fmt.Errorf("nothing to print")
	}
	// Single JPEG + printer accepts JPEG + no layout changes: send as-is.
	if len(images) == 1 && caps.supportsFormat("image/jpeg") && s.NumberUp <= 1 && s.Rotate == 0 && !s.BoldText {
		if strings.HasSuffix(strings.ToLower(req.Files[0].Name), ".jpg") ||
			strings.HasSuffix(strings.ToLower(req.Files[0].Name), ".jpeg") {
			f, err := os.Open(req.Files[0].Path)
			if err == nil {
				defer f.Close()
				fi, _ := f.Stat()
				return sendIPPJob(target, req, caps, "image/jpeg", f, fi.Size(),
					"Photo sent directly to printer")
			}
		}
	}
	format := pickRasterFormat(caps)
	if format == "" {
		if caps.supportsFormat("image/jpeg") {
			// Compose page, encode JPEG.
			page := composeImages(images, s, dpi, landscape, mono)
			if s.BoldText {
				page.Img = boldenImage(page.Img)
			}
			var buf bytes.Buffer
			if err := jpeg.Encode(&buf, page.Img, &jpeg.Options{Quality: 92}); err != nil {
				return "", 0, err
			}
			return sendIPPJob(target, req, caps, "image/jpeg", &buf, int64(buf.Len()),
				"Photo composed and sent as JPEG")
		}
		if caps.supportsFormat("application/pdf") {
			// Wrap image page(s) into a PDF via JPEG embedding is complex;
			// render to a simple PDF using text path is wrong for photos.
			// Fall through to a clear error.
			return "", 0, fmt.Errorf("this printer only accepts PDF; add it in CUPS so its driver handles photos, then pick the CUPS queue")
		}
		return "", 0, fmt.Errorf("this printer accepts %s — PrintBridge cannot produce those formats yet", strings.Join(caps.Formats, ", "))
	}
	var pages []*pageImage
	if len(images) > 1 && s.NumberUp > 1 {
		per := s.NumberUp
		for i := 0; i < len(images); i += per {
			end := i + per
			if end > len(images) {
				end = len(images)
			}
			pages = append(pages, composeGrid(images[i:end], s.Media, dpi, landscape, mono))
		}
		s2 := s
		s2.NumberUp = 1 // already composed
		req.Settings = s2
	} else {
		for _, img := range images {
			pages = append(pages, composePage(img, s.Media, dpi, landscape, s.Scaling, mono, s.Rotate))
		}
	}
	if s.Reverse {
		reversePages(pages)
	}
	return sendRaster(target, req, caps, format, boldenPages(pages, s.BoldText))
}

func composeImages(images []image.Image, s PrintSettings, dpi int, landscape, mono bool) *pageImage {
	if len(images) > 1 {
		return composeGrid(images, s.Media, dpi, landscape, mono)
	}
	return composePage(images[0], s.Media, dpi, landscape, s.Scaling, mono, s.Rotate)
}

func applyNumberUp(pages []*pageImage, s PrintSettings) []*pageImage {
	// IPP number-up is sent as a job attribute when supported; client-side
	// imposition of rendered pages is a roadmap item. Keep pages as-is.
	return pages
}

func pickRasterFormat(caps *Capabilities) string {
	if caps.supportsFormat("image/urf") {
		return "image/urf"
	}
	if caps.supportsFormat("image/pwg-raster") {
		return "image/pwg-raster"
	}
	return ""
}

func dpiForQuality(q int) int {
	switch q {
	case 3:
		return 200
	case 5:
		return 600
	default:
		return 300
	}
}

func sendRaster(target ippTarget, req printRequest, caps *Capabilities, format string, pages []*pageImage) (string, int32, error) {
	s := req.Settings
	// Stream through a pipe so the whole raster is never in RAM.
	pr, pw := io.Pipe()
	go func() {
		var err error
		if format == "image/urf" {
			err = encodeURF(pw, pages, s.Duplex, s.Quality)
		} else {
			err = encodePWG(pw, pages, s.Duplex, s.Quality, s.Media)
		}
		pw.CloseWithError(err)
	}()
	detail := fmt.Sprintf("%d page(s) rendered locally, sent as %s", len(pages), format)
	return sendIPPJob(target, req, caps, format, pr, -1, detail)
}

func sendIPPJob(target ippTarget, req printRequest, caps *Capabilities, format string, doc io.Reader, docLen int64, detail string) (string, int32, error) {
	opAttrs := []ippAttr{
		strAttr("job-name", tagName, req.JobName),
		strAttr("document-format", tagMime, format),
		boolAttr("ipp-attribute-fidelity", false),
	}
	jobAttrs := jobAttrsFromSettings(req.Settings, caps)
	resp, err := target.do(opPrintJob, opAttrs, jobAttrs, doc, docLen)
	if err != nil {
		return "", 0, err
	}
	jobID := resp.integer("job-id")
	// Surface settings the printer silently dropped.
	var dropped []string
	for _, g := range resp.Groups {
		for name := range g {
			// unsupported group attributes echo back; we cannot reliably
			// distinguish group type here, so only report status message.
			_ = name
		}
	}
	if msg := resp.str("status-message"); msg != "" && !strings.Contains(strings.ToLower(msg), "success") {
		dropped = append(dropped, msg)
	}
	if len(dropped) > 0 {
		detail += " (" + strings.Join(dropped, "; ") + ")"
	}
	return detail, jobID, nil
}

// normaliseInputs converts uploads to a PDF path OR decoded images.
func normaliseInputs(req printRequest) (pdfPath string, images []image.Image, cleanup func(), err error) {
	cleanup = func() {}
	if len(req.Files) == 0 {
		return "", nil, cleanup, fmt.Errorf("no file selected")
	}
	// Multiple files: only images can be grouped into one job.
	if len(req.Files) > 1 {
		for _, f := range req.Files {
			if f.Kind != "image" {
				return "", nil, cleanup, fmt.Errorf("print one document at a time, or select multiple photos to group them")
			}
			img, err := decodeImageFile(f.Path)
			if err != nil {
				return "", nil, cleanup, fmt.Errorf("cannot read %s: %w", f.Name, err)
			}
			images = append(images, img)
		}
		return "", images, cleanup, nil
	}
	f := req.Files[0]
	switch f.Kind {
	case "pdf":
		return f.Path, nil, cleanup, nil
	case "image":
		img, err := decodeImageFile(f.Path)
		if err != nil {
			return "", nil, cleanup, fmt.Errorf("cannot read image %s: %w", f.Name, err)
		}
		return "", []image.Image{img}, cleanup, nil
	case "text":
		data, err := os.ReadFile(f.Path)
		if err != nil {
			return "", nil, cleanup, err
		}
		dir, err := os.MkdirTemp("", "printbridge-text-")
		if err != nil {
			return "", nil, cleanup, err
		}
		cleanup = func() { os.RemoveAll(dir) }
		p := filepath.Join(dir, "document.pdf")
		if err := os.WriteFile(p, textToPDF(string(data), f.Name), 0o600); err != nil {
			return "", nil, cleanup, err
		}
		return p, nil, cleanup, nil
	case "office", "html":
		dir, err := os.MkdirTemp("", "printbridge-office-")
		if err != nil {
			return "", nil, cleanup, err
		}
		cleanup = func() { os.RemoveAll(dir) }
		p, err := convertOfficeToPDF(f.Path, dir)
		if err != nil {
			return "", nil, cleanup, err
		}
		return p, nil, cleanup, nil
	default:
		return "", nil, cleanup, fmt.Errorf("unsupported file type: %s (supported: PDF, JPG, PNG, GIF, WEBP, BMP, TIFF, TXT, and Office files if LibreOffice is installed)", f.Name)
	}
}

func reverseStrings(s []string) {
	for i, j := 0, len(s)-1; i < j; i, j = i+1, j-1 {
		s[i], s[j] = s[j], s[i]
	}
}
func reversePages(s []*pageImage) {
	for i, j := 0, len(s)-1; i < j; i, j = i+1, j-1 {
		s[i], s[j] = s[j], s[i]
	}
}

// cancelIPPJob asks the printer to cancel a job.
func cancelIPPJob(p Printer, jobID int32) error {
	if jobID == 0 {
		return fmt.Errorf("no printer job id to cancel")
	}
	_, err := p.target().do(opCancelJob, []ippAttr{
		intAttr("job-id", tagInteger, jobID),
	}, nil, nil, 0)
	return err
}

// ippJobState polls one job: returns state text.
func ippJobState(p Printer, jobID int32) (string, error) {
	resp, err := p.target().do(opGetJobAttributes, []ippAttr{
		intAttr("job-id", tagInteger, jobID),
		strAttr("requested-attributes", tagKeyword, "job-state", "job-state-reasons", "job-media-sheets-completed"),
	}, nil, nil, 0)
	if err != nil {
		return "", err
	}
	switch resp.integer("job-state") {
	case 3:
		return "queued", nil
	case 4:
		return "held", nil
	case 5:
		return "printing", nil
	case 6:
		return "stopped", nil
	case 7:
		return "cancelled", nil
	case 8:
		return "failed", nil
	case 9:
		return "done", nil
	default:
		return "unknown", nil
	}
}

var _ = strconv.Itoa
