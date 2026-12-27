package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Szmelc-INC/szmelc-router/internal/config"
)

func resetAccountsGlobals() {
	acctOnly, acctQueue, acctDryRun, acctPrompt, acctServices = nil, "", false, "", ""
	acctFromClip, acctForce = false, false
	acctQService, acctQKind, acctQURL, acctQNote = "", "", "", ""
}

const accountsSentinel = "gsk_SENTINELsecretvalue0123456789abcdef"

func TestAccountsDryRunNamesOnly(t *testing.T) {
	cfg := makeTestConfig("http://127.0.0.1:1")
	cfgPath := writeTempConfig(t, cfg)
	queue := filepath.Join(t.TempDir(), "state", "accounts-queue.jsonl")
	t.Setenv("GROQ_API_KEY", accountsSentinel)
	t.Setenv("CEREBRAS_API_KEY", "")
	t.Setenv("SZMELC_ACCOUNTS_EMAIL", "owner@example.org")

	resetGlobals()
	resetAccountsGlobals()
	pCfgPath = cfgPath
	out := captureOutput(t, func() {
		if code := Execute([]string{"accounts", "run", "--dry-run", "--queue", queue}); code != 0 {
			t.Errorf("exit %d", code)
		}
	})
	if strings.Contains(out, "SENTINEL") || strings.Contains(out, "owner@example.org") {
		t.Fatalf("dry run printed a key value or the e-mail:\n%s", out)
	}
	for _, want := range []string{"groq", "skip: have key", "cerebras", "todo:", "identity: email set", "dry run:"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	if fi, err := os.Stat(queue); err != nil || fi.Size() != 0 {
		t.Fatalf("empty queue file not created: %v", err)
	}
}

func TestAccountsStoreFromClipboard(t *testing.T) {
	dir := t.TempDir()
	stored := filepath.Join(dir, "stored")
	cfg := makeTestConfig("http://127.0.0.1:1")
	cfg.Secrets = config.SecretsConfig{Set: []string{"sh", "-c", "printf '%s=' {name} >> " + stored + "; cat >> " + stored}}
	cfgPath := writeTempConfig(t, cfg)
	queue := filepath.Join(dir, "q.jsonl")

	oldRead, oldClear := readClipboard, clearClipboard
	clip, cleared := accountsSentinel, false
	readClipboard = func() ([]byte, error) { return []byte(clip + "\n"), nil }
	clearClipboard = func() { cleared = true }
	defer func() { readClipboard, clearClipboard = oldRead, oldClear }()

	run := func(args ...string) (string, int) {
		resetGlobals()
		resetAccountsGlobals()
		pCfgPath = cfgPath
		var code int
		out := captureOutput(t, func() { code = Execute(args) })
		return out, code
	}
	if _, code := run("accounts", "queue", "add", "--queue", queue, "--service", "groq", "--kind", "captcha", "--url", "https://console.groq.com"); code != 0 {
		t.Fatalf("queue add exit %d", code)
	}
	out, code := run("accounts", "store", "GROQ_API_KEY", "--from-clipboard", "--queue", queue)
	if code != 0 {
		t.Fatalf("store exit %d: %s", code, out)
	}
	if strings.Contains(out, "SENTINEL") {
		t.Fatalf("store printed the value: %s", out)
	}
	b, _ := os.ReadFile(stored)
	if string(b) != "GROQ_API_KEY="+accountsSentinel {
		t.Fatalf("secrets.set got %q", b)
	}
	if !cleared {
		t.Error("clipboard not cleared")
	}
	if q, _ := os.ReadFile(queue); !strings.Contains(string(q), `"done":true`) {
		t.Errorf("queue item not marked done: %s", q)
	}

	// A value of the wrong shape is refused, and the refusal does not echo it.
	clip, cleared = "not-a-groq-key-SENTINEL", false
	out, code = run("accounts", "store", "GROQ_API_KEY", "--from-clipboard", "--queue", queue)
	if code == 0 || strings.Contains(out, "SENTINEL") || cleared {
		t.Fatalf("bad value: exit %d cleared %v out %q", code, cleared, out)
	}
	if _, code = run("accounts", "store", "NOT_A_SERVICE_KEY", "--from-clipboard"); code == 0 {
		t.Fatal("unknown name accepted")
	}
}

func TestAccountsRunStartsAgentWithPrompt(t *testing.T) {
	dir := t.TempDir()
	got := filepath.Join(dir, "prompt.md")
	cfg := makeTestConfig("http://127.0.0.1:1")
	cfg.Secrets = config.SecretsConfig{Set: []string{"true"}}
	cfgPath := writeTempConfig(t, cfg)
	t.Setenv("CEREBRAS_API_KEY", "")
	t.Setenv("SZMELC_ACCOUNTS_EMAIL", "owner@example.org")

	resetGlobals()
	resetAccountsGlobals()
	pCfgPath = cfgPath
	_ = captureOutput(t, func() {
		code := Execute([]string{"accounts", "run", "--only", "cerebras",
			"--queue", filepath.Join(dir, "q.jsonl"),
			"--agent", `cat > "` + got + `"; echo "$SZMELC_ACCOUNTS_SERVICE" >> "` + got + `"`})
		if code != 0 {
			t.Errorf("exit %d", code)
		}
	})
	b, err := os.ReadFile(got)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"cerebras", "CEREBRAS_API_KEY", "owner@example.org", "accounts store CEREBRAS_API_KEY --from-clipboard"} {
		if !strings.Contains(string(b), want) {
			t.Errorf("agent stdin lacks %q", want)
		}
	}
}
