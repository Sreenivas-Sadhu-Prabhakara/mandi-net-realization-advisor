package mandi

import (
	"errors"
	"fmt"
	"sort"
	"strings"
)

// Settings are the defaults a ranking starts from. Each can be overridden on a
// single ranking without changing what is saved.
type Settings struct {
	Place             string `json:"place,omitempty"` // the farm or FPO collection centre, for the printout
	QuantityKg        int64  `json:"quantityKg"`
	VehicleCapacityKg int64  `json:"vehicleCapacityKg"`
	Basis             Basis  `json:"basis"`
	AverageDays       int    `json:"averageDays"` // 1 = the latest day's price; 7 = mean over the last 7 days quoted
	MaxAgeDays        int    `json:"maxAgeDays"`  // a price older than this is ranked, but last and flagged stale
}

// DefaultSettings is ten quintals in a pickup that carries two tonnes, ranked
// on the latest modal price, with prices older than a week treated as stale.
// These are starting points for an empty file, not advice.
func DefaultSettings() Settings {
	return Settings{QuantityKg: 1000, VehicleCapacityKg: 2000, Basis: BasisModal, AverageDays: 1, MaxAgeDays: 7}
}

// Validate refuses settings a ranking cannot use.
func (s Settings) Validate() error {
	if err := (Lot{QuantityKg: s.QuantityKg, VehicleCapacityKg: s.VehicleCapacityKg}).Validate(); err != nil {
		return err
	}
	if _, err := ParseBasis(string(s.Basis)); err != nil {
		return err
	}
	if s.AverageDays < 1 || s.AverageDays > 90 {
		return errors.New("average over between 1 and 90 days")
	}
	if s.MaxAgeDays < 0 || s.MaxAgeDays > 365 {
		return errors.New("a price can be at most 365 days old before it is stale")
	}
	return nil
}

// Book is everything the tool keeps: the defaults, the markets with their
// costs, and the prices imported so far.
type Book struct {
	Settings Settings `json:"settings"`
	Markets  []Market `json:"markets"`
	Prices   []Price  `json:"prices"`
}

// New is an empty book with default settings.
func New() *Book { return &Book{Settings: DefaultSettings(), Markets: []Market{}, Prices: []Price{}} }

// Normalise repairs what a hand-edited data file might leave behind: nil
// lists, missing settings, unsorted rows.
func (b *Book) Normalise() {
	if b.Markets == nil {
		b.Markets = []Market{}
	}
	if b.Prices == nil {
		b.Prices = []Price{}
	}
	if b.Settings.Validate() != nil {
		b.Settings = DefaultSettings()
	}
	if b.Settings.Basis == "" {
		b.Settings.Basis = BasisModal
	}
	sort.SliceStable(b.Markets, func(i, j int) bool { return norm(b.Markets[i].Name) < norm(b.Markets[j].Name) })
	sortPrices(b.Prices)
}

// FindMarket looks a market up by name, ignoring case and spacing.
func (b *Book) FindMarket(name string) (Market, bool) {
	for _, m := range b.Markets {
		if norm(m.Name) == norm(name) {
			return m, true
		}
	}
	return Market{}, false
}

// PutMarket adds a market or replaces the one with the same name.
func (b *Book) PutMarket(m Market) (Market, error) {
	m.Name = strings.Join(strings.Fields(m.Name), " ")
	if err := m.Validate(); err != nil {
		return Market{}, err
	}
	for i := range b.Markets {
		if norm(b.Markets[i].Name) == norm(m.Name) {
			b.Markets[i] = m
			return m, nil
		}
	}
	b.Markets = append(b.Markets, m)
	b.Normalise()
	return m, nil
}

// RemoveMarket deletes a market's costs. Its prices stay: they are public data
// and may be wanted again.
func (b *Book) RemoveMarket(name string) bool {
	for i := range b.Markets {
		if norm(b.Markets[i].Name) == norm(name) {
			b.Markets = append(b.Markets[:i], b.Markets[i+1:]...)
			return true
		}
	}
	return false
}

// ImportResult says what an import did.
type ImportResult struct {
	Added    int `json:"added"`
	Replaced int `json:"replaced"`
	Total    int `json:"total"`
}

// ImportPrices merges prices in: a quote for the same day, market, commodity,
// variety and grade replaces the one already held — a corrected file wins —
// and anything new is added.
func (b *Book) ImportPrices(prices []Price) ImportResult {
	at := make(map[string]int, len(b.Prices))
	for i, p := range b.Prices {
		at[p.key()] = i
	}
	var res ImportResult
	for _, p := range prices {
		if i, ok := at[p.key()]; ok {
			b.Prices[i] = p
			res.Replaced++
			continue
		}
		at[p.key()] = len(b.Prices)
		b.Prices = append(b.Prices, p)
		res.Added++
	}
	sortPrices(b.Prices)
	res.Total = len(b.Prices)
	return res
}

// Commodity is a commodity in the price data with the varieties seen for it.
type Commodity struct {
	Name      string   `json:"name"`
	Varieties []string `json:"varieties"`
	Markets   []string `json:"markets"`
	From      Date     `json:"from"`
	To        Date     `json:"to"`
	Quotes    int      `json:"quotes"`
}

// Commodities lists what the imported prices cover, for the pickers.
func (b *Book) Commodities() []Commodity {
	type acc struct {
		c         Commodity
		varieties map[string]bool
		markets   map[string]bool
	}
	by := map[string]*acc{}
	for _, p := range b.Prices {
		a := by[norm(p.Commodity)]
		if a == nil {
			a = &acc{c: Commodity{Name: p.Commodity, From: p.Date, To: p.Date}, varieties: map[string]bool{}, markets: map[string]bool{}}
			by[norm(p.Commodity)] = a
		}
		a.c.Quotes++
		if p.Date < a.c.From {
			a.c.From = p.Date
		}
		if p.Date > a.c.To {
			a.c.To = p.Date
		}
		if !a.varieties[norm(p.Variety)] {
			a.varieties[norm(p.Variety)] = true
			a.c.Varieties = append(a.c.Varieties, p.Variety)
		}
		if !a.markets[norm(p.Market)] {
			a.markets[norm(p.Market)] = true
			a.c.Markets = append(a.c.Markets, p.Market)
		}
	}
	out := make([]Commodity, 0, len(by))
	for _, a := range by {
		sort.Strings(a.c.Varieties)
		sort.Strings(a.c.Markets)
		out = append(out, a.c)
	}
	sort.Slice(out, func(i, j int) bool { return norm(out[i].Name) < norm(out[j].Name) })
	return out
}

// MarketNames lists every market in the price data, so the market form can
// offer names spelled exactly as the file spells them.
func (b *Book) MarketNames() []string {
	seen := map[string]bool{}
	out := []string{}
	for _, p := range b.Prices {
		if !seen[norm(p.Market)] {
			seen[norm(p.Market)] = true
			out = append(out, p.Market)
		}
	}
	sort.Slice(out, func(i, j int) bool { return norm(out[i]) < norm(out[j]) })
	return out
}

// selection is what a ranking or a trend is asked about.
func matches(p Price, commodity, variety string) bool {
	if norm(p.Commodity) != norm(commodity) {
		return false
	}
	return variety == "" || norm(p.Variety) == norm(variety)
}

// pickPrice chooses the price a line ranks on: the basis price on the latest
// day quoted on or before asOf, or with averageDays > 1 the mean of the basis
// price over the quoted days within that many calendar days ending on the
// latest one. The mean rounds to the nearest paisa.
func pickPrice(line []Price, asOf Date, basis Basis, averageDays int) (price Paise, latest Date, quotes int, ok bool) {
	var usable []Price
	for _, p := range line {
		if p.Date <= asOf {
			usable = append(usable, p)
		}
	}
	if len(usable) == 0 {
		return 0, "", 0, false
	}
	latest = usable[len(usable)-1].Date // line is in date order
	if averageDays < 1 {
		averageDays = 1
	}
	start := latest.AddDays(-(averageDays - 1))
	var sum int64
	for _, p := range usable {
		if p.Date >= start {
			sum += int64(p.on(basis))
			quotes++
		}
	}
	return Paise(mulDiv(sum, 1, int64(quotes))), latest, quotes, true
}

// lines groups matching prices by market, variety and grade, each in date
// order.
func (b *Book) lines(commodity, variety string) (map[string][]Price, []string) {
	out := map[string][]Price{}
	var order []string
	for _, p := range b.Prices {
		if !matches(p, commodity, variety) {
			continue
		}
		k := p.lineKey()
		if _, ok := out[k]; !ok {
			order = append(order, k)
		}
		out[k] = append(out[k], p)
	}
	sort.Strings(order)
	return out, order
}

// Query is one ranking request.
type Query struct {
	Commodity   string `json:"commodity"`
	Variety     string `json:"variety"`
	AsOf        Date   `json:"asOf"`
	Lot         Lot    `json:"lot"`
	Basis       Basis  `json:"basis"`
	AverageDays int    `json:"averageDays"`
	MaxAgeDays  int    `json:"maxAgeDays"`
}

// QueryFromSettings fills a query from the saved defaults.
func (b *Book) QueryFromSettings(commodity, variety string, asOf Date) Query {
	s := b.Settings
	return Query{
		Commodity: commodity, Variety: variety, AsOf: asOf,
		Lot:   Lot{QuantityKg: s.QuantityKg, VehicleCapacityKg: s.VehicleCapacityKg},
		Basis: s.Basis, AverageDays: s.AverageDays, MaxAgeDays: s.MaxAgeDays,
	}
}

// Validate refuses a query that cannot be ranked.
func (q Query) Validate() error {
	if strings.TrimSpace(q.Commodity) == "" {
		return errors.New("choose a commodity")
	}
	if _, err := ParseDate(string(q.AsOf)); err != nil {
		return fmt.Errorf("as-of date: %w", err)
	}
	return Settings{QuantityKg: q.Lot.QuantityKg, VehicleCapacityKg: q.Lot.VehicleCapacityKg,
		Basis: q.Basis, AverageDays: q.AverageDays, MaxAgeDays: q.MaxAgeDays}.Validate()
}
