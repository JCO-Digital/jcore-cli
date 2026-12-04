package project

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/viper"
)

// TestGenerateEnvFile_MultiSiteSetting checks multiSite reaches the
// container as MULTISITE, which wp-config-local.php reads to add the
// multisite constants to wp-config.php.
func TestGenerateEnvFile_MultiSiteSetting(t *testing.T) {
	viper.Reset()
	defer viper.Reset()
	viper.Set("multiSite", true)

	dir := t.TempDir()
	if err := GenerateEnvFile(dir); err != nil {
		t.Fatalf("GenerateEnvFile error = %v", err)
	}

	if got := readEnvVar(t, dir, "MULTISITE"); got != "true" {
		t.Errorf("MULTISITE = %q, want %q", got, "true")
	}
}

// TestGenerateEnvFile_ReplaceAlwaysIncludesDefaultDomainRow reproduces the
// legacy TypeScript CLI's createEnv(), which always added a
// "//remoteDomain|//localDomain" row to REPLACE so `jcore pull db` rewrites
// the remote domain to the local one, even with no explicit `replace`
// setting configured.
func TestGenerateEnvFile_KnockdSettings(t *testing.T) {
	viper.Reset()
	defer viper.Reset()
	viper.Set("knockdPorts", "7000,8000:udp,9000")
	viper.Set("knockdTimeout", 15)

	dir := t.TempDir()
	if err := GenerateEnvFile(dir); err != nil {
		t.Fatalf("GenerateEnvFile error = %v", err)
	}

	ports := readEnvVar(t, dir, "KNOCKD_PORTS")
	if ports != "7000,8000:udp,9000" {
		t.Errorf("KNOCKD_PORTS = %q, want %q", ports, "7000,8000:udp,9000")
	}

	timeout := readEnvVar(t, dir, "KNOCKD_TIMEOUT")
	if timeout != "15" {
		t.Errorf("KNOCKD_TIMEOUT = %q, want %q", timeout, "15")
	}
}

// The entrypoint only turns the Redis object cache off for an explicit
// OBJECT_CACHE=false, so the setting must reach .env.
func TestGenerateEnvFile_ObjectCacheSetting(t *testing.T) {
	viper.Reset()
	defer viper.Reset()
	viper.Set("objectCache", false)

	dir := t.TempDir()
	if err := GenerateEnvFile(dir); err != nil {
		t.Fatalf("GenerateEnvFile error = %v", err)
	}

	if got := readEnvVar(t, dir, "OBJECT_CACHE"); got != "false" {
		t.Errorf("OBJECT_CACHE = %q, want %q", got, "false")
	}
}

// TestGenerateEnvFile_ReplaceAlwaysIncludesDefaultDomainRow reproduces the
// legacy TypeScript CLI's createEnv(), which always added a
// "//remoteDomain|//localDomain" row to REPLACE so `jcore pull db` rewrites
// the remote domain to the local one, even with no explicit `replace`
// setting configured.
func TestGenerateEnvFile_ReplaceAlwaysIncludesDefaultDomainRow(t *testing.T) {
	viper.Reset()
	defer viper.Reset()
	viper.Set("remoteDomain", "example.com")
	viper.Set("localDomain", "example.test")

	dir := t.TempDir()
	if err := GenerateEnvFile(dir); err != nil {
		t.Fatalf("GenerateEnvFile error = %v", err)
	}

	replace := readEnvVar(t, dir, "REPLACE")
	want := "//example.com|//example.test"
	if replace != want {
		t.Errorf("REPLACE = %q, want %q", replace, want)
	}
}

// TestGenerateEnvFile_ReplacePreservesUserRowsAndDedupes checks the default
// row is added alongside the user's own `replace` rows, without duplicating
// it if the user already included the same row themselves.
func TestGenerateEnvFile_ReplacePreservesUserRowsAndDedupes(t *testing.T) {
	viper.Reset()
	defer viper.Reset()
	viper.Set("remoteDomain", "example.com")
	viper.Set("localDomain", "example.test")
	viper.Set("replace", []string{"//old.example.com|//old.example.test"})

	dir := t.TempDir()
	if err := GenerateEnvFile(dir); err != nil {
		t.Fatalf("GenerateEnvFile error = %v", err)
	}

	replace := readEnvVar(t, dir, "REPLACE")
	want := "//example.com|//example.test //old.example.com|//old.example.test"
	if replace != want {
		t.Errorf("REPLACE = %q, want %q", replace, want)
	}

	// Now with the default row already present among the user's rows: it
	// must not be duplicated.
	viper.Set("replace", []string{"//example.com|//example.test", "//old.example.com|//old.example.test"})
	if err := GenerateEnvFile(dir); err != nil {
		t.Fatalf("GenerateEnvFile error = %v", err)
	}
	replace = readEnvVar(t, dir, "REPLACE")
	want = "//example.com|//example.test //old.example.com|//old.example.test"
	if replace != want {
		t.Errorf("REPLACE = %q, want %q (default row deduplicated)", replace, want)
	}
}

// TestGenerateEnvFile_DomainDefaults reproduces a project whose jcore.toml
// has neither `localDomain` nor `domains` set (e.g. it predates `init`
// seeding them): LOCAL_DOMAIN must fall back to
// "<slugified-project-name>.localhost", and DOMAINS must default to just
// that value, rather than being left blank.
func TestGenerateEnvFile_DomainDefaults(t *testing.T) {
	viper.Reset()
	defer viper.Reset()
	viper.Set("projectName", "My Project")

	dir := t.TempDir()
	if err := GenerateEnvFile(dir); err != nil {
		t.Fatalf("GenerateEnvFile error = %v", err)
	}

	localDomain := readEnvVar(t, dir, "LOCAL_DOMAIN")
	if localDomain != "my-project.localhost" {
		t.Errorf("LOCAL_DOMAIN = %q, want %q", localDomain, "my-project.localhost")
	}

	domains := readEnvVar(t, dir, "DOMAINS")
	if domains != "my-project.localhost" {
		t.Errorf("DOMAINS = %q, want %q", domains, "my-project.localhost")
	}
}

// TestGenerateEnvFile_DomainsDefaultsToLocalDomain checks that an explicit
// `localDomain` (but no `domains`) still yields a non-blank DOMAINS,
// defaulting to an array containing just that localDomain.
func TestGenerateEnvFile_DomainsDefaultsToLocalDomain(t *testing.T) {
	viper.Reset()
	defer viper.Reset()
	viper.Set("localDomain", "example.localhost")

	dir := t.TempDir()
	if err := GenerateEnvFile(dir); err != nil {
		t.Fatalf("GenerateEnvFile error = %v", err)
	}

	domains := readEnvVar(t, dir, "DOMAINS")
	if domains != "example.localhost" {
		t.Errorf("DOMAINS = %q, want %q", domains, "example.localhost")
	}
}

// TestGenerateEnvFile_DomainsExplicitNotOverridden checks that an explicit
// `domains` list is used as-is, not replaced by the LOCAL_DOMAIN fallback.
func TestGenerateEnvFile_DomainsExplicitNotOverridden(t *testing.T) {
	viper.Reset()
	defer viper.Reset()
	viper.Set("localDomain", "example.localhost")
	viper.Set("domains", []string{"example.localhost", "extra.localhost"})

	dir := t.TempDir()
	if err := GenerateEnvFile(dir); err != nil {
		t.Fatalf("GenerateEnvFile error = %v", err)
	}

	domains := readEnvVar(t, dir, "DOMAINS")
	want := "example.localhost extra.localhost"
	if domains != want {
		t.Errorf("DOMAINS = %q, want %q", domains, want)
	}
}

// readEnvVar reads and returns the unquoted value of key from the .env file
// GenerateEnvFile wrote in dir.
func readEnvVar(t *testing.T, dir, key string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(dir, ".env"))
	if err != nil {
		t.Fatalf("failed to read .env: %v", err)
	}
	for _, line := range strings.Split(string(raw), "\n") {
		if v, ok := strings.CutPrefix(line, key+"="); ok {
			return strings.Trim(v, "\"")
		}
	}
	t.Fatalf("%s not found in .env:\n%s", key, raw)
	return ""
}

// Without env-values.toml, .env gets jcore's built-in values; a legacy
// env-values.toml overrides the defaults but not the configured settings,
// and the [env] table of jcore.toml and .localConfig.toml adds variables of
// its own.
func TestGenerateEnvFile_BuiltinsLegacyAndEnvTable(t *testing.T) {
	viper.Reset()
	defer viper.Reset()
	dir := t.TempDir()

	if err := GenerateEnvFile(dir); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{
		"WEBROOT": "/var/www/html", "WP_DB_HOST": "db:3306", "DB_CHARSET": "utf8mb4",
		"WP_DB_NAME": "wordpress", "WP_ADMIN_USER": "admin", "WP_ADMIN_EMAIL": "developer@jco.fi",
	} {
		if got := readEnvVar(t, dir, name); got != want {
			t.Errorf("built-in %s = %q, want %q", name, got, want)
		}
	}

	writeProjectFile(t, dir, "env-values.toml", "wpDbName = \"legacy\"\nwpAdminUser = \"legacy\"\nstagingHost = \"legacy\"\n", false)
	writeProjectFile(t, dir, "jcore.toml", "[env]\nstagingHost = \"project\"\nEXTRA = \"project\"\n", false)
	writeProjectFile(t, dir, ".localConfig.toml", "[env]\nEXTRA = \"local\"\n", false)
	viper.Set("wpAdminUser", "configured")
	if err := GenerateEnvFile(dir); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{
		"WP_DB_NAME":    "legacy",     // env-values.toml over the default
		"WP_ADMIN_USER": "configured", // a configured setting over env-values.toml
		"STAGING_HOST":  "project",    // [env] over env-values.toml
		"EXTRA":         "local",      // .localConfig.toml's [env] over jcore.toml's
	} {
		if got := readEnvVar(t, dir, name); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
}
