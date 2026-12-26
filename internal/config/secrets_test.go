package config

import (
	"os"
	"strings"
	"testing"
)

func TestParseSecrets(t *testing.T) {
	in := strings.Join([]string{
		"# comment",
		"",
		`export A_KEY="dq\"v"`,
		`export B_KEY='sq'\''v'`,
		`C_KEY=bare # note`,
		`export 1BAD=x`,
		`junk line`,
	}, "\n")
	got := ParseSecrets(in)
	want := map[string]string{"A_KEY": `dq"v`, "B_KEY": "sq'v", "C_KEY": "bare"}
	if len(got) != len(want) {
		t.Fatalf("got %d names, want %d: %v", len(got), len(want), keysOf(got))
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s: wrong value", k)
		}
	}
}

func keysOf(m map[string]string) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	return out
}

func TestLoadSecretsEnvWins(t *testing.T) {
	t.Setenv("TSEC_ONE", "")
	os.Unsetenv("TSEC_ONE")
	t.Setenv("TSEC_TWO", "from-env")
	c := &Config{
		Providers: []Provider{{Name: "p1", KeyEnv: "TSEC_ONE|TSEC_TWO"}},
		Secrets: SecretsConfig{Command: []string{"sh", "-c",
			`printf 'export TSEC_ONE="s1"\nexport TSEC_TWO="s2"\nexport TSEC_OTHER="x"\n'`}},
	}
	st := loadSecrets(c)
	if st.Err != "" {
		t.Fatal(st.Err)
	}
	if os.Getenv("TSEC_ONE") != "s1" {
		t.Error("TSEC_ONE not loaded from store")
	}
	if os.Getenv("TSEC_TWO") != "from-env" {
		t.Error("env must win over the store")
	}
	if _, set := os.LookupEnv("TSEC_OTHER"); set {
		t.Error("unwanted name exported")
	}
	if strings.Join(st.Loaded, ",") != "TSEC_ONE" || strings.Join(st.Shadowed, ",") != "TSEC_TWO" {
		t.Errorf("state: loaded=%v shadowed=%v", st.Loaded, st.Shadowed)
	}
	if len(st.Available) != 3 {
		t.Errorf("available=%v", st.Available)
	}
	os.Unsetenv("TSEC_ONE")
}

func TestReadSecretsErrorHidesOutput(t *testing.T) {
	_, err := ReadSecrets(SecretsConfig{Command: []string{"sh", "-c", "echo SECRETVALUE; exit 3"}})
	if err == nil || strings.Contains(err.Error(), "SECRETVALUE") {
		t.Fatalf("err=%v", err)
	}
}

func TestMergeSecrets(t *testing.T) {
	m := mergeSecrets(SecretsConfig{Names: []string{"A"}}, SecretsConfig{Command: []string{"x"}, Names: []string{"B"}})
	if m.Command[0] != "x" || len(m.Names) != 2 {
		t.Fatalf("%+v", m)
	}
}
