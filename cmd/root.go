package cmd

import (
	"context"
	"fmt"
	"os"

	"github.com/spf13/cobra"
)

// RootCmd returns the root "local" command.
func RootCmd() *cobra.Command {
	root := &cobra.Command{
		Use:   "local <target>",
		Short: "Find the local clone of a GitHub URL",
		Long:  "Print the path of the local clone of a GitHub repository, pull request, or issue.",
		// Show "gh local" instead of just "local" in help and usage output.
		Annotations: map[string]string{
			cobra.CommandDisplayNameAnnotation: "gh local",
		},
		Version:       Version,
		SilenceUsage:  true,
		SilenceErrors: true,
	}

	root.SetVersionTemplate("gh local version {{.Version}}\n")

	return root
}

func execute(root *cobra.Command, args []string) error {
	root.SetArgs(args)
	err := root.ExecuteContext(context.Background())
	if err != nil {
		fmt.Fprintln(root.ErrOrStderr(), err)
	}
	return err
}

// Execute runs the root command with the process arguments and exits non-zero on failure.
func Execute() {
	if err := execute(RootCmd(), os.Args[1:]); err != nil {
		os.Exit(1)
	}
}
