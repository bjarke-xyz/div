package stonks

import (
	"context"
	"database/sql"
	"time"

	"github.com/shopspring/decimal"
)

// store owns the SQL. Timestamps are bound as time.Time, so the DSN must carry
// _time_format=sqlite: without it the driver writes time.Time.String(), which
// for a fixed zone renders as "... +0200 +0200" and parses back nowhere.
type store struct {
	db *sql.DB
}

type symbol struct {
	ID     int64
	Symbol string
	Name   sql.NullString
}

// dueSource is a symbol source that has not been scraped in the last 10 minutes.
type dueSource struct {
	SymbolID  int64
	Symbol    string
	SourceID  string
	ScrapeURL string
}

// priceQuote is the latest price, with today's opening price and the previous
// day's closing price. The changes are derived in Go, not in SQL.
type priceQuote struct {
	LatestPrice          decimal.Decimal
	Currency             string
	Timestamp            time.Time
	OpeningPrice         decimal.Decimal
	PreviousClosingPrice decimal.Decimal
}

func (s *store) symbolByTicker(ctx context.Context, ticker string) (symbol, error) {
	var sym symbol
	err := s.db.QueryRowContext(ctx,
		`SELECT id, symbol, name FROM stonks_symbols WHERE symbol = ?`, ticker,
	).Scan(&sym.ID, &sym.Symbol, &sym.Name)
	return sym, err
}

func (s *store) dueSources(ctx context.Context) ([]dueSource, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT ss.symbol_id, sym.symbol, ss.source_id, ss.scrape_url
		 FROM stonks_symbol_sources ss
		 JOIN stonks_symbols sym ON sym.id = ss.symbol_id
		 WHERE ss.active = TRUE
		   AND (ss.last_scraped IS NULL OR DATETIME(ss.last_scraped, '+10 minutes') <= DATETIME('now'))`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var sources []dueSource
	for rows.Next() {
		var d dueSource
		if err := rows.Scan(&d.SymbolID, &d.Symbol, &d.SourceID, &d.ScrapeURL); err != nil {
			return nil, err
		}
		sources = append(sources, d)
	}
	return sources, rows.Err()
}

func (s *store) markScraped(ctx context.Context, symbolID int64, sourceID string, at time.Time) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE stonks_symbol_sources SET last_scraped = ? WHERE symbol_id = ? AND source_id = ?`,
		at, symbolID, sourceID)
	return err
}

func (s *store) insertPrice(ctx context.Context, symbolID int64, price decimal.Decimal, currency string, timestamp time.Time) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO stonks_prices (symbol_id, price, currency, timestamp)
		 VALUES (?, ?, ?, ?)
		 ON CONFLICT (symbol_id, timestamp, currency) DO UPDATE
		 SET price = excluded.price`,
		symbolID, price, currency, timestamp)
	return err
}

func (s *store) quote(ctx context.Context, symbolID int64) (priceQuote, error) {
	var q priceQuote
	err := s.db.QueryRowContext(ctx,
		`WITH latest_price AS (
		     SELECT price, currency, timestamp
		     FROM stonks_prices
		     WHERE symbol_id = ?1
		     ORDER BY timestamp DESC
		     LIMIT 1
		 ),
		 opening_price AS (
		     SELECT price AS opening_price
		     FROM stonks_prices
		     WHERE symbol_id = ?1 AND DATE(timestamp) = DATE('now')
		     ORDER BY timestamp ASC
		     LIMIT 1
		 ),
		 previous_closing_price AS (
		     SELECT price AS closing_price
		     FROM stonks_prices
		     WHERE symbol_id = ?1 AND DATE(timestamp) = DATE('now', '-1 day')
		     ORDER BY timestamp DESC
		     LIMIT 1
		 )
		 SELECT lp.price, lp.currency, lp.timestamp,
		        COALESCE(op.opening_price, 0.0),
		        COALESCE(pc.closing_price, 0.0)
		 FROM latest_price lp
		 LEFT JOIN opening_price op ON 1=1
		 LEFT JOIN previous_closing_price pc ON 1=1`, symbolID,
	).Scan(&q.LatestPrice, &q.Currency, &q.Timestamp, &q.OpeningPrice, &q.PreviousClosingPrice)
	return q, err
}

func (s *store) historicalPrices(ctx context.Context, symbolID int64, from, to time.Time) ([]SimplePrice, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT price, currency, timestamp
		 FROM stonks_prices
		 WHERE symbol_id = ?
		   AND DATETIME(timestamp) BETWEEN DATETIME(?) AND DATETIME(?)
		 ORDER BY timestamp ASC`, symbolID, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var prices []SimplePrice
	for rows.Next() {
		var p SimplePrice
		if err := rows.Scan(&p.Price, &p.Currency, &p.Timestamp); err != nil {
			return nil, err
		}
		prices = append(prices, p)
	}
	return prices, rows.Err()
}
