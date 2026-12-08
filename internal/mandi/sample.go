package mandi

// Sample builds an illustrative book so the tool can be tried before any real
// file is imported. The market names say "(sample)" and the prices are made
// up by a fixed formula: they show how the ranking works and are not, and do
// not resemble, any real day's quotes. Importing a real file alongside them
// is harmless; "Clear prices" removes them.
func Sample(asOf Date) *Book {
	b := New()
	b.Settings.Place = "Sample farm"
	b.Markets = []Market{
		{Name: "Town Mandi (sample)", DistanceKm: 12, RoundTrip: true, FreightPerKm: 1800,
			CommissionPct: 600, LabourPerQuintal: 2500, OtherPerLot: 5000,
			Notes: "Nearest yard. Illustrative charges."},
		{Name: "District APMC (sample)", ENAM: true, DistanceKm: 48, RoundTrip: true, FreightPerKm: 1800,
			CommissionPct: 400, MarketFeePct: 100, LabourPerQuintal: 3000, OtherPerLot: 10000, TransitLossPct: 100,
			Notes: "eNAM yard; the market fee here is assumed deducted from the seller. Illustrative."},
		{Name: "Metro Terminal Market (sample)", DistanceKm: 165, FreightPerTrip: 650000,
			CommissionPct: 800, LabourPerQuintal: 4000, OtherPerLot: 30000, TransitLossPct: 300,
			Notes: "Hired truck, lump sum per trip. Illustrative."},
	}
	type line struct {
		market, district, commodity, variety string
		base, swing                          int64 // rupees per quintal
	}
	lines := []line{
		{"Town Mandi (sample)", "Sample District", "Tomato", "Hybrid", 1500, 300},
		{"District APMC (sample)", "Sample District", "Tomato", "Hybrid", 1650, 280},
		{"Metro Terminal Market (sample)", "Metro District", "Tomato", "Hybrid", 2000, 420},
		{"Far Bazaar (sample)", "Other District", "Tomato", "Hybrid", 1900, 350},
		{"Town Mandi (sample)", "Sample District", "Onion", "Red", 2300, 200},
		{"District APMC (sample)", "Sample District", "Onion", "Red", 2400, 180},
		{"Metro Terminal Market (sample)", "Metro District", "Onion", "Red", 2650, 260},
	}
	for li, l := range lines {
		for d := 27; d >= 0; d-- {
			// Skip one day in seven per line, as real markets close.
			if (d+li)%7 == 3 {
				continue
			}
			wave := int64((d*37+li*53)%21) - 10 // −10…+10, fixed by the day and line
			trend := int64(27-d) * l.swing / 54 // a slow rise over the four weeks
			modal := (l.base + trend + wave*l.swing/20) * 100
			b.Prices = append(b.Prices, Price{
				Date: asOf.AddDays(-d), State: "Sample State", District: l.district, Market: l.market,
				Commodity: l.commodity, Variety: l.variety, Grade: "FAQ",
				Min: Paise(modal - l.swing*40), Max: Paise(modal + l.swing*30), Modal: Paise(modal),
			})
		}
	}
	b.Normalise()
	return b
}
