package main

// Page previews: the UI shows every page as a thumbnail and a large
// preview of the selected page, so users see exactly what will print
// and can tap pages to print only those.

import (
	"fmt"
	"image"
	"image/jpeg"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

var previewMu sync.Mutex

// deleteUploadFiles removes temp upload + preview artefacts. Original
// local files (outside temp) are never touched.
func deleteUploadFiles(token string, files []uploadedFile) {
	previewMu.Lock()
	delete(previewPDFs, token)
	previewMu.Unlock()
	os.RemoveAll(filepath.Join(os.TempDir(), "printbridge-preview-"+token))
	if len(files) > 0 && strings.HasPrefix(files[0].Path, os.TempDir()) {
		os.RemoveAll(filepath.Dir(files[0].Path))
	}
}

var previewPDFs = map[string]string{} // upload token -> converted PDF path

// previewPDFPath returns a PDF for previewing the upload, converting
// text/office files once and caching the result.
func previewPDFPath(token string, f uploadedFile) (string, error) {
	if f.Kind == "pdf" {
		return f.Path, nil
	}
	previewMu.Lock()
	defer previewMu.Unlock()
	if p, ok := previewPDFs[token]; ok {
		return p, nil
	}
	dir := filepath.Join(os.TempDir(), "printbridge-preview-"+token)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	var pdfPath string
	switch f.Kind {
	case "text":
		data, err := os.ReadFile(f.Path)
		if err != nil {
			return "", err
		}
		pdfPath = filepath.Join(dir, "preview.pdf")
		if err := os.WriteFile(pdfPath, textToPDF(string(data), f.Name), 0o600); err != nil {
			return "", err
		}
	case "office", "html":
		p, err := convertOfficeToPDF(f.Path, dir)
		if err != nil {
			return "", err
		}
		pdfPath = p
	default:
		return "", fmt.Errorf("no preview for %s files", f.Kind)
	}
	previewPDFs[token] = pdfPath
	return pdfPath, nil
}

func (s *server) handlePreview(w http.ResponseWriter, r *http.Request) {
	token := r.URL.Query().Get("token")
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if page < 1 {
		page = 1
	}
	thumb := r.URL.Query().Get("thumb") == "1"
	s.mu.Lock()
	files, ok := s.uploads[token]
	s.mu.Unlock()
	if !ok || len(files) == 0 {
		writeErr(w, 404, fmt.Errorf("file expired — select it again"))
		return
	}
	// Multiple photos: page N previews photo N.
	f := files[0]
	if len(files) > 1 {
		if page > len(files) {
			writeErr(w, 404, fmt.Errorf("no such page"))
			return
		}
		f = files[page-1]
	}
	if f.Kind == "image" {
		img, err := decodeImageFile(f.Path)
		if err != nil {
			writeErr(w, 500, err)
			return
		}
		maxW := 1000
		if thumb {
			maxW = 300
		}
		img = resizeToWidth(img, maxW)
		w.Header().Set("Content-Type", "image/jpeg")
		w.Header().Set("Cache-Control", "no-store")
		jpeg.Encode(w, img, &jpeg.Options{Quality: 82})
		return
	}
	pdfPath, err := previewPDFPath(token, f)
	if err != nil {
		writeErr(w, 501, err)
		return
	}
	if total := pdfPageCount(pdfPath); total > 0 && page > total {
		writeErr(w, 404, fmt.Errorf("no such page"))
		return
	}
	tool := lookPathAny("pdftoppm")
	if tool == "" {
		writeErr(w, 501, fmt.Errorf("install poppler-utils for page previews"))
		return
	}
	dpi := 110
	if thumb {
		dpi = 42
	}
	dir := filepath.Join(os.TempDir(), "printbridge-preview-"+token)
	os.MkdirAll(dir, 0o700)
	kind := "large"
	if thumb {
		kind = "thumb"
	}
	outBase := filepath.Join(dir, fmt.Sprintf("%s-%d", kind, page))
	outFile := outBase + ".jpg"
	if _, err := os.Stat(outFile); err != nil {
		cmd := exec.Command(tool, "-jpeg", "-jpegopt", "quality=82",
			"-r", strconv.Itoa(dpi),
			"-f", strconv.Itoa(page), "-l", strconv.Itoa(page),
			"-singlefile", pdfPath, outBase)
		if out, err := cmd.CombinedOutput(); err != nil {
			writeErr(w, 500, fmt.Errorf("preview render failed: %s", strings.TrimSpace(string(out))))
			return
		}
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "no-store")
	http.ServeFile(w, r, outFile)
}

// resizeToWidth downscales an image with nearest-neighbour sampling;
// previews do not need print quality.
func resizeToWidth(img image.Image, maxW int) image.Image {
	b := img.Bounds()
	if b.Dx() <= maxW {
		return img
	}
	scale := float64(maxW) / float64(b.Dx())
	newH := int(float64(b.Dy()) * scale)
	if newH < 1 {
		newH = 1
	}
	dst := image.NewRGBA(image.Rect(0, 0, maxW, newH))
	for y := 0; y < newH; y++ {
		sy := b.Min.Y + int(float64(y)/scale)
		for x := 0; x < maxW; x++ {
			sx := b.Min.X + int(float64(x)/scale)
			dst.Set(x, y, img.At(sx, sy))
		}
	}
	return dst
}
