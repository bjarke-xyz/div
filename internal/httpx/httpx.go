// Package httpx holds the HTTP plumbing every site in this binary shares:
// routing by host, the job-key guard, request logging and panic recovery.
package httpx

import (
	"crypto/subtle"
	"fmt"
	"log/slog"
	"net/http"
	"runtime/debug"
	"strings"
	"time"
)

// ByHost routes on the first label of the Host header: stonks.bjarke.xyz and
// stonks.localhost:3000 both reach sites["stonks"]. Any other host gets
// fallback, so div keeps answering on div.bjarke.xyz, localhost and the
// container's own address.
func ByHost(sites map[string]http.Handler, fallback http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		label, _, _ := strings.Cut(r.Host, ".")
		if h, ok := sites[label]; ok {
			h.ServeHTTP(w, r)
			return
		}
		fallback.ServeHTTP(w, r)
	})
}

// RequireKey guards the job endpoints, which cost upstream traffic. An unset
// key refuses everything: compared as-is it would match a request that simply
// sends no Authorization header.
func RequireKey(key string, next http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if key == "" || subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte(key)) != 1 {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		next(w, r)
	})
}

// Log writes one line per request, and recovers a panicking handler into a
// 500 rather than letting it take every site down with it.
func Log(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		defer func() {
			if p := recover(); p != nil {
				// net/http suppresses ErrAbortHandler itself; it is a deliberate abort.
				if p == http.ErrAbortHandler {
					panic(p)
				}
				// The stack is its own attribute so it stays one Loki event.
				slog.Error("panic serving request", "host", r.Host, "path", r.URL.Path,
					"panic", fmt.Sprint(p), "stack", string(debug.Stack()))
				rec.WriteHeader(http.StatusInternalServerError)
			}

			path := r.URL.Path
			if r.URL.RawQuery != "" {
				path += "?" + r.URL.RawQuery
			}
			// duration_ms is a float, not a time.Duration: the JSON and text
			// handlers encode a Duration differently, which would make the
			// field's type depend on LOG_FORMAT.
			slog.Info("request",
				"host", r.Host,
				"method", r.Method,
				"path", path,
				"status", rec.status,
				"duration_ms", float64(time.Since(start).Microseconds())/1000,
				"ip", clientIP(r),
			)
		}()
		next.ServeHTTP(rec, r)
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(status int) {
	r.status = status
	r.ResponseWriter.WriteHeader(status)
}

// clientIP is only for the log line. Behind Cloudflare, RemoteAddr is the
// proxy; only Cloudflare may name the client.
func clientIP(r *http.Request) string {
	if ip := r.Header.Get("X-Real-IP"); ip != "" {
		return ip
	}
	return r.Header.Get("CF-Connecting-IP")
}
