// Package mandi works out what a farmer actually takes home from selling a lot
// of produce at each of several mandis: the gross price the market reported,
// less commission, market fee, labour, other charges, freight and the weight
// lost on the road. Every rupee is held as an integer number of paise and every
// percentage as integer basis points, so no binary float ever touches money.
package mandi

import (
	"encoding/json"
	"fmt"
	"math/big"
	"strconv"
	"strings"
)

// Paise is an amount of money in paise (1 rupee = 100 paise).
//
// In JSON it is written and read as a rupee string — "2150.50" — so the data
// file reads the way a farmer would write it and the browser never has to do
// arithmetic on money.
type Paise int64

// MaxPaise bounds any single amount the tool accepts: one crore rupees. A
// mandi price is quoted per quintal and a freight charge per trip; nothing a
// real lot needs comes near this, and the bound keeps every product below the
// range of an int64.
const MaxPaise Paise = 1_00_00_000 * 100

// ParseRupees reads a rupee amount exactly: "2150", "2,150.5", "₹ 2150.50",
// "Rs. 2150". At most two decimal places are accepted — a third would be a
// fraction of a paisa, which no mandi pays. An empty string is zero.
func ParseRupees(s string) (Paise, error) {
	raw := strings.TrimSpace(s)
	for _, prefix := range []string{"₹", "Rs.", "Rs", "rs.", "rs", "INR"} {
		raw = strings.TrimSpace(strings.TrimPrefix(raw, prefix))
	}
	raw = strings.ReplaceAll(raw, ",", "")
	if raw == "" {
		return 0, nil
	}
	negative := strings.HasPrefix(raw, "-")
	raw = strings.TrimPrefix(raw, "-")

	whole, frac, hasDot := strings.Cut(raw, ".")
	if whole == "" && !hasDot {
		return 0, fmt.Errorf("%q is not an amount in rupees", s)
	}
	if whole == "" {
		whole = "0"
	}
	if len(frac) > 2 {
		return 0, fmt.Errorf("%q has more than two decimal places", s)
	}
	for len(frac) < 2 {
		frac += "0"
	}
	if !allDigits(whole) || !allDigits(frac) {
		return 0, fmt.Errorf("%q is not an amount in rupees", s)
	}
	rupees, err := strconv.ParseInt(whole, 10, 64)
	if err != nil || rupees > int64(MaxPaise/100) {
		return 0, fmt.Errorf("%q is larger than this tool accepts", s)
	}
	paise, _ := strconv.ParseInt(frac, 10, 64)
	out := Paise(rupees*100 + paise)
	if negative {
		out = -out
	}
	return out, nil
}

func allDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// String renders rupees with exactly two decimals and no grouping, the form a
// spreadsheet reads back without help: "-1234.05".
func (p Paise) String() string {
	sign := ""
	v := int64(p)
	if v < 0 {
		sign = "-"
		v = -v
	}
	return fmt.Sprintf("%s%d.%02d", sign, v/100, v%100)
}

func (p Paise) MarshalJSON() ([]byte, error) { return json.Marshal(p.String()) }

func (p *Paise) UnmarshalJSON(raw []byte) error {
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return fmt.Errorf("an amount must be a rupee string such as \"2150.50\": %w", err)
	}
	v, err := ParseRupees(s)
	if err != nil {
		return err
	}
	*p = v
	return nil
}

// Bps is a percentage in basis points: 100 bps = 1 per cent. Mandi commission
// and market fee are quoted to at most two decimals of a per cent, which this
// holds exactly.
type Bps int64

// ParsePercent reads "1.5", "1.50%" or "" (zero) into basis points, refusing
// anything outside 0–100 per cent so a fee typed as 150 rather than 1.50 is
// caught at the form.
func ParsePercent(s string) (Bps, error) {
	raw := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(s), "%"))
	if raw == "" {
		return 0, nil
	}
	if strings.HasPrefix(raw, "-") {
		return 0, fmt.Errorf("%q: a percentage cannot be negative", s)
	}
	// The rupee parser already reads a number with up to two decimals
	// exactly; a percentage with two decimals is the same shape.
	v, err := ParseRupees(raw)
	if err != nil {
		return 0, fmt.Errorf("%q is not a percentage with at most two decimals", s)
	}
	if v > 100_00 {
		return 0, fmt.Errorf("%q is more than 100 per cent", s)
	}
	return Bps(v), nil
}

// String renders "1.50".
func (b Bps) String() string { return Paise(b).String() }

func (b Bps) MarshalJSON() ([]byte, error) { return json.Marshal(b.String()) }

func (b *Bps) UnmarshalJSON(raw []byte) error {
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return fmt.Errorf("a percentage must be a string such as \"1.50\": %w", err)
	}
	v, err := ParsePercent(s)
	if err != nil {
		return err
	}
	*b = v
	return nil
}

// mulDiv returns a*b/c rounded half away from zero. It goes through big.Int so
// no intermediate product can overflow, whatever the inputs.
func mulDiv(a, b, c int64) int64 {
	if c == 0 {
		return 0
	}
	n := new(big.Int).Mul(big.NewInt(a), big.NewInt(b))
	d := big.NewInt(c)
	q, r := new(big.Int).QuoRem(n, d, new(big.Int))
	// |2r| >= |c| means the remainder is at least half: round away from zero.
	twice := new(big.Int).Abs(new(big.Int).Lsh(r, 1))
	if twice.Cmp(new(big.Int).Abs(d)) >= 0 {
		if (n.Sign() < 0) != (d.Sign() < 0) {
			q.Sub(q, big.NewInt(1))
		} else {
			q.Add(q, big.NewInt(1))
		}
	}
	return q.Int64()
}

// ofQuintals prices a per-quintal rate over a weight in kilograms, to the
// nearest paisa. A quintal is 100 kg; Agmarknet and eNAM quote per quintal.
func ofQuintals(perQuintal Paise, kg int64) Paise {
	return Paise(mulDiv(int64(perQuintal), kg, 100))
}

// percentOf takes a basis-point share of an amount, to the nearest paisa.
func percentOf(amount Paise, rate Bps) Paise {
	return Paise(mulDiv(int64(amount), int64(rate), 10_000))
}
