// Package accounts drives the account-provisioning agent: the list of
// free-tier services (defaults/accounts.yaml), which of them still lack a
// key, the batch queue of steps only the owner can do (captchas, SMS, 2FA),
// and the owner's identity, read from local config only.
//
// Key values never pass through this package's output: status is computed
// from names, and storing goes through the router's secrets.set command.
package accounts

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/Szmelc-INC/szmelc-router/defaults"
)

// Service is one entry of accounts.yaml.
type Service struct {
	Name      string   `yaml:"name" json:"name"`
	Provider  string   `yaml:"provider" json:"provider"`
	KeyEnv    string   `yaml:"key_env" json:"key_env"`
	ExtraEnv  []string `yaml:"extra_env,omitempty" json:"extra_env,omitempty"`
	Signup    string   `yaml:"signup" json:"signup"`
	KeyPage   string   `yaml:"key_page" json:"key_page"`
	KeyFormat string   `yaml:"key_format" json:"key_format"`
	KeyRegex  string   `yaml:"key_regex,omitempty" json:"key_regex,omitempty"`
	FreeTier  string   `yaml:"free_tier" json:"free_tier"`
	Phone     string   `yaml:"phone" json:"phone"`
	Captcha   string   `yaml:"captcha" json:"captcha"`
	Payment   string   `yaml:"payment" json:"payment"`
	Mode      string   `yaml:"mode" json:"mode"`
	Notes     string   `yaml:"notes,omitempty" json:"notes,omitempty"`
}

// KeyNames splits KeyEnv ("A|B") into its alternates.
func (s Service) KeyNames() []string {
	var out []string
	for _, n := range strings.Split(s.KeyEnv, "|") {
		if n = strings.TrimSpace(n); n != "" {
			out = append(out, n)
		}
	}
	return out
}

// StoreName is the name a new key is stored under: the first alternate.
func (s Service) StoreName() string {
	if ns := s.KeyNames(); len(ns) > 0 {
		return ns[0]
	}
	return ""
}

var (
	validModes    = map[string]bool{"signup": true, "existing-account": true, "local": true, "skip": true}
	validPayments = map[string]bool{"none": true, "balance": true, "card": true, "license": true, "unknown": true}
	validTri      = map[string]bool{"yes": true, "no": true, "unknown": true}
)

// Load parses a services list; nil data means the embedded default.
func Load(data []byte) ([]Service, error) {
	if data == nil {
		data = defaults.AccountsYAML
	}
	var doc struct {
		Services []Service `yaml:"services"`
	}
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("accounts: %w", err)
	}
	seen := map[string]bool{}
	for i, s := range doc.Services {
		switch {
		case s.Name == "":
			return nil, fmt.Errorf("accounts: entry %d has no name", i)
		case seen[s.Name]:
			return nil, fmt.Errorf("accounts: duplicate service %q (one account per service)", s.Name)
		case len(s.KeyNames()) == 0:
			return nil, fmt.Errorf("accounts: %s: key_env is empty", s.Name)
		case !validModes[s.Mode]:
			return nil, fmt.Errorf("accounts: %s: bad mode %q", s.Name, s.Mode)
		case !validPayments[s.Payment]:
			return nil, fmt.Errorf("accounts: %s: bad payment %q", s.Name, s.Payment)
		case !validTri[s.Phone] || !validTri[s.Captcha]:
			return nil, fmt.Errorf("accounts: %s: phone/captcha must be yes|no|unknown", s.Name)
		}
		if s.KeyRegex != "" {
			if _, err := regexp.Compile(s.KeyRegex); err != nil {
				return nil, fmt.Errorf("accounts: %s: key_regex: %w", s.Name, err)
			}
		}
		seen[s.Name] = true
	}
	return doc.Services, nil
}

// Find returns the service with that name.
func Find(services []Service, name string) (Service, bool) {
	for _, s := range services {
		if s.Name == name {
			return s, true
		}
	}
	return Service{}, false
}

// ForEnvName returns the service that reads the env name (key or extra).
func ForEnvName(services []Service, env string) (Service, bool) {
	for _, s := range services {
		for _, n := range append(s.KeyNames(), s.ExtraEnv...) {
			if n == env {
				return s, true
			}
		}
	}
	return Service{}, false
}

// CheckKey validates a key value against the service's key_regex. The
// error never contains the value.
func (s Service) CheckKey(env, value string) error {
	if strings.TrimSpace(value) == "" {
		return errors.New("empty value")
	}
	if strings.ContainsAny(value, " \t\r\n") {
		return errors.New("value contains whitespace (copied more than the key?)")
	}
	isKey := false
	for _, n := range s.KeyNames() {
		if n == env {
			isKey = true
		}
	}
	if isKey && s.KeyRegex != "" && !regexp.MustCompile(s.KeyRegex).MatchString(value) {
		return fmt.Errorf("value does not look like a %s key (%s, length %d)", s.Name, s.KeyFormat, len(value))
	}
	return nil
}

// Item is one row of the plan.
type Item struct {
	Service
	HaveKey  bool     `json:"have_key"`
	Missing  []string `json:"missing_extra,omitempty"` // extra_env names still unset
	Action   string   `json:"action"`                  // todo | skip
	Reason   string   `json:"reason"`
	KeyState string   `json:"key_state"` // env | store | missing (names only)
}

// KeyStatus reports where an env name's value comes from: "env", "store"
// or "missing". It is given by the caller (the CLI computes it from the
// loaded config), so this package never sees values.
type KeyStatus func(name string) string

// Plan decides, per service, whether the agent has work to do.
func Plan(services []Service, status KeyStatus, only []string) []Item {
	want := map[string]bool{}
	for _, o := range only {
		want[o] = true
	}
	var out []Item
	for _, s := range services {
		if len(want) > 0 && !want[s.Name] {
			continue
		}
		it := Item{Service: s, KeyState: "missing"}
		for _, n := range s.KeyNames() {
			if st := status(n); st != "missing" {
				it.HaveKey, it.KeyState = true, st
				break
			}
		}
		for _, n := range s.ExtraEnv {
			if status(n) == "missing" {
				it.Missing = append(it.Missing, n)
			}
		}
		switch {
		case it.HaveKey && len(it.Missing) == 0:
			it.Action, it.Reason = "skip", "have key"
		case s.Mode == "skip":
			it.Action, it.Reason = "skip", "manual only ("+s.Payment+")"
		case s.Payment != "none" && s.Payment != "unknown":
			it.Action, it.Reason = "skip", "needs payment ("+s.Payment+")"
		case s.Mode == "local":
			it.Action, it.Reason = "skip", "local service: take the key from its dashboard"
		case it.HaveKey:
			it.Action, it.Reason = "todo", "have key, missing "+strings.Join(it.Missing, ",")
		case s.Mode == "existing-account":
			it.Action, it.Reason = "todo", "create a key in the existing account"
		default:
			it.Action, it.Reason = "todo", "sign up + create a key"
		}
		out = append(out, it)
	}
	return out
}

// ── batch queue ─────────────────────────────────────────────────────────────

// QueueItem is one step only the owner can do. It never holds a secret:
// no keys, passwords or codes — only where to go and what to do there.
type QueueItem struct {
	ID      int       `json:"id"`
	Service string    `json:"service"`
	Kind    string    `json:"kind"` // captcha | email-verify | sms | 2fa | tos | other
	URL     string    `json:"url,omitempty"`
	Note    string    `json:"note,omitempty"`
	Created time.Time `json:"created"`
	Done    bool      `json:"done,omitempty"`
}

// QueueKinds are the accepted QueueItem kinds.
var QueueKinds = []string{"captcha", "email-verify", "sms", "2fa", "tos", "other"}

// DefaultQueuePath is $SZMELC_ACCOUNTS_QUEUE, else
// $XDG_STATE_HOME/szmelc/accounts-queue.jsonl (~/.local/state/…).
func DefaultQueuePath() string {
	if p := os.Getenv("SZMELC_ACCOUNTS_QUEUE"); p != "" {
		return p
	}
	base := os.Getenv("XDG_STATE_HOME")
	if base == "" {
		home, _ := os.UserHomeDir()
		base = filepath.Join(home, ".local", "state")
	}
	return filepath.Join(base, "szmelc", "accounts-queue.jsonl")
}

// EnsureQueue creates the queue file (empty) when it does not exist and
// returns how many items it holds.
func EnsureQueue(path string) (int, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return 0, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDONLY, 0o600)
	if err != nil {
		return 0, err
	}
	_ = f.Close()
	items, err := ReadQueue(path)
	return len(items), err
}

// ReadQueue reads every item; a missing file is an empty queue.
func ReadQueue(path string) ([]QueueItem, error) {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []QueueItem
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var it QueueItem
		if err := json.Unmarshal([]byte(line), &it); err != nil {
			return nil, fmt.Errorf("queue %s: %w", path, err)
		}
		out = append(out, it)
	}
	return out, sc.Err()
}

// WriteQueue rewrites the queue atomically (tmp + rename).
func WriteQueue(path string, items []QueueItem) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".accounts-queue-*")
	if err != nil {
		return err
	}
	enc := json.NewEncoder(tmp)
	for _, it := range items {
		if err := enc.Encode(it); err != nil {
			_ = tmp.Close()
			_ = os.Remove(tmp.Name())
			return err
		}
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmp.Name())
		return err
	}
	_ = os.Chmod(tmp.Name(), 0o600)
	return os.Rename(tmp.Name(), path)
}

// AddQueue appends an item (one pending item per service+kind: a second
// add updates the URL and note instead of duplicating).
func AddQueue(path string, it QueueItem) (QueueItem, error) {
	ok := false
	for _, k := range QueueKinds {
		ok = ok || k == it.Kind
	}
	if !ok {
		return it, fmt.Errorf("kind %q: want one of %s", it.Kind, strings.Join(QueueKinds, ", "))
	}
	items, err := ReadQueue(path)
	if err != nil {
		return it, err
	}
	maxID := 0
	for i, x := range items {
		if x.ID > maxID {
			maxID = x.ID
		}
		if !x.Done && x.Service == it.Service && x.Kind == it.Kind {
			items[i].URL, items[i].Note = it.URL, it.Note
			return items[i], WriteQueue(path, items)
		}
	}
	it.ID = maxID + 1
	if it.Created.IsZero() {
		it.Created = time.Now().UTC().Truncate(time.Second)
	}
	return it, WriteQueue(path, append(items, it))
}

// MarkDone marks an item done (id 0 with service set = all of its items).
func MarkDone(path string, id int, service string) (int, error) {
	items, err := ReadQueue(path)
	if err != nil {
		return 0, err
	}
	n := 0
	for i, x := range items {
		if !x.Done && ((id != 0 && x.ID == id) || (id == 0 && service != "" && x.Service == service)) {
			items[i].Done = true
			n++
		}
	}
	if n == 0 {
		return 0, nil
	}
	return n, WriteQueue(path, items)
}

// ── identity ────────────────────────────────────────────────────────────────

// Identity is the owner's sign-up identity. It lives only in local config
// ($SZMELC_ACCOUNTS_EMAIL or ~/.config/szmelc/accounts.yaml), never in the
// repo, and is printed only as set/unset.
type Identity struct {
	Email  string `yaml:"email"`
	Source string `yaml:"-"`
}

// IdentityPath is ~/.config/szmelc/accounts.yaml.
func IdentityPath() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config", "szmelc", "accounts.yaml")
}

// LoadIdentity reads the env first, then the local file.
func LoadIdentity(path string) (Identity, error) {
	if e := strings.TrimSpace(os.Getenv("SZMELC_ACCOUNTS_EMAIL")); e != "" {
		return Identity{Email: e, Source: "env SZMELC_ACCOUNTS_EMAIL"}, nil
	}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return Identity{}, nil
	}
	if err != nil {
		return Identity{}, err
	}
	var id Identity
	if err := yaml.Unmarshal(b, &id); err != nil {
		return Identity{}, fmt.Errorf("%s: %w", path, err)
	}
	id.Email = strings.TrimSpace(id.Email)
	if id.Email != "" {
		id.Source = path
	}
	return id, nil
}
