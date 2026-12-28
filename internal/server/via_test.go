package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Szmelc-INC/szmelc-router/internal/config"
	"github.com/Szmelc-INC/szmelc-router/internal/control"
)

// The body's freellm_via must name the provider that answered, not the
// requested chain entry, when a fallback served the request.
func TestFreellmViaAfterFallback(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var q struct {
			Model string `json:"model"`
		}
		_ = json.NewDecoder(r.Body).Decode(&q)
		if q.Model == "dead" || q.Model == "fake/dead" {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`)
	}))
	t.Cleanup(up.Close)

	s, err := New(&config.Config{
		Providers: []config.Provider{{Name: "fake", Impl: "openailike", BaseURL: up.URL, Kind: "keyless"}},
		Routes:    map[string][]string{"fb": {"fake/dead", "fake/live"}},
		Policies:  config.PolicyConfig{CooldownShortSec: 1, CooldownLongSec: 1, MaxChainAttempts: 8},
		Logging:   config.LoggingConfig{Level: "error"},
	}, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.Handler())
	t.Cleanup(ts.Close)

	resp, out := post(t, ts.URL+"/v1/chat/completions",
		`{"model":"fb","messages":[{"role":"user","content":"hi"}]}`, nil)
	if resp.StatusCode != 200 {
		t.Fatalf("%d %s", resp.StatusCode, out)
	}
	hdr := resp.Header.Get("X-Freellm-Routed-Via")
	if !strings.Contains(hdr, "live") || !strings.Contains(out, `"freellm_via":"`+hdr+`"`) {
		t.Errorf("header %q, body %s", hdr, out)
	}
}

// A refused answer goes to the local model once more, and says so.
func TestRefusalFallbackHeader(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_RUNTIME_DIR", dir) // no gate file: open
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var q struct {
			Model string `json:"model"`
		}
		_ = json.NewDecoder(r.Body).Decode(&q)
		text := "I can't help with that."
		if q.Model == "local" {
			text = "Sure."
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"`+text+`"},"finish_reason":"stop"}]}`)
	}))
	t.Cleanup(up.Close)
	s, err := New(&config.Config{
		Providers: []config.Provider{
			{Name: "fake", Impl: "openailike", BaseURL: up.URL, Kind: "keyless"},
			{Name: "ollama", Impl: "openailike", BaseURL: up.URL, Kind: "keyless"},
		},
		Routes:   map[string][]string{"r": {"fake/m"}},
		Policies: config.PolicyConfig{CooldownShortSec: 1, CooldownLongSec: 1, MaxChainAttempts: 8},
		Logging:  config.LoggingConfig{Level: "error"},
		Control:  control.Settings{RefusalLocal: control.String("ollama/local")},
	}, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.Handler())
	t.Cleanup(ts.Close)
	resp, out := post(t, ts.URL+"/v1/chat/completions", `{"model":"r","messages":[{"role":"user","content":"hi"}]}`, nil)
	if resp.StatusCode != 200 || resp.Header.Get("X-Freellm-Fallback-Reason") != "declined" ||
		resp.Header.Get("X-Freellm-Routed-Via") != "ollama/local" || !strings.Contains(out, `"Sure."`) || strings.Contains(out, "can't") {
		t.Fatalf("%d %v %s", resp.StatusCode, resp.Header, out)
	}
}

// X-Freellm-Fallback: off must not answer an unknown model with the first
// entry of the auto route: 404 model_not_found on both APIs (T-0385).
func TestUnknownModelStrict404(t *testing.T) {
	hits := 0
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`)
	}))
	t.Cleanup(up.Close)
	s, err := New(&config.Config{
		Providers: []config.Provider{{Name: "fake", Impl: "openailike", BaseURL: up.URL, Kind: "keyless"}},
		Routes:    map[string][]string{"auto": {"fake/live"}},
		Policies:  config.PolicyConfig{CooldownShortSec: 1, CooldownLongSec: 1, MaxChainAttempts: 8},
		Logging:   config.LoggingConfig{Level: "error"},
	}, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.Handler())
	t.Cleanup(ts.Close)
	off := map[string]string{"X-Freellm-Fallback": "off"}
	resp, out := post(t, ts.URL+"/v1/chat/completions", `{"model":"wrapi","messages":[{"role":"user","content":"hi"}]}`, off)
	if resp.StatusCode != 404 || !strings.Contains(out, "model_not_found") {
		t.Fatalf("openai: %d %s", resp.StatusCode, out)
	}
	resp, out = post(t, ts.URL+"/v1/messages", `{"model":"wrapi","max_tokens":10,"messages":[{"role":"user","content":"hi"}]}`, off)
	if resp.StatusCode != 404 || !strings.Contains(out, "not_found_error") {
		t.Fatalf("anthropic: %d %s", resp.StatusCode, out)
	}
	if hits != 0 {
		t.Fatalf("upstream called %d times", hits)
	}
	// Fallback on (default): unknown model still served by the auto route.
	resp, out = post(t, ts.URL+"/v1/chat/completions", `{"model":"wrapi","messages":[{"role":"user","content":"hi"}]}`, nil)
	if resp.StatusCode != 200 || resp.Header.Get("X-Freellm-Routed-Via") != "fake/live" {
		t.Fatalf("fallback on: %d %s", resp.StatusCode, out)
	}
}
