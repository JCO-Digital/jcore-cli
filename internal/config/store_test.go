package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestGetConfigPath(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	globalPath, err := GetConfigPath(ScopeGlobal, "")
	if err != nil {
		t.Fatalf("GetConfigPath(Global, \"\") error = %v", err)
	}
	if !filepath.IsAbs(globalPath) {
		t.Fatalf("global path %q is not absolute", globalPath)
	}

	// Global must not depend on the current working directory.
	origWD, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(origWD)
	if err := os.Chdir(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	globalPath2, err := GetConfigPath(ScopeGlobal, "")
	if err != nil {
		t.Fatalf("GetConfigPath(Global, \"\") error = %v", err)
	}
	if globalPath != globalPath2 {
		t.Fatalf("global path changed with cwd: %q vs %q", globalPath, globalPath2)
	}

	root := "/some/project/root"
	projectPath, err := GetConfigPath(ScopeProject, root)
	if err != nil {
		t.Fatalf("GetConfigPath(Project, root) error = %v", err)
	}
	if want := filepath.Join(root, ProjectConfigName); projectPath != want {
		t.Fatalf("project path = %q, want %q", projectPath, want)
	}

	localPath, err := GetConfigPath(ScopeLocal, root)
	if err != nil {
		t.Fatalf("GetConfigPath(Local, root) error = %v", err)
	}
	if want := filepath.Join(root, LocalConfigName); localPath != want {
		t.Fatalf("local path = %q, want %q", localPath, want)
	}

	if _, err := GetConfigPath(ScopeProject, ""); err == nil {
		t.Fatal("expected error resolving Project scope with no project root")
	}
	if _, err := GetConfigPath(ScopeLocal, ""); err == nil {
		t.Fatal("expected error resolving Local scope with no project root")
	}
}

// TestStoreReadsPreExistingLowercasedKeys reproduces a real jcore.toml that
// was corrupted by a pre-Store version of `config set`, which wrote through
// viper and so silently lower-cased every key on save. Store must still be
// able to find these values (case-insensitively), and Save must write them
// back out in their correct case.
func TestStoreReadsPreExistingLowercasedKeys(t *testing.T) {
	root := t.TempDir()
	corrupted := `dbprefix = '7q3_'
domains = ['kehitys.localhost']
localdomain = 'kehitys.localhost'
mode = 'bg'
pluginexclude = ['ruudukko']
plugingit = ['lohko', 'jcore-portti']
plugininstall = 'remote'
projectname = 'kehitys'
remotedomain = 'kehitys.jcore.fi'
remotehost = 'kehitys@vs.bojaco.com'
remotepath = 'files'
theme = 'ilme'
wpimage = 'jcodigi/wordpress:8.4'

[branch-testing]
remotedomain = 'stagingtest.jcore.fi'
remotehost = 'staging@vs.bojaco.com'
`
	if err := os.WriteFile(filepath.Join(root, ProjectConfigName), []byte(corrupted), 0644); err != nil {
		t.Fatal(err)
	}

	store, err := OpenStore(ScopeProject, root, "")
	if err != nil {
		t.Fatalf("OpenStore error = %v", err)
	}

	cases := map[string]any{
		"dbPrefix":      "7q3_",
		"localDomain":   "kehitys.localhost",
		"pluginInstall": "remote",
		"projectName":   "kehitys",
		"remoteDomain":  "kehitys.jcore.fi",
		"remoteHost":    "kehitys@vs.bojaco.com",
		"remotePath":    "files",
		"wpImage":       "jcodigi/wordpress:8.4",
	}
	for key, want := range cases {
		got, ok := store.Get(key)
		if !ok || got != want {
			t.Errorf("Get(%q) = %#v, %v, want %#v, true", key, got, ok, want)
		}
	}

	// Any edit rewrites the whole file, self-healing every key's casing.
	if err := store.Set("theme", "updated"); err != nil {
		t.Fatalf("Set error = %v", err)
	}
	if err := store.Save(); err != nil {
		t.Fatalf("Save error = %v", err)
	}

	raw, err := os.ReadFile(filepath.Join(root, ProjectConfigName))
	if err != nil {
		t.Fatal(err)
	}
	content := string(raw)
	if strings.Contains(content, "wpimage") || strings.Contains(content, "projectname") {
		t.Fatalf("expected lower-cased keys to be healed on save, got:\n%s", content)
	}
	if !strings.Contains(content, "wpImage") || !strings.Contains(content, "projectName") {
		t.Fatalf("expected correctly-cased keys after save, got:\n%s", content)
	}
}

func TestStorePreservesKeyCasing(t *testing.T) {
	root := t.TempDir()

	store, err := OpenStore(ScopeProject, root, "")
	if err != nil {
		t.Fatalf("OpenStore error = %v", err)
	}
	if err := store.Set("projectName", "demo"); err != nil {
		t.Fatalf("Set error = %v", err)
	}
	if err := store.Set("wpDbPassword", "secret"); err != nil {
		t.Fatalf("Set error = %v", err)
	}
	if err := store.Save(); err != nil {
		t.Fatalf("Save error = %v", err)
	}

	raw, err := os.ReadFile(filepath.Join(root, ProjectConfigName))
	if err != nil {
		t.Fatalf("reading saved file: %v", err)
	}
	content := string(raw)
	if !strings.Contains(content, "projectName") {
		t.Fatalf("expected camelCase key %q preserved in file, got:\n%s", "projectName", content)
	}
	if !strings.Contains(content, "wpDbPassword") {
		t.Fatalf("expected camelCase key %q preserved in file, got:\n%s", "wpDbPassword", content)
	}
	if strings.Contains(content, "projectname") || strings.Contains(content, "wpdbpassword") {
		t.Fatalf("keys were lower-cased on save, got:\n%s", content)
	}
}

func TestStoreTypeCoercion(t *testing.T) {
	root := t.TempDir()

	store, err := OpenStore(ScopeProject, root, "")
	if err != nil {
		t.Fatalf("OpenStore error = %v", err)
	}
	if err := store.Set("debug", "true"); err != nil {
		t.Fatalf("Set error = %v", err)
	}
	if err := store.Set("logLevel", "5"); err != nil {
		t.Fatalf("Set error = %v", err)
	}
	if err := store.Set("domains", "a.test, b.test"); err != nil {
		t.Fatalf("Set error = %v", err)
	}
	if err := store.Save(); err != nil {
		t.Fatalf("Save error = %v", err)
	}

	reloaded, err := OpenStore(ScopeProject, root, "")
	if err != nil {
		t.Fatalf("OpenStore (reload) error = %v", err)
	}

	debug, ok := reloaded.Get("debug")
	if !ok {
		t.Fatal("expected debug to be set")
	}
	if b, ok := debug.(bool); !ok || !b {
		t.Fatalf("debug = %#v (%T), want bool true", debug, debug)
	}

	logLevel, ok := reloaded.Get("logLevel")
	if !ok {
		t.Fatal("expected logLevel to be set")
	}
	if i, ok := logLevel.(int); !ok || i != 5 {
		t.Fatalf("logLevel = %#v (%T), want int 5", logLevel, logLevel)
	}

	domains, ok := reloaded.Get("domains")
	if !ok {
		t.Fatal("expected domains to be set")
	}
	slice, ok := domains.([]string)
	if !ok || len(slice) != 2 || slice[0] != "a.test" || slice[1] != "b.test" {
		t.Fatalf("domains = %#v, want [a.test b.test]", domains)
	}
}

// TestStoreTypeCoercion_BoolAcceptsLegacyTruthyStrings mirrors the legacy
// TypeScript CLI's parseBoolean, which never errors and accepts a wider set
// of case-insensitive truthy strings than strconv.ParseBool. Anything not
// on that list (typos included) is false, not an error.
func TestStoreTypeCoercion_BoolAcceptsLegacyTruthyStrings(t *testing.T) {
	root := t.TempDir()

	cases := map[string]bool{
		"true": true, "True": true, "TRUE": true,
		"yes": true, "on": true, "y": true, "t": true, "1": true,
		"false": false, "no": false, "off": false, "n": false, "0": false,
		"typo": false, "": false,
	}

	for input, want := range cases {
		store, err := OpenStore(ScopeProject, root, "")
		if err != nil {
			t.Fatalf("OpenStore error = %v", err)
		}
		if err := store.Set("debug", input); err != nil {
			t.Fatalf("Set(%q) unexpected error = %v (parseBoolean must never error)", input, err)
		}
		got, _ := store.Get("debug")
		if got != want {
			t.Errorf("Set(%q) -> debug = %#v, want %v", input, got, want)
		}
	}
}

func TestStoreUnset(t *testing.T) {
	root := t.TempDir()

	store, err := OpenStore(ScopeProject, root, "")
	if err != nil {
		t.Fatalf("OpenStore error = %v", err)
	}
	_ = store.Set("projectName", "demo")
	_ = store.Set("theme", "jcore-ilme")
	_ = store.Set("branch", "main")
	if err := store.Save(); err != nil {
		t.Fatalf("Save error = %v", err)
	}

	reloaded, err := OpenStore(ScopeProject, root, "")
	if err != nil {
		t.Fatalf("OpenStore (reload) error = %v", err)
	}
	if err := reloaded.Unset("theme"); err != nil {
		t.Fatalf("Unset error = %v", err)
	}
	if err := reloaded.Save(); err != nil {
		t.Fatalf("Save error = %v", err)
	}

	final, err := OpenStore(ScopeProject, root, "")
	if err != nil {
		t.Fatalf("OpenStore (final) error = %v", err)
	}
	if _, ok := final.Get("theme"); ok {
		t.Fatal("expected theme to be removed")
	}
	if v, ok := final.Get("projectName"); !ok || v != "demo" {
		t.Fatalf("projectName = %#v, %v, want demo, true", v, ok)
	}
	if v, ok := final.Get("branch"); !ok || v != "main" {
		t.Fatalf("branch = %#v, %v, want main, true", v, ok)
	}
}

func TestResolvePrecedence(t *testing.T) {
	root := t.TempDir()
	t.Setenv("HOME", t.TempDir())

	const key = "wpImage" // a shared setting, allowed in every scope

	// The global config outranks the project's defaults.toml.
	if err := os.WriteFile(filepath.Join(root, "defaults.toml"), []byte(`wpImage = "from-defaults"`+"\n"), 0644); err != nil {
		t.Fatal(err)
	}

	// Nothing set anywhere but defaults.toml.
	res, err := Resolve(key, root, "")
	if err != nil {
		t.Fatalf("Resolve error = %v", err)
	}
	if !res.IsDefault || res.Value != "from-defaults" {
		t.Fatalf("expected the defaults.toml value as a default, got %+v", res)
	}

	global, _ := OpenStore(ScopeGlobal, root, "")
	_ = global.Set(key, "from-global")
	_ = global.Save()

	res, err = Resolve(key, root, "")
	if err != nil {
		t.Fatalf("Resolve error = %v", err)
	}
	if res.SourceScope != ScopeGlobal || res.Value != "from-global" {
		t.Fatalf("Resolve = %+v, want global/from-global", res)
	}

	project, _ := OpenStore(ScopeProject, root, "")
	_ = project.Set(key, "from-project")
	_ = project.Save()

	res, err = Resolve(key, root, "")
	if err != nil {
		t.Fatalf("Resolve error = %v", err)
	}
	if res.SourceScope != ScopeProject || res.Value != "from-project" {
		t.Fatalf("Resolve = %+v, want project/from-project", res)
	}

	local, _ := OpenStore(ScopeLocal, root, "")
	_ = local.Set(key, "from-local")
	_ = local.Save()

	res, err = Resolve(key, root, "")
	if err != nil {
		t.Fatalf("Resolve error = %v", err)
	}
	if res.SourceScope != ScopeLocal || res.Value != "from-local" {
		t.Fatalf("Resolve = %+v, want local/from-local", res)
	}
}

// TestResolveFallsBackToSchemaDefault checks a setting set nowhere resolves
// to its SettingDef.Default, not a blank value.
func TestResolveFallsBackToSchemaDefault(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	res, err := Resolve("pluginInstall", "", "")
	if err != nil {
		t.Fatalf("Resolve error = %v", err)
	}
	if !res.IsDefault || res.Value != "remote" {
		t.Fatalf(`Resolve(pluginInstall) = %+v, want IsDefault true, Value "remote"`, res)
	}

	res, err = Resolve("projectDefault", "", "")
	if err != nil {
		t.Fatalf("Resolve error = %v", err)
	}
	if !res.IsDefault || res.Value != "git@github.com:JCO-Digital/{name}.git" {
		t.Fatalf(`Resolve(projectDefault) = %+v, want IsDefault true, Value "git@github.com:JCO-Digital/{name}.git"`, res)
	}
}

func TestResolveFallsBackToProjectDefaultsFile(t *testing.T) {
	root := t.TempDir()
	t.Setenv("HOME", t.TempDir())

	if err := os.WriteFile(filepath.Join(root, "defaults.toml"), []byte(`pluginGit = ["lohko"]`+"\n"), 0644); err != nil {
		t.Fatal(err)
	}

	res, err := Resolve("pluginGit", root, "")
	if err != nil {
		t.Fatalf("Resolve error = %v", err)
	}
	if !res.IsDefault {
		t.Fatalf("Resolve(pluginGit) = %+v, want IsDefault true", res)
	}
	slice, ok := res.Value.([]string)
	if !ok || len(slice) != 1 || slice[0] != "lohko" {
		t.Fatalf("Resolve(pluginGit) = %#v, want [lohko]", res.Value)
	}

	// jcore.toml (Project scope) must still win over the project's own
	// defaults.toml, matching cmd/root.go's real merge order.
	store, err := OpenStore(ScopeProject, root, "")
	if err != nil {
		t.Fatal(err)
	}
	_ = store.Set("pluginGit", "override")
	if err := store.Save(); err != nil {
		t.Fatal(err)
	}
	res, err = Resolve("pluginGit", root, "")
	if err != nil {
		t.Fatalf("Resolve error = %v", err)
	}
	if res.IsDefault || res.SourceScope != ScopeProject {
		t.Fatalf("Resolve(pluginGit) = %+v, want sourced from Project", res)
	}
}

// TestProjectDefaultsFile checks the read path `config list defaults`/
// `config list all` uses directly: branch-adjusted and value-normalized,
// same as Resolve's own internal use of this layer.
func TestProjectDefaultsFile(t *testing.T) {
	root := t.TempDir()

	content := `pluginGit = ["lohko"]
knockdTimeout = 2
logLevel = 3

[branch-staging]
knockdTimeout = 5
`
	if err := os.WriteFile(filepath.Join(root, "defaults.toml"), []byte(content), 0644); err != nil {
		t.Fatal(err)
	}

	settings, source := ProjectDefaultsFile(root, "")
	if source != "defaults.toml" {
		t.Fatalf("ProjectDefaultsFile() source = %q, want defaults.toml", source)
	}
	if got, ok := settings["knockdTimeout"].(int); !ok || got != 2 {
		t.Fatalf("ProjectDefaultsFile()[knockdTimeout] = %#v, want int 2", settings["knockdTimeout"])
	}
	// A personal setting doesn't belong in a project file.
	if v, ok := settings["logLevel"]; ok {
		t.Fatalf("ProjectDefaultsFile()[logLevel] = %#v, want it ignored", v)
	}
	slice, ok := settings["pluginGit"].([]string)
	if !ok || len(slice) != 1 || slice[0] != "lohko" {
		t.Fatalf("ProjectDefaultsFile()[pluginGit] = %#v, want [lohko]", settings["pluginGit"])
	}

	staging, _ := ProjectDefaultsFile(root, "staging")
	if got, ok := staging["knockdTimeout"].(int); !ok || got != 5 {
		t.Fatalf(`ProjectDefaultsFile(root, "staging")[knockdTimeout] = %#v, want int 5 (branch override)`, staging["knockdTimeout"])
	}

	if got, _ := ProjectDefaultsFile(t.TempDir(), ""); len(got) != 0 {
		t.Fatalf("ProjectDefaultsFile() for a project with no defaults.toml = %#v, want empty", got)
	}
}

func TestBranchOverride(t *testing.T) {
	root := t.TempDir()
	jcoreToml := `remoteDomain = 'kehitys.jcore.fi'
remoteHost = 'kehitys@vs.bojaco.com'
theme = 'ilme'

[branch-testing]
remoteDomain = 'stagingtest.jcore.fi'
remoteHost = 'staging@vs.bojaco.com'
`
	if err := os.WriteFile(filepath.Join(root, ProjectConfigName), []byte(jcoreToml), 0644); err != nil {
		t.Fatal(err)
	}

	t.Run("no branch uses top-level value", func(t *testing.T) {
		store, err := OpenStore(ScopeProject, root, "")
		if err != nil {
			t.Fatalf("OpenStore error = %v", err)
		}
		v, fromBranch, ok := store.getWithSource("remoteDomain")
		if !ok || fromBranch || v != "kehitys.jcore.fi" {
			t.Fatalf("getWithSource(remoteDomain) = %#v, %v, %v, want kehitys.jcore.fi, false, true", v, fromBranch, ok)
		}
	})

	t.Run("matching branch overrides", func(t *testing.T) {
		store, err := OpenStore(ScopeProject, root, "testing")
		if err != nil {
			t.Fatalf("OpenStore error = %v", err)
		}
		v, fromBranch, ok := store.getWithSource("remoteDomain")
		if !ok || !fromBranch || v != "stagingtest.jcore.fi" {
			t.Fatalf("getWithSource(remoteDomain) on branch testing = %#v, %v, %v, want stagingtest.jcore.fi, true, true", v, fromBranch, ok)
		}

		// theme has no override in [branch-testing], so it still falls
		// through to the top-level value.
		v, fromBranch, ok = store.getWithSource("theme")
		if !ok || fromBranch || v != "ilme" {
			t.Fatalf("getWithSource(theme) on branch testing = %#v, %v, %v, want ilme, false, true", v, fromBranch, ok)
		}
	})

	t.Run("different branch does not override", func(t *testing.T) {
		store, err := OpenStore(ScopeProject, root, "main")
		if err != nil {
			t.Fatalf("OpenStore error = %v", err)
		}
		v, fromBranch, ok := store.getWithSource("remoteDomain")
		if !ok || fromBranch || v != "kehitys.jcore.fi" {
			t.Fatalf("getWithSource(remoteDomain) on branch main = %#v, %v, %v, want kehitys.jcore.fi, false, true", v, fromBranch, ok)
		}
	})

	t.Run("Resolve reports FromBranchOverride", func(t *testing.T) {
		res, err := Resolve("remoteDomain", root, "testing")
		if err != nil {
			t.Fatalf("Resolve error = %v", err)
		}
		if res.SourceScope != ScopeProject || !res.FromBranchOverride || res.Value != "stagingtest.jcore.fi" {
			t.Fatalf("Resolve(remoteDomain, testing) = %+v, want project/stagingtest.jcore.fi/FromBranchOverride", res)
		}
	})

	t.Run("Set and Unset never touch the branch table", func(t *testing.T) {
		store, err := OpenStore(ScopeProject, root, "testing")
		if err != nil {
			t.Fatalf("OpenStore error = %v", err)
		}
		if err := store.Set("theme", "changed"); err != nil {
			t.Fatalf("Set error = %v", err)
		}
		if err := store.Unset("remoteHost"); err != nil {
			t.Fatalf("Unset error = %v", err)
		}
		if err := store.Save(); err != nil {
			t.Fatalf("Save error = %v", err)
		}

		// remoteHost's top-level value is gone, but the branch override
		// for it is untouched, so it's still what Get reports on that
		// branch — Unset only ever removes a top-level value.
		reloaded, err := OpenStore(ScopeProject, root, "testing")
		if err != nil {
			t.Fatalf("OpenStore (reload) error = %v", err)
		}
		v, fromBranch, ok := reloaded.getWithSource("remoteHost")
		if !ok || !fromBranch || v != "staging@vs.bojaco.com" {
			t.Fatalf("getWithSource(remoteHost) after Unset = %#v, %v, %v, want the branch override to still apply", v, fromBranch, ok)
		}

		raw, err := os.ReadFile(filepath.Join(root, ProjectConfigName))
		if err != nil {
			t.Fatal(err)
		}
		content := string(raw)
		if !strings.Contains(content, "[branch-testing]") {
			t.Fatalf("expected [branch-testing] table to survive Save, got:\n%s", content)
		}
		if !strings.Contains(content, "stagingtest.jcore.fi") || !strings.Contains(content, "staging@vs.bojaco.com") {
			t.Fatalf("expected branch override values to survive Save, got:\n%s", content)
		}
	})

	t.Run("SetForBranch writes into the branch table, not top-level", func(t *testing.T) {
		store, err := OpenStore(ScopeProject, root, "testing")
		if err != nil {
			t.Fatalf("OpenStore error = %v", err)
		}
		if err := store.SetForBranch("testing", "remoteDomain", "updated.jcore.fi"); err != nil {
			t.Fatalf("SetForBranch error = %v", err)
		}
		if err := store.Save(); err != nil {
			t.Fatalf("Save error = %v", err)
		}

		onBranch, err := OpenStore(ScopeProject, root, "testing")
		if err != nil {
			t.Fatal(err)
		}
		if v, fromBranch, ok := onBranch.getWithSource("remoteDomain"); !ok || !fromBranch || v != "updated.jcore.fi" {
			t.Fatalf("getWithSource(remoteDomain) on testing = %#v, %v, %v, want updated.jcore.fi, true, true", v, fromBranch, ok)
		}

		noBranch, err := OpenStore(ScopeProject, root, "")
		if err != nil {
			t.Fatal(err)
		}
		if v, ok := noBranch.Get("remoteDomain"); !ok || v != "kehitys.jcore.fi" {
			t.Fatalf("top-level remoteDomain = %#v, %v, want the original top-level value untouched", v, ok)
		}
	})

	t.Run("SetForBranch creates a new branch table if none existed", func(t *testing.T) {
		store, err := OpenStore(ScopeProject, root, "feature-x")
		if err != nil {
			t.Fatalf("OpenStore error = %v", err)
		}
		if err := store.SetForBranch("feature-x", "theme", "experimental"); err != nil {
			t.Fatalf("SetForBranch error = %v", err)
		}
		if err := store.Save(); err != nil {
			t.Fatalf("Save error = %v", err)
		}

		onBranch, err := OpenStore(ScopeProject, root, "feature-x")
		if err != nil {
			t.Fatal(err)
		}
		if v, ok := onBranch.Get("theme"); !ok || v != "experimental" {
			t.Fatalf("theme on feature-x = %#v, %v, want experimental, true", v, ok)
		}
		onMain, err := OpenStore(ScopeProject, root, "")
		if err != nil {
			t.Fatal(err)
		}
		// "changed" (not the original "ilme") because an earlier subtest
		// in this sequence already edited the top-level theme value; the
		// point here is just that SetForBranch didn't touch it further.
		if v, ok := onMain.Get("theme"); !ok || v != "changed" {
			t.Fatalf("top-level theme = %#v, %v, want it untouched by SetForBranch", v, ok)
		}
	})

	t.Run("UnsetForBranch removes only that branch's override", func(t *testing.T) {
		store, err := OpenStore(ScopeProject, root, "testing")
		if err != nil {
			t.Fatalf("OpenStore error = %v", err)
		}
		if err := store.UnsetForBranch("testing", "remoteDomain"); err != nil {
			t.Fatalf("UnsetForBranch error = %v", err)
		}
		if err := store.Save(); err != nil {
			t.Fatalf("Save error = %v", err)
		}

		reloaded, err := OpenStore(ScopeProject, root, "testing")
		if err != nil {
			t.Fatal(err)
		}
		// remoteDomain's branch override is gone, so it falls through to
		// the top-level value.
		if v, fromBranch, ok := reloaded.getWithSource("remoteDomain"); !ok || fromBranch || v != "kehitys.jcore.fi" {
			t.Fatalf("getWithSource(remoteDomain) after UnsetForBranch = %#v, %v, %v, want kehitys.jcore.fi, false, true", v, fromBranch, ok)
		}
		// remoteHost's branch override (set earlier in this test) is
		// untouched.
		if v, fromBranch, ok := reloaded.getWithSource("remoteHost"); !ok || !fromBranch || v != "staging@vs.bojaco.com" {
			t.Fatalf("getWithSource(remoteHost) after unrelated UnsetForBranch = %#v, %v, %v, want it untouched", v, fromBranch, ok)
		}
	})
}

func TestLoadTOMLWithBranchOverlay(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "jcore.toml")
	content := `mode = 'fg'

[branch-staging]
mode = 'bg'
`
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}

	merged, err := LoadTOMLWithBranchOverlay(path, "staging")
	if err != nil {
		t.Fatalf("LoadTOMLWithBranchOverlay error = %v", err)
	}
	if merged["mode"] != "bg" {
		t.Fatalf("merged[mode] = %#v, want bg", merged["mode"])
	}
	if _, ok := merged["branch-staging"]; ok {
		t.Fatal("expected the raw branch-staging table itself to be excluded from the merged result")
	}

	merged, err = LoadTOMLWithBranchOverlay(path, "main")
	if err != nil {
		t.Fatalf("LoadTOMLWithBranchOverlay error = %v", err)
	}
	if merged["mode"] != "fg" {
		t.Fatalf("merged[mode] on a non-matching branch = %#v, want fg", merged["mode"])
	}

	merged, err = LoadTOMLWithBranchOverlay(filepath.Join(root, "missing.toml"), "staging")
	if err != nil || len(merged) != 0 {
		t.Fatalf("LoadTOMLWithBranchOverlay on a missing file = %#v, %v, want empty map, nil error", merged, err)
	}
}

func TestValidateScope(t *testing.T) {
	cases := []struct {
		name        string
		key         string
		scope       Scope
		projectRoot string
		wantErr     bool
	}{
		{"project key at project scope, in project", "projectName", ScopeProject, "/tmp/proj", false},
		{"project key at project scope, no project", "projectName", ScopeProject, "", true},
		{"project key at local scope, no project", "projectName", ScopeLocal, "", true},
		{"personal key at global scope", "debug", ScopeGlobal, "", false},
		{"personal key at project scope errors", "debug", ScopeProject, "/tmp/proj", true},
		{"personal key at local scope is allowed", "debug", ScopeLocal, "/tmp/proj", false},
		{"unknown key is unrestricted", "someFutureKey", ScopeProject, "/tmp/proj", false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateScope(tc.key, tc.scope, tc.projectRoot)
			if tc.wantErr != (err != nil) {
				t.Fatalf("ValidateScope(%q, %v, %q) error = %v, wantErr %v", tc.key, tc.scope, tc.projectRoot, err, tc.wantErr)
			}
		})
	}
}

func TestLoadLayer_FiltersByScope(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "jcore.toml")
	content := `remoteHost = "x@example.org"
install = false
logLevel = 4
outdir = "dist"

[branch-staging]
xdebugPort = 9100
`
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}

	values, warnings, err := LoadLayer(path, ScopeProject, "staging")
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"remoteHost", "install", "outdir"} {
		if _, ok := values[key]; !ok {
			t.Errorf("LoadLayer dropped %s, which jcore.toml may set", key)
		}
	}
	for _, key := range []string{"logLevel", "xdebugPort"} {
		if _, ok := values[key]; ok {
			t.Errorf("LoadLayer kept personal setting %s from jcore.toml", key)
		}
	}
	if len(warnings) != 2 || !strings.Contains(warnings[0], "logLevel") || !strings.Contains(warnings[1], "xdebugPort") {
		t.Errorf("warnings = %q, want one each for logLevel and xdebugPort", warnings)
	}
}

func TestLoadLayer_Global(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	content := `remoteHost = "x@example.org"
logLevel = 3
wpImage = "custom"

[branch-main]
wpImage = "branch"
`
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}

	values, warnings, err := LoadLayer(path, ScopeGlobal, "main")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := values["remoteHost"]; ok {
		t.Error("LoadLayer kept project setting remoteHost from the global config")
	}
	if values["logLevel"] != int64(3) {
		t.Errorf("logLevel = %#v, want 3", values["logLevel"])
	}
	if values["wpImage"] != "custom" {
		t.Errorf("wpImage = %#v, want custom (branch tables don't apply in the global config)", values["wpImage"])
	}
	if len(warnings) != 2 {
		t.Errorf("warnings = %q, want one for the branch tables and one for remoteHost", warnings)
	}
}

// Resolve skips a value in a file its scope class doesn't allow.
func TestResolveSkipsDisallowedValues(t *testing.T) {
	root := t.TempDir()
	t.Setenv("HOME", t.TempDir())

	project, _ := OpenStore(ScopeProject, root, "")
	_ = project.Set("logLevel", "4")
	_ = project.Save()
	global, _ := OpenStore(ScopeGlobal, root, "")
	_ = global.Set("remoteHost", "x@example.org")
	_ = global.Save()

	if res, _ := Resolve("logLevel", root, ""); !res.IsDefault || res.Value != 2 {
		t.Errorf("Resolve(logLevel) = %+v, want the default 2", res)
	}
	if res, _ := Resolve("remoteHost", root, ""); !res.IsDefault || res.Value != nil {
		t.Errorf("Resolve(remoteHost) = %+v, want unset", res)
	}
}

func TestStoreRemoveDisallowed(t *testing.T) {
	root := t.TempDir()
	content := `remoteHost = "x@example.org"
mode = "background"

[branch-staging]
remoteHost = "y@example.org"
verbose = true
`
	if err := os.WriteFile(filepath.Join(root, "jcore.toml"), []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
	store, err := OpenStore(ScopeProject, root, "staging")
	if err != nil {
		t.Fatal(err)
	}
	if got := store.RemoveDisallowed(); !reflect.DeepEqual(got, []string{"mode", "verbose"}) {
		t.Fatalf("RemoveDisallowed() = %v, want [mode verbose]", got)
	}
	if err := store.Save(); err != nil {
		t.Fatal(err)
	}

	reopened, _ := OpenStore(ScopeProject, root, "staging")
	if len(reopened.Disallowed()) != 0 {
		t.Errorf("Disallowed() after removal = %v, want none", reopened.Disallowed())
	}
	if v, _ := reopened.Get("remoteHost"); v != "y@example.org" {
		t.Errorf("remoteHost = %#v, want the branch value kept", v)
	}
}

func TestValidateAndDefaultScope(t *testing.T) {
	root := "/some/project"
	cases := []struct {
		key     string
		scope   Scope
		wantErr bool
	}{
		{"logLevel", ScopeGlobal, false},
		{"logLevel", ScopeLocal, false},
		{"logLevel", ScopeProject, true},
		{"remoteHost", ScopeGlobal, true},
		{"remoteHost", ScopeProject, false},
		{"install", ScopeProject, false},
		{"install", ScopeGlobal, false},
		{"unknownKey", ScopeGlobal, false},
	}
	for _, c := range cases {
		if err := ValidateScope(c.key, c.scope, root); (err != nil) != c.wantErr {
			t.Errorf("ValidateScope(%s, %v) = %v, want error %v", c.key, c.scope, err, c.wantErr)
		}
	}

	defaults := []struct {
		key       string
		inProject bool
		want      Scope
	}{
		{"logLevel", true, ScopeGlobal},
		{"remoteHost", true, ScopeProject},
		{"remoteHost", false, ScopeProject}, // refused by ValidateScope outside a project
		{"install", true, ScopeProject},
		{"install", false, ScopeGlobal},
		{"unknownKey", true, ScopeProject},
		{"unknownKey", false, ScopeGlobal},
	}
	for _, c := range defaults {
		if got := DefaultScope(c.key, c.inProject); got != c.want {
			t.Errorf("DefaultScope(%s, %v) = %v, want %v", c.key, c.inProject, got, c.want)
		}
	}
}

// Without its own defaults.toml, a project that names its template gets
// that template's built-in defaults, below the global config; one that
// names none gets only the schema defaults.
func TestDefaultsLayer_BuiltinTemplate(t *testing.T) {
	root := t.TempDir()
	t.Setenv("HOME", t.TempDir())

	if got, source := DefaultsLayer(root, ""); len(got) != 0 || source != "" {
		t.Fatalf("DefaultsLayer() naming no template = %v, %q, want nothing", got, source)
	}

	project, _ := OpenStore(ScopeProject, root, "")
	_ = project.Set("template", "jcore3")
	if err := project.Save(); err != nil {
		t.Fatal(err)
	}
	values, source := DefaultsLayer(root, "")
	if source != "the jcore3 template" || values["theme"] != "jcore-ilme" {
		t.Fatalf("DefaultsLayer() = %v, %q, want the jcore3 template's", values, source)
	}
	res, err := Resolve("pluginGit", root, "")
	if err != nil {
		t.Fatal(err)
	}
	if slice, ok := res.Value.([]string); !res.IsDefault || !ok || len(slice) != 1 || slice[0] != "lohko" {
		t.Fatalf("Resolve(pluginGit) = %+v, want the jcore3 default [lohko]", res)
	}

	// The project's own defaults.toml still wins while it exists.
	if err := os.WriteFile(filepath.Join(root, "defaults.toml"), []byte("theme = \"own\"\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if values, source := DefaultsLayer(root, ""); source != "defaults.toml" || values["theme"] != "own" || values["pluginGit"] != nil {
		t.Fatalf("DefaultsLayer() with defaults.toml = %v, %q, want only the file's", values, source)
	}
}
