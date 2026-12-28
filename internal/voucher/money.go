package voucher

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Currency is one of the two currencies this tool is built for. Both have
// one hundred minor units to the major unit (paise, centavos).
type Currency string

const (
	INR Currency = "INR"
	PHP Currency = "PHP"
)

// ParseCurrency refuses anything that is not INR or PHP, so a typo can never
// become a third currency that silently fails every comparison.
func ParseCurrency(raw string) (Currency, error) {
	switch c := Currency(strings.ToUpper(strings.TrimSpace(raw))); c {
	case INR, PHP:
		return c, nil
	}
	return "", fmt.Errorf("%q is not a currency this tool handles: use INR or PHP", raw)
}

// Minor is an amount in paise or centavos. Money is never a float here.
type Minor int64

// Indian grouping: 1,00,000 / 12,34,567. International: 100,000 / 1,234,567.
var (
	plainDigits  = regexp.MustCompile(`^\d+$`)
	indianGroups = regexp.MustCompile(`^\d{1,2}(,\d{2})*,\d{3}$`)
	intlGroups   = regexp.MustCompile(`^\d{1,3}(,\d{3})+$`)
)

// ParseMoney reads an amount typed by a person into minor units. A comma is
// accepted only as a well-formed thousands separator; "1,5", "1,00,00" and
// "80,50" are refused with what was typed, never read as 15, 10000 or 8050.
// More than two decimal places is refused rather than rounded.
func ParseMoney(raw string) (Minor, error) {
	s := strings.TrimSpace(raw)
	for _, p := range []string{"₹", "Rs.", "Rs", "INR", "PHP", "₱", "P"} {
		s = strings.TrimSpace(strings.TrimPrefix(s, p))
	}
	s = strings.ReplaceAll(s, " ", "")
	if s == "" {
		return 0, fmt.Errorf("no amount was typed")
	}
	if strings.HasPrefix(s, "-") {
		return 0, fmt.Errorf("%q is negative: amounts here are never negative; record a reversal instead", raw)
	}
	whole, frac, hasDot := strings.Cut(s, ".")
	if strings.Contains(whole, ",") {
		if !indianGroups.MatchString(whole) && !intlGroups.MatchString(whole) {
			return 0, fmt.Errorf("%q has a comma that is not a thousands separator: type it as 1,00,000 or 100,000 or with no commas, and use a full stop for paise or centavos", raw)
		}
		whole = strings.ReplaceAll(whole, ",", "")
	}
	if !plainDigits.MatchString(whole) {
		return 0, fmt.Errorf("%q is not an amount", raw)
	}
	if hasDot {
		if !plainDigits.MatchString(frac) || len(frac) > 2 {
			return 0, fmt.Errorf("%q needs at most two digits after the full stop", raw)
		}
		frac = (frac + "00")[:2]
	} else {
		frac = "00"
	}
	if len(whole) > 13 {
		return 0, fmt.Errorf("%q is too large an amount for this tool", raw)
	}
	n, err := strconv.ParseInt(whole+frac, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%q is not an amount", raw)
	}
	return Minor(n), nil
}

// String prints minor units with international grouping and two decimals.
func (m Minor) String() string {
	neg := m < 0
	if neg {
		m = -m
	}
	whole := strconv.FormatInt(int64(m)/100, 10)
	var b strings.Builder
	for i, r := range whole {
		if i > 0 && (len(whole)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(r)
	}
	out := fmt.Sprintf("%s.%02d", b.String(), int64(m)%100)
	if neg {
		return "-" + out
	}
	return out
}

// Format prints an amount with its currency code, the unit always explicit.
func (m Minor) Format(c Currency) string { return string(c) + " " + m.String() }
