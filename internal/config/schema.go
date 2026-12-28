package config

import "strings"

// ValueType is the on-disk/TOML type of a setting's value.
type ValueType int

const (
	TypeString ValueType = iota
	TypeBool
	TypeInt
	TypeStringSlice
)

// ScopeClass says which config files a setting belongs in. A value found
// in a file its class doesn't allow is ignored (with a warning) when the
// config is read, and refused when it's written.
type ScopeClass int

const (
	// ClassProject settings describe one project: its domains, remote
	// server, plugins and so on. They belong in jcore.toml (or the
	// template's defaults.toml) and .localConfig.toml, never in the global
	// config, where they'd leak into every project. This is the zero value,
	// as most settings are project settings.
	ClassProject ScopeClass = iota
	// ClassPersonal settings are a developer's own preferences, such as
	// log verbosity. They belong in the global config and
	// .localConfig.toml, never in the committed jcore.toml, where they'd
	// be imposed on the whole team.
	ClassPersonal
	// ClassShared settings may be set anywhere: a global value is the
	// developer's default for every project, which a project can override.
	ClassShared
)

// String names the class for messages.
func (c ScopeClass) String() string {
	switch c {
	case ClassPersonal:
		return "personal"
	case ClassShared:
		return "shared"
	default:
		return "project"
	}
}

// Allows reports whether a setting of this class may be set at scope. A
// project's defaults.toml follows the rules of ScopeProject.
func (c ScopeClass) Allows(scope Scope) bool {
	switch c {
	case ClassPersonal:
		return scope != ScopeProject
	case ClassProject:
		return scope != ScopeGlobal
	default:
		return true
	}
}

// Allowed reports whether key may be set at scope. Unknown keys are allowed
// anywhere.
func Allowed(key string, scope Scope) bool {
	def, ok := Lookup(CanonicalKey(key))
	return !ok || def.ScopeClass.Allows(scope)
}

// Where describes the scopes a setting of this class may be set at, for
// messages.
func (c ScopeClass) Where() string {
	switch c {
	case ClassPersonal:
		return "the global config or .localConfig.toml"
	case ClassProject:
		return "jcore.toml or .localConfig.toml"
	default:
		return "any config file"
	}
}

// SettingDef describes one known jcore setting.
type SettingDef struct {
	// Key is the exact viper/mapstructure/TOML key.
	Key string
	// Type is the value's on-disk type, used to coerce raw string input
	// (e.g. from `jcore config set`) into the correct TOML type.
	Type ValueType
	// Default is the effective value when nothing overrides it in any
	// scope. nil means "no default; empty/zero value if unset".
	Default any
	// Description is a one-line human explanation, shown in the TUI.
	Description string
	// Category groups the setting for display (e.g. in the TUI menu).
	Category string
	// ScopeClass says which config files the setting belongs in.
	ScopeClass ScopeClass
	// Sensitive settings (credentials) should be masked in UIs.
	Sensitive bool
	// Options, if non-empty, is the fixed set of known values this setting
	// accepts. The TUI offers these as a select list instead of free-text
	// entry. It's advisory, not enforced: a value already set outside this
	// list (e.g. hand-edited, or written by an older version of jcore with
	// a different set of known values) stays editable and is offered
	// alongside Options rather than rejected.
	Options []string
}

// Settings is the canonical, ordered list of every known jcore setting.
// Order is intentional (grouped by Category) and drives display order.
var Settings = []SettingDef{
	// Project
	{Key: "projectName", Type: TypeString, Category: "Project", Description: "Name of the project."},
	{Key: "template", Type: TypeString, Default: "jcore3", Category: "Project", ScopeClass: ClassShared, Description: "Template used to scaffold new projects."},
	{Key: "theme", Type: TypeString, Category: "Project", Description: "WordPress theme to activate. New projects get their template's theme."},
	{Key: "branch", Type: TypeString, Category: "Project", Description: "Git branch of the theme/plugins to track."},

	// Domains
	{Key: "remoteDomain", Type: TypeString, Category: "Domains", Description: "Domain of the remote/production site."},
	{Key: "localDomain", Type: TypeString, Category: "Domains", Description: "Domain used for the local development site."},
	{Key: "domains", Type: TypeStringSlice, Category: "Domains", Description: "Additional local domain aliases."},
	{Key: "replace", Type: TypeStringSlice, Category: "Domains", Description: "Extra search/replace pairs applied when pulling the database."},

	// WordPress
	{Key: "wpImage", Type: TypeString, Default: "jcodigi/wordpress:latest", Category: "WordPress", ScopeClass: ClassShared, Description: "Docker image used for the WordPress container."},
	{Key: "wpVersion", Type: TypeString, Default: "latest", Category: "WordPress", ScopeClass: ClassShared, Description: "WordPress version to install."},
	{Key: "phpVersion", Type: TypeString, Category: "WordPress", Description: "PHP version composer.json targets (config.platform.php). A minor like \"8.4\" tracks its latest patch release on `jcore update project`; a full version like \"8.4.12\" pins it. Defaults to the minor already in composer.json, then the template's."},
	{Key: "wpDebug", Type: TypeBool, Default: true, Category: "WordPress", ScopeClass: ClassShared, Description: "Enable WP_DEBUG."},
	{Key: "wpDebugLog", Type: TypeBool, Default: false, Category: "WordPress", ScopeClass: ClassShared, Description: "Enable WP_DEBUG_LOG."},
	{Key: "wpDebugDisplay", Type: TypeBool, Default: true, Category: "WordPress", ScopeClass: ClassShared, Description: "Enable WP_DEBUG_DISPLAY."},
	{Key: "objectCache", Type: TypeBool, Default: true, Category: "WordPress", ScopeClass: ClassShared, Description: "Use the Redis object cache drop-in from the SpinupWP plugin, as on production, when the project has that plugin."},
	{Key: "localMail", Type: TypeBool, Default: true, Category: "WordPress", ScopeClass: ClassShared, Description: "Keep local sites from sending real mail: mail goes to Mailpit, and plugins that send through a mail service don't load."},
	{Key: "multiSite", Type: TypeBool, Default: false, Category: "WordPress", Description: "The site is a subdomain multisite network: adds the multisite constants to wp-config.php."},
	{Key: "wpAdminUser", Type: TypeString, Default: "admin", Category: "WordPress", ScopeClass: ClassShared, Description: "Admin user created when a fresh local site is installed."},
	{Key: "wpAdminEmail", Type: TypeString, Default: "developer@jco.fi", Category: "WordPress", ScopeClass: ClassShared, Description: "Admin email of a freshly installed local site."},
	{Key: "wpAdminPassword", Type: TypeString, Default: "wordpress", Category: "WordPress", ScopeClass: ClassShared, Sensitive: true, Description: "Admin password of a freshly installed local site."},
	{Key: "mounts", Type: TypeStringSlice, Category: "WordPress", Description: "Extra bind mounts for the wordpress and web containers, as \"./source:/target\" with the source relative to the project root."},
	{Key: "mediaPullLegacy", Type: TypeBool, Default: false, Category: "WordPress", Description: "Deprecated: use the project's legacy in-container script (importmedia) for pulling media."},
	{Key: "xdebugPort", Type: TypeInt, Default: 9003, Category: "WordPress", ScopeClass: ClassPersonal, Description: "Port Xdebug connects back to the IDE on. Give concurrently debugged projects different ports."},
	{Key: "themePullLegacy", Type: TypeBool, Default: false, Category: "WordPress", Description: "Deprecated: use the project's legacy in-container script (importthemes) for pulling themes."},

	// Database
	{Key: "dbPrefix", Type: TypeString, Default: "wp_", Category: "Database", Description: "Database table prefix."},
	{Key: "dbExclude", Type: TypeStringSlice, Category: "Database", Description: "Database tables excluded when pulling/pushing."},
	{Key: "dbPullLegacy", Type: TypeBool, Default: false, Category: "Database", Description: "Deprecated: use the project's legacy in-container script (importdb) for pulling database."},
	{Key: "wpDbName", Type: TypeString, Default: "wordpress", Category: "Database", Description: "Name of the local database (the db container's, and wp-config.php's)."},
	{Key: "wpDbUser", Type: TypeString, Default: "wordpress", Category: "Database", Description: "User of the local database."},
	{Key: "wpDbPassword", Type: TypeString, Default: "wordpress", Category: "Database", Sensitive: true, Description: "Password of the local database."},
	{Key: "dbCharset", Type: TypeString, Default: "utf8mb4", Category: "Database", Description: "Character set of a freshly created local wp-config.php."},

	// Plugins
	// "composer" is a deprecated third value jcore refuses to run most
	// commands with (see cmd.refusePluginInstallComposer) — deliberately
	// left out of Options so the TUI's select list only ever offers the
	// two supported values, while still showing "composer" as an editable
	// (if unlisted) current value for a project that still has it set.
	{Key: "pluginInstall", Type: TypeString, Default: "remote", Category: "Plugins", Description: "How plugins are installed: remote (default) or local. \"composer\" is deprecated.", Options: []string{"remote", "local"}},
	{Key: "pluginExclude", Type: TypeStringSlice, Category: "Plugins", Description: "Plugins excluded from install/sync."},
	{Key: "pluginGit", Type: TypeStringSlice, Category: "Plugins", Description: "Plugins installed from their own git repository."},
	{Key: "pluginPullLegacy", Type: TypeBool, Default: false, Category: "Plugins", Description: "Deprecated: use the project's legacy in-container script (importplugins) for pulling plugins."},
	{Key: "pluginLocal", Type: TypeStringSlice, Category: "Plugins", ScopeClass: ClassShared, Description: "Plugins only used locally (e.g. development tools), installed and activated after pulling plugins or the database."},
	{Key: "pluginLocalDisable", Type: TypeStringSlice, Category: "Plugins", ScopeClass: ClassShared, Description: "Plugins, by folder name, that never load locally, on top of the ones localMail turns off."},

	// Deployment
	{Key: "remoteHost", Type: TypeString, Category: "Deployment", Description: "SSH host of the remote/production server."},
	{Key: "remotePath", Type: TypeString, Category: "Deployment", Description: "Remote path to the WordPress installation."},
	{Key: "knockdPorts", Type: TypeString, Default: "", Category: "Deployment", ScopeClass: ClassShared, Description: "Port knocking sequence before SSH connections."},
	{Key: "knockdTimeout", Type: TypeInt, Default: 60, Category: "Deployment", ScopeClass: ClassShared, Description: "Timeout in seconds to assume knocked SSH port remains open."},

	// CLI Behavior
	{Key: "debug", Type: TypeBool, Default: false, Category: "CLI Behavior", ScopeClass: ClassPersonal, Description: "Print debug output."},
	{Key: "logLevel", Type: TypeInt, Default: 2, Category: "CLI Behavior", ScopeClass: ClassPersonal, Description: "Numeric log verbosity level."},
	{Key: "mode", Type: TypeString, Default: "foreground", Category: "CLI Behavior", ScopeClass: ClassPersonal, Description: "Run containers in the foreground or background.", Options: []string{"foreground", "background"}},
	{Key: "install", Type: TypeBool, Default: true, Category: "CLI Behavior", ScopeClass: ClassShared, Description: "Install dependencies (make install, or npm/pnpm and composer) and refresh Docker images on start."},
	{Key: "verbose", Type: TypeBool, Default: false, Category: "CLI Behavior", ScopeClass: ClassPersonal, Description: "Print more output."},
	{Key: "projectDefault", Type: TypeString, Default: "git@github.com:JCO-Digital/{name}.git", Category: "CLI Behavior", ScopeClass: ClassPersonal, Description: "Git URL template used by `jcore clone`."},
}

var (
	settingsByKey      map[string]SettingDef
	settingsByLowerKey map[string]string
)

func init() {
	settingsByKey = make(map[string]SettingDef, len(Settings))
	settingsByLowerKey = make(map[string]string, len(Settings))
	for _, s := range Settings {
		settingsByKey[s.Key] = s
		settingsByLowerKey[strings.ToLower(s.Key)] = s.Key
	}
}

// Lookup returns the SettingDef for key, if known. key must already be in
// its canonical case (see CanonicalKey) — Lookup itself does not fold case.
func Lookup(key string) (SettingDef, bool) {
	def, ok := settingsByKey[key]
	return def, ok
}

// CanonicalKey returns the correctly-cased key for a known setting, matched
// case-insensitively (e.g. "wpimage" -> "wpImage"), or key unchanged if it
// doesn't match any known setting. TOML files written by versions of this
// CLI predating Store (which used viper's WriteConfig, silently lower-casing
// every key) can contain keys in the wrong case; this lets reads still find
// them, and a subsequent Save() rewrites them back to the correct case.
func CanonicalKey(key string) string {
	if canonical, ok := settingsByLowerKey[strings.ToLower(key)]; ok {
		return canonical
	}
	return key
}

// Categories returns the ordered, de-duplicated list of setting categories,
// in the order they first appear in Settings.
func Categories() []string {
	seen := make(map[string]bool)
	var categories []string
	for _, s := range Settings {
		if !seen[s.Category] {
			seen[s.Category] = true
			categories = append(categories, s.Category)
		}
	}
	return categories
}

// Defaults returns every setting's schema default, keyed by setting, for
// registering as the running CLI's lowest-priority layer. Settings without
// a default are left out.
func Defaults() map[string]any {
	defaults := make(map[string]any)
	for _, s := range Settings {
		if s.Default != nil {
			defaults[s.Key] = s.Default
		}
	}
	return defaults
}

// InCategory returns the settings belonging to category, in Settings order.
func InCategory(category string) []SettingDef {
	var defs []SettingDef
	for _, s := range Settings {
		if s.Category == category {
			defs = append(defs, s)
		}
	}
	return defs
}
