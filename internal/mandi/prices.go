package mandi

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
)

// Price is one day's quote for one commodity, variety and grade at one market,
// in rupees per quintal, as Agmarknet and the data.gov.in daily mandi price
// feed publish it: the minimum, the maximum and the modal price — the price at
// which the most produce changed hands that day.
type Price struct {
	Date      Date   `json:"date"`
	State     string `json:"state,omitempty"`
	District  string `json:"district,omitempty"`
	Market    string `json:"market"`
	Commodity string `json:"commodity"`
	Variety   string `json:"variety,omitempty"`
	Grade     string `json:"grade,omitempty"`
	Min       Paise  `json:"min"`
	Max       Paise  `json:"max"`
	Modal     Paise  `json:"modal"`
}

// norm folds a name for matching: case, surrounding space and runs of inner
// space do not make two markets different. "Kolar  APMC" and "kolar apmc" are
// one market.
func norm(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), " ")) }

// key identifies the quote a later import should overwrite rather than add to.
func (p Price) key() string {
	return strings.Join([]string{string(p.Date), norm(p.Market), norm(p.Commodity), norm(p.Variety), norm(p.Grade)}, "\x00")
}

// lineKey identifies the price line a ranking row or a trend series follows: a
// market, commodity, variety and grade across days.
func (p Price) lineKey() string {
	return strings.Join([]string{norm(p.Market), norm(p.Commodity), norm(p.Variety), norm(p.Grade)}, "\x00")
}

// Basis says which of the day's three prices a ranking uses.
type Basis string

const (
	BasisModal Basis = "modal" // what most produce fetched — the default
	BasisMin   Basis = "min"   // a cautious plan: the worst price paid that day
	BasisMax   Basis = "max"   // the best price paid, usually for the best lots
)

// ParseBasis accepts "", "modal", "min" or "max".
func ParseBasis(s string) (Basis, error) {
	switch Basis(strings.ToLower(strings.TrimSpace(s))) {
	case "", BasisModal:
		return BasisModal, nil
	case BasisMin:
		return BasisMin, nil
	case BasisMax:
		return BasisMax, nil
	}
	return "", fmt.Errorf("%q is not a price basis: use modal, min or max", s)
}

func (p Price) on(b Basis) Paise {
	switch b {
	case BasisMin:
		return p.Min
	case BasisMax:
		return p.Max
	}
	return p.Modal
}

// columns maps a folded header to the field it fills. Headers are folded to
// lower-case letters and digits only, and the "_x0020_" that data.gov.in's
// export puts in place of a space is removed first, so "Modal_x0020_Price",
// "Modal Price (Rs./Quintal)" and "modal price" all land on the same field.
var columns = map[string]string{
	"state": "state", "statename": "state",
	"district": "district", "districtname": "district",
	"market": "market", "marketname": "market", "mandi": "market", "apmc": "market", "marketcenter": "market",
	"commodity": "commodity", "commodityname": "commodity",
	"variety":     "variety",
	"grade":       "grade",
	"arrivaldate": "date", "pricedate": "date", "date": "date", "reporteddate": "date", "tradedate": "date",
	"minprice": "min", "minimumprice": "min",
	"maxprice": "max", "maximumprice": "max",
	"modalprice": "modal",
}

func foldHeader(h string) string {
	h = strings.ToLower(strings.ReplaceAll(h, "_x0020_", " "))
	var b strings.Builder
	for _, r := range h {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	out := b.String()
	// "Min Price (Rs./Quintal)" folds to "minpricersquintal": keep the stem.
	for _, unit := range []string{"rsquintal", "rsqtl", "inrquintal"} {
		out = strings.TrimSuffix(out, unit)
	}
	return out
}

// ReadPricesCSV reads a price file exported from Agmarknet or data.gov.in, or
// any CSV with a market, commodity, date and modal-price column. A bad row is
// skipped with a warning naming its line rather than refusing the whole file;
// a file with no usable header is refused.
func ReadPricesCSV(r io.Reader) ([]Price, []string, error) {
	reader := csv.NewReader(r)
	reader.FieldsPerRecord = -1
	reader.TrimLeadingSpace = true
	reader.LazyQuotes = true

	var (
		index    map[string]int
		out      []Price
		warnings []string
		line     int
	)
	for {
		record, err := reader.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		line++
		if err != nil {
			return nil, nil, fmt.Errorf("line %d: %w", line, err)
		}
		if blank(record) {
			continue
		}
		if index == nil {
			// The first non-blank line must be the header; Agmarknet's saved
			// reports sometimes carry a title line above it, so keep looking
			// until a line names the columns this needs.
			candidate := map[string]int{}
			for i, h := range record {
				if field, ok := columns[foldHeader(h)]; ok {
					if _, seen := candidate[field]; !seen {
						candidate[field] = i
					}
				}
			}
			if hasAll(candidate, "market", "commodity", "date", "modal") {
				index = candidate
				continue
			}
			if line >= 5 {
				break
			}
			continue
		}
		price, err := priceFrom(record, index)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("line %d skipped: %v", line, err))
			continue
		}
		if price.Min > price.Modal || price.Modal > price.Max {
			warnings = append(warnings, fmt.Sprintf("line %d kept, but check it: %s %s on %s has min %s, modal %s, max %s, which are out of order",
				line, price.Commodity, price.Market, price.Date, price.Min, price.Modal, price.Max))
		}
		out = append(out, price)
	}
	if index == nil {
		return nil, nil, errors.New("no header found: the file needs columns for market, commodity, arrival date and modal price")
	}
	if warnings == nil {
		warnings = []string{}
	}
	return out, warnings, nil
}

func blank(record []string) bool {
	for _, f := range record {
		if strings.TrimSpace(f) != "" {
			return false
		}
	}
	return true
}

func hasAll(m map[string]int, keys ...string) bool {
	for _, k := range keys {
		if _, ok := m[k]; !ok {
			return false
		}
	}
	return true
}

func priceFrom(record []string, index map[string]int) (Price, error) {
	get := func(field string) string {
		i, ok := index[field]
		if !ok || i >= len(record) {
			return ""
		}
		return strings.TrimSpace(record[i])
	}
	p := Price{
		State: get("state"), District: get("district"), Market: get("market"),
		Commodity: get("commodity"), Variety: get("variety"), Grade: get("grade"),
	}
	if p.Market == "" || p.Commodity == "" {
		return Price{}, errors.New("no market or commodity")
	}
	date, err := ParseDate(get("date"))
	if err != nil {
		return Price{}, err
	}
	p.Date = date
	if p.Modal, err = quintalPrice(get("modal"), "modal"); err != nil {
		return Price{}, err
	}
	if p.Modal == 0 {
		return Price{}, errors.New("modal price is zero or not reported")
	}
	// A file that leaves min or max blank gets the modal, so a cautious or an
	// optimistic ranking still has a figure.
	if p.Min, err = quintalPrice(get("min"), "min"); err != nil {
		return Price{}, err
	}
	if p.Max, err = quintalPrice(get("max"), "max"); err != nil {
		return Price{}, err
	}
	if p.Min == 0 {
		p.Min = p.Modal
	}
	if p.Max == 0 {
		p.Max = p.Modal
	}
	return p, nil
}

func quintalPrice(s, what string) (Paise, error) {
	switch strings.ToUpper(strings.TrimSpace(s)) {
	case "", "NR", "NA", "N/A", "-":
		return 0, nil
	}
	v, err := ParseRupees(s)
	if err != nil {
		return 0, fmt.Errorf("%s price: %w", what, err)
	}
	if v < 0 {
		return 0, fmt.Errorf("%s price %q is negative", what, s)
	}
	return v, nil
}

// WritePricesCSV writes prices back out in the same column names data.gov.in
// uses, so an export opens anywhere and imports straight back.
func WritePricesCSV(w io.Writer, prices []Price) error {
	out := csv.NewWriter(w)
	_ = out.Write([]string{"State", "District", "Market", "Commodity", "Variety", "Grade", "Arrival_Date", "Min_Price", "Max_Price", "Modal_Price"})
	for _, p := range prices {
		_ = out.Write([]string{p.State, p.District, p.Market, p.Commodity, p.Variety, p.Grade, string(p.Date), p.Min.String(), p.Max.String(), p.Modal.String()})
	}
	out.Flush()
	return out.Error()
}

// sortPrices puts prices in date order, then market, commodity, variety and
// grade, so the data file diffs cleanly and series come out in order.
func sortPrices(prices []Price) {
	sort.SliceStable(prices, func(i, j int) bool {
		a, b := prices[i], prices[j]
		if a.Date != b.Date {
			return a.Date < b.Date
		}
		return a.lineKey() < b.lineKey()
	})
}
