package project

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
)

// FinalizeProject writes the generated files whose content depends on
// settings that can change between runs (remote domain, debug mode): the
// container entrypoints, scripts and nginx config in .jcore/config (see
// WriteRuntimeConfig), the must-use plugin for local sites (see
// WriteLocalMuPlugin), and php.ini's rendered copy.
func FinalizeProject(projectDir string) error {
	data := CurrentTemplateData()

	rc, err := WriteRuntimeConfig(projectDir, data)
	if err != nil {
		return fmt.Errorf("writing %s: %w", RuntimeConfigRelDir, err)
	}
	compose, err := ResolveComposeFiles(projectDir)
	if err != nil {
		return err
	}
	for _, notice := range runtimeConfigNotices(rc, compose) {
		fmt.Println(notice)
	}

	notice, err := WriteLocalMuPlugin(projectDir)
	if err != nil {
		return fmt.Errorf("writing %s: %w", LocalMuPluginFile, err)
	}
	if notice != "" {
		fmt.Println(notice)
	}

	return renderPhpIni(projectDir, data)
}

// renderPhpIni renders php.ini's on-disk content (which may have been
// customized) to .jcore/php.ini, the file actually mounted into the container.
// The source php.ini is left untouched so "jcore update project" keeps tracking it.
func renderPhpIni(projectDir string, data TemplateData) error {
	content, err := os.ReadFile(filepath.Join(projectDir, "php.ini"))
	if os.IsNotExist(err) {
		return nil
	} else if err != nil {
		return err
	}

	rendered, err := renderTemplate("php.ini", content, data)
	if err != nil {
		return err
	}

	// A php.ini scaffolded before xdebugPort existed has no client_port
	// line to render it into; append one (the last value wins).
	if !bytes.Contains(content, []byte("xdebug.client_port")) {
		rendered = append(rendered, fmt.Sprintf("\n[xdebug]\nxdebug.client_port=%d\n", data.XdebugPort)...)
	}

	destDir := filepath.Join(projectDir, ".jcore")
	if err := os.MkdirAll(destDir, 0755); err != nil {
		return err
	}

	return os.WriteFile(filepath.Join(destDir, "php.ini"), rendered, 0644)
}
