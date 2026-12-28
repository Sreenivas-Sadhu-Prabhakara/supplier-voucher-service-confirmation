package voucher

import (
	"crypto/rand"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Format tags the data file as a whole.
const Format = "svsc-register-v1"

// Settings are the operator's own details and the tool's conventions.
type Settings struct {
	OperatorName    string   `json:"operatorName"`
	OperatorPhone   string   `json:"operatorPhone"`
	OperatorEmail   string   `json:"operatorEmail"`
	OperatorAddress string   `json:"operatorAddress"`
	Prefix          string   `json:"prefix"`
	DefaultCurrency Currency `json:"defaultCurrency"`
	// ConfirmAheadDays: how many days before a service an unconfirmed voucher
	// turns red. This tool's own convention, not anybody's rule.
	ConfirmAheadDays int `json:"confirmAheadDays"`
}

// DefaultSettings is what a new register starts with.
func DefaultSettings() Settings {
	return Settings{Prefix: "SV", DefaultCurrency: INR, ConfirmAheadDays: 3}
}

// Supplier is master data: a hotel, transporter or activity provider. It can
// be edited, because every voucher keeps its own copy of what it said.
type Supplier struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Kind  string `json:"kind"`
	Phone string `json:"phone"` // digits for wa.me, no plus
	City  string `json:"city"`
	Email string `json:"email"`
	Notes string `json:"notes"`
}

// Register is the data file: settings, the supplier list, and the log.
type Register struct {
	Format    string     `json:"format"`
	Settings  Settings   `json:"settings"`
	Suppliers []Supplier `json:"suppliers"`
	Entries   []Entry    `json:"entries"`
}

// New starts an empty register.
func New() *Register {
	return &Register{Format: Format, Settings: DefaultSettings(), Suppliers: []Supplier{}, Entries: []Entry{}}
}

// Normalise fills what an older or hand-made file left out.
func (r *Register) Normalise() {
	if r.Format == "" {
		r.Format = Format
	}
	if r.Suppliers == nil {
		r.Suppliers = []Supplier{}
	}
	if r.Entries == nil {
		r.Entries = []Entry{}
	}
	if r.Settings.Prefix == "" {
		r.Settings.Prefix = "SV"
	}
	if r.Settings.DefaultCurrency == "" {
		r.Settings.DefaultCurrency = INR
	}
}

// ErrBroken stops every write while the chain does not verify: appending to
// a broken chain would bury the break under new, valid-looking entries.
var ErrBroken = errors.New("the register's hash chain does not verify, so nothing new can be recorded: put your backup copy of the data file in place")

func (r *Register) append(e Entry, now time.Time) error {
	if rep := Verify(r.Entries); !rep.OK {
		return fmt.Errorf("%w (%s)", ErrBroken, rep.Problem)
	}
	e.V = EntryVersion
	e.Seq = len(r.Entries) + 1
	e.RecordedAt = now.UTC().Truncate(time.Second)
	if e.Seq > 1 {
		e.Prev = r.Entries[e.Seq-2].Hash
	}
	h, err := hashEntry(e)
	if err != nil {
		return err
	}
	e.Hash = h
	r.Entries = append(r.Entries, e)
	return nil
}

func (r *Register) view(now time.Time) View {
	return Derive(r.Entries, DateOf(now), r.Settings.ConfirmAheadDays)
}

func (r *Register) find(now time.Time, number string) (*VoucherView, error) {
	k := Key(number)
	for _, v := range r.view(now).Vouchers {
		if Key(v.Number) == k {
			return v, nil
		}
	}
	return nil, fmt.Errorf("there is no voucher %q in this register", number)
}

// Supplier looks a supplier up by id.
func (r *Register) Supplier(id string) (Supplier, bool) {
	for _, s := range r.Suppliers {
		if s.ID == id {
			return s, true
		}
	}
	return Supplier{}, false
}

// ---------- settings and suppliers ----------

var prefixRe = regexp.MustCompile(`^[A-Z0-9]{1,6}$`)

// SetSettings validates and stores the operator's settings.
func (r *Register) SetSettings(s Settings) error {
	var err error
	for _, f := range []struct {
		name string
		v    *string
		max  int
	}{{"The operator name", &s.OperatorName, 100}, {"The operator phone", &s.OperatorPhone, 40}, {"The operator email", &s.OperatorEmail, 100}, {"The operator address", &s.OperatorAddress, 200}} {
		if *f.v, err = clean(f.name, *f.v, f.max); err != nil {
			return err
		}
	}
	s.Prefix = strings.ToUpper(strings.TrimSpace(s.Prefix))
	if !prefixRe.MatchString(s.Prefix) {
		return fmt.Errorf("the voucher prefix %q must be 1 to 6 capital letters or digits", s.Prefix)
	}
	if s.DefaultCurrency, err = ParseCurrency(string(s.DefaultCurrency)); err != nil {
		return err
	}
	if s.ConfirmAheadDays < 0 || s.ConfirmAheadDays > 60 {
		return fmt.Errorf("confirm-ahead days must be 0 to 60")
	}
	r.Settings = s
	return nil
}

// SupplierInput is a supplier as typed.
type SupplierInput struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Kind  string `json:"kind"`
	Phone string `json:"phone"`
	City  string `json:"city"`
	Email string `json:"email"`
	Notes string `json:"notes"`
}

// PutSupplier adds a supplier (empty id) or edits one. It returns the names
// already on the list that fold to the same key, so "Sea View" and "Seaview"
// do not become two suppliers without the operator seeing it.
func (r *Register) PutSupplier(in SupplierInput, allowLookalike bool) (Supplier, []string, error) {
	var err error
	s := Supplier{ID: in.ID}
	if s.Name, err = clean("The supplier name", in.Name, 100); err != nil {
		return s, nil, err
	}
	if s.Name == "" {
		return s, nil, errors.New("a supplier needs a name")
	}
	switch in.Kind {
	case Hotel, Transport, Activity, Other:
		s.Kind = in.Kind
	default:
		return s, nil, fmt.Errorf("%q is not a supplier kind: use hotel, transport, activity or other", in.Kind)
	}
	if s.Phone, err = WhatsAppNumber(in.Phone); err != nil {
		return s, nil, err
	}
	if s.City, err = clean("The city", in.City, 80); err != nil {
		return s, nil, err
	}
	if s.Email, err = clean("The email", in.Email, 100); err != nil {
		return s, nil, err
	}
	if s.Notes, err = clean("The notes", in.Notes, 300); err != nil {
		return s, nil, err
	}
	var alike []string
	for _, o := range r.Suppliers {
		if o.ID != s.ID && Key(o.Name) == Key(s.Name) {
			alike = append(alike, o.Name+" ("+o.ID+")")
		}
	}
	if len(alike) > 0 && !allowLookalike {
		return s, alike, fmt.Errorf("%q looks the same as %s already on the list: edit that one, or confirm this is a different supplier", s.Name, strings.Join(alike, ", "))
	}
	if s.ID == "" {
		s.ID = fmt.Sprintf("S-%03d", len(r.Suppliers)+1)
		r.Suppliers = append(r.Suppliers, s)
		return s, alike, nil
	}
	for i := range r.Suppliers {
		if r.Suppliers[i].ID == s.ID {
			r.Suppliers[i] = s
			return s, alike, nil
		}
	}
	return s, nil, fmt.Errorf("there is no supplier %q", s.ID)
}

// ---------- vouchers ----------

// VoucherInput is a voucher as typed in the form. Money and dates arrive as
// text and are parsed here, so the rules are in one tested place.
type VoucherInput struct {
	SupplierID   string `json:"supplierId"`
	Service      string `json:"service"`
	BookingRef   string `json:"bookingRef"`
	LeadGuest    string `json:"leadGuest"`
	Guests       string `json:"guests"` // one name per line, besides the lead guest
	Adults       int    `json:"adults"`
	Children     int    `json:"children"`
	Start        string `json:"start"`
	End          string `json:"end"`
	RoomType     string `json:"roomType"`
	Rooms        int    `json:"rooms"`
	MealPlan     string `json:"mealPlan"`
	Vehicle      string `json:"vehicle"`
	Pickup       string `json:"pickup"`
	PickupTime   string `json:"pickupTime"`
	Drop         string `json:"drop"`
	ActivityName string `json:"activityName"`
	ActivityTime string `json:"activityTime"`
	Details      string `json:"details"`
	Inclusions   string `json:"inclusions"` // one per line
	Billing      string `json:"billing"`
	BillingNote  string `json:"billingNote"`
	Currency     string `json:"currency"`
	Agreed       string `json:"agreed"`
	ShowAmount   bool   `json:"showAmount"`
	Reason       string `json:"reason"`
}

var clockRe = regexp.MustCompile(`^([01]\d|2[0-3]):[0-5]\d$`)

func lines(field, s string, max int) ([]string, error) {
	out := []string{}
	for _, l := range strings.Split(s, "\n") {
		c, err := clean(field, l, max)
		if err != nil {
			return nil, err
		}
		if c != "" {
			out = append(out, c)
		}
	}
	return out, nil
}

// build turns input into a revision's content, or says what is wrong.
func (r *Register) build(in VoucherInput, today Date) (Revision, error) {
	var rv Revision
	var err error
	sup, ok := r.Supplier(in.SupplierID)
	if !ok {
		return rv, errors.New("choose the supplier this voucher is for")
	}
	if r.Settings.OperatorName == "" {
		return rv, errors.New("put your business name in Settings first: the voucher tells the supplier whom to bill")
	}
	rv.Supplier = SupplierSnap{ID: sup.ID, Name: sup.Name, Phone: sup.Phone, City: sup.City}
	rv.Operator = OperatorSnap{Name: r.Settings.OperatorName, Phone: r.Settings.OperatorPhone, Email: r.Settings.OperatorEmail, Address: r.Settings.OperatorAddress}
	text := []struct {
		name string
		in   string
		out  *string
		max  int
	}{
		{"The booking reference", in.BookingRef, &rv.BookingRef, 40},
		{"The lead guest", in.LeadGuest, &rv.LeadGuest, 80},
		{"The room type", in.RoomType, &rv.RoomType, 80},
		{"The meal plan", in.MealPlan, &rv.MealPlan, 80},
		{"The vehicle", in.Vehicle, &rv.Vehicle, 80},
		{"The pick-up place", in.Pickup, &rv.Pickup, 120},
		{"The drop place", in.Drop, &rv.Drop, 120},
		{"The activity", in.ActivityName, &rv.ActivityName, 120},
		{"The details", in.Details, &rv.Details, 400},
		{"The billing note", in.BillingNote, &rv.BillingNote, 200},
		{"The reason", in.Reason, &rv.Reason, 200},
	}
	for _, t := range text {
		if *t.out, err = clean(t.name, t.in, t.max); err != nil {
			return rv, err
		}
	}
	if rv.LeadGuest == "" {
		return rv, errors.New("a voucher needs the lead guest's name, as the supplier will see it on their ID")
	}
	if rv.Guests, err = lines("A guest name", in.Guests, 80); err != nil {
		return rv, err
	}
	if rv.Inclusions, err = lines("An inclusion", in.Inclusions, 120); err != nil {
		return rv, err
	}
	if in.Adults < 1 || in.Adults > 500 || in.Children < 0 || in.Children > 500 {
		return rv, errors.New("a voucher needs at least one adult; guests are counted 0 to 500")
	}
	rv.Adults, rv.Children = in.Adults, in.Children
	if names := 1 + len(rv.Guests); names > rv.Adults+rv.Children {
		return rv, fmt.Errorf("%d guest names are listed but only %d guests are counted: fix the count or the names", names, rv.Adults+rv.Children)
	}
	if rv.Start, err = ParseDate(in.Start); err != nil {
		return rv, err
	}
	if rv.End, err = ParseDate(in.End); err != nil {
		return rv, err
	}
	if rv.Start == "" {
		return rv, errors.New("a voucher needs the date the service starts")
	}
	for _, t := range []struct{ name, v string }{{"The pick-up time", in.PickupTime}, {"The activity time", in.ActivityTime}} {
		if s := strings.TrimSpace(t.v); s != "" && !clockRe.MatchString(s) {
			return rv, fmt.Errorf("%s %q must be a 24-hour time like 07:30", t.name, t.v)
		}
	}
	rv.Service = in.Service
	switch in.Service {
	case Hotel:
		if rv.End == "" || !rv.Start.Before(rv.End) {
			return rv, errors.New("a hotel voucher needs a check-out date after the check-in date")
		}
		if rv.Start.DaysUntil(rv.End) > 90 {
			return rv, errors.New("more than 90 nights: split it into vouchers, or check the dates")
		}
		if rv.RoomType == "" || in.Rooms < 1 || in.Rooms > 200 {
			return rv, errors.New("a hotel voucher needs the room type and 1 to 200 rooms")
		}
		rv.Rooms = in.Rooms
	case Transport:
		if rv.Vehicle == "" || rv.Pickup == "" {
			return rv, errors.New("a transport voucher needs the vehicle and the pick-up place")
		}
		rv.PickupTime = strings.TrimSpace(in.PickupTime)
	case Activity:
		if rv.ActivityName == "" {
			return rv, errors.New("an activity voucher needs the activity")
		}
		rv.End = rv.Start
		rv.ActivityTime = strings.TrimSpace(in.ActivityTime)
	case Other:
		if rv.Details == "" {
			return rv, errors.New("say what the service is in the details")
		}
	default:
		return rv, fmt.Errorf("%q is not a service kind: use hotel, transport, activity or other", in.Service)
	}
	if rv.End != "" && rv.End.Before(rv.Start) {
		return rv, errors.New("the service ends before it starts")
	}
	if rv.Service != Hotel {
		rv.RoomType, rv.MealPlan = "", ""
	}
	if rv.Service != Transport {
		rv.Vehicle, rv.Pickup, rv.Drop = "", "", ""
	}
	if rv.Service != Activity {
		rv.ActivityName = ""
	}
	switch in.Billing {
	case BillOperator, BillOperatorExtras, BillGuest:
		rv.Billing = in.Billing
	default:
		return rv, errors.New("choose who pays the supplier")
	}
	cur := in.Currency
	if cur == "" {
		cur = string(r.Settings.DefaultCurrency)
	}
	if rv.Currency, err = ParseCurrency(cur); err != nil {
		return rv, err
	}
	if strings.TrimSpace(in.Agreed) != "" {
		if rv.Agreed, err = ParseMoney(in.Agreed); err != nil {
			return rv, err
		}
	}
	if rv.ShowAmount = in.ShowAmount; rv.ShowAmount && rv.Agreed == 0 {
		return rv, errors.New("there is no agreed amount to print on the voucher")
	}
	rv.IssuedOn = today
	return rv, nil
}

const codeAlphabet = "ACDEFGHJKMNPQRTUVWXY34679" // no 0/O, 1/I/L, 2/Z, 5/S, 8/B look-alikes

func newCode() string {
	b := make([]byte, 6)
	if _, err := rand.Read(b); err != nil {
		panic(err) // crypto/rand does not fail on a working system
	}
	for i := range b {
		b[i] = codeAlphabet[int(b[i])%len(codeAlphabet)]
	}
	return string(b)
}

func (r *Register) nextNumber(now time.Time) string {
	base := fmt.Sprintf("%s-%d-", r.Settings.Prefix, now.Year())
	max := 0
	for _, e := range r.Entries {
		if e.Kind == KindIssue && strings.HasPrefix(e.Voucher.Number, base) {
			if n, err := strconv.Atoi(strings.TrimPrefix(e.Voucher.Number, base)); err == nil && n > max {
				max = n
			}
		}
	}
	return fmt.Sprintf("%s%04d", base, max+1)
}

// Issue records a new voucher. Its number comes from the register, never
// from the operator, so two vouchers cannot share one.
func (r *Register) Issue(in VoucherInput, now time.Time) (Revision, error) {
	today := DateOf(now)
	rv, err := r.build(in, today)
	if err != nil {
		return rv, err
	}
	if rv.Start.Before(today) {
		return rv, fmt.Errorf("the service starts %s, before today: a voucher is issued ahead of the service", rv.Start.Long())
	}
	rv.Reason = ""
	rv.Number, rv.Rev, rv.Code = r.nextNumber(now), 1, newCode()
	return rv, r.append(Entry{Kind: KindIssue, Voucher: &rv}, now)
}

// Amend records a new revision. The old one stays in the register, marked
// superseded. It returns warnings the operator must see before relying on it.
func (r *Register) Amend(number string, in VoucherInput, now time.Time) (Revision, []string, error) {
	v, err := r.find(now, number)
	if err != nil {
		return Revision{}, nil, err
	}
	if v.Cancelled != nil {
		return Revision{}, nil, errors.New("this voucher is cancelled: issue a new one")
	}
	if v.Redemption != nil {
		return Revision{}, nil, errors.New("the supplier has already reported this voucher as used or a no-show; it cannot be changed now")
	}
	if in.SupplierID != v.Latest.Supplier.ID {
		return Revision{}, nil, errors.New("a voucher cannot move to another supplier: cancel it and issue a new one to the new supplier")
	}
	today := DateOf(now)
	rv, err := r.build(in, today)
	if err != nil {
		return rv, nil, err
	}
	if rv.Reason == "" {
		return rv, nil, errors.New("say why the voucher is being amended; the supplier will see it")
	}
	if rv.Start != v.Latest.Start && rv.Start.Before(today) {
		return rv, nil, fmt.Errorf("the new start date %s is before today", rv.Start.Long())
	}
	if rv.Currency != v.Latest.Currency && v.Billed > 0 {
		return rv, nil, errors.New("bills are already recorded against this voucher in its old currency")
	}
	rv.Number, rv.Rev, rv.Code = v.Number, v.Latest.Rev+1, newCode()
	var warn []string
	if len(v.SentRevs) > 0 {
		warn = append(warn, fmt.Sprintf("The supplier has revision %d. Send them revision %d and ask them to discard the old one; until you mark it sent, this voucher shows red.", v.Latest.Rev, rv.Rev))
	}
	if rv.Agreed != v.Latest.Agreed && v.Billed > 0 {
		warn = append(warn, fmt.Sprintf("Bills totalling %s are already recorded against this voucher. They are now checked against the new agreed amount %s, not the old %s.", v.Billed.Format(rv.Currency), rv.Agreed.Format(rv.Currency), v.Latest.Agreed.Format(rv.Currency)))
	}
	return rv, warn, r.append(Entry{Kind: KindAmend, Voucher: &rv}, now)
}

var channels = map[string]bool{"whatsapp": true, "email": true, "printed": true, "other": true}

// MarkSent records that the operator says they sent revision rev (which must
// be the latest), or the cancellation notice. It is the operator's statement,
// labelled so. The revision is checked, so a screen left open on revision 1
// cannot mark revision 2 sent after someone amends the voucher elsewhere.
func (r *Register) MarkSent(number string, rev int, cancellation bool, channel string, now time.Time) error {
	v, err := r.find(now, number)
	if err != nil {
		return err
	}
	if !cancellation && rev != v.Latest.Rev {
		if rev == 0 {
			return fmt.Errorf("say which revision of %s you sent; the latest is revision %d", v.Number, v.Latest.Rev)
		}
		return fmt.Errorf("you are marking revision %d of %s sent, but revision %d has replaced it: send revision %d and mark that one", rev, v.Number, v.Latest.Rev, v.Latest.Rev)
	}
	if !channels[channel] {
		return fmt.Errorf("%q is not a way of sending: use whatsapp, email, printed or other", channel)
	}
	if cancellation != (v.Cancelled != nil) {
		if cancellation {
			return errors.New("this voucher is not cancelled")
		}
		return errors.New("this voucher is cancelled: mark the cancellation notice sent instead")
	}
	return r.append(Entry{Kind: KindSent, Sent: &Sent{Number: v.Number, Rev: v.Latest.Rev, Cancellation: cancellation, Channel: channel}}, now)
}

// ConfirmInput is the supplier's confirmation of one revision.
type ConfirmInput struct {
	Number      string `json:"number"`
	Rev         int    `json:"rev"`
	Code        string `json:"code"`
	SupplierRef string `json:"supplierRef"`
	ConfirmedBy string `json:"confirmedBy"`
}

func revByCode(v *VoucherView, code string) (int, bool) {
	k := strings.ToUpper(Key(code))
	for _, rv := range v.Revisions {
		if rv.Code == k {
			return rv.Rev, true
		}
	}
	return 0, false
}

// Confirm records the supplier's confirmation. A confirmation belongs to the
// revision it was given for; amending the voucher does not carry it over.
func (r *Register) Confirm(in ConfirmInput, now time.Time) (Confirm, error) {
	v, err := r.find(now, in.Number)
	if err != nil {
		return Confirm{}, err
	}
	if v.Cancelled != nil {
		return Confirm{}, errors.New("this voucher is cancelled")
	}
	rev := in.Rev
	if strings.TrimSpace(in.Code) != "" {
		var ok bool
		if rev, ok = revByCode(v, in.Code); !ok {
			return Confirm{}, fmt.Errorf("the code %q does not belong to voucher %s: check the voucher number and the code", in.Code, v.Number)
		}
	}
	if rev == 0 {
		rev = v.Latest.Rev
	}
	if rev < 1 || rev > v.Latest.Rev {
		return Confirm{}, fmt.Errorf("voucher %s has no revision %d", v.Number, rev)
	}
	if c, ok := v.Confirmed[rev]; ok {
		return Confirm{}, fmt.Errorf("revision %d is already confirmed (supplier reference %q)", rev, c.SupplierRef)
	}
	c := Confirm{Number: v.Number, Rev: rev}
	if c.SupplierRef, err = clean("The supplier's reference", in.SupplierRef, 60); err != nil {
		return c, err
	}
	if c.ConfirmedBy, err = clean("Who confirmed", in.ConfirmedBy, 80); err != nil {
		return c, err
	}
	if c.SupplierRef == "" && c.ConfirmedBy == "" {
		return c, errors.New("record the supplier's confirmation number or the name of the person who confirmed")
	}
	return c, r.append(Entry{Kind: KindConfirm, Confirm: &c}, now)
}

// CancelVoucher records a cancellation. The number is never reused.
func (r *Register) CancelVoucher(number, reason string, now time.Time) ([]string, error) {
	v, err := r.find(now, number)
	if err != nil {
		return nil, err
	}
	if v.Cancelled != nil {
		return nil, errors.New("this voucher is already cancelled")
	}
	if v.Redemption != nil {
		return nil, errors.New("the supplier has already reported this voucher as used or a no-show")
	}
	if reason, err = clean("The reason", reason, 200); err != nil {
		return nil, err
	}
	if reason == "" {
		return nil, errors.New("say why the voucher is cancelled")
	}
	var warn []string
	if len(v.SentRevs) > 0 || len(v.Confirmed) > 0 {
		warn = append(warn, "The supplier has this voucher. Send them the cancellation notice and mark it sent, or they may hold the booking and bill for it.")
	}
	if v.Billed > 0 {
		warn = append(warn, fmt.Sprintf("Bills totalling %s are recorded against it; they now show as billed against a cancelled voucher.", v.Billed.Format(v.Latest.Currency)))
	}
	return warn, r.append(Entry{Kind: KindCancel, Cancel: &Cancel{Number: v.Number, Reason: reason}}, now)
}

// RedeemInput is what the supplier reported.
type RedeemInput struct {
	Number  string `json:"number"`
	Code    string `json:"code"`
	Outcome string `json:"outcome"`
	On      string `json:"on"`
	Via     string `json:"via"`
	Note    string `json:"note"`
}

var vias = map[string]bool{"whatsapp-reply": true, "call": true, "signed-copy": true, "email": true, "other": true}

// Redeem records the supplier's report that the service was used or the guest
// did not show. With the check code it is tied to the exact revision the
// supplier holds; without it, to the latest, and visibly so.
func (r *Register) Redeem(in RedeemInput, now time.Time) (Redeem, error) {
	v, err := r.find(now, in.Number)
	if err != nil {
		return Redeem{}, err
	}
	if v.Redemption != nil {
		return Redeem{}, fmt.Errorf("voucher %s is already recorded as %s on %s", v.Number, outcomeText(v.Redemption.Outcome), v.Redemption.On.Long())
	}
	rd := Redeem{Number: v.Number, Rev: v.Latest.Rev}
	if strings.TrimSpace(in.Code) != "" {
		var ok bool
		if rd.Rev, ok = revByCode(v, in.Code); !ok {
			return rd, fmt.Errorf("the code %q does not belong to voucher %s: check the voucher number and the code before recording it", in.Code, v.Number)
		}
		rd.CodeMatched = true
	}
	switch in.Outcome {
	case "used", "no-show":
		rd.Outcome = in.Outcome
	default:
		return rd, errors.New("say whether the supplier reports the service used or a no-show")
	}
	if !vias[in.Via] {
		return rd, errors.New("say how the supplier told you")
	}
	rd.Via = in.Via
	if rd.On, err = ParseDate(in.On); err != nil {
		return rd, err
	}
	if rd.On == "" {
		return rd, errors.New("give the date the supplier reports for it")
	}
	if DateOf(now).Before(rd.On) {
		return rd, fmt.Errorf("%s is in the future", rd.On.Long())
	}
	start := v.Latest.Start
	for _, x := range v.Revisions {
		if x.Rev == rd.Rev {
			start = x.Start
		}
	}
	if rd.On.Before(start) {
		return rd, fmt.Errorf("the service starts %s; a report dated %s is before it", start.Long(), rd.On.Long())
	}
	if rd.Note, err = clean("The note", in.Note, 300); err != nil {
		return rd, err
	}
	return rd, r.append(Entry{Kind: KindRedeem, Redeem: &rd}, now)
}

// ---------- bills and payments ----------

// InvoiceInput is a supplier bill as typed.
type InvoiceInput struct {
	SupplierID string `json:"supplierId"`
	InvoiceNo  string `json:"invoiceNo"`
	Date       string `json:"date"`
	Currency   string `json:"currency"`
	Total      string `json:"total"`
	Lines      []struct {
		Number string `json:"number"`
		Amount string `json:"amount"`
	} `json:"lines"`
	Note string `json:"note"`
}

// RecordInvoice records a supplier bill and ties it to vouchers. Everything
// that would make the mapping wrong is refused here; what is merely doubtful
// (billed before use, over the agreed amount) is recorded and flagged.
func (r *Register) RecordInvoice(in InvoiceInput, now time.Time) (Invoice, error) {
	var inv Invoice
	var err error
	sup, ok := r.Supplier(in.SupplierID)
	if !ok {
		return inv, errors.New("choose the supplier who sent this bill")
	}
	inv.SupplierID, inv.Supplier = sup.ID, sup.Name
	if inv.InvoiceNo, err = clean("The bill number", in.InvoiceNo, 40); err != nil {
		return inv, err
	}
	if Key(inv.InvoiceNo) == "" {
		return inv, errors.New("give the supplier's bill number")
	}
	view := r.view(now)
	for _, o := range view.Invoices {
		if o.Voided == nil && o.SupplierID == sup.ID && Key(o.InvoiceNo) == Key(inv.InvoiceNo) {
			return inv, fmt.Errorf("bill %q from %s is already recorded as %s (%s): void that one first if it was entered wrongly", inv.InvoiceNo, sup.Name, o.ID, o.InvoiceNo)
		}
	}
	if inv.Date, err = ParseDate(in.Date); err != nil {
		return inv, err
	}
	if inv.Date == "" || DateOf(now).Before(inv.Date) {
		return inv, errors.New("give the bill's date, not later than today")
	}
	if inv.Currency, err = ParseCurrency(in.Currency); err != nil {
		return inv, err
	}
	if inv.Total, err = ParseMoney(in.Total); err != nil {
		return inv, fmt.Errorf("bill total: %w", err)
	}
	if inv.Total == 0 {
		return inv, errors.New("a bill of nothing is not a bill")
	}
	if len(in.Lines) == 0 {
		return inv, errors.New("tie the bill to at least one voucher; every bill must map to a voucher")
	}
	seen := map[string]bool{}
	inv.Lines = []Alloc{}
	var sum Minor
	for _, l := range in.Lines {
		var v *VoucherView
		for _, x := range view.Vouchers {
			if Key(x.Number) == Key(l.Number) {
				v = x
			}
		}
		if v == nil {
			return inv, fmt.Errorf("there is no voucher %q in this register", l.Number)
		}
		if v.Latest.Supplier.ID != sup.ID {
			return inv, fmt.Errorf("voucher %s was issued to %s, not to %s", v.Number, v.Latest.Supplier.Name, sup.Name)
		}
		if v.Latest.Currency != inv.Currency {
			return inv, fmt.Errorf("voucher %s is in %s; this bill is in %s", v.Number, v.Latest.Currency, inv.Currency)
		}
		if seen[v.Number] {
			return inv, fmt.Errorf("voucher %s is listed twice on this bill: put it once with the combined amount", v.Number)
		}
		seen[v.Number] = true
		amt, err := ParseMoney(l.Amount)
		if err != nil {
			return inv, fmt.Errorf("amount for %s: %w", v.Number, err)
		}
		if amt == 0 {
			return inv, fmt.Errorf("the amount for %s is nothing", v.Number)
		}
		sum += amt
		inv.Lines = append(inv.Lines, Alloc{Number: v.Number, Amount: amt})
	}
	if sum > inv.Total {
		return inv, fmt.Errorf("the voucher lines add up to %s, more than the bill total %s", sum.Format(inv.Currency), inv.Total.Format(inv.Currency))
	}
	if inv.Note, err = clean("The note", in.Note, 300); err != nil {
		return inv, err
	}
	inv.ID = fmt.Sprintf("B-%04d", len(view.Invoices)+1)
	return inv, r.append(Entry{Kind: KindInvoice, Invoice: &inv}, now)
}

func (r *Register) invoice(now time.Time, id string) (*InvoiceView, error) {
	for _, inv := range r.view(now).Invoices {
		if inv.ID == id {
			return inv, nil
		}
	}
	return nil, fmt.Errorf("there is no bill %q", id)
}

// VoidInvoice cancels a wrongly entered bill. It stays in the register,
// struck through, with the reason.
func (r *Register) VoidInvoice(id, reason string, now time.Time) error {
	inv, err := r.invoice(now, id)
	if err != nil {
		return err
	}
	if inv.Voided != nil {
		return errors.New("this bill is already voided")
	}
	if inv.Paid > 0 {
		return fmt.Errorf("%s has been paid against this bill: reverse those payments first", inv.Paid.Format(inv.Currency))
	}
	if reason, err = clean("The reason", reason, 200); err != nil || reason == "" {
		return errors.New("say why the bill is voided (200 characters at most)")
	}
	return r.append(Entry{Kind: KindVoid, Void: &Void{InvoiceID: id, Reason: reason}}, now)
}

// PayInput is a payment as typed.
type PayInput struct {
	InvoiceID string `json:"invoiceId"`
	Amount    string `json:"amount"`
	On        string `json:"on"`
	Ref       string `json:"ref"`
}

// RecordPayment records money paid against a bill. Paying more than is
// outstanding is refused.
func (r *Register) RecordPayment(in PayInput, now time.Time) (Payment, error) {
	var p Payment
	inv, err := r.invoice(now, in.InvoiceID)
	if err != nil {
		return p, err
	}
	if inv.Voided != nil {
		return p, errors.New("this bill is voided")
	}
	if p.Amount, err = ParseMoney(in.Amount); err != nil {
		return p, err
	}
	if p.Amount == 0 {
		return p, errors.New("a payment of nothing is not a payment")
	}
	if p.Amount > inv.Outstanding {
		return p, fmt.Errorf("%s is more than the %s outstanding on this bill", p.Amount.Format(inv.Currency), inv.Outstanding.Format(inv.Currency))
	}
	if p.On, err = ParseDate(in.On); err != nil {
		return p, err
	}
	if p.On == "" || DateOf(now).Before(p.On) {
		return p, errors.New("give the date it was paid, not later than today")
	}
	if p.Ref, err = clean("The payment reference", in.Ref, 60); err != nil {
		return p, err
	}
	n := 0
	for _, e := range r.Entries {
		if e.Kind == KindPayment {
			n++
		}
	}
	p.ID, p.InvoiceID = fmt.Sprintf("P-%04d", n+1), inv.ID
	return p, r.append(Entry{Kind: KindPayment, Payment: &p}, now)
}

// ReversePayment undoes a payment recorded in error. The payment stays,
// marked reversed.
func (r *Register) ReversePayment(id, reason string, now time.Time) error {
	for _, inv := range r.view(now).Invoices {
		for _, p := range inv.Payments {
			if p.ID != id {
				continue
			}
			if p.Reversed != nil {
				return errors.New("this payment is already reversed")
			}
			reason, err := clean("The reason", reason, 200)
			if err != nil || reason == "" {
				return errors.New("say why the payment is reversed (200 characters at most)")
			}
			return r.append(Entry{Kind: KindReversal, Reversal: &Reversal{PaymentID: id, Reason: reason}}, now)
		}
	}
	return fmt.Errorf("there is no payment %q", id)
}
