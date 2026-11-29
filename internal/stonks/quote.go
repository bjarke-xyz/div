package stonks

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/shopspring/decimal"
)

// The exported types below are encoded as-is by ?format=xml, which LibreOffice
// Calc and Google Sheets read: their type and field names are the element
// names, so renaming one breaks those spreadsheets.

type Quote struct {
	Symbol           Symbol
	Price            Price
	HistoricalPrices []SimplePrice
}

type Symbol struct {
	Symbol string
	Name   string
}

type Price struct {
	Price                decimal.Decimal
	Currency             string
	Timestamp            time.Time
	OpeningPrice         decimal.Decimal
	PreviousClosingPrice decimal.Decimal
}

type SimplePrice struct {
	Price     decimal.Decimal
	Currency  string
	Timestamp time.Time
}

type SerializableQuote struct {
	Quote
	Price SerializablePrice
}

type SerializablePrice struct {
	Price
	PriceChangeAbsolute   decimal.Decimal
	PriceChangePercentage decimal.Decimal
}

func (q Quote) ToSerializableQuote() SerializableQuote {
	return SerializableQuote{Quote: q, Price: q.Price.ToSerializablePrice()}
}

func (p Price) ToSerializablePrice() SerializablePrice {
	return SerializablePrice{
		Price:                 p,
		PriceChangeAbsolute:   p.PriceChangeAbsolute(),
		PriceChangePercentage: p.PriceChangePercentage(),
	}
}

// PriceChangeAbsolute is the change since the previous close, or zero when
// there is no previous close to compare against.
func (p Price) PriceChangeAbsolute() decimal.Decimal {
	if p.PreviousClosingPrice.IsZero() {
		return decimal.Zero
	}
	return p.Price.Sub(p.PreviousClosingPrice)
}

func (p Price) PriceChangePercentage() decimal.Decimal {
	if !p.PreviousClosingPrice.IsPositive() {
		return decimal.Zero
	}
	return p.Price.Sub(p.PreviousClosingPrice).Mul(decimal.NewFromInt(100)).Div(p.PreviousClosingPrice)
}

const quoteCachePrefix = "stonks:quote:"

func (s *Site) getQuote(ctx context.Context, ticker string, from, to time.Time) (Quote, error) {
	ticker = strings.ToUpper(ticker)
	key := fmt.Sprintf("%s%s:%d:%d", quoteCachePrefix, ticker, from.Unix(), to.Unix())
	var q Quote
	if ok, _ := s.cache.GetObj(ctx, key, &q); ok {
		return q, nil
	}

	sym, err := s.store.symbolByTicker(ctx, ticker)
	if err != nil {
		return Quote{}, fmt.Errorf("error getting symbol: %w", err)
	}
	pq, err := s.store.quote(ctx, sym.ID)
	if err != nil {
		return Quote{}, fmt.Errorf("error getting price for symbol %v: %w", sym.Symbol, err)
	}
	history, err := s.store.historicalPrices(ctx, sym.ID, from, to)
	if err != nil {
		return Quote{}, fmt.Errorf("error getting historical prices for symbol %v: %w", sym.Symbol, err)
	}

	q = Quote{
		Symbol: Symbol{Symbol: sym.Symbol, Name: sym.Name.String},
		Price: Price{
			Price:                pq.LatestPrice,
			Currency:             pq.Currency,
			Timestamp:            pq.Timestamp,
			OpeningPrice:         pq.OpeningPrice,
			PreviousClosingPrice: pq.PreviousClosingPrice,
		},
		HistoricalPrices: history,
	}
	s.cache.SetObj(ctx, key, q, 30*time.Minute)
	return q, nil
}

// rates are fixed, not live: good enough for the EUR/DKK peg, which is all
// anyone asks for.
var rates = map[string]map[string]decimal.Decimal{
	"EUR": {"DKK": decimal.NewFromFloat(7.46)},
	"DKK": {"EUR": decimal.NewFromFloat(0.134)},
}

func convert(amount decimal.Decimal, from, to string) (decimal.Decimal, error) {
	from, to = strings.ToUpper(from), strings.ToUpper(to)
	if from == to {
		return amount, nil
	}
	rate, ok := rates[from][to]
	if !ok {
		return decimal.Zero, fmt.Errorf("exchange rate not found for %s to %s", from, to)
	}
	return amount.Mul(rate), nil
}

// convertQuote returns q with every price in currency to.
func convertQuote(q Quote, to string) (Quote, error) {
	var err error
	conv := func(d decimal.Decimal, from string) decimal.Decimal {
		if err != nil {
			return d
		}
		var out decimal.Decimal
		out, err = convert(d, from, to)
		return out
	}
	from := q.Price.Currency
	q.Price.Price = conv(q.Price.Price, from)
	q.Price.OpeningPrice = conv(q.Price.OpeningPrice, from)
	q.Price.PreviousClosingPrice = conv(q.Price.PreviousClosingPrice, from)
	q.Price.Currency = to
	history := make([]SimplePrice, len(q.HistoricalPrices))
	for i, p := range q.HistoricalPrices {
		history[i] = SimplePrice{Price: conv(p.Price, p.Currency), Currency: to, Timestamp: p.Timestamp}
	}
	q.HistoricalPrices = history
	if err != nil {
		return Quote{}, fmt.Errorf("error converting currency: %w", err)
	}
	return q, nil
}
