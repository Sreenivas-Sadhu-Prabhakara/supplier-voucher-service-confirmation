package voucher

import (
	"fmt"
	"strings"
	"time"
)

// Date is a calendar date with no time of day, stored as YYYY-MM-DD.
type Date string

// ParseDate accepts only YYYY-MM-DD. India writes 03/04 for 3 April and the
// Philippines writes it for 4 March, so a slashed date is refused, not guessed.
func ParseDate(raw string) (Date, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", nil
	}
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		return "", fmt.Errorf("%q is not a date in the form YYYY-MM-DD (a slashed date means different days in India and the Philippines)", raw)
	}
	if t.Year() < 2000 || t.Year() > 2100 {
		return "", fmt.Errorf("%q is outside the years this tool accepts", raw)
	}
	return Date(s), nil
}

func (d Date) time() time.Time {
	t, _ := time.Parse("2006-01-02", string(d))
	return t
}

// Before reports whether d is earlier than o.
func (d Date) Before(o Date) bool { return string(d) < string(o) }

// DaysUntil counts whole days from d to o (negative if o is earlier).
func (d Date) DaysUntil(o Date) int { return int(o.time().Sub(d.time()).Hours() / 24) }

// Long is how a date is printed on a voucher: weekday, day, month name, year.
// "Sat 03 Apr 2027" cannot be read two ways by a supplier in either country.
func (d Date) Long() string {
	if d == "" {
		return ""
	}
	return d.time().Format("Mon 02 Jan 2006")
}

// DateOf returns the calendar date of t in its own location.
func DateOf(t time.Time) Date { return Date(t.Format("2006-01-02")) }
