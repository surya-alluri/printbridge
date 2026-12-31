package main

import (
	"bytes"
	"fmt"
	"image"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	_ "golang.org/x/image/bmp"
	_ "golang.org/x/image/tiff"
	_ "golang.org/x/image/webp"
)

func fileKind(name string, head []byte) string {
	ext := strings.ToLower(filepath.Ext(name))
	switch {
	case bytes.HasPrefix(head, []byte("%PDF")) || ext == ".pdf":
		return "pdf"
	case ext == ".jpg" || ext == ".jpeg" || ext == ".png" || ext == ".gif" ||
		ext == ".webp" || ext == ".bmp" || ext == ".tif" || ext == ".tiff":
		return "image"
	case ext == ".txt" || ext == ".md" || ext == ".log":
		return "text"
	case ext == ".doc" || ext == ".docx" || ext == ".xls" || ext == ".xlsx" ||
		ext == ".ppt" || ext == ".pptx" || ext == ".odt" || ext == ".ods" ||
		ext == ".odp" || ext == ".rtf" || ext == ".csv":
		return "office"
	case ext == ".html" || ext == ".htm":
		return "html"
	default:
		return "unknown"
	}
}

var pdfCountRe = regexp.MustCompile(`/Count\s+(\d+)`)
var pdfPageRe = regexp.MustCompile(`/Type\s*/Page[^s]`)

func pdfPageCount(path string) int {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	// Largest /Count in the file is normally the page tree root.
	best := 0
	for _, m := range pdfCountRe.FindAllSubmatch(data, -1) {
		if n, err := strconv.Atoi(string(m[1])); err == nil && n > best && n < 100000 {
			best = n
		}
	}
	if best > 0 {
		return best
	}
	return len(pdfPageRe.FindAll(data, -1))
}

func lookPathAny(names ...string) string {
	for _, n := range names {
		if p, err := exec.LookPath(n); err == nil {
			return p
		}
	}
	return ""
}

// renderPDFPages renders PDF pages to PNG images using whichever local
// renderer is installed. Returns page image paths in order.
// pageRange like "1-3,5" or "" for all.
func renderPDFPages(pdfPath, dir string, dpi int, pageRange string) ([]string, error) {
	pages := parsePageRange(pageRange, pdfPageCount(pdfPath))
	if tool := lookPathAny("pdftoppm"); tool != "" {
		args := []string{"-png", "-r", strconv.Itoa(dpi)}
		// pdftoppm takes a single -f/-l window; render all then filter,
		// simpler and correct for arbitrary ranges.
		args = append(args, pdfPath, filepath.Join(dir, "page"))
		cmd := exec.Command(tool, args...)
		if out, err := cmd.CombinedOutput(); err != nil {
			return nil, fmt.Errorf("pdftoppm failed: %s", strings.TrimSpace(string(out)))
		}
		return filterRendered(dir, pages)
	}
	if tool := lookPathAny("mutool"); tool != "" {
		cmd := exec.Command(tool, "draw", "-o", filepath.Join(dir, "page-%d.png"),
			"-r", strconv.Itoa(dpi), pdfPath)
		if out, err := cmd.CombinedOutput(); err != nil {
			return nil, fmt.Errorf("mutool failed: %s", strings.TrimSpace(string(out)))
		}
		return filterRendered(dir, pages)
	}
	if tool := lookPathAny("gs"); tool != "" {
		cmd := exec.Command(tool, "-dBATCH", "-dNOPAUSE", "-sDEVICE=png16m",
			"-r"+strconv.Itoa(dpi), "-sOutputFile="+filepath.Join(dir, "page-%03d.png"), pdfPath)
		if out, err := cmd.CombinedOutput(); err != nil {
			return nil, fmt.Errorf("ghostscript failed: %s", strings.TrimSpace(string(out)))
		}
		return filterRendered(dir, pages)
	}
	return nil, fmt.Errorf("no PDF renderer installed (install poppler-utils graphically from your Software store, or add this printer in CUPS so its driver renders)")
}

func filterRendered(dir string, pages []int) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var files []string
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "page") && strings.HasSuffix(e.Name(), ".png") {
			files = append(files, filepath.Join(dir, e.Name()))
		}
	}
	sort.Strings(files)
	if len(files) == 0 {
		return nil, fmt.Errorf("PDF renderer produced no pages")
	}
	if len(pages) == 0 {
		return files, nil
	}
	var out []string
	for _, p := range pages {
		if p >= 1 && p <= len(files) {
			out = append(out, files[p-1])
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("page range %v is outside this PDF (%d pages)", pages, len(files))
	}
	return out, nil
}

// parsePageRange turns "1-3,5" into [1 2 3 5]; empty/invalid = nil (all).
func parsePageRange(s string, total int) []int {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	seen := map[int]bool{}
	var out []int
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		if a, b, ok := strings.Cut(part, "-"); ok {
			lo, e1 := strconv.Atoi(strings.TrimSpace(a))
			hi, e2 := strconv.Atoi(strings.TrimSpace(b))
			if e1 != nil || e2 != nil {
				continue
			}
			if hi < lo {
				lo, hi = hi, lo
			}
			for p := lo; p <= hi && p-lo < 10000; p++ {
				if p >= 1 && !seen[p] {
					seen[p] = true
					out = append(out, p)
				}
			}
		} else if n, err := strconv.Atoi(part); err == nil && n >= 1 && !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	sort.Ints(out)
	return out
}

func decodeImageFile(path string) (image.Image, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	img, _, err := image.Decode(f)
	return img, err
}

// convertOfficeToPDF uses LibreOffice headless if installed (optional).
func convertOfficeToPDF(path, dir string) (string, error) {
	tool := lookPathAny("libreoffice", "soffice")
	if tool == "" {
		return "", fmt.Errorf("Office files need LibreOffice installed (free, in your Software store). PrintBridge never uploads your file to convert it")
	}
	cmd := exec.Command(tool, "--headless", "--norestore", "--convert-to", "pdf",
		"--outdir", dir, path)
	cmd.Env = append(os.Environ(), "HOME="+dir)
	if out, err := cmd.CombinedOutput(); err != nil {
		return "", fmt.Errorf("LibreOffice conversion failed: %s", strings.TrimSpace(string(out)))
	}
	base := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path)) + ".pdf"
	out := filepath.Join(dir, base)
	if _, err := os.Stat(out); err != nil {
		return "", fmt.Errorf("LibreOffice did not produce a PDF")
	}
	return out, nil
}

// textToPDF builds a simple, valid PDF from plain text (no dependencies).
func textToPDF(text, title string) []byte {
	lines := wrapText(text, 92)
	const linesPerPage = 52
	var pages [][]string
	for i := 0; i < len(lines) || i == 0; i += linesPerPage {
		end := i + linesPerPage
		if end > len(lines) {
			end = len(lines)
		}
		pages = append(pages, lines[i:end])
		if end >= len(lines) {
			break
		}
	}
	return buildPDF(pages, title)
}

func wrapText(text string, width int) []string {
	var out []string
	for _, raw := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		raw = strings.ReplaceAll(raw, "\t", "    ")
		for len([]rune(raw)) > width {
			r := []rune(raw)
			cut := width
			for cut > 0 && r[cut] != ' ' {
				cut--
			}
			if cut == 0 {
				cut = width
			}
			out = append(out, string(r[:cut]))
			raw = strings.TrimLeft(string(r[cut:]), " ")
		}
		out = append(out, raw)
	}
	return out
}

func pdfEscape(s string) string {
	s = strings.ReplaceAll(s, "\\", "\\\\")
	s = strings.ReplaceAll(s, "(", "\\(")
	s = strings.ReplaceAll(s, ")", "\\)")
	// Keep to Latin-1-ish printable range for the built-in Helvetica.
	var b strings.Builder
	for _, r := range s {
		if r >= 32 && r < 127 {
			b.WriteRune(r)
		} else if r == '—' || r == '–' {
			b.WriteByte('-')
		} else if r == '×' {
			b.WriteByte('x')
		} else if r == '·' || r == '•' {
			b.WriteByte('-')
		} else {
			b.WriteByte('?')
		}
	}
	return b.String()
}

// buildPDF creates an A4 PDF, one string slice per page, Helvetica.
func buildPDF(pages [][]string, title string) []byte {
	var buf bytes.Buffer
	offsets := []int{}
	writeObj := func(body string) int {
		offsets = append(offsets, buf.Len())
		n := len(offsets)
		fmt.Fprintf(&buf, "%d 0 obj\n%s\nendobj\n", n, body)
		return n
	}
	buf.WriteString("%PDF-1.4\n")
	// Reserve object numbers: 1 catalog, 2 pages, 3 font, then per page
	// a page object + content object.
	fontObj := 3
	pageObjs := make([]int, len(pages))
	contentObjs := make([]int, len(pages))
	next := 4
	for i := range pages {
		pageObjs[i] = next
		contentObjs[i] = next + 1
		next += 2
	}
	// We must write in order; build bodies first.
	bodies := map[int]string{}
	kids := make([]string, len(pages))
	for i, p := range pageObjs {
		kids[i] = fmt.Sprintf("%d 0 R", p)
	}
	bodies[1] = "<< /Type /Catalog /Pages 2 0 R >>"
	bodies[2] = fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", strings.Join(kids, " "), len(pages))
	bodies[fontObj] = "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>"
	for i, lines := range pages {
		bodies[pageObjs[i]] = fmt.Sprintf(
			"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 595 842] /Resources << /Font << /F1 %d 0 R >> >> /Contents %d 0 R >>",
			fontObj, contentObjs[i])
		var content strings.Builder
		content.WriteString("BT /F1 11 Tf 48 794 Td 14 TL\n")
		for _, line := range lines {
			fmt.Fprintf(&content, "(%s) Tj T*\n", pdfEscape(line))
		}
		content.WriteString("ET")
		stream := content.String()
		bodies[contentObjs[i]] = fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(stream), stream)
	}
	for n := 1; n < next; n++ {
		writeObj(bodies[n])
	}
	xrefPos := buf.Len()
	fmt.Fprintf(&buf, "xref\n0 %d\n0000000000 65535 f \n", next)
	for _, off := range offsets {
		fmt.Fprintf(&buf, "%010d 00000 n \n", off)
	}
	fmt.Fprintf(&buf, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", next, xrefPos)
	_ = title
	return buf.Bytes()
}

func testPagePDF(printerName string) []byte {
	lines := []string{
		"PrintBridge test page",
		"",
		"If you can read this, printing works.",
		"",
		"Printer: " + printerName,
		"",
		"No ads. No cloud. Your files stay on your network.",
		"PrintBridge is free and open source:",
		"github.com/surya-alluri/printbridge",
	}
	return buildPDF([][]string{lines}, "PrintBridge test page")
}

// pagesToPDF embeds page images as JPEGs in ONE PDF. Bold mode sends
// this single file to CUPS instead of many huge JPEGs in one job,
// which wedged some queues (imagetoraster failure + retry loop).
func pagesToPDF(pages []*pageImage) ([]byte, error) {
	var buf bytes.Buffer
	offsets := []int{}
	writeObj := func(body []byte) {
		offsets = append(offsets, buf.Len())
		fmt.Fprintf(&buf, "%d 0 obj\n", len(offsets))
		buf.Write(body)
		buf.WriteString("\nendobj\n")
	}
	buf.WriteString("%PDF-1.4\n")
	// 1 catalog, 2 pages, then per page: page, content, image.
	kids := make([]string, len(pages))
	for i := range pages {
		kids[i] = fmt.Sprintf("%d 0 R", 3+i*3)
	}
	bodies := map[int][]byte{}
	bodies[1] = []byte("<< /Type /Catalog /Pages 2 0 R >>")
	bodies[2] = []byte(fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", strings.Join(kids, " "), len(pages)))
	for i, p := range pages {
		var jpg bytes.Buffer
		if err := jpeg.Encode(&jpg, p.Img, &jpeg.Options{Quality: 92}); err != nil {
			return nil, err
		}
		b := p.Img.Bounds()
		w, h := b.Dx(), b.Dy()
		dpi := p.DPI
		if dpi <= 0 {
			dpi = 200
		}
		pw, ph := float64(w)*72/float64(dpi), float64(h)*72/float64(dpi)
		pageObj, contentObj, imgObj := 3+i*3, 4+i*3, 5+i*3
		bodies[pageObj] = []byte(fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 %.2f %.2f] /Resources << /XObject << /Im0 %d 0 R >> >> /Contents %d 0 R >>", pw, ph, imgObj, contentObj))
		content := fmt.Sprintf("q %.2f 0 0 %.2f 0 0 cm /Im0 Do Q", pw, ph)
		bodies[contentObj] = []byte(fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(content), content))
		cs := "/DeviceRGB" // jpeg.Encode always writes colour JPEG
		var img bytes.Buffer
		fmt.Fprintf(&img, "<< /Type /XObject /Subtype /Image /Width %d /Height %d /ColorSpace %s /BitsPerComponent 8 /Filter /DCTDecode /Length %d >>\nstream\n", w, h, cs, jpg.Len())
		img.Write(jpg.Bytes())
		img.WriteString("\nendstream")
		bodies[imgObj] = img.Bytes()
	}
	next := 3 + len(pages)*3
	for n := 1; n < next; n++ {
		writeObj(bodies[n])
	}
	xref := buf.Len()
	fmt.Fprintf(&buf, "xref\n0 %d\n0000000000 65535 f \n", next)
	for _, off := range offsets {
		fmt.Fprintf(&buf, "%010d 00000 n \n", off)
	}
	fmt.Fprintf(&buf, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", next, xref)
	return buf.Bytes(), nil
}
