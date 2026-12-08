package mandi

import (
	"fmt"
	"strings"
	"time"
)

// Date is a calendar day held as YYYY-MM-DD. That form sorts as a string in
// date order, is what an <input type="date"> sends, and is what a spreadsheet
// reads back, so the type is the string itself.
type Date string

const iso = "2006-01-02"

// dateLayouts are the shapes mandi price files arrive in. data.gov.in's daily
// price feed writes 02/12/2026; Agmarknet's report pages write 02 Dec 2026.
// Day-first is assumed throughout: an Indian price file is never month-first.
var dateLayouts = []string{
	iso,
	"02/01/2006", "2/1/2006",
	"02-01-2006", "2-1-2006",
	"02.01.2006",
	"02 Jan 2006", "2 Jan 2006",
	"02-Jan-2006", "2-Jan-2006",
	"02-Jan-06", "2-Jan-06",
	"02 January 2006", "2 January 2006",
}

// ParseDate reads any of the accepted layouts and returns the ISO day. It
// refuses a day that does not exist (31/02/2026).
func ParseDate(s string) (Date, error) {
	raw := strings.TrimSpace(s)
	if raw == "" {
		return "", fmt.Errorf("a date is required")
	}
	for _, layout := range dateLayouts {
		if t, err := time.Parse(layout, raw); err == nil {
			return Date(t.Format(iso)), nil
		}
	}
	return "", fmt.Errorf("%q is not a date this tool can read (use YYYY-MM-DD or DD/MM/YYYY)", s)
}

func (d Date) time() time.Time {
	t, _ := time.Parse(iso, string(d))
	return t
}

// DaysUntil is the whole number of days from d to o; negative if o is earlier.
func (d Date) DaysUntil(o Date) int {
	return int(o.time().Sub(d.time()).Hours() / 24)
}

// AddDays moves a date by n calendar days.
func (d Date) AddDays(n int) Date {
	return Date(d.time().AddDate(0, 0, n).Format(iso))
}

// Today is the local calendar day on the machine running the tool.
func Today() Date { return Date(time.Now().Format(iso)) }
