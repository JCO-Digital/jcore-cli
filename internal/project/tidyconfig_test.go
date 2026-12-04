package project

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/viper"
)

func moveStrings(moves []ConfigMove) []string {
	var out []string
	for _, m := range moves {
		out = append(out, m.String())
	}
	return out
}

// Removing defaults.toml names the template in jcore.toml and keeps every
// value that differs from the template's built-in defaults, including one
// the old file left unset; removing env-values.toml keeps its changed
// values as settings, and its extra ones in [env].
func TestConfigMoves(t *testing.T) {
	viper.Reset()
	t.Cleanup(viper.Reset)
	dir := t.TempDir()
	writeProjectFile(t, dir, "jcore.toml", `projectName = "demo" # the name
pluginLocal = ["query-monitor"]

[branch-staging]
remoteHost = "staging@example.org"
`, false)
	// A jcore3 defaults.toml from before pluginGit = ["lohko"], with its own
	// pluginExclude, a pluginLocal jcore.toml overrides anyway, and a branch
	// table.
	writeProjectFile(t, dir, "defaults.toml", `template = "jcore3"
theme = "jcore-ilme"
wpImage = "jcodigi/wordpress:8.2"
pluginLocal = ["loco-translate", "pattern-manager"]
pluginExclude = ["coming-soon"]
dbExclude = ["relevanssi", "relevanssi_log", "redirection_logs", "redirection_404"]
remoteDomain = "localhost"
localDomain = "localhost"
wpDebug = true
wpDebugLog = false
wpDebugDisplay = true

["branch-feat/x"]
remoteDomain = "x.example.org"
`, false)
	writeProjectFile(t, dir, "env-values.toml", `projectPath = "/project"
webroot = "/srv/www"
dbPrefix = "wp_"
wpDbPassword = "secret"
wpAdminEmail = "developer@jco.fi"
stagingDomain = "demo.dev.example.org"
`, false)

	files := []ObsoleteFile{{Path: "defaults.toml"}, {Path: "env-values.toml"}}
	moves, err := ConfigMoves(dir, files)
	if err != nil {
		t.Fatal(err)
	}
	// dbPrefix doesn't move: the built-in jcore3 defaults set it to its
	// schema default.
	want := []string{
		`template = "jcore3"`,
		`pluginExclude = ["coming-soon"]`,
		`pluginGit = []`, // the old file didn't have lohko
		`wpImage = "jcodigi/wordpress:8.2"`,
		`["branch-feat/x"] remoteDomain = "x.example.org"`,
		`[env] stagingDomain = "demo.dev.example.org"`,
		`[env] webroot = "/srv/www"`,
		`wpDbPassword = "secret"`,
	}
	if got := moveStrings(moves); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("ConfigMoves() =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}

	if err := RemoveObsoleteFiles(dir, files); err != nil {
		t.Fatal(err)
	}
	content, _ := os.ReadFile(filepath.Join(dir, "jcore.toml"))
	wantFile := `projectName = "demo" # the name
pluginLocal = ["query-monitor"]
template = "jcore3"
pluginExclude = ["coming-soon"]
pluginGit = []
wpImage = "jcodigi/wordpress:8.2"
wpDbPassword = "secret"

[branch-staging]
remoteHost = "staging@example.org"

["branch-feat/x"]
remoteDomain = "x.example.org"

[env]
stagingDomain = "demo.dev.example.org"
webroot = "/srv/www"
`
	if string(content) != wantFile {
		t.Errorf("jcore.toml =\n%s\nwant\n%s", content, wantFile)
	}
	for _, f := range []string{"defaults.toml", "env-values.toml"} {
		if fileExists(dir, f) {
			t.Errorf("%s still exists", f)
		}
	}
}

// A value jcore.toml already sets doesn't move: it wins either way. Nor
// does a setting configured elsewhere, which wins over env-values.toml.
func TestConfigMoves_AlreadySet(t *testing.T) {
	viper.Reset()
	t.Cleanup(viper.Reset)
	dir := t.TempDir()
	writeProjectFile(t, dir, "jcore.toml", "template = \"jcore2\"\nwpImage = \"mine\"\n\n[env]\nSTAGING_DOMAIN = \"kept\"\n", false)
	writeProjectFile(t, dir, "defaults.toml", "template = \"jcore2\"\nwpImage = \"jcodigi/wordpress:8.2\"\n", false)
	writeProjectFile(t, dir, "env-values.toml", "stagingDomain = \"old\"\nwpDbName = \"other\"\n", false)
	viper.Set("wpDbName", "configured")

	moves, err := ConfigMoves(dir, []ObsoleteFile{{Path: "defaults.toml"}, {Path: "env-values.toml"}})
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range moves {
		if m.Key == "wpImage" || m.Key == "template" || m.Key == "stagingDomain" || m.Key == "wpDbName" {
			t.Errorf("%s moves, want it left out", m)
		}
	}
}

func TestInsertConfigMoves(t *testing.T) {
	cases := []struct {
		name, content, want string
		moves               []ConfigMove
	}{
		{
			name:    "empty file",
			content: "",
			moves:   []ConfigMove{{Key: "template", Value: "blank"}, {Env: true, Key: "a", Value: "b"}},
			want:    "template = \"blank\"\n\n[env]\na = \"b\"\n",
		},
		{
			name:    "only tables",
			content: "[branch-main]\nremoteHost = \"x\"\n",
			moves:   []ConfigMove{{Key: "wpDebug", Value: false}},
			want:    "wpDebug = false\n[branch-main]\nremoteHost = \"x\"\n",
		},
		{
			name:    "into an existing quoted table",
			content: "a = 1\n\n[\"branch-feat/x\"] # comment\nb = 2\n\n[env]\nc = \"d\"\n",
			moves:   []ConfigMove{{Branch: "feat/x", Key: "e", Value: []string{"f"}}, {Env: true, Key: "g", Value: "h\"i"}},
			want:    "a = 1\n\n[\"branch-feat/x\"] # comment\nb = 2\ne = [\"f\"]\n\n[env]\nc = \"d\"\ng = \"h\\\"i\"\n",
		},
	}
	for _, c := range cases {
		got, err := insertConfigMoves(c.content, c.moves)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if got != c.want {
			t.Errorf("%s: insertConfigMoves() =\n%s\nwant\n%s", c.name, got, c.want)
		}
	}
}
