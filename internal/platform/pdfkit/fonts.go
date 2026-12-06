package pdfkit

import "strings"

// Glyph widths (per 1000 em) for printable ASCII 32..126, from the standard
// Adobe font metrics of Helvetica and Helvetica-Bold.
var helvetica = [95]int{
	278, 278, 355, 556, 556, 889, 667, 191, 333, 333, 389, 584, 278, 333, 278, 278, // space .. /
	556, 556, 556, 556, 556, 556, 556, 556, 556, 556, // 0-9
	278, 278, 584, 584, 584, 556, 1015, // : ; < = > ? @
	667, 667, 722, 722, 667, 611, 778, 722, 278, 500, 667, 556, 833, // A-M
	722, 778, 667, 778, 722, 667, 611, 722, 667, 944, 667, 667, 611, // N-Z
	278, 278, 278, 469, 556, 333, // [ \ ] ^ _ `
	556, 556, 500, 556, 556, 278, 556, 556, 222, 222, 500, 222, 833, // a-m
	556, 556, 556, 556, 333, 500, 278, 556, 500, 722, 500, 500, 500, // n-z
	334, 260, 334, 584, // { | } ~
}

var helveticaBold = [95]int{
	278, 333, 474, 556, 556, 889, 722, 238, 333, 333, 389, 584, 278, 333, 278, 278,
	556, 556, 556, 556, 556, 556, 556, 556, 556, 556,
	333, 333, 584, 584, 584, 611, 975,
	722, 722, 722, 722, 667, 611, 778, 722, 278, 556, 722, 611, 833,
	722, 778, 667, 778, 722, 667, 611, 722, 667, 944, 667, 667, 611,
	333, 278, 333, 584, 556, 333,
	556, 611, 556, 611, 556, 333, 611, 611, 278, 278, 556, 278, 889,
	611, 611, 611, 611, 389, 556, 333, 611, 556, 778, 556, 556, 500,
	389, 280, 389, 584,
}

// winAnsi maps the non-Latin-1 characters we use onto WinAnsiEncoding bytes.
var winAnsi = map[rune]byte{
	'€': 0x80, '‚': 0x82, '„': 0x84, '…': 0x85, '‘': 0x91, '’': 0x92,
	'“': 0x93, '”': 0x94, '•': 0x95, '–': 0x96, '—': 0x97, '™': 0x99,
}

var specialWidth = map[byte]int{
	0x80: 556, 0x82: 222, 0x84: 333, 0x85: 1000, 0x91: 222, 0x92: 222,
	0x93: 333, 0x94: 333, 0x95: 350, 0x96: 556, 0x97: 1000, 0x99: 1000,
	0xB0: 400, 0xB1: 584, 0xB7: 278, 0xD7: 584,
}

// encode converts a Go string into WinAnsi bytes. Characters that cannot be
// shown are replaced with close ASCII equivalents or '?'.
func encode(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '\n' || r == '\r' || r == '\t':
			b.WriteByte(' ')
		case r >= 32 && r <= 126:
			b.WriteRune(r)
		case r >= 0xA0 && r <= 0xFF:
			b.WriteByte(byte(r))
		default:
			if c, ok := winAnsi[r]; ok {
				b.WriteByte(c)
				continue
			}
			switch r {
			case '≥':
				b.WriteString(">=")
			case '≤':
				b.WriteString("<=")
			case '→':
				b.WriteString("->")
			case '✓', '✔':
				b.WriteString("v")
			default:
				b.WriteByte('?')
			}
		}
	}
	return b.String()
}

func measure(enc string, f Font, size float64) float64 {
	table := &helvetica
	if f == Bold {
		table = &helveticaBold
	}
	total := 0
	for i := 0; i < len(enc); i++ {
		c := enc[i]
		switch {
		case c >= 32 && c <= 126:
			total += table[c-32]
		default:
			if w, ok := specialWidth[c]; ok {
				total += w
			} else {
				total += 556
			}
		}
	}
	return float64(total) * size / 1000
}

func escape(enc string) string {
	var b strings.Builder
	for i := 0; i < len(enc); i++ {
		c := enc[i]
		switch c {
		case '\\', '(', ')':
			b.WriteByte('\\')
			b.WriteByte(c)
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}
