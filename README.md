# div

Four sites in one Go binary, told apart by the request's host:

- **div.bjarke.xyz** (and any unknown host) — a handful of small pages: dates,
  timetracker, va (weather), food-days, hash-data, map. React, built by vite and
  embedded.
- **stonks.bjarke.xyz** — stock and fund prices scraped from Yahoo and Börse
  Frankfurt, read mostly by spreadsheets (`=IMPORTHTML`, `?format=xml`).
- **fuelprices.bjarke.xyz** — OK.dk fuel prices, in Danish at `/` and English
  under `/en/`, with an API for an iOS shortcut.
- **time.bjarke.xyz** — a big clock with today's sunrise and sunset. The zone
  is the path (`/Europe/London`); `/` is the browser's own zone.

Routing is on the host's first label (`httpx.ByHost`), so locally
`stonks.localhost:3000`, `fuelprices.localhost:3000` and `time.localhost:3000`
reach the others.

## Layout

    main.go              wiring: config, SQLite, sites, HTTP server
    schema.sql           every table, replayed on every boot
    internal/httpx       host routing, job-key guard, request log, recovery
    internal/cache       TTL key/value store over SQLite, shared by all sites
    internal/server      div: routes, handlers, SPA static handler
    internal/va          div: weather sources and parsers
    internal/fooddays    div: Wikipedia food-day scraper
    internal/stonks      stonks: scrapers, quotes, pages
    internal/fuelprices  fuelprices: pages and API; fuel/ is the domain
    internal/clock       time: one page; sun times from zone.tab's coordinates
    frontend/            div's React pages, built by vite into dist/

## The database

One SQLite file. Each site's tables carry its name as a prefix (`stonks_*`,
`fuelprices`); `cache` is shared, with keys prefixed per site.

The `cache` table is disposable — every row can be re-fetched — but the rest is
not: OK.dk publishes no price history, so `fuelprices` is the only record of
it. The file is backed up nightly by `sqlite-backer-upper`, whose `post_sql`
empties `cache` in the snapshot so backups carry only the real data.

| Key | TTL | Contents |
|---|---|---|
| `HTML:<url>` / `JSON:<url>` | 1h | raw payload from TV2, DMI, met.no, OWM |
| `SVG:<id>` | 30d | DMI weather symbol |
| `food-days:wikipedia` | 7d | parsed food days |
| `stonks:quote:<ticker>:<from>:<to>` | 30m | a rendered quote; dropped when the ticker is scraped |

`schema.sql` is plain `CREATE ... IF NOT EXISTS`. The first change it cannot
express is the time to bring in a migration tool.

## Running it

`dist/` is embedded via `go:embed`, so the frontend has to be built before the
binary will compile:

    make build      # npm ci && npm run build && go build
    make dev        # go run, loading .env
    make test       # go test ./...

For frontend work, `npm run dev` runs vite with HMR and `npm run dev-api` runs
the Go API alongside it.

### Environment

| Var | Default | Notes |
|---|---|---|
| `PORT` | `3000` | |
| `DB_PATH` | `./div.db` | `/data/div.db` in the container |
| `OWM_API_KEY` | — | without it the `owm` source and `/api/va/sun` are empty |
| `JOB_KEY` | — | div's `POST /api/va/cache-refresh`; unset rejects every request |
| `STONKS_JOB_KEY` | — | stonks' `POST /api/job` |
| `FUELPRICES_JOB_KEY` | — | fuelprices' `POST /api/job` |

## API (div)

- `POST /api/dates/naturaldate/parse` — `{naturalDate}` → `{input, output}`, where
  `output` is an ISO timestamp or `null` if the phrase did not parse.
- `GET /api/food-days/events[?today=true]` — food days. Dates carry the year 1970;
  only month and day mean anything.
- `GET /api/va/cities` — city names, in display order.
- `GET /api/va/weather?city=` — `{tv2, dmi, yr, owm}`, each a forecast array or
  `null` if that source failed.
- `GET /api/va/sun?city=` — sunrise/sunset for five days.
- `GET /api/va/proxy/dmi/symbol/{id}/icon.svg` — cached DMI symbol.
- `POST /api/va/cache-refresh` — warms every city × source. Needs `JOB_KEY`.

## API (stonks)

- `GET /quote/{symbol}[?duration=24h&currency=DKK&format=table|xml&chart=false]`
  — latest price, change since the previous close, and history. The XML's
  element names are the Go type names in `internal/stonks/quote.go`, and
  spreadsheets depend on them.
- `POST /api/job[?fireAndForget=true]` — scrape every symbol not scraped in the
  last 10 minutes. Needs `STONKS_JOB_KEY`.

Symbols and their sources are entered by hand, with `sqlite3`, into
`stonks_symbols` and `stonks_symbol_sources`.

## API (fuelprices)

- `GET /api/prices?now=<yyyy-mm-dd>&type=<unleaded95|octane100|diesel>&lang=<da|en>`
  — a spoken-word summary plus yesterday's, today's and tomorrow's prices.
- `POST /api/job` — record today's prices from OK.dk. Needs `FUELPRICES_JOB_KEY`.
  OK publishes no history, so it must run at least daily.

Dates are stored as UTC midnight, and a day means a calendar day in
Europe/Copenhagen. The iOS shortcut reads `.message` from `/api/prices`, so Siri
can answer; both failure paths answer 200 for its sake.

![iOS shortcut](docs/fuelprices-ios-shortcut.png)

## Scrapers

DMI, met.no and OWM are JSON APIs. Two sources are HTML scrapes and will break
when the sites are restyled — the parser tests are the early warning:

- **Wikipedia** (food days) is served as Parsoid HTML, where each country is a
  `<section>` and the US keeps its tables in nested subsections.
- **TV2 is currently broken.** As of July 2026 the page no longer has the
  `.location-table` markup `parseTV2` looks for, so the `tv2` source returns an
  empty list. It was already doing this before the Go rewrite; fixing it against
  the new `tc_weather__forecast__list__*` markup is its own job.
