package project

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/user"
	"path"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// composeMount is one entry of a service's volumes list.
type composeMount struct {
	// Source is the host path as written in the compose file ("./x",
	// "~/x", "/x"), for a bind mount; "" for a named or anonymous volume.
	Source string
	// Target is the absolute path in the container.
	Target string
	// Bind is true for a bind mount.
	Bind bool
	// ReadOnly is true for a read-only mount.
	ReadOnly bool
	// NoCreate is true for a long-syntax bind mount with
	// bind.create_host_path: false, whose source compose never creates.
	NoCreate bool
}

// composeHostPath is a host path docker compose creates when it's missing.
type composeHostPath struct {
	// Path is the absolute host path.
	Path string
	// File is true when docker creates it as an (empty) file rather than
	// a directory: the mount point for a file bind-mounted into a folder
	// that is itself bind-mounted.
	File bool
	// Check is true when the folder has to be writable by the user.
	Check bool
}

// composeServiceMounts parses the compose files projectDir runs on (see
// ResolveComposeFiles) and returns each service's volumes, merged across
// the files the way compose merges them: by target, with later files
// winning, and !reset or !override replacing the list. A missing or
// unparsable file is skipped; compose itself reports the latter.
func composeServiceMounts(projectDir string) (map[string][]composeMount, error) {
	setup, err := ResolveComposeFiles(projectDir)
	if err != nil {
		return nil, err
	}

	type serviceMounts struct {
		order    []string
		byTarget map[string]composeMount
	}
	merged := make(map[string]*serviceMounts)

	for _, file := range setup.Files {
		raw, err := os.ReadFile(filepath.Join(projectDir, file))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		} else if err != nil {
			return nil, err
		}

		var doc yaml.Node
		if err := yaml.Unmarshal(raw, &doc); err != nil || len(doc.Content) == 0 {
			continue
		}
		services := mappingValue(doc.Content[0], "services")
		if services == nil || services.Kind != yaml.MappingNode {
			continue
		}

		for i := 0; i+1 < len(services.Content); i += 2 {
			name := services.Content[i].Value
			volumes := mappingValue(services.Content[i+1], "volumes")
			if volumes == nil {
				continue
			}

			sm := merged[name]
			if sm == nil || volumes.Tag == "!reset" || volumes.Tag == "!override" {
				sm = &serviceMounts{byTarget: make(map[string]composeMount)}
				merged[name] = sm
			}
			if volumes.Kind != yaml.SequenceNode {
				continue
			}
			for _, item := range volumes.Content {
				m, ok := parseComposeMount(item)
				if !ok {
					continue
				}
				if _, seen := sm.byTarget[m.Target]; !seen {
					sm.order = append(sm.order, m.Target)
				}
				sm.byTarget[m.Target] = m
			}
		}
	}

	result := make(map[string][]composeMount, len(merged))
	for name, sm := range merged {
		for _, target := range sm.order {
			result[name] = append(result[name], sm.byTarget[target])
		}
	}
	return result, nil
}

// parseComposeMount parses a volumes entry in either the short
// ("<source>:<target>[:<mode>]") or the long (mapping) syntax.
func parseComposeMount(node *yaml.Node) (composeMount, bool) {
	switch node.Kind {
	case yaml.ScalarNode:
		return parseShortMount(node.Value)
	case yaml.MappingNode:
		var long struct {
			Type     string `yaml:"type"`
			Source   string `yaml:"source"`
			Target   string `yaml:"target"`
			ReadOnly bool   `yaml:"read_only"`
			Bind     struct {
				CreateHostPath *bool `yaml:"create_host_path"`
			} `yaml:"bind"`
		}
		if err := node.Decode(&long); err != nil || !strings.HasPrefix(long.Target, "/") {
			return composeMount{}, false
		}
		m := composeMount{Target: path.Clean(long.Target), ReadOnly: long.ReadOnly}
		if long.Type == "bind" {
			m.Bind = true
			m.Source = long.Source
			m.NoCreate = long.Bind.CreateHostPath != nil && !*long.Bind.CreateHostPath
		}
		return m, true
	}
	return composeMount{}, false
}

// parseShortMount parses a short-syntax volumes entry. Its source is a bind
// mount if it's a path (starting with ".", "/" or "~") and a named volume
// otherwise; an entry with just a target is an anonymous volume. The source
// may contain a ${VAR:-default} expansion, whose colons don't separate
// fields.
func parseShortMount(entry string) (composeMount, bool) {
	fields := splitShortMount(strings.TrimSpace(entry))

	var m composeMount
	switch len(fields) {
	case 1:
		m.Target = fields[0]
	case 2, 3:
		m.Source, m.Target = fields[0], fields[1]
		if len(fields) == 3 {
			for _, opt := range strings.Split(fields[2], ",") {
				if opt == "ro" {
					m.ReadOnly = true
				}
			}
		}
	default:
		return composeMount{}, false
	}
	if !strings.HasPrefix(m.Target, "/") {
		return composeMount{}, false
	}
	m.Target = path.Clean(m.Target)

	if m.Source != "" {
		m.Bind = strings.HasPrefix(m.Source, ".") || strings.HasPrefix(m.Source, "/") ||
			strings.HasPrefix(m.Source, "~") || strings.HasPrefix(m.Source, "$")
		if !m.Bind {
			m.Source = "" // a named volume
		}
	}
	return m, true
}

// splitShortMount splits a short-syntax volumes entry on the colons that
// aren't inside a ${...} expansion.
func splitShortMount(entry string) []string {
	var fields []string
	depth, start := 0, 0
	for i := 0; i < len(entry); i++ {
		switch {
		case entry[i] == '$' && i+1 < len(entry) && entry[i+1] == '{':
			depth++
			i++
		case entry[i] == '}' && depth > 0:
			depth--
		case entry[i] == ':' && depth == 0:
			fields = append(fields, entry[start:i])
			start = i + 1
		}
	}
	return append(fields, entry[start:])
}

// resolveHostPath resolves a bind-mount source to an absolute host path the
// way compose does: relative to the project root, or to the home folder for
// "~". Sources with a variable in them aren't resolved.
func resolveHostPath(projectDir, source string) (string, bool) {
	switch {
	case source == "" || strings.Contains(source, "$"):
		return "", false
	case source == "~" || strings.HasPrefix(source, "~/"):
		home, err := os.UserHomeDir()
		if err != nil {
			return "", false
		}
		return filepath.Join(home, strings.TrimPrefix(source, "~")), true
	case filepath.IsAbs(source):
		return filepath.Clean(source), true
	case strings.HasPrefix(source, "."):
		return filepath.Join(projectDir, source), true
	}
	return "", false
}

// ComposeHostPaths returns every host path docker compose would create when
// it's missing as the project starts, deduplicated and sorted:
//
//   - bind-mount sources, which compose creates as folders;
//   - mount points inside bind-mounted folders: a mount whose container
//     target lies inside another bind mount's target needs its mount point
//     to exist in that folder on the host. With ./wp-content mounted at
//     /var/www/html/wp-content and a mounts entry for ./build at
//     /var/www/html/wp-content/themes/site/build, that's
//     ./wp-content/themes/site/build.
//
// Docker creates all of these as root. Folders other than read-only
// bind-mount sources are marked to be checked for writability.
func ComposeHostPaths(projectDir string) ([]composeHostPath, error) {
	services, err := composeServiceMounts(projectDir)
	if err != nil {
		return nil, err
	}

	byPath := make(map[string]composeHostPath)
	add := func(hp composeHostPath) {
		if prev, ok := byPath[hp.Path]; ok {
			hp.Check = hp.Check || prev.Check
			hp.File = hp.File && prev.File
		}
		byPath[hp.Path] = hp
	}

	for _, mounts := range services {
		hostPaths := make(map[string]string) // target -> resolved host source
		for _, m := range mounts {
			if !m.Bind {
				continue
			}
			hostPath, ok := resolveHostPath(projectDir, m.Source)
			if !ok {
				continue
			}
			hostPaths[m.Target] = hostPath
			if m.NoCreate {
				continue
			}
			info, err := os.Stat(hostPath)
			if err == nil && !info.IsDir() {
				continue // a bind-mounted file, socket or device
			}
			add(composeHostPath{Path: hostPath, Check: !m.ReadOnly})
		}

		for _, m := range mounts {
			parent, ok := enclosingTarget(m.Target, hostPaths)
			if !ok {
				continue
			}
			rel := strings.TrimPrefix(strings.TrimPrefix(m.Target, parent), "/")
			hp := composeHostPath{
				Path:  filepath.Join(hostPaths[parent], filepath.FromSlash(rel)),
				Check: true,
			}
			if source, ok := hostPaths[m.Target]; ok && m.Bind {
				if info, err := os.Stat(source); err == nil && !info.IsDir() {
					hp.File, hp.Check = true, false
				}
			}
			add(hp)
		}
	}

	paths := make([]composeHostPath, 0, len(byPath))
	for _, hp := range byPath {
		paths = append(paths, hp)
	}
	sort.Slice(paths, func(i, j int) bool { return paths[i].Path < paths[j].Path })
	return paths, nil
}

// enclosingTarget returns the longest of targets' keys that target lies
// strictly inside.
func enclosingTarget(target string, targets map[string]string) (string, bool) {
	best := ""
	for t := range targets {
		if t == target {
			continue
		}
		prefix := strings.TrimSuffix(t, "/") + "/"
		if strings.HasPrefix(target, prefix) && len(t) > len(best) {
			best = t
		}
	}
	return best, best != ""
}

// EnsureComposeMountedFolders creates every ComposeHostPaths entry that
// doesn't exist yet as the current user, so docker never creates one
// itself, as root, when `docker compose up` runs. It then checks the
// folders are writable by the user - one docker created as root on an
// earlier start won't be - and returns an error naming the ones that
// aren't, so the start can be aborted before anything ends up owned by
// root. Existing paths are never modified.
func EnsureComposeMountedFolders(projectDir string) error {
	paths, err := ComposeHostPaths(projectDir)
	if err != nil {
		return err
	}

	var unwritable []string
	seen := make(map[string]bool)
	report := func(p string) {
		if !seen[p] {
			seen[p] = true
			unwritable = append(unwritable, p)
		}
	}

	for _, hp := range paths {
		info, err := os.Lstat(hp.Path)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			if err := createHostPath(hp); err != nil {
				if !errors.Is(err, fs.ErrPermission) {
					return fmt.Errorf("creating %s: %w", hp.Path, err)
				}
				report(nearestExisting(hp.Path))
			}
		case err != nil:
			return err
		case hp.Check && info.IsDir() && !dirWritable(hp.Path):
			report(hp.Path)
		}
	}

	if len(unwritable) == 0 {
		return nil
	}
	return unwritableFoldersError(unwritable)
}

// createHostPath creates hp, with any missing parent folders.
func createHostPath(hp composeHostPath) error {
	if !hp.File {
		return os.MkdirAll(hp.Path, 0755)
	}
	if err := os.MkdirAll(filepath.Dir(hp.Path), 0755); err != nil {
		return err
	}
	f, err := os.OpenFile(hp.Path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
	if err != nil {
		return err
	}
	return f.Close()
}

// nearestExisting returns p or its closest ancestor that exists.
func nearestExisting(p string) string {
	for {
		if _, err := os.Lstat(p); err == nil {
			return p
		}
		parent := filepath.Dir(p)
		if parent == p {
			return p
		}
		p = parent
	}
}

// dirWritable reports whether the current user can create files in dir,
// by creating (and removing) one.
func dirWritable(dir string) bool {
	f, err := os.CreateTemp(dir, ".jcore-write-test-*")
	if err != nil {
		return false
	}
	name := f.Name()
	f.Close()
	os.Remove(name)
	return true
}

// unwritableFoldersError explains which folders aren't writable and how to
// take them back.
func unwritableFoldersError(folders []string) error {
	var b strings.Builder
	b.WriteString("these folders the containers mount aren't writable by you, most likely because Docker created them as root:\n")
	for _, f := range folders {
		b.WriteString("  " + f + "\n")
	}
	if runtime.GOOS != "windows" {
		owner := "$USER:"
		if u, err := user.Current(); err == nil {
			owner = u.Username + ":"
		}
		fmt.Fprintf(&b, "Take them back with:\n  sudo chown -R %s %s", owner, strings.Join(quoteAll(folders), " "))
	} else {
		b.WriteString("Give your user write access to them, then start again.")
	}
	return errors.New(b.String())
}

// quoteAll shell-quotes paths that need it.
func quoteAll(paths []string) []string {
	quoted := make([]string, len(paths))
	for i, p := range paths {
		if strings.ContainsAny(p, " \t'\"$`\\") {
			p = "'" + strings.ReplaceAll(p, "'", `'\''`) + "'"
		}
		quoted[i] = p
	}
	return quoted
}
