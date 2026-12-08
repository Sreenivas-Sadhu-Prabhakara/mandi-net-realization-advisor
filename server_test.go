package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/sreenivas-sadhu-prabhakara/mandi-net-realization-advisor/internal/mandi"
)

func newTestServer(t *testing.T) (*Server, *Store) {
	t.Helper()
	store, err := OpenStore(filepath.Join(t.TempDir(), "data.json"))
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	ui := fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("<!DOCTYPE html><title>t</title>")}}
	return NewServer(store, ui), store
}

func do(t *testing.T, srv *Server, method, target string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var reader io.Reader
	switch b := body.(type) {
	case nil:
	case string:
		reader = strings.NewReader(b)
	default:
		raw, err := json.Marshal(b)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(raw)
	}
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(method, target, reader))
	return rec
}

func decode[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var out T
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decoding %s: %v", rec.Body.String(), err)
	}
	return out
}

const pricesCSV = `State,District,Market,Commodity,Variety,Grade,Arrival_Date,Min_x0020_Price,Max_x0020_Price,Modal_x0020_Price
S,D,Town,Tomato,Hybrid,FAQ,07/12/2026,1500,1700,1600
S,D,District,Tomato,Hybrid,FAQ,07/12/2026,1700,1900,1800
S,D,Metro,Tomato,Hybrid,FAQ,07/12/2026,2000,2400,2200
S,D,Nowhere,Tomato,Hybrid,FAQ,07/12/2026,2000,2400,2300
S,D,Town,Tomato,Hybrid,FAQ,32/12/2026,1500,1700,1600
`

func setUpWorked(t *testing.T, srv *Server) {
	t.Helper()
	markets := []string{
		`{"name":"Town","distanceKm":12,"roundTrip":true,"freightPerKm":"18","commissionPct":"6","labourPerQuintal":"25","otherPerLot":"50"}`,
		`{"name":"District","enam":true,"distanceKm":48,"roundTrip":true,"freightPerKm":"18","commissionPct":"4","marketFeePct":"1","labourPerQuintal":"30","otherPerLot":"100","transitLossPct":"1"}`,
		`{"name":"Metro","distanceKm":165,"freightPerTrip":"6500","commissionPct":"8","labourPerQuintal":"40","otherPerLot":"300","transitLossPct":"3"}`,
	}
	for _, m := range markets {
		if rec := do(t, srv, http.MethodPut, "/api/market", m); rec.Code != http.StatusOK {
			t.Fatalf("PUT market %s = %d %s", m, rec.Code, rec.Body)
		}
	}
	rec := do(t, srv, http.MethodPost, "/api/prices.csv", pricesCSV)
	if rec.Code != http.StatusOK {
		t.Fatalf("import = %d %s", rec.Code, rec.Body)
	}
	got := decode[importResponse](t, rec)
	if got.Read != 4 || got.Added != 4 || len(got.Warnings) != 1 {
		t.Fatalf("import = %+v", got)
	}
}

func TestServesTheInterfaceWithHeaders(t *testing.T) {
	srv, _ := newTestServer(t)
	rec := do(t, srv, http.MethodGet, "/", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "<!DOCTYPE html>") {
		t.Fatalf("GET / = %d %s", rec.Code, rec.Body)
	}
	for _, h := range []string{"X-Content-Type-Options", "Referrer-Policy", "Cache-Control"} {
		if rec.Header().Get(h) == "" {
			t.Errorf("%s not set", h)
		}
	}
}

func TestStateOnAnEmptyBook(t *testing.T) {
	srv, store := newTestServer(t)
	rec := do(t, srv, http.MethodGet, "/api/state", nil)
	if rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	// Empty lists must be [] and not null, so the interface can iterate them.
	for _, want := range []string{`"markets":[]`, `"commodities":[]`, `"marketNames":[]`} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Errorf("state missing %s: %s", want, rec.Body)
		}
	}
	st := decode[stateResponse](t, rec)
	if st.DataFile != store.Path() || st.Settings != mandi.DefaultSettings() {
		t.Errorf("state = %+v", st)
	}
	if _, err := os.Stat(store.Path()); !os.IsNotExist(err) {
		t.Error("looking at the tool created the data file")
	}
}

func TestRankEndToEnd(t *testing.T) {
	srv, _ := newTestServer(t)
	setUpWorked(t, srv)

	rec := do(t, srv, http.MethodGet, "/api/rank?commodity=Tomato&asOf=2026-12-08&quantityKg=1000&vehicleCapacityKg=2000", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("rank = %d %s", rec.Code, rec.Body)
	}
	r := decode[mandi.Ranking](t, rec)
	if len(r.Rows) != 3 || r.Rows[0].Market != "District" || r.Rows[0].Net != 1480400 || r.Rows[1].Market != "Town" {
		t.Fatalf("rows = %+v", r.Rows)
	}
	if !strings.Contains(rec.Body.String(), `"net":"14804.00"`) {
		t.Error("money is not sent as a rupee string")
	}
	if len(r.Unconfigured) != 1 || r.Unconfigured[0].Market != "Nowhere" {
		t.Errorf("unconfigured = %+v", r.Unconfigured)
	}

	rec = do(t, srv, http.MethodGet, "/api/rank.csv?commodity=Tomato&asOf=2026-12-08&quantityKg=1000", nil)
	if rec.Code != http.StatusOK || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/csv") ||
		!strings.Contains(rec.Body.String(), "1,District,") {
		t.Errorf("rank.csv = %d %s", rec.Code, rec.Body)
	}
}

func TestRankRejectsBadParameters(t *testing.T) {
	srv, _ := newTestServer(t)
	for _, target := range []string{
		"/api/rank",
		"/api/rank?commodity=Tomato&asOf=nope",
		"/api/rank?commodity=Tomato&quantityKg=ten",
		"/api/rank?commodity=Tomato&quantityKg=0",
		"/api/rank?commodity=Tomato&basis=median",
		"/api/rank?commodity=Tomato&averageDays=500",
	} {
		if rec := do(t, srv, http.MethodGet, target, nil); rec.Code != http.StatusBadRequest {
			t.Errorf("%s = %d", target, rec.Code)
		}
	}
}

func TestTrendEndpoint(t *testing.T) {
	srv, _ := newTestServer(t)
	setUpWorked(t, srv)
	rec := do(t, srv, http.MethodGet, "/api/trend?commodity=tomato&from=2026-12-01&to=2026-12-08", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("trend = %d %s", rec.Code, rec.Body)
	}
	tr := decode[mandi.Trend](t, rec)
	if len(tr.Series) != 4 {
		t.Errorf("series = %+v", tr.Series)
	}
	for _, target := range []string{"/api/trend", "/api/trend?commodity=x&from=2020-01-01&to=2026-01-01", "/api/trend?commodity=x&to=bad"} {
		if rec := do(t, srv, http.MethodGet, target, nil); rec.Code != http.StatusBadRequest {
			t.Errorf("%s = %d", target, rec.Code)
		}
	}
}

func TestMarketValidationAndDelete(t *testing.T) {
	srv, _ := newTestServer(t)
	for _, bad := range []string{
		`{"name":""}`,
		`{"name":"x","commissionPct":"150"}`,
		`{"name":"x","freightPerKm":"12.345"}`,
		`{"name":"x","freightPerKm":12}`,
		`{"name":"x","surprise":true}`,
		`{"name":"x","freightPerTrip":"-5"}`,
	} {
		if rec := do(t, srv, http.MethodPut, "/api/market", bad); rec.Code != http.StatusBadRequest {
			t.Errorf("PUT %s = %d", bad, rec.Code)
		}
	}
	do(t, srv, http.MethodPut, "/api/market", `{"name":"Kolar"}`)
	if rec := do(t, srv, http.MethodDelete, "/api/market?name=kolar", nil); rec.Code != http.StatusOK {
		t.Errorf("delete = %d", rec.Code)
	}
	if rec := do(t, srv, http.MethodDelete, "/api/market?name=kolar", nil); rec.Code != http.StatusNotFound {
		t.Errorf("second delete = %d", rec.Code)
	}
}

func TestSettingsSavedAndValidated(t *testing.T) {
	srv, store := newTestServer(t)
	rec := do(t, srv, http.MethodPut, "/api/settings", `{"place":"FPO yard","quantityKg":2500,"vehicleCapacityKg":1000,"basis":"min","averageDays":3,"maxAgeDays":5}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("settings = %d %s", rec.Code, rec.Body)
	}
	if st := decode[stateResponse](t, rec); st.Settings.QuantityKg != 2500 || st.Settings.Basis != mandi.BasisMin {
		t.Errorf("settings = %+v", st.Settings)
	}
	if rec := do(t, srv, http.MethodPut, "/api/settings", `{"quantityKg":0,"averageDays":1}`); rec.Code != http.StatusBadRequest {
		t.Errorf("zero quantity = %d", rec.Code)
	}
	// The saved file reloads into the same settings, readable only by its owner.
	reopened, err := OpenStore(store.Path())
	if err != nil {
		t.Fatal(err)
	}
	reopened.Read(func(b *mandi.Book) {
		if b.Settings.Place != "FPO yard" || b.Settings.AverageDays != 3 {
			t.Errorf("reloaded = %+v", b.Settings)
		}
	})
	if info, err := os.Stat(store.Path()); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("data file mode = %v, %v", info.Mode().Perm(), err)
	}
}

func TestImportRefusalsAndClear(t *testing.T) {
	srv, _ := newTestServer(t)
	if rec := do(t, srv, http.MethodPost, "/api/prices.csv", "a,b\n1,2\n"); rec.Code != http.StatusBadRequest {
		t.Errorf("headerless import = %d", rec.Code)
	}
	setUpWorked(t, srv)
	if rec := do(t, srv, http.MethodGet, "/api/prices.csv", nil); !strings.Contains(rec.Body.String(), "Modal_Price") ||
		strings.Count(rec.Body.String(), "\n") != 5 {
		t.Errorf("export = %s", rec.Body)
	}
	rec := do(t, srv, http.MethodDelete, "/api/prices", nil)
	if got := decode[map[string]int](t, rec); got["removed"] != 4 {
		t.Errorf("clear = %v", got)
	}
	if st := decode[stateResponse](t, do(t, srv, http.MethodGet, "/api/state", nil)); st.PriceCount != 0 || len(st.Markets) != 3 {
		t.Errorf("after clear: %d prices, %d markets — markets must survive", st.PriceCount, len(st.Markets))
	}
}

func TestSampleKeepsTheFarmersOwnMarkets(t *testing.T) {
	srv, _ := newTestServer(t)
	do(t, srv, http.MethodPut, "/api/market", `{"name":"Town Mandi (sample)","distanceKm":1}`)
	if rec := do(t, srv, http.MethodPost, "/api/sample", nil); rec.Code != http.StatusOK {
		t.Fatalf("sample = %d %s", rec.Code, rec.Body)
	}
	st := decode[stateResponse](t, do(t, srv, http.MethodGet, "/api/state", nil))
	if len(st.Markets) != 3 || len(st.Commodities) != 2 || st.PriceCount == 0 {
		t.Fatalf("state = %+v", st)
	}
	for _, m := range st.Markets {
		if m.Name == "Town Mandi (sample)" && m.DistanceKm != 1 {
			t.Error("loading the sample overwrote a market the farmer had set up")
		}
	}
}

func TestOpenStoreRefusesACorruptFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bad.json")
	os.WriteFile(path, []byte("{not json"), 0o600)
	if _, err := OpenStore(path); err == nil {
		t.Error("a corrupt data file was opened as if empty; the next save would destroy it")
	}
}
