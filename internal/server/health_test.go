package server

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Szmelc-INC/szmelc-router/internal/config"
)

// /v1/health probes every provider in parallel; their results used to be
// written to one map without a lock, which killed the server ("concurrent
// map writes") once several probes finished together. Run with -race.
func TestHealthProbesInParallelSafely(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":[]}`))
	}))
	defer up.Close()
	cfg := &config.Config{Routes: map[string][]string{"auto": {"p0/m"}}, Logging: config.LoggingConfig{Level: "error"}}
	for i := 0; i < 40; i++ {
		cfg.Providers = append(cfg.Providers, config.Provider{Name: fmt.Sprintf("p%d", i), Impl: "openailike",
			BaseURL: up.URL + "/v1", Kind: "keyless", AllowInsecureUpstream: true})
	}
	s, err := New(cfg, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 5; i++ {
		req := httptest.NewRequest(http.MethodGet, "/v1/health", nil)
		req.RemoteAddr = "127.0.0.1:5000"
		rr := httptest.NewRecorder()
		s.Handler().ServeHTTP(rr, req)
		if rr.Code != http.StatusOK {
			t.Fatalf("status %d: %s", rr.Code, rr.Body.String())
		}
	}
}
