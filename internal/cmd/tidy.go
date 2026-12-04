package cmd

import (
	"fmt"
	"strings"

	"github.com/AlecAivazis/survey/v2"
	"github.com/JCO-Digital/jcore/internal/config"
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
  - the .md5sum.* checksum files of very old jcore versions;
  - defaults.toml and env-values.toml, now built into jcore. jcore.toml
    names the template, whose built-in defaults jcore then uses, and the
    values the project changed in these files move to jcore.toml, extra
    .env variables to its [env] table. A moved value outranks your global
    config, as everything in jcore.toml does.

Other files with local changes are never deleted: jcore keeps using them and
warns about them on start. Older jcore versions still use these files, so
tidying makes the project require the jcore version you run it with: only
tidy a project once everyone on it has updated. The changes are left for
you to commit.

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
	fmt.Println("jcore no longer uses these files, and deleting them loses nothing:")
	for _, f := range files {
		fmt.Printf("  %s  (%s)\n", f.Path, f.Reason)
	}
	moves, err := project.ConfigMoves(projectDir, files)
	if err != nil {
		fmt.Printf("Error: %v\n", err)
		return
	}
	if len(moves) > 0 {
		fmt.Println("These values move to jcore.toml first, so the project's settings stay the same:")
		for _, m := range moves {
			fmt.Printf("  %s  (from %s)\n", m, m.From)
		}
	}
	fmt.Printf("Older jcore versions still use them: deleting them makes the project require jcore %s or later, so only do it once everyone on the project has updated.\n", config.AppVersion)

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
