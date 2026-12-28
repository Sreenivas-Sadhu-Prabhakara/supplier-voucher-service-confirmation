package main

import (
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/sreenivas-sadhu-prabhakara/supplier-voucher-service-confirmation/internal/voucher"
)

const maxBodyBytes = 1 << 20

// Server wires the local interface and the JSON API over one Store. All of
// it is same-origin on the loopback address; nothing goes out.
type Server struct {
	store *Store
	ui    fs.FS
	mux   *http.ServeMux
	now   func() time.Time // "today" is taken at the moment of each request
}

// NewServer builds the router.
func NewServer(store *Store, ui fs.FS, now func() time.Time) *Server {
	s := &Server{store: store, ui: ui, mux: http.NewServeMux(), now: now}
	s.mux.Handle("GET /", http.FileServerFS(ui))
	s.mux.HandleFunc("GET /api/state", s.handleState)
	s.mux.HandleFunc("GET /api/voucher/message", s.handleMessage)
	s.mux.HandleFunc("GET /api/voucher/pdf", s.handlePDF)
	s.mux.HandleFunc("GET /api/bills.csv", s.handleCSV)
	s.mux.HandleFunc("POST /api/reply", s.handleReply)
	s.mux.HandleFunc("PUT /api/settings", s.handleSettings)
	s.mux.HandleFunc("PUT /api/supplier", s.handleSupplier)
	s.mux.HandleFunc("POST /api/voucher", s.handleIssue)
	s.mux.HandleFunc("POST /api/voucher/amend", s.handleAmend)
	s.mux.HandleFunc("POST /api/voucher/sent", s.handleSent)
	s.mux.HandleFunc("POST /api/voucher/confirm", s.handleConfirm)
	s.mux.HandleFunc("POST /api/voucher/cancel", s.handleCancel)
	s.mux.HandleFunc("POST /api/voucher/redeem", s.handleRedeem)
	s.mux.HandleFunc("POST /api/bill", s.handleBill)
	s.mux.HandleFunc("POST /api/bill/void", s.handleVoid)
	s.mux.HandleFunc("POST /api/payment", s.handlePayment)
	s.mux.HandleFunc("POST /api/payment/reverse", s.handleReverse)
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Frame-Options", "DENY")
	s.mux.ServeHTTP(w, r)
}

type stateResponse struct {
	Today     voucher.Date        `json:"today"`
	DataFile  string              `json:"dataFile"`
	Settings  voucher.Settings    `json:"settings"`
	Suppliers []voucher.Supplier  `json:"suppliers"`
	View      voucher.View        `json:"view"`
	Attention []voucher.Item      `json:"attention"`
	Chain     voucher.ChainReport `json:"chain"`
	Log       []logRow            `json:"log"`
}

// logRow is a short line per entry for the audit view.
type logRow struct {
	Seq        int       `json:"seq"`
	RecordedAt time.Time `json:"recordedAt"`
	Kind       string    `json:"kind"`
	Ref        string    `json:"ref"`
	Hash       string    `json:"hash"`
}

func entryRef(e voucher.Entry) string {
	switch {
	case e.Voucher != nil:
		return fmt.Sprintf("%s rev %d", e.Voucher.Number, e.Voucher.Rev)
	case e.Sent != nil:
		if e.Sent.Cancellation {
			return e.Sent.Number + " cancellation notice, " + e.Sent.Channel
		}
		return fmt.Sprintf("%s rev %d, %s", e.Sent.Number, e.Sent.Rev, e.Sent.Channel)
	case e.Confirm != nil:
		return fmt.Sprintf("%s rev %d", e.Confirm.Number, e.Confirm.Rev)
	case e.Cancel != nil:
		return e.Cancel.Number
	case e.Redeem != nil:
		return fmt.Sprintf("%s rev %d, %s", e.Redeem.Number, e.Redeem.Rev, e.Redeem.Outcome)
	case e.Invoice != nil:
		return e.Invoice.ID + " " + e.Invoice.InvoiceNo
	case e.Void != nil:
		return e.Void.InvoiceID
	case e.Payment != nil:
		return e.Payment.ID + " on " + e.Payment.InvoiceID
	case e.Reversal != nil:
		return e.Reversal.PaymentID
	}
	return ""
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	now := s.now()
	out := stateResponse{Today: voucher.DateOf(now), DataFile: s.store.Path(), Log: []logRow{}}
	s.store.Read(func(reg *voucher.Register) {
		out.Settings = reg.Settings
		out.Suppliers = append([]voucher.Supplier{}, reg.Suppliers...)
		out.View = voucher.Derive(reg.Entries, out.Today, reg.Settings.ConfirmAheadDays)
		out.Attention = voucher.Attention(out.View)
		out.Chain = voucher.Verify(reg.Entries)
		for _, e := range reg.Entries {
			out.Log = append(out.Log, logRow{e.Seq, e.RecordedAt, e.Kind, entryRef(e), e.Hash})
		}
	})
	writeJSON(w, http.StatusOK, out)
}

// lookup finds a voucher and one of its revisions (0 = latest).
func (s *Server) lookup(r *http.Request) (*voucher.VoucherView, voucher.Revision, string, error) {
	number := r.URL.Query().Get("number")
	rev := 0
	if raw := r.URL.Query().Get("rev"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil {
			return nil, voucher.Revision{}, "", fmt.Errorf("%q is not a revision number", raw)
		}
		rev = n
	}
	var found *voucher.VoucherView
	phone := ""
	now := s.now()
	s.store.Read(func(reg *voucher.Register) {
		for _, v := range voucher.Derive(reg.Entries, voucher.DateOf(now), reg.Settings.ConfirmAheadDays).Vouchers {
			if voucher.Key(v.Number) == voucher.Key(number) {
				found = v
			}
		}
		if found != nil {
			phone = found.Latest.Supplier.Phone
			if sup, ok := reg.Supplier(found.Latest.Supplier.ID); ok {
				phone = sup.Phone // the supplier's number as it is now, in case it was corrected
			}
		}
	})
	if found == nil {
		return nil, voucher.Revision{}, "", fmt.Errorf("there is no voucher %q", number)
	}
	if rev == 0 {
		return found, found.Latest, phone, nil
	}
	for _, x := range found.Revisions {
		if x.Rev == rev {
			return found, x, phone, nil
		}
	}
	return nil, voucher.Revision{}, "", fmt.Errorf("voucher %s has no revision %d", found.Number, rev)
}

type messageResponse struct {
	Stamp  string         `json:"stamp"`
	Lines  []voucher.Line `json:"lines"`
	Text   string         `json:"text"`
	Link   string         `json:"link"`
	Phone  string         `json:"phone"`
	Cancel bool           `json:"cancel"`
}

func (s *Server) handleMessage(w http.ResponseWriter, r *http.Request) {
	v, rv, phone, err := s.lookup(r)
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	out := messageResponse{Stamp: voucher.Stamp(v, rv.Rev), Phone: phone}
	if v.Cancelled != nil && r.URL.Query().Get("rev") == "" {
		out.Lines, out.Cancel = voucher.CancelLayout(v), true
	} else {
		out.Lines = voucher.Layout(rv, out.Stamp)
	}
	out.Text = voucher.MessageText(out.Lines)
	if out.Stamp == "" || out.Cancel {
		out.Link = voucher.WaLink(phone, out.Text) // never a link that sends a superseded revision
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handlePDF(w http.ResponseWriter, r *http.Request) {
	v, rv, _, err := s.lookup(r)
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	lines := voucher.Layout(rv, voucher.Stamp(v, rv.Rev))
	name := fmt.Sprintf("voucher-%s-rev%d.pdf", rv.Number, rv.Rev)
	if v.Cancelled != nil && r.URL.Query().Get("rev") == "" {
		lines, name = voucher.CancelLayout(v), fmt.Sprintf("cancellation-%s.pdf", rv.Number)
	}
	pdf, err := voucher.PDF(lines)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err)
		return
	}
	w.Header().Set("Content-Type", "application/pdf")
	// The file name carries the voucher number only, never a guest's name.
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	_, _ = w.Write(pdf)
}

// csvSafe stops a spreadsheet from running a typed value as a formula.
func csvSafe(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

func (s *Server) handleCSV(w http.ResponseWriter, r *http.Request) {
	var view voucher.View
	now := s.now()
	s.store.Read(func(reg *voucher.Register) {
		view = voucher.Derive(reg.Entries, voucher.DateOf(now), reg.Settings.ConfirmAheadDays)
	})
	byNumber := map[string]*voucher.VoucherView{}
	for _, v := range view.Vouchers {
		byNumber[v.Number] = v
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="supplier-bills.csv"`)
	c := csv.NewWriter(w)
	_ = c.Write([]string{"bill", "supplier", "supplier bill no", "bill date", "currency", "bill total", "paid", "outstanding", "not on any voucher", "voided", "voucher", "billed on this voucher", "voucher agreed", "voucher total billed", "voucher status", "voucher flags"})
	for _, inv := range view.Invoices {
		voided := ""
		if inv.Voided != nil {
			voided = "VOID: " + inv.Voided.Reason
		}
		head := []string{inv.ID, inv.Supplier, inv.InvoiceNo, string(inv.Date), string(inv.Currency), inv.Total.String(), inv.Paid.String(), inv.Outstanding.String(), inv.Unmapped.String(), voided}
		for i, l := range inv.Lines {
			if i == 1 { // bill-level amounts once per bill, so summing a column in a spreadsheet does not count a bill twice
				head[5], head[6], head[7], head[8] = "", "", "", ""
			}
			v := byNumber[l.Number]
			flags := []string{}
			for _, f := range v.Flags {
				flags = append(flags, f.Text)
			}
			row := append(append([]string{}, head...), l.Number, l.Amount.String(), v.Latest.Agreed.String(), v.Billed.String(), v.Status, strings.Join(flags, " | "))
			for j := range row {
				row[j] = csvSafe(row[j])
			}
			_ = c.Write(row)
		}
	}
	c.Flush()
}

func (s *Server) handleReply(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Text string `json:"text"`
	}
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	rp, err := voucher.ParseReply(in.Text)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err)
		return
	}
	writeJSON(w, http.StatusOK, rp)
}

// write decodes the body into in, runs fn under the store's write lock, and
// answers with whatever fn returned. A refusal changes nothing on disk.
func write[T any](s *Server, w http.ResponseWriter, r *http.Request, fn func(reg *voucher.Register, in T, now time.Time) (any, error)) {
	var in T
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var out any
	err := s.store.Write(func(reg *voucher.Register) error {
		var err error
		out, err = fn(reg, in, s.now())
		return err
	})
	if err != nil {
		status := http.StatusUnprocessableEntity
		if errors.Is(err, voucher.ErrBroken) {
			status = http.StatusConflict
		}
		writeError(w, status, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

type withWarnings struct {
	Result   any      `json:"result"`
	Warnings []string `json:"warnings"`
}

func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	write(s, w, r, func(reg *voucher.Register, in voucher.Settings, _ time.Time) (any, error) {
		return in, reg.SetSettings(in)
	})
}

func (s *Server) handleSupplier(w http.ResponseWriter, r *http.Request) {
	type req struct {
		Supplier       voucher.SupplierInput `json:"supplier"`
		AllowLookalike bool                  `json:"allowLookalike"`
	}
	write(s, w, r, func(reg *voucher.Register, in req, _ time.Time) (any, error) {
		sup, alike, err := reg.PutSupplier(in.Supplier, in.AllowLookalike)
		return withWarnings{sup, alike}, err
	})
}

func (s *Server) handleIssue(w http.ResponseWriter, r *http.Request) {
	write(s, w, r, func(reg *voucher.Register, in voucher.VoucherInput, now time.Time) (any, error) {
		return reg.Issue(in, now)
	})
}

func (s *Server) handleAmend(w http.ResponseWriter, r *http.Request) {
	type req struct {
		Number  string               `json:"number"`
		Voucher voucher.VoucherInput `json:"voucher"`
	}
	write(s, w, r, func(reg *voucher.Register, in req, now time.Time) (any, error) {
		rv, warn, err := reg.Amend(in.Number, in.Voucher, now)
		return withWarnings{rv, warn}, err
	})
}

func (s *Server) handleSent(w http.ResponseWriter, r *http.Request) {
	type req struct {
		Number       string `json:"number"`
		Rev          int    `json:"rev"`
		Cancellation bool   `json:"cancellation"`
		Channel      string `json:"channel"`
	}
	write(s, w, r, func(reg *voucher.Register, in req, now time.Time) (any, error) {
		return in, reg.MarkSent(in.Number, in.Rev, in.Cancellation, in.Channel, now)
	})
}

func (s *Server) handleConfirm(w http.ResponseWriter, r *http.Request) {
	write(s, w, r, func(reg *voucher.Register, in voucher.ConfirmInput, now time.Time) (any, error) {
		return reg.Confirm(in, now)
	})
}

func (s *Server) handleCancel(w http.ResponseWriter, r *http.Request) {
	type req struct {
		Number string `json:"number"`
		Reason string `json:"reason"`
	}
	write(s, w, r, func(reg *voucher.Register, in req, now time.Time) (any, error) {
		warn, err := reg.CancelVoucher(in.Number, in.Reason, now)
		return withWarnings{in.Number, warn}, err
	})
}

func (s *Server) handleRedeem(w http.ResponseWriter, r *http.Request) {
	write(s, w, r, func(reg *voucher.Register, in voucher.RedeemInput, now time.Time) (any, error) {
		return reg.Redeem(in, now)
	})
}

func (s *Server) handleBill(w http.ResponseWriter, r *http.Request) {
	write(s, w, r, func(reg *voucher.Register, in voucher.InvoiceInput, now time.Time) (any, error) {
		return reg.RecordInvoice(in, now)
	})
}

type idReason struct {
	ID     string `json:"id"`
	Reason string `json:"reason"`
}

func (s *Server) handleVoid(w http.ResponseWriter, r *http.Request) {
	write(s, w, r, func(reg *voucher.Register, in idReason, now time.Time) (any, error) {
		return in, reg.VoidInvoice(in.ID, in.Reason, now)
	})
}

func (s *Server) handlePayment(w http.ResponseWriter, r *http.Request) {
	write(s, w, r, func(reg *voucher.Register, in voucher.PayInput, now time.Time) (any, error) {
		return reg.RecordPayment(in, now)
	})
}

func (s *Server) handleReverse(w http.ResponseWriter, r *http.Request) {
	write(s, w, r, func(reg *voucher.Register, in idReason, now time.Time) (any, error) {
		return in, reg.ReversePayment(in.ID, in.Reason, now)
	})
}

func decodeBody(r *http.Request, target any) error {
	decoder := json.NewDecoder(io.LimitReader(r.Body, maxBodyBytes))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("could not read the request: %w", err)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(true)
	_ = encoder.Encode(payload)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}
