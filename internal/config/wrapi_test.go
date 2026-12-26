package config

import (
	"strings"
	"testing"
)

func TestDefaultsHaveWrapiOutsideRoutes(t *testing.T) {
	c, err := Defaults()
	if err != nil {
		t.Fatal(err)
	}
	c = expandConfig(c)
	var found *Provider
	for i := range c.Providers {
		if c.Providers[i].Name == "wrapi" {
			found = &c.Providers[i]
		}
	}
	if found == nil {
		t.Fatal("no wrapi provider in defaults")
	}
	if found.Kind != "scraper" || !found.AllowInsecureUpstream || found.Headers["X-Szmelc-Hop"] != "szmelc-router" {
		t.Errorf("wrapi = %+v", *found)
	}
	// Slow browser answers must never be part of a default chain.
	for name, chain := range c.Routes {
		for _, e := range chain {
			if strings.HasPrefix(strings.ToLower(e), "wrapi/") {
				t.Errorf("route %q contains %q", name, e)
			}
		}
	}
	if err := c.Validate(); err != nil {
		t.Errorf("defaults invalid: %v", err)
	}
}

func TestProxyValidation(t *testing.T) {
	for proxy, ok := range map[string]bool{
		"socks5://127.0.0.1:18080": true, "http://127.0.0.1:18080": true, "socks5h://h:1": true,
		"ftp://h:1": false, "127.0.0.1:18080": false, "socks5://": false,
	} {
		c := &Config{
			Providers: []Provider{{Name: "p", Impl: "openailike", BaseURL: "https://x.example/v1", Kind: "keyless", Proxy: proxy}},
			Routes:    map[string][]string{"auto": {"p/m"}},
		}
		err := c.Validate()
		if bad := err != nil && strings.Contains(err.Error(), "proxy"); bad == ok {
			t.Errorf("proxy %q: err %v, want ok=%v", proxy, err, ok)
		}
	}
}
