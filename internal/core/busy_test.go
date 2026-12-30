package core_test

import (
	"context"
	"errors"
	"testing"

	"github.com/Szmelc-INC/szmelc-router/internal/core"
)

type busyProvider struct{ calls int }

func (b *busyProvider) Name() string       { return "gpu" }
func (b *busyProvider) Kinds() []core.Kind { return []core.Kind{core.KindLocal} }
func (b *busyProvider) Available(context.Context) *core.Availability {
	return &core.Availability{OK: true}
}
func (b *busyProvider) Models(context.Context) ([]core.Model, error) { return nil, nil }
func (b *busyProvider) Stream(context.Context, *core.ChatRequest, *core.StreamOut) (*core.StreamDone, error) {
	b.calls++
	return nil, core.NewUpstreamErr(503, "gpu", "m", "taken", core.ErrBusy)
}

// A busy entry is asked once, even with RetrySame, and cools nothing down.
func TestRouterBusyNoRetryNoCooldown(t *testing.T) {
	p := &busyProvider{}
	r := core.NewRouter(core.RouterOpts{
		Providers: map[string]core.Provider{"gpu": p}, RoutePolicy: core.NewDefaultRoutePolicy(nil, []string{"gpu"}, "auto"), RetrySame: true,
	})
	_, err := r.Route(context.Background(), core.ModelSelector{Name: "x", Chain: []core.Model{{Provider: "gpu", ID: "m"}}}, &core.ChatRequest{}, nil)
	ce, ok := core.AsChainError(err)
	if !ok || !errors.Is(ce.Last, core.ErrBusy) || ce.Permanent || p.calls != 1 {
		t.Errorf("%d calls, want 1; err %v", p.calls, err)
	}
	if rem := r.Cooldown().Remaining(context.Background(), "gpu/m"); rem > 0 {
		t.Errorf("cools down for %v", rem)
	}
}
