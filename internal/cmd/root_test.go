package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/JCO-Digital/jcore/internal/config"
	"github.com/JCO-Digital/jcore/internal/logging"
	"github.com/JCO-Digital/jcore/internal/project"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

// resetRootLogFlags restores rootCmd's -v/-d/-q/--loglevel persistent
// flags to their defaults, and returns a func to call via defer — these
// are shared global state (the same flags every subcommand inherits), so
// tests that set them must clean up after themselves.
func resetRootLogFlags(t *testing.T) func() {
	t.Helper()
	flags := rootCmd.PersistentFlags()
	return func() {
		_ = flags.Set("verbose", "false")
		_ = flags.Set("debug", "false")
		_ = flags.Set("quiet", "false")
		_ = flags.Set("loglevel", "-1")
	}
}

// fakeCmdWithLetMeBreakThings builds a minimal cobra.Command tree rooted at
// name (with the given parent, if any) carrying its own local
// "letmebreakthings" flag, standing in for the real inherited persistent
// flag without requiring full cobra flag-parsing/merging machinery.
func fakeCmdWithLetMeBreakThings(name string, parent *cobra.Command) *cobra.Command {
	c := &cobra.Command{Use: name}
	c.Flags().Bool("letmebreakthings", false, "")
	if parent != nil {
		parent.AddCommand(c)
	}
	return c
}

func TestRefusePluginInstallComposer_BlocksByDefault(t *testing.T) {
	viper.Reset()
	defer viper.Reset()
	viper.Set("pluginInstall", "composer")

	cmd := fakeCmdWithLetMeBreakThings("start", nil)
	if err := refusePluginInstallComposer(cmd); err == nil {
		t.Fatal("expected an error while pluginInstall is composer, got nil")
	}
}

func TestRefusePluginInstallComposer_AllowsWithFlag(t *testing.T) {
	viper.Reset()
	defer viper.Reset()
	viper.Set("pluginInstall", "composer")

	cmd := fakeCmdWithLetMeBreakThings("start", nil)
	if err := cmd.Flags().Set("letmebreakthings", "true"); err != nil {
		t.Fatal(err)
	}
	if err := refusePluginInstallComposer(cmd); err != nil {
		t.Fatalf("expected --letmebreakthings to allow it through, got error: %v", err)
	}
}

func TestRefusePluginInstallComposer_AllowsNonComposerValues(t *testing.T) {
	viper.Reset()
	defer viper.Reset()

	for _, value := range []string{"remote", "local", ""} {
		viper.Set("pluginInstall", value)
		cmd := fakeCmdWithLetMeBreakThings("start", nil)
		if err := refusePluginInstallComposer(cmd); err != nil {
			t.Fatalf("pluginInstall=%q: unexpected error: %v", value, err)
		}
	}
}

func TestRefusePluginInstallComposer_ExemptsCompletionAndConfig(t *testing.T) {
	viper.Reset()
	defer viper.Reset()
	viper.Set("pluginInstall", "composer")

	for _, parentName := range []string{"completion", "config"} {
		parent := fakeCmdWithLetMeBreakThings(parentName, nil)
		child := fakeCmdWithLetMeBreakThings("bash", parent)
		if err := refusePluginInstallComposer(child); err != nil {
			t.Fatalf("%s child command should be exempt, got error: %v", parentName, err)
		}
	}
}

func TestResolveLogLevelFromFlags_NoneSetReturnsSentinel(t *testing.T) {
	defer resetRootLogFlags(t)()

	if got := resolveLogLevelFromFlags(); got != -1 {
		t.Fatalf("resolveLogLevelFromFlags() = %d, want -1 (no flags passed)", got)
	}
}

func TestResolveLogLevelFromFlags_Precedence(t *testing.T) {
	flags := rootCmd.PersistentFlags()

	cases := []struct {
		name string
		set  func()
		want int
	}{
		{"debug", func() { _ = flags.Set("debug", "true") }, logging.LevelDebug},
		{"verbose", func() { _ = flags.Set("verbose", "true") }, logging.LevelVerbose},
		{"quiet", func() { _ = flags.Set("quiet", "true") }, logging.LevelError},
		{"loglevel", func() { _ = flags.Set("loglevel", "3") }, 3},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			defer resetRootLogFlags(t)()
			c.set()
			if got := resolveLogLevelFromFlags(); got != c.want {
				t.Fatalf("resolveLogLevelFromFlags() with --%s = %d, want %d", c.name, got, c.want)
			}
		})
	}
}

func TestResolveLogLevelFromFlags_DebugWinsOverVerbose(t *testing.T) {
	defer resetRootLogFlags(t)()
	flags := rootCmd.PersistentFlags()
	_ = flags.Set("verbose", "true")
	_ = flags.Set("debug", "true")

	if got := resolveLogLevelFromFlags(); got != logging.LevelDebug {
		t.Fatalf("resolveLogLevelFromFlags() with both --verbose and --debug = %d, want %d (debug wins)", got, logging.LevelDebug)
	}
}

// With no config file anywhere, the running CLI sees the schema defaults,
// not Go zero values.
func TestLoadConfigForProject_SchemaDefaults(t *testing.T) {
	viper.Reset()
	t.Cleanup(viper.Reset)
	t.Setenv("HOME", t.TempDir())

	LoadConfigForProject("")

	if !viper.GetBool("install") {
		t.Error("install = false, want the schema default true")
	}
	if got := viper.GetInt("logLevel"); got != logging.LevelInfo {
		t.Errorf("logLevel = %d, want %d", got, logging.LevelInfo)
	}
	if got := viper.GetInt("knockdTimeout"); got != 60 {
		t.Errorf("knockdTimeout = %d, want 60", got)
	}
	if got := viper.GetString("mode"); got != "foreground" {
		t.Errorf("mode = %q, want foreground", got)
	}
	// The theme depends on the template, so there's no default to activate.
	if got := viper.GetString("theme"); got != "" {
		t.Errorf("theme = %q, want none", got)
	}
}

// A config file still overrides a schema default.
func TestLoadConfigForProject_GlobalOverridesDefault(t *testing.T) {
	viper.Reset()
	t.Cleanup(viper.Reset)
	home := t.TempDir()
	t.Setenv("HOME", home)
	if err := os.MkdirAll(filepath.Join(home, ".config", "jcore"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".config", "jcore", "config.toml"), []byte("install = false\n"), 0644); err != nil {
		t.Fatal(err)
	}

	LoadConfigForProject("")

	if viper.GetBool("install") {
		t.Error("install = true, want false from the global config")
	}
}

// The layers merge as: schema default < defaults.toml < global < jcore.toml
// < local, and a setting in a file it doesn't belong in is ignored.
func TestLoadConfigForProject_LayersAndScopes(t *testing.T) {
	viper.Reset()
	t.Cleanup(viper.Reset)
	home := t.TempDir()
	t.Setenv("HOME", home)
	root := t.TempDir()

	write := func(path, content string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(root, "defaults.toml"), "wpImage = \"from-defaults\"\nwpVersion = \"from-defaults\"\n")
	write(filepath.Join(home, ".config/jcore/config.toml"), "wpImage = \"from-global\"\nremoteHost = \"leaked@example.org\"\n")
	write(filepath.Join(root, "jcore.toml"), "remoteHost = \"project@example.org\"\nlogLevel = 4\ninstall = false\n")
	write(filepath.Join(root, ".localConfig.toml"), "mode = \"background\"\n")

	LoadConfigForProject(root)

	checks := map[string]any{
		"wpImage":    "from-global",         // global beats the template's defaults.toml
		"wpVersion":  "from-defaults",       // nothing above defaults.toml
		"remoteHost": "project@example.org", // jcore.toml; the global value is ignored anyway
		"logLevel":   logging.LevelInfo,     // personal setting in jcore.toml: ignored
		"install":    false,                 // shared: jcore.toml may set it
		"mode":       "background",          // local may set personal settings
	}
	for key, want := range checks {
		if got := viper.Get(key); fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("%s = %#v, want %#v", key, got, want)
		}
	}

	// Without defaults.toml, the defaults of the template jcore.toml names
	// take its place.
	viper.Reset()
	if err := os.Remove(filepath.Join(root, "defaults.toml")); err != nil {
		t.Fatal(err)
	}
	write(filepath.Join(root, "jcore.toml"), "template = \"jcore3\"\n")
	LoadConfigForProject(root)
	if got := viper.GetString("theme"); got != "jcore-ilme" {
		t.Errorf("theme without defaults.toml = %q, want the jcore3 template's jcore-ilme", got)
	}
	if got := viper.GetString("wpImage"); got != "from-global" {
		t.Errorf("wpImage without defaults.toml = %q, want the global from-global", got)
	}

	// Outside the project, the project setting in the global config is
	// still ignored.
	viper.Reset()
	LoadConfigForProject("")
	if got := viper.GetString("remoteHost"); got != "" {
		t.Errorf("remoteHost outside a project = %q, want it ignored", got)
	}
}

func TestIsCLIVersionExempt(t *testing.T) {
	root := &cobra.Command{Use: "jcore"}
	update := &cobra.Command{Use: "update"}
	root.AddCommand(update)
	self := &cobra.Command{Use: "self"}
	project := &cobra.Command{Use: "project"}
	update.AddCommand(self, project)
	completion := &cobra.Command{Use: "completion"}
	root.AddCommand(completion)
	bash := &cobra.Command{Use: "bash"}
	completion.AddCommand(bash)
	start := &cobra.Command{Use: "start"}
	version := &cobra.Command{Use: "version"}
	complete := &cobra.Command{Use: cobra.ShellCompRequestCmd}
	root.AddCommand(start, version, complete)

	for cmd, want := range map[*cobra.Command]bool{
		self: true, update: true, bash: true, version: true, complete: true,
		// An older jcore would update the project to its older templates.
		project: false,
		start:   false,
	} {
		if got := isCLIVersionExempt(cmd); got != want {
			t.Errorf("isCLIVersionExempt(%s) = %v, want %v", cmd.CommandPath(), got, want)
		}
	}
}

func TestCheckCLIVersion_LetMeBreakThings(t *testing.T) {
	saved := config.AppVersion
	t.Cleanup(func() { config.AppVersion = saved })
	config.AppVersion = "v4.0.0"

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, project.CLIVersionFile), []byte("minVersion = \"4.11.0\"\n"), 0644); err != nil {
		t.Fatal(err)
	}
	cmd := fakeCmdWithLetMeBreakThings("start", nil)
	if err := checkCLIVersion(cmd, dir); err == nil {
		t.Fatal("expected an error for a project that needs a newer jcore")
	}
	if err := cmd.Flags().Set("letmebreakthings", "true"); err != nil {
		t.Fatal(err)
	}
	if err := checkCLIVersion(cmd, dir); err != nil {
		t.Errorf("with --letmebreakthings: %v", err)
	}
}
