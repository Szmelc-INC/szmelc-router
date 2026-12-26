package router_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Szmelc-INC/szmelc-router/internal/config"
	"github.com/Szmelc-INC/szmelc-router/internal/core"
	"github.com/Szmelc-INC/szmelc-router/pkg/router"
)

// The server builds its router with NewFromConfig: a provider's headers
// (the wrapi loop guard) must survive it, and carry the incoming hops.
func TestNewFromConfigKeepsHeaders(t *testing.T) {
	var hop string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hop = r.Header.Get(core.HopHeader)
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`))
	}))
	defer srv.Close()
	r, err := router.NewFromConfig(&config.Config{
		Providers: []config.Provider{{
			Name: "wrapi", Impl: "openailike", BaseURL: srv.URL + "/v1", Kind: "scraper",
			Headers: map[string]string{core.HopHeader: "szmelc-router"},
		}},
		Routes: map[string][]string{"auto": {"wrapi/auto"}},
	}, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	ctx := core.WithHops(context.Background(), []string{"wrapi"})
	if _, _, err := r.Route(ctx, "auto", []router.Message{{Role: "user", Content: "hi"}}, "", func(string) {}); err != nil {
		t.Fatal(err)
	}
	if hop != "wrapi,szmelc-router" {
		t.Errorf("hop header %q, want wrapi,szmelc-router", hop)
	}
}
