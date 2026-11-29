package stonks

import (
	"database/sql"
	"encoding/xml"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/bjarke-xyz/div/internal/cache"
	"github.com/shopspring/decimal"
	_ "modernc.org/sqlite"
)

// newTestSite serves a site over a fresh database built from the real schema,
// holding one symbol with two prices from an hour ago and now.
func newTestSite(t *testing.T, jobKey string) (http.Handler, time.Time) {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+t.TempDir()+"/test.db?_time_format=sqlite")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	schema, err := os.ReadFile("../../schema.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(string(schema)); err != nil {
		t.Fatal(err)
	}

	now := time.Now().UTC().Truncate(time.Second)
	if _, err := db.Exec(`INSERT INTO stonks_symbols (id, symbol, name) VALUES (1, 'AAPL', 'Apple Inc.')`); err != nil {
		t.Fatal(err)
	}
	s := New(db, cache.New(db), jobKey)
	for _, p := range []struct {
		price float64
		at    time.Time
	}{{210, now.Add(-time.Hour)}, {212.5, now}} {
		if err := s.store.insertPrice(t.Context(), 1, decimal.NewFromFloat(p.price), "EUR", p.at); err != nil {
			t.Fatal(err)
		}
	}
	return s.Handler(), now
}

func fetch(t *testing.T, h http.Handler, target string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
	return rec
}

// The XML is read by spreadsheets, so its shape is a contract: no XML
// declaration, this content type, and the element names of the Go types.
func TestQuoteXML(t *testing.T) {
	h, now := newTestSite(t, "")
	rec := fetch(t, h, "/quote/aapl?format=xml")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body)
	}
	if got, want := rec.Header().Get("Content-Type"), "application/xml; charset=utf-8"; got != want {
		t.Errorf("Content-Type = %q, want %q", got, want)
	}
	body := rec.Body.String()
	for _, want := range []string{
		"<SerializableQuote><Symbol><Symbol>AAPL</Symbol><Name>Apple Inc.</Name></Symbol>",
		"<Price><Price>212.5</Price><Currency>EUR</Currency><Timestamp>" + now.Format(time.RFC3339) + "</Timestamp>",
		"<HistoricalPrices><Price>210</Price>",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("body lacks %s\n%s", want, body)
		}
	}
	var q SerializableQuote
	if err := xml.Unmarshal(rec.Body.Bytes(), &q); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
}

func TestQuoteFormats(t *testing.T) {
	h, _ := newTestSite(t, "")
	for _, target := range []string{"/quote/AAPL", "/quote/AAPL?format=table", "/quote/AAPL?currency=DKK&duration=48h"} {
		rec := fetch(t, h, target)
		if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "text/html; charset=utf-8" {
			t.Errorf("%s: %d %s", target, rec.Code, rec.Header().Get("Content-Type"))
		}
		if !strings.Contains(rec.Body.String(), "AAPL") {
			t.Errorf("%s: response does not mention the symbol", target)
		}
	}
	if rec := fetch(t, h, "/quote/AAPL?currency=DKK"); !strings.Contains(rec.Body.String(), "DKK") {
		t.Errorf("currency=DKK did not convert")
	}
	if rec := fetch(t, h, "/quote/NOPE"); rec.Code != http.StatusInternalServerError {
		t.Errorf("unknown symbol: status %d, want 500", rec.Code)
	}
}

// A bare "GET /" pattern would render the index for every unmatched path.
func TestIndexIsNotACatchAll(t *testing.T) {
	h, _ := newTestSite(t, "")
	if rec := fetch(t, h, "/"); rec.Code != http.StatusOK {
		t.Errorf("GET / = %d", rec.Code)
	}
	if rec := fetch(t, h, "/no-such-page"); rec.Code != http.StatusNotFound {
		t.Errorf("GET /no-such-page = %d, want 404", rec.Code)
	}
}

func TestQuoteTrailingSlashRedirects(t *testing.T) {
	h, _ := newTestSite(t, "")
	rec := fetch(t, h, "/quote/AAPL/?format=xml")
	if rec.Code != http.StatusMovedPermanently || rec.Header().Get("Location") != "/quote/AAPL?format=xml" {
		t.Errorf("got %d to %q", rec.Code, rec.Header().Get("Location"))
	}
}

func TestStaticCacheHeaders(t *testing.T) {
	h, _ := newTestSite(t, "")
	rec := fetch(t, h, "/static/css/style.css")
	if rec.Code != http.StatusOK || rec.Header().Get("Cache-Control") != "public, max-age=31536000, immutable" {
		t.Errorf("style.css: %d, Cache-Control %q", rec.Code, rec.Header().Get("Cache-Control"))
	}
	rec = fetch(t, h, "/favicon.ico")
	if rec.Code != http.StatusOK || rec.Header().Get("Cache-Control") != "" {
		t.Errorf("favicon: %d, Cache-Control %q", rec.Code, rec.Header().Get("Cache-Control"))
	}
}

func TestJobRefusesWithoutKey(t *testing.T) {
	for _, c := range []struct{ configured, sent string }{{"", ""}, {"", "x"}, {"secret", ""}, {"secret", "guess"}} {
		h, _ := newTestSite(t, c.configured)
		req := httptest.NewRequest(http.MethodPost, "/api/job", nil)
		if c.sent != "" {
			req.Header.Set("Authorization", c.sent)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("key %q, sent %q: status %d, want 401", c.configured, c.sent, rec.Code)
		}
	}
}

func TestConvertQuote(t *testing.T) {
	q := Quote{
		Price:            Price{Price: decimal.NewFromInt(10), Currency: "EUR"},
		HistoricalPrices: []SimplePrice{{Price: decimal.NewFromInt(1), Currency: "EUR"}},
	}
	got, err := convertQuote(q, "dkk")
	if err != nil {
		t.Fatal(err)
	}
	if !got.Price.Price.Equal(decimal.NewFromFloat(74.6)) || !got.HistoricalPrices[0].Price.Equal(decimal.NewFromFloat(7.46)) {
		t.Errorf("got %v and %v", got.Price.Price, got.HistoricalPrices[0].Price)
	}
	if !q.HistoricalPrices[0].Price.Equal(decimal.NewFromInt(1)) {
		t.Error("convertQuote modified its input")
	}
	if _, err := convertQuote(q, "USD"); err == nil {
		t.Error("expected an error for an unknown rate")
	}
}
