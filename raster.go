package main

// URF (Apple Raster) and PWG Raster encoders + image page composition.
// Used when a printer does not accept PDF directly (many Canon inkjets).
// Rows are PackBits-encoded literal-only, which every decoder accepts,
// and streamed row by row so a full page is never held compressed in RAM.

import (
	"bufio"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"io"
	"math"
)

// paperSizes maps IPP media keywords to millimetres (width x height).
var paperSizes = map[string][2]float64{
	"iso_a4_210x297mm":         {210, 297},
	"iso_a5_148x210mm":         {148, 210},
	"iso_a6_105x148mm":         {105, 148},
	"iso_a3_297x420mm":         {297, 420},
	"na_letter_8.5x11in":       {215.9, 279.4},
	"na_legal_8.5x14in":        {215.9, 355.6},
	"na_executive_7.25x10.5in": {184.2, 266.7},
	"oe_photo-l_3.5x5in":       {88.9, 127},
	"na_index-4x6_4x6in":       {101.6, 152.4},
	"oe_photo-2l_5x7in":        {127, 177.8},
	"jpn_hagaki_100x148mm":     {100, 148},
	"iso_b5_176x250mm":         {176, 250},
	"na_govt-letter_8x10in":    {203.2, 254},
}

func paperMM(media string) (float64, float64) {
	if s, ok := paperSizes[media]; ok {
		return s[0], s[1]
	}
	// Try to parse dimensions out of the keyword, e.g. custom_100x150mm
	var w, h float64
	for i := 0; i < len(media); i++ {
		if media[i] >= '0' && media[i] <= '9' {
			if _, err := fmt.Sscanf(media[i:], "%fx%fmm", &w, &h); err == nil && w > 0 && h > 0 {
				return w, h
			}
			break
		}
	}
	return 210, 297 // A4 default
}

// pageImage is an RGBA page ready to encode.
type pageImage struct {
	Img  *image.RGBA
	DPI  int
	Mono bool
}

// composePage fits (or fills) src onto a paper-sized white page.
func composePage(src image.Image, media string, dpi int, landscape bool, scaling string, mono bool, rotate int) *pageImage {
	if rotate == 90 || rotate == 180 || rotate == 270 {
		src = rotateImage(src, rotate)
	}
	wmm, hmm := paperMM(media)
	if landscape {
		wmm, hmm = hmm, wmm
	}
	pw := int(math.Round(wmm / 25.4 * float64(dpi)))
	ph := int(math.Round(hmm / 25.4 * float64(dpi)))
	page := image.NewRGBA(image.Rect(0, 0, pw, ph))
	for i := range page.Pix {
		page.Pix[i] = 0xFF
	}
	margin := int(5.0 / 25.4 * float64(dpi)) // 5 mm
	if scaling == "fill" {
		margin = 0
	}
	availW, availH := pw-2*margin, ph-2*margin
	sb := src.Bounds()
	sw, sh := sb.Dx(), sb.Dy()
	if sw == 0 || sh == 0 {
		return &pageImage{Img: page, DPI: dpi, Mono: mono}
	}
	scale := math.Min(float64(availW)/float64(sw), float64(availH)/float64(sh))
	if scaling == "fill" {
		scale = math.Max(float64(pw)/float64(sw), float64(ph)/float64(sh))
	} else if scaling == "none" {
		scale = float64(dpi) / 300.0 // treat source as 300 dpi
		if float64(sw)*scale > float64(availW) || float64(sh)*scale > float64(availH) {
			scale = math.Min(float64(availW)/float64(sw), float64(availH)/float64(sh))
		}
	}
	dw, dh := int(float64(sw)*scale), int(float64(sh)*scale)
	ox, oy := (pw-dw)/2, (ph-dh)/2
	blitScaled(page, src, ox, oy, dw, dh, mono)
	return &pageImage{Img: page, DPI: dpi, Mono: mono}
}

// composeGrid lays several images on one page (photos per sheet).
func composeGrid(srcs []image.Image, media string, dpi int, landscape bool, mono bool) *pageImage {
	wmm, hmm := paperMM(media)
	if landscape {
		wmm, hmm = hmm, wmm
	}
	pw := int(math.Round(wmm / 25.4 * float64(dpi)))
	ph := int(math.Round(hmm / 25.4 * float64(dpi)))
	page := image.NewRGBA(image.Rect(0, 0, pw, ph))
	for i := range page.Pix {
		page.Pix[i] = 0xFF
	}
	n := len(srcs)
	cols := int(math.Ceil(math.Sqrt(float64(n))))
	rows := int(math.Ceil(float64(n) / float64(cols)))
	if landscape && cols < rows {
		cols, rows = rows, cols
	}
	margin := int(5.0 / 25.4 * float64(dpi))
	gap := int(3.0 / 25.4 * float64(dpi))
	cellW := (pw - 2*margin - (cols-1)*gap) / cols
	cellH := (ph - 2*margin - (rows-1)*gap) / rows
	for i, src := range srcs {
		cx := margin + (i%cols)*(cellW+gap)
		cy := margin + (i/cols)*(cellH+gap)
		sb := src.Bounds()
		scale := math.Min(float64(cellW)/float64(sb.Dx()), float64(cellH)/float64(sb.Dy()))
		dw, dh := int(float64(sb.Dx())*scale), int(float64(sb.Dy())*scale)
		blitScaled(page, src, cx+(cellW-dw)/2, cy+(cellH-dh)/2, dw, dh, mono)
	}
	return &pageImage{Img: page, DPI: dpi, Mono: mono}
}

func blitScaled(dst *image.RGBA, src image.Image, ox, oy, dw, dh int, mono bool) {
	sb := src.Bounds()
	db := dst.Bounds()
	for y := 0; y < dh; y++ {
		dy := oy + y
		if dy < db.Min.Y || dy >= db.Max.Y {
			continue
		}
		sy := sb.Min.Y + int(float64(y)/float64(dh)*float64(sb.Dy()))
		for x := 0; x < dw; x++ {
			dx := ox + x
			if dx < db.Min.X || dx >= db.Max.X {
				continue
			}
			sx := sb.Min.X + int(float64(x)/float64(dw)*float64(sb.Dx()))
			r, g, b, a := src.At(sx, sy).RGBA()
			// composite over white
			af := float64(a) / 65535.0
			rr := uint8((float64(r>>8)*af + 255*(1-af)))
			gg := uint8((float64(g>>8)*af + 255*(1-af)))
			bb := uint8((float64(b>>8)*af + 255*(1-af)))
			if mono {
				gray := uint8(0.2126*float64(rr) + 0.7152*float64(gg) + 0.0722*float64(bb))
				rr, gg, bb = gray, gray, gray
			}
			i := dst.PixOffset(dx, dy)
			dst.Pix[i], dst.Pix[i+1], dst.Pix[i+2], dst.Pix[i+3] = rr, gg, bb, 0xFF
		}
	}
}

func rotateImage(src image.Image, deg int) image.Image {
	sb := src.Bounds()
	w, h := sb.Dx(), sb.Dy()
	var dst *image.RGBA
	if deg == 180 {
		dst = image.NewRGBA(image.Rect(0, 0, w, h))
	} else {
		dst = image.NewRGBA(image.Rect(0, 0, h, w))
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := color.RGBAModel.Convert(src.At(sb.Min.X+x, sb.Min.Y+y)).(color.RGBA)
			switch deg {
			case 90:
				dst.SetRGBA(h-1-y, x, c)
			case 180:
				dst.SetRGBA(w-1-x, h-1-y, c)
			case 270:
				dst.SetRGBA(y, w-1-x, c)
			}
		}
	}
	return dst
}

// writePackBitsRow writes one row: repeat-count byte (0 = one row),
// then literal packets of up to 128 pixels.
func writePackBitsRow(w *bufio.Writer, row []byte, bytesPerPixel int) error {
	if err := w.WriteByte(0); err != nil {
		return err
	}
	pixels := len(row) / bytesPerPixel
	for done := 0; done < pixels; {
		n := pixels - done
		if n > 128 {
			n = 128
		}
		if err := w.WriteByte(byte(257 - n)); err != nil {
			return err
		}
		if _, err := w.Write(row[done*bytesPerPixel : (done+n)*bytesPerPixel]); err != nil {
			return err
		}
		done += n
	}
	return nil
}

func (p *pageImage) rowBytes(y int) []byte {
	b := p.Img.Bounds()
	w := b.Dx()
	if p.Mono {
		row := make([]byte, w)
		for x := 0; x < w; x++ {
			row[x] = p.Img.Pix[p.Img.PixOffset(b.Min.X+x, b.Min.Y+y)]
		}
		return row
	}
	row := make([]byte, w*3)
	for x := 0; x < w; x++ {
		i := p.Img.PixOffset(b.Min.X+x, b.Min.Y+y)
		copy(row[x*3:x*3+3], p.Img.Pix[i:i+3])
	}
	return row
}

// encodeURF writes pages as Apple Raster (image/urf).
func encodeURF(w io.Writer, pages []*pageImage, duplex string, quality int) error {
	bw := bufio.NewWriterSize(w, 64<<10)
	defer bw.Flush()
	if _, err := bw.WriteString("UNIRAST\x00"); err != nil {
		return err
	}
	if err := binary.Write(bw, binary.BigEndian, uint32(0)); err != nil { // 0 = streaming
		return err
	}
	duplexCode := byte(1)
	switch duplex {
	case "two-sided-short-edge":
		duplexCode = 2
	case "two-sided-long-edge":
		duplexCode = 3
	}
	for _, p := range pages {
		b := p.Img.Bounds()
		hdr := make([]byte, 32)
		if p.Mono {
			hdr[0] = 8 // bits per pixel
			hdr[1] = 0 // sGray
		} else {
			hdr[0] = 24 // bits per pixel
			hdr[1] = 1  // sRGB
		}
		hdr[2] = duplexCode
		hdr[3] = byte(quality) // 3 draft, 4 normal, 5 high
		binary.BigEndian.PutUint32(hdr[12:16], uint32(b.Dx()))
		binary.BigEndian.PutUint32(hdr[16:20], uint32(b.Dy()))
		binary.BigEndian.PutUint32(hdr[20:24], uint32(p.DPI))
		if _, err := bw.Write(hdr); err != nil {
			return err
		}
		bpp := 3
		if p.Mono {
			bpp = 1
		}
		for y := 0; y < b.Dy(); y++ {
			if err := writePackBitsRow(bw, p.rowBytes(y), bpp); err != nil {
				return err
			}
		}
	}
	return bw.Flush()
}

// encodePWG writes pages as PWG Raster (image/pwg-raster, "RaS2").
func encodePWG(w io.Writer, pages []*pageImage, duplex string, quality int, media string) error {
	bw := bufio.NewWriterSize(w, 64<<10)
	defer bw.Flush()
	if _, err := bw.WriteString("RaS2"); err != nil {
		return err
	}
	put32 := func(hdr []byte, off int, v uint32) {
		binary.BigEndian.PutUint32(hdr[off:off+4], v)
	}
	for _, p := range pages {
		b := p.Img.Bounds()
		hdr := make([]byte, 1796)
		copy(hdr[0:64], "PwgRaster")
		if duplex != "" && duplex != "one-sided" {
			put32(hdr, 272, 1) // cupsDuplex
		}
		put32(hdr, 276, uint32(p.DPI)) // HWResolution X
		put32(hdr, 280, uint32(p.DPI)) // HWResolution Y
		if duplex == "two-sided-short-edge" {
			put32(hdr, 368, 1) // cupsTumble
		}
		put32(hdr, 372, uint32(b.Dx())) // cupsWidth
		put32(hdr, 376, uint32(b.Dy())) // cupsHeight
		put32(hdr, 384, 8)              // cupsBitsPerColor
		numColors := uint32(3)
		colorSpace := uint32(19) // sRGB
		if p.Mono {
			numColors = 1
			colorSpace = 18 // sGray
		}
		put32(hdr, 388, numColors*8)              // cupsBitsPerPixel
		put32(hdr, 392, uint32(b.Dx())*numColors) // cupsBytesPerLine
		put32(hdr, 396, 0)                        // cupsColorOrder chunky
		put32(hdr, 400, colorSpace)               // cupsColorSpace
		put32(hdr, 420, numColors)                // cupsNumColors
		put32(hdr, 452, 0)                        // TotalPageCount (0 = unknown/streaming)
		put32(hdr, 484, uint32(quality))          // PrintQuality in cupsInteger area
		copy(hdr[1732:1732+64], media)            // cupsPageSizeName region (best effort)
		if _, err := bw.Write(hdr); err != nil {
			return err
		}
		bpp := 3
		if p.Mono {
			bpp = 1
		}
		for y := 0; y < b.Dy(); y++ {
			if err := writePackBitsRow(bw, p.rowBytes(y), bpp); err != nil {
				return err
			}
		}
	}
	return bw.Flush()
}

// boldenImage thickens dark strokes (text) by dilating dark pixels into
// their neighbours: each output pixel takes the darkest value in its
// 3x3 neighbourhood, per channel. White stays white, colours keep their
// hue, and printed text comes out visibly bolder and easier to read.
func boldenImage(src *image.RGBA) *image.RGBA {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	out := image.NewRGBA(b)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			r, g, bl := uint8(0xFF), uint8(0xFF), uint8(0xFF)
			for dy := -1; dy <= 1; dy++ {
				yy := y + dy
				if yy < 0 || yy >= h {
					continue
				}
				for dx := -1; dx <= 1; dx++ {
					xx := x + dx
					if xx < 0 || xx >= w {
						continue
					}
					i := src.PixOffset(b.Min.X+xx, b.Min.Y+yy)
					if src.Pix[i] < r {
						r = src.Pix[i]
					}
					if src.Pix[i+1] < g {
						g = src.Pix[i+1]
					}
					if src.Pix[i+2] < bl {
						bl = src.Pix[i+2]
					}
				}
			}
			o := out.PixOffset(b.Min.X+x, b.Min.Y+y)
			out.Pix[o], out.Pix[o+1], out.Pix[o+2], out.Pix[o+3] = r, g, bl, 0xFF
		}
	}
	return out
}

// boldenPages applies boldenImage to composed pages when requested.
func boldenPages(pages []*pageImage, bold bool) []*pageImage {
	if !bold {
		return pages
	}
	for _, p := range pages {
		p.Img = boldenImage(p.Img)
	}
	return pages
}
