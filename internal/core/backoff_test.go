package core

import (
	"errors"
	"testing"
)

func TestIsPermanent(t *testing.T) {
	up := func(s int, msg string) error { return NewUpstreamErr(s, "p", "m", msg, nil) }
	for _, tc := range []struct {
		err  error
		want bool
	}{
		{up(400, `{"error":{"code":"1211","message":"Unknown Model"}}`), true},
		{up(401, "bad key"), true},
		{up(404, "model not found"), true},
		{up(429, `{"error":{"code":"1113","message":"Insufficient balance or no resource package. Please recharge."}}`), true},
		{up(429, `{"error":{"type":"insufficient_quota"}}`), true},
		{up(429, "slow down"), false},
		{up(408, "timeout"), false},
		{up(503, "overloaded"), false},
		{up(0, "connection refused"), false},
		{errors.New("plain"), false},
	} {
		if got := IsPermanent(tc.err); got != tc.want {
			t.Errorf("IsPermanent(%v) = %v, want %v", tc.err, got, tc.want)
		}
	}
	p := DefaultBackoff()
	if c := p.ClassOf(up(429, "Insufficient balance")); c != Backoff4xx {
		t.Errorf("no-balance 429 class = %s, want 4xx", c)
	}
	if c := p.ClassOf(up(429, "slow down")); c != Backoff429 {
		t.Errorf("plain 429 class = %s", c)
	}
}
