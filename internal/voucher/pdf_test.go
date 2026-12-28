package voucher

import (
	"bytes"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

func checkXref(t *testing.T, pdf []byte) int {
	t.Helper()
	m := regexp.MustCompile(`startxref\n(\d+)\n%%EOF\n$`).FindSubmatch(pdf)
	if m == nil {
		t.Fatal("no startxref")
	}
	x, _ := strconv.Atoi(string(m[1]))
	if !bytes.HasPrefix(pdf[x:], []byte("xref\n")) {
		t.Fatal("startxref does not point at the xref table")
	}
	rows := regexp.MustCompile(`(\d{10}) 00000 n `).FindAllSubmatch(pdf[x:], -1)
	for i, row := range rows {
		off, _ := strconv.Atoi(string(row[1]))
		if !bytes.HasPrefix(pdf[off:], []byte(fmt.Sprintf("%d 0 obj", i+1))) {
			t.Fatalf("object %d offset is wrong", i+1)
		}
	}
	return len(rows)
}

func TestPDFIsWellFormed(t *testing.T) {
	r := fixture(t)
	in := hotelInput()
	in.LeadGuest = "José (Pepe) Niño \\ Rao"
	a := issue(t, r, in)
	pdf, err := PDF(Layout(a, "SUPERSEDED BY REVISION 2 - DO NOT USE"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(pdf, []byte("%PDF-1.4")) || checkXref(t, pdf) != 6 {
		t.Fatal("bad structure")
	}
	if !bytes.Contains(pdf, []byte("Jos\xe9 \\(Pepe\\) Ni\xf1o \\\\ Rao")) {
		t.Fatal("name not escaped and encoded")
	}
	if !bytes.Contains(pdf, []byte("SUPERSEDED BY REVISION 2")) {
		t.Fatal("stamp missing")
	}
}

func TestPDFWrapsAndPaginates(t *testing.T) {
	long := strings.Repeat("word ", 60)
	var lines []Line
	for i := 0; i < 80; i++ {
		lines = append(lines, Line{Label: "Details", Value: long})
	}
	pdf, err := PDF(lines)
	if err != nil {
		t.Fatal(err)
	}
	if n := checkXref(t, pdf); n < 4+2*3 {
		t.Fatalf("%d objects: expected several pages", n)
	}
	for _, m := range regexp.MustCompile(`\((.*)\) Tj`).FindAllSubmatch(pdf, -1) {
		if len(m[1]) > 82 {
			t.Fatalf("a line of %d characters runs off the page", len(m[1]))
		}
	}
}

func TestPDFRefusesCharactersItCannotShow(t *testing.T) {
	_, err := PDF([]Line{{Label: "Lead guest", Value: "आशा राव"}})
	mustErr(t, err, "Print on the voucher preview")
	if enc, err := winAnsi("₹ 500 – ok"); err != nil || enc != "Rs 500 \x96 ok" {
		t.Fatal(enc, err)
	}
}
