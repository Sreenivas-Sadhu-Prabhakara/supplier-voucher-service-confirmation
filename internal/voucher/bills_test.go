package voucher

import (
	"encoding/json"
	"math/rand"
	"reflect"
	"strings"
	"testing"
)

// Mislead 4: a bill that maps to nothing, to the wrong voucher, or for more
// than was agreed, reads as clean.
func TestBillMappingRefusals(t *testing.T) {
	r := fixture(t)
	a := issue(t, r, hotelInput())
	cab := issue(t, r, VoucherInput{SupplierID: "S-002", Service: Transport, LeadGuest: "Asha Rao", Adults: 2, Start: "2027-03-10", Vehicle: "Sedan", Pickup: "Airport", Billing: BillOperator, Currency: "PHP", Agreed: "3000"})
	cases := []struct {
		in   InvoiceInput
		want string
	}{
		{invoiceInput("S-001", "INV-1", "12500"), "at least one voucher"},
		{invoiceInput("S-001", "INV-1", "12500", "SV-2027-0099", "12500"), "no voucher"},
		{invoiceInput("S-001", "INV-1", "3000", cab.Number, "3000"), "issued to Example Cabs"},
		{invoiceInput("S-001", "INV-1", "12500", a.Number, "10000", a.Number, "2500"), "listed twice"},
		{invoiceInput("S-001", "INV-1", "10000", a.Number, "12500"), "more than the bill total"},
		{invoiceInput("S-001", "INV-1", "1,25,00", a.Number, "12500"), "not a thousands separator"},
		{invoiceInput("S-001", "", "12500", a.Number, "12500"), "bill number"},
	}
	for _, c := range cases {
		_, err := r.RecordInvoice(c.in, at(12))
		mustErr(t, err, c.want)
	}
	in := invoiceInput("S-002", "C-1", "3000", cab.Number, "3000")
	_, err := r.RecordInvoice(in, at(12))
	mustErr(t, err, "is in PHP")
	in = invoiceInput("S-001", "INV-1", "12500", a.Number, "12500")
	in.Date = "2027-03-14"
	_, err = r.RecordInvoice(in, at(12))
	mustErr(t, err, "not later than today")
}

func TestBillFlags(t *testing.T) {
	r := fixture(t)
	a := issue(t, r, hotelInput())
	inv, err := r.RecordInvoice(invoiceInput("S-001", "INV-001", "15,000", a.Number, "13,000"), at(12))
	if err != nil {
		t.Fatal(err)
	}
	v := voucherView(t, r, at(12), a.Number)
	if !hasFlag(v, "billed-not-redeemed") || !hasFlag(v, "over-billed") {
		t.Fatal(v.Flags)
	}
	iv, _ := r.invoice(at(12), inv.ID)
	if iv.Unmapped != 200000 || iv.Flags[0].Code != "unmapped" {
		t.Fatalf("unmapped %d %+v", iv.Unmapped, iv.Flags)
	}
	// The same bill number typed another way is the same bill.
	_, err = r.RecordInvoice(invoiceInput("S-001", "inv 001", "13000", a.Number, "13000"), at(12))
	mustErr(t, err, "already recorded")
	// Void it, and it can be entered again correctly.
	if err := r.VoidInvoice(inv.ID, "typed the wrong total", at(12)); err != nil {
		t.Fatal(err)
	}
	if _, err := r.RecordInvoice(invoiceInput("S-001", "inv 001", "12500", a.Number, "12500"), at(12)); err != nil {
		t.Fatal(err)
	}
	v = voucherView(t, r, at(12), a.Number)
	if v.Billed != 1250000 || hasFlag(v, "over-billed") || hasFlag(v, "multiple-bills") {
		t.Fatalf("a voided bill still counts: %d %+v", v.Billed, v.Flags)
	}
	// A second bill on the same voucher.
	if _, err := r.RecordInvoice(invoiceInput("S-001", "INV-002", "500", a.Number, "500"), at(12)); err != nil {
		t.Fatal(err)
	}
	v = voucherView(t, r, at(12), a.Number)
	if !hasFlag(v, "multiple-bills") || !hasFlag(v, "over-billed") {
		t.Fatal(v.Flags)
	}
}

func TestGuestPaysAndCancelledAndNoAgreed(t *testing.T) {
	r := fixture(t)
	in := hotelInput()
	in.Billing, in.Agreed = BillGuest, ""
	a := issue(t, r, in)
	b := issue(t, r, hotelInput())
	_, _ = r.CancelVoucher(b.Number, "x", day0)
	if _, err := r.RecordInvoice(invoiceInput("S-001", "X1", "2000", a.Number, "1000", b.Number, "1000"), at(12)); err != nil {
		t.Fatal(err)
	}
	va, vb := voucherView(t, r, at(12), a.Number), voucherView(t, r, at(12), b.Number)
	if !hasFlag(va, "guest-pays-billed") || !hasFlag(va, "no-agreed") || !hasFlag(vb, "billed-cancelled") {
		t.Fatal(va.Flags, vb.Flags)
	}
}

func TestAwaitingBillIsAccrued(t *testing.T) {
	r := fixture(t)
	a := issue(t, r, hotelInput())
	if _, err := r.Redeem(RedeemInput{Number: a.Number, Code: a.Code, Outcome: "used", On: "2027-03-10", Via: "whatsapp-reply"}, at(10)); err != nil {
		t.Fatal(err)
	}
	view := r.view(at(12))
	if len(view.Totals) != 1 || view.Totals[0].Accrued != 1250000 || view.Totals[0].Billed != 0 {
		t.Fatalf("%+v", view.Totals)
	}
	if !hasFlag(view.Vouchers[0], "awaiting-bill") {
		t.Fatal(view.Vouchers[0].Flags)
	}
}

func TestAmendingAgreedAmountNamesBillsAlreadyCounted(t *testing.T) {
	r := fixture(t)
	a := issue(t, r, hotelInput())
	_, _ = r.RecordInvoice(invoiceInput("S-001", "B1", "12500", a.Number, "12500"), at(12))
	in := hotelInput()
	in.Agreed, in.Reason = "11000", "rate corrected"
	_, warn, err := r.Amend(a.Number, in, at(12))
	if err != nil || len(warn) != 1 || !strings.Contains(warn[0], "INR 11,000.00") || !strings.Contains(warn[0], "INR 12,500.00") {
		t.Fatal(err, warn)
	}
	if v := voucherView(t, r, day0, a.Number); !hasFlag(v, "over-billed") {
		t.Fatal(v.Flags)
	}
}

// Mislead 6: the payable reads as settled when it is not.
func TestPaymentsOutstandingAndReversal(t *testing.T) {
	r := fixture(t)
	a := issue(t, r, hotelInput())
	inv, _ := r.RecordInvoice(invoiceInput("S-001", "B1", "12500", a.Number, "12500"), at(12))
	_, err := r.RecordPayment(PayInput{InvoiceID: inv.ID, Amount: "12,500.01", On: "2027-03-01"}, at(12))
	mustErr(t, err, "more than the INR 12,500.00 outstanding")
	p, err := r.RecordPayment(PayInput{InvoiceID: inv.ID, Amount: "5000", On: "2027-03-01", Ref: "NEFT 1"}, at(12))
	if err != nil {
		t.Fatal(err)
	}
	mustErr(t, r.VoidInvoice(inv.ID, "x", at(12)), "reverse those payments first")
	if err := r.ReversePayment(p.ID, "paid the wrong bill", at(12)); err != nil {
		t.Fatal(err)
	}
	mustErr(t, r.ReversePayment(p.ID, "again", at(12)), "already reversed")
	if _, err := r.RecordPayment(PayInput{InvoiceID: inv.ID, Amount: "12500", On: "2027-03-01"}, at(12)); err != nil {
		t.Fatal(err)
	}
	iv, _ := r.invoice(day0, inv.ID)
	if iv.Paid != 1250000 || iv.Outstanding != 0 || len(iv.Payments) != 2 {
		t.Fatalf("%+v", iv)
	}
	if New().view(at(12)).Totals == nil || len(New().view(at(12)).Totals) != 0 {
		t.Fatal("an empty register must report no totals, not zero owed")
	}
}

// Trap 16: the same facts recorded in a different order give the same view.
func TestReplayOrderDoesNotChangeTotals(t *testing.T) {
	r := fixture(t)
	a := issue(t, r, hotelInput())
	ok := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	ok(r.MarkSent(a.Number, a.Rev, false, "whatsapp", at(12)))
	in := hotelInput()
	in.Reason, in.Rooms = "two rooms", 2
	_, _, err := r.Amend(a.Number, in, at(12))
	ok(err)
	inv, err := r.RecordInvoice(invoiceInput("S-001", "B1", "15000", a.Number, "12500"), at(12))
	ok(err)
	p, err := r.RecordPayment(PayInput{InvoiceID: inv.ID, Amount: "9000", On: "2027-03-01"}, at(12))
	ok(err)
	_, err = r.RecordPayment(PayInput{InvoiceID: inv.ID, Amount: "3000", On: "2027-03-01"}, at(12))
	ok(err)
	ok(r.ReversePayment(p.ID, "wrong", at(12)))
	_, err = r.Redeem(RedeemInput{Number: a.Number, Outcome: "used", On: "2027-03-10", Via: "call"}, at(12))
	ok(err)
	_, err = r.Confirm(ConfirmInput{Number: a.Number, SupplierRef: "R"}, at(12))
	ok(err)
	if len(r.Entries) != 9 {
		t.Fatal(len(r.Entries))
	}
	want, _ := json.Marshal(Derive(r.Entries, DateOf(at(5)), 3))
	rng := rand.New(rand.NewSource(7))
	for i := 0; i < 50; i++ {
		shuffled := append([]Entry(nil), r.Entries...)
		rng.Shuffle(len(shuffled), func(i, j int) { shuffled[i], shuffled[j] = shuffled[j], shuffled[i] })
		got, _ := json.Marshal(Derive(shuffled, DateOf(at(5)), 3))
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("order changed the result:\n%s\n%s", got, want)
		}
	}
}
