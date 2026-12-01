package project

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/JCO-Digital/jcore/container"
	"github.com/spf13/viper"
)

// writeProjectFile writes content to relPath under dir, and records its
// checksum when tracked, as scaffolding does.
func writeProjectFile(t *testing.T, dir, relPath, content string, tracked bool) {
	t.Helper()
	path := filepath.Join(dir, filepath.FromSlash(relPath))
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
	if tracked {
		if err := UpdateChecksum(dir, relPath); err != nil {
			t.Fatal(err)
		}
	}
}

func readRuntimeFile(t *testing.T, dir, rel string) string {
	t.Helper()
	content, err := os.ReadFile(filepath.Join(dir, RuntimeConfigRelDir, filepath.FromSlash(rel)))
	if err != nil {
		t.Fatalf("reading %s: %v", rel, err)
	}
	return string(content)
}

func builtinRuntimeFile(t *testing.T, rel string) string {
	t.Helper()
	content, err := container.RuntimeAssets.ReadFile("runtime/" + rel)
	if err != nil {
		t.Fatal(err)
	}
	return string(content)
}

func TestFinalizeProject_WritesRuntimeConfig(t *testing.T) {
	viper.Reset()
	t.Cleanup(viper.Reset)
	viper.Set("remoteDomain", "example.org")
	viper.Set("debug", true)

	dir := t.TempDir()
	writeProjectFile(t, dir, "php.ini", "[xdebug]\nxdebug.mode={{.XdebugMode}}\n", false)
	writeProjectFile(t, dir, ".config/nginx/server.d/redirects.conf", "# redirects\n", false)

	if err := FinalizeProject(dir); err != nil {
		t.Fatalf("FinalizeProject failed: %v", err)
	}

	site := readRuntimeFile(t, dir, "nginx/site.conf")
	for _, want := range []string{"proxy_pass            https://example.org;", `proxy_cache_key       "example.org$request_uri";`, "include /etc/nginx/conf.d/server.d/*.conf;"} {
		if !strings.Contains(site, want) {
			t.Errorf("site.conf is missing %q", want)
		}
	}
	if got := readRuntimeFile(t, dir, "nginx/server.d/redirects.conf"); got != "# redirects\n" {
		t.Errorf("server.d/redirects.conf = %q, want the project's copy", got)
	}
	if got := readRuntimeFile(t, dir, "docker-entrypoint.sh"); got != builtinRuntimeFile(t, "docker-entrypoint.sh") {
		t.Error("docker-entrypoint.sh isn't the built-in one")
	}
	for _, script := range []string{"docker-entrypoint.sh", "tls-entrypoint.sh", "scripts/appendssl", "scripts/wp-config-local.php"} {
		info, err := os.Stat(filepath.Join(dir, RuntimeConfigRelDir, script))
		if err != nil || info.Mode().Perm()&0100 == 0 {
			t.Errorf("%s should be executable (err %v)", script, err)
		}
	}

	if phpIni := readRuntimeFile(t, dir, "../php.ini"); !strings.Contains(phpIni, "xdebug.mode=develop,debug") {
		t.Errorf(".jcore/php.ini not rendered correctly: %s", phpIni)
	}
}

// Unmodified project copies are replaced by the built-in files and reported
// as unused; modified ones keep being used.
func TestWriteRuntimeConfig_LegacyFiles(t *testing.T) {
	viper.Reset()
	t.Cleanup(viper.Reset)
	dir := t.TempDir()

	writeProjectFile(t, dir, ".config/tls-entrypoint.sh", "#!/bin/bash\n# old\n", true)
	writeProjectFile(t, dir, ".config/docker-entrypoint.sh", "#!/bin/bash\n# old\n", true)
	writeProjectFile(t, dir, ".config/docker-entrypoint.sh", "#!/bin/bash\n# customised\n", false)
	writeProjectFile(t, dir, ".config/nginx/site.conf", "# old site.conf {{.RemoteDomain}}\n", true)

	rc, err := WriteRuntimeConfig(dir, TemplateData{RemoteDomain: "example.org"})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(rc.InUse, []string{".config/docker-entrypoint.sh"}) {
		t.Errorf("InUse = %v, want the customised entrypoint", rc.InUse)
	}
	if !slices.Contains(rc.Unused, ".config/tls-entrypoint.sh") || !slices.Contains(rc.Unused, ".config/nginx/site.conf") {
		t.Errorf("Unused = %v, want tls-entrypoint.sh and nginx/site.conf", rc.Unused)
	}
	if got := readRuntimeFile(t, dir, "docker-entrypoint.sh"); got != "#!/bin/bash\n# customised\n" {
		t.Errorf("docker-entrypoint.sh = %q, want the project's customised copy", got)
	}
	if got := readRuntimeFile(t, dir, "tls-entrypoint.sh"); got != builtinRuntimeFile(t, "tls-entrypoint.sh") {
		t.Error("tls-entrypoint.sh isn't the built-in one")
	}
	if !UsesProjectEntrypoint(dir) {
		t.Error("UsesProjectEntrypoint() = false, want true")
	}
}

// A customised site.conf brings the whole .config/nginx folder along, and
// switching back to the built-in config clears it out again.
func TestWriteRuntimeConfig_CustomNginx(t *testing.T) {
	viper.Reset()
	t.Cleanup(viper.Reset)
	dir := t.TempDir()

	writeProjectFile(t, dir, ".config/nginx/site.conf", "server { include /etc/nginx/conf.d/local/*.inc; } # {{.RemoteDomain}}\n", false)
	writeProjectFile(t, dir, ".config/nginx/local/upstream.inc", "proxy_pass https://site.example;\n", false)
	writeProjectFile(t, dir, ".config/nginx/uploads.conf", "client_max_body_size 200M;\n", false)

	rc, err := WriteRuntimeConfig(dir, TemplateData{RemoteDomain: "example.org"})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(rc.InUse, []string{".config/nginx/site.conf"}) {
		t.Errorf("InUse = %v, want just site.conf", rc.InUse)
	}
	if got := readRuntimeFile(t, dir, "nginx/site.conf"); !strings.Contains(got, "# example.org") {
		t.Errorf("site.conf = %q, want the project's copy, rendered", got)
	}
	if got := readRuntimeFile(t, dir, "nginx/local/upstream.inc"); got != "proxy_pass https://site.example;\n" {
		t.Errorf("local/upstream.inc = %q, want it copied along", got)
	}

	// The customisation is gone: back to the built-in config, without the
	// old folder's leftovers.
	if err := os.RemoveAll(filepath.Join(dir, ".config", "nginx")); err != nil {
		t.Fatal(err)
	}
	if _, err := WriteRuntimeConfig(dir, TemplateData{RemoteDomain: "example.org"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, RuntimeConfigRelDir, "nginx", "local")); err == nil {
		t.Error("nginx/local is left over from the customised folder")
	}
	if got := readRuntimeFile(t, dir, "nginx/site.conf"); !strings.Contains(got, "include /etc/nginx/conf.d/server.d/*.conf;") {
		t.Error("site.conf isn't the built-in one")
	}
}

func TestRuntimeConfigNotices(t *testing.T) {
	rc := RuntimeConfig{
		InUse:  []string{".config/nginx/site.conf"},
		Unused: []string{".config/tls-entrypoint.sh"},
	}
	notices := runtimeConfigNotices(rc, ComposeSetup{Files: []string{GeneratedComposeFile}})
	if len(notices) != 2 || !strings.Contains(notices[0], "server.d") || !strings.Contains(notices[1], ".config/tls-entrypoint.sh") {
		t.Errorf("notices = %q", notices)
	}

	// A customised docker-compose.yml still mounts .config itself, so its
	// files aren't unused.
	notices = runtimeConfigNotices(rc, ComposeSetup{Files: []string{LegacyComposeFile}})
	if len(notices) != 1 {
		t.Errorf("notices with docker-compose.yml = %q, want only the warning", notices)
	}
}
