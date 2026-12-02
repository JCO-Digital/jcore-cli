package project

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/JCO-Digital/jcore/internal/config"
	"github.com/spf13/viper"
)

func TestRecordCLIVersion(t *testing.T) {
	dir := t.TempDir()

	if err := RecordCLIVersion(dir, "v4.12.0", true); err != nil {
		t.Fatal(err)
	}
	got, err := ReadCLIVersions(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got != (CLIVersions{MinVersion: MinCLIVersion, UpdatedBy: "4.12.0"}) {
		t.Errorf("after an update: %+v", got)
	}

	// Without updated, only the minimum is looked at.
	if err := RecordCLIVersion(dir, "v4.13.0", false); err != nil {
		t.Fatal(err)
	}
	if got, _ := ReadCLIVersions(dir); got.UpdatedBy != "4.12.0" {
		t.Errorf("updatedBy = %q, want it unchanged by tidy", got.UpdatedBy)
	}

	// A dev build doesn't record itself.
	if err := RecordCLIVersion(dir, "dev", true); err != nil {
		t.Fatal(err)
	}
	if got, _ := ReadCLIVersions(dir); got.UpdatedBy != "4.12.0" {
		t.Errorf("updatedBy = %q, want it unchanged by a dev build", got.UpdatedBy)
	}
}

// The minimum is never lowered, and the file isn't rewritten when nothing
// changes.
func TestRecordCLIVersion_NeverLowers(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, CLIVersionFile)
	content := "# by hand\nminVersion = \"99.0.0\"\nupdatedBy = \"99.1.0\"\n"
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}

	if err := RecordCLIVersion(dir, "v4.12.0", false); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(path); string(got) != content {
		t.Errorf("file rewritten without a change:\n%s", got)
	}

	if err := RecordCLIVersion(dir, "v4.12.0", true); err != nil {
		t.Fatal(err)
	}
	got, _ := ReadCLIVersions(dir)
	if got != (CLIVersions{MinVersion: "99.0.0", UpdatedBy: "4.12.0"}) {
		t.Errorf("after an update by an older jcore: %+v", got)
	}
}

func TestCheckCLIVersion(t *testing.T) {
	dir := t.TempDir()
	if warning, err := CheckCLIVersion(dir, "v4.0.0"); warning != "" || err != nil {
		t.Errorf("without the file: %q, %v", warning, err)
	}

	write := func(min string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, CLIVersionFile), []byte("minVersion = \""+min+"\"\n"), 0644); err != nil {
			t.Fatal(err)
		}
	}

	tests := []struct {
		min, running string
		blocked      bool
		warns        string
	}{
		{"4.11.0", "v4.11.0", false, ""},
		{"4.11.0", "v4.12.3", false, ""},
		{"4.11.0", "v4.10.1", true, ""},
		{"4.11.0", "v4.11.0-beta.4", true, ""},
		{"4.12.0-beta.2", "v4.12.0-beta.2", false, ""},
		{"4.12.0-beta.2", "v4.12.0", false, ""},
		{"4.12.0-beta.2", "v4.12.0-beta.1", true, ""},
		// Local builds only get a warning: they may be ahead of their tag.
		{"4.12.0", "v4.11.0-3-gabc1234-dirty", false, "local build"},
		{"4.11.0", "v4.11.0-3-gabc1234", false, ""},
		{"4.11.0", "dev", false, ""},
		{"nonsense", "v4.11.0", false, "can't check"},
	}
	for _, tt := range tests {
		write(tt.min)
		warning, err := CheckCLIVersion(dir, tt.running)
		if blocked := errors.Is(err, ErrCLITooOld); blocked != tt.blocked {
			t.Errorf("min %s, running %s: blocked = %v (%v), want %v", tt.min, tt.running, blocked, err, tt.blocked)
		}
		if (tt.warns == "") != (warning == "") || !strings.Contains(warning, tt.warns) {
			t.Errorf("min %s, running %s: warning = %q, want one containing %q", tt.min, tt.running, warning, tt.warns)
		}
	}

	write("4.12.0-beta.2")
	if _, err := CheckCLIVersion(dir, "v4.11.0"); err == nil || !strings.Contains(err.Error(), "jcore update self --beta") {
		t.Errorf("error for a beta minimum = %v, want it to suggest --beta", err)
	}
}

// Scaffolding and full updates record the running jcore; updating single
// files and tidying only raise the minimum.
func TestCLIVersionWrittenByProjectCommands(t *testing.T) {
	viper.Reset()
	t.Cleanup(viper.Reset)
	viper.Set("projectName", "test-project")
	saved := config.AppVersion
	t.Cleanup(func() { config.AppVersion = saved })

	dir := t.TempDir()
	config.AppVersion = "v4.12.0"
	if err := ScaffoldProject(dir, "jcore3"); err != nil {
		t.Fatal(err)
	}
	if got, _ := ReadCLIVersions(dir); got != (CLIVersions{MinVersion: MinCLIVersion, UpdatedBy: "4.12.0"}) {
		t.Errorf("after scaffolding: %+v", got)
	}

	config.AppVersion = "v4.13.0"
	if err := UpdateProject(dir, []string{"php.ini"}, []string{"php.ini"}); err != nil {
		t.Fatal(err)
	}
	if got, _ := ReadCLIVersions(dir); got.UpdatedBy != "4.12.0" {
		t.Errorf("updatedBy after updating one file = %q, want 4.12.0", got.UpdatedBy)
	}
	if err := UpdateProject(dir, nil, nil); err != nil {
		t.Fatal(err)
	}
	if got, _ := ReadCLIVersions(dir); got.UpdatedBy != "4.13.0" {
		t.Errorf("updatedBy after a full update = %q, want 4.13.0", got.UpdatedBy)
	}

	// Tidying a project without the file adds it with just the minimum.
	tidied := t.TempDir()
	writeProjectFile(t, tidied, ".config/tls-entrypoint.sh", "#!/bin/bash\n", true)
	files, err := ObsoleteFiles(tidied)
	if err != nil {
		t.Fatal(err)
	}
	if err := RemoveObsoleteFiles(tidied, files); err != nil {
		t.Fatal(err)
	}
	if got, _ := ReadCLIVersions(tidied); got != (CLIVersions{MinVersion: MinCLIVersion}) {
		t.Errorf("after tidy: %+v", got)
	}
}
