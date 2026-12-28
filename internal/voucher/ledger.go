package voucher

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"
)

// EntryVersion tags the canonical form an entry is hashed under. A later
// field added to Entry gets a new tag; old entries keep hashing under theirs.
const EntryVersion = "svsc-entry-v1"

// Entry kinds. The log only ever grows: there is no edit and no delete. A
// correction is a later entry (an amendment, a void, a reversal) that names
// the one it supersedes.
const (
	KindIssue    = "issue"
	KindAmend    = "amend"
	KindSent     = "sent"
	KindConfirm  = "confirm"
	KindCancel   = "cancel"
	KindRedeem   = "redeem"
	KindInvoice  = "invoice"
	KindVoid     = "void-invoice"
	KindPayment  = "payment"
	KindReversal = "reverse-payment"
)

// Entry is one line of the append-only register. RecordedAt is when this
// tool wrote it; any date a person asserts (redeemed on, invoice date, paid
// on) is a separate, labelled field inside the payload.
type Entry struct {
	V          string    `json:"v"`
	Seq        int       `json:"seq"`
	RecordedAt time.Time `json:"recordedAt"`
	Kind       string    `json:"kind"`
	Voucher    *Revision `json:"voucher,omitempty"`
	Sent       *Sent     `json:"sent,omitempty"`
	Confirm    *Confirm  `json:"confirm,omitempty"`
	Cancel     *Cancel   `json:"cancel,omitempty"`
	Redeem     *Redeem   `json:"redeem,omitempty"`
	Invoice    *Invoice  `json:"invoice,omitempty"`
	Void       *Void     `json:"void,omitempty"`
	Payment    *Payment  `json:"payment,omitempty"`
	Reversal   *Reversal `json:"reversal,omitempty"`
	Prev       string    `json:"prev"`
	Hash       string    `json:"hash"`
}

// Service kinds a voucher can be for.
const (
	Hotel     = "hotel"
	Transport = "transport"
	Activity  = "activity"
	Other     = "other"
)

// Billing modes. Each says who pays the supplier, printed on the voucher.
const (
	BillOperator       = "operator"
	BillOperatorExtras = "operator-extras-guest"
	BillGuest          = "guest"
)

// SupplierSnap and OperatorSnap are copies taken when a revision is issued,
// inside the hashed entry, so editing the supplier list later cannot change
// what an issued voucher said.
type SupplierSnap struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Phone string `json:"phone"`
	City  string `json:"city"`
}

type OperatorSnap struct {
	Name    string `json:"name"`
	Phone   string `json:"phone"`
	Email   string `json:"email"`
	Address string `json:"address"`
}

// Revision is one issued version of a voucher. Revision 1 is the original;
// each amendment is a new revision with its own check code.
type Revision struct {
	Number       string       `json:"number"`
	Rev          int          `json:"rev"`
	Code         string       `json:"code"`
	Supplier     SupplierSnap `json:"supplier"`
	Operator     OperatorSnap `json:"operator"`
	Service      string       `json:"service"`
	BookingRef   string       `json:"bookingRef"`
	LeadGuest    string       `json:"leadGuest"`
	Guests       []string     `json:"guests"`
	Adults       int          `json:"adults"`
	Children     int          `json:"children"`
	Start        Date         `json:"start"`
	End          Date         `json:"end"`
	RoomType     string       `json:"roomType,omitempty"`
	Rooms        int          `json:"rooms,omitempty"`
	MealPlan     string       `json:"mealPlan,omitempty"`
	Vehicle      string       `json:"vehicle,omitempty"`
	Pickup       string       `json:"pickup,omitempty"`
	PickupTime   string       `json:"pickupTime,omitempty"`
	Drop         string       `json:"drop,omitempty"`
	ActivityName string       `json:"activityName,omitempty"`
	ActivityTime string       `json:"activityTime,omitempty"`
	Details      string       `json:"details,omitempty"`
	Inclusions   []string     `json:"inclusions"`
	Billing      string       `json:"billing"`
	BillingNote  string       `json:"billingNote"`
	Currency     Currency     `json:"currency"`
	Agreed       Minor        `json:"agreedMinor"`
	ShowAmount   bool         `json:"showAmount"`
	IssuedOn     Date         `json:"issuedOn"`
	Reason       string       `json:"reason,omitempty"`
}

// Nights is the number of nights for a hotel voucher, derived from the dates
// and never typed, so it cannot disagree with them.
func (r Revision) Nights() int {
	if r.Service != Hotel || r.Start == "" || r.End == "" {
		return 0
	}
	return r.Start.DaysUntil(r.End)
}

// Sent is the operator's own statement that they sent a revision (or a
// cancellation notice) to the supplier. The tool never sends anything.
type Sent struct {
	Number       string `json:"number"`
	Rev          int    `json:"rev"`
	Cancellation bool   `json:"cancellation"`
	Channel      string `json:"channel"`
}

type Confirm struct {
	Number      string `json:"number"`
	Rev         int    `json:"rev"`
	SupplierRef string `json:"supplierRef"`
	ConfirmedBy string `json:"confirmedBy"`
}

type Cancel struct {
	Number string `json:"number"`
	Reason string `json:"reason"`
}

// Redeem records what the supplier reported: the service was used, or the
// guest did not show. On is the date the supplier gives, not today.
type Redeem struct {
	Number      string `json:"number"`
	Rev         int    `json:"rev"`
	Outcome     string `json:"outcome"`
	On          Date   `json:"on"`
	Via         string `json:"via"`
	CodeMatched bool   `json:"codeMatched"`
	Note        string `json:"note"`
}

// Invoice is a supplier's bill and the vouchers it is for.
type Invoice struct {
	ID         string   `json:"id"`
	SupplierID string   `json:"supplierId"`
	Supplier   string   `json:"supplier"`
	InvoiceNo  string   `json:"invoiceNo"`
	Date       Date     `json:"date"`
	Currency   Currency `json:"currency"`
	Total      Minor    `json:"totalMinor"`
	Lines      []Alloc  `json:"lines"`
	Note       string   `json:"note"`
}

type Alloc struct {
	Number string `json:"number"`
	Amount Minor  `json:"amountMinor"`
}

type Void struct {
	InvoiceID string `json:"invoiceId"`
	Reason    string `json:"reason"`
}

type Payment struct {
	ID        string `json:"id"`
	InvoiceID string `json:"invoiceId"`
	Amount    Minor  `json:"amountMinor"`
	On        Date   `json:"on"`
	Ref       string `json:"ref"`
}

type Reversal struct {
	PaymentID string `json:"paymentId"`
	Reason    string `json:"reason"`
}

// hashEntry is sha256 over the entry's canonical JSON with Hash empty. Prev
// is inside that JSON, so each entry commits to the whole chain before it.
func hashEntry(e Entry) (string, error) {
	if e.V != EntryVersion {
		return "", fmt.Errorf("entry %d has canonical form %q, which this version of the tool does not know", e.Seq, e.V)
	}
	e.Hash = ""
	raw, err := json.Marshal(e)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

// ChainReport is the result of re-walking the hash chain.
type ChainReport struct {
	OK      bool   `json:"ok"`
	Entries int    `json:"entries"`
	BreakAt int    `json:"breakAt"` // 1-based sequence number of the first bad entry, 0 if none
	Problem string `json:"problem"`
}

// Verify re-walks every entry and names the first one whose link or hash
// does not hold. An edited, removed, reordered or inserted entry breaks it.
func Verify(entries []Entry) ChainReport {
	prev := ""
	for i, e := range entries {
		if e.Seq != i+1 {
			return ChainReport{Entries: len(entries), BreakAt: i + 1, Problem: fmt.Sprintf("entry %d carries sequence number %d: an entry was removed, inserted or moved", i+1, e.Seq)}
		}
		if e.Prev != prev {
			return ChainReport{Entries: len(entries), BreakAt: i + 1, Problem: fmt.Sprintf("entry %d does not link to the entry before it", i+1)}
		}
		h, err := hashEntry(e)
		if err != nil {
			return ChainReport{Entries: len(entries), BreakAt: i + 1, Problem: err.Error()}
		}
		if h != e.Hash {
			return ChainReport{Entries: len(entries), BreakAt: i + 1, Problem: fmt.Sprintf("entry %d has been changed since it was recorded", i+1)}
		}
		prev = e.Hash
	}
	return ChainReport{OK: true, Entries: len(entries)}
}
