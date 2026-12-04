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
	writeProjectFile(t, dir, "gone.js", "// deleted by hand\n", true)
	writeProjectFile(t, dir, ".md5sum.docker", "f5523de0955596bea06b19d7fb86bcfa  docker-compose.yml\n", false)
	writeProjectFile(t, dir, ".md5sum.package", "1a541f77008a93f9c237de667053429b  package.json\n", false)
	if err := os.Remove(filepath.Join(dir, "gone.js")); err != nil {
		t.Fatal(err)
	}

	files, err := ObsoleteFiles(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{".config/scripts/importdb", ".config/scripts/parts/db-fetch.bash", ".config/tls-entrypoint.sh", ".md5sum.docker", ".md5sum.package", "docker-compose.yml"}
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
	if _, ok := checksums["gone.js"]; ok {
		t.Error("the missing gone.js's checksum is left over")
	}
	if _, ok := checksums["build.mjs"]; !ok {
		t.Error("the kept build.mjs lost its checksum")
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

	// The .md5sum.* files go regardless: nothing reads them.
	writeProjectFile(t, dir, ".md5sum.docker", "f5523de0955596bea06b19d7fb86bcfa  docker-compose.yml\n", false)
	if files, err := ObsoleteFiles(dir); err != nil || len(files) != 1 || files[0].Path != ".md5sum.docker" {
		t.Errorf("ObsoleteFiles() with a customised docker-compose.yml and .md5sum.docker = %v, %v, want only .md5sum.docker", obsoletePaths(files), err)
	}
}

// PruneChecksums drops the checksums of missing files, and leaves the
// checksum file alone when there are none.
func TestPruneChecksums(t *testing.T) {
	dir := t.TempDir()
	writeProjectFile(t, dir, "kept.js", "// kept\n", true)
	writeProjectFile(t, dir, "sub/gone.js", "// deleted by hand\n", true)
	writeProjectFile(t, dir, "gone.php", "<?php\n", true)
	for _, f := range []string{"sub/gone.js", "gone.php"} {
		if err := os.Remove(filepath.Join(dir, filepath.FromSlash(f))); err != nil {
			t.Fatal(err)
		}
	}

	pruned, err := PruneChecksums(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(pruned, ","); got != "gone.php,sub/gone.js" {
		t.Fatalf("PruneChecksums() = %v, want [gone.php sub/gone.js]", pruned)
	}
	checksums, _ := LoadChecksums(dir)
	if len(checksums) != 1 || checksums["kept.js"] == "" {
		t.Errorf("checksums after pruning = %v, want only kept.js", checksums)
	}

	checksumPath := filepath.Join(dir, ".file.checksums.json")
	before, _ := os.Stat(checksumPath)
	if pruned, err := PruneChecksums(dir); err != nil || pruned != nil {
		t.Fatalf("second PruneChecksums() = %v, %v, want nothing", pruned, err)
	}
	if after, _ := os.Stat(checksumPath); !after.ModTime().Equal(before.ModTime()) {
		t.Error("the checksum file was rewritten with nothing to prune")
	}
}
