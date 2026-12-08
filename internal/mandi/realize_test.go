package mandi

import (
	"encoding/json"
	"testing"
)

func rupees(t *testing.T, s string) Paise {
	t.Helper()
	v, err := ParseRupees(s)
	if err != nil {
		t.Fatalf("ParseRupees(%q): %v", s, err)
	}
	return v
}

func TestParseRupees(t *testing.T) {
	cases := map[string]Paise{
		"2150": 215000, "2,150.5": 215050, "₹ 2150.50": 215050, "Rs. 2150": 215000,
		"0.05": 5, ".5": 50, "": 0, "-12.30": -1230, "1,00,000": 10000000,
	}
	for in, want := range cases {
		got, err := ParseRupees(in)
		if err != nil || got != want {
			t.Errorf("ParseRupees(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	for _, bad := range []string{"12.345", "abc", "1.2.3", "12a", "99999999999"} {
		if _, err := ParseRupees(bad); err == nil {
			t.Errorf("ParseRupees(%q) accepted a bad amount", bad)
		}
	}
}

func TestPaiseStringAndJSON(t *testing.T) {
	if got := Paise(-123405).String(); got != "-1234.05" {
		t.Errorf("String = %q", got)
	}
	raw, _ := json.Marshal(struct{ P Paise }{215050})
	if string(raw) != `{"P":"2150.50"}` {
		t.Errorf("marshal = %s", raw)
	}
	var back struct{ P Paise }
	if err := json.Unmarshal(raw, &back); err != nil || back.P != 215050 {
		t.Errorf("round trip = %d, %v", back.P, err)
	}
	if err := json.Unmarshal([]byte(`{"P":2150}`), &back); err == nil {
		t.Error("a bare number was accepted as money; it is ambiguous between rupees and paise")
	}
}

func TestParsePercent(t *testing.T) {
	cases := map[string]Bps{"1.5": 150, "1.50%": 150, "0": 0, "": 0, "100": 10000, "0.25": 25}
	for in, want := range cases {
		if got, err := ParsePercent(in); err != nil || got != want {
			t.Errorf("ParsePercent(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	for _, bad := range []string{"150", "-1", "1.234", "x"} {
		if _, err := ParsePercent(bad); err == nil {
			t.Errorf("ParsePercent(%q) accepted", bad)
		}
	}
}

func TestMulDivRoundsHalfAwayFromZero(t *testing.T) {
	cases := []struct{ a, b, c, want int64 }{
		{7, 1, 2, 4}, {-7, 1, 2, -4}, {5, 1, 3, 2}, {4, 1, 3, 1}, {-4, 1, 3, -1}, {1, 1, 0, 0},
		{9_000_000_000_000_000_000, 10, 100, 900_000_000_000_000_000}, // the product overflows int64; the answer does not
	}
	for _, c := range cases {
		if got := mulDiv(c.a, c.b, c.c); got != c.want {
			t.Errorf("mulDiv(%d,%d,%d) = %d, want %d", c.a, c.b, c.c, got, c.want)
		}
	}
}

// The worked example in the README and on the explainer page. Ten quintals of
// tomato in a pickup that carries two tonnes.
func workedMarkets() (Market, Market, Market) {
	town := Market{Name: "Town", DistanceKm: 12, RoundTrip: true, FreightPerKm: 1800,
		CommissionPct: 600, LabourPerQuintal: 2500, OtherPerLot: 5000}
	district := Market{Name: "District", DistanceKm: 48, RoundTrip: true, FreightPerKm: 1800,
		CommissionPct: 400, MarketFeePct: 100, LabourPerQuintal: 3000, OtherPerLot: 10000, TransitLossPct: 100}
	metro := Market{Name: "Metro", DistanceKm: 165, FreightPerTrip: 650000,
		CommissionPct: 800, LabourPerQuintal: 4000, OtherPerLot: 30000, TransitLossPct: 300}
	return town, district, metro
}

var workedLot = Lot{QuantityKg: 1000, VehicleCapacityKg: 2000}

func TestRealizeWorkedExample(t *testing.T) {
	town, district, metro := workedMarkets()

	d := Realize(workedLot, district, rupees(t, "1800"))
	want := Breakdown{PricePerQuintal: 180000, QuantityKg: 1000, LostKg: 10, SoldKg: 990, Trips: 1, KmCharged: 96,
		Gross: 1782000, Commission: 71280, MarketFee: 17820, Labour: 29700, Other: 10000, Freight: 172800,
		Deductions: 301600, Net: 1480400, NetPerQuintal: 148040}
	if d != want {
		t.Errorf("district:\n got %+v\nwant %+v", d, want)
	}

	if got := Realize(workedLot, town, rupees(t, "1600")); got.Net != rupees(t, "14308") || got.Freight != rupees(t, "432") {
		t.Errorf("town net = %s, freight %s; want 14308.00, 432.00", got.Net, got.Freight)
	}

	m := Realize(workedLot, metro, rupees(t, "2200"))
	if m.SoldKg != 970 || m.Gross != rupees(t, "21340") || m.Commission != rupees(t, "1707.20") ||
		m.Freight != rupees(t, "6500") || m.Net != rupees(t, "12444.80") {
		t.Errorf("metro = %+v", m)
	}
}

func TestRealizeTripsAndPerQuintalFreight(t *testing.T) {
	m := Market{Name: "x", DistanceKm: 10, FreightPerTrip: 100000, FreightPerKm: 1000, FreightPerQuintal: 500}
	b := Realize(Lot{QuantityKg: 4500, VehicleCapacityKg: 2000}, m, 100000)
	// three trips of (₹1000 + 10 km × ₹10) plus 45 quintals × ₹5
	if b.Trips != 3 || b.Freight != 3*(100000+10000)+22500 {
		t.Errorf("trips %d freight %s", b.Trips, b.Freight)
	}
	if (Lot{QuantityKg: 4000, VehicleCapacityKg: 2000}).Trips() != 2 || (Lot{QuantityKg: 5}).Trips() != 1 {
		t.Error("trip count is off at an exact multiple or with no capacity set")
	}
}

func TestRealizeCanGoNegative(t *testing.T) {
	m := Market{Name: "far", FreightPerTrip: 1000000}
	b := Realize(Lot{QuantityKg: 100}, m, 100000)
	if b.Net != 100000-1000000 || b.NetPerQuintal != -900000 {
		t.Errorf("a trip that costs more than the lot fetches must show a loss, got %s / %s", b.Net, b.NetPerQuintal)
	}
}

func TestPriceToMatchIsTheExactBoundary(t *testing.T) {
	town, district, _ := workedMarkets()
	best := Realize(workedLot, district, rupees(t, "1800")).Net
	p, ok := PriceToMatch(workedLot, town, best)
	if !ok || p != rupees(t, "1652.77") {
		t.Fatalf("PriceToMatch = %s, %v; want 1652.77", p, ok)
	}
	if Realize(workedLot, town, p).Net < best || Realize(workedLot, town, p-1).Net >= best {
		t.Error("the price is not the lowest one that reaches the target")
	}
	// The district matches itself at its own price.
	if p, _ := PriceToMatch(workedLot, district, best); p != rupees(t, "1800") {
		t.Errorf("self match = %s", p)
	}
	if _, ok := PriceToMatch(workedLot, Market{Name: "all", CommissionPct: 10000}, best); ok {
		t.Error("a market whose charges take the whole sale cannot match anything")
	}
}

func TestMarketAndLotValidation(t *testing.T) {
	bad := []Market{
		{Name: " "},
		{Name: "x", DistanceKm: -1},
		{Name: "x", FreightPerKm: -5},
		{Name: "x", CommissionPct: 6000, MarketFeePct: 4000},
		{Name: "x", TransitLossPct: 10000},
	}
	for _, m := range bad {
		if m.Validate() == nil {
			t.Errorf("accepted %+v", m)
		}
	}
	if (Market{Name: "ok", CommissionPct: 800}).Validate() != nil {
		t.Error("refused a sound market")
	}
	for _, l := range []Lot{{QuantityKg: 0}, {QuantityKg: MaxLotKg + 1}, {QuantityKg: 10, VehicleCapacityKg: -1}} {
		if l.Validate() == nil {
			t.Errorf("accepted lot %+v", l)
		}
	}
}
