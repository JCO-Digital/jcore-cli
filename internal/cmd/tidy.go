package cmd

import (
	"fmt"
	"strings"

	"github.com/AlecAivazis/survey/v2"
	"github.com/JCO-Digital/jcore/internal/docker"
	"github.com/JCO-Digital/jcore/internal/project"
	"github.com/spf13/cobra"
)

// tidyCmd deletes project files jcore has replaced and no longer uses.
var tidyCmd = &cobra.Command{
	Use:   "tidy",
	Short: "Delete project files jcore no longer uses",
	Long: `Deletes the files in the current project that jcore has replaced and
that have no local changes, so nothing is lost:

  - docker-compose.yml, replaced by the generated compose.jcore.yml;
  - the entrypoints, scripts and nginx config in .config, now generated
    in .jcore/config on every start;
  - the legacy pull scripts in .config/scripts, replaced by "jcore pull"
    (kept while a *PullLegacy setting uses them);
  - the .md5sum.* checksum files of very old jcore versions.

Files with local changes are never deleted: jcore keeps using them and
warns about them on start. Older jcore versions still use these files, so
only tidy a project once everyone on it runs jcore 4.11 or later. The
deletions are left for you to commit.

The stored checksums of files that are missing are removed too, even
when no files are deleted.

Unlike "jcore clean", this never touches containers, volumes or the
database.`,
	Args: cobra.NoArgs,
	Run: func(cmd *cobra.Command, args []string) {
		projectDir := currentProjectDir()
		if projectDir == "" {
			return
		}

		// Missing files' checksums go whether or not any files get deleted.
		pruned, err := project.PruneChecksums(projectDir)
		if err != nil {
			fmt.Printf("Error: %v\n", err)
			return
		}
		if len(pruned) > 0 {
			fmt.Printf("Removed the stored checksums of %d missing files: %s\n", len(pruned), strings.Join(pruned, ", "))
		}

		files, err := project.ObsoleteFiles(projectDir)
		if err != nil {
			fmt.Printf("Error: %v\n", err)
			return
		}
		if len(files) == 0 {
			fmt.Println("No files to delete: the project has no files jcore no longer uses.")
			return
		}
		yes, _ := cmd.Flags().GetBool("yes")
		deleteObsoleteFiles(projectDir, files, yes)
	},
}

// deleteObsoleteFiles lists files, asks before deleting them unless yes is
// set, and deletes them.
func deleteObsoleteFiles(projectDir string, files []project.ObsoleteFile, yes bool) {
	fmt.Println("These files have no local changes and are no longer used by jcore:")
	for _, f := range files {
		fmt.Printf("  %s  (%s)\n", f.Path, f.Reason)
	}
	fmt.Println("Older jcore versions still use them: only delete them once everyone on the project runs jcore 4.11 or later.")

	if !yes {
		if !docker.StdioIsTerminal() {
			fmt.Println("Run `jcore tidy --yes` to delete them.")
			return
		}
		confirmed := false
		prompt := &survey.Confirm{Message: fmt.Sprintf("Delete these %d files?", len(files)), Default: false}
		if err := survey.AskOne(prompt, &confirmed); err != nil || !confirmed {
			fmt.Println("No files deleted.")
			return
		}
	}

	if err := project.RemoveObsoleteFiles(projectDir, files); err != nil {
		fmt.Printf("Error: %v\n", err)
		return
	}
	fmt.Printf("Deleted %d files. Commit the change, so the rest of the team gets it too.\n", len(files))
}

func init() {
	rootCmd.AddCommand(tidyCmd)
	tidyCmd.Flags().BoolP("yes", "y", false, "Delete without asking")
}
