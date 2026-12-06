// Package pdfkit writes small, dependency-free PDF documents: A4 pages with
// filled shapes, lines, Helvetica text (measured, so it can be aligned and
// wrapped) and embedded JPEG photos. Coordinates are in points measured from
// the top-left corner of the page, which is easier to lay out than PDF's
// bottom-left origin.
package pdfkit

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
	"time"
)

// A4 page size in points.
const (
	PageWidth  = 595.28
	PageHeight = 841.89
)

// Font selects one of the two standard fonts every PDF reader ships with.
type Font int

const (
	Regular Font = iota
	Bold
)

// Color is an RGB color with 0-255 channels.
type Color struct{ R, G, B uint8 }

// Hex parses "#RRGGBB". Invalid input returns black.
func Hex(s string) Color {
	s = strings.TrimPrefix(s, "#")
	var c Color
	if len(s) != 6 {
		return c
	}
	_, _ = fmt.Sscanf(s, "%02x%02x%02x", &c.R, &c.G, &c.B)
	return c
}

func (c Color) ops() string {
	return fmt.Sprintf("%.3f %.3f %.3f", float64(c.R)/255, float64(c.G)/255, float64(c.B)/255)
}

// Align controls horizontal text placement relative to x.
type Align int

const (
	Left Align = iota
	Center
	Right
)

type image struct {
	name          string
	data          []byte
	width, height int
	gray          bool
}

// Page is one page of drawing operations.
type Page struct {
	doc *Document
	buf bytes.Buffer
}

// Document collects pages and images and serializes them to PDF bytes.
type Document struct {
	Title   string
	Author  string
	Subject string
	pages   []*Page
	images  []*image
}

// New returns an empty document.
func New() *Document { return &Document{} }

// AddPage appends a blank A4 page and returns it.
func (d *Document) AddPage() *Page {
	p := &Page{doc: d}
	d.pages = append(d.pages, p)
	return p
}

// Pages returns the pages added so far, in order.
func (d *Document) Pages() []*Page { return d.pages }

// AddJPEG registers a JPEG for drawing and returns its name, plus its pixel
// size so callers can keep the aspect ratio. Progressive and baseline JPEGs
// in RGB or grayscale are supported; CMYK and anything else is rejected.
func (d *Document) AddJPEG(data []byte) (string, int, int, error) {
	w, h, comps, err := jpegInfo(data)
	if err != nil {
		return "", 0, 0, err
	}
	if comps != 1 && comps != 3 {
		return "", 0, 0, errors.New("pdfkit: only RGB or grayscale JPEGs are supported")
	}
	img := &image{name: fmt.Sprintf("Im%d", len(d.images)+1), data: data, width: w, height: h, gray: comps == 1}
	d.images = append(d.images, img)
	return img.name, w, h, nil
}

func y(top float64) float64 { return PageHeight - top }

// Rect fills a rectangle whose top-left corner is (x, top).
func (p *Page) Rect(x, top, w, h float64, fill Color) {
	fmt.Fprintf(&p.buf, "%s rg %.2f %.2f %.2f %.2f re f\n", fill.ops(), x, y(top+h), w, h)
}

// RoundRect fills a rectangle with rounded corners of radius r.
func (p *Page) RoundRect(x, top, w, h, r float64, fill Color) {
	p.roundPath(x, top, w, h, r)
	fmt.Fprintf(&p.buf, "%s rg f\n", fill.ops())
}

// RoundRectStroke outlines a rounded rectangle.
func (p *Page) RoundRectStroke(x, top, w, h, r, lineWidth float64, stroke Color) {
	p.roundPath(x, top, w, h, r)
	fmt.Fprintf(&p.buf, "%s RG %.2f w S\n", stroke.ops(), lineWidth)
}

func (p *Page) roundPath(x, top, w, h, r float64) {
	if r*2 > w {
		r = w / 2
	}
	if r*2 > h {
		r = h / 2
	}
	const k = 0.5523 // bezier control offset for a quarter circle
	x0, y0 := x, y(top+h)
	x1, y1 := x+w, y(top)
	b := &p.buf
	fmt.Fprintf(b, "%.2f %.2f m\n", x0+r, y0)
	fmt.Fprintf(b, "%.2f %.2f l\n", x1-r, y0)
	fmt.Fprintf(b, "%.2f %.2f %.2f %.2f %.2f %.2f c\n", x1-r+r*k, y0, x1, y0+r-r*k, x1, y0+r)
	fmt.Fprintf(b, "%.2f %.2f l\n", x1, y1-r)
	fmt.Fprintf(b, "%.2f %.2f %.2f %.2f %.2f %.2f c\n", x1, y1-r+r*k, x1-r+r*k, y1, x1-r, y1)
	fmt.Fprintf(b, "%.2f %.2f l\n", x0+r, y1)
	fmt.Fprintf(b, "%.2f %.2f %.2f %.2f %.2f %.2f c\n", x0+r-r*k, y1, x0, y1-r+r*k, x0, y1-r)
	fmt.Fprintf(b, "%.2f %.2f l\n", x0, y0+r)
	fmt.Fprintf(b, "%.2f %.2f %.2f %.2f %.2f %.2f c h\n", x0, y0+r-r*k, x0+r-r*k, y0, x0+r, y0)
}

// Circle fills a circle centered at (cx, cy).
func (p *Page) Circle(cx, cy, r float64, fill Color) {
	p.RoundRect(cx-r, cy-r, 2*r, 2*r, r, fill)
}

// Line strokes a straight line.
func (p *Page) Line(x1, top1, x2, top2, width float64, c Color) {
	fmt.Fprintf(&p.buf, "%s RG %.2f w %.2f %.2f m %.2f %.2f l S\n", c.ops(), width, x1, y(top1), x2, y(top2))
}

// Text draws a single line of text. baseline is the distance from the top of
// the page to the text baseline.
func (p *Page) Text(x, baseline float64, f Font, size float64, c Color, align Align, s string) {
	enc := encode(s)
	switch align {
	case Center:
		x -= measure(enc, f, size) / 2
	case Right:
		x -= measure(enc, f, size)
	}
	fmt.Fprintf(&p.buf, "BT %s rg /F%d %.2f Tf %.2f %.2f Td (%s) Tj ET\n", c.ops(), int(f)+1, size, x, y(baseline), escape(enc))
}

// Image draws a registered image scaled into the box at (x, top).
func (p *Page) Image(name string, x, top, w, h float64) {
	fmt.Fprintf(&p.buf, "q %.2f 0 0 %.2f %.2f %.2f cm /%s Do Q\n", w, h, x, y(top+h), name)
}

// ClipRoundRect clips subsequent drawing until Restore to a rounded box.
func (p *Page) ClipRoundRect(x, top, w, h, r float64) {
	p.buf.WriteString("q\n")
	p.roundPath(x, top, w, h, r)
	p.buf.WriteString("W n\n")
}

// Restore ends a clip started with ClipRoundRect.
func (p *Page) Restore() { p.buf.WriteString("Q\n") }

// Width returns the rendered width of s in points.
func Width(s string, f Font, size float64) float64 { return measure(encode(s), f, size) }

// Wrap breaks s into lines no wider than maxWidth. Existing newlines are kept.
func Wrap(s string, f Font, size, maxWidth float64) []string {
	var lines []string
	for _, para := range strings.Split(s, "\n") {
		words := strings.Fields(para)
		if len(words) == 0 {
			lines = append(lines, "")
			continue
		}
		cur := ""
		for _, w := range words {
			try := w
			if cur != "" {
				try = cur + " " + w
			}
			if Width(try, f, size) <= maxWidth || cur == "" {
				cur = try
				// A single word longer than the line is cut by characters.
				for Width(cur, f, size) > maxWidth && len([]rune(cur)) > 1 {
					r := []rune(cur)
					n := len(r) - 1
					for n > 1 && Width(string(r[:n]), f, size) > maxWidth {
						n--
					}
					lines = append(lines, string(r[:n]))
					cur = string(r[n:])
				}
				continue
			}
			lines = append(lines, cur)
			cur = w
		}
		lines = append(lines, cur)
	}
	return lines
}

// Truncate shortens s with "..." so it fits maxWidth.
func Truncate(s string, f Font, size, maxWidth float64) string {
	if Width(s, f, size) <= maxWidth {
		return s
	}
	r := []rune(s)
	for len(r) > 0 && Width(string(r)+"...", f, size) > maxWidth {
		r = r[:len(r)-1]
	}
	return strings.TrimRight(string(r), " ") + "..."
}

// Bytes serializes the document.
func (d *Document) Bytes(now time.Time) []byte {
	if len(d.pages) == 0 {
		d.AddPage()
	}
	var out bytes.Buffer
	out.WriteString("%PDF-1.4\n%\xE2\xE3\xCF\xD3\n")
	var offsets []int
	obj := func(body []byte) int {
		offsets = append(offsets, out.Len())
		n := len(offsets)
		fmt.Fprintf(&out, "%d 0 obj\n", n)
		out.Write(body)
		out.WriteString("\nendobj\n")
		return n
	}
	stream := func(dict string, data []byte) []byte {
		var b bytes.Buffer
		fmt.Fprintf(&b, "<< %s /Length %d >>\nstream\n", dict, len(data))
		b.Write(data)
		b.WriteString("\nendstream")
		return b.Bytes()
	}

	// Object numbers are fixed up front so pages can refer to their parent.
	catalogNum, pagesNum := 1, 2
	obj([]byte(fmt.Sprintf("<< /Type /Catalog /Pages %d 0 R >>", pagesNum)))
	offsets = append(offsets, 0) // placeholder for the Pages tree, written last
	pagesSlot := len(offsets) - 1

	f1 := obj([]byte("<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>"))
	f2 := obj([]byte("<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica-Bold /Encoding /WinAnsiEncoding >>"))

	var xobjects strings.Builder
	for _, img := range d.images {
		cs := "/DeviceRGB"
		if img.gray {
			cs = "/DeviceGray"
		}
		n := obj(stream(fmt.Sprintf("/Type /XObject /Subtype /Image /Width %d /Height %d /ColorSpace %s /BitsPerComponent 8 /Filter /DCTDecode", img.width, img.height, cs), img.data))
		fmt.Fprintf(&xobjects, " /%s %d 0 R", img.name, n)
	}
	resources := fmt.Sprintf("<< /Font << /F1 %d 0 R /F2 %d 0 R >>", f1, f2)
	if xobjects.Len() > 0 {
		resources += " /XObject <<" + xobjects.String() + " >>"
	}
	resources += " >>"

	var kids []string
	for _, p := range d.pages {
		var z bytes.Buffer
		zw := zlib.NewWriter(&z)
		_, _ = zw.Write(p.buf.Bytes())
		_ = zw.Close()
		content := obj(stream("/Filter /FlateDecode", z.Bytes()))
		page := obj([]byte(fmt.Sprintf("<< /Type /Page /Parent %d 0 R /MediaBox [0 0 %.2f %.2f] /Resources %s /Contents %d 0 R >>", pagesNum, PageWidth, PageHeight, resources, content)))
		kids = append(kids, fmt.Sprintf("%d 0 R", page))
	}

	pagesOffset := out.Len()
	fmt.Fprintf(&out, "%d 0 obj\n<< /Type /Pages /Kids [%s] /Count %d >>\nendobj\n", pagesNum, strings.Join(kids, " "), len(kids))
	offsets[pagesSlot] = pagesOffset

	info := obj([]byte(fmt.Sprintf("<< /Title (%s) /Author (%s) /Subject (%s) /Producer (BioVerse pdfkit) /CreationDate (D:%s) >>",
		escape(encode(d.Title)), escape(encode(d.Author)), escape(encode(d.Subject)), now.UTC().Format("20060102150405")+"Z")))

	xref := out.Len()
	fmt.Fprintf(&out, "xref\n0 %d\n0000000000 65535 f \n", len(offsets)+1)
	for _, off := range offsets {
		fmt.Fprintf(&out, "%010d 00000 n \n", off)
	}
	fmt.Fprintf(&out, "trailer\n<< /Size %d /Root %d 0 R /Info %d 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(offsets)+1, catalogNum, info, xref)
	return out.Bytes()
}

// jpegInfo reads the frame header of a JPEG for its size and channel count.
func jpegInfo(b []byte) (w, h, comps int, err error) {
	if len(b) < 4 || b[0] != 0xFF || b[1] != 0xD8 {
		return 0, 0, 0, errors.New("pdfkit: not a JPEG")
	}
	i := 2
	for i+4 <= len(b) {
		if b[i] != 0xFF {
			i++
			continue
		}
		marker := b[i+1]
		if marker == 0xD8 || marker == 0x01 || (marker >= 0xD0 && marker <= 0xD7) || marker == 0xFF {
			i++
			continue
		}
		segLen := int(binary.BigEndian.Uint16(b[i+2:]))
		isSOF := marker >= 0xC0 && marker <= 0xCF && marker != 0xC4 && marker != 0xC8 && marker != 0xCC
		if isSOF {
			if i+9 >= len(b) {
				break
			}
			h = int(binary.BigEndian.Uint16(b[i+5:]))
			w = int(binary.BigEndian.Uint16(b[i+7:]))
			comps = int(b[i+9])
			if w == 0 || h == 0 {
				break
			}
			return w, h, comps, nil
		}
		i += 2 + segLen
	}
	return 0, 0, 0, errors.New("pdfkit: JPEG frame header not found")
}
