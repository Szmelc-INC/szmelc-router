package openailike_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Szmelc-INC/szmelc-router/internal/config"
	"github.com/Szmelc-INC/szmelc-router/internal/core"
	"github.com/Szmelc-INC/szmelc-router/internal/providers/openailike"
)

func TestProviderSendsExtraHeaders(t *testing.T) {
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.URL.Path+" "+r.Header.Get("X-Szmelc-Hop"))
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/models") {
			w.Write([]byte(`{"data":[{"id":"auto"}]}`))
			return
		}
		w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`))
	}))
	defer srv.Close()

	prov := openailike.New(config.Provider{
		Name: "wrapi", Impl: "openailike", BaseURL: srv.URL + "/v1", Kind: "local",
		Headers: map[string]string{"X-Szmelc-Hop": "szmelc-router"},
	}, nil, 5*time.Second)
	if _, err := prov.Models(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := prov.Stream(context.Background(), &core.ChatRequest{
		Model: "auto", Messages: []core.Message{{Role: core.RoleUser, Content: "hi"}},
	}, &core.StreamOut{TextSink: func(string) {}}); err != nil {
		t.Fatal(err)
	}
	want := []string{"/v1/models szmelc-router", "/v1/chat/completions szmelc-router"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("requests = %q, want %q", got, want)
	}
}

func TestProviderUsesItsProxy(t *testing.T) {
	// A plain HTTP proxy sees the absolute upstream URL in the request line.
	var proxied string
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		proxied = r.URL.String()
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"data":[{"id":"m"}]}`))
	}))
	defer proxy.Close()

	prov := openailike.New(config.Provider{
		Name: "p", Impl: "openailike", BaseURL: "http://upstream.invalid/v1", Kind: "keyless", Proxy: proxy.URL,
	}, nil, 5*time.Second)
	if _, err := prov.Models(context.Background()); err != nil {
		t.Fatal(err)
	}
	if proxied != "http://upstream.invalid/v1/models" {
		t.Errorf("proxy saw %q", proxied)
	}
}

// The wrapi entry hands on the hops of the incoming request with its own,
// so WrAPI sees "wrapi,szmelc-router" for WrAPI -> router -> WrAPI and
// refuses it; providers without a hop header never see the hops.
func TestProviderHandsOnHops(t *testing.T) {
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.Header.Get("X-Szmelc-Hop"))
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`))
	}))
	defer srv.Close()
	ctx := core.WithHops(context.Background(), []string{"wrapi"})
	for _, headers := range []map[string]string{{"X-Szmelc-Hop": "szmelc-router"}, nil} {
		prov := openailike.New(config.Provider{
			Name: "p", Impl: "openailike", BaseURL: srv.URL + "/v1", Kind: "local", Headers: headers,
		}, nil, 5*time.Second)
		if _, err := prov.Stream(ctx, &core.ChatRequest{
			Model: "auto", Messages: []core.Message{{Role: core.RoleUser, Content: "hi"}},
		}, &core.StreamOut{TextSink: func(string) {}}); err != nil {
			t.Fatal(err)
		}
	}
	if strings.Join(got, "|") != "wrapi,szmelc-router|" {
		t.Errorf("hops sent = %q", got)
	}
}
