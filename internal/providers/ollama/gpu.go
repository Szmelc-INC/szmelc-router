package ollama

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/Szmelc-INC/szmelc-router/internal/core"
	"github.com/Szmelc-INC/szmelc-router/internal/gpugate"
	"github.com/Szmelc-INC/szmelc-router/internal/gpulease"
)

// gpuLinger is how long a model keeps the GPU after an answer: the next turn
// of the same conversation should not find another model loaded. Well below
// half of the default request timeout (120 s): a request for another model
// that comes right after must live through it.
var gpuLinger = 30 * time.Second

// parked holds, per model, the lease of the last request that ended, for
// gpuLinger. Providers come and go with the config; the GPU is one.
var parked = struct {
	sync.Mutex
	m map[string]*gpulease.Lease
}{m: map[string]*gpulease.Lease{}}

// onThisHost reports whether the server's address is this machine: an Ollama
// elsewhere has a GPU of its own.
func onThisHost(base string) bool {
	u, err := url.Parse(base)
	if err != nil {
		return false
	}
	host := u.Hostname()
	ip := net.ParseIP(host)
	return strings.EqualFold(host, "localhost") || ip != nil && (ip.IsLoopback() || ip.IsUnspecified())
}

// gpuTurn waits until the GPU is free for model, see package gpulease, for at
// most half of the request's timeout: the model still has to load and answer.
// Release ends the request.
func (p *Provider) gpuTurn(ctx context.Context, model string) (release func(), err error) {
	free := func() {}
	dir := gpulease.Dir()
	if dir == "" || !onThisHost(p.baseURL) {
		return free, nil
	}
	busy := func(msg string) error {
		return core.NewUpstreamErr(http.StatusServiceUnavailable, p.name, model, msg, core.ErrBusy)
	}
	if outer, ok := gpulease.Outer(dir); ok { // to wait for it would be to wait for ourselves
		if outer.Model == "" || outer.Fits(model) {
			return free, nil
		}
		return nil, busy("the GPU lease this program runs under is for " + outer.Model)
	}
	limit := p.timeout / 2
	if end, ok := ctx.Deadline(); ok {
		limit = min(limit, time.Until(end)/2)
	}
	wait, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	l, err := gpulease.Acquire(wait, dir, gpulease.Entry{Model: model, Owner: "szmelc-router " + p.name})
	var taken *gpulease.BusyError
	switch {
	case err != nil && ctx.Err() != nil:
		return nil, core.NewUpstreamErr(0, p.name, model, "cancelled while waiting for the local GPU", fmt.Errorf("%w: %w", core.ErrBusy, ctx.Err()))
	case errors.As(err, &taken):
		return nil, busy(taken.Error())
	case err != nil:
		slog.Warn("no lease on the GPU, asking without one", "provider", p.name, "err", err)
		return free, nil
	}
	if gpugate.Required(ctx) && !gpugate.Open() { // closed during the wait
		l.Release()
		return nil, busy("the GPU is quiet")
	}
	return func() { park(l) }, nil
}

// park keeps the lease of a request that ended for gpuLinger, or until the
// model's turn is over and another one waits. The one parked before it on the
// same model goes.
func park(l *gpulease.Lease) {
	parked.Lock()
	before := parked.m[l.Model]
	parked.m[l.Model] = l
	parked.Unlock()
	before.Release()
	go func() {
		end := time.NewTimer(gpuLinger)
		defer end.Stop()
		look := time.NewTicker(time.Second)
		defer look.Stop()
	keep:
		for !l.Overdue() {
			select {
			case <-look.C:
			case <-l.Done():
				return
			case <-end.C:
				break keep
			}
		}
		l.Release()
		parked.Lock()
		if parked.m[l.Model] == l {
			delete(parked.m, l.Model)
		}
		parked.Unlock()
	}()
}
