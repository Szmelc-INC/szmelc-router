package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Szmelc-INC/szmelc-router/internal/config"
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
