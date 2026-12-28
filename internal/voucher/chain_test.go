package voucher

import (
	"bytes"
	"encoding/json"
	"errors"
	"testing"
)

func TestChainVerifiesAndNamesTheBreak(t *testing.T) {
	r := fixture(t)
	a := issue(t, r, hotelInput())
	if err := r.MarkSent(a.Number, a.Rev, false, "whatsapp", day0); err != nil {
		t.Fatal(err)
	}
	if _, err := r.RecordInvoice(invoiceInput("S-001", "B1", "12500", a.Number, "12500"), at(12)); err != nil {
		t.Fatal(err)
	}
	if rep := Verify(r.Entries); !rep.OK || rep.Entries != 3 {
		t.Fatal(rep)
	}
	raw, _ := json.Marshal(r)
	// Edit the bill total in the serialised file, as someone with a text editor would.
	mutated := bytes.Replace(raw, []byte(`"totalMinor":1250000`), []byte(`"totalMinor":1350000`), 1)
	if bytes.Equal(mutated, raw) {
		t.Fatal("fixture did not contain the total")
	}
	var back Register
	if err := json.Unmarshal(mutated, &back); err != nil {
		t.Fatal(err)
	}
	rep := Verify(back.Entries)
	if rep.OK || rep.BreakAt != 3 {
		t.Fatalf("%+v", rep)
	}
	if _, err := back.Issue(hotelInput(), day0); !errors.Is(err, ErrBroken) {
		t.Fatal("a broken chain accepted a new entry", err)
	}
	// Removing an entry breaks it at that point.
	cut := append([]Entry{r.Entries[0]}, r.Entries[2:]...)
	if rep := Verify(cut); rep.OK || rep.BreakAt != 2 {
		t.Fatal(rep)
	}
	// An unknown canonical-form tag is named, not passed.
	odd := append([]Entry(nil), r.Entries...)
	odd[0].V = "svsc-entry-v9"
	if rep := Verify(odd); rep.OK || rep.BreakAt != 1 {
		t.Fatal(rep)
	}
}
