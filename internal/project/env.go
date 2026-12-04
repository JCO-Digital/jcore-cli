package project

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"

	"github.com/JCO-Digital/jcore/internal/config"
	"github.com/spf13/viper"
)

// LegacyEnvValuesFile is the file older jcore versions scaffolded into
// every project to seed .env. Its values are now built in (FixedEnv, and
// the settings in EnvSettings), and `jcore tidy` moves anything the
// project changed into jcore.toml. While a project still has the file, its
// values are used, below the project's settings.
const LegacyEnvValuesFile = "env-values.toml"

// FixedEnv are .env values the containers rely on, which aren't settings.
// A project can still override them in the [env] table of jcore.toml.
var FixedEnv = map[string]string{
	"PROJECT_PATH": "/project",
	"WEBROOT":      "/var/www/html",
	"WP_DB_HOST":   "db:3306",
	"DB_LOCALE":    "utf8mb4_unicode_ci",
}

// EnvSettings maps the settings written to .env to their variable names.
var EnvSettings = map[string]string{
	"projectName":     "PROJECT_NAME",
	"localDomain":     "LOCAL_DOMAIN",
	"domains":         "DOMAINS",
	"remoteDomain":    "REMOTE_DOMAIN",
	"wpImage":         "WP_IMAGE",
	"wpVersion":       "WP_VERSION",
	"dbPrefix":        "DB_PREFIX",
	"dbCharset":       "DB_CHARSET",
	"wpDbName":        "WP_DB_NAME",
	"wpDbUser":        "WP_DB_USER",
	"wpDbPassword":    "WP_DB_PASSWORD",
	"wpAdminUser":     "WP_ADMIN_USER",
	"wpAdminEmail":    "WP_ADMIN_EMAIL",
	"wpAdminPassword": "WP_ADMIN_PASSWORD",
	"wpDebug":         "WP_DEBUG",
	"wpDebugLog":      "WP_DEBUG_LOG",
	"wpDebugDisplay":  "WP_DEBUG_DISPLAY",
	"objectCache":     "OBJECT_CACHE",
	"multiSite":       "MULTISITE",
	"remoteHost":      "REMOTE_HOST",
	"remotePath":      "REMOTE_PATH",
	"knockdPorts":     "KNOCKD_PORTS",
	"knockdTimeout":   "KNOCKD_TIMEOUT",
	"dbExclude":       "DB_EXCLUDE",
	"replace":         "REPLACE",
	"pluginExclude":   "PLUGIN_EXCLUDE",
	"pluginGit":       "PLUGIN_GIT",
	"pluginInstall":   "PLUGIN_INSTALL",
	"pluginLocal":     "PLUGIN_LOCAL",
}

// EnvTableKey is the jcore.toml (or .localConfig.toml) table of extra .env
// variables, e.g.
//
//	[env]
//	stagingDomain = "example.dev.bojaco.com"
//
// Keys may be camelCase (written as STAGING_DOMAIN) or already in
// SCREAMING_SNAKE_CASE. They override every other .env value except the
// ones jcore computes itself (REPLACE, COMPOSE_FILE, PHP_IDE_CONFIG).
const EnvTableKey = "env"

// GenerateEnvFile creates a .env file from current configuration
func GenerateEnvFile(projectDir string) error {
	// 1. The built-in values: the fixed ones, and the settings' defaults.
	envMap := make(map[string]string)
	for name, value := range FixedEnv {
		envMap[name] = value
	}
	for key, name := range EnvSettings {
		if def, ok := config.Lookup(key); ok && def.Default != nil {
			envMap[name] = formatEnvValue(def.Default)
		}
	}

	// 2. A legacy env-values.toml, while the project still has one.
	for key, value := range ReadEnvValues(projectDir) {
		envMap[camelToSnake(key)] = value
	}

	// 3. The project's settings, where something sets them.
	for key, name := range EnvSettings {
		if settingConfigured(key) {
			envMap[name] = formatEnvValue(viper.Get(key))
		}
	}

	// The project's own extra variables.
	for key, value := range EnvTable(projectDir) {
		envMap[camelToSnake(key)] = formatEnvValue(value)
	}

	// 3. Ensure defaults for critical Compose variables if still missing
	if envMap["WP_IMAGE"] == "" {
		envMap["WP_IMAGE"] = "jcodigi/wordpress:latest"
	}
	if envMap["LOCAL_DOMAIN"] == "" {
		envMap["LOCAL_DOMAIN"] = LocalDomain()
	}
	if envMap["DOMAINS"] == "" {
		envMap["DOMAINS"] = envMap["LOCAL_DOMAIN"]
	}

	// 4. Always ensure the base domain search/replace row is present in
	// REPLACE, on top of the user's own `replace` setting (if any) —
	// mirroring the legacy TypeScript CLI's createEnv(), which
	// unconditionally added this row so `jcore pull db` rewrites the
	// remote domain to the local one even with no explicit `replace`
	// setting configured.
	defaultRow := fmt.Sprintf("//%s|//%s", envMap["REMOTE_DOMAIN"], envMap["LOCAL_DOMAIN"])
	replaceRows := viper.GetStringSlice("replace")
	if !slices.Contains(replaceRows, defaultRow) {
		replaceRows = append([]string{defaultRow}, replaceRows...)
	}
	envMap["REPLACE"] = formatEnvValue(replaceRows)

	// 5. Generate the compose file, put the project behind the shared
	// proxy with a generated override, and point compose at both.
	// COMPOSE_FILE is read by compose itself from .env, so every `docker
	// compose` call in the project directory - jcore's and manual ones -
	// uses the same files.
	if err := WriteComposeFile(projectDir); err != nil {
		return fmt.Errorf("writing %s: %w", GeneratedComposeFile, err)
	}
	compose, err := ResolveComposeFiles(projectDir)
	if err != nil {
		return fmt.Errorf("checking %s: %w", LegacyComposeFile, err)
	}
	if compose.Notice != "" {
		fmt.Println(compose.Notice)
	}
	ignoreNotices, err := EnsureGeneratedFilesIgnored(projectDir)
	if err != nil {
		fmt.Printf("Warning: checking .gitignore failed: %v\n", err)
	}
	for _, notice := range ignoreNotices {
		fmt.Println(notice)
	}
	if err := WriteProxyOverride(projectDir, compose.Files); err != nil {
		return fmt.Errorf("generating %s: %w", ProxyOverrideRelPath, err)
	}
	envMap["COMPOSE_FILE"] = strings.Join(append(compose.Files, ProxyOverrideRelPath), ":")

	// Lets PhpStorm tell concurrently debugged projects apart. Set here
	// rather than in the override's `environment:`, so a project's own
	// PHP_IDE_CONFIG in its compose files still takes precedence.
	envMap["PHP_IDE_CONFIG"] = "serverName=" + envMap["LOCAL_DOMAIN"]

	// 6. Write to .env file
	var env strings.Builder
	for key, value := range envMap {
		env.WriteString(fmt.Sprintf("%s=\"%s\"\n", key, value))
	}

	envPath := filepath.Join(projectDir, ".env")
	return os.WriteFile(envPath, []byte(env.String()), 0644)
}

func camelToSnake(name string) string {
	matchFirstCap := regexp.MustCompile("(.)([A-Z][a-z]+)")
	matchAllCap := regexp.MustCompile("([a-z0-9])([A-Z])")

	snake := matchFirstCap.ReplaceAllString(name, "${1}_${2}")
	snake = matchAllCap.ReplaceAllString(snake, "${1}_${2}")
	return strings.ToUpper(snake)
}

func formatEnvValue(value interface{}) string {
	switch v := value.(type) {
	case bool:
		if v {
			return "true"
		}
		return "false"
	case []interface{}:
		var parts []string
		for _, part := range v {
			parts = append(parts, fmt.Sprint(part))
		}
		return strings.Join(parts, " ")
	case []string:
		return strings.Join(v, " ")
	default:
		return fmt.Sprint(v)
	}
}

// settingConfigured reports whether some config layer (a file, the
// environment or the command itself) sets key, as opposed to only its
// schema default, which a legacy env-values.toml may override.
func settingConfigured(key string) bool {
	if !viper.IsSet(key) {
		return false
	}
	if viper.InConfig(key) {
		return true
	}
	def, ok := config.Lookup(key)
	return !ok || def.Default == nil || !reflect.DeepEqual(viper.Get(key), def.Default)
}

// ReadEnvValues returns the values in projectDir's legacy env-values.toml
// (see LegacyEnvValuesFile), keyed as written there. A missing file yields
// none.
func ReadEnvValues(projectDir string) map[string]string {
	return readEnvFile(filepath.Join(projectDir, LegacyEnvValuesFile))
}

// readEnvFile reads the KEY = "value" lines of path, a .env or
// env-values.toml file, skipping blank lines and comments. A missing file
// yields none.
func readEnvFile(path string) map[string]string {
	values := map[string]string{}
	content, err := os.ReadFile(path)
	if err != nil {
		return values
	}
	for _, line := range strings.Split(string(content), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if key, value, ok := strings.Cut(line, "="); ok {
			values[strings.TrimSpace(key)] = strings.Trim(strings.TrimSpace(value), "\"")
		}
	}
	return values
}

// EnvTable returns the [env] table (see EnvTableKey) of projectDir's
// jcore.toml with its .localConfig.toml's merged over it, branch-adjusted.
func EnvTable(projectDir string) map[string]any {
	table := map[string]any{}
	branch := CurrentBranch(projectDir)
	for _, scope := range []config.Scope{config.ScopeProject, config.ScopeLocal} {
		path, err := config.GetConfigPath(scope, projectDir)
		if err != nil {
			continue
		}
		values, err := config.LoadTOMLWithBranchOverlay(path, branch)
		if err != nil {
			continue
		}
		if env, ok := values[EnvTableKey].(map[string]any); ok {
			for k, v := range env {
				table[k] = v
			}
		}
	}
	return table
}
