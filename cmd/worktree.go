package cmd

import (
	"context"
	"fmt"
	"io"
	"path/filepath"

	ghconfig "github.com/cli/go-gh/v2/pkg/config"
	"github.com/spf13/cobra"
	"github.com/tchssk/gh-local/internal/github"
	"github.com/tchssk/gh-local/internal/target"
	"github.com/tchssk/gh-local/internal/worktree"
)

// WorktreeCmd returns the "worktree" command, which groups the commands for worktrees.
func WorktreeCmd(root *rootOptions) *cobra.Command {
	var worktreeRoot string

	cmd := &cobra.Command{
		Use:   "worktree <command>",
		Short: "Manage the worktrees of pull requests and issues",
		Long: `Manage detached worktrees of pull requests and issues.

A worktree is at <worktree-root>/OWNER/REPO/<number>/REPO. It has no branch.`,
	}

	cmd.PersistentFlags().StringVar(&worktreeRoot, "worktree-root",
		filepath.Join(ghconfig.DataDir(), "gh-local", "worktrees"), "Directory for worktrees")

	cmd.AddCommand(AddCmd(root, &worktreeRoot))
	cmd.AddCommand(ListCmd(root, &worktreeRoot))
	cmd.AddCommand(GCCmd(root, &worktreeRoot))

	return cmd
}

type addOptions struct {
	cloneOptions
	force bool
	json  bool

	worktreeRoot *string
	newClient    func() (github.ClientOps, error)
}

// AddCmd returns the "worktree add" command.
func AddCmd(root *rootOptions, worktreeRoot *string) *cobra.Command {
	opts := &addOptions{
		cloneOptions: cloneOptions{
			lockPath:  root.lockPath,
			findClone: root.findClone,
			makeClone: root.makeClone,
		},
		worktreeRoot: worktreeRoot,
		newClient:    root.newClient,
	}

	cmd := &cobra.Command{
		Use:   "add <target>",
		Short: "Make or update the worktree of a pull request or an issue",
		Long: `Print the path of the worktree of a pull request or an issue, making it from the clone.

An existing worktree of a pull request moves to the latest head of the pull request.
Changes in it are an error unless --force is given. A worktree of an issue stays at the
commit of the default branch that it was made at.`,
		Example: `  # Go to a worktree of the pull request, cloning the repository if needed
  $ cd "$(gh local worktree add --clone https://github.com/OWNER/REPO/pull/123)"`,
		Args: func(cmd *cobra.Command, args []string) error {
			return usage(cobra.ExactArgs(1)(cmd, args))
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			return runAdd(cmd.Context(), cmd.OutOrStdout(), cmd.ErrOrStderr(), opts, args[0])
		},
	}

	opts.addFlags(cmd.Flags())
	cmd.Flags().BoolVar(&opts.force, "force", false, "Discard changes in the worktree when updating it")
	cmd.Flags().BoolVar(&opts.json, "json", false, "Print JSON instead of the path")

	return cmd
}

// addResult is the output of worktree add --json.
type addResult struct {
	result
	Worktree     string `json:"worktree"`
	Head         string `json:"head"`
	PreviousHead string `json:"previous_head"`
	Created      bool   `json:"created"`
	Updated      bool   `json:"updated"`
}

func runAdd(ctx context.Context, out, log io.Writer, opts *addOptions, arg string) error {
	t, err := target.Parse(arg)
	if err != nil {
		return usage(err)
	}
	if t.Kind == target.KindRepo {
		return usage(fmt.Errorf("%s: needs a pull request or an issue", arg))
	}
	// Ask GitHub even for a URL: GitHub sends /issues/N of a pull request to /pull/N,
	// so such URLs go around, and a wrong kind would check out the wrong commit.
	if t, err = resolve(opts.newClient, t); err != nil {
		return err
	}
	root, err := filepath.Abs(*opts.worktreeRoot)
	if err != nil {
		return err
	}

	unlock, err := lock(ctx, opts.lockPath)
	if err != nil {
		return err
	}
	defer unlock()

	dir, err := opts.locate(t, log)
	if err != nil {
		return err
	}
	wt, err := worktree.Ensure(dir, root, t, opts.force)
	if err != nil {
		return err
	}
	switch {
	case wt.Created:
		fmt.Fprintf(log, "created %s at %s\n", wt.Path, wt.Head)
	case wt.Updated:
		fmt.Fprintf(log, "updated %s from %s to %s\n", wt.Path, wt.PreviousHead, wt.Head)
	}

	if opts.json {
		return printJSON(out, addResult{
			result:       newResult(t, dir),
			Worktree:     wt.Path,
			Head:         wt.Head,
			PreviousHead: wt.PreviousHead,
			Created:      wt.Created,
			Updated:      wt.Updated,
		})
	}
	_, err = fmt.Fprintln(out, wt.Path)
	return err
}
