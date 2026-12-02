package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"

	"github.com/spf13/cobra"
	"github.com/tchssk/gh-local/internal/github"
	"github.com/tchssk/gh-local/internal/worktree"
)

type gcOptions struct {
	dryRun bool
	force  bool

	worktreeRoot *string // the --worktree-root of the worktree command
	lockPath     string
	newClient    func() (github.ClientOps, error)
}

// GCCmd returns the "worktree gc" command.
func GCCmd(root *rootOptions, worktreeRoot *string) *cobra.Command {
	opts := &gcOptions{
		worktreeRoot: worktreeRoot,
		lockPath:     root.lockPath,
		newClient:    root.newClient,
	}

	cmd := &cobra.Command{
		Use:   "gc",
		Short: "Remove the worktrees of closed pull requests and issues",
		Long: `Remove the worktrees made by worktree add whose pull request or issue is closed or merged.

A worktree with changes is kept unless --force is given. Branches are kept.`,
		Example: `  # Show what would be removed
  $ gh local worktree gc --dry-run`,
		Args: func(cmd *cobra.Command, args []string) error {
			return usage(cobra.NoArgs(cmd, args))
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			return runGC(cmd.Context(), cmd.OutOrStdout(), cmd.ErrOrStderr(), opts)
		},
	}

	cmd.Flags().BoolVar(&opts.dryRun, "dry-run", false, "Print the worktrees that would be removed")
	cmd.Flags().BoolVar(&opts.force, "force", false, "Remove worktrees with changes too, discarding the changes")

	return cmd
}

// runGC prints the path of each removed worktree to out, and what it skips to log.
func runGC(ctx context.Context, out, log io.Writer, opts *gcOptions) error {
	root, err := filepath.Abs(*opts.worktreeRoot)
	if err != nil {
		return err
	}
	if !opts.dryRun {
		unlock, err := lock(ctx, opts.lockPath)
		if err != nil {
			return err
		}
		defer unlock()
	}
	entries := worktree.List(root)
	if len(entries) == 0 {
		return nil
	}
	client, err := opts.newClient()
	if err != nil {
		return err
	}

	var errs []error
	for _, e := range entries {
		url := e.Target.URL()
		i, err := client.Issue(e.Target)
		if github.IsNotFound(err) {
			fmt.Fprintf(log, "skipped %s: %s is not found\n", e.Path, url)
			continue
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", url, err))
			continue
		}
		if i.State == github.StateOpen {
			continue
		}
		if !opts.force {
			dirty, err := worktree.Dirty(e.Path)
			if err != nil {
				errs = append(errs, err)
				continue
			}
			if dirty {
				fmt.Fprintf(log, "skipped %s: has changes; use --force to discard them\n", e.Path)
				continue
			}
		}
		if !opts.dryRun {
			if err := worktree.Remove(root, e.Path, opts.force); err != nil {
				errs = append(errs, err)
				continue
			}
		}
		fmt.Fprintln(out, e.Path)
	}
	return errors.Join(errs...)
}
