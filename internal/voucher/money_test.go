package voucher

import "testing"

func TestParseMoneyGroupings(t *testing.T) {
	good := map[string]Minor{
		"12500": 1250000, "12,500": 1250000, "1,00,000": 10000000, "100,000": 10000000,
		"12,34,567.5": 123456750, "1,234,567.89": 123456789, "₹ 2,000": 200000, "PHP 80.50": 8050, "0.05": 5,
	}
	for in, want := range good {
		got, err := ParseMoney(in)
		if err != nil || got != want {
			t.Errorf("ParseMoney(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	// A decimal comma, a misplaced group, three decimals and a negative are
	// refused, and the message quotes what was typed.
	for _, in := range []string{"1,5", "1,00,00", "80,50", "12.345", "-5", "1.2.3", "abc", ""} {
		if _, err := ParseMoney(in); err == nil {
			t.Errorf("ParseMoney(%q) was accepted", in)
		} else if in != "" && !contains(err.Error(), in) {
			t.Errorf("error for %q does not quote it: %v", in, err)
		}
	}
}

func TestMinorString(t *testing.T) {
	if s := Minor(1234567805).Format(PHP); s != "PHP 12,345,678.05" {
		t.Fatal(s)
	}
	if s := Minor(5).String(); s != "0.05" {
		t.Fatal(s)
	}
}

func contains(s, sub string) bool {
	return len(sub) == 0 || len(s) >= len(sub) && (s == sub || indexOf(s, sub) >= 0)
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}
