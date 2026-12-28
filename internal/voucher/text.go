package voucher

import (
	"fmt"
	"strings"
	"unicode"
)

// Key folds a name or number for matching: case, spaces and punctuation are
// removed, so "Hotel Sea View" and "hotel seaview", or "INV-001" and
// "inv 001", are the same thing to this tool.
func Key(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// WhatsAppNumber turns a typed phone number into the digits wa.me wants: the
// full international number with no plus, spaces, brackets or dashes. A
// number without a leading + is refused, because "09171234567" (a Philippine
// mobile written locally) would open a chat with somebody else entirely.
func WhatsAppNumber(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", nil
	}
	if !strings.HasPrefix(s, "+") {
		return "", fmt.Errorf("%q needs its country code with a + in front, for example +91 98450 12345 or +63 917 123 4567", raw)
	}
	var b strings.Builder
	for _, r := range s[1:] {
		switch {
		case r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == ' ' || r == '-' || r == '(' || r == ')' || r == '.':
		default:
			return "", fmt.Errorf("%q has a character a phone number cannot have", raw)
		}
	}
	d := b.String()
	if strings.HasPrefix(d, "0") {
		return "", fmt.Errorf("%q: the country code cannot start with 0", raw)
	}
	if len(d) < 8 || len(d) > 15 {
		return "", fmt.Errorf("%q has %d digits; an international number has 8 to 15", raw, len(d))
	}
	// shortcut: only the two markets' mobile lengths are checked, add others if the tool spreads
	if strings.HasPrefix(d, "91") && len(d) != 12 || strings.HasPrefix(d, "63") && len(d) != 12 {
		return "", fmt.Errorf("%q: an Indian (+91) or Philippine (+63) mobile has 10 digits after the country code", raw)
	}
	return d, nil
}

// clean folds runs of whitespace and refuses a value longer than max,
// rather than cutting a guest's name short without a word.
func clean(field, s string, max int) (string, error) {
	s = strings.Join(strings.Fields(s), " ")
	if n := len([]rune(s)); n > max {
		return "", fmt.Errorf("%s is %d characters long; this tool keeps at most %d", field, n, max)
	}
	return s, nil
}
