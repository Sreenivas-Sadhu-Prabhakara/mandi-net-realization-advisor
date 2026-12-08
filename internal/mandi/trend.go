package mandi

import "errors"

// Point is one quoted day on a trend line. NetPerQuintal is what the lot would
// have netted per quintal had it been sold there that day at the modal price;
// it is absent for a market whose costs are not set up.
type Point struct {
	Date          Date   `json:"date"`
	Min           Paise  `json:"min"`
	Max           Paise  `json:"max"`
	Modal         Paise  `json:"modal"`
	NetPerQuintal *Paise `json:"netPerQuintal,omitempty"`
}

// Stats summarises a line over the window, on the modal price.
type Stats struct {
	First     Paise `json:"first"`
	Latest    Paise `json:"latest"`
	Mean      Paise `json:"mean"`
	Low       Paise `json:"low"`
	High      Paise `json:"high"`
	Change    Paise `json:"change"`    // latest − first
	ChangeBps int64 `json:"changeBps"` // change as a share of first, in signed basis points
}

// Series is one market's (and variety's, and grade's) prices over the window.
type Series struct {
	Market     string  `json:"market"`
	Variety    string  `json:"variety,omitempty"`
	Grade      string  `json:"grade,omitempty"`
	Configured bool    `json:"configured"`
	Points     []Point `json:"points"`
	Stats      Stats   `json:"stats"`
}

// Trend is every line for a commodity between two dates.
type Trend struct {
	Commodity string   `json:"commodity"`
	Variety   string   `json:"variety,omitempty"`
	From      Date     `json:"from"`
	To        Date     `json:"to"`
	Series    []Series `json:"series"`
}

// Trend collects the quoted days for a commodity in [from, to], one series per
// market, variety and grade, with the net per quintal worked out for the
// saved lot at every set-up market.
func (b *Book) Trend(commodity, variety string, from, to Date) (Trend, error) {
	if commodity == "" {
		return Trend{}, errors.New("choose a commodity")
	}
	if to < from {
		return Trend{}, errors.New("the window ends before it starts")
	}
	lot := Lot{QuantityKg: b.Settings.QuantityKg, VehicleCapacityKg: b.Settings.VehicleCapacityKg}
	out := Trend{Commodity: commodity, Variety: variety, From: from, To: to, Series: []Series{}}
	lines, order := b.lines(commodity, variety)
	for _, k := range order {
		line := lines[k]
		m, configured := b.FindMarket(line[0].Market)
		s := Series{Market: line[0].Market, Variety: line[0].Variety, Grade: line[0].Grade, Configured: configured, Points: []Point{}}
		for _, p := range line {
			if p.Date < from || p.Date > to {
				continue
			}
			pt := Point{Date: p.Date, Min: p.Min, Max: p.Max, Modal: p.Modal}
			if configured {
				net := Realize(lot, m, p.Modal).NetPerQuintal
				pt.NetPerQuintal = &net
			}
			s.Points = append(s.Points, pt)
		}
		if len(s.Points) == 0 {
			continue
		}
		s.Stats = summarise(s.Points)
		out.Series = append(out.Series, s)
	}
	return out, nil
}

func summarise(points []Point) Stats {
	s := Stats{First: points[0].Modal, Latest: points[len(points)-1].Modal, Low: points[0].Modal, High: points[0].Modal}
	var sum int64
	for _, p := range points {
		sum += int64(p.Modal)
		s.Low = min(s.Low, p.Modal)
		s.High = max(s.High, p.Modal)
	}
	s.Mean = Paise(mulDiv(sum, 1, int64(len(points))))
	s.Change = s.Latest - s.First
	if s.First != 0 {
		s.ChangeBps = (mulDiv(int64(s.Change), 10_000, int64(s.First)))
	}
	return s
}
