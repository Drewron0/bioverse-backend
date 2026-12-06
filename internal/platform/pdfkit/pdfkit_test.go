package pdfkit

import (
	"bytes"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

// tinyJPEG is a valid 1x1 baseline grayscale JPEG.
var tinyJPEG = []byte{
	0xFF, 0xD8, 0xFF, 0xDB, 0x00, 0x43, 0x00, 0x08, 0x06, 0x06, 0x07, 0x06, 0x05, 0x08, 0x07, 0x07,
	0x07, 0x09, 0x09, 0x08, 0x0A, 0x0C, 0x14, 0x0D, 0x0C, 0x0B, 0x0B, 0x0C, 0x19, 0x12, 0x13, 0x0F,
	0x14, 0x1D, 0x1A, 0x1F, 0x1E, 0x1D, 0x1A, 0x1C, 0x1C, 0x20, 0x24, 0x2E, 0x27, 0x20, 0x22, 0x2C,
	0x23, 0x1C, 0x1C, 0x28, 0x37, 0x29, 0x2C, 0x30, 0x31, 0x34, 0x34, 0x34, 0x1F, 0x27, 0x39, 0x3D,
	0x38, 0x32, 0x3C, 0x2E, 0x33, 0x34, 0x32, 0xFF, 0xC0, 0x00, 0x0B, 0x08, 0x00, 0x01, 0x00, 0x01,
	0x01, 0x01, 0x11, 0x00, 0xFF, 0xC4, 0x00, 0x14, 0x00, 0x01, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00,
	0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x09, 0xFF, 0xC4, 0x00, 0x14,
	0x10, 0x01, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00,
	0x00, 0x00, 0xFF, 0xDA, 0x00, 0x08, 0x01, 0x01, 0x00, 0x00, 0x3F, 0x00, 0x2A, 0x9F, 0xFF, 0xD9,
}

func TestDocumentStructure(t *testing.T) {
	d := New()
	d.Title = "Report (draft) for PT Contoh"
	p := d.AddPage()
	p.Rect(10, 10, 100, 50, Hex("#0B3C49"))
	p.RoundRect(10, 70, 100, 50, 8, Hex("#1F8A8A"))
	p.Text(20, 40, Bold, 12, Hex("#FFFFFF"), Left, "Coral cover (%) – 38.6 °C")
	name, w, h, err := d.AddJPEG(tinyJPEG)
	if err != nil || w != 1 || h != 1 {
		t.Fatalf("AddJPEG = %q %d %d %v", name, w, h, err)
	}
	p.Image(name, 10, 130, 50, 50)
	d.AddPage().Text(20, 40, Regular, 10, Hex("#000000"), Center, "second page")

	out := d.Bytes(time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC))
	if !bytes.HasPrefix(out, []byte("%PDF-1.4")) || !bytes.HasSuffix(out, []byte("%%EOF\n")) {
		t.Fatal("missing PDF header or trailer")
	}
	if got := bytes.Count(out, []byte("/Type /Page ")); got != 2 {
		t.Fatalf("expected 2 pages, got %d", got)
	}
	if !bytes.Contains(out, []byte(`/Title (Report \(draft\) for PT Contoh)`)) {
		t.Fatal("title not escaped into the info dictionary")
	}
	if !bytes.Contains(out, []byte("/Filter /DCTDecode")) {
		t.Fatal("JPEG not embedded")
	}

	// Every xref entry must point at the start of its object.
	m := regexp.MustCompile(`startxref\n(\d+)\n`).FindSubmatch(out)
	if m == nil {
		t.Fatal("no startxref")
	}
	xref, _ := strconv.Atoi(string(m[1]))
	lines := strings.Split(string(out[xref:]), "\n")
	count, _ := strconv.Atoi(strings.Fields(lines[1])[1])
	for i := 1; i < count; i++ {
		off, _ := strconv.Atoi(strings.Fields(lines[2+i])[0])
		want := strconv.Itoa(i) + " 0 obj"
		if !bytes.HasPrefix(out[off:], []byte(want)) {
			t.Fatalf("xref entry %d points at %q", i, out[off:off+12])
		}
	}
}

func TestWrapAndMeasure(t *testing.T) {
	if w := Width("MMMM", Bold, 10); w <= Width("iiii", Bold, 10) {
		t.Fatal("wide glyphs should measure wider than narrow ones")
	}
	lines := Wrap("Survival rate is the latest survival indicator recorded for your company", Regular, 10, 120)
	if len(lines) < 3 {
		t.Fatalf("expected wrapping, got %q", lines)
	}
	for _, l := range lines {
		if Width(l, Regular, 10) > 120 {
			t.Fatalf("line %q is wider than the limit", l)
		}
	}
	if got := Truncate("Pemuteran Bay, Buleleng, Bali", Regular, 9, 60); !strings.HasSuffix(got, "...") || Width(got, Regular, 9) > 60 {
		t.Fatalf("Truncate gave %q", got)
	}
	if _, _, _, err := New().AddJPEG([]byte("not a jpeg")); err == nil {
		t.Fatal("expected an error for non-JPEG data")
	}
}
