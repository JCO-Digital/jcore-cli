package project

import (
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/JCO-Digital/jcore/internal/config"
	"github.com/spf13/viper"
)

// ObsoleteFile is a project file jcore no longer uses.
type ObsoleteFile struct {
	// Path is relative to the project root, with forward slashes.
	Path string
	// Reason says what replaced it.
	Reason string
}

// legacyScriptsDir holds the scripts older jcore versions ran in the
// wordpress container to pull from production, replaced by `jcore pull`.
const legacyScriptsDir = LegacyConfigRelDir + "/scripts/"

// legacyPullSettings make `jcore pull` still run the legacy scripts.
var legacyPullSettings = []string{"dbPullLegacy", "pluginPullLegacy", "themePullLegacy", "mediaPullLegacy"}

// ObsoleteFiles returns the files in projectDir that jcore has replaced
// and that have no local changes (they match their stored checksum), so
// deleting them loses nothing:
//
//   - docker-compose.yml, replaced by the generated compose.jcore.yml;
//   - the .config entrypoints, scripts and nginx config, now generated in
//     .jcore/config (see WriteRuntimeConfig);
//   - the legacy pull scripts in .config/scripts, replaced by `jcore pull`,
//     unless a *PullLegacy setting still uses them.
//
// While a customised docker-compose.yml is in use, nothing in .config is
// returned, since that file mounts .config itself. Files jcore merely
// stopped scaffolding aren't returned either: the project may still use
// them (a build script, say).
//
// Older jcore versions still use these files, so they should only be
// deleted once everyone on the project runs a version that doesn't.
func ObsoleteFiles(projectDir string) ([]ObsoleteFile, error) {
	compose, err := ResolveComposeFiles(projectDir)
	if err != nil {
		return nil, err
	}
	if slices.Contains(compose.Files, LegacyComposeFile) {
		return nil, nil
	}

	var files []ObsoleteFile
	// It's also unused, but kept, when it has local changes and the project
	// has the mounts setting or a compose.override.yml: those changes may
	// still need moving.
	if changed, err := hasLocalChanges(projectDir, LegacyComposeFile); err != nil {
		return nil, err
	} else if fileExists(projectDir, LegacyComposeFile) && !changed {
		files = append(files, ObsoleteFile{LegacyComposeFile, "replaced by the generated " + GeneratedComposeFile})
	}

	runtime, err := classifyRuntimeConfig(projectDir)
	if err != nil {
		return nil, err
	}
	for _, f := range runtime.Unused {
		files = append(files, ObsoleteFile{f, "generated in " + RuntimeConfigRelDir})
	}

	if !slices.ContainsFunc(legacyPullSettings, viper.GetBool) {
		checksums, err := LoadChecksums(projectDir)
		if err != nil {
			return nil, err
		}
		for rel := range checksums {
			if !strings.HasPrefix(rel, legacyScriptsDir) || slices.Contains(runtime.Unused, rel) || slices.Contains(runtime.InUse, rel) {
				continue
			}
			if changed, err := hasLocalChanges(projectDir, rel); err != nil || changed || !fileExists(projectDir, filepath.FromSlash(rel)) {
				continue
			}
			files = append(files, ObsoleteFile{rel, "legacy pull script, replaced by jcore pull"})
		}
	}

	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	return files, nil
}

// RemoveObsoleteFiles deletes files (see ObsoleteFiles) from projectDir,
// along with any folders left empty and the stored checksums of every file
// that's now missing (see PruneChecksums), and raises the project's minimum
// jcore version (see RecordCLIVersion), since older versions still use them.
func RemoveObsoleteFiles(projectDir string, files []ObsoleteFile) error {
	for _, f := range files {
		if err := os.Remove(filepath.Join(projectDir, filepath.FromSlash(f.Path))); err != nil && !os.IsNotExist(err) {
			return err
		}
		removeEmptyParents(projectDir, path.Dir(f.Path))
	}
	if _, err := PruneChecksums(projectDir); err != nil {
		return err
	}
	return RecordCLIVersion(projectDir, config.AppVersion, false)
}

// PruneChecksums removes the stored checksums of files that no longer exist
// in projectDir and returns their paths, sorted. They're of no use: "jcore
// update" recreates missing files whatever their checksum says. The
// checksum file is only rewritten when something was removed.
func PruneChecksums(projectDir string) ([]string, error) {
	checksums, err := LoadChecksums(projectDir)
	if err != nil {
		return nil, err
	}
	var removed []string
	for rel := range checksums {
		if _, err := os.Stat(filepath.Join(projectDir, filepath.FromSlash(rel))); os.IsNotExist(err) {
			delete(checksums, rel)
			removed = append(removed, rel)
		}
	}
	if len(removed) == 0 {
		return nil, nil
	}
	sort.Strings(removed)
	return removed, SaveChecksums(projectDir, checksums)
}

// removeEmptyParents removes rel (a folder relative to projectDir) and its
// parents while they're empty, stopping at the project root.
func removeEmptyParents(projectDir, rel string) {
	for rel != "." && rel != "/" && rel != "" {
		if os.Remove(filepath.Join(projectDir, filepath.FromSlash(rel))) != nil {
			return // not empty, or gone
		}
		rel = path.Dir(rel)
	}
}
