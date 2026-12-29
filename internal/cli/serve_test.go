package cli

import "testing"

// A non-empty flag default would override server.host and FREELLM_HOST.
func TestServeHostFlagDefersToConfig(t *testing.T) {
	if d := serveCmd.Flags().Lookup("host").DefValue; d != "" {
		t.Errorf("--host default = %q, want empty", d)
	}
}
