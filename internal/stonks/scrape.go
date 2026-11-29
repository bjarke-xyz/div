package stonks

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/shopspring/decimal"
)

type scrapeResult struct {
	Price     decimal.Decimal
	Currency  string
	Timestamp time.Time
}

// scrapers maps a stonks_scraping_sources id to the function that reads a
// price from that source's scrape_url.
var scrapers = map[string]func(ctx context.Context, url string) (scrapeResult, error){
	"BORSFRA": scrapeBorseFrankfurt,
	"YAHOO":   scrapeYahoo,
}

var httpClient = &http.Client{Timeout: 15 * time.Second}

// scrape fetches a price for every source that is due. One broken symbol is
// logged and skipped, so it cannot starve the others.
func (s *Site) scrape(ctx context.Context) error {
	sources, err := s.store.dueSources(ctx)
	if err != nil {
		return fmt.Errorf("error getting sources not scraped recently: %w", err)
	}
	slog.Info("scraping symbols", "count", len(sources))
	for _, src := range sources {
		if err := s.scrapeOne(ctx, src); err != nil {
			slog.Error("scraping symbol failed", "symbol", src.Symbol, "source", src.SourceID, "error", err)
		}
	}
	return nil
}

func (s *Site) scrapeOne(ctx context.Context, src dueSource) error {
	scraper, ok := scrapers[src.SourceID]
	if !ok {
		return fmt.Errorf("no scraper for source %q", src.SourceID)
	}
	res, err := scraper(ctx, src.ScrapeURL)
	if err != nil {
		return err
	}
	if !res.Price.IsPositive() || res.Currency == "" || res.Timestamp.IsZero() {
		return fmt.Errorf("incomplete scrape result: %+v", res)
	}
	if err := s.store.insertPrice(ctx, src.SymbolID, res.Price, res.Currency, res.Timestamp); err != nil {
		return fmt.Errorf("error inserting price: %w", err)
	}
	// Bookkeeping only: a failure means the symbol is scraped again sooner.
	if err := s.store.markScraped(ctx, src.SymbolID, src.SourceID, time.Now().UTC()); err != nil {
		slog.Warn("updating last scraped timestamp failed", "symbol", src.Symbol, "error", err)
	}
	s.cache.DeleteByPrefix(ctx, quoteCachePrefix+src.Symbol+":")
	return nil
}

// get fetches url and returns the body of a 200 response.
func get(ctx context.Context, url string, header http.Header) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	for k, v := range header {
		req.Header[k] = v
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET %v: status %v: %.300s", url, resp.StatusCode, body)
	}
	return body, nil
}

func scrapeBorseFrankfurt(ctx context.Context, url string) (scrapeResult, error) {
	body, err := get(ctx, url, nil)
	if err != nil {
		return scrapeResult{}, err
	}
	var parsed struct {
		LastPrice          decimal.Decimal `json:"lastPrice"`
		TimestampLastPrice time.Time       `json:"timestampLastPrice"`
		Currency           struct {
			OriginalValue string `json:"originalValue"`
		} `json:"currency"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return scrapeResult{}, fmt.Errorf("error parsing response body (%.300s): %w", body, err)
	}
	return scrapeResult{
		Price:     parsed.LastPrice,
		Currency:  parsed.Currency.OriginalValue,
		Timestamp: parsed.TimestampLastPrice,
	}, nil
}

// scrapeYahoo reads Yahoo Finance's chart endpoint, whose meta block carries
// the latest price, e.g.
// https://query2.finance.yahoo.com/v8/finance/chart/SPVIGAKL.CO?range=1d&interval=1d
// It needs no cookie or crumb, only a browser-like User-Agent (without one
// Yahoo answers 429).
func scrapeYahoo(ctx context.Context, url string) (scrapeResult, error) {
	body, err := get(ctx, url, http.Header{"User-Agent": {"Mozilla/5.0"}})
	if err != nil {
		return scrapeResult{}, err
	}
	var parsed struct {
		Chart struct {
			Result []struct {
				Meta struct {
					RegularMarketPrice decimal.Decimal `json:"regularMarketPrice"`
					Currency           string          `json:"currency"`
					RegularMarketTime  int64           `json:"regularMarketTime"`
					Timezone           string          `json:"timezone"`
					GmtOffset          int             `json:"gmtoffset"`
				} `json:"meta"`
			} `json:"result"`
		} `json:"chart"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return scrapeResult{}, fmt.Errorf("error parsing response body (%.300s): %w", body, err)
	}
	if len(parsed.Chart.Result) == 0 {
		return scrapeResult{}, fmt.Errorf("no chart result for %v: %.300s", url, body)
	}
	m := parsed.Chart.Result[0].Meta
	return scrapeResult{
		Price:     m.RegularMarketPrice,
		Currency:  m.Currency,
		Timestamp: time.Unix(m.RegularMarketTime, 0).In(time.FixedZone(m.Timezone, m.GmtOffset)),
	}, nil
}
