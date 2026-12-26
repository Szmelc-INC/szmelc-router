package cli

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"text/tabwriter"

	"github.com/charmbracelet/x/term"
	"github.com/spf13/cobra"

	"github.com/Szmelc-INC/szmelc-router/internal/config"
)

// keyRow is one env name the router reads a key from. Names only: no
// value, prefix or hash of a value is ever printed.
type keyRow struct {
	Name      string   `json:"name"`
	Providers []string `json:"providers"`
	// Status: env (set by the caller's environment), store (loaded from
	// the secret store), missing.
	Status string `json:"status"`
	// InStore: the secret store holds this name (even when env won).
	InStore bool `json:"in_store"`
}

var keysCmd = &cobra.Command{
	Use:   "keys",
	Short: "API keys: which names each provider reads, where they come from (env / secret store), set/rm in the store",
	Long: `Show and manage the API keys the router uses — names only, values are
never printed.

Keys are read from environment variables (a provider's key_env). With a
secrets block in the config, the router also reads them at startup from an
external secret store (GNOME keyring, pass, …) and fills every unset name;
the environment always wins. Nothing is copied to disk.

  secrets:
    command: [secret-tool, lookup, service, szmelc-env, item, bundle]
    set:     [szenv, set, "{name}"]   # value on stdin
    remove:  [szenv, rm, "{name}"]

Subcommands:
  keys            list key names: providers, status (env | store | missing)
  keys store      names the secret store holds and which of them were loaded
  keys set NAME   store a value (read from stdin, hidden when a terminal)
  keys rm NAME    remove a name from the store

Examples:
  szmelc-router keys
  szmelc-router keys --missing
  printf %s "$NEW" | szmelc-router keys set GROQ_API_KEY
  szmelc-router --json keys`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg, err := config.Load(pCfgPath)
		if err != nil {
			return fmt.Errorf("config: %w", err)
		}
		rows := keyRows(cfg)
		if keysOnlyMissing {
			out := rows[:0]
			for _, r := range rows {
				if r.Status == "missing" {
					out = append(out, r)
				}
			}
			rows = out
		}
		w := cmd.OutOrStdout()
		if pJSON {
			return json.NewEncoder(w).Encode(map[string]any{"keys": rows, "store": cfg.SecretsState})
		}
		tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
		fmt.Fprintln(tw, "NAME\tSTATUS\tIN STORE\tPROVIDERS")
		for _, r := range rows {
			in := "-"
			if r.InStore {
				in = "yes"
			}
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", r.Name, r.Status, in, strings.Join(r.Providers, ","))
		}
		_ = tw.Flush()
		printStoreLine(w, cfg)
		return nil
	},
}

var keysOnlyMissing bool

func printStoreLine(w io.Writer, cfg *config.Config) {
	st := cfg.SecretsState
	switch {
	case len(cfg.Secrets.Command) == 0:
		fmt.Fprintln(w, "\nstore: not configured (keys come from the environment only; see `szmelc-router keys --help`)")
	case st == nil:
		fmt.Fprintln(w, "\nstore: configured but not read (FREELLM_SECRETS=0)")
	case st.Err != "":
		fmt.Fprintf(w, "\nstore: error: %s\n", st.Err)
	default:
		fmt.Fprintf(w, "\nstore: %s — %d names, %d loaded, %d shadowed by env\n",
			cfg.Secrets.Command[0], len(st.Available), len(st.Loaded), len(st.Shadowed))
	}
}

func keyRows(cfg *config.Config) []keyRow {
	byName := map[string][]string{}
	for _, p := range cfg.Providers {
		for _, n := range strings.Split(p.KeyEnv, "|") {
			if n = strings.TrimSpace(n); n != "" {
				byName[n] = append(byName[n], p.Name)
			}
		}
	}
	for _, n := range cfg.WantedSecretNames() {
		if _, ok := byName[n]; !ok {
			byName[n] = nil
		}
	}
	for _, n := range []string{"FREELLM_API_KEY", "FREELLMAPI_LICENSE_KEY"} {
		if ps, ok := byName[n]; ok && len(ps) == 0 {
			byName[n] = []string{"live"}
		}
	}
	loaded, inStore := map[string]bool{}, map[string]bool{}
	if st := cfg.SecretsState; st != nil {
		for _, n := range st.Loaded {
			loaded[n] = true
		}
		for _, n := range st.Available {
			inStore[n] = true
		}
	}
	rows := make([]keyRow, 0, len(byName))
	for n, ps := range byName {
		r := keyRow{Name: n, Providers: ps, InStore: inStore[n], Status: "missing"}
		switch {
		case loaded[n]:
			r.Status = "store"
		case strings.TrimSpace(os.Getenv(n)) != "":
			r.Status = "env"
		}
		sort.Strings(r.Providers)
		rows = append(rows, r)
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Name < rows[j].Name })
	return rows
}

var keysStoreCmd = &cobra.Command{
	Use:   "store",
	Short: "Names the secret store holds (values never shown) and which were loaded",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg, err := config.Load(pCfgPath)
		if err != nil {
			return fmt.Errorf("config: %w", err)
		}
		st := cfg.SecretsState
		w := cmd.OutOrStdout()
		if pJSON {
			return json.NewEncoder(w).Encode(st)
		}
		if st == nil || st.Err != "" {
			printStoreLine(w, cfg)
			return nil
		}
		loaded, shadowed := map[string]bool{}, map[string]bool{}
		for _, n := range st.Loaded {
			loaded[n] = true
		}
		for _, n := range st.Shadowed {
			shadowed[n] = true
		}
		tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
		fmt.Fprintln(tw, "NAME\tUSE")
		for _, n := range st.Available {
			use := "not used by the router"
			switch {
			case loaded[n]:
				use = "loaded"
			case shadowed[n]:
				use = "used, env wins"
			}
			fmt.Fprintf(tw, "%s\t%s\n", n, use)
		}
		_ = tw.Flush()
		printStoreLine(w, cfg)
		return nil
	},
}

var keysSetCmd = &cobra.Command{
	Use:   "set NAME",
	Short: "Store a key in the secret store (value from stdin; hidden prompt on a terminal)",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		name := args[0]
		if !validName(name) {
			return fmt.Errorf("invalid env name %q", name)
		}
		cfg, err := loadSecretsOnly()
		if err != nil {
			return err
		}
		if len(cfg.Secrets.Set) == 0 {
			return fmt.Errorf("secrets.set is not configured (see `szmelc-router keys --help`)")
		}
		val, err := readSecretValue(cmd, name)
		if err != nil {
			return err
		}
		if val == "" {
			return fmt.Errorf("empty value, nothing stored")
		}
		if err := config.RunSecretsCmd(cfg.Secrets.Set, name, []byte(val)); err != nil {
			return fmt.Errorf("store %s: %w", name, err)
		}
		fmt.Fprintf(cmd.OutOrStdout(), "stored %s (new router processes pick it up)\n", name)
		return nil
	},
}

var keysRmCmd = &cobra.Command{
	Use:   "rm NAME",
	Short: "Remove a key from the secret store",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		name := args[0]
		if !validName(name) {
			return fmt.Errorf("invalid env name %q", name)
		}
		cfg, err := loadSecretsOnly()
		if err != nil {
			return err
		}
		if len(cfg.Secrets.Remove) == 0 {
			return fmt.Errorf("secrets.remove is not configured (see `szmelc-router keys --help`)")
		}
		if err := config.RunSecretsCmd(cfg.Secrets.Remove, name, nil); err != nil {
			return fmt.Errorf("remove %s: %w", name, err)
		}
		fmt.Fprintf(cmd.OutOrStdout(), "removed %s\n", name)
		return nil
	},
}

// loadSecretsOnly loads the config without reading the store (set/rm do
// not need the values in this process).
func loadSecretsOnly() (*config.Config, error) {
	old, had := os.LookupEnv("FREELLM_SECRETS")
	_ = os.Setenv("FREELLM_SECRETS", "0")
	defer func() {
		if had {
			_ = os.Setenv("FREELLM_SECRETS", old)
		} else {
			_ = os.Unsetenv("FREELLM_SECRETS")
		}
	}()
	cfg, err := config.Load(pCfgPath)
	if err != nil {
		return nil, fmt.Errorf("config: %w", err)
	}
	return cfg, nil
}

func readSecretValue(cmd *cobra.Command, name string) (string, error) {
	in := cmd.InOrStdin()
	if f, ok := in.(*os.File); ok && term.IsTerminal(f.Fd()) {
		fmt.Fprintf(cmd.ErrOrStderr(), "%s (hidden): ", name)
		b, err := term.ReadPassword(f.Fd())
		fmt.Fprintln(cmd.ErrOrStderr())
		if err != nil {
			return "", err
		}
		return strings.TrimSpace(string(b)), nil
	}
	b, err := io.ReadAll(bufio.NewReader(io.LimitReader(in, 64<<10)))
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(b)), nil
}

func validName(n string) bool {
	if n == "" {
		return false
	}
	for i, r := range n {
		ok := r == '_' || (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') || (i > 0 && r >= '0' && r <= '9')
		if !ok {
			return false
		}
	}
	return true
}

func init() {
	keysCmd.Flags().BoolVar(&keysOnlyMissing, "missing", false, "only names with no key")
	keysCmd.AddCommand(keysStoreCmd, keysSetCmd, keysRmCmd)
	rootCmd.AddCommand(keysCmd)
}
