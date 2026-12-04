package project

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/JCO-Digital/jcore/container"
)

const (
	// RuntimeConfigRelDir is where jcore writes the container entrypoints,
	// scripts and nginx config on every start, mounted at /opt/jcore (and
	// its nginx folder at /etc/nginx/conf.d) by the generated compose file.
	RuntimeConfigRelDir = ".jcore/config"
	// LegacyConfigRelDir is where projects used to carry those files
	// themselves, scaffolded from the template and then left to go stale.
	// It also holds the project's own hooks: entrypoint.d/*.sh and
	// nginx/server.d/*.conf.
	LegacyConfigRelDir = ".config"

	// nginxServerDir holds project-specific server config, included by the
	// generated site.conf.
	nginxServerDir = "nginx/server.d"
)

// templatedRuntimeFiles are rendered with the project's TemplateData.
var templatedRuntimeFiles = []string{"nginx/site.conf"}

// RuntimeConfig reports what WriteRuntimeConfig did with a project's own
// .config files.
type RuntimeConfig struct {
	// InUse lists the .config files (relative to the project root) used
	// instead of jcore's built-in ones, because they have local changes.
	InUse []string
	// Unused lists the .config files that are no longer used, since they
	// have no local changes.
	Unused []string
}

// WriteRuntimeConfig (re)writes .jcore/config from jcore's built-in
// entrypoints, scripts and nginx config (container/runtime), rendering the
// templated ones with data.
//
// A project file in .config with local changes (or no stored checksum to
// tell) is used instead of its built-in counterpart, so a customised
// project keeps working until the change has moved into a hook. For nginx
// that's all or nothing: a customised .config/nginx/site.conf brings the
// whole .config/nginx folder along, since it may include other files from
// it. Otherwise the project's .config/nginx/server.d/*.conf are copied
// next to the built-in config, which includes them.
func WriteRuntimeConfig(projectDir string, data TemplateData) (RuntimeConfig, error) {
	sources, err := classifyRuntimeConfig(projectDir)
	if err != nil {
		return RuntimeConfig{}, err
	}
	dest := filepath.Join(projectDir, RuntimeConfigRelDir)

	// Files are rewritten in place rather than the folder recreated: it's
	// bind-mounted into running containers. Only the nginx folder is
	// emptied first, since nginx loads every *.conf in it.
	if err := os.MkdirAll(filepath.Join(dest, "nginx"), 0755); err != nil {
		return sources.RuntimeConfig, err
	}
	if err := emptyDir(filepath.Join(dest, "nginx")); err != nil {
		return sources.RuntimeConfig, err
	}
	if sources.customNginx {
		err = copyLegacyNginx(projectDir, dest, data)
	} else {
		err = copyNginxServerDir(projectDir, dest)
	}
	if err != nil {
		return sources.RuntimeConfig, err
	}

	for _, rel := range sources.files {
		if sources.customNginx && strings.HasPrefix(rel, "nginx/") {
			continue // copied along with the whole folder
		}
		var content []byte
		if sources.useLegacy[rel] {
			content, err = os.ReadFile(filepath.Join(projectDir, LegacyConfigRelDir, filepath.FromSlash(rel)))
		} else {
			content, err = container.RuntimeAssets.ReadFile("runtime/" + rel)
		}
		if err != nil {
			return sources.RuntimeConfig, err
		}
		if slices.Contains(templatedRuntimeFiles, rel) {
			if content, err = renderTemplate(rel, content, data); err != nil {
				return sources.RuntimeConfig, fmt.Errorf("rendering %s: %w", rel, err)
			}
		}
		if err := writeRuntimeFile(filepath.Join(dest, filepath.FromSlash(rel)), content); err != nil {
			return sources.RuntimeConfig, err
		}
	}
	return sources.RuntimeConfig, nil
}

// runtimeSources is where each built-in runtime file comes from in a
// project (see WriteRuntimeConfig).
type runtimeSources struct {
	RuntimeConfig
	// files lists every built-in runtime file, relative to container/runtime.
	files []string
	// useLegacy marks the files whose project copy in .config is used.
	useLegacy map[string]bool
	// customNginx is true when the project's whole .config/nginx folder is
	// used, because its site.conf has local changes.
	customNginx bool
}

// classifyRuntimeConfig works out, without writing anything, which of the
// project's own .config files are used instead of the built-in ones, and
// which are no longer used.
func classifyRuntimeConfig(projectDir string) (runtimeSources, error) {
	src := runtimeSources{useLegacy: map[string]bool{}}
	var err error
	if src.customNginx, err = hasLocalChanges(projectDir, path.Join(LegacyConfigRelDir, "nginx/site.conf")); err != nil {
		return src, err
	}

	err = fs.WalkDir(container.RuntimeAssets, "runtime", func(assetPath string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel := strings.TrimPrefix(assetPath, "runtime/")
		legacyRel := path.Join(LegacyConfigRelDir, rel)
		src.files = append(src.files, rel)

		isNginx := strings.HasPrefix(rel, "nginx/")
		useLegacy := src.customNginx && isNginx
		if !isNginx {
			if useLegacy, err = hasLocalChanges(projectDir, legacyRel); err != nil {
				return err
			}
		}
		src.useLegacy[rel] = useLegacy
		switch {
		case useLegacy && isNginx:
			// The whole folder is used; site.conf decided it.
			if rel == "nginx/site.conf" {
				src.InUse = append(src.InUse, legacyRel)
			}
		case useLegacy:
			src.InUse = append(src.InUse, legacyRel)
		case fileExists(projectDir, filepath.FromSlash(legacyRel)):
			src.Unused = append(src.Unused, legacyRel)
		}
		return nil
	})
	return src, err
}

// hasLocalChanges reports whether the project file at relPath exists and
// differs from its stored checksum, or has none to compare with.
func hasLocalChanges(projectDir, relPath string) (bool, error) {
	if !fileExists(projectDir, filepath.FromSlash(relPath)) {
		return false, nil
	}
	unmodified, err := CompareChecksum(projectDir, relPath, true)
	return !unmodified, err
}

// copyLegacyNginx copies the project's whole .config/nginx folder to
// dest/nginx, rendering site.conf.
func copyLegacyNginx(projectDir, dest string, data TemplateData) error {
	src := filepath.Join(projectDir, LegacyConfigRelDir, "nginx")
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		target := filepath.Join(dest, "nginx", rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0755)
		}
		content, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		if rel == "site.conf" {
			if content, err = renderTemplate("site.conf", content, data); err != nil {
				return fmt.Errorf("rendering %s: %w", p, err)
			}
		}
		return os.WriteFile(target, content, 0644)
	})
}

// copyNginxServerDir copies the project's .config/nginx/server.d/*.conf to
// dest/nginx/server.d, which the built-in site.conf includes. The folder is
// created even when there's nothing to copy, so the include always
// resolves.
func copyNginxServerDir(projectDir, dest string) error {
	target := filepath.Join(dest, filepath.FromSlash(nginxServerDir))
	if err := os.MkdirAll(target, 0755); err != nil {
		return err
	}
	matches, err := filepath.Glob(filepath.Join(projectDir, LegacyConfigRelDir, filepath.FromSlash(nginxServerDir), "*.conf"))
	if err != nil {
		return err
	}
	for _, m := range matches {
		content, err := os.ReadFile(m)
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(target, filepath.Base(m)), content, 0644); err != nil {
			return err
		}
	}
	return nil
}

// writeRuntimeFile writes content to target, executable if it's a script.
func writeRuntimeFile(target string, content []byte) error {
	if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
		return err
	}
	mode := os.FileMode(0644)
	if strings.HasSuffix(target, ".sh") || filepath.Base(filepath.Dir(target)) == "scripts" {
		mode = 0755
	}
	if err := os.WriteFile(target, content, mode); err != nil {
		return err
	}
	// WriteFile only applies mode to new files.
	return os.Chmod(target, mode)
}

// emptyDir removes everything inside dir, but not dir itself.
func emptyDir(dir string) error {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	for _, e := range entries {
		if err := os.RemoveAll(filepath.Join(dir, e.Name())); err != nil {
			return err
		}
	}
	return nil
}

// runtimeConfigNotices explains what became of the project's own .config
// files, or returns nothing if it has none. Unused files are only reported
// while the generated compose file is in use: a customised
// docker-compose.yml still mounts .config itself.
func runtimeConfigNotices(rc RuntimeConfig, compose ComposeSetup) []string {
	var notices []string
	for _, f := range rc.InUse {
		hook := "the .config/entrypoint.d/*.sh hooks"
		hint := ""
		if strings.HasPrefix(f, LegacyConfigRelDir+"/nginx/") {
			hook = ".config/nginx/server.d/*.conf"
			// Older jcore versions filled in the remote domain, which
			// counts as a change; the built-in config does that itself.
			hint = " If the only change is the remote domain in proxy_pass, just delete it."
		}
		notices = append(notices, fmt.Sprintf("Warning: %s has local changes, so jcore still uses it instead of its built-in copy, and it no longer gets updates. Move the project-specific parts into %s, then delete it.%s", f, hook, hint))
	}
	if len(rc.Unused) > 0 && !slices.Contains(compose.Files, LegacyComposeFile) {
		notices = append(notices, fmt.Sprintf("These files are no longer used: jcore generates them in %s on every start. They have no local changes, so once everyone on the project runs jcore %s or later, delete them with `jcore tidy`:\n  %s", RuntimeConfigRelDir, MinCLIVersion, strings.Join(rc.Unused, "\n  ")))
	}
	return notices
}

// UsesProjectEntrypoint reports whether the project's own, customised
// .config/docker-entrypoint.sh runs instead of jcore's built-in one (see
// WriteRuntimeConfig).
func UsesProjectEntrypoint(projectDir string) bool {
	custom, err := hasLocalChanges(projectDir, path.Join(LegacyConfigRelDir, "docker-entrypoint.sh"))
	return err == nil && custom
}
