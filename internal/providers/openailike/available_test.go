package openailike

import (
	"context"
	"testing"
	"time"

	"github.com/Szmelc-INC/szmelc-router/internal/config"
	"github.com/Szmelc-INC/szmelc-router/internal/core"
)

// A sidecar without key_env must not be reported unavailable: it is
// reachable as it is (SZTAB T-0192, llmcycle).
func TestSidecarWithoutKeyIsAvailable(t *testing.T) {
	cp := config.Provider{Name: "llmcycle", Impl: "openailike", BaseURL: "http://127.0.0.1:8000", Kind: "sidecar"}
	p := New(cp, nil, time.Second)
	if a := p.Available(context.Background()); !a.OK {
		t.Fatalf("keyless sidecar reported unavailable: %s", a.Reason)
	}

	// A sidecar that names keys still needs one of them present.
	cp.KeyEnv = "LLMCYCLE_API_KEY"
	p = New(cp, &noKeys{}, time.Second)
	if a := p.Available(context.Background()); a.OK {
		t.Fatal("sidecar with key_env and no key reported available")
	}
}

// MaxCooldown comes straight from cooldown_max_s; 0 means no cap.
func TestMaxCooldownFromConfig(t *testing.T) {
	p := New(config.Provider{Name: "wrapi", Kind: "scraper", CooldownMaxS: 120}, nil, time.Second)
	if got := p.MaxCooldown(); got != 120*time.Second {
		t.Errorf("MaxCooldown = %v, want 2m", got)
	}
	if got := New(config.Provider{Name: "x", Kind: "keyed"}, nil, time.Second).MaxCooldown(); got != 0 {
		t.Errorf("no cooldown_max_s must mean no cap, got %v", got)
	}
}

var _ core.CooldownCap = (*Provider)(nil)

type noKeys struct{}

func (*noKeys) Keys(context.Context, string) []string { return nil }
