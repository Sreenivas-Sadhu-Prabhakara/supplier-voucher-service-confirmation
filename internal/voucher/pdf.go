package voucher

import (
	"bytes"
	"fmt"
	"strings"
	"unicode/utf8"
)

// PDF draws lines on A4 pages in the PDF base fonts, using only the standard
// library. The body is Courier, whose every glyph is exactly 0.6 em wide, so
// lines are wrapped by count and a long name can never run off the page.
//
// The base fonts carry Windows-1252 characters only. Text outside that set
// (Devanagari, for instance) is refused with the character named; the
// browser's Print → Save as PDF on the voucher preview shows any script.
func PDF(lines []Line) ([]byte, error) {
	const (
		size     = 10.0
		lead     = 14.0
		left     = 50.0
		top      = 800.0
		bottom   = 50.0
		perLine  = 82 // (595 - 2*50) / (0.6 * 10)
		labelCol = 18
	)
	type row struct {
		text string
		bold bool
	}
	var rows []row
	for _, l := range lines {
		if l.Bold {
			rows = append(rows, row{"", false})
		}
		text := l.Value
		indent := ""
		if l.Label != "" {
			lab := l.Label + ":"
			if len([]rune(lab)) < labelCol {
				lab += strings.Repeat(" ", labelCol-len([]rune(lab)))
			} else {
				lab += " "
			}
			text = lab + text
			indent = strings.Repeat(" ", labelCol)
		}
		for _, w := range wrap(text, perLine, indent) {
			rows = append(rows, row{w, l.Bold})
		}
	}
	perPage := 53 // (top - bottom) / lead, rounded down
	var pages [][]row
	for len(rows) > 0 {
		n := min(perPage, len(rows))
		pages = append(pages, rows[:n])
		rows = rows[n:]
	}
	if len(pages) == 0 {
		pages = [][]row{{}}
	}

	var objs []string
	// 1 catalog, 2 pages, 3 Courier, 4 Courier-Bold, then page+content pairs.
	kids := []string{}
	for i := range pages {
		kids = append(kids, fmt.Sprintf("%d 0 R", 5+2*i))
	}
	objs = append(objs,
		"<< /Type /Catalog /Pages 2 0 R >>",
		fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", strings.Join(kids, " "), len(pages)),
		"<< /Type /Font /Subtype /Type1 /BaseFont /Courier /Encoding /WinAnsiEncoding >>",
		"<< /Type /Font /Subtype /Type1 /BaseFont /Courier-Bold /Encoding /WinAnsiEncoding >>",
	)
	for i, pg := range pages {
		var c bytes.Buffer
		y := top
		for _, r := range pg {
			enc, err := winAnsi(r.text)
			if err != nil {
				return nil, err
			}
			font := "F1"
			if r.bold {
				font = "F2"
			}
			fmt.Fprintf(&c, "BT /%s %.0f Tf %.0f %.0f Td (%s) Tj ET\n", font, size, left, y, enc)
			y -= lead
		}
		fmt.Fprintf(&c, "BT /F1 8 Tf %.0f 30 Td (Page %d of %d) Tj ET\n", left, i+1, len(pages))
		objs = append(objs,
			fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 595 842] /Resources << /Font << /F1 3 0 R /F2 4 0 R >> >> /Contents %d 0 R >>", 6+2*i),
			fmt.Sprintf("<< /Length %d >>\nstream\n%sendstream", c.Len(), c.String()),
		)
	}
	var out bytes.Buffer
	out.WriteString("%PDF-1.4\n%\xe2\xe3\xcf\xd3\n")
	offsets := make([]int, len(objs))
	for i, o := range objs {
		offsets[i] = out.Len()
		fmt.Fprintf(&out, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	xref := out.Len()
	fmt.Fprintf(&out, "xref\n0 %d\n0000000000 65535 f \n", len(objs)+1)
	for _, off := range offsets {
		fmt.Fprintf(&out, "%010d 00000 n \n", off)
	}
	fmt.Fprintf(&out, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objs)+1, xref)
	return out.Bytes(), nil
}

// wrap breaks s into lines of at most n characters, at spaces where it can,
// with later lines indented.
func wrap(s string, n int, indent string) []string {
	var out []string
	r := []rune(s)
	first := true
	for {
		width := n
		if !first {
			width = n - len([]rune(indent))
		}
		if len(r) <= width {
			if first {
				return append(out, string(r))
			}
			return append(out, indent+string(r))
		}
		cut := width
		for i := width; i > width/2; i-- {
			if r[i] == ' ' {
				cut = i
				break
			}
		}
		piece := strings.TrimRight(string(r[:cut]), " ")
		if !first {
			piece = indent + piece
		}
		out = append(out, piece)
		r = []rune(strings.TrimLeft(string(r[cut:]), " "))
		first = false
	}
}

// cp1252 high characters that differ from Latin-1.
var cp1252 = map[rune]byte{'€': 0x80, '‚': 0x82, 'ƒ': 0x83, '„': 0x84, '…': 0x85, '†': 0x86, '‡': 0x87,
	'ˆ': 0x88, '‰': 0x89, 'Š': 0x8A, '‹': 0x8B, 'Œ': 0x8C, 'Ž': 0x8E, '‘': 0x91, '’': 0x92, '“': 0x93,
	'”': 0x94, '•': 0x95, '–': 0x96, '—': 0x97, '˜': 0x98, '™': 0x99, 'š': 0x9A, '›': 0x9B, 'œ': 0x9C,
	'ž': 0x9E, 'Ÿ': 0x9F}

// winAnsi encodes s for a PDF string in WinAnsiEncoding, escaping the three
// characters PDF treats specially, or names the first character it cannot show.
func winAnsi(s string) (string, error) {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '\\' || r == '(' || r == ')':
			b.WriteByte('\\')
			b.WriteRune(r)
		case r >= 0x20 && r < 0x7F:
			b.WriteRune(r)
		case r >= 0xA0 && r <= 0xFF:
			b.WriteByte(byte(r))
		case cp1252[r] != 0:
			b.WriteByte(cp1252[r])
		case r == '₹':
			b.WriteString("Rs")
		case r == '₱':
			b.WriteString("PHP")
		default:
			buf := make([]byte, 4)
			n := utf8.EncodeRune(buf, r)
			return "", fmt.Errorf("the PDF fonts cannot show %q (U+%04X) in %q: use Print on the voucher preview and save it as PDF from the browser instead", string(buf[:n]), r, s)
		}
	}
	return b.String(), nil
}
