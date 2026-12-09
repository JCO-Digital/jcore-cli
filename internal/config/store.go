package config

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/pelletier/go-toml/v2"
)

// Store reads and writes exactly one scope's TOML file. Unlike the
// package-level viper singleton (which merges every scope together and
// lower-cases every key internally, corrupting the camelCase keys used
// throughout jcore.toml/config.toml on write), Store operates on a plain
// map decoded/encoded with go-toml/v2 directly, so key casing round-trips
// exactly and each scope can be inspected independently.
//
// A file may also contain one or more "branch-<name>" tables — per-branch
// overrides, e.g. a different remoteHost while on a "staging" branch. Store
// keeps these separate from the top-level settings (data) so Get/All can
// report the branch-adjusted effective value while Set/Unset only ever
// touch the top-level settings, and Save round-trips every branch table
// whether or not it matches the currently active branch.
type Store struct {
	scope    Scope
	path     string
	branch   string
	data     map[string]any
	branches map[string]map[string]any
}

// OpenStore loads the TOML file for scope. A missing file is not an error —
// it just yields an empty Store, ready to be written to via Set/Save.
// branch is the currently checked-out git branch (see project.CurrentBranch);
// pass "" to disable branch overrides entirely (e.g. outside a project).
// Branch overrides only apply to project files: the global config's branch
// tables are kept on Save but never applied.
func OpenStore(scope Scope, projectRoot string, branch string) (*Store, error) {
	path, err := GetConfigPath(scope, projectRoot)
	if err != nil {
		return nil, err
	}
	if scope == ScopeGlobal {
		branch = ""
	}

	decoded, err := parseTOMLFile(path)
	if err != nil {
		return nil, fmt.Errorf("parsing %s: %w", path, err)
	}
	data, branches := splitBranchTables(decoded)

	return &Store{scope: scope, path: path, branch: branch, data: data, branches: branches}, nil
}

// Path returns the on-disk file this Store reads/writes.
func (s *Store) Path() string {
	return s.path
}

// Get returns the effective value of key in this scope's file only (not
// merged with any other scope): the active branch's override if one exists
// for key, otherwise the top-level value. Normalized to the Go type
// matching the setting's schema type where known.
func (s *Store) Get(key string) (any, bool) {
	v, _, ok := s.getWithSource(key)
	return v, ok
}

// getWithSource is like Get but also reports whether the value came from
// the active branch's override table rather than the top-level settings.
func (s *Store) getWithSource(key string) (value any, fromBranchOverride bool, ok bool) {
	key = CanonicalKey(key)
	if override, has := s.branches[s.branch]; s.branch != "" && has {
		if v, ok := override[key]; ok {
			return normalizeValue(v), true, true
		}
	}
	v, ok := s.data[key]
	if !ok {
		return nil, false, false
	}
	return normalizeValue(v), false, true
}

// TopLevel returns key's value in this file's top-level settings, ignoring
// every branch override table.
func (s *Store) TopLevel(key string) (any, bool) {
	v, ok := s.data[CanonicalKey(key)]
	return normalizeValue(v), ok
}

// InBranch returns key's value in this file's "branch-<branch>" override
// table, if it sets one.
func (s *Store) InBranch(branch, key string) (any, bool) {
	v, ok := s.branches[branch][CanonicalKey(key)]
	return normalizeValue(v), ok
}

// SourceIsBranchOverride reports whether key's effective value in this
// scope's file comes from the active branch's override table rather than
// its top-level settings.
func (s *Store) SourceIsBranchOverride(key string) bool {
	_, fromBranch, _ := s.getWithSource(key)
	return fromBranch
}

// All returns every key/value explicitly set in this scope's file
// (branch-adjusted), with values normalized to plain Go types.
func (s *Store) All() map[string]any {
	effective := applyBranch(s.data, s.branches, s.branch)
	out := make(map[string]any, len(effective))
	for k, v := range effective {
		out[k] = normalizeValue(v)
	}
	return out
}

// Set stores value for key in this scope's top-level settings, coercing it
// to the type declared in the setting's schema (if key is a known
// setting). rawValue may already be the correct Go type (e.g. a bool from
// a TUI toggle) or a string (e.g. from `jcore config set`, or a
// comma-separated list for TypeStringSlice). Use SetForBranch instead to
// write into a specific branch override table.
func (s *Store) Set(key string, rawValue any) error {
	key, value, err := canonicalizeAndCoerce(key, rawValue)
	if err != nil {
		return err
	}
	s.data[key] = value
	return nil
}

// SetForBranch stores value for key inside the "branch-<branch>" override
// table, creating that table if it doesn't exist yet. Use this instead of
// Set when editing a value that's currently effective *because* of that
// branch's override (Resolution.FromBranchOverride) — writing to the
// top-level settings instead wouldn't change anything observable, since
// the branch override still takes precedence over them.
func (s *Store) SetForBranch(branch, key string, rawValue any) error {
	key, value, err := canonicalizeAndCoerce(key, rawValue)
	if err != nil {
		return err
	}
	if s.branches == nil {
		s.branches = map[string]map[string]any{}
	}
	table := s.branches[branch]
	if table == nil {
		table = map[string]any{}
		s.branches[branch] = table
	}
	table[key] = value
	return nil
}

func canonicalizeAndCoerce(key string, rawValue any) (canonicalKey string, value any, err error) {
	canonicalKey = CanonicalKey(key)
	value = rawValue
	if def, ok := Lookup(canonicalKey); ok {
		coerced, err := coerceValue(def, rawValue)
		if err != nil {
			return canonicalKey, nil, err
		}
		value = coerced
	}
	return canonicalKey, value, nil
}

// Unset removes key from this scope's file's top-level settings. It's a
// no-op if key wasn't set there. It never touches branch override tables —
// use UnsetForBranch for that — so if the active branch overrides key, Get
// still returns that override's value after Unset.
func (s *Store) Unset(key string) error {
	delete(s.data, CanonicalKey(key))
	return nil
}

// UnsetForBranch removes key from the "branch-<branch>" override table, if
// that table exists and sets it. It's a no-op otherwise.
func (s *Store) UnsetForBranch(branch, key string) error {
	if table, ok := s.branches[branch]; ok {
		delete(table, CanonicalKey(key))
	}
	return nil
}

// Disallowed returns the keys set in this file, at the top level or in any
// branch table, whose scope class doesn't allow them here (see
// ScopeClass.Allows). They're ignored when the config is read.
func (s *Store) Disallowed() []string {
	seen := map[string]bool{}
	var keys []string
	check := func(table map[string]any) {
		for k := range table {
			if !Allowed(k, s.scope) && !seen[k] {
				seen[k] = true
				keys = append(keys, k)
			}
		}
	}
	check(s.data)
	for _, table := range s.branches {
		check(table)
	}
	sort.Strings(keys)
	return keys
}

// RemoveDisallowed deletes every Disallowed key from this file's top-level
// settings and branch tables, and returns them.
func (s *Store) RemoveDisallowed() []string {
	keys := s.Disallowed()
	for _, k := range keys {
		delete(s.data, k)
		for _, table := range s.branches {
			delete(table, k)
		}
	}
	return keys
}

// Save writes the store's current contents back to its file: the
// top-level settings plus every branch override table, verbatim.
func (s *Store) Save() error {
	if err := os.MkdirAll(filepath.Dir(s.path), 0755); err != nil {
		return err
	}

	encoded, err := s.Encode()
	if err != nil {
		return err
	}
	return os.WriteFile(s.path, encoded, 0644)
}

// Encode returns the TOML Save writes: the top-level settings plus every
// branch override table.
func (s *Store) Encode() ([]byte, error) {
	out := make(map[string]any, len(s.data)+len(s.branches))
	for k, v := range s.data {
		out[k] = v
	}
	for name, table := range s.branches {
		out["branch-"+name] = table
	}
	return toml.Marshal(out)
}

// Resolution is the outcome of resolving a setting's effective value across
// every applicable scope.
type Resolution struct {
	Value       any
	SourceScope Scope
	// IsDefault is true when no scope overrides the setting; Value is then
	// the schema default (or nil, if the setting has none).
	IsDefault bool
	// FromBranchOverride is true when Value came from a "branch-<name>"
	// table matching the currently checked-out branch, rather than
	// SourceScope's top-level settings.
	FromBranchOverride bool
}

// Resolve returns the effective value of key, checking every layer in the
// same precedence order the running CLI merges them in (see cmd/root.go's
// LoadConfigForProject): Local overrides Project (jcore.toml) overrides
// Global overrides the project's own defaults.toml overrides the setting's
// schema default. Local, Project and defaults.toml are only checked when
// projectRoot is non-empty. Within each project file, a "branch-<branch>"
// table (if present and branch is non-empty) overrides that same file's
// own top-level values. A value in a file its scope class doesn't allow is
// skipped, as the running CLI ignores it.
//
// Only Local, Project, and Global are scopes the TUI/`config set` can write
// to — a value sourced from the template defaults is still reported as
// IsDefault (nothing you can override with `config set` is actually
// setting it).
func Resolve(key string, projectRoot string, branch string) (Resolution, error) {
	key = CanonicalKey(key)
	fromStore := func(scope Scope) (Resolution, bool) {
		if !Allowed(key, scope) {
			return Resolution{}, false
		}
		store, err := OpenStore(scope, projectRoot, branch)
		if err != nil {
			return Resolution{}, false
		}
		v, fromBranch, ok := store.getWithSource(key)
		return Resolution{Value: v, SourceScope: scope, FromBranchOverride: fromBranch}, ok
	}

	if projectRoot != "" {
		for _, scope := range []Scope{ScopeLocal, ScopeProject} {
			if res, ok := fromStore(scope); ok {
				return res, nil
			}
		}
	}
	if res, ok := fromStore(ScopeGlobal); ok {
		return res, nil
	}
	if projectRoot != "" {
		layer, _ := DefaultsLayer(projectRoot, branch)
		if v, ok := layer[key]; ok {
			return Resolution{Value: normalizeValue(v), IsDefault: true}, nil
		}
	}

	if def, ok := Lookup(key); ok && def.Default != nil {
		return Resolution{Value: def.Default, IsDefault: true}, nil
	}
	return Resolution{IsDefault: true}, nil
}

// projectDefaultsFile reads <projectRoot>/defaults.toml (the per-template
// defaults file scaffolded into every project, distinct from jcore.toml),
// branch-adjusted. A missing or unparsable file just yields no defaults,
// not an error.
func projectDefaultsFile(projectRoot string, branch string) map[string]any {
	decoded, err := parseTOMLFile(filepath.Join(projectRoot, "defaults.toml"))
	if err != nil {
		return map[string]any{}
	}
	top, branches := splitBranchTables(decoded)
	values, _ := allowedOnly(applyBranch(top, branches, branch), ScopeProject)
	return values
}

// ProjectDefaultsFile returns the project's template defaults layer (see
// DefaultsLayer), value-normalized, and where it comes from — used by
// `config list defaults`/`config list all` to show this layer directly.
// It's its own resolution layer between the global scope and the schema
// defaults (see Resolve), but unlike Global/Project/Local it's not a Store
// `config set`/the TUI can write to, so it only needs a read path.
func ProjectDefaultsFile(projectRoot string, branch string) (map[string]any, string) {
	raw, source := DefaultsLayer(projectRoot, branch)
	out := make(map[string]any, len(raw))
	for k, v := range raw {
		out[k] = normalizeValue(v)
	}
	return out, source
}

// LoadTOMLWithBranchOverlay reads path (a TOML file) and returns its
// top-level settings with the matching "branch-<branch>" table's keys (if
// any) merged in, mirroring the legacy TypeScript CLI's per-file branch
// override feature. Used by cmd/root.go to apply the same overlay when
// populating the real, merged viper config every command runs against —
// not just this package's own Resolve. A missing file yields an empty map,
// not an error.
func LoadTOMLWithBranchOverlay(path string, branch string) (map[string]any, error) {
	decoded, err := parseTOMLFile(path)
	if err != nil {
		return nil, err
	}
	top, branches := splitBranchTables(decoded)
	return applyBranch(top, branches, branch), nil
}

// LoadLayer reads the config file at path as the given scope's layer of the
// running CLI's config (a project's defaults.toml loads as ScopeProject):
// its top-level settings with the matching "branch-<branch>" table merged
// in, minus the settings whose scope class doesn't allow them there. It
// returns a warning for each setting it leaves out, and for branch tables
// in the global config, which are ignored. A missing file yields an empty
// map, not an error.
func LoadLayer(path string, scope Scope, branch string) (map[string]any, []string, error) {
	decoded, err := parseTOMLFile(path)
	if err != nil {
		return nil, nil, err
	}
	top, branches := splitBranchTables(decoded)

	var warnings []string
	if scope == ScopeGlobal {
		if len(branches) > 0 {
			warnings = append(warnings, fmt.Sprintf("Ignoring the [branch-*] tables in %s: branch overrides only work in a project's own config files.", path))
		}
		branch = ""
	}

	values, ignored := allowedOnly(applyBranch(top, branches, branch), scope)
	for _, key := range ignored {
		def, _ := Lookup(key)
		fix := "`jcore update project` removes it."
		if scope == ScopeGlobal {
			fix = "Remove it with `jcore config unset --global " + key + "`."
		}
		warnings = append(warnings, fmt.Sprintf("Ignoring %s in %s: it's a %s setting, which belongs in %s. %s", key, path, def.ScopeClass, def.ScopeClass.Where(), fix))
	}
	return values, warnings, nil
}

// allowedOnly returns values without the keys scope may not set, and those
// keys, sorted. values itself is never mutated.
func allowedOnly(values map[string]any, scope Scope) (map[string]any, []string) {
	kept := make(map[string]any, len(values))
	var ignored []string
	for k, v := range values {
		if Allowed(k, scope) {
			kept[k] = v
		} else {
			ignored = append(ignored, k)
		}
	}
	sort.Strings(ignored)
	return kept, ignored
}

// parseTOMLFile reads and decodes path. A missing file yields an empty map,
// not an error.
func parseTOMLFile(path string) (map[string]any, error) {
	data := map[string]any{}
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return data, nil
		}
		return nil, err
	}
	if err := toml.Unmarshal(raw, &data); err != nil {
		return nil, err
	}
	return data, nil
}

// splitBranchTables separates a decoded TOML file's top-level settings from
// any "branch-<name>" override tables, folding every key (including inside
// each override table) to its canonical case.
func splitBranchTables(decoded map[string]any) (top map[string]any, branches map[string]map[string]any) {
	top = make(map[string]any, len(decoded))
	branches = map[string]map[string]any{}

	for k, v := range decoded {
		if name, ok := strings.CutPrefix(k, "branch-"); ok {
			if table, ok := v.(map[string]any); ok {
				canon := make(map[string]any, len(table))
				for tk, tv := range table {
					canon[CanonicalKey(tk)] = tv
				}
				branches[name] = canon
				continue
			}
		}
		top[CanonicalKey(k)] = v
	}
	return top, branches
}

// applyBranch returns top with branches[branch]'s keys merged over it, if
// that table exists; top itself is never mutated.
func applyBranch(top map[string]any, branches map[string]map[string]any, branch string) map[string]any {
	override, ok := branches[branch]
	if branch == "" || !ok {
		return top
	}
	merged := make(map[string]any, len(top)+len(override))
	for k, v := range top {
		merged[k] = v
	}
	for k, v := range override {
		merged[k] = v
	}
	return merged
}

// ValidateScope reports whether key may be written at requestedScope, given
// whether we're currently inside a project (projectRoot != "").
func ValidateScope(key string, requestedScope Scope, projectRoot string) error {
	if projectRoot == "" && (requestedScope == ScopeLocal || requestedScope == ScopeProject) {
		return fmt.Errorf("not in a jcore project")
	}

	def, known := Lookup(CanonicalKey(key))
	if !known || def.ScopeClass.Allows(requestedScope) {
		return nil
	}
	return fmt.Errorf("%s is a %s setting, which belongs in %s", def.Key, def.ScopeClass, def.ScopeClass.Where())
}

// DefaultScope is the scope a setting is written to when none is asked
// for: the global config for personal settings, jcore.toml for project
// settings, and for shared settings jcore.toml inside a project and the
// global config outside one.
func DefaultScope(key string, inProject bool) Scope {
	def, known := Lookup(CanonicalKey(key))
	switch {
	case !known && !inProject:
		return ScopeGlobal
	case def.ScopeClass == ClassPersonal:
		return ScopeGlobal
	case def.ScopeClass == ClassShared && !inProject:
		return ScopeGlobal
	}
	return ScopeProject
}

// normalizeValue converts go-toml/v2's decoded types (int64, []any) into
// the plain Go types the rest of the codebase expects (int, []string).
func normalizeValue(v any) any {
	switch val := v.(type) {
	case int64:
		return int(val)
	case []any:
		out := make([]string, 0, len(val))
		for _, item := range val {
			out = append(out, fmt.Sprintf("%v", item))
		}
		return out
	default:
		return v
	}
}

func coerceValue(def SettingDef, raw any) (any, error) {
	switch def.Type {
	case TypeBool:
		switch v := raw.(type) {
		case bool:
			return v, nil
		case string:
			return parseBoolean(v), nil
		default:
			return nil, fmt.Errorf("cannot use %T as bool for %s", raw, def.Key)
		}
	case TypeInt:
		switch v := raw.(type) {
		case int:
			return v, nil
		case int64:
			return int(v), nil
		case string:
			i, err := strconv.Atoi(v)
			if err != nil {
				return nil, fmt.Errorf("invalid int value %q for %s", v, def.Key)
			}
			return i, nil
		default:
			return nil, fmt.Errorf("cannot use %T as int for %s", raw, def.Key)
		}
	case TypeStringSlice:
		switch v := raw.(type) {
		case []string:
			return v, nil
		case string:
			return splitList(v), nil
		default:
			return nil, fmt.Errorf("cannot use %T as string slice for %s", raw, def.Key)
		}
	default: // TypeString
		if s, ok := raw.(string); ok {
			return s, nil
		}
		return fmt.Sprintf("%v", raw), nil
	}
}

// parseBoolean matches the legacy TypeScript CLI's parseBoolean: it never
// errors, treating "true"/"yes"/"on"/"y"/"t"/"1" (case-insensitively) as
// true and anything else — including typos — as false.
func parseBoolean(value string) bool {
	switch strings.ToLower(value) {
	case "true", "yes", "on", "y", "t", "1":
		return true
	default:
		return false
	}
}

// splitList parses a comma-separated string into a trimmed, non-empty
// string slice — the TUI's simplified editing format for TypeStringSlice
// settings.
func splitList(s string) []string {
	parts := strings.Split(s, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}
