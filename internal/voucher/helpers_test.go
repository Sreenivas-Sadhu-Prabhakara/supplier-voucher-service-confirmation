package voucher

import (
	"strings"
	"testing"
	"time"
)

var day0 = time.Date(2027, 3, 1, 10, 0, 0, 0, time.UTC)

func at(days int) time.Time { return day0.AddDate(0, 0, days) }

func fixture(t *testing.T) *Register {
	t.Helper()
	r := New()
	if err := r.SetSettings(Settings{OperatorName: "Made-up Tours", OperatorPhone: "+91 98450 00000", Prefix: "SV", DefaultCurrency: INR, ConfirmAheadDays: 3}); err != nil {
		t.Fatal(err)
	}
	for _, s := range []SupplierInput{
		{Name: "Hotel Example", Kind: Hotel, Phone: "+91 98450 12345", City: "Kochi"},
		{Name: "Example Cabs", Kind: Transport, Phone: "+63 917 123 4567"},
	} {
		if _, _, err := r.PutSupplier(s, false); err != nil {
			t.Fatal(err)
		}
	}
	return r
}

func hotelInput() VoucherInput {
	return VoucherInput{SupplierID: "S-001", Service: Hotel, LeadGuest: "Asha Rao", Guests: "Ravi Rao", Adults: 2,
		Start: "2027-03-10", End: "2027-03-12", RoomType: "Deluxe double", Rooms: 1, MealPlan: "Breakfast",
		Inclusions: "Breakfast for 2\nAirport pick-up", Billing: BillOperator, Currency: "INR", Agreed: "12,500"}
}

func issue(t *testing.T, r *Register, in VoucherInput) Revision {
	t.Helper()
	rv, err := r.Issue(in, day0)
	if err != nil {
		t.Fatal(err)
	}
	return rv
}

func voucherView(t *testing.T, r *Register, now time.Time, number string) *VoucherView {
	t.Helper()
	v, err := r.find(now, number)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func hasFlag(v *VoucherView, code string) bool {
	for _, f := range v.Flags {
		if f.Code == code {
			return true
		}
	}
	return false
}

func mustErr(t *testing.T, err error, want string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("want an error containing %q, got %v", want, err)
	}
}

func invoiceInput(supplier, no, total string, lines ...string) InvoiceInput {
	in := InvoiceInput{SupplierID: supplier, InvoiceNo: no, Date: "2027-03-12", Currency: "INR", Total: total}
	for i := 0; i+1 < len(lines); i += 2 {
		in.Lines = append(in.Lines, struct {
			Number string `json:"number"`
			Amount string `json:"amount"`
		}{lines[i], lines[i+1]})
	}
	return in
}
