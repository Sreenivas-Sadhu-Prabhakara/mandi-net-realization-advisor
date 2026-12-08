package mandi

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

func readFixture(t *testing.T, name string) ([]Price, []string) {
	t.Helper()
	f, err := os.Open("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	prices, warnings, err := ReadPricesCSV(f)
	if err != nil {
		t.Fatalf("ReadPricesCSV(%s): %v", name, err)
	}
	return prices, warnings
}

func TestReadDataGovCSV(t *testing.T) {
	prices, warnings := readFixture(t, "datagov.csv")
	if len(prices) != 5 {
		t.Fatalf("got %d prices, want 5: %+v", len(prices), prices)
	}
	first := prices[0]
	if first.Date != "2026-12-02" || first.Market != "Kolar" || first.State != "Karnataka" ||
		first.Variety != "Hybrid" || first.Min != 120000 || first.Max != 200000 || first.Modal != 160000 {
		t.Errorf("first = %+v", first)
	}
	// NR row and impossible date skipped; out-of-order min/modal/max kept with a warning.
	joined := strings.Join(warnings, "\n")
	for _, want := range []string{"line 6 skipped", "line 7 skipped", "line 8 kept"} {
		if !strings.Contains(joined, want) {
			t.Errorf("warnings missing %q:\n%s", want, joined)
		}
	}
}

func TestReadAgmarknetReportWithTitleLine(t *testing.T) {
	prices, warnings := readFixture(t, "agmarknet.csv")
	if len(prices) != 2 || len(warnings) != 0 {
		t.Fatalf("prices %+v warnings %v", prices, warnings)
	}
	if prices[0].Modal != 160000 || prices[0].Min != 120000 || prices[0].Date != "2026-12-02" {
		t.Errorf("grouped thousands or the date were misread: %+v", prices[0])
	}
	if prices[1].Min != 155000 || prices[1].Max != 155000 {
		t.Errorf("blank min/max should take the modal: %+v", prices[1])
	}
}

func TestReadCSVWithoutHeaderIsRefused(t *testing.T) {
	if _, _, err := ReadPricesCSV(strings.NewReader("a,b,c\n1,2,3\n")); err == nil {
		t.Error("a file with no recognisable header was accepted")
	}
}

func TestPricesCSVRoundTrip(t *testing.T) {
	prices, _ := readFixture(t, "datagov.csv")
	var buf bytes.Buffer
	if err := WritePricesCSV(&buf, prices); err != nil {
		t.Fatal(err)
	}
	back, warnings, err := ReadPricesCSV(&buf)
	if err != nil || len(back) != len(prices) {
		t.Fatalf("round trip: %d prices, %v, %v", len(back), warnings, err)
	}
	for i := range prices {
		if back[i] != prices[i] {
			t.Errorf("row %d: %+v != %+v", i, back[i], prices[i])
		}
	}
}

func TestParseDateLayouts(t *testing.T) {
	for _, in := range []string{"2026-12-02", "02/12/2026", "2/12/2026", "02-12-2026", "02 Dec 2026", "2-Dec-2026", "02-Dec-26", "2 December 2026"} {
		if d, err := ParseDate(in); err != nil || d != "2026-12-02" {
			t.Errorf("ParseDate(%q) = %q, %v", in, d, err)
		}
	}
	for _, bad := range []string{"", "31/02/2026", "12/31/2026", "yesterday"} {
		if _, err := ParseDate(bad); err == nil {
			t.Errorf("ParseDate(%q) accepted", bad)
		}
	}
	if Date("2026-12-02").DaysUntil("2026-12-09") != 7 || Date("2026-03-01").AddDays(-1) != "2026-02-28" {
		t.Error("date arithmetic is off")
	}
}

func TestImportMergesAndCorrections(t *testing.T) {
	b := New()
	prices, _ := readFixture(t, "datagov.csv")
	if res := b.ImportPrices(prices); res.Added != 5 || res.Total != 5 {
		t.Fatalf("first import %+v", res)
	}
	fix := prices[0]
	fix.Modal = 165000
	fix.Market = "  KOLAR " // same market, spelled differently
	res := b.ImportPrices([]Price{fix})
	if res.Replaced != 1 || res.Added != 0 || res.Total != 5 {
		t.Fatalf("correction %+v", res)
	}
	cs := b.Commodities()
	if len(cs) != 1 || cs[0].Name != "Tomato" || len(cs[0].Varieties) != 2 || len(cs[0].Markets) != 2 ||
		cs[0].From != "2026-12-02" || cs[0].To != "2026-12-03" {
		t.Errorf("commodities = %+v", cs)
	}
}

func TestPutAndRemoveMarket(t *testing.T) {
	b := New()
	if _, err := b.PutMarket(Market{Name: "  Kolar   APMC "}); err != nil {
		t.Fatal(err)
	}
	if _, err := b.PutMarket(Market{Name: "kolar apmc", DistanceKm: 9}); err != nil {
		t.Fatal(err)
	}
	if len(b.Markets) != 1 || b.Markets[0].DistanceKm != 9 {
		t.Errorf("a second put with the same name should replace: %+v", b.Markets)
	}
	if _, err := b.PutMarket(Market{Name: ""}); err == nil {
		t.Error("nameless market accepted")
	}
	if !b.RemoveMarket("KOLAR APMC") || b.RemoveMarket("nowhere") || len(b.Markets) != 0 {
		t.Error("remove is off")
	}
}

func TestPickPriceLatestAndAverage(t *testing.T) {
	line := []Price{
		{Date: "2026-12-01", Min: 100, Modal: 1000, Max: 2000},
		{Date: "2026-12-03", Min: 200, Modal: 1100, Max: 2100},
		{Date: "2026-12-04", Min: 300, Modal: 1201, Max: 2200},
		{Date: "2026-12-09", Min: 400, Modal: 5000, Max: 9000},
	}
	p, latest, n, ok := pickPrice(line, "2026-12-05", BasisModal, 1)
	if !ok || p != 1201 || latest != "2026-12-04" || n != 1 {
		t.Errorf("latest = %d %s %d %v", p, latest, n, ok)
	}
	// three days ending 4 Dec covers the 3rd and 4th: (1100+1201)/2 = 1150.5 → 1151
	if p, _, n, _ := pickPrice(line, "2026-12-05", BasisModal, 3); p != 1151 || n != 2 {
		t.Errorf("average = %d over %d", p, n)
	}
	if p, _, _, _ := pickPrice(line, "2026-12-05", BasisMin, 1); p != 300 {
		t.Errorf("min basis = %d", p)
	}
	if _, _, _, ok := pickPrice(line, "2026-11-30", BasisModal, 1); ok {
		t.Error("a price from after the as-of date was used")
	}
}

func TestRankWorkedExample(t *testing.T) {
	town, district, metro := workedMarkets()
	b := New()
	for _, m := range []Market{town, district, metro, {Name: "Idle", DistanceKm: 1}} {
		if _, err := b.PutMarket(m); err != nil {
			t.Fatal(err)
		}
	}
	day := Date("2026-12-07")
	b.ImportPrices([]Price{
		{Date: day, Market: "Town", Commodity: "Tomato", Modal: 160000, Min: 150000, Max: 170000},
		{Date: day, Market: "District", Commodity: "Tomato", Modal: 180000, Min: 170000, Max: 190000},
		{Date: day, Market: "Metro", Commodity: "Tomato", Modal: 220000, Min: 200000, Max: 240000},
		{Date: day, Market: "Unknown Yard", Commodity: "Tomato", Modal: 250000, Min: 250000, Max: 250000},
		{Date: "2026-11-20", Market: "Faraway", Commodity: "Tomato", Modal: 1, Min: 1, Max: 1},
		{Date: day, Market: "Town", Commodity: "Onion", Modal: 999999, Min: 1, Max: 999999},
	})
	q := b.QueryFromSettings("tomato", "", "2026-12-08")
	q.Lot = workedLot
	r, err := b.Rank(q)
	if err != nil {
		t.Fatal(err)
	}
	var order []string
	for _, row := range r.Rows {
		order = append(order, row.Market)
	}
	if strings.Join(order, ",") != "District,Town,Metro" {
		t.Fatalf("order = %v", order)
	}
	top, second, third := r.Rows[0], r.Rows[1], r.Rows[2]
	if top.Rank != 1 || top.Net != 1480400 || top.BehindBest != 0 || top.AgeDays != 1 || top.Stale {
		t.Errorf("top = %+v", top)
	}
	if second.BehindBest != 1480400-1430800 || second.PriceToMatch != 165277 || !second.CanMatch {
		t.Errorf("second = %+v", second)
	}
	if third.Net != 1244480 {
		t.Errorf("third net = %s", third.Net)
	}
	if len(r.NoPrice) != 1 || r.NoPrice[0] != "Idle" {
		t.Errorf("noPrice = %v", r.NoPrice)
	}
	if len(r.Unconfigured) != 2 || r.Unconfigured[0].Market != "Unknown Yard" {
		t.Errorf("unconfigured = %+v", r.Unconfigured)
	}
}

func TestRankPutsStalePricesLast(t *testing.T) {
	b := New()
	b.PutMarket(Market{Name: "Fresh"})
	b.PutMarket(Market{Name: "Old"})
	b.ImportPrices([]Price{
		{Date: "2026-12-07", Market: "Fresh", Commodity: "Onion", Modal: 100000, Min: 100000, Max: 100000},
		{Date: "2026-11-01", Market: "Old", Commodity: "Onion", Modal: 900000, Min: 900000, Max: 900000},
	})
	r, err := b.Rank(b.QueryFromSettings("Onion", "", "2026-12-08"))
	if err != nil {
		t.Fatal(err)
	}
	if r.Rows[0].Market != "Fresh" || !r.Rows[1].Stale || r.Rows[1].AgeDays != 37 {
		t.Errorf("rows = %+v", r.Rows)
	}
}

func TestRankRefusesABadQuery(t *testing.T) {
	b := New()
	bad := []Query{
		{Commodity: "", AsOf: "2026-12-01"},
		b.QueryFromSettings("Onion", "", "not a date"),
	}
	q := b.QueryFromSettings("Onion", "", "2026-12-01")
	q.Lot.QuantityKg = 0
	bad = append(bad, q)
	q = b.QueryFromSettings("Onion", "", "2026-12-01")
	q.Basis = "median"
	bad = append(bad, q)
	for _, q := range bad {
		if _, err := b.Rank(q); err == nil {
			t.Errorf("accepted %+v", q)
		}
	}
}

func TestRankingCSV(t *testing.T) {
	b := Sample("2026-12-08")
	r, err := b.Rank(b.QueryFromSettings("Tomato", "", "2026-12-08"))
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := WriteRankingCSV(&buf, r); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) != 1+len(r.Rows) || !strings.HasPrefix(lines[0], "Rank,Market") {
		t.Errorf("csv = %s", buf.String())
	}
}

func TestTrendAndStats(t *testing.T) {
	b := Sample("2026-12-08")
	tr, err := b.Trend("Tomato", "", "2026-11-25", "2026-12-08")
	if err != nil {
		t.Fatal(err)
	}
	if len(tr.Series) != 4 {
		t.Fatalf("series = %d", len(tr.Series))
	}
	for _, s := range tr.Series {
		for _, p := range s.Points {
			if p.Date < "2026-11-25" || p.Date > "2026-12-08" {
				t.Errorf("%s point %s outside the window", s.Market, p.Date)
			}
			if s.Configured != (p.NetPerQuintal != nil) {
				t.Errorf("%s: net shown %v for configured %v", s.Market, p.NetPerQuintal != nil, s.Configured)
			}
		}
		if s.Stats.Low > s.Stats.Mean || s.Stats.Mean > s.Stats.High || s.Stats.Change != s.Stats.Latest-s.Stats.First {
			t.Errorf("%s stats inconsistent: %+v", s.Market, s.Stats)
		}
	}
	st := summarise([]Point{{Modal: 1000}, {Modal: 800}, {Modal: 900}})
	if st.Mean != 900 || st.Low != 800 || st.High != 1000 || st.Change != -100 || st.ChangeBps != -1000 {
		t.Errorf("summarise = %+v", st)
	}
	if _, err := b.Trend("Tomato", "", "2026-12-08", "2026-12-01"); err == nil {
		t.Error("a backwards window was accepted")
	}
}

func TestSampleIsMarkedAndRanks(t *testing.T) {
	b := Sample("2026-12-08")
	for _, p := range b.Prices {
		if !strings.Contains(p.Market, "(sample)") {
			t.Fatalf("sample price for %q is not marked as a sample", p.Market)
		}
	}
	for _, m := range b.Markets {
		if err := m.Validate(); err != nil {
			t.Error(err)
		}
	}
	r, err := b.Rank(b.QueryFromSettings("Onion", "Red", "2026-12-08"))
	if err != nil || len(r.Rows) != 3 {
		t.Fatalf("rank onion: %v %+v", err, r.Rows)
	}
}

func TestNormaliseRepairsAHandEditedFile(t *testing.T) {
	b := &Book{Settings: Settings{QuantityKg: -4}}
	b.Normalise()
	if b.Markets == nil || b.Prices == nil || b.Settings != DefaultSettings() {
		t.Errorf("normalise = %+v", b)
	}
}
