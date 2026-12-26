package config

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"sort"
	"strings"
	"testing"
	"time"
)

// SecretsConfig points the router at an external secret store (a vault)
// instead of a plain-text key file. The router never stores values itself:
// at startup it runs Command once, reads NAME=VALUE lines from its stdout
// and exports only the names it needs (every provider's key_env, the
// FreeLLMAPI live key and Names) that are not already set in the
// environment. The environment always wins.
//
// Example (GNOME keyring bundle managed by szenv):
//
//	secrets:
//	  command: [secret-tool, lookup, service, szmelc-env, item, bundle]
//	  set:     [szenv, set, "{name}"]   # value on stdin
//	  remove:  [szenv, rm, "{name}"]
type SecretsConfig struct {
	// Command prints the secrets, one per line: `NAME=VALUE`,
	// `export NAME="VALUE"` or `export NAME='VALUE'`. Blank lines and
	// `#` comments are skipped. argv form, no shell.
	Command []string `yaml:"command,omitempty"`
	// Set stores one secret; "{name}" is replaced by the name and the
	// value is written to its stdin. Used by `szmelc-router keys set`.
	Set []string `yaml:"set,omitempty"`
	// Remove deletes one secret; "{name}" is replaced by the name.
	Remove []string `yaml:"remove,omitempty"`
	// Names are extra env names to load besides the providers' key_env
	// and FREELLM_API_KEY (e.g. for plugins).
	Names []string `yaml:"names,omitempty"`
	// TimeoutSec bounds Command (default 5).
	TimeoutSec int `yaml:"timeout_sec,omitempty"`
}

// SecretsState is what Load found in the secret store. Names only:
// values are never kept here.
type SecretsState struct {
	// Loaded are the names exported into the environment from the store.
	Loaded []string `json:"loaded"`
	// Shadowed are wanted names present in the store but already set in
	// the environment (the environment won).
	Shadowed []string `json:"shadowed,omitempty"`
	// Available are all names the store holds (wanted or not).
	Available []string `json:"available"`
	// Err is why the store could not be read ("" = ok).
	Err string `json:"error,omitempty"`
}

func mergeSecrets(base, overlay SecretsConfig) SecretsConfig {
	out := base
	if len(overlay.Command) > 0 {
		out.Command = overlay.Command
	}
	if len(overlay.Set) > 0 {
		out.Set = overlay.Set
	}
	if len(overlay.Remove) > 0 {
		out.Remove = overlay.Remove
	}
	if len(overlay.Names) > 0 {
		out.Names = append(append([]string{}, base.Names...), overlay.Names...)
	}
	if overlay.TimeoutSec != 0 {
		out.TimeoutSec = overlay.TimeoutSec
	}
	return out
}

// WantedSecretNames are the env names the router reads keys from: every
// provider's key_env (pipe-separated), the FreeLLMAPI live keys and
// secrets.names.
func (c *Config) WantedSecretNames() []string {
	seen := map[string]bool{}
	var out []string
	add := func(n string) {
		n = strings.TrimSpace(n)
		if n != "" && !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	for _, p := range c.Providers {
		for _, n := range strings.Split(p.KeyEnv, "|") {
			add(n)
		}
	}
	add("FREELLM_API_KEY")
	add("FREELLMAPI_LICENSE_KEY")
	for _, n := range c.Secrets.Names {
		add(n)
	}
	sort.Strings(out)
	return out
}

// applySecrets runs the secrets command (if configured) and exports the
// wanted names that are unset. FREELLM_SECRETS=0 disables it; in tests it
// only runs when FREELLM_SECRETS is set.
func applySecrets(c *Config) {
	if len(c.Secrets.Command) == 0 {
		return
	}
	v := strings.TrimSpace(os.Getenv("FREELLM_SECRETS"))
	if v == "0" || strings.EqualFold(v, "off") || (testing.Testing() && v == "") {
		return
	}
	c.SecretsState = loadSecrets(c)
}

func loadSecrets(c *Config) *SecretsState {
	st := &SecretsState{}
	vals, err := ReadSecrets(c.Secrets)
	if err != nil {
		st.Err = err.Error()
		return st
	}
	for n := range vals {
		st.Available = append(st.Available, n)
	}
	sort.Strings(st.Available)
	for _, n := range c.WantedSecretNames() {
		val, ok := vals[n]
		if !ok || val == "" {
			continue
		}
		if cur, set := os.LookupEnv(n); set && strings.TrimSpace(cur) != "" {
			st.Shadowed = append(st.Shadowed, n)
			continue
		}
		if err := os.Setenv(n, val); err == nil {
			st.Loaded = append(st.Loaded, n)
		}
	}
	return st
}

// ReadSecrets runs sc.Command and parses its output. Errors never contain
// the command's output (it holds secret values).
func ReadSecrets(sc SecretsConfig) (map[string]string, error) {
	if len(sc.Command) == 0 {
		return nil, errors.New("secrets.command is not configured")
	}
	t := sc.TimeoutSec
	if t <= 0 {
		t = 5
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(t)*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, sc.Command[0], sc.Command[1:]...)
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = nil
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("secrets command %q failed: %v", sc.Command[0], exitReason(err))
	}
	vals := ParseSecrets(out.String())
	if len(vals) == 0 {
		return nil, fmt.Errorf("secrets command %q printed no NAME=VALUE lines (store locked or empty?)", sc.Command[0])
	}
	return vals, nil
}

func exitReason(err error) string {
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return fmt.Sprintf("exit %d", ee.ExitCode())
	}
	return err.Error()
}

// ParseSecrets parses dotenv / shell-export lines into name→value.
func ParseSecrets(s string) map[string]string {
	m := map[string]string{}
	for _, line := range strings.Split(s, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")
		eq := strings.IndexByte(line, '=')
		if eq <= 0 {
			continue
		}
		name := strings.TrimSpace(line[:eq])
		if !validEnvName(name) {
			continue
		}
		m[name] = unquoteShell(strings.TrimSpace(line[eq+1:]))
	}
	return m
}

func validEnvName(n string) bool {
	for i, r := range n {
		switch {
		case r == '_', r >= 'A' && r <= 'Z', r >= 'a' && r <= 'z':
		case r >= '0' && r <= '9' && i > 0:
		default:
			return false
		}
	}
	return n != ""
}

func unquoteShell(v string) string {
	if len(v) >= 2 && v[0] == '\'' && v[len(v)-1] == '\'' {
		return strings.ReplaceAll(v[1:len(v)-1], `'\''`, "'")
	}
	if len(v) >= 2 && v[0] == '"' && v[len(v)-1] == '"' {
		r := strings.NewReplacer(`\"`, `"`, `\\`, `\`, `\$`, `$`, "\\`", "`")
		return r.Replace(v[1 : len(v)-1])
	}
	// bare value: drop a trailing " # comment"
	if i := strings.Index(v, " #"); i >= 0 {
		v = strings.TrimSpace(v[:i])
	}
	return v
}

// RunSecretsCmd runs a set/remove template with {name} replaced; stdin
// (may be nil) carries the value. Output is discarded.
func RunSecretsCmd(tmpl []string, name string, stdin []byte) error {
	if len(tmpl) == 0 {
		return errors.New("not configured")
	}
	argv := make([]string, len(tmpl))
	for i, a := range tmpl {
		argv[i] = strings.ReplaceAll(a, "{name}", name)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	if stdin != nil {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s: %v", argv[0], exitReason(err))
	}
	return nil
}
