package fuel

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"time"
)

const okURL = "https://www.ok.dk/privat/paa-tanken/find-tank/gettankstationer"

type okProduct struct {
	Navn string  `json:"navn"`
	Pris float64 `json:"pris"`
}

type okStation struct {
	ID        int         `json:"id"`
	Produkter []okProduct `json:"produkter"`
}

type okStationsResponse struct {
	Tankstationer []okStation `json:"tankstationer"`
}

// Fetcher records today's price for each fuel type, taken from OK.dk's list of
// stations. OK publishes no history, so a day the job does not run is lost.
type Fetcher struct {
	store  *Store
	client *http.Client
}

func NewFetcher(store *Store) *Fetcher {
	return &Fetcher{store: store, client: &http.Client{Timeout: 30 * time.Second}}
}

// Fetch updates every fuel type. A failure for one type is logged and does not
// stop the others; the returned error joins them all.
func (f *Fetcher) Fetch(ctx context.Context) error {
	resp, err := f.fetchStations(ctx)
	if err != nil {
		slog.Error("ok failed", "error", err)
		return err
	}
	prices := stationPrices(resp)
	today := Day(time.Now())
	var errs []error
	for _, fuelType := range AllTypes {
		price, ok := prices[fuelType]
		if !ok {
			err = errors.New("no price")
		} else {
			err = f.record(ctx, Price{FuelType: fuelType, Date: today, Price: price})
		}
		if err != nil {
			slog.Error("ok failed", "fuelType", fuelType, "error", err)
			errs = append(errs, fmt.Errorf("%v: %w", fuelType, err))
		}
	}
	return errors.Join(errs...)
}

func (f *Fetcher) fetchStations(ctx context.Context) (*okStationsResponse, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, okURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := f.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode > 299 {
		return nil, fmt.Errorf("OK returned %d", resp.StatusCode)
	}

	var stations okStationsResponse
	if err := json.NewDecoder(resp.Body).Decode(&stations); err != nil {
		return nil, err
	}
	return &stations, nil
}

// stationPrices returns, per fuel type, the price most stations charge. OK
// prices nearly every station identically; a handful of outliers (a motorway
// station, say) are expected. Only a weak majority is logged, since that means
// the chosen price may not be OK's price, e.g. if it moves to regional pricing.
func stationPrices(resp *okStationsResponse) map[Type]float64 {
	const minAgreement = 0.9

	counts := map[Type]map[float64]int{}
	for _, s := range resp.Tankstationer {
		for _, p := range s.Produkter {
			t, ok := typeFromOKName(p.Navn)
			if !ok {
				continue
			}
			if counts[t] == nil {
				counts[t] = map[float64]int{}
			}
			counts[t][p.Pris]++
		}
	}

	prices := make(map[Type]float64, len(counts))
	for t, byPrice := range counts {
		best, bestCount, total := 0.0, 0, 0
		for price, n := range byPrice {
			total += n
			if n > bestCount || (n == bestCount && price < best) {
				best, bestCount = price, n
			}
		}
		if float64(bestCount) < minAgreement*float64(total) {
			slog.Warn("ok stations disagree on price", "fuelType", t, "prices", byPrice, "chosen", best)
		}
		prices[t] = best
	}
	return prices
}

// record writes a day's price. If the day already has a different price, the
// old one is kept in PrevPrices.
func (f *Fetcher) record(ctx context.Context, price Price) error {
	current, err := f.store.PricesBetween(ctx, price.FuelType, price.Date, price.Date)
	if err != nil {
		return err
	}
	if len(current) > 0 {
		if current[0].Price == price.Price {
			return nil
		}
		price.PrevPrices = append(slices.Clip(current[0].PrevPrices), PreviousPrice{
			DetectionTimestamp: time.Now().UTC(),
			Price:              current[0].Price,
		})
	}
	slog.Info("OK data job", "fuelType", price.FuelType, "price", price.Price)
	return f.store.UpsertPrices(ctx, []Price{price})
}
