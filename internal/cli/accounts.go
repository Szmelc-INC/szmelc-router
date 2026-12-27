package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"text/tabwriter"
	"text/template"

	"github.com/spf13/cobra"

	"github.com/Szmelc-INC/szmelc-router/defaults"
	"github.com/Szmelc-INC/szmelc-router/internal/accounts"
	"github.com/Szmelc-INC/szmelc-router/internal/config"
)

var (
	acctOnly     []string
	acctQueue    string
	acctDryRun   bool
	acctAgent    string
	acctPrompt   string
	acctServices string
	acctFromClip bool
	acctForce    bool
	acctQService string
	acctQKind    string
	acctQURL     string
	acctQNote    string
)

var accountsCmd = &cobra.Command{
	Use:   "accounts",
	Short: "Account provisioning: which free-tier services still need a key; run the sign-up agent; owner's batch queue",
	Long: `Plan and run the account-provisioning agent: it signs up for free-tier
LLM API services (one account per service, the owner's own identity, no
payments) and stores each key in the router's secret store. Captchas, SMS,
e-mail codes and 2FA are never solved by the agent: they go to ONE batch
queue the owner works through at the end.

Without a subcommand it lists the services (names only, never values):
whether a key is present (env | store | missing) and what the agent would do.

Subcommands:
  accounts                     the plan: service, key status, action
  accounts run [--dry-run]     walk the plan, start the agent per missing service
  accounts store NAME          store a key (stdin or --from-clipboard), value never printed
  accounts queue               the owner's pending steps (captcha, sms, 2fa, …)
  accounts queue add …         add a step (used by the agent)
  accounts queue done ID       mark a step done (--service S: all of S)
  accounts prompt SERVICE      print the agent's prompt for one service

Identity (local only, never in the repo): $SZMELC_ACCOUNTS_EMAIL or
~/.config/szmelc/accounts.yaml (email: …). Queue file: $SZMELC_ACCOUNTS_QUEUE
or ~/.local/state/szmelc/accounts-queue.jsonl. Agent command:
$SZMELC_ACCOUNTS_AGENT or --agent (default "claude -p"; the prompt goes to
its stdin).

Examples:
  szmelc-router accounts
  szmelc-router accounts run --dry-run
  szmelc-router accounts run --only groq,cerebras
  szmelc-router accounts queue`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		_, items, err := accountsPlan()
		if err != nil {
			return err
		}
		return printPlan(cmd.OutOrStdout(), items)
	},
}

// accountsPlan loads config + services and computes the plan.
func accountsPlan() (*config.Config, []accounts.Item, error) {
	cfg, err := config.Load(pCfgPath)
	if err != nil {
		return nil, nil, fmt.Errorf("config: %w", err)
	}
	svcs, err := loadServices()
	if err != nil {
		return nil, nil, err
	}
	return cfg, accounts.Plan(svcs, keyStatusFunc(cfg), splitList(acctOnly)), nil
}

func loadServices() ([]accounts.Service, error) {
	if acctServices == "" {
		return accounts.Load(nil)
	}
	b, err := os.ReadFile(acctServices)
	if err != nil {
		return nil, err
	}
	return accounts.Load(b)
}

// keyStatusFunc says where a name's value comes from, by name only.
func keyStatusFunc(cfg *config.Config) accounts.KeyStatus {
	store, loaded := map[string]bool{}, map[string]bool{}
	if st := cfg.SecretsState; st != nil {
		for _, n := range st.Loaded {
			store[n], loaded[n] = true, true
		}
		for _, n := range st.Available {
			store[n] = true
		}
	}
	return func(n string) string {
		switch {
		case strings.TrimSpace(os.Getenv(n)) != "" && !loaded[n]:
			return "env"
		case store[n]:
			return "store"
		}
		return "missing"
	}
}

func splitList(in []string) []string {
	var out []string
	for _, s := range in {
		for _, p := range strings.Split(s, ",") {
			if p = strings.TrimSpace(p); p != "" {
				out = append(out, p)
			}
		}
	}
	return out
}

func printPlan(w io.Writer, items []accounts.Item) error {
	if pJSON {
		return json.NewEncoder(w).Encode(map[string]any{"services": items})
	}
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "SERVICE\tKEY\tSTATUS\tMODE\tPHONE\tCAPTCHA\tPAYMENT\tACTION")
	todo := 0
	for _, it := range items {
		if it.Action == "todo" {
			todo++
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s: %s\n", it.Name, it.KeyEnv, it.KeyState,
			it.Mode, it.Phone, it.Captcha, it.Payment, it.Action, it.Reason)
	}
	_ = tw.Flush()
	fmt.Fprintf(w, "\n%d services, %d with a key, %d to do\n", len(items), countHave(items), todo)
	return nil
}

func countHave(items []accounts.Item) int {
	n := 0
	for _, it := range items {
		if it.HaveKey {
			n++
		}
	}
	return n
}

func queuePath() string {
	if acctQueue != "" {
		return acctQueue
	}
	return accounts.DefaultQueuePath()
}

var accountsRunCmd = &cobra.Command{
	Use:   "run",
	Short: "Walk the plan: start the agent for every service still missing a key (--dry-run: only show it)",
	Long: `Walk the services list. Services that already have a key, need a payment,
or are local/manual are skipped. For every other one the agent command is
started with that service's prompt on stdin, one after another. Blocking
steps (captcha, sms, 2fa, …) land in the batch queue; when the run ends it
prints them. Solve them, then run again: it resumes where it stopped.

--dry-run starts nothing: it prints the plan, the store and identity state
(set/unset only) and creates the queue file if it is missing.`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg, items, err := accountsPlan()
		if err != nil {
			return err
		}
		w := cmd.OutOrStdout()
		if err := printPlan(w, items); err != nil {
			return err
		}
		printStoreLine(w, cfg)
		id, err := accounts.LoadIdentity(accounts.IdentityPath())
		if err != nil {
			return err
		}
		if id.Email != "" {
			fmt.Fprintf(w, "identity: email set (%s)\n", tilde(id.Source))
		} else {
			fmt.Fprintln(w, "identity: email unset (set SZMELC_ACCOUNTS_EMAIL or email: in "+tilde(accounts.IdentityPath())+")")
		}
		qp := queuePath()
		n, err := accounts.EnsureQueue(qp)
		if err != nil {
			return fmt.Errorf("queue: %w", err)
		}
		fmt.Fprintf(w, "queue: %s (%d items)\n", tilde(qp), n)
		if acctDryRun {
			fmt.Fprintln(w, "dry run: no agent started, nothing signed up")
			return nil
		}
		if id.Email == "" {
			return errors.New("no sign-up identity: set SZMELC_ACCOUNTS_EMAIL or email: in " + accounts.IdentityPath())
		}
		if len(cfg.Secrets.Set) == 0 {
			return errors.New("secrets.set is not configured: keys would have nowhere to go (see `szmelc-router keys --help`)")
		}
		if strings.TrimSpace(acctAgent) == "" {
			return errors.New("empty agent command")
		}
		tmpl, err := promptTemplate()
		if err != nil {
			return err
		}
		for _, it := range items {
			if it.Action != "todo" {
				continue
			}
			var buf bytes.Buffer
			if err := renderPrompt(&buf, tmpl, it, id.Email); err != nil {
				return err
			}
			fmt.Fprintf(w, "\n── %s: %s\n", it.Name, it.Reason)
			c := exec.CommandContext(cmd.Context(), "sh", "-c", acctAgent)
			c.Stdin, c.Stdout, c.Stderr = &buf, w, cmd.ErrOrStderr()
			c.Env = append(os.Environ(),
				"SZMELC_ACCOUNTS_SERVICE="+it.Name,
				"SZMELC_ACCOUNTS_QUEUE="+qp,
				"SZMELC_ACCOUNTS_EMAIL="+id.Email)
			if err := c.Run(); err != nil {
				fmt.Fprintf(w, "%s: agent: %v (going on)\n", it.Name, err)
			}
		}
		return printQueue(w, qp, false)
	},
}

// promptBin is how the prompt calls this binary: plain "szmelc-router" when
// that is what PATH finds (so allow rules like Bash(szmelc-router accounts:*)
// match), else the absolute path.
func promptBin() string {
	self, err := os.Executable()
	if err != nil {
		return "szmelc-router"
	}
	if p, err := exec.LookPath("szmelc-router"); err == nil {
		a, _ := filepath.EvalSymlinks(p)
		b, _ := filepath.EvalSymlinks(self)
		if a != "" && a == b {
			return "szmelc-router"
		}
	}
	return self
}

// tilde shortens the home directory to ~ in printed paths.
func tilde(p string) string {
	if home, err := os.UserHomeDir(); err == nil && home != "" && strings.HasPrefix(p, home+string(os.PathSeparator)) {
		return "~" + p[len(home):]
	}
	return p
}

func promptTemplate() (*template.Template, error) {
	src := defaults.AccountsPrompt
	if acctPrompt != "" {
		b, err := os.ReadFile(acctPrompt)
		if err != nil {
			return nil, err
		}
		src = b
	}
	return template.New("prompt").Parse(string(src))
}

func renderPrompt(w io.Writer, t *template.Template, it accounts.Item, email string) error {
	bin := promptBin()
	return t.Execute(w, map[string]any{"Service": it.Service, "Reason": it.Reason, "Email": email, "Bin": bin})
}

var accountsPromptCmd = &cobra.Command{
	Use:   "prompt SERVICE",
	Short: "Print the agent's prompt for one service (the email shows as <email> unless set)",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		acctOnly = []string{args[0]}
		_, items, err := accountsPlan()
		if err != nil {
			return err
		}
		if len(items) == 0 {
			return fmt.Errorf("unknown service %q", args[0])
		}
		tmpl, err := promptTemplate()
		if err != nil {
			return err
		}
		id, _ := accounts.LoadIdentity(accounts.IdentityPath())
		email := id.Email
		if email == "" {
			email = "<email>"
		}
		return renderPrompt(cmd.OutOrStdout(), tmpl, items[0], email)
	},
}

// readClipboard returns the clipboard text; clearClipboard empties it.
// Variables so tests can replace them.
var (
	readClipboard = func() ([]byte, error) {
		if os.Getenv("WAYLAND_DISPLAY") != "" {
			return exec.Command("wl-paste", "--no-newline").Output()
		}
		return exec.Command("xclip", "-o", "-selection", "clipboard").Output()
	}
	clearClipboard = func() {
		if os.Getenv("WAYLAND_DISPLAY") != "" {
			_ = exec.Command("wl-copy", "--clear").Run()
			return
		}
		c := exec.Command("xclip", "-selection", "clipboard")
		c.Stdin = strings.NewReader("")
		_ = c.Run()
	}
)

var accountsStoreCmd = &cobra.Command{
	Use:   "store NAME",
	Short: "Store a service's key in the secret store (stdin or --from-clipboard); prints only the name",
	Long: `Store the value of NAME (a key_env or extra_env name from the services list)
through the config's secrets.set command. The value comes from stdin, or
with --from-clipboard from the clipboard (then the clipboard is cleared), so
an agent can press the page's Copy button and never see the key. The value
is checked against the service's key format first (--force skips that) and
is never printed. A stored key marks that service's queue items done.`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		name := args[0]
		svcs, err := loadServices()
		if err != nil {
			return err
		}
		svc, ok := accounts.ForEnvName(svcs, name)
		if !ok {
			return fmt.Errorf("%s is not a key name of any service in the list", name)
		}
		cfg, err := loadSecretsOnly()
		if err != nil {
			return err
		}
		if len(cfg.Secrets.Set) == 0 {
			return errors.New("secrets.set is not configured (see `szmelc-router keys --help`)")
		}
		var raw []byte
		if acctFromClip {
			raw, err = readClipboard()
			if err != nil {
				return fmt.Errorf("clipboard: %w", err)
			}
		} else {
			raw, err = io.ReadAll(io.LimitReader(cmd.InOrStdin(), 64<<10))
			if err != nil {
				return err
			}
		}
		val := strings.TrimSpace(string(raw))
		if err := svc.CheckKey(name, val); err != nil && !acctForce {
			return fmt.Errorf("%s not stored: %w", name, err)
		}
		if err := config.RunSecretsCmd(cfg.Secrets.Set, name, []byte(val)); err != nil {
			return fmt.Errorf("store %s: %w", name, err)
		}
		if acctFromClip {
			clearClipboard()
		}
		fmt.Fprintf(cmd.OutOrStdout(), "stored %s for %s\n", name, svc.Name)
		wanted := false
		for _, n := range cfg.WantedSecretNames() {
			wanted = wanted || n == name
		}
		if !wanted {
			fmt.Fprintf(cmd.ErrOrStderr(), "note: the router does not load %s from the store yet: add it to secrets.names in the config\n", name)
		}
		if name == svc.StoreName() {
			_, _ = accounts.MarkDone(queuePath(), 0, svc.Name)
		}
		return nil
	},
}

var accountsQueueCmd = &cobra.Command{
	Use:   "queue",
	Short: "The owner's batch of pending steps (captcha, sms, e-mail, 2fa, ToS)",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		return printQueue(cmd.OutOrStdout(), queuePath(), true)
	},
}

func printQueue(w io.Writer, path string, all bool) error {
	items, err := accounts.ReadQueue(path)
	if err != nil {
		return err
	}
	var pending []accounts.QueueItem
	for _, it := range items {
		if all || !it.Done {
			pending = append(pending, it)
		}
	}
	if pJSON {
		return json.NewEncoder(w).Encode(map[string]any{"queue": path, "items": pending})
	}
	open := 0
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "ID\tSERVICE\tKIND\tSTATE\tURL\tNOTE")
	for _, it := range pending {
		st := "pending"
		if it.Done {
			st = "done"
		} else {
			open++
		}
		fmt.Fprintf(tw, "%d\t%s\t%s\t%s\t%s\t%s\n", it.ID, it.Service, it.Kind, st, it.URL, it.Note)
	}
	_ = tw.Flush()
	fmt.Fprintf(w, "\n%d pending (%s). Do them all, then `szmelc-router accounts run` again.\n", open, path)
	return nil
}

var accountsQueueAddCmd = &cobra.Command{
	Use:   "add",
	Short: "Add a pending step for the owner (no secrets: where to go and what to do)",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		if acctQService == "" || acctQKind == "" {
			return errors.New("--service and --kind are required")
		}
		it, err := accounts.AddQueue(queuePath(), accounts.QueueItem{
			Service: acctQService, Kind: acctQKind, URL: acctQURL, Note: acctQNote,
		})
		if err != nil {
			return err
		}
		fmt.Fprintf(cmd.OutOrStdout(), "queued #%d %s %s\n", it.ID, it.Service, it.Kind)
		return nil
	},
}

var accountsQueueDoneCmd = &cobra.Command{
	Use:   "done [ID]",
	Short: "Mark a step done (or every step of --service S)",
	Args:  cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		id := 0
		if len(args) == 1 {
			if _, err := fmt.Sscanf(args[0], "%d", &id); err != nil || id <= 0 {
				return fmt.Errorf("bad id %q", args[0])
			}
		} else if acctQService == "" {
			return errors.New("give an ID or --service")
		}
		n, err := accounts.MarkDone(queuePath(), id, acctQService)
		if err != nil {
			return err
		}
		fmt.Fprintf(cmd.OutOrStdout(), "%d marked done\n", n)
		return nil
	},
}

func init() {
	defAgent := os.Getenv("SZMELC_ACCOUNTS_AGENT")
	if defAgent == "" {
		defAgent = "claude -p"
	}
	accountsCmd.PersistentFlags().StringSliceVar(&acctOnly, "only", nil, "only these services (comma-separated)")
	accountsCmd.PersistentFlags().StringVar(&acctQueue, "queue", "", "batch queue file (default $SZMELC_ACCOUNTS_QUEUE or ~/.local/state/szmelc/accounts-queue.jsonl)")
	accountsCmd.PersistentFlags().StringVar(&acctServices, "services", "", "services list YAML (default: the built-in defaults/accounts.yaml)")
	accountsRunCmd.Flags().BoolVar(&acctDryRun, "dry-run", false, "show the plan and create the queue file; start no agent")
	accountsRunCmd.Flags().StringVar(&acctAgent, "agent", defAgent, "agent command, run by sh -c (prompt on stdin)")
	accountsRunCmd.Flags().StringVar(&acctPrompt, "prompt", "", "prompt template file (default: the built-in one)")
	accountsPromptCmd.Flags().StringVar(&acctPrompt, "prompt", "", "prompt template file (default: the built-in one)")
	accountsStoreCmd.Flags().BoolVar(&acctFromClip, "from-clipboard", false, "read the value from the clipboard, then clear it")
	accountsStoreCmd.Flags().BoolVar(&acctForce, "force", false, "store even when the value does not match the key format")
	accountsQueueAddCmd.Flags().StringVar(&acctQService, "service", "", "service name")
	accountsQueueAddCmd.Flags().StringVar(&acctQKind, "kind", "", "captcha | email-verify | sms | 2fa | tos | other")
	accountsQueueAddCmd.Flags().StringVar(&acctQURL, "url", "", "page where the step is")
	accountsQueueAddCmd.Flags().StringVar(&acctQNote, "note", "", "what to do there (never a secret)")
	accountsQueueDoneCmd.Flags().StringVar(&acctQService, "service", "", "mark every pending step of this service done")
	accountsQueueCmd.AddCommand(accountsQueueAddCmd, accountsQueueDoneCmd)
	accountsCmd.AddCommand(accountsRunCmd, accountsStoreCmd, accountsQueueCmd, accountsPromptCmd)
	rootCmd.AddCommand(accountsCmd)
}
