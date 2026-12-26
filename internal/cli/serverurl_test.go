package cli

import "testing"

func TestServerURLDefaultsAndEnv(t *testing.T) {
	old := pURL
	pURL = ""
	defer func() { pURL = old }()
	t.Setenv("SZMELC_ROUTER_URL", "")
	t.Setenv("FREELLM_URL", "")
	if got := serverURL(nil); got != "http://127.0.0.1:8788" {
		t.Fatalf("default = %q, want router port 8788 (8787 is WrAPI)", got)
	}
	t.Setenv("FREELLM_URL", "http://a:1")
	t.Setenv("SZMELC_ROUTER_URL", "http://b:2/v1")
	if got := serverURL(nil); got != "http://b:2" {
		t.Fatalf("SZMELC_ROUTER_URL = %q, want it first and without /v1", got)
	}
}

func TestEnvVarsCarryRouterURL(t *testing.T) {
	t.Setenv("FREELLM_API_KEY", "")
	got := map[string]string{}
	for _, v := range envVars(nil, "http://127.0.0.1:8788", "") {
		got[v[0]] = v[1]
	}
	if got["SZMELC_ROUTER_URL"] != "http://127.0.0.1:8788" || got["OPENAI_BASE_URL"] != "http://127.0.0.1:8788/v1" {
		t.Fatalf("env = %v", got)
	}
	if _, ok := got["SZMELC_ROUTER_KEY"]; ok {
		t.Fatalf("placeholder key leaked into SZMELC_ROUTER_KEY: %v", got)
	}
}
