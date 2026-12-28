package config

import "testing"

func TestLookup(t *testing.T) {
	def, ok := Lookup("projectName")
	if !ok {
		t.Fatal("expected projectName to be a known setting")
	}
	if def.Type != TypeString {
		t.Fatalf("projectName type = %v, want TypeString", def.Type)
	}
	if def.Category != "Project" {
		t.Fatalf("projectName category = %q, want Project", def.Category)
	}

	if _, ok := Lookup("notARealSetting"); ok {
		t.Fatal("expected notARealSetting to be unknown")
	}
}

func TestScopeClassification(t *testing.T) {
	want := map[ScopeClass][]string{
		ClassPersonal: {"debug", "verbose", "logLevel", "mode", "projectDefault", "xdebugPort"},
		ClassShared:   {"template", "install", "wpImage", "wpVersion", "wpDebug", "wpDebugLog", "wpDebugDisplay", "objectCache", "localMail", "knockdPorts", "knockdTimeout", "pluginLocal", "pluginLocalDisable", "wpAdminUser", "wpAdminEmail", "wpAdminPassword"},
	}
	classified := map[string]bool{}
	for class, keys := range want {
		for _, key := range keys {
			def, ok := Lookup(key)
			if !ok {
				t.Fatalf("expected %s to be a known setting", key)
			}
			if def.ScopeClass != class {
				t.Errorf("%s ScopeClass = %v, want %v", key, def.ScopeClass, class)
			}
			classified[key] = true
		}
	}
	// Everything else is a project setting.
	for _, def := range Settings {
		if !classified[def.Key] && def.ScopeClass != ClassProject {
			t.Errorf("%s ScopeClass = %v, want %v", def.Key, def.ScopeClass, ClassProject)
		}
	}
}

func TestScopeClassAllows(t *testing.T) {
	cases := []struct {
		class                  ScopeClass
		global, project, local bool
	}{
		{ClassPersonal, true, false, true},
		{ClassProject, false, true, true},
		{ClassShared, true, true, true},
	}
	for _, c := range cases {
		got := []bool{c.class.Allows(ScopeGlobal), c.class.Allows(ScopeProject), c.class.Allows(ScopeLocal)}
		want := []bool{c.global, c.project, c.local}
		for i, scope := range []Scope{ScopeGlobal, ScopeProject, ScopeLocal} {
			if got[i] != want[i] {
				t.Errorf("%v.Allows(%v) = %v, want %v", c.class, scope, got[i], want[i])
			}
		}
	}
	if !Allowed("someUnknownKey", ScopeGlobal) || !Allowed("someUnknownKey", ScopeProject) {
		t.Error("unknown keys should be allowed anywhere")
	}
}

// TestDefaultsArePopulated guards against a setting silently having no
// SettingDef.Default when it has a real, known effective default — which
// would otherwise show as blank in `config list`/`config edit` instead of
// that value (harmless today, but a latent trap if any code ever compared
// the empty string literally).
func TestDefaultsArePopulated(t *testing.T) {
	cases := map[string]any{
		"pluginInstall":  "remote",
		"projectDefault": "git@github.com:JCO-Digital/{name}.git",
		"knockdPorts":    "",
		"knockdTimeout":  60,
	}
	for key, want := range cases {
		def, ok := Lookup(key)
		if !ok {
			t.Fatalf("expected %s to be a known setting", key)
		}
		if def.Default != want {
			t.Errorf("%s Default = %#v, want %#v", key, def.Default, want)
		}
	}
}

func TestCategoriesAndInCategory(t *testing.T) {
	categories := Categories()
	if len(categories) == 0 {
		t.Fatal("expected at least one category")
	}

	seen := make(map[string]bool)
	total := 0
	for _, c := range categories {
		if seen[c] {
			t.Fatalf("category %q listed more than once", c)
		}
		seen[c] = true

		defs := InCategory(c)
		if len(defs) == 0 {
			t.Fatalf("category %q has no settings", c)
		}
		for _, d := range defs {
			if d.Category != c {
				t.Fatalf("InCategory(%q) returned setting %s with Category %q", c, d.Key, d.Category)
			}
		}
		total += len(defs)
	}

	if total != len(Settings) {
		t.Fatalf("categories account for %d settings, want %d", total, len(Settings))
	}
}
