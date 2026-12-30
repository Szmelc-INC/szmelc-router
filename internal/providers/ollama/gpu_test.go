package ollama

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Szmelc-INC/szmelc-router/internal/core"
	"github.com/Szmelc-INC/szmelc-router/internal/gpugate"
	"github.com/Szmelc-INC/szmelc-router/internal/gpulease"
)

// TestMain keeps the tests off the real GPU leases: the fake servers listen
// on loopback, as a real Ollama does.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "ollama-test-")
	if err != nil {
		panic(err)
	}
	os.Setenv("XDG_RUNTIME_DIR", dir)
	os.Unsetenv(gpulease.Env)
	gpuLinger = 200 * time.Millisecond
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

// gpuServer answers every chat; during looks at the leases while it does.
func gpuServer(t *testing.T, during func()) (*Provider, *atomic.Int32) {
	t.Helper()
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	t.Cleanup(func() {
		for end := time.Now().Add(5 * time.Second); len(gpulease.List(gpulease.Dir())) > 0 && time.Now().Before(end); {
			time.Sleep(20 * time.Millisecond)
		}
	})
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		if during != nil {
			during()
		}
		_, _ = w.Write([]byte(`{"message":{"content":"hi"},"done":true}` + "\n"))
	}))
	t.Cleanup(srv.Close)
	p := testProvider(srv.URL)
	p.timeout = 400 * time.Millisecond // waits for half of it
	return p, &calls
}

func ask(ctx context.Context, p *Provider, model string) error {
	_, err := p.Stream(ctx, &core.ChatRequest{Model: model}, nil)
	return err
}

func hold(t *testing.T, model string) *gpulease.Lease {
	t.Helper()
	l, err := gpulease.Acquire(context.Background(), gpulease.Dir(), gpulease.Entry{Model: model, Owner: "test"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(l.Release)
	return l
}

func TestGPULeaseHeldDuringAnswerAndParked(t *testing.T) {
	var seen []gpulease.Entry
	p, _ := gpuServer(t, func() { seen = gpulease.List(gpulease.Dir()) })
	if err := ask(context.Background(), p, "a"); err != nil {
		t.Fatal(err)
	}
	if len(seen) != 1 || !seen[0].Holding || seen[0].Model != "a" {
		t.Errorf("leases during the answer: %v", seen)
	}
	if l := gpulease.List(gpulease.Dir()); len(l) != 1 {
		t.Errorf("not parked after the answer: %v", l)
	}
	time.Sleep(gpuLinger + 300*time.Millisecond)
	if l := gpulease.List(gpulease.Dir()); len(l) != 0 {
		t.Errorf("still held after gpuLinger: %v", l)
	}
}

func TestGPUBusy(t *testing.T) {
	p, calls := gpuServer(t, nil)
	other := hold(t, "b")
	if err := ask(context.Background(), p, "a"); !errors.Is(err, core.ErrBusy) || calls.Load() != 0 {
		t.Fatalf("err %v, %d calls; want ErrBusy and none", err, calls.Load())
	}
	if err := ask(context.Background(), p, "b:latest"); err != nil {
		t.Errorf("the same model does not join: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	time.Sleep(30 * time.Millisecond)
	if err := ask(ctx, p, "a"); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("a request that ended while waiting: %v", err)
	}
	other.Release()
}

func TestGPUOuterLease(t *testing.T) {
	p, _ := gpuServer(t, nil)
	whole := hold(t, "")
	t.Setenv(gpulease.Env, whole.ID)
	if err := ask(context.Background(), p, "a"); err != nil {
		t.Errorf("waits for its own parent: %v", err)
	}
	whole.Release()
	t.Setenv(gpulease.Env, hold(t, "b").ID)
	if err := ask(context.Background(), p, "a"); !errors.Is(err, core.ErrBusy) {
		t.Errorf("inside a lease on another model: %v", err)
	}
}

func TestGPUGateClosedForRequired(t *testing.T) {
	p, calls := gpuServer(t, nil)
	if err := os.WriteFile(gpugate.Path(), []byte(`{"open":false,"reason":"dnd"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := ask(gpugate.Require(context.Background()), p, "a"); !errors.Is(err, core.ErrBusy) || calls.Load() != 0 {
		t.Errorf("err %v, %d calls", err, calls.Load())
	}
	if err := ask(context.Background(), p, "a"); err != nil {
		t.Errorf("an explicit request is not gated: %v", err)
	}
}

func TestOnThisHost(t *testing.T) {
	for base, want := range map[string]bool{
		"http://localhost:11434": true, "http://127.0.0.1:11434": true, "http://[::1]:11434": true,
		"http://0.0.0.0:11434": true, "http://pi.local:11434": false, "http://192.168.1.4:11434": false,
	} {
		if onThisHost(base) != want {
			t.Errorf("onThisHost(%q) = %v", base, !want)
		}
	}
}
