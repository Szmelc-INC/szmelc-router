package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Szmelc-INC/szmelc-router/internal/config"
	"github.com/Szmelc-INC/szmelc-router/internal/core"
)

func TestHopGuardRefusesLoops(t *testing.T) {
	s := newBareServer(t, config.AuthConfig{})
	for _, tc := range []struct {
		hop  string
		want int
	}{
		{"szmelc-router", http.StatusLoopDetected},
		{"wrapi, Szmelc-Router", http.StatusLoopDetected},
		{"wrapi", http.StatusOK},
		{"", http.StatusOK},
	} {
		req := httptest.NewRequest(http.MethodGet, "/v1/models", strings.NewReader(""))
		req.RemoteAddr = "127.0.0.1:5000"
		if tc.hop != "" {
			req.Header.Set(HopHeader, tc.hop)
		}
		rr := httptest.NewRecorder()
		s.Handler().ServeHTTP(rr, req)
		if rr.Code != tc.want {
			t.Errorf("hop %q: status %d, want %d", tc.hop, rr.Code, tc.want)
		}
	}
}

// hopmw hands the incoming hops on in the request context.
func TestHopGuardKeepsHops(t *testing.T) {
	var seen string
	h := hopmw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = core.JoinHops(r.Context(), HopName)
	}))
	req := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	req.Header.Set(HopHeader, "wrapi, lab")
	h.ServeHTTP(httptest.NewRecorder(), req)
	if seen != "wrapi,lab,szmelc-router" {
		t.Errorf("hops in context = %q", seen)
	}
}
