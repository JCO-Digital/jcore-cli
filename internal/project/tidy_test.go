package project

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/viper"
)

func obsoletePaths(files []ObsoleteFile) []string {
	var paths []string
	for _, f := range files {
		paths = append(paths, f.Path)
	}
	return paths
}

func TestObsoleteFiles(t *testing.T) {
	viper.Reset()
	t.Cleanup(viper.Reset)
	dir := t.TempDir()

	writeProjectFile(t, dir, "docker-compose.yml", "services: {}\n", true)
	writeProjectFile(t, dir, ".config/tls-entrypoint.sh", "#!/bin/bash\n", true)
	writeProjectFile(t, dir, ".config/docker-entrypoint.sh", "#!/bin/bash\n# customised\n", false)
	writeProjectFile(t, dir, ".config/scripts/importdb", "#!/bin/bash\n", true)
	writeProjectFile(t, dir, ".config/scripts/parts/db-fetch.bash", "# part\n", true)
	writeProjectFile(t, dir, ".config/scripts/importmedia", "#!/bin/bash\n", true)
	writeProjectFile(t, dir, ".config/scripts/importmedia", "#!/bin/bash\n# changed\n", false)
	writeProjectFile(t, dir, ".config/scripts/export-remote-db.sh", "# the project's own\n", false)
	writeProjectFile(t, dir, "build.mjs", "// no longer scaffolded, but used\n", true)

	files, err := ObsoleteFiles(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{".config/scripts/importdb", ".config/scripts/parts/db-fetch.bash", ".config/tls-entrypoint.sh", "docker-compose.yml"}
	if got := obsoletePaths(files); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("ObsoleteFiles() = %v, want %v", got, want)
	}

	if err := RemoveObsoleteFiles(dir, files); err != nil {
		t.Fatal(err)
	}
	for _, f := range want {
		if fileExists(dir, f) {
			t.Errorf("%s still exists", f)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, ".config/scripts/parts")); err == nil {
		t.Error("the emptied .config/scripts/parts folder is left over")
	}
	for _, f := range []string{".config/docker-entrypoint.sh", ".config/scripts/importmedia", ".config/scripts/export-remote-db.sh", "build.mjs"} {
		if !fileExists(dir, f) {
			t.Errorf("%s was deleted", f)
		}
	}
	checksums, _ := LoadChecksums(dir)
	if _, ok := checksums["docker-compose.yml"]; ok {
		t.Error("the deleted docker-compose.yml's checksum is left over")
	}
}

// A *PullLegacy setting keeps the legacy scripts, and a customised
// docker-compose.yml keeps everything in .config.
func TestObsoleteFiles_StillUsed(t *testing.T) {
	viper.Reset()
	t.Cleanup(viper.Reset)
	dir := t.TempDir()
	writeProjectFile(t, dir, ".config/scripts/importdb", "#!/bin/bash\n", true)
	writeProjectFile(t, dir, ".config/tls-entrypoint.sh", "#!/bin/bash\n", true)

	viper.Set("dbPullLegacy", true)
	files, err := ObsoleteFiles(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := obsoletePaths(files); len(got) != 1 || got[0] != ".config/tls-entrypoint.sh" {
		t.Errorf("ObsoleteFiles() with dbPullLegacy = %v, want only tls-entrypoint.sh", got)
	}

	viper.Set("dbPullLegacy", false)
	writeProjectFile(t, dir, "docker-compose.yml", "services: {}\n", true)
	writeProjectFile(t, dir, "docker-compose.yml", "services: {custom: {}}\n", false)
	if files, err := ObsoleteFiles(dir); err != nil || len(files) != 0 {
		t.Errorf("ObsoleteFiles() with a customised docker-compose.yml = %v, %v, want none", obsoletePaths(files), err)
	}
}
