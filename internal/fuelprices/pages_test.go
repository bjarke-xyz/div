package fuelprices

import (
	"maps"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/bjarke-xyz/div/internal/fuelprices/fuel"
)

// Templates fail at execution, not parse, time — including a t call for a key
// the catalog lacks. Render every page in every language to catch both.
func TestPagesRender(t *testing.T) {
	day := time.Date(2026, 7, 8, 0, 0, 0, 0, time.UTC)
	price := fuel.Price{Date: day, Price: 15.09, PrevPrices: []fuel.PreviousPrice{{DetectionTimestamp: day, Price: 14.89}}}
	trend := newChart([]fuel.Price{price, price})

	for _, l := range langs {
		p := newPage(httptest.NewRequest("GET", l.Prefix+"/?type=diesel", nil), l, nil)
		data := map[string]any{
			"index": struct {
				Day, PrevDay, NextDay, TrendFrom time.Time
				IsToday                          bool
				Rows                             []fuelRow
			}{day, day, day, day, false, []fuelRow{
				{Type: fuel.Unleaded95, Today: &price, Change: newChange(14.89, 15.09), Trend: trend},
				{Type: fuel.Octane100, Today: &price, Change: newChange(15.09, 15.09)},
				{Type: fuel.Diesel},
			}},
			"historical": struct {
				From, To time.Time
				Chart    *chart
			}{day, day, trend},
		}
		for name, d := range data {
			p.Data = d
			var b strings.Builder
			if err := pages[l.Code][name].Execute(&b, p); err != nil {
				t.Errorf("%s %s: %v", l.Code, name, err)
				continue
			}
			if want := l.Price(15.09); !strings.Contains(b.String(), want) {
				t.Errorf("%s %s: price %q missing from output", l.Code, name, want)
			}
		}
	}
}

func TestCatalogsHaveIdenticalKeys(t *testing.T) {
	want := slices.Sorted(maps.Keys(langs[0].msgs))
	for _, l := range langs[1:] {
		if got := slices.Sorted(maps.Keys(l.msgs)); !slices.Equal(got, want) {
			t.Errorf("catalog %q keys = %v, want %v", l.Code, got, want)
		}
	}
}

func TestLangFormatting(t *testing.T) {
	day := time.Date(2026, 11, 27, 0, 0, 0, 0, time.UTC)
	tests := []struct{ code, price, day string }{
		{"da", "15,59", "fredag 27. november 2026"},
		{"en", "15.59", "Friday 27 November 2026"},
	}
	for i, tt := range tests {
		if got := langs[i].Price(15.59); got != tt.price {
			t.Errorf("%s Price = %q, want %q", tt.code, got, tt.price)
		}
		if got := langs[i].Day(day); got != tt.day {
			t.Errorf("%s Day = %q, want %q", tt.code, got, tt.day)
		}
	}
}

// In switches language and keeps the page and its query.
func TestPageIn(t *testing.T) {
	da, en := langs[0], langs[1]
	tests := []struct {
		from lang
		url  string
		to   lang
		want string
	}{
		{da, "/", en, "/en/"},
		{da, "/historical?type=diesel", en, "/en/historical?type=diesel"},
		{en, "/en/", da, "/"},
		{en, "/en/historical", da, "/historical"},
	}
	for _, tt := range tests {
		p := newPage(httptest.NewRequest("GET", tt.url, nil), tt.from, nil)
		if got := p.In(tt.to); got != tt.want {
			t.Errorf("%s In(%s) = %q, want %q", tt.url, tt.to.Code, got, tt.want)
		}
	}
}

func TestNewChange(t *testing.T) {
	tests := []struct {
		before, after float64
		want          change
	}{
		{15.39, 15.59, change{"up", 0.2}},
		{15.59, 15.39, change{"down", 0.2}},
		{15.59, 15.59, change{"same", 0}},
	}
	for _, tt := range tests {
		if got := *newChange(tt.before, tt.after); got != tt.want {
			t.Errorf("newChange(%v, %v) = %+v, want %+v", tt.before, tt.after, got, tt.want)
		}
	}
}
