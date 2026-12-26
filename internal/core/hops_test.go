package core_test

import (
	"context"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"net/http/httptest"

	"github.com/Szmelc-INC/szmelc-router/internal/core"
)

func TestJoinHops(t *testing.T) {
	ctx := core.WithHops(context.Background(), core.ParseHops([]string{" wrapi , lab", "x"}))
	if got := core.JoinHops(ctx, "szmelc-router"); got != "wrapi,lab,x,szmelc-router" {
		t.Errorf("JoinHops = %q", got)
	}
	ctx = core.WithHops(context.Background(), []string{"Szmelc-Router"})
	if got := core.JoinHops(ctx, "szmelc-router"); got != "Szmelc-Router" {
		t.Errorf("each name once: %q", got)
	}
	if got := core.JoinHops(context.Background(), "szmelc-router"); got != "szmelc-router" {
		t.Errorf("no incoming hops: %q", got)
	}
}

// A 508 from an upstream layer (WrAPI refusing a loop) moves on to the
// next entry at once and cools nothing down.
func TestRouterLoopDetectedNoCooldown(t *testing.T) {
	var hits atomic.Int32
	s1 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusLoopDetected)
		w.Write([]byte(`{"error":{"message":"refusing to loop"}}`))
	}))
	defer s1.Close()
	s2 := jsonSrv(t, 200, "from-prov2")
	defer s2.Close()
	s3 := jsonSrv(t, 200, "unused")
	defer s3.Close()

	r := newRouter3(t, [3]string{s1.URL, s2.URL, s3.URL})
	var text strings.Builder
	res, err := r.Route(context.Background(), core.ModelSelector{Name: "auto"},
		&core.ChatRequest{Messages: []core.Message{{Role: core.RoleUser, Content: "Hi"}}},
		&core.StreamOut{TextSink: func(s string) { text.WriteString(s) }})
	if err != nil {
		t.Fatalf("Route: %v", err)
	}
	if res.Via != "prov2/model-b" || text.String() != "from-prov2" {
		t.Errorf("via %q text %q", res.Via, text.String())
	}
	if n := hits.Load(); n != 1 {
		t.Errorf("the looping upstream was asked %d times, want 1", n)
	}
	if rem := r.Cooldown().Remaining(context.Background(), "prov1/model-a"); rem > 0 {
		t.Errorf("prov1 cools down for %v after a loop refusal", rem)
	}
}
