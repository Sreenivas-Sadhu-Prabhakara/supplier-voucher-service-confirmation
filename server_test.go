package main

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

func testServer(t *testing.T) (*Server, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "data.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	now := func() time.Time { return time.Date(2027, 3, 1, 9, 0, 0, 0, time.Local) }
	return NewServer(store, fstest.MapFS{"index.html": {Data: []byte("ui")}}, now), path
}

func call(t *testing.T, s *Server, method, path, body string) (int, map[string]any, string) {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out, rec.Body.String()
}

func TestWholeFlowThroughTheAPI(t *testing.T) {
	s, path := testServer(t)
	must := func(method, p, body string) map[string]any {
		t.Helper()
		code, out, raw := call(t, s, method, p, body)
		if code != 200 {
			t.Fatalf("%s %s: %d %s", method, p, code, raw)
		}
		return out
	}
	must("PUT", "/api/settings", `{"operatorName":"Made-up Tours","prefix":"sv","defaultCurrency":"INR","confirmAheadDays":3}`)
	must("PUT", "/api/supplier", `{"supplier":{"name":"Hotel Example","kind":"hotel","phone":"+91 98450 12345"}}`)
	code, _, _ := call(t, s, "PUT", "/api/supplier", `{"supplier":{"name":"HOTEL-example","kind":"hotel"}}`)
	if code != 422 {
		t.Fatal("look-alike supplier not stopped", code)
	}
	// A placeholder option arriving as text is refused, not stored.
	code, out, _ := call(t, s, "POST", "/api/voucher", `{"supplierId":"S-001","service":"hotel","leadGuest":"Asha Rao","adults":2,"start":"2027-03-10","end":"2027-03-12","roomType":"Deluxe","rooms":1,"billing":"— choose —","currency":"INR"}`)
	if code != 422 || !strings.Contains(out["error"].(string), "who pays") {
		t.Fatal(code, out)
	}
	before, _ := os.ReadFile(path)
	code, _, _ = call(t, s, "POST", "/api/voucher", `{"supplierId":"S-001","service":"hotel","unknown":1}`)
	if code != 400 {
		t.Fatal("unknown field accepted", code)
	}
	after, _ := os.ReadFile(path)
	if string(before) != string(after) {
		t.Fatal("a refused request changed the data file")
	}
	rv := must("POST", "/api/voucher", `{"supplierId":"S-001","service":"hotel","leadGuest":"Asha Rao","adults":2,"start":"2027-03-10","end":"2027-03-12","roomType":"Deluxe","rooms":1,"billing":"operator","currency":"INR","agreed":"12,500"}`)
	number := rv["number"].(string)
	if number != "SV-2027-0001" {
		t.Fatal(number)
	}
	msg := must("GET", "/api/voucher/message?number="+number, "")
	if !strings.HasPrefix(msg["link"].(string), "https://wa.me/919845012345?text=") || !strings.Contains(msg["text"].(string), "Wed 10 Mar 2027") {
		t.Fatal(msg)
	}
	req := httptest.NewRequest("GET", "/api/voucher/pdf?number="+number, nil)
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "application/pdf" || strings.Contains(rec.Header().Get("Content-Disposition"), "Asha") {
		t.Fatal(rec.Code, rec.Header())
	}
	must("POST", "/api/voucher/amend", `{"number":"`+number+`","voucher":{"supplierId":"S-001","service":"hotel","leadGuest":"Asha Rao","adults":2,"start":"2027-03-10","end":"2027-03-13","roomType":"Deluxe","rooms":1,"billing":"operator","currency":"INR","agreed":"18,750","reason":"one more night"}}`)
	old := must("GET", "/api/voucher/message?number="+number+"&rev=1", "")
	if old["link"] != "" || !strings.Contains(old["stamp"].(string), "SUPERSEDED") {
		t.Fatal("a superseded revision offered a send link", old)
	}
	rp := must("POST", "/api/reply", `{"text":"REDEEMED `+number+` ABCDEF"}`)
	if rp["action"] != "redeem" {
		t.Fatal(rp)
	}
	must("POST", "/api/bill", `{"supplierId":"S-001","invoiceNo":"HX/101","date":"2027-03-01","currency":"INR","total":"20,000","lines":[{"number":"`+number+`","amount":"18,750"}]}`)
	st := must("GET", "/api/state", "")
	if len(st["attention"].([]any)) == 0 || st["chain"].(map[string]any)["ok"] != true {
		t.Fatal(st["attention"], st["chain"])
	}
	_, _, csvText := call(t, s, "GET", "/api/bills.csv", "")
	if !strings.Contains(csvText, "B-0001,Hotel Example,HX/101,2027-03-01,INR,20000.00") && !strings.Contains(csvText, `"20,000.00"`) {
		t.Fatal(csvText)
	}
	// Restart: the same file opens with everything in it.
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	s2 := NewServer(store, fstest.MapFS{}, s.now)
	_, st2, _ := call(t, s2, "GET", "/api/state", "")
	if len(st2["log"].([]any)) != 3 {
		t.Fatal(st2["log"])
	}
}

func TestCSVSafe(t *testing.T) {
	if csvSafe("=HYPERLINK(1)") != "'=HYPERLINK(1)" || csvSafe("ok") != "ok" {
		t.Fatal()
	}
}

func TestTamperedFileBlocksWrites(t *testing.T) {
	s, path := testServer(t)
	call(t, s, "PUT", "/api/settings", `{"operatorName":"T","prefix":"SV","defaultCurrency":"INR","confirmAheadDays":3}`)
	call(t, s, "PUT", "/api/supplier", `{"supplier":{"name":"H","kind":"hotel"}}`)
	if code, _, raw := call(t, s, "POST", "/api/voucher", `{"supplierId":"S-001","service":"hotel","leadGuest":"Asha Rao","adults":2,"start":"2027-03-10","end":"2027-03-12","roomType":"Deluxe","rooms":1,"billing":"operator","currency":"INR"}`); code != 200 {
		t.Fatal(raw)
	}
	raw, _ := os.ReadFile(path)
	if err := os.WriteFile(path, []byte(strings.Replace(string(raw), "Asha Rao", "Asha Roa", 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	s2 := NewServer(store, fstest.MapFS{}, s.now)
	_, st, _ := call(t, s2, "GET", "/api/state", "")
	if ch := st["chain"].(map[string]any); ch["ok"] != false || ch["breakAt"].(float64) != 1 {
		t.Fatal(ch)
	}
	if code, _, _ := call(t, s2, "POST", "/api/voucher/cancel", `{"number":"SV-2027-0001","reason":"x"}`); code != 409 {
		t.Fatal("write accepted on a broken chain", code)
	}
}
