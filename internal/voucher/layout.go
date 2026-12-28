package voucher

import (
	"fmt"
	"net/url"
	"strings"
)

// This file is the voucher's one and only layout. The WhatsApp message and
// the PDF are both drawn from Layout, so they cannot say different things.
// It is this tool's own working layout: no government or industry body
// prescribes the content of a supplier voucher.

// Line is one row of a voucher: a label and its value. A line with no label
// is a heading or a paragraph.
type Line struct {
	Label string `json:"label"`
	Value string `json:"value"`
	Bold  bool   `json:"bold"`
}

// Stamp says what a revision is now, printed across its top.
func Stamp(v *VoucherView, rev int) string {
	switch {
	case v.Cancelled != nil:
		return "CANCELLED - DO NOT HONOUR"
	case rev < v.Latest.Rev:
		return fmt.Sprintf("SUPERSEDED BY REVISION %d - DO NOT USE", v.Latest.Rev)
	}
	return ""
}

func serviceName(s string) string {
	switch s {
	case Hotel:
		return "Hotel accommodation"
	case Transport:
		return "Transport"
	case Activity:
		return "Activity / sightseeing"
	}
	return "Other service"
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

// BillingText is the instruction to the supplier for each billing mode.
func BillingText(r Revision) string {
	switch r.Billing {
	case BillOperator:
		return fmt.Sprintf("Bill %s for the services above. Do not collect payment for them from the guest.", r.Operator.Name)
	case BillOperatorExtras:
		return fmt.Sprintf("Bill %s for the inclusions listed above only. Anything else the guest uses, the guest pays you directly.", r.Operator.Name)
	case BillGuest:
		return fmt.Sprintf("The guest pays you directly. Do not bill %s.", r.Operator.Name)
	}
	return ""
}

// Layout is the voucher for one revision, top to bottom.
func Layout(r Revision, stamp string) []Line {
	out := []Line{}
	add := func(label, value string) {
		if strings.TrimSpace(value) != "" {
			out = append(out, Line{Label: label, Value: value})
		}
	}
	if stamp != "" {
		out = append(out, Line{Value: "*** " + stamp + " ***", Bold: true})
	}
	title := "SERVICE VOUCHER"
	if r.Rev > 1 {
		title = fmt.Sprintf("AMENDED SERVICE VOUCHER - revision %d, replaces revision %d", r.Rev, r.Rev-1)
	}
	out = append(out, Line{Value: title, Bold: true})
	add("Voucher no.", fmt.Sprintf("%s  (revision %d)", r.Number, r.Rev))
	add("Check code", r.Code)
	add("Issued on", r.IssuedOn.Long())
	add("Issued by", strings.Join(nonEmpty(r.Operator.Name, r.Operator.Phone, r.Operator.Email), " · "))
	add("", r.Operator.Address)
	add("To", strings.Join(nonEmpty(r.Supplier.Name, r.Supplier.City), ", "))
	add("Our booking ref.", r.BookingRef)
	if r.Rev > 1 {
		add("What changed", r.Reason)
	}
	add("Service", serviceName(r.Service))
	add("Lead guest", r.LeadGuest)
	if len(r.Guests) > 0 {
		add("Other guests", strings.Join(r.Guests, "; "))
	}
	pax := plural(r.Adults, "adult", "adults")
	if r.Children > 0 {
		pax += ", " + plural(r.Children, "child", "children")
	}
	add("Guests", pax)
	switch r.Service {
	case Hotel:
		add("Check-in", r.Start.Long())
		add("Check-out", r.End.Long())
		add("Nights", fmt.Sprint(r.Nights()))
		add("Rooms", fmt.Sprintf("%d x %s", r.Rooms, r.RoomType))
		add("Meal plan", r.MealPlan)
	case Transport:
		if r.End != "" && r.End != r.Start {
			add("Dates", r.Start.Long()+" to "+r.End.Long())
		} else {
			add("Date", r.Start.Long())
		}
		add("Vehicle", r.Vehicle)
		pick := r.Pickup
		if r.PickupTime != "" {
			pick += " at " + r.PickupTime
		}
		add("Pick-up", pick)
		add("Drop", r.Drop)
	case Activity:
		add("Date", r.Start.Long())
		add("Time", r.ActivityTime)
		add("Activity", r.ActivityName)
	default:
		if r.End != "" && r.End != r.Start {
			add("Dates", r.Start.Long()+" to "+r.End.Long())
		} else {
			add("Date", r.Start.Long())
		}
	}
	add("Details", r.Details)
	if len(r.Inclusions) > 0 {
		out = append(out, Line{Value: "Included:", Bold: true})
		for _, inc := range r.Inclusions {
			out = append(out, Line{Value: "- " + inc})
		}
	} else {
		out = append(out, Line{Label: "Included", Value: "nothing listed beyond the service above"})
	}
	out = append(out, Line{Value: "Billing:", Bold: true}, Line{Value: BillingText(r)})
	add("", r.BillingNote)
	if r.ShowAmount {
		add("Agreed amount", r.Agreed.Format(r.Currency))
	}
	if r.Billing != BillGuest {
		add("", "Quote voucher no. "+r.Number+" on your bill.")
	}
	out = append(out,
		Line{Value: "Please reply by WhatsApp:", Bold: true},
		Line{Label: "To confirm", Value: fmt.Sprintf("CONFIRMED %s %s <your confirmation no.>", r.Number, r.Code)},
		Line{Label: "When used", Value: fmt.Sprintf("REDEEMED %s %s", r.Number, r.Code)},
		Line{Label: "If no-show", Value: fmt.Sprintf("NOSHOW %s %s", r.Number, r.Code)},
	)
	return out
}

// CancelLayout is the cancellation notice for a voucher.
func CancelLayout(v *VoucherView) []Line {
	l := v.Latest
	when := l.Start.Long()
	if l.End != "" && l.End != l.Start {
		when += " to " + l.End.Long()
	}
	return []Line{
		{Value: "CANCELLATION NOTICE", Bold: true},
		{Label: "Voucher no.", Value: l.Number + "  (every revision)"},
		{Label: "From", Value: l.Operator.Name},
		{Label: "To", Value: l.Supplier.Name},
		{Label: "Lead guest", Value: l.LeadGuest},
		{Label: "Service", Value: serviceName(l.Service) + ", " + when},
		{Label: "Reason", Value: v.Cancelled.Reason},
		{Value: "Please release this booking and do not honour or bill this voucher. Reply to confirm you have released it."},
	}
}

func nonEmpty(xs ...string) []string {
	out := []string{}
	for _, x := range xs {
		if strings.TrimSpace(x) != "" {
			out = append(out, x)
		}
	}
	return out
}

// MessageText renders lines as a WhatsApp message (*bold* is WhatsApp's own).
func MessageText(lines []Line) string {
	var b strings.Builder
	for _, l := range lines {
		switch {
		case l.Bold:
			b.WriteString("\n*" + l.Value + "*\n")
		case l.Label != "":
			b.WriteString(l.Label + ": " + l.Value + "\n")
		default:
			b.WriteString(l.Value + "\n")
		}
	}
	return strings.TrimSpace(b.String())
}

// WaLink builds the click-to-chat link the operator taps on their own
// device. Nothing is sent by this tool. An empty phone gives an empty link.
func WaLink(phoneDigits, text string) string {
	if phoneDigits == "" {
		return ""
	}
	// %20, not "+", for a space: the form WhatsApp's own click-to-chat example uses.
	return "https://wa.me/" + phoneDigits + "?text=" + strings.ReplaceAll(url.QueryEscape(text), "+", "%20")
}

// Reply is a supplier's WhatsApp reply read back into its parts.
type Reply struct {
	Action string `json:"action"` // confirm, redeem, no-show
	Number string `json:"number"`
	Code   string `json:"code"`
	Rest   string `json:"rest"`
}

// ParseReply reads "CONFIRMED SV-2026-0001 K7Q2XM HTL5531" and the like. It
// is forgiving of case and spacing and strict about everything else: a reply
// it cannot read is an error, never a guess.
func ParseReply(text string) (Reply, error) {
	f := strings.Fields(strings.ToUpper(strings.NewReplacer(",", " ", ":", " ", "#", " ").Replace(text)))
	var rp Reply
	if len(f) == 0 {
		return rp, fmt.Errorf("paste the supplier's reply first")
	}
	switch f[0] {
	case "CONFIRMED", "CONFIRM":
		rp.Action = "confirm"
	case "REDEEMED", "REDEEM", "USED":
		rp.Action = "redeem"
	case "NOSHOW", "NO-SHOW":
		rp.Action = "no-show"
	case "NO":
		if len(f) > 1 && f[1] == "SHOW" {
			rp.Action, f = "no-show", f[1:]
		}
	}
	if rp.Action == "" {
		return rp, fmt.Errorf("the reply does not start with CONFIRMED, REDEEMED or NOSHOW; record it with the form instead")
	}
	// The number may arrive as SV-2026-0001 or "SV 2026 0001".
	rest := strings.Join(f[1:], " ")
	parts := strings.Fields(strings.ReplaceAll(rest, "-", " "))
	if len(parts) < 3 || len(parts[1]) != 4 || len(parts[2]) < 4 || !plainDigits.MatchString(parts[1]) || !plainDigits.MatchString(parts[2]) {
		return rp, fmt.Errorf("no voucher number like SV-2026-0001 follows %s", f[0])
	}
	rp.Number = parts[0] + "-" + parts[1] + "-" + parts[2]
	if len(parts) > 3 {
		rp.Code = parts[3]
		rp.Rest = strings.Join(parts[4:], " ")
		// shortcut: a reference with hyphens comes back with spaces; the operator sees and can fix it in the form
	}
	if rp.Code == "" {
		return rp, fmt.Errorf("the reply has no check code after %s: confirm with the supplier which revision they hold", rp.Number)
	}
	return rp, nil
}
