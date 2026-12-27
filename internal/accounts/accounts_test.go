package accounts

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/Szmelc-INC/szmelc-router/defaults"
)

func TestDefaultsLoad(t *testing.T) {
	svcs, err := Load(nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(svcs) < 20 {
		t.Fatalf("only %d services", len(svcs))
	}
	for _, s := range svcs {
		if s.Signup == "" || s.KeyPage == "" || s.FreeTier == "" {
			t.Errorf("%s: signup, key_page and free_tier are required", s.Name)
		}
		if strings.Contains(s.Notes+s.Signup+s.KeyPage, "@") {
			t.Errorf("%s: no identity data (e-mail) belongs in the public list", s.Name)
		}
	}
}

// Every service's key names must be ones the router actually reads.
func TestDefaultsMatchProviders(t *testing.T) {
	var doc struct {
		Providers []struct {
			Name    string `yaml:"name"`
			KeyEnv  string `yaml:"key_env"`
			BaseURL string `yaml:"base_url"`
		} `yaml:"providers"`
	}
	if err := yaml.Unmarshal(defaults.ProvidersYAML, &doc); err != nil {
		t.Fatal(err)
	}
	byName := map[string]string{}
	urls := map[string]string{}
	for _, p := range doc.Providers {
		byName[p.Name], urls[p.Name] = p.KeyEnv, p.BaseURL
	}
	svcs, _ := Load(nil)
	for _, s := range svcs {
		if s.Provider == "" {
			continue
		}
		ke, ok := byName[s.Provider]
		if !ok {
			t.Errorf("%s: provider %q not in providers.yaml", s.Name, s.Provider)
			continue
		}
		if ke != s.KeyEnv {
			t.Errorf("%s: key_env %q, providers.yaml has %q", s.Name, s.KeyEnv, ke)
		}
		for _, x := range s.ExtraEnv {
			if !strings.Contains(urls[s.Provider], "${"+x+"}") {
				t.Errorf("%s: extra_env %s not used by the provider's base_url", s.Name, x)
			}
		}
	}
}

func TestLoadRejects(t *testing.T) {
	for name, y := range map[string]string{
		"dup":     "services:\n- {name: a, key_env: A, mode: signup, payment: none, phone: no, captcha: no}\n- {name: a, key_env: B, mode: signup, payment: none, phone: no, captcha: no}\n",
		"mode":    "services:\n- {name: a, key_env: A, mode: maybe, payment: none, phone: no, captcha: no}\n",
		"payment": "services:\n- {name: a, key_env: A, mode: signup, payment: free, phone: no, captcha: no}\n",
		"key":     "services:\n- {name: a, key_env: '', mode: signup, payment: none, phone: no, captcha: no}\n",
		"regex":   "services:\n- {name: a, key_env: A, key_regex: '(', mode: signup, payment: none, phone: no, captcha: no}\n",
	} {
		if _, err := Load([]byte(y)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestPlan(t *testing.T) {
	y := `services:
- {name: have, key_env: A|B, mode: signup, payment: none, phone: no, captcha: no}
- {name: alt, key_env: C|D, mode: signup, payment: none, phone: no, captcha: no}
- {name: new, key_env: E, mode: signup, payment: unknown, phone: no, captcha: no}
- {name: paid, key_env: F, mode: signup, payment: balance, phone: no, captcha: no}
- {name: local, key_env: G, mode: local, payment: none, phone: no, captcha: no}
- {name: extra, key_env: H, extra_env: [H_ID], mode: signup, payment: none, phone: no, captcha: no}
- {name: own, key_env: I, mode: existing-account, payment: none, phone: no, captcha: no}
- {name: manual, key_env: J, mode: skip, payment: license, phone: no, captcha: no}
`
	svcs, err := Load([]byte(y))
	if err != nil {
		t.Fatal(err)
	}
	present := map[string]string{"A": "env", "D": "store", "H": "env"}
	st := func(n string) string {
		if s, ok := present[n]; ok {
			return s
		}
		return "missing"
	}
	want := map[string]string{
		"have": "skip", "alt": "skip", "new": "todo", "paid": "skip",
		"local": "skip", "extra": "todo", "own": "todo", "manual": "skip",
	}
	items := Plan(svcs, st, nil)
	if len(items) != len(want) {
		t.Fatalf("%d items", len(items))
	}
	for _, it := range items {
		if it.Action != want[it.Name] {
			t.Errorf("%s: %s (%s), want %s", it.Name, it.Action, it.Reason, want[it.Name])
		}
	}
	if items[1].KeyState != "store" {
		t.Errorf("alt: key state %s", items[1].KeyState)
	}
	if got := Plan(svcs, st, []string{"new", "own"}); len(got) != 2 {
		t.Errorf("--only: %d items", len(got))
	}
}

func TestCheckKeyNeverLeaks(t *testing.T) {
	s := Service{Name: "groq", KeyEnv: "GROQ_API_KEY", KeyRegex: "^gsk_[A-Za-z0-9]{20,}$", KeyFormat: "gsk_…"}
	const secret = "sk-SENTINEL-not-a-groq-key"
	err := s.CheckKey("GROQ_API_KEY", secret)
	if err == nil {
		t.Fatal("bad key accepted")
	}
	if strings.Contains(err.Error(), "SENTINEL") {
		t.Fatalf("error leaks the value: %v", err)
	}
	if err := s.CheckKey("GROQ_API_KEY", "gsk_"+strings.Repeat("a", 30)); err != nil {
		t.Fatal(err)
	}
	if err := s.CheckKey("GROQ_API_KEY", "gsk_a b"); err == nil {
		t.Fatal("whitespace accepted")
	}
}

func TestQueue(t *testing.T) {
	p := filepath.Join(t.TempDir(), "sub", "q.jsonl")
	n, err := EnsureQueue(p)
	if err != nil || n != 0 {
		t.Fatalf("ensure: %d %v", n, err)
	}
	if fi, err := os.Stat(p); err != nil || fi.Size() != 0 {
		t.Fatalf("empty queue file not written: %v", err)
	}
	a, err := AddQueue(p, QueueItem{Service: "mistral", Kind: "sms", URL: "u1"})
	if err != nil || a.ID != 1 {
		t.Fatalf("add: %+v %v", a, err)
	}
	b, _ := AddQueue(p, QueueItem{Service: "mistral", Kind: "sms", URL: "u2"})
	if b.ID != 1 || b.URL != "u2" {
		t.Fatalf("same service+kind should update: %+v", b)
	}
	c, _ := AddQueue(p, QueueItem{Service: "cloudflare", Kind: "captcha"})
	if c.ID != 2 {
		t.Fatalf("id %d", c.ID)
	}
	if _, err := AddQueue(p, QueueItem{Service: "x", Kind: "password"}); err == nil {
		t.Fatal("unknown kind accepted")
	}
	if n, _ := MarkDone(p, 0, "mistral"); n != 1 {
		t.Fatalf("done by service: %d", n)
	}
	items, _ := ReadQueue(p)
	if len(items) != 2 || !items[0].Done || items[1].Done {
		t.Fatalf("queue state: %+v", items)
	}
}

func TestIdentity(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "accounts.yaml")
	t.Setenv("SZMELC_ACCOUNTS_EMAIL", "")
	if id, err := LoadIdentity(p); err != nil || id.Email != "" {
		t.Fatalf("missing file: %+v %v", id, err)
	}
	_ = os.WriteFile(p, []byte("email: owner@example.org\n"), 0o600)
	if id, _ := LoadIdentity(p); id.Email != "owner@example.org" || id.Source != p {
		t.Fatalf("file: %+v", id)
	}
	t.Setenv("SZMELC_ACCOUNTS_EMAIL", "env@example.org")
	if id, _ := LoadIdentity(p); id.Email != "env@example.org" {
		t.Fatalf("env should win: %+v", id)
	}
}
