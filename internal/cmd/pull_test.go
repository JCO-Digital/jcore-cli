package cmd

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/JCO-Digital/jcore/internal/project"
	"github.com/spf13/viper"
)

// A pull can bring in active mail plugins, so the plugin that keeps them
// from loading must be there first, also in a project not started since
// jcore was updated.
func TestPreparePull_WritesLocalMuPlugin(t *testing.T) {
	viper.Reset()
	t.Cleanup(viper.Reset)
	dir := t.TempDir()
	t.Setenv("GIT_CEILING_DIRECTORIES", filepath.Dir(dir))
	viper.Set("localDomain", "example.localhost")

	if err := preparePull(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(project.LocalMuPluginFile))); err != nil {
		t.Errorf("the local mu-plugin wasn't written: %v", err)
	}

	viper.Set("pluginLocalDisable", []string{"not/a/folder"})
	if err := preparePull(dir); err == nil {
		t.Error("a pull would continue without the local mu-plugin")
	}
}
