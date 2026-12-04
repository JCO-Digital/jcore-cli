package project

import (
	"fmt"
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

// legacyChecksumGlob matches the checksum files very old jcore versions
// kept in the project root (".md5sum.docker", ".md5sum.package" and so on),
// replaced by the checksum file (constants.ChecksumFile).
const legacyChecksumGlob = ".md5sum.*"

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
//     unless a *PullLegacy setting still uses them;
//   - the .md5sum.* checksum files of very old jcore versions, which
//     nothing reads any more;
//   - defaults.toml and env-values.toml, now built into jcore. Values the
//     project changed in them move to jcore.toml (see ConfigMoves), so
//     these go even with local changes.
//
// While a customised docker-compose.yml is in use, nothing in .config is
// returned, since that file mounts .config itself. Files jcore merely
// stopped scaffolding aren't returned either: the project may still use
// them (a build script, say).
//
// Older jcore versions still use these files, so they should only be
// deleted once everyone on the project runs a version that doesn't.
func ObsoleteFiles(projectDir string) ([]ObsoleteFile, error) {
	var files []ObsoleteFile
	legacyChecksums, err := filepath.Glob(filepath.Join(projectDir, legacyChecksumGlob))
	if err != nil {
		return nil, err
	}
	for _, f := range legacyChecksums {
		if info, err := os.Stat(f); err == nil && info.Mode().IsRegular() {
			files = append(files, ObsoleteFile{filepath.Base(f), "checksum file of a very old jcore"})
		}
	}

	if config.HasProjectDefaultsFile(projectDir) {
		files = append(files, ObsoleteFile{config.ProjectDefaultsFileName, "built into jcore; jcore.toml names the template"})
	}
	if fileExists(projectDir, LegacyEnvValuesFile) {
		files = append(files, ObsoleteFile{LegacyEnvValuesFile, "built into jcore"})
	}

	compose, err := ResolveComposeFiles(projectDir)
	if err != nil {
		return nil, err
	}
	if slices.Contains(compose.Files, LegacyComposeFile) {
		sortObsoleteFiles(files)
		return files, nil
	}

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

	sortObsoleteFiles(files)
	return files, nil
}

func sortObsoleteFiles(files []ObsoleteFile) {
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
}

// RemoveObsoleteFiles deletes files (see ObsoleteFiles) from projectDir,
// along with any folders left empty and the stored checksums of every file
// that's now missing (see PruneChecksums), and raises the project's minimum
// jcore version (see RecordCLIVersion), since older versions still use them.
// First it writes the values the files' removal moves (see ConfigMoves) to
// jcore.toml.
func RemoveObsoleteFiles(projectDir string, files []ObsoleteFile) error {
	moves, err := ConfigMoves(projectDir, files)
	if err != nil {
		return err
	}
	if err := applyConfigMoves(projectDir, moves); err != nil {
		return fmt.Errorf("updating jcore.toml: %w", err)
	}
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
