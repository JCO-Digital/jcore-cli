package project

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	hcversion "github.com/hashicorp/go-version"
	"github.com/pelletier/go-toml/v2"
)

// CLIVersionFile records which jcore versions a project works with. It's
// committed with the project, and written by jcore only: see
// RecordCLIVersion.
const CLIVersionFile = ".jcore-version"

// MinCLIVersion is the oldest jcore that can run the project files this
// version scaffolds, updates or tidies away. Raise it whenever a change
// makes those files unusable for older versions (4.11.0 stopped
// scaffolding the .config entrypoints, which older versions mount;
// 4.13.0-beta.1 stopped scaffolding defaults.toml and env-values.toml,
// which older versions read).
//
// During a beta sprint, set it to the beta that brings the change (e.g.
// "4.12.0-beta.2"): the final 4.12.0 satisfies that too, while a plain
// "4.12.0" would lock out the betas.
const MinCLIVersion = "4.13.0-beta.1"

// CLIVersions is the content of CLIVersionFile.
type CLIVersions struct {
	// MinVersion is the oldest jcore that can run the project. jcore only
	// ever raises it.
	MinVersion string `toml:"minVersion"`
	// UpdatedBy is the jcore that last scaffolded or updated the project
	// files from its templates.
	UpdatedBy string `toml:"updatedBy"`
}

// ReadCLIVersions reads projectDir's CLIVersionFile. A project without one
// returns empty CLIVersions and no error.
func ReadCLIVersions(projectDir string) (CLIVersions, error) {
	var v CLIVersions
	content, err := os.ReadFile(filepath.Join(projectDir, CLIVersionFile))
	if errors.Is(err, fs.ErrNotExist) {
		return v, nil
	} else if err != nil {
		return v, err
	}
	if err := toml.Unmarshal(content, &v); err != nil {
		return v, fmt.Errorf("reading %s: %w", CLIVersionFile, err)
	}
	return v, nil
}

// RecordCLIVersion raises the project's minimum jcore version to
// MinCLIVersion (it's never lowered), and when updated is true records
// running (the running jcore's version) as the one that last updated the
// project files. Call it with updated for anything that writes the project
// files from the templates (create, init, update project), and without for
// other changes older versions can't handle (tidy). The file is only
// rewritten when something changes, so it stays out of most diffs.
func RecordCLIVersion(projectDir, running string, updated bool) error {
	current, err := ReadCLIVersions(projectDir)
	if err != nil {
		return err
	}
	next := current
	if older, err := versionLess(current.MinVersion, MinCLIVersion); err != nil || older {
		// An unreadable minimum is replaced rather than kept forever.
		next.MinVersion = MinCLIVersion
	}
	if updated && running != "" && running != "dev" {
		next.UpdatedBy = strings.TrimPrefix(running, "v")
	}
	if next == current {
		return nil
	}

	var b strings.Builder
	b.WriteString("# Written by jcore: the jcore versions this project works with.\n")
	b.WriteString("# Commit it, but don't edit it by hand.\n\n")
	b.WriteString("# The oldest jcore that can run the project.\n")
	fmt.Fprintf(&b, "minVersion = %q\n", next.MinVersion)
	if next.UpdatedBy != "" {
		b.WriteString("# The jcore that last updated the project files from its templates.\n")
		fmt.Fprintf(&b, "updatedBy = %q\n", next.UpdatedBy)
	}
	return os.WriteFile(filepath.Join(projectDir, CLIVersionFile), []byte(b.String()), 0644)
}

// gitDescribeSuffix matches what `git describe` appends to a build made
// after the last tag ("v4.11.0-3-gabc1234-dirty"), as local builds are.
var gitDescribeSuffix = regexp.MustCompile(`-\d+-g[0-9a-fA-F]+(-dirty)?$|-dirty$`)

// ErrCLITooOld is wrapped by CheckCLIVersion's error when the running jcore
// is older than the project's minimum.
var ErrCLITooOld = errors.New("jcore is too old for this project")

// CheckCLIVersion compares running (the running jcore's version) with the
// project's minimum. It returns an error wrapping ErrCLITooOld if running
// is older, and a warning instead when that can't be relied on: running
// is a local build (its version comes from `git describe`, so it may
// already have the change the minimum asks for), or the file can't be
// read. A project without the file passes.
func CheckCLIVersion(projectDir, running string) (warning string, err error) {
	v, err := ReadCLIVersions(projectDir)
	if err != nil {
		return fmt.Sprintf("Warning: can't check which jcore versions this project needs: %v", err), nil
	}
	if v.MinVersion == "" {
		return "", nil
	}

	localBuild := running == "dev" || gitDescribeSuffix.MatchString(running)
	older, cmpErr := versionLess(gitDescribeSuffix.ReplaceAllString(running, ""), v.MinVersion)
	switch {
	case cmpErr != nil && localBuild:
		return "", nil // "dev": nothing to compare
	case cmpErr != nil:
		return fmt.Sprintf("Warning: can't check which jcore versions this project needs: %v", cmpErr), nil
	case !older:
		return "", nil
	case localBuild:
		return fmt.Sprintf("Warning: this project needs jcore %s or later. This is a local build of %s, so it may be recent enough.", v.MinVersion, running), nil
	}
	update := "jcore update self"
	if mv, err := hcversion.NewVersion(v.MinVersion); err == nil && mv.Prerelease() != "" {
		update += " --beta"
	}
	return "", fmt.Errorf("%w: it needs jcore %s or later, and this is %s. Run `%s` to update", ErrCLITooOld, v.MinVersion, running, update)
}

// versionLess reports whether version a is older than b. An empty a counts
// as older than anything.
func versionLess(a, b string) (bool, error) {
	if a == "" {
		return true, nil
	}
	va, err := hcversion.NewVersion(a)
	if err != nil {
		return false, fmt.Errorf("invalid version %q", a)
	}
	vb, err := hcversion.NewVersion(b)
	if err != nil {
		return false, fmt.Errorf("invalid version %q", b)
	}
	return va.LessThan(vb), nil
}
