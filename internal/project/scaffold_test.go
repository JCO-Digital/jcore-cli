package project

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/viper"
)

func TestUpdateProjectTargetedFileOverridesChecksumMismatch(t *testing.T) {
	dir := t.TempDir()

	viper.Reset()
	viper.Set("projectName", "test-project")
	viper.Set("theme", "jcore-ilme")
	viper.Set("template", "jcore3")
	t.Cleanup(viper.Reset)

	if err := ScaffoldProject(dir, "jcore3"); err != nil {
		t.Fatalf("ScaffoldProject failed: %v", err)
	}

	iniPath := filepath.Join(dir, "php.ini")
	if err := os.WriteFile(iniPath, []byte("# locally modified\n"), 0644); err != nil {
		t.Fatalf("failed to simulate a local edit: %v", err)
	}

	// Without targeting the file, the checksum mismatch should cause it to be skipped.
	if err := UpdateProject(dir, nil, nil); err != nil {
		t.Fatalf("UpdateProject (untargeted) failed: %v", err)
	}
	content, err := os.ReadFile(iniPath)
	if err != nil {
		t.Fatalf("failed to read php.ini: %v", err)
	}
	if string(content) != "# locally modified\n" {
		t.Errorf("expected untargeted update to skip the modified file, but it was overwritten")
	}

	// Explicitly targeting the file must force the overwrite regardless of checksum.
	if err := UpdateProject(dir, []string{"php.ini"}, []string{"php.ini"}); err != nil {
		t.Fatalf("UpdateProject (targeted) failed: %v", err)
	}
	content, err = os.ReadFile(iniPath)
	if err != nil {
		t.Fatalf("failed to read php.ini: %v", err)
	}
	if string(content) == "# locally modified\n" {
		t.Errorf("expected targeting php.ini to force an overwrite, but it was left unchanged")
	}
}

func TestUpdateProjectForceWithoutOnlyStillUpdatesOtherFiles(t *testing.T) {
	dir := t.TempDir()

	viper.Reset()
	viper.Set("projectName", "test-project")
	viper.Set("theme", "jcore-ilme")
	viper.Set("template", "jcore3")
	t.Cleanup(viper.Reset)

	if err := ScaffoldProject(dir, "jcore3"); err != nil {
		t.Fatalf("ScaffoldProject failed: %v", err)
	}

	iniPath := filepath.Join(dir, "php.ini")
	if err := os.WriteFile(iniPath, []byte("# locally modified\n"), 0644); err != nil {
		t.Fatalf("failed to simulate a local edit: %v", err)
	}

	readmePath := filepath.Join(dir, "readme.md")
	if err := os.Remove(readmePath); err != nil {
		t.Fatalf("failed to remove readme.md: %v", err)
	}

	modified, err := DetectModifiedFiles(dir)
	if err != nil {
		t.Fatalf("DetectModifiedFiles failed: %v", err)
	}
	if len(modified) != 1 || modified[0] != "php.ini" {
		t.Fatalf("expected DetectModifiedFiles to report only php.ini, got %v", modified)
	}

	// Force php.ini without restricting "only" - readme.md (missing,
	// unmodified) must still get recreated normally by the same update pass.
	if err := UpdateProject(dir, nil, []string{"php.ini"}); err != nil {
		t.Fatalf("UpdateProject failed: %v", err)
	}

	content, err := os.ReadFile(iniPath)
	if err != nil {
		t.Fatalf("failed to read php.ini: %v", err)
	}
	if string(content) == "# locally modified\n" {
		t.Errorf("expected forced php.ini to be overwritten")
	}

	if _, err := os.Stat(readmePath); err != nil {
		t.Errorf("expected readme.md to be recreated by the normal update pass, got: %v", err)
	}
}

func TestScaffoldProjectYdinVersionPerBranch(t *testing.T) {
	tests := []struct {
		branch          string
		expectedYdinVer string
	}{
		{"gintonic", "^3"},
		{"hurricane", "^4"},
		{"irishcoffee", "^5"},
	}

	for _, tt := range tests {
		t.Run(tt.branch, func(t *testing.T) {
			dir := t.TempDir()

			viper.Reset()
			viper.Set("projectName", "test-project")
			viper.Set("theme", "jcore-ilme")
			viper.Set("template", "jcore3")
			viper.Set("branch", tt.branch)
			t.Cleanup(viper.Reset)

			if err := ScaffoldProject(dir, "jcore3"); err != nil {
				t.Fatalf("ScaffoldProject failed: %v", err)
			}

			composerPath := filepath.Join(dir, "composer.json")
			content, err := os.ReadFile(composerPath)
			if err != nil {
				t.Fatalf("failed to read composer.json: %v", err)
			}

			expectedStr := `"jcore/ydin": "` + tt.expectedYdinVer + `"`
			if !strings.Contains(string(content), expectedStr) {
				t.Errorf("expected composer.json to contain %q, got:\n%s", expectedStr, string(content))
			}
		})
	}
}

func TestUpdateProjectUpdatesComposerYdinVersion(t *testing.T) {
	dir := t.TempDir()

	viper.Reset()
	viper.Set("projectName", "test-project")
	viper.Set("theme", "jcore-ilme")
	viper.Set("template", "jcore3")
	viper.Set("branch", "gintonic")
	t.Cleanup(viper.Reset)

	if err := ScaffoldProject(dir, "jcore3"); err != nil {
		t.Fatalf("ScaffoldProject failed: %v", err)
	}

	composerPath := filepath.Join(dir, "composer.json")
	content, err := os.ReadFile(composerPath)
	if err != nil {
		t.Fatalf("failed to read composer.json: %v", err)
	}
	if !strings.Contains(string(content), `"jcore/ydin": "^3"`) {
		t.Fatalf("expected ^3 initially, got:\n%s", string(content))
	}

	// Switch branch to irishcoffee and run update
	viper.Set("branch", "irishcoffee")
	if err := UpdateProject(dir, nil, nil); err != nil {
		t.Fatalf("UpdateProject failed: %v", err)
	}

	content, err = os.ReadFile(composerPath)
	if err != nil {
		t.Fatalf("failed to read composer.json after update: %v", err)
	}
	if !strings.Contains(string(content), `"jcore/ydin": "^5"`) {
		t.Errorf("expected ^5 after updating to branch irishcoffee, got:\n%s", string(content))
	}
}

// `jcore init` scaffolds before creating the theme, so the files using the
// theme path first render with the template's placeholder (#14).
func TestRenderThemeFilesUsesTheRealTheme(t *testing.T) {
	viper.Reset()
	defer viper.Reset()
	viper.Set("template", "jcore3")
	viper.Set("theme", "jcore-ilme")

	dir := t.TempDir()
	if err := ScaffoldProject(dir, "jcore3"); err != nil {
		t.Fatalf("ScaffoldProject error = %v", err)
	}

	viper.Set("theme", "my-site")
	if err := RenderThemeFiles(dir); err != nil {
		t.Fatalf("RenderThemeFiles error = %v", err)
	}

	for _, file := range []string{".github/workflows/deploy.yml", "Makefile", "pnpm-workspace.yaml"} {
		content, err := os.ReadFile(filepath.Join(dir, file))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(content), "wp-content/themes/my-site") {
			t.Errorf("%s doesn't use the real theme path; got:\n%s", file, content)
		}
		if strings.Contains(string(content), "jcore-ilme") {
			t.Errorf("%s still has the placeholder theme; got:\n%s", file, content)
		}
	}

	// With refreshed checksums, `jcore update` keeps treating them as its own.
	modified, err := DetectModifiedFiles(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(modified) != 0 {
		t.Errorf("files taken for user-modified after RenderThemeFiles: %v", modified)
	}
}

// The template chosen for a scaffold wins over a configured one, such as
// the schema default.
func TestScaffoldProject_ChosenTemplateWins(t *testing.T) {
	viper.Reset()
	t.Cleanup(viper.Reset)
	viper.SetDefault("template", "jcore3")
	viper.Set("projectName", "test-project")

	dir := t.TempDir()
	if err := ScaffoldProject(dir, "blank"); err != nil {
		t.Fatalf("ScaffoldProject failed: %v", err)
	}
	if got := viper.GetString("template"); got != "blank" {
		t.Errorf("template = %q, want blank", got)
	}
	content, err := os.ReadFile(filepath.Join(dir, "readme.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(content), "`blank` template") {
		t.Errorf("readme.md is not the blank template's:\n%s", content)
	}
	// The template's defaults and the .env values stay built in.
	for _, f := range []string{"defaults.toml", "env-values.toml"} {
		if fileExists(dir, f) {
			t.Errorf("%s was scaffolded", f)
		}
	}
	checksums, _ := LoadChecksums(dir)
	if _, ok := checksums["defaults.toml"]; ok {
		t.Error("defaults.toml has a checksum")
	}
}

// `jcore update project` neither recreates a removed defaults.toml or
// env-values.toml nor updates a project's own copies, which tidy removes.
func TestUpdateProject_LeavesDefaultsAlone(t *testing.T) {
	viper.Reset()
	t.Cleanup(viper.Reset)
	viper.Set("projectName", "test-project")
	viper.Set("template", "jcore3")
	dir := t.TempDir()
	if err := ScaffoldProject(dir, "jcore3"); err != nil {
		t.Fatal(err)
	}
	if err := UpdateProject(dir, nil, nil); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"defaults.toml", "env-values.toml"} {
		if fileExists(dir, f) {
			t.Errorf("%s was recreated", f)
		}
	}

	writeProjectFile(t, dir, "defaults.toml", "template = \"jcore3\"\n", true)
	if err := UpdateProject(dir, nil, nil); err != nil {
		t.Fatal(err)
	}
	if content, _ := os.ReadFile(filepath.Join(dir, "defaults.toml")); string(content) != "template = \"jcore3\"\n" {
		t.Errorf("the project's own defaults.toml was updated:\n%s", content)
	}
}

// `jcore update project` drops personal settings from jcore.toml and leaves
// the rest, including shared ones.
func TestRemovePersonalSettings(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "jcore.toml")
	if err := os.WriteFile(path, []byte("remoteHost = \"x@example.org\"\ninstall = false\nmode = \"background\"\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := removePersonalSettings(dir); err != nil {
		t.Fatal(err)
	}
	content, _ := os.ReadFile(path)
	if strings.Contains(string(content), "mode") {
		t.Errorf("jcore.toml still has mode:\n%s", content)
	}
	if !strings.Contains(string(content), "install") || !strings.Contains(string(content), "remoteHost") {
		t.Errorf("jcore.toml lost a setting it may have:\n%s", content)
	}

	// Nothing to remove: the file isn't rewritten.
	clean := []byte("# comment kept\nremoteHost = \"x@example.org\"\n")
	if err := os.WriteFile(path, clean, 0644); err != nil {
		t.Fatal(err)
	}
	if err := removePersonalSettings(dir); err != nil {
		t.Fatal(err)
	}
	if content, _ := os.ReadFile(path); string(content) != string(clean) {
		t.Errorf("jcore.toml was rewritten with nothing to remove:\n%s", content)
	}
}
