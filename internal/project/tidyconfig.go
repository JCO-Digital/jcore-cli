package project

import (
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/JCO-Digital/jcore/internal/config"
	"github.com/pelletier/go-toml/v2"
)

// ConfigMove is a value tidy writes to jcore.toml before deleting the file
// it came from (defaults.toml or env-values.toml), so the project's config
// means the same afterwards.
type ConfigMove struct {
	// From is the file the value comes from.
	From string
	// Branch, if set, is the "branch-<name>" table the value goes into.
	Branch string
	// Env puts the value in the [env] table (see EnvTableKey) rather than
	// the settings.
	Env   bool
	Key   string
	Value any
}

// String renders the move as the jcore.toml line it writes, prefixed with
// its table, if any.
func (m ConfigMove) String() string {
	line, err := tomlLine(m.Key, m.Value)
	if err != nil {
		line = fmt.Sprintf("%s = %v", m.Key, m.Value)
	}
	switch {
	case m.Env:
		return "[" + EnvTableKey + "] " + line
	case m.Branch != "":
		return "[" + tomlKey("branch-"+m.Branch) + "] " + line
	}
	return line
}

// ConfigMoves returns the values removing files (see ObsoleteFiles) moves to
// jcore.toml:
//
//   - for defaults.toml, the template, and every value that differs from
//     the template's built-in defaults, which jcore uses once defaults.toml
//     is gone (see config.DefaultsLayer);
//   - for env-values.toml, every value that differs from what jcore now
//     writes to .env without it: as a setting where one exists (wpDbName,
//     wpAdminEmail, ...), otherwise in the [env] table.
//
// A value jcore.toml already sets is left out: it wins either way.
func ConfigMoves(projectDir string, files []ObsoleteFile) ([]ConfigMove, error) {
	store, err := config.OpenStore(config.ScopeProject, projectDir, "")
	if err != nil {
		return nil, err
	}
	var moves []ConfigMove
	for _, f := range files {
		switch f.Path {
		case config.ProjectDefaultsFileName:
			m, err := defaultsMoves(projectDir, store)
			if err != nil {
				return nil, err
			}
			moves = append(moves, m...)
		case LegacyEnvValuesFile:
			moves = append(moves, envValuesMoves(projectDir, store)...)
		}
	}
	return moves, nil
}

func defaultsMoves(projectDir string, store *config.Store) ([]ConfigMove, error) {
	top, branches, err := config.ReadProjectDefaultsFile(projectDir)
	if err != nil {
		return nil, err
	}
	from := config.ProjectDefaultsFileName
	var moves []ConfigMove

	template, _ := store.TopLevel("template")
	if t, _ := template.(string); t == "" {
		template = ProjectTemplate(projectDir)
		moves = append(moves, ConfigMove{From: from, Key: "template", Value: template})
	}
	builtin := config.TemplateDefaults(template.(string), "")

	keys := map[string]bool{}
	for k := range top {
		keys[k] = true
	}
	for k := range builtin {
		keys[k] = true
	}
	delete(keys, "template")
	for _, k := range sortedKeys(keys) {
		if _, set := store.TopLevel(k); set {
			continue
		}
		old, inFile := top[k]
		if !inFile {
			old = schemaDefault(k)
		}
		now, inBuiltin := builtin[k]
		if !inBuiltin {
			now = schemaDefault(k)
		}
		if sameValue(old, now) {
			continue
		}
		if old == nil {
			old = zeroValue(k)
		}
		moves = append(moves, ConfigMove{From: from, Key: k, Value: config.Normalize(old)})
	}

	// The built-in defaults have no branch tables, so a branch table's
	// values all move, to the same table of jcore.toml.
	branchNames := make([]string, 0, len(branches))
	for name := range branches {
		branchNames = append(branchNames, name)
	}
	sort.Strings(branchNames)
	for _, name := range branchNames {
		table := branches[name]
		for _, k := range sortedKeys(table) {
			if _, set := store.TopLevel(k); set {
				continue
			}
			if _, set := store.InBranch(name, k); set {
				continue
			}
			moves = append(moves, ConfigMove{From: from, Branch: name, Key: k, Value: config.Normalize(table[k])})
		}
	}
	return moves, nil
}

func envValuesMoves(projectDir string, store *config.Store) []ConfigMove {
	settingFor := map[string]string{}
	for key, name := range EnvSettings {
		settingFor[name] = key
	}
	env := map[string]any{}
	if table, ok := store.TopLevel(EnvTableKey); ok {
		env, _ = table.(map[string]any)
	}
	inEnvTable := func(key string) bool {
		for k := range env {
			if camelToSnake(k) == camelToSnake(key) {
				return true
			}
		}
		return false
	}

	values := ReadEnvValues(projectDir)
	from := LegacyEnvValuesFile
	var moves []ConfigMove
	for _, key := range sortedKeys(values) {
		value := values[key]
		name := camelToSnake(key)
		if setting, ok := settingFor[name]; ok {
			// A configured setting already wins over env-values.toml.
			if settingConfigured(setting) {
				continue
			}
			if def, ok := config.Lookup(setting); ok && def.Default != nil && formatEnvValue(def.Default) == value {
				continue
			}
			moves = append(moves, ConfigMove{From: from, Key: setting, Value: value})
			continue
		}
		if fixed, ok := FixedEnv[name]; ok && fixed == value {
			continue
		}
		if inEnvTable(key) {
			continue
		}
		moves = append(moves, ConfigMove{From: from, Env: true, Key: key, Value: value})
	}
	return moves
}

// applyConfigMoves writes moves to projectDir's jcore.toml, which is only
// rewritten when there are any. It adds the moved lines to the file as it
// is, keeping its order, formatting and comments; only if that doesn't
// give the intended config does it fall back to rewriting the whole file.
func applyConfigMoves(projectDir string, moves []ConfigMove) error {
	if len(moves) == 0 {
		return nil
	}
	path, err := config.GetConfigPath(config.ScopeProject, projectDir)
	if err != nil {
		return err
	}
	content, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}

	want, err := configWithMoves(projectDir, moves)
	if err != nil {
		return err
	}
	if edited, err := insertConfigMoves(string(content), moves); err == nil {
		got := map[string]any{}
		if toml.Unmarshal([]byte(edited), &got) == nil && reflect.DeepEqual(normalizeTree(got), normalizeTree(want)) {
			return os.WriteFile(path, []byte(edited), 0644)
		}
	}

	store, err := config.OpenStore(config.ScopeProject, projectDir, "")
	if err != nil {
		return err
	}
	if err := applyMovesToStore(store, moves); err != nil {
		return err
	}
	return store.Save()
}

// configWithMoves returns jcore.toml as decoded TOML with moves applied:
// what the edited file must decode to.
func configWithMoves(projectDir string, moves []ConfigMove) (map[string]any, error) {
	store, err := config.OpenStore(config.ScopeProject, projectDir, "")
	if err != nil {
		return nil, err
	}
	if err := applyMovesToStore(store, moves); err != nil {
		return nil, err
	}
	encoded, err := store.Encode()
	if err != nil {
		return nil, err
	}
	decoded := map[string]any{}
	if err := toml.Unmarshal(encoded, &decoded); err != nil {
		return nil, err
	}
	return decoded, nil
}

func applyMovesToStore(store *config.Store, moves []ConfigMove) error {
	for _, m := range moves {
		var err error
		switch {
		case m.Env:
			env := map[string]any{}
			if table, ok := store.TopLevel(EnvTableKey); ok {
				if t, ok := table.(map[string]any); ok {
					for k, v := range t {
						env[k] = v
					}
				}
			}
			env[m.Key] = m.Value
			err = store.Set(EnvTableKey, env)
		case m.Branch != "":
			err = store.SetForBranch(m.Branch, m.Key, m.Value)
		default:
			err = store.Set(m.Key, m.Value)
		}
		if err != nil {
			return fmt.Errorf("setting %s: %w", m.Key, err)
		}
	}
	return nil
}

// tomlHeader matches a table header line, capturing the table's name,
// quoted or bare.
var tomlHeader = regexp.MustCompile(`^\s*\[\s*("([^"]*)"|'([^']*)'|[A-Za-z0-9_.-]+)\s*\]\s*(#.*)?$`)

// insertConfigMoves adds moves to content, a jcore.toml, as lines: top-level
// settings after the last top-level line, the others at the end of their
// table, or in a new table at the end of the file.
func insertConfigMoves(content string, moves []ConfigMove) (string, error) {
	lines := strings.Split(strings.TrimRight(content, "\n"), "\n")
	if content == "" {
		lines = nil
	}
	tableOf := func(m ConfigMove) string {
		switch {
		case m.Env:
			return EnvTableKey
		case m.Branch != "":
			return "branch-" + m.Branch
		}
		return ""
	}

	var order []string
	added := map[string][]string{}
	for _, m := range moves {
		line, err := tomlLine(m.Key, m.Value)
		if err != nil {
			return "", err
		}
		table := tableOf(m)
		if _, ok := added[table]; !ok {
			order = append(order, table)
		}
		added[table] = append(added[table], line)
	}

	// headerAt returns the index of table's header line, or -1. "" is the
	// top level, which starts at line 0.
	headerAt := func(table string) int {
		for i, l := range lines {
			m := tomlHeader.FindStringSubmatch(l)
			if m == nil {
				continue
			}
			name := m[1]
			switch name[0] {
			case '"':
				name = m[2]
			case '\'':
				name = m[3]
			}
			if name == table {
				return i
			}
		}
		return -1
	}
	// endOf returns where to insert into the table starting at start: after
	// its last non-blank line, before the next header.
	endOf := func(start int) int {
		end := len(lines)
		for i := start + 1; i < len(lines); i++ {
			if strings.HasPrefix(strings.TrimSpace(lines[i]), "[") {
				end = i
				break
			}
		}
		for end > start+1 && strings.TrimSpace(lines[end-1]) == "" {
			end--
		}
		return end
	}

	for _, table := range order {
		if table == "" {
			at := endOf(-1)
			if at == 0 && len(lines) > 0 && !strings.HasPrefix(strings.TrimSpace(lines[0]), "[") {
				at = len(lines)
			}
			lines = slices.Insert(lines, at, added[table]...)
			continue
		}
		if start := headerAt(table); start >= 0 {
			lines = slices.Insert(lines, endOf(start), added[table]...)
			continue
		}
		if len(lines) > 0 {
			lines = append(lines, "")
		}
		lines = append(lines, "["+tomlKey(table)+"]")
		lines = append(lines, added[table]...)
	}
	return strings.Join(lines, "\n") + "\n", nil
}

// tomlLine renders key = value as a TOML line, strings double-quoted as in
// the files jcore scaffolds.
func tomlLine(key string, value any) (string, error) {
	rendered, err := tomlValue(value)
	if err != nil {
		return "", err
	}
	return tomlKey(key) + " = " + rendered, nil
}

func tomlValue(value any) (string, error) {
	switch v := value.(type) {
	case string:
		quoted, err := json.Marshal(v)
		return string(quoted), err
	case bool, int, int64:
		return fmt.Sprint(v), nil
	case []string:
		parts := make([]string, len(v))
		for i, item := range v {
			quoted, err := json.Marshal(item)
			if err != nil {
				return "", err
			}
			parts[i] = string(quoted)
		}
		return "[" + strings.Join(parts, ", ") + "]", nil
	}
	return "", fmt.Errorf("can't write %T to jcore.toml", value)
}

var bareKey = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

func tomlKey(key string) string {
	if bareKey.MatchString(key) {
		return key
	}
	quoted, _ := json.Marshal(key)
	return string(quoted)
}

// normalizeTree normalizes decoded TOML for comparison: int64 to int, lists
// to []string, recursively through tables.
func normalizeTree(v any) any {
	if table, ok := v.(map[string]any); ok {
		out := make(map[string]any, len(table))
		for k, item := range table {
			out[k] = normalizeTree(item)
		}
		return out
	}
	return config.Normalize(v)
}

func schemaDefault(key string) any {
	if def, ok := config.Lookup(key); ok {
		return def.Default
	}
	return nil
}

// zeroValue is the empty value of key's type, written to jcore.toml when a
// setting the old defaults.toml left unset is set by the built-in defaults.
func zeroValue(key string) any {
	def, _ := config.Lookup(key)
	switch def.Type {
	case config.TypeBool:
		return false
	case config.TypeInt:
		return 0
	case config.TypeStringSlice:
		return []string{}
	}
	return ""
}

// sameValue compares two setting values, treating a missing value and an
// empty list (or string) as the same.
func sameValue(a, b any) bool {
	a, b = config.Normalize(a), config.Normalize(b)
	empty := func(v any) bool {
		switch v := v.(type) {
		case nil:
			return true
		case []string:
			return len(v) == 0
		case string:
			return v == ""
		}
		return false
	}
	if empty(a) || empty(b) {
		return empty(a) && empty(b)
	}
	return reflect.DeepEqual(a, b)
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
