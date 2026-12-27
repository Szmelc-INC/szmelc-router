package server

// Forever mode + a permanent upstream failure: the client gets a status SDKs
// do not retry and the upstream message, at once, on both endpoints.

import (
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Szmelc-INC/szmelc-router/internal/config"
)

func newPermanentServer(t *testing.T, status int, body string) string {
	t.Helper()
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		io.WriteString(w, body)
	}))
	t.Cleanup(up.Close)
	cfg := &config.Config{
		Providers: []config.Provider{{Name: "zai", Impl: "openailike", BaseURL: up.URL, Kind: "keyless"}},
		Routes:    map[string][]string{"auto": {"zai/glm-x"}},
		Policies:  config.PolicyConfig{CooldownShortSec: 30, CooldownLongSec: 30, MaxChainAttempts: 4},
		Ledger:    config.LedgerConfig{File: filepath.Join(t.TempDir(), "ledger.jsonl"), Content: "none"},
		Logging:   config.LoggingConfig{Level: "error"},
	}
	s, err := New(cfg, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.Handler())
	t.Cleanup(func() { ts.Close(); _ = s.rt.Close() })
	return ts.URL
}

func TestForeverPermanentErrorReachesClient(t *testing.T) {
	for _, tc := range []struct {
		name, body, want, typ string
		up, status            int
	}{
		{"unknown model", `{"error":{"code":"1211","message":"Unknown Model, please check the model code."}}`, "Unknown Model", "invalid_request_error", 400, 400},
		{"no balance", `{"error":{"code":"1113","message":"Insufficient balance or no resource package. Please recharge."}}`, "Insufficient balance", "billing_error", 429, 402},
	} {
		t.Run(tc.name, func(t *testing.T) {
			url := newPermanentServer(t, tc.up, tc.body)
			for i, ep := range []struct{ path, body string }{
				{"/v1/chat/completions", `{"model":"auto","messages":[{"role":"user","content":"hi"}]}`},
				{"/v1/messages", `{"model":"auto","max_tokens":16,"messages":[{"role":"user","content":"hi"}]}`},
				{"/v1/chat/completions", `{"model":"auto","messages":[{"role":"user","content":"again"}]}`}, // entry now cooling down
			} {
				req, _ := http.NewRequest(http.MethodPost, url+ep.path, strings.NewReader(ep.body))
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set("X-Freellm-Forever", "on")
				c := &http.Client{Timeout: 5 * time.Second}
				t0 := time.Now()
				resp, err := c.Do(req)
				if err != nil {
					t.Fatalf("call %d %s: %v", i, ep.path, err)
				}
				b, _ := io.ReadAll(resp.Body)
				resp.Body.Close()
				if resp.StatusCode != tc.status || !strings.Contains(string(b), tc.want) || !strings.Contains(string(b), tc.typ) {
					t.Fatalf("call %d %s: status %d body %s", i, ep.path, resp.StatusCode, b)
				}
				if d := time.Since(t0); d > 2*time.Second {
					t.Fatalf("call %d %s took %s", i, ep.path, d)
				}
			}
		})
	}
}
