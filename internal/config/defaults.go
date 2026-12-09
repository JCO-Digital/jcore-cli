package config

import (
	"io/fs"
	"os"
	"path"
	"path/filepath"

	"github.com/JCO-Digital/jcore/container"
	"github.com/pelletier/go-toml/v2"
)

// ProjectDefaultsFileName is the per-template defaults file older jcore
// versions scaffolded into every project. jcore now uses the template's
// built-in copy instead (see DefaultsLayer), and `jcore tidy` removes the
// project's copy.
const ProjectDefaultsFileName = "defaults.toml"

// TemplateDefaults returns the built-in defaults of template (its
// defaults.toml in the embedded template assets), branch-adjusted and
// without the settings a project file may not set. An unknown template, or
// one without defaults, yields an empty map.
func TemplateDefaults(template, branch string) map[string]any {
	values := map[string]any{}
	if template == "" {
		return values
	}
	raw, err := fs.ReadFile(container.TemplateAssets, path.Join("templates", template, ProjectDefaultsFileName))
	if err != nil {
		return values
	}
	decoded := map[string]any{}
	if err := toml.Unmarshal(raw, &decoded); err != nil {
		return values
	}
	top, branches := splitBranchTables(decoded)
	values, _ = allowedOnly(applyBranch(top, branches, branch), ScopeProject)
	return values
}

// NamedTemplate returns the template the project's own config names: its
// .localConfig.toml or jcore.toml (in that order), branch-adjusted. It's ""
// when neither names one; unlike project.ProjectTemplate it never looks at
// defaults.toml and never guesses.
func NamedTemplate(projectRoot, branch string) string {
	for _, scope := range []Scope{ScopeLocal, ScopeProject} {
		store, err := OpenStore(scope, projectRoot, branch)
		if err != nil {
			continue
		}
		if v, ok := store.Get("template"); ok {
			if t, ok := v.(string); ok && t != "" {
				return t
			}
		}
	}
	return ""
}

// HasProjectDefaultsFile reports whether projectRoot still has its own
// defaults.toml.
func HasProjectDefaultsFile(projectRoot string) bool {
	_, err := os.Stat(filepath.Join(projectRoot, ProjectDefaultsFileName))
	return err == nil
}

// DefaultsLayer returns the template defaults layer of projectRoot's
// config, between the schema defaults and the global config, and where it
// comes from, for messages:
//
//   - the project's own defaults.toml, while it has one;
//   - otherwise the built-in defaults of the template its jcore.toml (or
//     .localConfig.toml) names;
//   - otherwise nothing: a project that names no template keeps only the
//     schema defaults, as it always has.
//
// Values are branch-adjusted, without the settings a project file may not
// set, but not normalized.
func DefaultsLayer(projectRoot, branch string) (values map[string]any, source string) {
	if projectRoot == "" {
		return map[string]any{}, ""
	}
	if HasProjectDefaultsFile(projectRoot) {
		return projectDefaultsFile(projectRoot, branch), ProjectDefaultsFileName
	}
	if t := NamedTemplate(projectRoot, branch); t != "" {
		return TemplateDefaults(t, branch), "the " + t + " template"
	}
	return map[string]any{}, ""
}

// ReadProjectDefaultsFile returns the settings in projectRoot's own
// defaults.toml: its top-level ones and each "branch-<name>" table's, all
// without the settings a project file may not set. A missing file yields
// empty maps.
func ReadProjectDefaultsFile(projectRoot string) (top map[string]any, branches map[string]map[string]any, err error) {
	decoded, err := parseTOMLFile(filepath.Join(projectRoot, ProjectDefaultsFileName))
	if err != nil {
		return nil, nil, err
	}
	top, branches = splitBranchTables(decoded)
	top, _ = allowedOnly(top, ScopeProject)
	for name, table := range branches {
		branches[name], _ = allowedOnly(table, ScopeProject)
	}
	return top, branches, nil
}

// Normalize converts a decoded TOML value to the plain Go type the rest of
// jcore uses (int, []string), as Store.Get does.
func Normalize(v any) any {
	return normalizeValue(v)
}
