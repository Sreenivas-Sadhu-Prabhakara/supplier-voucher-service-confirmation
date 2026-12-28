package voucher

import (
	"fmt"
	"sort"
)

// Flag is one thing about a voucher or bill that the operator should look at.
// Level is "bad" (money or a guest at risk), "warn" (needs an action) or
// "info" (worth knowing, may be fine).
type Flag struct {
	Level string `json:"level"`
	Code  string `json:"code"`
	Text  string `json:"text"`
}

// BillLine is one bill's claim against a voucher.
type BillLine struct {
	InvoiceID string `json:"invoiceId"`
	InvoiceNo string `json:"invoiceNo"`
	Amount    Minor  `json:"amountMinor"`
}

// VoucherView is everything known about one voucher number, replayed from
// the log. Nothing here is stored; it is worked out fresh every time.
type VoucherView struct {
	Number     string          `json:"number"`
	Latest     Revision        `json:"latest"`
	Revisions  []Revision      `json:"revisions"`
	SentRevs   []int           `json:"sentRevs"`
	CancelSent bool            `json:"cancelSent"`
	Confirmed  map[int]Confirm `json:"confirmed"`
	Cancelled  *Cancel         `json:"cancelled"`
	Redemption *Redeem         `json:"redemption"`
	Bills      []BillLine      `json:"bills"`
	Billed     Minor           `json:"billedMinor"`
	Status     string          `json:"status"`
	Flags      []Flag          `json:"flags"`
}

// InvoiceView is one supplier bill with its payments.
type InvoiceView struct {
	Invoice
	RecordedSeq int       `json:"recordedSeq"`
	Voided      *Void     `json:"voided"`
	Payments    []PayView `json:"payments"`
	Allocated   Minor     `json:"allocatedMinor"`
	Unmapped    Minor     `json:"unmappedMinor"`
	Paid        Minor     `json:"paidMinor"`
	Outstanding Minor     `json:"outstandingMinor"`
	Flags       []Flag    `json:"flags"`
}

type PayView struct {
	Payment
	Reversed *Reversal `json:"reversed"`
}

// Totals per currency. Accrued is the agreed amount of vouchers the supplier
// reports as used but has not billed yet: bills you should expect.
type Totals struct {
	Currency    Currency `json:"currency"`
	Billed      Minor    `json:"billedMinor"`
	Paid        Minor    `json:"paidMinor"`
	Outstanding Minor    `json:"outstandingMinor"`
	Unmapped    Minor    `json:"unmappedMinor"`
	Accrued     Minor    `json:"accruedMinor"`
	Unpriced    int      `json:"unpriced"` // used vouchers awaiting a bill with no agreed amount
}

// View is the whole register replayed.
type View struct {
	Vouchers []*VoucherView `json:"vouchers"`
	Invoices []*InvoiceView `json:"invoices"`
	Totals   []Totals       `json:"totals"`
}

// Derive replays the log. It works in passes by kind, not in log order, so
// the totals do not depend on the order in which corrections were recorded.
func Derive(entries []Entry, today Date, confirmAhead int) View {
	vs := map[string]*VoucherView{}
	for _, e := range entries {
		if r := e.Voucher; r != nil && (e.Kind == KindIssue || e.Kind == KindAmend) {
			v := vs[r.Number]
			if v == nil {
				v = &VoucherView{Number: r.Number, Confirmed: map[int]Confirm{}, SentRevs: []int{}, Bills: []BillLine{}}
				vs[r.Number] = v
			}
			v.Revisions = append(v.Revisions, *r)
		}
	}
	for _, v := range vs {
		sort.Slice(v.Revisions, func(i, j int) bool { return v.Revisions[i].Rev < v.Revisions[j].Rev })
		v.Latest = v.Revisions[len(v.Revisions)-1]
	}
	invs := map[string]*InvoiceView{}
	pays := map[string]*PayView{}
	for _, e := range entries {
		switch {
		case e.Sent != nil && vs[e.Sent.Number] != nil:
			v := vs[e.Sent.Number]
			if e.Sent.Cancellation {
				v.CancelSent = true
			} else {
				v.SentRevs = append(v.SentRevs, e.Sent.Rev)
			}
		case e.Confirm != nil && vs[e.Confirm.Number] != nil:
			vs[e.Confirm.Number].Confirmed[e.Confirm.Rev] = *e.Confirm
		case e.Cancel != nil && vs[e.Cancel.Number] != nil:
			c := *e.Cancel
			vs[e.Cancel.Number].Cancelled = &c
		case e.Redeem != nil && vs[e.Redeem.Number] != nil:
			r := *e.Redeem
			vs[e.Redeem.Number].Redemption = &r
		case e.Invoice != nil:
			invs[e.Invoice.ID] = &InvoiceView{Invoice: *e.Invoice, RecordedSeq: e.Seq, Payments: []PayView{}}
		case e.Payment != nil:
			pays[e.Payment.ID] = &PayView{Payment: *e.Payment}
		}
	}
	for _, e := range entries {
		if e.Void != nil && invs[e.Void.InvoiceID] != nil {
			d := *e.Void
			invs[e.Void.InvoiceID].Voided = &d
		}
		if e.Reversal != nil && pays[e.Reversal.PaymentID] != nil {
			r := *e.Reversal
			pays[e.Reversal.PaymentID].Reversed = &r
		}
	}
	payIDs := keys(pays)
	for _, id := range payIDs {
		p := pays[id]
		if inv := invs[p.InvoiceID]; inv != nil {
			inv.Payments = append(inv.Payments, *p)
		}
	}

	out := View{Vouchers: []*VoucherView{}, Invoices: []*InvoiceView{}}
	for _, id := range keys(invs) {
		inv := invs[id]
		for _, l := range inv.Lines {
			inv.Allocated += l.Amount
		}
		inv.Unmapped = inv.Total - inv.Allocated
		for _, p := range inv.Payments {
			if p.Reversed == nil {
				inv.Paid += p.Amount
			}
		}
		inv.Outstanding = inv.Total - inv.Paid
		inv.Flags = []Flag{}
		if inv.Voided != nil {
			inv.Outstanding = 0
			inv.Flags = append(inv.Flags, Flag{"info", "voided", "Voided: " + inv.Voided.Reason + ". It counts for nothing."})
		} else {
			for _, l := range inv.Lines {
				if v := vs[l.Number]; v != nil {
					v.Bills = append(v.Bills, BillLine{InvoiceID: inv.ID, InvoiceNo: inv.InvoiceNo, Amount: l.Amount})
					v.Billed += l.Amount
				}
			}
			if inv.Unmapped > 0 {
				inv.Flags = append(inv.Flags, Flag{"bad", "unmapped", fmt.Sprintf("%s of this bill is not tied to any voucher: find the voucher or dispute it with the supplier", inv.Unmapped.Format(inv.Currency))})
			}
			if inv.Outstanding > 0 {
				inv.Flags = append(inv.Flags, Flag{"warn", "outstanding", fmt.Sprintf("%s still to pay", inv.Outstanding.Format(inv.Currency))})
			}
		}
		out.Invoices = append(out.Invoices, inv)
	}
	sort.Slice(out.Invoices, func(i, j int) bool { return out.Invoices[i].ID < out.Invoices[j].ID })

	for _, n := range keys(vs) {
		v := vs[n]
		v.Status, v.Flags = judge(v, today, confirmAhead)
		out.Vouchers = append(out.Vouchers, v)
	}
	sort.Slice(out.Vouchers, func(i, j int) bool { return out.Vouchers[i].Number < out.Vouchers[j].Number })
	out.Totals = totals(out)
	return out
}

func judge(v *VoucherView, today Date, confirmAhead int) (string, []Flag) {
	l := v.Latest
	f := []Flag{}
	add := func(level, code, format string, a ...any) {
		f = append(f, Flag{level, code, fmt.Sprintf(format, a...)})
	}
	sentLatest := containsInt(v.SentRevs, l.Rev)
	lastDay := l.End
	if lastDay == "" {
		lastDay = l.Start
	}
	status := "Prepared, not marked sent"
	switch {
	case v.Cancelled != nil:
		status = "Cancelled"
	case v.Redemption != nil && v.Redemption.Outcome == "no-show":
		status = "No-show reported"
	case v.Redemption != nil:
		status = "Used (redeemed)"
	case v.Confirmed[l.Rev].Number != "":
		status = "Confirmed by supplier"
	case sentLatest:
		status = "Sent, awaiting supplier confirmation"
	}
	if v.Cancelled != nil {
		if !v.CancelSent && (len(v.SentRevs) > 0 || len(v.Confirmed) > 0) {
			add("bad", "cancel-not-sent", "Cancelled here, but no cancellation notice is marked sent: the supplier may still hold the booking")
		}
	} else if v.Redemption == nil {
		if !sentLatest {
			older := 0
			for _, s := range v.SentRevs {
				if s > older {
					older = s
				}
			}
			if older > 0 {
				add("bad", "stale-sent", "The supplier holds revision %d; revision %d replaced it and is not marked sent", older, l.Rev)
			} else {
				add("warn", "not-sent", "Not marked sent to the supplier")
			}
		}
		if v.Confirmed[l.Rev].Number == "" && today.DaysUntil(l.Start) <= confirmAhead {
			if today.DaysUntil(l.Start) < 0 {
				add("bad", "unconfirmed", "Service began %s and revision %d has no supplier confirmation", l.Start.Long(), l.Rev)
			} else {
				add("bad", "unconfirmed", "Service begins %s and revision %d has no supplier confirmation", l.Start.Long(), l.Rev)
			}
		}
		if lastDay.Before(today) {
			add("warn", "no-redemption", "Service ended %s and no use or no-show is recorded: ask the supplier", lastDay.Long())
		}
	}
	if r := v.Redemption; r != nil {
		if v.Cancelled != nil {
			add("bad", "redeemed-cancelled", "The supplier reports this cancelled voucher as %s", outcomeText(r.Outcome))
		}
		if r.Rev < l.Rev {
			add("bad", "redeemed-old-rev", "Redeemed against revision %d, which revision %d replaced: check what the supplier actually provided", r.Rev, l.Rev)
		}
		if !r.CodeMatched {
			add("info", "no-code", "Recorded without the voucher's check code; matched by number alone")
		}
	}
	agreed := l.Agreed
	switch {
	case v.Billed > 0 && v.Cancelled != nil:
		add("bad", "billed-cancelled", "Billed %s although cancelled", v.Billed.Format(l.Currency))
	case v.Billed > 0 && v.Redemption == nil:
		add("bad", "billed-not-redeemed", "Billed %s but the supplier has not reported the service as used", v.Billed.Format(l.Currency))
	case v.Billed > 0 && v.Redemption.Outcome == "no-show":
		add("warn", "billed-noshow", "Billed %s for a no-show: allowed only if your contract has a no-show charge", v.Billed.Format(l.Currency))
	}
	if v.Billed > 0 && l.Billing == BillGuest {
		add("bad", "guest-pays-billed", "The voucher tells the supplier the guest pays directly, yet it was billed to you")
	}
	if v.Billed > 0 && agreed == 0 {
		add("warn", "no-agreed", "No agreed amount on this voucher, so the %s billed cannot be checked", v.Billed.Format(l.Currency))
	}
	if agreed > 0 && v.Billed > agreed {
		add("bad", "over-billed", "Billed %s against an agreed %s: %s over", v.Billed.Format(l.Currency), agreed.Format(l.Currency), (v.Billed - agreed).Format(l.Currency))
	}
	if len(v.Bills) > 1 {
		add("warn", "multiple-bills", "Billed on %d separate bills: make sure it is not the same charge twice", len(v.Bills))
	}
	if v.Redemption != nil && v.Redemption.Outcome == "used" && v.Cancelled == nil && v.Billed == 0 && l.Billing != BillGuest {
		add("info", "awaiting-bill", "Used; no bill from the supplier recorded yet")
	}
	return status, f
}

func totals(v View) []Totals {
	by := map[Currency]*Totals{}
	get := func(c Currency) *Totals {
		if by[c] == nil {
			by[c] = &Totals{Currency: c}
		}
		return by[c]
	}
	for _, inv := range v.Invoices {
		if inv.Voided != nil {
			continue
		}
		t := get(inv.Currency)
		t.Billed += inv.Total
		t.Paid += inv.Paid
		t.Outstanding += inv.Outstanding
		t.Unmapped += inv.Unmapped
	}
	for _, vv := range v.Vouchers {
		for _, fl := range vv.Flags {
			if fl.Code == "awaiting-bill" {
				t := get(vv.Latest.Currency)
				if vv.Latest.Agreed == 0 {
					t.Unpriced++
				}
				t.Accrued += vv.Latest.Agreed
			}
		}
	}
	out := []Totals{}
	for _, c := range []Currency{INR, PHP} {
		if by[c] != nil {
			out = append(out, *by[c])
		}
	}
	return out
}

func outcomeText(o string) string {
	if o == "no-show" {
		return "a no-show"
	}
	return "used"
}

func containsInt(xs []int, x int) bool {
	for _, y := range xs {
		if y == x {
			return true
		}
	}
	return false
}

func keys[T any](m map[string]T) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// Item is one line of the attention list.
type Item struct {
	Level string `json:"level"`
	Ref   string `json:"ref"`
	What  string `json:"what"`
	Text  string `json:"text"`
	Date  Date   `json:"date"`
}

// Attention gathers every bad and warn flag, worst first and soonest first.
func Attention(v View) []Item {
	out := []Item{}
	for _, vv := range v.Vouchers {
		for _, f := range vv.Flags {
			if f.Level != "info" {
				out = append(out, Item{f.Level, vv.Number, vv.Latest.Supplier.Name + " · " + vv.Latest.LeadGuest, f.Text, vv.Latest.Start})
			}
		}
	}
	for _, inv := range v.Invoices {
		for _, f := range inv.Flags {
			if f.Level != "info" {
				out = append(out, Item{f.Level, inv.ID, inv.Supplier + " bill " + inv.InvoiceNo, f.Text, inv.Date})
			}
		}
	}
	rank := map[string]int{"bad": 0, "warn": 1}
	sort.SliceStable(out, func(i, j int) bool {
		if rank[out[i].Level] != rank[out[j].Level] {
			return rank[out[i].Level] < rank[out[j].Level]
		}
		return out[i].Date < out[j].Date
	})
	return out
}
