package voucher

import (
	"strings"
	"testing"
)

// Mislead 1: a date the supplier reads as a different day.
func TestDatesAreUnambiguous(t *testing.T) {
	for _, bad := range []string{"03/04/2027", "3-4-2027", "2027/04/03"} {
		if _, err := ParseDate(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	if got := Date("2027-04-03").Long(); got != "Sat 03 Apr 2027" {
		t.Fatal(got)
	}
	r := fixture(t)
	rv := issue(t, r, hotelInput())
	if rv.Nights() != 2 {
		t.Fatalf("nights %d", rv.Nights())
	}
	in := hotelInput()
	in.End = "2027-03-10"
	_, err := r.Issue(in, day0)
	mustErr(t, err, "check-out date after the check-in")
	in = hotelInput()
	in.Start = "2027-02-27"
	_, err = r.Issue(in, day0)
	mustErr(t, err, "before today")
	in = hotelInput()
	in.Guests = "B\nC"
	_, err = r.Issue(in, day0)
	mustErr(t, err, "3 guest names are listed but only 2")
	act := VoucherInput{SupplierID: "S-002", Service: Activity, LeadGuest: "A", Adults: 1, Start: "2027-03-05", End: "2027-03-09", ActivityName: "Tour", Billing: BillGuest, ActivityTime: "7:30"}
	_, err = r.Issue(act, day0)
	mustErr(t, err, "24-hour time")
	act.ActivityTime = "07:30"
	a, err := r.Issue(act, day0)
	if err != nil || a.End != a.Start {
		t.Fatalf("activity end should equal start: %v %v", a.End, err)
	}
}

func TestNumbersAreSequentialAndNeverReused(t *testing.T) {
	r := fixture(t)
	a := issue(t, r, hotelInput())
	if _, err := r.CancelVoucher(a.Number, "guest cancelled", day0); err != nil {
		t.Fatal(err)
	}
	b := issue(t, r, hotelInput())
	if a.Number != "SV-2027-0001" || b.Number != "SV-2027-0002" {
		t.Fatal(a.Number, b.Number)
	}
	if a.Code == "" || len(a.Code) != 6 || a.Code == b.Code {
		t.Fatal("codes", a.Code, b.Code)
	}
}

// Mislead 2: the supplier holds an old revision, or a cancelled booking, and
// the screen reads as if all is well.
func TestStaleRevisionAndUnsentCancellationShowRed(t *testing.T) {
	r := fixture(t)
	a := issue(t, r, hotelInput())
	v := voucherView(t, r, day0, a.Number)
	if !hasFlag(v, "not-sent") || v.Status != "Prepared, not marked sent" {
		t.Fatal(v.Status, v.Flags)
	}
	if err := r.MarkSent(a.Number, a.Rev, false, "whatsapp", day0); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Confirm(ConfirmInput{Number: a.Number, SupplierRef: "HX-77"}, day0); err != nil {
		t.Fatal(err)
	}
	if v = voucherView(t, r, day0, a.Number); v.Status != "Confirmed by supplier" || len(v.Flags) != 0 {
		t.Fatal(v.Status, v.Flags)
	}
	in := hotelInput()
	in.Rooms, in.Adults, in.Reason = 2, 3, "One more guest"
	rv2, warn, err := r.Amend(a.Number, in, at(1))
	if err != nil || len(warn) == 0 || rv2.Rev != 2 || rv2.Code == a.Code {
		t.Fatal(err, warn, rv2.Rev)
	}
	v = voucherView(t, r, at(8), a.Number)
	if !hasFlag(v, "stale-sent") || !hasFlag(v, "unconfirmed") {
		t.Fatalf("an amended, unsent, unconfirmed revision must show red: %+v", v.Flags)
	}
	if v.Status == "Confirmed by supplier" {
		t.Fatal("rev 1's confirmation carried over to rev 2")
	}
	if err := r.MarkSent(a.Number, 0, true, "whatsapp", at(1)); err == nil {
		t.Fatal("cancellation notice for a live voucher accepted")
	}
	if _, err := r.CancelVoucher(a.Number, "Trip off", at(2)); err != nil {
		t.Fatal(err)
	}
	if v = voucherView(t, r, at(2), a.Number); !hasFlag(v, "cancel-not-sent") {
		t.Fatal(v.Flags)
	}
	if err := r.MarkSent(a.Number, 0, true, "whatsapp", at(2)); err != nil {
		t.Fatal(err)
	}
	if v = voucherView(t, r, at(2), a.Number); hasFlag(v, "cancel-not-sent") || v.Status != "Cancelled" {
		t.Fatal(v.Flags)
	}
	_, _, err = r.Amend(a.Number, in, at(3))
	mustErr(t, err, "cancelled")
	in.SupplierID = "S-002"
	b := issue(t, r, hotelInput())
	_, _, err = r.Amend(b.Number, in, at(3))
	mustErr(t, err, "another supplier")
}

func TestPastServiceWithoutRedemptionIsFlagged(t *testing.T) {
	r := fixture(t)
	a := issue(t, r, hotelInput())
	_ = r.MarkSent(a.Number, a.Rev, false, "email", day0)
	_, _ = r.Confirm(ConfirmInput{Number: a.Number, ConfirmedBy: "Front desk"}, day0)
	if v := voucherView(t, r, at(11), a.Number); hasFlag(v, "no-redemption") {
		t.Fatal("check-out day itself is not yet past")
	}
	if v := voucherView(t, r, at(12), a.Number); !hasFlag(v, "no-redemption") {
		t.Fatal(v.Flags)
	}
}

// Mislead 3: a redemption tied to the wrong voucher or revision.
func TestRedemptionMatching(t *testing.T) {
	r := fixture(t)
	a := issue(t, r, hotelInput())
	b := issue(t, r, hotelInput())
	_, err := r.Redeem(RedeemInput{Number: a.Number, Code: b.Code, Outcome: "used", On: "2027-03-10", Via: "whatsapp-reply"}, at(10))
	mustErr(t, err, "does not belong to voucher")
	_, err = r.Redeem(RedeemInput{Number: a.Number, Code: a.Code, Outcome: "used", On: "2027-03-09", Via: "whatsapp-reply"}, at(10))
	mustErr(t, err, "before it")
	_, err = r.Redeem(RedeemInput{Number: a.Number, Code: a.Code, Outcome: "used", On: "2027-03-12", Via: "whatsapp-reply"}, at(10))
	mustErr(t, err, "future")
	in := hotelInput()
	in.Reason = "late checkout"
	if _, _, err := r.Amend(a.Number, in, at(1)); err != nil {
		t.Fatal(err)
	}
	// The supplier replies with revision 1's code: recorded, and flagged.
	rd, err := r.Redeem(RedeemInput{Number: strings.ToLower(a.Number), Code: strings.ToLower(a.Code), Outcome: "used", On: "2027-03-10", Via: "whatsapp-reply"}, at(10))
	if err != nil || rd.Rev != 1 || !rd.CodeMatched {
		t.Fatal(err, rd)
	}
	if v := voucherView(t, r, at(10), a.Number); !hasFlag(v, "redeemed-old-rev") {
		t.Fatal(v.Flags)
	}
	_, err = r.Redeem(RedeemInput{Number: a.Number, Code: a.Code, Outcome: "used", On: "2027-03-10", Via: "call"}, at(10))
	mustErr(t, err, "already recorded")
	// Without a code it is matched by number, visibly.
	rd, err = r.Redeem(RedeemInput{Number: b.Number, Outcome: "no-show", On: "2027-03-10", Via: "call"}, at(10))
	if err != nil || rd.CodeMatched {
		t.Fatal(err)
	}
	if v := voucherView(t, r, at(10), b.Number); !hasFlag(v, "no-code") || v.Status != "No-show reported" {
		t.Fatal(v.Flags)
	}
}

func TestRedeemingACancelledVoucherIsRecordedAndFlagged(t *testing.T) {
	r := fixture(t)
	a := issue(t, r, hotelInput())
	_, _ = r.CancelVoucher(a.Number, "x", day0)
	if _, err := r.Redeem(RedeemInput{Number: a.Number, Code: a.Code, Outcome: "used", On: "2027-03-10", Via: "call"}, at(10)); err != nil {
		t.Fatal(err)
	}
	if v := voucherView(t, r, at(10), a.Number); !hasFlag(v, "redeemed-cancelled") {
		t.Fatal(v.Flags)
	}
}

func TestSupplierLookalikesAndPhones(t *testing.T) {
	r := fixture(t)
	_, alike, err := r.PutSupplier(SupplierInput{Name: "hotel  EXAMPLE.", Kind: Hotel}, false)
	if err == nil || len(alike) != 1 {
		t.Fatal("look-alike supplier accepted silently", err)
	}
	if _, _, err := r.PutSupplier(SupplierInput{Name: "hotel  EXAMPLE.", Kind: Hotel}, true); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"09171234567", "+63 0917 123 4567", "+91 98450", "+91 98450 123456", "+1 (555) abc"} {
		if _, err := WhatsAppNumber(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	if d, err := WhatsAppNumber("+63 (917) 123-4567"); err != nil || d != "639171234567" {
		t.Fatal(d, err)
	}
}

func TestMessageAndReply(t *testing.T) {
	r := fixture(t)
	a := issue(t, r, hotelInput())
	text := MessageText(Layout(a, ""))
	for _, want := range []string{"SV-2027-0001", "Wed 10 Mar 2027", "Fri 12 Mar 2027", "Nights: 2", "1 x Deluxe double", "Bill Made-up Tours", "REDEEMED SV-2027-0001 " + a.Code} {
		if !strings.Contains(text, want) {
			t.Errorf("message lacks %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "12,500") {
		t.Error("the agreed amount was printed without ShowAmount")
	}
	link := WaLink("919845012345", "a b&c")
	if link != "https://wa.me/919845012345?text=a%20b%26c" || WaLink("1", "1+1") != "https://wa.me/1?text=1%2B1" {
		t.Fatal(link)
	}
	if WaLink("", "x") != "" {
		t.Fatal("a link with no number")
	}
	rp, err := ParseReply("confirmed sv 2027 0001 " + strings.ToLower(a.Code) + " HX 77")
	if err != nil || rp.Action != "confirm" || rp.Number != "SV-2027-0001" || rp.Code != a.Code || rp.Rest != "HX 77" {
		t.Fatal(rp, err)
	}
	if rp, err := ParseReply("No show SV-2027-0001 " + a.Code); err != nil || rp.Action != "no-show" {
		t.Fatal(rp, err)
	}
	for _, bad := range []string{"", "ok thanks", "REDEEMED", "REDEEMED SV-2027-0001", "REDEEMED SV-27-1 ABCDEF"} {
		if _, err := ParseReply(bad); err == nil {
			t.Errorf("%q parsed", bad)
		}
	}
	if s := Stamp(voucherView(t, r, day0, a.Number), 1); s != "" {
		t.Fatal(s)
	}
}

// Review: a screen left open on revision 1 must not mark revision 2 sent
// after the voucher was amended in another tab.
func TestMarkSentRefusesASupersededRevision(t *testing.T) {
	r := fixture(t)
	a := issue(t, r, hotelInput())
	in := hotelInput()
	in.Rooms, in.Reason = 2, "Two rooms"
	if _, _, err := r.Amend(a.Number, in, day0); err != nil {
		t.Fatal(err)
	}
	mustErr(t, r.MarkSent(a.Number, 1, false, "whatsapp", day0), "revision 2 has replaced it")
	mustErr(t, r.MarkSent(a.Number, 0, false, "whatsapp", day0), "say which revision")
	if v := voucherView(t, r, day0, a.Number); len(v.SentRevs) != 0 {
		t.Fatal("a refused mark was recorded", v.SentRevs)
	}
	if err := r.MarkSent(a.Number, 2, false, "whatsapp", day0); err != nil {
		t.Fatal(err)
	}
}
