package project

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/JCO-Digital/jcore/container"
	"github.com/JCO-Digital/jcore/internal/config"
	"github.com/spf13/viper"
)

// ScaffoldProject extracts the embedded base and template assets to the target directory
func ScaffoldProject(targetDir string, template string) error {
	// Create target directory if it doesn't exist
	if err := os.MkdirAll(targetDir, 0755); err != nil {
		return fmt.Errorf("failed to create target directory: %w", err)
	}

	// The template chosen for this scaffold wins over any configured one
	// (including the schema default).
	if template != "" {
		viper.Set("template", template)
	}

	data := CurrentTemplateData()
	data.PHPVersion = ResolvePHPVersion(targetDir, template)
	data.TimberVersion = ResolveTimberVersion(targetDir, data.Branch)
	checksums := make(map[string]string)

	// 1. Scaffold Base Assets
	err := fs.WalkDir(container.BaseAssets, "base", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		relPath, _ := filepath.Rel("base", path)

		if d.IsDir() {
			if relPath == "." {
				return nil
			}
			return os.MkdirAll(filepath.Join(targetDir, relPath), 0755)
		}

		destRelPath := strings.TrimSuffix(relPath, TemplateExt)
		destPath := filepath.Join(targetDir, destRelPath)

		if err := copyOrRenderFile(container.BaseAssets, path, destPath, data); err != nil {
			return err
		}

		checksum, _ := CalculateChecksum(destPath)
		checksums[destRelPath] = checksum

		if filepath.HasPrefix(destRelPath, ".config/scripts") || filepath.Ext(destRelPath) == ".sh" {
			_ = os.Chmod(destPath, 0755)
		}

		return nil
	})
	if err != nil {
		return err
	}

	// 2. Scaffold Template Assets
	if template != "" {
		templateRoot := filepath.Join("templates", template)
		_ = fs.WalkDir(container.TemplateAssets, templateRoot, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil // Skip if template directory doesn't exist
			}

			relPath, _ := filepath.Rel(templateRoot, path)
			if relPath == "." {
				return nil
			}

			if d.IsDir() {
				return os.MkdirAll(filepath.Join(targetDir, relPath), 0755)
			}

			destRelPath := strings.TrimSuffix(relPath, TemplateExt)
			if templateOnly(destRelPath) {
				return nil
			}
			destPath := filepath.Join(targetDir, destRelPath)

			if err := copyOrRenderFile(container.TemplateAssets, path, destPath, data); err != nil {
				return err
			}

			checksum, _ := CalculateChecksum(destPath)
			checksums[destRelPath] = checksum

			return nil
		})
	}

	if err := RecordCLIVersion(targetDir, config.AppVersion, true); err != nil {
		return fmt.Errorf("failed to write %s: %w", CLIVersionFile, err)
	}
	return SaveChecksums(targetDir, checksums)
}

// RenderThemeFiles re-renders the scaffolded files whose templates use the
// theme name (.Theme): the deploy workflow, Makefile, pnpm-workspace.yaml.
// `jcore init` scaffolds before it creates the theme, so these first render
// with the template's placeholder theme; this runs once the real theme is
// set, and refreshes their stored checksums so `jcore update` doesn't take
// them for user-modified files.
func RenderThemeFiles(projectDir string) error {
	checksums, err := LoadChecksums(projectDir)
	if err != nil {
		return fmt.Errorf("failed to load checksums: %w", err)
	}
	data := CurrentTemplateData()
	data.PHPVersion = ResolvePHPVersion(projectDir, viper.GetString("template"))
	data.TimberVersion = ResolveTimberVersion(projectDir, data.Branch)

	render := func(srcFS fs.FS, srcRoot string) error {
		return fs.WalkDir(srcFS, srcRoot, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, TemplateExt) {
				return err
			}
			content, err := fs.ReadFile(srcFS, path)
			if err != nil {
				return err
			}
			if !strings.Contains(string(content), ".Theme") {
				return nil
			}

			relPath, _ := filepath.Rel(srcRoot, path)
			destRelPath := strings.TrimSuffix(relPath, TemplateExt)
			destPath := filepath.Join(projectDir, destRelPath)
			if err := copyOrRenderFile(srcFS, path, destPath, data); err != nil {
				return err
			}
			checksums[destRelPath], _ = CalculateChecksum(destPath)
			return nil
		})
	}

	if err := render(container.BaseAssets, "base"); err != nil {
		return err
	}
	if template := viper.GetString("template"); template != "" {
		templateRoot := filepath.Join("templates", template)
		if _, err := fs.Stat(container.TemplateAssets, templateRoot); err == nil {
			if err := render(container.TemplateAssets, templateRoot); err != nil {
				return err
			}
		}
	}

	return SaveChecksums(projectDir, checksums)
}

// templateOnly reports whether a template file (relative to the template's
// root) stays in jcore rather than being scaffolded into projects: the
// template's defaults.toml, which jcore reads from its built-in copy (see
// config.DefaultsLayer).
func templateOnly(relPath string) bool {
	return filepath.ToSlash(relPath) == config.ProjectDefaultsFileName
}

// copyOrRenderFile copies srcPath to destPath. If srcPath ends in TemplateExt,
// its content is executed as a Go template against data first.
func copyOrRenderFile(srcFS fs.FS, srcPath, destPath string, data any) error {
	content, err := fs.ReadFile(srcFS, srcPath)
	if err != nil {
		return err
	}

	if strings.HasSuffix(srcPath, TemplateExt) {
		content, err = renderTemplate(filepath.Base(srcPath), content, data)
		if err != nil {
			return fmt.Errorf("failed to render template %s: %w", srcPath, err)
		}
	}

	return os.WriteFile(destPath, content, 0644)
}

// UpdateProject updates the project files from the embedded assets.
// If only is non-empty, exclusively those files are considered (and always
// overwritten, regardless of checksum). Otherwise every file is considered
// using the normal checksum-based rules, except files listed in force, which
// are always overwritten regardless of checksum status.
func UpdateProject(projectDir string, only []string, force []string) error {
	checksums, err := LoadChecksums(projectDir)
	if err != nil {
		return fmt.Errorf("failed to load checksums: %w", err)
	}

	template := viper.GetString("template")
	if template == "" {
		template = DefaultTemplate
	}

	fmt.Printf("Updating project using template: %s\n", template)

	data := CurrentTemplateData()
	data.PHPVersion = ResolvePHPVersion(projectDir, template)
	data.TimberVersion = ResolveTimberVersion(projectDir, data.Branch)

	// 1. Update Base Assets
	err = updateFromFS(container.BaseAssets, "base", projectDir, checksums, only, force, data)
	if err != nil {
		return fmt.Errorf("failed to update base assets: %w", err)
	}

	// 2. Update Template Assets
	templatePath := filepath.Join("templates", template)
	err = updateFromFS(container.TemplateAssets, templatePath, projectDir, checksums, only, force, data)
	if err != nil {
		// Template might not exist in embedded assets, just warn if it's not "jcore3"
		if template != DefaultTemplate {
			fmt.Printf("Warning: Template assets for '%s' not found or failed to update.\n", template)
		}
	}

	// 3. Keep composer.json's PHP platform version current even when the
	// file is locally modified (it nearly always is, so the checksum rules
	// above would skip it): roave/security-advisories refuses installs on
	// a vulnerable PHP version.
	if len(only) == 0 || slices.Contains(only, "composer.json") {
		changed, err := SyncComposerPlatformPHP(projectDir, data.PHPVersion, checksums)
		if err != nil {
			fmt.Printf("Warning: failed to update the PHP version in composer.json: %v\n", err)
		} else if changed {
			fmt.Printf("  [  OK  ] Set composer.json platform PHP to %s (run `composer update --lock` to refresh composer.lock)\n", data.PHPVersion)
		}
	}

	// 4. Drop personal settings from the committed jcore.toml, where
	// they'd be imposed on the whole team and are ignored anyway.
	if len(only) == 0 {
		if err := removePersonalSettings(projectDir); err != nil {
			fmt.Printf("Warning: failed to clean up jcore.toml: %v\n", err)
		}
	}

	// Save updated checksums
	if err := SaveChecksums(projectDir, checksums); err != nil {
		return fmt.Errorf("failed to save checksums: %w", err)
	}

	// Updating only some files doesn't bring the whole project up to this
	// version's templates, but still needs this version to run.
	if err := RecordCLIVersion(projectDir, config.AppVersion, len(only) == 0); err != nil {
		return fmt.Errorf("failed to write %s: %w", CLIVersionFile, err)
	}

	return nil
}

// removePersonalSettings deletes the settings jcore.toml may not contain
// (personal ones, see config.ClassPersonal), which the running CLI ignores.
// The file is only rewritten when there's something to remove.
func removePersonalSettings(projectDir string) error {
	store, err := config.OpenStore(config.ScopeProject, projectDir, "")
	if err != nil {
		return err
	}
	removed := store.RemoveDisallowed()
	if len(removed) == 0 {
		return nil
	}
	if err := store.Save(); err != nil {
		return err
	}
	fmt.Printf("  [  OK  ] Removed personal settings from jcore.toml: %s. Set them in your global config or .localConfig.toml instead.\n", strings.Join(removed, ", "))
	return nil
}

// DetectModifiedFiles returns the relative paths of scaffolded files that
// have a stored checksum but no longer match it - i.e. files that "jcore
// update" would normally skip because they appear to have been modified.
func DetectModifiedFiles(projectDir string) ([]string, error) {
	checksums, err := LoadChecksums(projectDir)
	if err != nil {
		return nil, fmt.Errorf("failed to load checksums: %w", err)
	}

	template := viper.GetString("template")
	if template == "" {
		template = DefaultTemplate
	}

	modified := make(map[string]bool)
	collect := func(srcFS fs.FS, srcRoot string) {
		_ = fs.WalkDir(srcFS, srcRoot, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}

			relPath, _ := filepath.Rel(srcRoot, path)
			destRelPath := strings.TrimSuffix(relPath, TemplateExt)
			if destRelPath == "jcore.toml" || destRelPath == ".localConfig.toml" || templateOnly(destRelPath) {
				return nil
			}

			storedChecksum, exists := checksums[destRelPath]
			if !exists {
				return nil
			}

			currentChecksum, err := CalculateChecksum(filepath.Join(projectDir, destRelPath))
			if err != nil {
				// Missing or unreadable: not a "modified" case.
				return nil
			}

			if currentChecksum != storedChecksum {
				modified[destRelPath] = true
			}

			return nil
		})
	}

	collect(container.BaseAssets, "base")
	collect(container.TemplateAssets, filepath.Join("templates", template))

	result := make([]string, 0, len(modified))
	for f := range modified {
		result = append(result, f)
	}
	sort.Strings(result)

	return result, nil
}

func updateFromFS(srcFS fs.FS, srcRoot, destRoot string, checksums map[string]string, only []string, force []string, data TemplateData) error {
	return fs.WalkDir(srcFS, srcRoot, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		relPath, _ := filepath.Rel(srcRoot, path)
		if relPath == "." {
			return nil
		}

		destRelPath := strings.TrimSuffix(relPath, TemplateExt)

		// Skip some files that should never be overwritten during update
		if destRelPath == "jcore.toml" || destRelPath == ".localConfig.toml" || templateOnly(destRelPath) {
			return nil
		}

		destPath := filepath.Join(destRoot, destRelPath)

		if d.IsDir() {
			return os.MkdirAll(destPath, 0755)
		}

		// If "only" is set, exclusively consider those files.
		if len(only) > 0 && !slices.Contains(only, destRelPath) {
			return nil
		}

		// Forced files are always overwritten, regardless of checksum status.
		forced := slices.Contains(force, destRelPath)

		shouldUpdate := forced
		if !forced {
			if _, err := os.Stat(destPath); os.IsNotExist(err) {
				// File doesn't exist, always create it
				shouldUpdate = true
			} else {
				// File exists, check checksum
				storedChecksum, exists := checksums[destRelPath]
				if !exists {
					// No stored checksum, safer to skip unless forced (but we'll stick to original logic for now)
					// Or maybe it's a new file in the base assets that wasn't there before
					fmt.Printf("  [ SKIP ] %s (no checksum found, manual modification possible)\n", destRelPath)
					return nil
				}

				currentChecksum, err := CalculateChecksum(destPath)
				if err != nil {
					return err
				}

				if currentChecksum == storedChecksum {
					// File hasn't been modified by user, safe to update
					shouldUpdate = true
				} else {
					fmt.Printf("  [ SKIP ] %s (modified by user)\n", destRelPath)
					return nil
				}
			}
		}

		if shouldUpdate {
			status := "  OK  "
			if forced {
				status = "FORCED"
			}
			fmt.Printf("  [%s] Updating %s\n", status, destRelPath)
			if err := copyOrRenderFile(srcFS, path, destPath, data); err != nil {
				return err
			}

			// Update checksum
			newChecksum, _ := CalculateChecksum(destPath)
			checksums[destRelPath] = newChecksum

			// Set permissions if needed
			if filepath.HasPrefix(destRelPath, ".config/scripts") || filepath.Ext(destRelPath) == ".sh" {
				_ = os.Chmod(destPath, 0755)
			}
		}

		return nil
	})
}
