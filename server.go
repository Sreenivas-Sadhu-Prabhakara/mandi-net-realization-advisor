package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"strconv"
	"strings"

	"github.com/sreenivas-sadhu-prabhakara/mandi-net-realization-advisor/internal/mandi"
)

// maxBodyBytes caps every request body. A month of daily prices for one state
// and a handful of commodities is a few hundred kilobytes; an all-India day
// from data.gov.in is a few megabytes. Filter the download before importing
// anything bigger.
const maxBodyBytes = 16 << 20 // 16 MiB

// Server wires the local web interface and the JSON API over one Store. The
// interface is served from the binary and talks to /api on the same loopback
// address; there is no other origin and no outbound request of any kind.
type Server struct {
	store *Store
	ui    fs.FS
	mux   *http.ServeMux
}

// NewServer builds the router.
func NewServer(store *Store, ui fs.FS) *Server {
	s := &Server{store: store, ui: ui, mux: http.NewServeMux()}
	s.routes()
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	s.mux.ServeHTTP(w, r)
}

func (s *Server) routes() {
	s.mux.Handle("GET /", http.FileServerFS(s.ui))

	s.mux.HandleFunc("GET /api/state", s.handleState)
	s.mux.HandleFunc("GET /api/rank", s.handleRank)
	s.mux.HandleFunc("GET /api/rank.csv", s.handleRankCSV)
	s.mux.HandleFunc("GET /api/trend", s.handleTrend)
	s.mux.HandleFunc("GET /api/prices.csv", s.handleExportPrices)

	s.mux.HandleFunc("PUT /api/settings", s.handlePutSettings)
	s.mux.HandleFunc("PUT /api/market", s.handlePutMarket)
	s.mux.HandleFunc("DELETE /api/market", s.handleDeleteMarket)
	s.mux.HandleFunc("POST /api/prices.csv", s.handleImportPrices)
	s.mux.HandleFunc("DELETE /api/prices", s.handleClearPrices)
	s.mux.HandleFunc("POST /api/sample", s.handleSample)
}

// ---------- reads ----------

type stateResponse struct {
	Today       mandi.Date        `json:"today"`
	DataFile    string            `json:"dataFile"`
	Settings    mandi.Settings    `json:"settings"`
	Markets     []mandi.Market    `json:"markets"`
	Commodities []mandi.Commodity `json:"commodities"`
	MarketNames []string          `json:"marketNames"`
	PriceCount  int               `json:"priceCount"`
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	out := stateResponse{Today: mandi.Today(), DataFile: s.store.Path()}
	s.store.Read(func(b *mandi.Book) {
		out.Settings = b.Settings
		out.Markets = append([]mandi.Market{}, b.Markets...)
		out.Commodities = b.Commodities()
		out.MarketNames = b.MarketNames()
		out.PriceCount = len(b.Prices)
	})
	writeJSON(w, http.StatusOK, out)
}

// rankQuery reads a ranking request from the query string. Anything left off
// takes the saved setting, so the interface can send only what was changed.
func (s *Server) rankQuery(r *http.Request) (mandi.Query, error) {
	v := r.URL.Query()
	asOf := mandi.Today()
	if raw := strings.TrimSpace(v.Get("asOf")); raw != "" {
		d, err := mandi.ParseDate(raw)
		if err != nil {
			return mandi.Query{}, err
		}
		asOf = d
	}
	var q mandi.Query
	s.store.Read(func(b *mandi.Book) {
		q = b.QueryFromSettings(strings.TrimSpace(v.Get("commodity")), strings.TrimSpace(v.Get("variety")), asOf)
	})

	ints := []struct {
		name string
		dst  *int64
	}{{"quantityKg", &q.Lot.QuantityKg}, {"vehicleCapacityKg", &q.Lot.VehicleCapacityKg}}
	for _, f := range ints {
		if raw := strings.TrimSpace(v.Get(f.name)); raw != "" {
			n, err := strconv.ParseInt(raw, 10, 64)
			if err != nil {
				return mandi.Query{}, fmt.Errorf("%s: %q is not a whole number of kilograms", f.name, raw)
			}
			*f.dst = n
		}
	}
	for name, dst := range map[string]*int{"averageDays": &q.AverageDays, "maxAgeDays": &q.MaxAgeDays} {
		if raw := strings.TrimSpace(v.Get(name)); raw != "" {
			n, err := strconv.Atoi(raw)
			if err != nil {
				return mandi.Query{}, fmt.Errorf("%s: %q is not a whole number of days", name, raw)
			}
			*dst = n
		}
	}
	if raw := strings.TrimSpace(v.Get("basis")); raw != "" {
		basis, err := mandi.ParseBasis(raw)
		if err != nil {
			return mandi.Query{}, err
		}
		q.Basis = basis
	}
	return q, q.Validate()
}

func (s *Server) ranking(r *http.Request) (mandi.Ranking, error) {
	q, err := s.rankQuery(r)
	if err != nil {
		return mandi.Ranking{}, err
	}
	var out mandi.Ranking
	s.store.Read(func(b *mandi.Book) { out, err = b.Rank(q) })
	return out, err
}

func (s *Server) handleRank(w http.ResponseWriter, r *http.Request) {
	out, err := s.ranking(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleRankCSV(w http.ResponseWriter, r *http.Request) {
	out, err := s.ranking(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="mandi-ranking.csv"`)
	_ = mandi.WriteRankingCSV(w, out)
}

func (s *Server) handleTrend(w http.ResponseWriter, r *http.Request) {
	v := r.URL.Query()
	to := mandi.Today()
	if raw := strings.TrimSpace(v.Get("to")); raw != "" {
		d, err := mandi.ParseDate(raw)
		if err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		to = d
	}
	from := to.AddDays(-29)
	if raw := strings.TrimSpace(v.Get("from")); raw != "" {
		d, err := mandi.ParseDate(raw)
		if err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		from = d
	}
	if from.DaysUntil(to) > 366 {
		writeError(w, http.StatusBadRequest, errors.New("a trend covers at most a year at a time"))
		return
	}
	var out mandi.Trend
	var err error
	s.store.Read(func(b *mandi.Book) {
		out, err = b.Trend(strings.TrimSpace(v.Get("commodity")), strings.TrimSpace(v.Get("variety")), from, to)
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleExportPrices(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="mandi-prices.csv"`)
	s.store.Read(func(b *mandi.Book) { _ = mandi.WritePricesCSV(w, b.Prices) })
}

// ---------- writes ----------

func (s *Server) handlePutSettings(w http.ResponseWriter, r *http.Request) {
	var in mandi.Settings
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if in.Basis == "" {
		in.Basis = mandi.BasisModal
	}
	if err := in.Validate(); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := s.store.Write(func(b *mandi.Book) error { b.Settings = in; return nil }); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	s.handleState(w, r)
}

func (s *Server) handlePutMarket(w http.ResponseWriter, r *http.Request) {
	var in mandi.Market
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var saved mandi.Market
	if err := s.store.Write(func(b *mandi.Book) error {
		var err error
		saved, err = b.PutMarket(in)
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleDeleteMarket(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get("name")
	if err := s.store.Write(func(b *mandi.Book) error {
		if !b.RemoveMarket(name) {
			return fmt.Errorf("no market called %q is set up", name)
		}
		return nil
	}); err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"removed": name})
}

type importResponse struct {
	mandi.ImportResult
	Read     int      `json:"read"`
	Warnings []string `json:"warnings"`
}

func (s *Server) handleImportPrices(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	if err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, fmt.Errorf("that file is too large to import — filter it to your state or commodity first: %w", err))
		return
	}
	prices, warnings, err := mandi.ReadPricesCSV(strings.NewReader(string(body)))
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	out := importResponse{Read: len(prices), Warnings: warnings}
	if err := s.store.Write(func(b *mandi.Book) error { out.ImportResult = b.ImportPrices(prices); return nil }); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleClearPrices(w http.ResponseWriter, r *http.Request) {
	removed := 0
	if err := s.store.Write(func(b *mandi.Book) error {
		removed = len(b.Prices)
		b.Prices = []mandi.Price{}
		return nil
	}); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"removed": removed})
}

// handleSample adds the illustrative sample markets and prices, ending today,
// without touching anything the farmer has set up.
func (s *Server) handleSample(w http.ResponseWriter, r *http.Request) {
	sample := mandi.Sample(mandi.Today())
	var res mandi.ImportResult
	if err := s.store.Write(func(b *mandi.Book) error {
		for _, m := range sample.Markets {
			if _, exists := b.FindMarket(m.Name); !exists {
				if _, err := b.PutMarket(m); err != nil {
					return err
				}
			}
		}
		res = b.ImportPrices(sample.Prices)
		return nil
	}); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// ---------- plumbing ----------

func decodeBody(r *http.Request, target any) error {
	decoder := json.NewDecoder(io.LimitReader(r.Body, maxBodyBytes))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("could not read the request: %w", err)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(true)
	_ = encoder.Encode(payload)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}
