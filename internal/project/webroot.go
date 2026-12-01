package project

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/JCO-Digital/jcore/internal/docker"
)

// webrootVolume is the compose volume holding WordPress core, the webroot
// the wordpress and web services share (see container/compose.yml).
const webrootVolume = "wordpress"

// LegacyWebrootRelPath is where WordPress core used to be bind-mounted
// from, before it moved into webrootVolume.
const LegacyWebrootRelPath = ".jcore/wordpress"

// disableUpdatesScript defines AUTOMATIC_UPDATER_DISABLED in an existing
// wp-config.php that doesn't mention it yet.
const disableUpdatesScript = `f="$WEBROOT/wp-config.php"
[ -f "$f" ] || exit 0
grep -q AUTOMATIC_UPDATER_DISABLED "$f" && exit 0
wp config set AUTOMATIC_UPDATER_DISABLED true --raw --type=constant --path="$WEBROOT"`

// DisableAutomaticUpdates defines AUTOMATIC_UPDATER_DISABLED in the
// project's wp-config.php before its containers start. wp-cron really runs
// locally (the loopback service routes WordPress's requests to its own
// site), and a production database brings its auto_update_plugins setting
// along, so without this WordPress would start updating plugins on its
// own.
//
// jcore's built-in entrypoint sets it itself, so this is only needed when
// the project's own .config/docker-entrypoint.sh runs instead, which older
// copies don't: one with local changes (see UsesProjectEntrypoint), or any
// copy under a customised docker-compose.yml, which mounts .config itself.
//
// wp-config.php lives in the webroot volume, so this runs in a throwaway
// wordpress container. It's skipped while the volume doesn't exist yet,
// since there's no wp-config.php to change before the first start.
func DisableAutomaticUpdates(projectDir string) error {
	if !UsesProjectEntrypoint(projectDir) {
		compose, err := ResolveComposeFiles(projectDir)
		if err != nil || !slices.Contains(compose.Files, LegacyComposeFile) {
			return err
		}
	}

	exists, err := docker.VolumeExists(ComposeProjectName(projectDir) + "_" + webrootVolume)
	if err != nil || !exists {
		return err
	}
	out, err := docker.ComposeRunOneOff(projectDir, "wordpress", "sh", []string{"-c", disableUpdatesScript})
	if err != nil {
		return fmt.Errorf("disabling automatic updates in wp-config.php: %w\n%s", err, strings.TrimSpace(out))
	}
	return nil
}

// LegacyWebrootNotice returns a hint to delete .jcore/wordpress if the
// project still has it from before WordPress core moved into a volume, or
// "" if it doesn't.
func LegacyWebrootNotice(projectDir string) string {
	if _, err := os.Stat(filepath.Join(projectDir, LegacyWebrootRelPath)); err != nil {
		return ""
	}
	return "WordPress core now lives in a Docker volume, so " + LegacyWebrootRelPath + " is no longer used.\n" +
		"Copy anything you still need from its wp-config.php, then delete it:\n" +
		"  rm -rf " + LegacyWebrootRelPath + "\n" +
		"(with sudo if Docker left folders owned by root in it)."
}
