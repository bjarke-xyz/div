-- Replayed on every boot, so every statement must be idempotent. A change that
-- needs more than CREATE ... IF NOT EXISTS (a data fix, a new column) is the
-- point to bring in a migration tool, not to bend this file.
--
-- Tables belong to one site each and carry its name as a prefix; the cache is
-- shared by all of them.

-- Disposable: every row is a copy of something an upstream site hands out
-- again. The backup drops it (sqlite-backer-upper's post_sql), and losing it
-- costs one round of re-fetching.
CREATE TABLE IF NOT EXISTS cache(
    k TEXT PRIMARY KEY,
    v TEXT NOT NULL,
    expires_at INTEGER NOT NULL
);

CREATE INDEX IF NOT EXISTS cache_expires_at_index ON cache(expires_at);

-- fuelprices. Not disposable: OK.dk publishes no history, so this table is the
-- only record of past prices.
CREATE TABLE IF NOT EXISTS fuelprices(
    fueltype INTEGER NOT NULL,
    date DATETIME NOT NULL,
    price REAL NOT NULL,
    prevPrices JSON NOT NULL,
    PRIMARY KEY(fueltype, date)
);

CREATE INDEX IF NOT EXISTS fuelprices_date_index ON fuelprices(date);
CREATE INDEX IF NOT EXISTS fuelprices_fueltype_index ON fuelprices(fueltype);

-- stonks. Symbols and their sources are entered by hand; prices are scraped.
CREATE TABLE IF NOT EXISTS stonks_symbols(
    id INTEGER PRIMARY KEY,
    symbol TEXT UNIQUE NOT NULL,  -- ticker, e.g. EUNL
    name TEXT,
    isin TEXT NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS stonks_scraping_sources(
    id TEXT PRIMARY KEY,  -- BORSFRA, YAHOO: picks the scraper
    name TEXT NOT NULL,
    base_url TEXT NOT NULL,
    additional_info TEXT
);

CREATE TABLE IF NOT EXISTS stonks_symbol_sources(
    id INTEGER PRIMARY KEY,
    symbol_id INTEGER NOT NULL REFERENCES stonks_symbols(id) ON DELETE CASCADE,
    source_id TEXT NOT NULL REFERENCES stonks_scraping_sources(id) ON DELETE CASCADE,
    scrape_url TEXT NOT NULL,  -- the full URL the scraper fetches
    active BOOLEAN DEFAULT TRUE,
    last_scraped DATETIME
);

CREATE TABLE IF NOT EXISTS stonks_prices(
    id INTEGER PRIMARY KEY,
    symbol_id INTEGER NOT NULL REFERENCES stonks_symbols(id) ON DELETE CASCADE,
    price NUMERIC NOT NULL,
    currency TEXT NOT NULL,
    timestamp DATETIME NOT NULL,
    UNIQUE(symbol_id, currency, timestamp)
);

CREATE INDEX IF NOT EXISTS stonks_prices_timestamp_index ON stonks_prices(timestamp);
