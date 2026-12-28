package container

import (
	"embed"
)

// BaseAssets holds the project skeleton files
//
//go:embed all:base
var BaseAssets embed.FS

// ComposeFile is the project's docker compose file. Rather than being
// scaffolded into the project, where it would go stale, jcore writes it on
// every start (see project.WriteComposeFile).
//
//go:embed compose.yml
var ComposeFile []byte

// RuntimeAssets holds the container entrypoints, scripts and nginx config.
// Rather than being scaffolded into the project's .config, where they went
// stale, jcore writes them to .jcore/config on every start (see
// project.WriteRuntimeConfig).
//
//go:embed all:runtime
var RuntimeAssets embed.FS

// LocalMuPlugin is the must-use plugin for local sites, a Go template.
// jcore writes it into the project on every start and pull (see
// project.WriteLocalMuPlugin).
//
//go:embed local/jcore-local.php.tmpl
var LocalMuPlugin []byte

// TemplateAssets holds the project templates
//
//go:embed all:templates
var TemplateAssets embed.FS

// LohkoTemplates holds the Lohko Gutenberg block templates used by `jcore
// create block` (dynamic/static). Mirrored here from
// github.com/JCO-Digital/jcore-lohko-templates rather than fetched live,
// since they change rarely — unlike the jcore-ilme theme (see
// internal/project/theme.go), which is always fetched fresh from GitHub.
//
//go:embed all:lohko-templates
var LohkoTemplates embed.FS
