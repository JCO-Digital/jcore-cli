package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/JCO-Digital/jcore/internal/config"
	"github.com/JCO-Digital/jcore/internal/logging"
	"github.com/JCO-Digital/jcore/internal/project"
	"github.com/JCO-Digital/jcore/internal/update"
	"github.com/JCO-Digital/jcore/internal/wpout"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

var cfgFile string

// rootCmd represents the base command when called without any subcommands
var rootCmd = &cobra.Command{
	Use:   "jcore",
	Short: "A command-line interface for jcore WordPress development",
	Long: `JCore CLI is a tool designed to manage WordPress development environments.
It simplifies the process of setting up, running, and maintaining WordPress projects using Docker.`,
	PersistentPreRun: func(cmd *cobra.Command, args []string) {
		projectRoot, _ := project.FindProjectRoot()
		wpout.Begin(projectRoot, strings.TrimPrefix(cmd.CommandPath(), cmd.Root().Name()))

		// First: an older jcore shouldn't act on the project at all.
		if err := checkCLIVersion(cmd, projectRoot); err != nil {
			fmt.Fprintln(os.Stderr, "Error:", err)
			os.Exit(1)
		}

		if err := refusePluginInstallComposer(cmd); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}

		// Kick off a background check (at most once every update.CheckInterval)
		// and surface the result of the last one. Both are no-ops when
		// JCORE_NO_UPDATE_CHECK is set (e.g. in CI), or for a command in
		// updateNoticeExemptCommands.
		if os.Getenv("JCORE_NO_UPDATE_CHECK") != "" || isUpdateNoticeExempt(cmd) {
			return
		}
		update.MaybeCheckInBackground()
		if notice := update.AvailableNotice(config.AppVersion); notice != "" {
			fmt.Fprintln(os.Stderr, notice)
		}
	},
}

// checkCLIVersion refuses to run in a project that needs a newer jcore
// (see project.CheckCLIVersion), unless overridden with --letmebreakthings.
// It prints the check's warning, if any, and lets through the commands
// that work regardless of the project: updating jcore itself, help,
// version and shell completion.
func checkCLIVersion(cmd *cobra.Command, projectRoot string) error {
	if projectRoot == "" || isCLIVersionExempt(cmd) {
		return nil
	}
	warning, err := project.CheckCLIVersion(projectRoot, config.AppVersion)
	if warning != "" {
		fmt.Fprintln(os.Stderr, warning)
	}
	if err == nil {
		return nil
	}
	if letme, _ := cmd.Flags().GetBool("letmebreakthings"); letme {
		fmt.Fprintf(os.Stderr, "Warning: %v. Running anyway, because of --letmebreakthings.\n", err)
		return nil
	}
	return fmt.Errorf("%w, or pass --letmebreakthings to run anyway.", err)
}

// isCLIVersionExempt reports whether cmd runs regardless of the jcore
// version the current project needs.
func isCLIVersionExempt(cmd *cobra.Command) bool {
	for c := cmd; c != nil; c = c.Parent() {
		switch c.Name() {
		case "completion", cobra.ShellCompRequestCmd, cobra.ShellCompNoDescRequestCmd, "help", "version":
			return true
		}
	}
	// "update" on its own only shows its subcommands.
	return cmd.Name() == "update" || (cmd.Name() == "self" && cmd.Parent() != nil && cmd.Parent().Name() == "update")
}

// refusePluginInstallComposer refuses to run when pluginInstall is set to
// the deprecated "composer" value, mirroring the legacy TypeScript CLI's
// identical safety check (composer-managed plugins break the mainWP/wp-cli
// workflow): an error unless overridden with --letmebreakthings.
//
// Exempt: the "completion" command tree (shells run it at startup
// regardless of any project's settings, same reasoning as
// isUpdateNoticeExempt) and the "config" command tree (so `config
// set`/`edit` remain usable to actually fix the setting without also
// needing --letmebreakthings).
func refusePluginInstallComposer(cmd *cobra.Command) error {
	for c := cmd; c != nil; c = c.Parent() {
		if c.Name() == "completion" || c.Name() == "config" {
			return nil
		}
	}

	if viper.GetString("pluginInstall") != "composer" {
		return nil
	}

	if letme, _ := cmd.Flags().GetBool("letmebreakthings"); letme {
		return nil
	}

	return fmt.Errorf(`Error: pluginInstall is set to the deprecated "composer" mode, which breaks the mainWP/wp-cli workflow.
Change it to "remote" (recommended) or "local", e.g.:
  jcore config set pluginInstall remote
  jcore config edit
Or pass --letmebreakthings to run this command anyway.`)
}

// isUpdateNoticeExempt reports whether cmd is exempt from the background
// update check and its stderr notice: any "completion" command (update
// self shells out to it internally, repeatedly, on every self-update, to
// regenerate completion scripts), or specifically "jcore config edit"
// (a stray stderr write right before tea.WithAltScreen() takes over the
// terminal would either be invisibly wiped or race with the alt-screen
// escape sequences).
func isUpdateNoticeExempt(cmd *cobra.Command) bool {
	for c := cmd; c != nil; c = c.Parent() {
		if c.Name() == "completion" {
			return true
		}
	}
	return cmd.Name() == "edit" && cmd.Parent() != nil && cmd.Parent().Name() == "config"
}

// Execute adds all child commands to the root command and sets flags appropriately.
// This is called by main.main(). It only needs to happen once to the rootCmd.
func Execute() {
	err := rootCmd.Execute()
	wpout.Finish()
	if err != nil {
		os.Exit(1)
	}
}

func init() {
	cobra.OnInitialize(initConfig)

	rootCmd.PersistentFlags().StringVar(&cfgFile, "config", "", "config file (default is $HOME/.config/jcore/config.toml)")
	rootCmd.PersistentFlags().BoolP("verbose", "v", false, "print more output")
	rootCmd.PersistentFlags().BoolP("debug", "d", false, "print everything")
	rootCmd.PersistentFlags().BoolP("quiet", "q", false, "print only errors")
	// No shorthand: -p is already "project" scope on `jcore config`, which
	// every command inherits this persistent flag set alongside.
	rootCmd.PersistentFlags().Int("loglevel", -1, "set a numeric log level directly (0=error .. 6=silly), overriding -v/-d/-q")
	rootCmd.PersistentFlags().Bool("letmebreakthings", false, `run anyway in a project that needs a newer jcore, or while pluginInstall is the deprecated "composer" value`)
}

// resolveLogLevelFromFlags returns the log level requested via -v/-d/-q/
// --loglevel on rootCmd's persistent flags (the same underlying flag set
// every subcommand inherits, so this works regardless of which one was
// actually invoked), or -1 if none of them were passed — meaning the
// caller should fall back to the persisted `logLevel` setting once config
// loading has made it available.
func resolveLogLevelFromFlags() int {
	flags := rootCmd.PersistentFlags()

	if debug, _ := flags.GetBool("debug"); debug {
		return logging.LevelDebug
	}
	if verbose, _ := flags.GetBool("verbose"); verbose {
		return logging.LevelVerbose
	}
	if quiet, _ := flags.GetBool("quiet"); quiet {
		return logging.LevelError
	}
	if lvl, _ := flags.GetInt("loglevel"); lvl >= 0 {
		return lvl
	}
	return -1
}

// initConfig reads in config file and ENV variables if set.
func initConfig() {
	// Set the effective log level before loading any config, so the
	// loading process's own Verbose-gated messages already respect
	// -v/-d/-q/--loglevel. If none of those were passed, this is
	// provisional — re-resolved below from the just-loaded `logLevel`
	// setting, mirroring the legacy CLI's readSettings() (set from the CLI
	// first, re-applied from settings after they're read, unless the CLI
	// explicitly overrode it).
	cliLevel := resolveLogLevelFromFlags()
	if cliLevel >= 0 {
		logging.SetLevel(cliLevel)
	} else {
		logging.SetLevel(logging.DefaultLevel)
	}

	if cfgFile != "" {
		// Use config file from the flag.
		viper.SetConfigFile(cfgFile)
	} else {
		projectRoot, _ := project.FindProjectRoot()
		LoadConfigForProject(projectRoot)
	}

	viper.AutomaticEnv()

	if cliLevel < 0 {
		logging.SetLevel(viper.GetInt("logLevel"))
	}
}

// LoadConfigForProject merges every config layer (the schema defaults, the
// template defaults, global, jcore.toml, local) for
// projectRoot into the global viper singleton, branch-adjusted for
// projectRoot's currently checked-out git branch. It's exactly what
// initConfig does using the CWD-derived project root at startup, exposed
// separately so a command that creates or moves into a *different* project
// directory mid-run (e.g. `clone`, right after cloning into a fresh
// directory) can reload settings for it before finalizing that project —
// otherwise commands like FinalizeProject/GenerateEnvFile would still see
// only whatever was in effect at the original working directory.
func LoadConfigForProject(projectRoot string) {
	branch := project.CurrentBranch(projectRoot)

	// 1. Schema defaults, the lowest-priority layer.
	for key, value := range config.Defaults() {
		viper.SetDefault(key, value)
	}

	// 2. The template defaults, below the global config so a developer's
	// own defaults for shared settings win over the template's: the
	// project's own defaults.toml while it has one (older jcore versions
	// scaffolded it), otherwise the built-in defaults of the template
	// jcore.toml names (see config.DefaultsLayer).
	if projectRoot != "" {
		if config.HasProjectDefaultsFile(projectRoot) {
			projectDefaults := filepath.Join(projectRoot, config.ProjectDefaultsFileName)
			mergeConfigLayer(projectDefaults, config.ScopeProject, branch, "Loaded project defaults from "+projectDefaults)
		} else if defaults, source := config.DefaultsLayer(projectRoot, branch); len(defaults) > 0 {
			if err := viper.MergeConfigMap(defaults); err == nil {
				logging.Verbose("Loaded the defaults of " + source)
			}
		}
	}

	// 3. Global config.
	if globalPath, err := config.GetConfigPath(config.ScopeGlobal, ""); err == nil {
		mergeConfigLayer(globalPath, config.ScopeGlobal, branch, "Loaded global config from "+globalPath)
	}

	// 4. Project and local config.
	if projectRoot != "" {
		if projectConfig, err := config.GetConfigPath(config.ScopeProject, projectRoot); err == nil {
			mergeConfigLayer(projectConfig, config.ScopeProject, branch, "Loaded project config from "+projectConfig)
		}
		if localConfig, err := config.GetConfigPath(config.ScopeLocal, projectRoot); err == nil {
			mergeConfigLayer(localConfig, config.ScopeLocal, branch, "Loaded local config from "+localConfig)
		}

		// Inside a project, `template` is that project's own template, not
		// the global scaffolding default (which would otherwise leak in
		// whenever the project's files don't name one).
		viper.Set("template", project.ProjectTemplate(projectRoot))
	}
}

// mergeConfigLayer loads path as scope's config layer (see
// config.LoadLayer: branch-adjusted, without settings that don't belong in
// that scope, each warned about) and merges it into the global viper
// config at its normal, call-order-determined precedence. Missing or
// effectively empty files are silently skipped.
func mergeConfigLayer(path string, scope config.Scope, branch, loadedMsg string) {
	merged, warnings, err := config.LoadLayer(path, scope, branch)
	for _, w := range warnings {
		logging.Warn("%s", w)
	}
	if err != nil || len(merged) == 0 {
		return
	}
	if err := viper.MergeConfigMap(merged); err == nil {
		logging.Verbose(loadedMsg)
	}
}
