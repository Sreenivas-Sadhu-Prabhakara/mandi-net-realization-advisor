package mandi

import (
	"encoding/csv"
	"io"
	"sort"
	"strconv"
)

// Row is one market's line in a ranking: the price it was ranked on, how old
// that price is, and the whole working down to net.
type Row struct {
	Rank      int    `json:"rank"`
	Market    string `json:"market"`
	State     string `json:"state,omitempty"`
	District  string `json:"district,omitempty"`
	Variety   string `json:"variety,omitempty"`
	Grade     string `json:"grade,omitempty"`
	ENAM      bool   `json:"enam"`
	PriceDate Date   `json:"priceDate"`
	AgeDays   int    `json:"ageDays"`
	Quotes    int    `json:"quotes"` // how many days the price averages
	Stale     bool   `json:"stale"`

	Breakdown

	// BehindBest is how much less this market leaves than the top fresh one
	// (zero for the top). PriceToMatch is the price per quintal this market
	// would have to report to leave as much as the top one does.
	BehindBest   Paise `json:"behindBest"`
	PriceToMatch Paise `json:"priceToMatch"`
	CanMatch     bool  `json:"canMatch"`
}

// Unpriced is a market in the price data whose selling costs are not set up,
// shown with its gross price only so the farmer knows it is there.
type Unpriced struct {
	Market    string `json:"market"`
	District  string `json:"district,omitempty"`
	Variety   string `json:"variety,omitempty"`
	Grade     string `json:"grade,omitempty"`
	PriceDate Date   `json:"priceDate"`
	Price     Paise  `json:"price"`
}

// Ranking is the answer to "where should I sell this lot?".
type Ranking struct {
	Query        Query      `json:"query"`
	Rows         []Row      `json:"rows"`
	NoPrice      []string   `json:"noPrice"`      // set-up markets with no quote for this commodity
	Unconfigured []Unpriced `json:"unconfigured"` // quoted markets with no costs set up
}

// Rank orders every set-up market that has a quote for the commodity by the
// net it leaves in hand for this lot. Fresh prices rank above stale ones
// whatever their net, because a week-old price at a far market is exactly the
// figure that tempts a farmer into a wasted trip. Ties break on the smaller
// distance, then the name.
func (b *Book) Rank(q Query) (Ranking, error) {
	if err := q.Validate(); err != nil {
		return Ranking{}, err
	}
	q.Basis, _ = ParseBasis(string(q.Basis))
	out := Ranking{Query: q, Rows: []Row{}, NoPrice: []string{}, Unconfigured: []Unpriced{}}

	lines, order := b.lines(q.Commodity, q.Variety)
	priced := map[string]bool{}
	for _, k := range order {
		line := lines[k]
		first := line[0]
		price, latest, quotes, ok := pickPrice(line, q.AsOf, q.Basis, q.AverageDays)
		if !ok {
			continue
		}
		m, configured := b.FindMarket(first.Market)
		if !configured {
			out.Unconfigured = append(out.Unconfigured, Unpriced{Market: first.Market, District: first.District,
				Variety: first.Variety, Grade: first.Grade, PriceDate: latest, Price: price})
			continue
		}
		priced[norm(m.Name)] = true
		age := latest.DaysUntil(q.AsOf)
		out.Rows = append(out.Rows, Row{
			Market: m.Name, State: first.State, District: first.District, Variety: first.Variety, Grade: first.Grade,
			ENAM: m.ENAM, PriceDate: latest, AgeDays: age, Quotes: quotes, Stale: age > q.MaxAgeDays,
			Breakdown: Realize(q.Lot, m, price),
		})
	}
	for _, m := range b.Markets {
		if !priced[norm(m.Name)] {
			out.NoPrice = append(out.NoPrice, m.Name)
		}
	}

	distance := func(name string) int64 { m, _ := b.FindMarket(name); return m.DistanceKm }
	sort.SliceStable(out.Rows, func(i, j int) bool {
		a, c := out.Rows[i], out.Rows[j]
		if a.Stale != c.Stale {
			return !a.Stale
		}
		if a.Net != c.Net {
			return a.Net > c.Net
		}
		if da, dc := distance(a.Market), distance(c.Market); da != dc {
			return da < dc
		}
		return a.Market+a.Variety+a.Grade < c.Market+c.Variety+c.Grade
	})
	if len(out.Rows) > 0 {
		best := out.Rows[0].Net
		for i := range out.Rows {
			r := &out.Rows[i]
			r.Rank = i + 1
			r.BehindBest = best - r.Net
			m, _ := b.FindMarket(r.Market)
			r.PriceToMatch, r.CanMatch = PriceToMatch(q.Lot, m, best)
		}
	}
	sort.Slice(out.Unconfigured, func(i, j int) bool { return out.Unconfigured[i].Price > out.Unconfigured[j].Price })
	return out, nil
}

// WriteRankingCSV writes the ranking as a sheet with every step of the
// working, so the figures can be checked by hand or carried to an FPO meeting.
func WriteRankingCSV(w io.Writer, r Ranking) error {
	out := csv.NewWriter(w)
	_ = out.Write([]string{"Rank", "Market", "District", "Variety", "Grade", "eNAM", "Price date", "Age (days)", "Stale",
		"Price per quintal", "Quantity kg", "Lost kg", "Sold kg", "Trips", "Km charged",
		"Gross", "Commission", "Market fee", "Labour", "Other", "Freight", "Net", "Net per quintal", "Behind best", "Price to match best"})
	for _, row := range r.Rows {
		match := ""
		if row.CanMatch {
			match = row.PriceToMatch.String()
		}
		_ = out.Write([]string{
			strconv.Itoa(row.Rank), row.Market, row.District, row.Variety, row.Grade, yesNo(row.ENAM),
			string(row.PriceDate), strconv.Itoa(row.AgeDays), yesNo(row.Stale),
			row.PricePerQuintal.String(), i64(row.QuantityKg), i64(row.LostKg), i64(row.SoldKg), i64(row.Trips), i64(row.KmCharged),
			row.Gross.String(), row.Commission.String(), row.MarketFee.String(), row.Labour.String(), row.Other.String(),
			row.Freight.String(), row.Net.String(), row.NetPerQuintal.String(), row.BehindBest.String(), match,
		})
	}
	out.Flush()
	return out.Error()
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

func i64(v int64) string { return strconv.FormatInt(v, 10) }
