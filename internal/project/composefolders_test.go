package project

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/spf13/viper"
)

func TestParseShortMount(t *testing.T) {
	cases := []struct {
		entry  string
		want   composeMount
		wantOK bool
	}{
		{"./.jcore/ssl:/home/jcore/ssl", composeMount{Source: "./.jcore/ssl", Target: "/home/jcore/ssl", Bind: true}, true},
		{"  ./vendor:/var/www/html/vendor/  ", composeMount{Source: "./vendor", Target: "/var/www/html/vendor", Bind: true}, true},
		{".:/project", composeMount{Source: ".", Target: "/project", Bind: true}, true},
		{"../up:/x:ro", composeMount{Source: "../up", Target: "/x", Bind: true, ReadOnly: true}, true},
		{"~/.config/jcore/ssl:/home/jcore/ca", composeMount{Source: "~/.config/jcore/ssl", Target: "/home/jcore/ca", Bind: true}, true},
		{"/var/run/docker.sock:/var/run/docker.sock:ro,z", composeMount{Source: "/var/run/docker.sock", Target: "/var/run/docker.sock", Bind: true, ReadOnly: true}, true},
		{"db:/var/lib/mysql", composeMount{Target: "/var/lib/mysql"}, true},
		{"/anonymous", composeMount{Target: "/anonymous"}, true},
		{"${SSH_AUTH_SOCK:-/dev/null}:/run/user/1000/ssh-agent.socket:ro", composeMount{Source: "${SSH_AUTH_SOCK:-/dev/null}", Target: "/run/user/1000/ssh-agent.socket", Bind: true, ReadOnly: true}, true},
		{"./x:relative", composeMount{}, false},
		{"a:b:c:d", composeMount{}, false},
	}
	for _, c := range cases {
		got, ok := parseShortMount(c.entry)
		if ok != c.wantOK || got != c.want {
			t.Errorf("parseShortMount(%q) = (%+v, %v), want (%+v, %v)", c.entry, got, ok, c.want, c.wantOK)
		}
	}
}

func writeCompose(t *testing.T, dir, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, GeneratedComposeFile), []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
}

func hostPathList(paths []composeHostPath) []string {
	var list []string
	for _, hp := range paths {
		list = append(list, hp.Path)
	}
	return list
}

func TestComposeHostPaths_RealTemplate(t *testing.T) {
	viper.Reset()
	t.Cleanup(viper.Reset)
	home := t.TempDir()
	t.Setenv("HOME", home)

	dir := t.TempDir()
	if err := WriteComposeFile(dir); err != nil {
		t.Fatal(err)
	}
	// FinalizeProject renders php.ini before the folders are created.
	if err := os.MkdirAll(filepath.Join(dir, ".jcore"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".jcore/php.ini"), nil, 0644); err != nil {
		t.Fatal(err)
	}

	paths, err := ComposeHostPaths(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		dir,
		filepath.Join(dir, ".config/nginx"),
		filepath.Join(dir, ".jcore/ssl"),
		filepath.Join(dir, ".jcore/wordpress"),
		filepath.Join(dir, ".jcore/wordpress/vendor"),
		filepath.Join(dir, ".jcore/wordpress/wp-content"),
		filepath.Join(dir, "vendor"),
		filepath.Join(dir, "wp-content"),
		filepath.Join(home, ".config/jcore/ssh"),
		filepath.Join(home, ".config/jcore/ssl"),
	}
	got := hostPathList(paths)
	gotSet := make(map[string]bool)
	for _, p := range got {
		gotSet[p] = true
	}
	for _, w := range want {
		if !gotSet[w] {
			t.Errorf("ComposeHostPaths() is missing %s; got %v", w, got)
		}
	}
	if len(got) != len(want) {
		t.Errorf("ComposeHostPaths() = %v, want %v", got, want)
	}
}

func TestComposeHostPaths_MissingFile(t *testing.T) {
	viper.Reset()
	t.Cleanup(viper.Reset)
	paths, err := ComposeHostPaths(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) != 0 {
		t.Fatalf("ComposeHostPaths() for a project with no compose file = %v, want none", paths)
	}
}

// An override's !reset replaces the service's volumes, and a mount with the
// same target replaces the earlier one.
func TestComposeServiceMounts_Override(t *testing.T) {
	viper.Reset()
	t.Cleanup(viper.Reset)
	dir := t.TempDir()
	writeCompose(t, dir, `services:
  app:
    volumes:
      - ./a:/a
      - ./b:/b
  other:
    volumes:
      - ./c:/c
`)
	override := `services:
  app:
    volumes: !reset
      - ./z:/z
  other:
    volumes:
      - type: bind
        source: ./d
        target: /c
        read_only: true
`
	if err := os.WriteFile(filepath.Join(dir, ComposeOverrideFile), []byte(override), 0644); err != nil {
		t.Fatal(err)
	}

	services, err := composeServiceMounts(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][]composeMount{
		"app":   {{Source: "./z", Target: "/z", Bind: true}},
		"other": {{Source: "./d", Target: "/c", Bind: true, ReadOnly: true}},
	}
	if !reflect.DeepEqual(services, want) {
		t.Errorf("composeServiceMounts() = %+v, want %+v", services, want)
	}
}

func TestEnsureComposeMountedFolders(t *testing.T) {
	viper.Reset()
	t.Cleanup(viper.Reset)
	dir := t.TempDir()
	writeCompose(t, dir, `services:
  app:
    volumes:
      - ./webroot:/var/www/html
      - ./wp-content:/var/www/html/wp-content
      - ./config/app.ini:/var/www/html/app.ini
      - ./.jcore/existing-file.txt:/etc/something
      - cache:/var/www/html/cache
      - db:/var/lib/mysql
      - type: bind
        source: ./not-created
        target: /not-created
        bind:
          create_host_path: false
`)
	for _, f := range []string{".jcore/existing-file.txt", "config/app.ini"} {
		if err := os.MkdirAll(filepath.Join(dir, filepath.Dir(f)), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, f), []byte("hello"), 0644); err != nil {
			t.Fatal(err)
		}
	}

	if err := EnsureComposeMountedFolders(dir); err != nil {
		t.Fatalf("EnsureComposeMountedFolders error = %v", err)
	}

	for _, d := range []string{"webroot", "wp-content", "webroot/wp-content", "webroot/cache"} {
		info, err := os.Stat(filepath.Join(dir, d))
		if err != nil || !info.IsDir() {
			t.Errorf("expected folder %s to be created (err %v)", d, err)
		}
	}
	// A file bind-mounted inside a bind-mounted folder gets an empty file
	// as its mount point.
	if info, err := os.Stat(filepath.Join(dir, "webroot/app.ini")); err != nil || !info.Mode().IsRegular() {
		t.Errorf("expected webroot/app.ini to be created as a file (err %v)", err)
	}
	if content, _ := os.ReadFile(filepath.Join(dir, ".jcore/existing-file.txt")); string(content) != "hello" {
		t.Errorf("existing-file.txt content = %q, want it untouched", content)
	}
	for _, p := range []string{"db", "cache", "not-created"} {
		if _, err := os.Stat(filepath.Join(dir, p)); err == nil {
			t.Errorf("%s must not have been created", p)
		}
	}
}

// A folder the user can't write to, like one docker created as root on an
// earlier start, aborts with an error naming it.
func TestEnsureComposeMountedFolders_Unwritable(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can write anywhere")
	}
	viper.Reset()
	t.Cleanup(viper.Reset)
	dir := t.TempDir()
	writeCompose(t, dir, `services:
  app:
    volumes:
      - ./webroot:/var/www/html
      - ./wp-content:/var/www/html/wp-content
      - ./readonly:/readonly:ro
`)
	webroot := filepath.Join(dir, "webroot")
	readonly := filepath.Join(dir, "readonly")
	for _, d := range []string{webroot, readonly} {
		if err := os.Mkdir(d, 0555); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { os.Chmod(webroot, 0755) })

	err := EnsureComposeMountedFolders(dir)
	if err == nil {
		t.Fatal("EnsureComposeMountedFolders() = nil, want an error for the unwritable webroot")
	}
	msg := err.Error()
	if !strings.Contains(msg, webroot) || !strings.Contains(msg, "chown") {
		t.Errorf("error %q should name %s and suggest chown", msg, webroot)
	}
	if strings.Contains(msg, readonly) {
		t.Errorf("error %q must not name the read-only mount %s", msg, readonly)
	}
}
