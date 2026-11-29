package fuelprices

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestJobRequiresKey(t *testing.T) {
	handler := New(nil, nil, "secret").Handler()

	tests := []struct {
		name       string
		authHeader string
		wantStatus int
	}{
		{"no header", "", http.StatusUnauthorized},
		{"wrong key", "nope", http.StatusUnauthorized},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/api/job", nil)
			if tt.authHeader != "" {
				req.Header.Set("Authorization", tt.authHeader)
			}
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, req)

			if w.Code != tt.wantStatus {
				t.Errorf("status = %d, want %d", w.Code, tt.wantStatus)
			}
		})
	}
}

// An unset JOB_KEY must not turn the job endpoint into an open door.
func TestJobRejectsEmptyKey(t *testing.T) {
	handler := New(nil, nil, "").Handler()

	req := httptest.NewRequest(http.MethodPost, "/api/job", nil)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	if w.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want %d", w.Code, http.StatusUnauthorized)
	}
}
