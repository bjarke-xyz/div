// Package clock serves time.bjarke.xyz: a big clock for any timezone, with
// the day's sunrise and sunset. Everything moves in the browser; the server
// hands out one page carrying each timezone's coordinates.
package clock

import (
	"bytes"
	_ "embed"
	"fmt"
	"html/template"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"
)

//go:embed index.html
var page string

// zone.tab is tzdata's table of zones with the coordinates of the city each is
// named after. Sun times are computed for that city, so Europe/Copenhagen gets
// Copenhagen's sunrise, a minute or two off for the rest of Zealand.
//
//go:embed zone.tab
var zoneTab string

// Handler serves the page on every path: /Europe/London is the clock for
// that zone, read by the page's script. The page never changes, so it is
// rendered once. /api/now is the server's clock, which the page measures its
// own against.
func Handler() http.Handler {
	var buf bytes.Buffer
	template.Must(template.New("").Parse(page)).Execute(&buf, parseZoneTab(zoneTab))
	body := buf.Bytes()

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/now", func(w http.ResponseWriter, r *http.Request) {
		// A cached answer would be a stale time.
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "text/plain")
		fmt.Fprint(w, time.Now().UnixMilli())
	})
	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		// Zone names never contain a dot, so a dotted path is a file
		// (/favicon.ico, /.env) that does not exist.
		if path.Ext(r.URL.Path) != "" || strings.Contains(r.URL.Path, "/.") {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(body)
	})
	return mux
}

// parseZoneTab maps each zone to its [latitude, longitude] in degrees.
func parseZoneTab(tab string) map[string][2]float64 {
	zones := map[string][2]float64{}
	for line := range strings.Lines(tab) {
		fields := strings.Split(strings.TrimSpace(line), "\t")
		if strings.HasPrefix(line, "#") || len(fields) < 3 {
			continue
		}
		if lat, lon, ok := parseISO6709(fields[1]); ok {
			zones[fields[2]] = [2]float64{lat, lon}
		}
	}
	return zones
}

// parseISO6709 reads zone.tab's coordinates: ±DDMM±DDDMM or ±DDMMSS±DDDMMSS.
func parseISO6709(s string) (lat, lon float64, ok bool) {
	i := strings.IndexAny(s[1:], "+-") + 1
	if i == 0 {
		return 0, 0, false
	}
	lat, ok1 := parseDMS(s[:i], 2)
	lon, ok2 := parseDMS(s[i:], 3)
	return lat, lon, ok1 && ok2
}

func parseDMS(s string, degDigits int) (float64, bool) {
	digits := s[1:]
	if len(digits) != degDigits+2 && len(digits) != degDigits+4 {
		return 0, false
	}
	v := 0.0
	for i, div := 0, 1.0; i < len(digits); div *= 60 {
		n := degDigits
		if i > 0 {
			n = 2
		}
		x, err := strconv.Atoi(digits[i : i+n])
		if err != nil {
			return 0, false
		}
		v += float64(x) / div
		i += n
	}
	if s[0] == '-' {
		v = -v
	}
	return v, true
}
