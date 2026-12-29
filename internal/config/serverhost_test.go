package config

import "testing"

func TestServerOverlayKeepsDefaults(t *testing.T) {
	t.Setenv("FREELLM_HOST", "")
	t.Setenv("FREELLM_PORT", "")
	cases := []struct {
		name, yaml, host, mode string
		port, keys             int
	}{
		{"no server block", "logging: {level: info}\n", "127.0.0.1", "none", 8788, 0},
		{"port only", "server: {port: 7777}\n", "127.0.0.1", "none", 7777, 0},
		{"host only", "server: {host: 0.0.0.0}\n", "0.0.0.0", "none", 8788, 0},
		{"auth only", "server: {auth: {mode: bearer, keys: [k1]}}\n", "127.0.0.1", "bearer", 8788, 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cfg, err := Load(writeConfig(t, c.yaml))
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			s := cfg.Server
			if s.Host != c.host || s.Port != c.port || s.Auth.Mode != c.mode || len(s.Auth.Keys) != c.keys {
				t.Errorf("server = %s:%d auth %s (%d keys), want %s:%d auth %s (%d keys)",
					s.Host, s.Port, s.Auth.Mode, len(s.Auth.Keys), c.host, c.port, c.mode, c.keys)
			}
		})
	}
}
