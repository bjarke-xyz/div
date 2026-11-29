package httpx

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestByHost(t *testing.T) {
	named := func(name string) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(name)) })
	}
	h := ByHost(map[string]http.Handler{"stonks": named("stonks")}, named("div"))

	for host, want := range map[string]string{
		"stonks.bjarke.xyz":     "stonks",
		"stonks.localhost:3000": "stonks",
		"div.bjarke.xyz":        "div",
		"localhost:3000":        "div",
		"notstonks.bjarke.xyz":  "div",
		"bjarke.xyz":            "div",
	} {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Host = host
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if got := rec.Body.String(); got != want {
			t.Errorf("%s: served by %s, want %s", host, got, want)
		}
	}
}

func TestLogRecoversPanic(t *testing.T) {
	h := Log(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("boom") }))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want 500", rec.Code)
	}
}
