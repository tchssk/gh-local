package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	ghconfig "github.com/cli/go-gh/v2/pkg/config"
	"github.com/gofrs/flock"
	"github.com/spf13/cobra"
	"github.com/tchssk/gh-local/internal/clone"
	"github.com/tchssk/gh-local/internal/github"
	"github.com/tchssk/gh-local/internal/target"
	"github.com/tchssk/gh-local/internal/worktree"
)

type rootOptions struct {
	roots        []string
	worktreeRoot string
	clone        bool
	worktree     bool
	force        bool
	json         bool

	lockPath  string
	newClient func() (github.ClientOps, error)
	findClone func([]string, target.Target) (string, error)
	makeClone func(string, target.Target, io.Writer) (string, error)
}

// RootCmd returns the root "local" command.
func RootCmd() *cobra.Command {
	opts := &rootOptions{
		lockPath:  filepath.Join(ghconfig.StateDir(), "gh-local", "lock"),
		newClient: func() (github.ClientOps, error) { return github.NewClient() },
		findClone: clone.Find,
		makeClone: clone.Clone,
	}

	root := &cobra.Command{
		Use:   "local <target>",
		Short: "Find the local clone of a GitHub URL",
		Long: `Print the path of the local clone of a GitHub repository, pull request, or issue.

The target is a URL such as https://github.com/OWNER/REPO/pull/123, OWNER/REPO,
OWNER/REPO#123, or a git remote URL. The clone is looked for at <root>/OWNER/REPO.`,
		Example: `  # Go to the clone
  $ cd "$(gh local https://github.com/OWNER/REPO/pull/123)"

  # Go to a worktree of the pull request, cloning the repository if needed
  $ cd "$(gh local --clone --worktree https://github.com/OWNER/REPO/pull/123)"`,
		// Show "gh local" instead of just "local" in help and usage output.
		Annotations: map[string]string{
			cobra.CommandDisplayNameAnnotation: "gh local",
		},
		Args: func(cmd *cobra.Command, args []string) error {
			return usage(cobra.ExactArgs(1)(cmd, args))
		},
		Version:       Version,
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runRoot(cmd.Context(), cmd.OutOrStdout(), cmd.ErrOrStderr(), opts, args[0])
		},
	}

	root.SetVersionTemplate("gh local version {{.Version}}\n")
	root.SetFlagErrorFunc(func(_ *cobra.Command, err error) error { return usage(err) })

	root.PersistentFlags().StringVar(&opts.worktreeRoot, "worktree-root",
		filepath.Join(ghconfig.DataDir(), "gh-local", "worktrees"), "Directory for worktrees")
	root.Flags().StringArrayVar(&opts.roots, "root", []string{"."}, "Directory to look for clones in; repeat for more")
	root.Flags().BoolVar(&opts.clone, "clone", false, "Clone the repository into the first root when no clone is found")
	root.Flags().BoolVar(&opts.worktree, "worktree", false, "Print a worktree of the pull request or the issue, making or updating it")
	root.Flags().BoolVar(&opts.force, "force", false, "Discard changes in the worktree when updating it")
	root.Flags().BoolVar(&opts.json, "json", false, "Print JSON instead of the path")

	root.AddCommand(GCCmd(opts))
	root.AddCommand(ListCmd(opts))

	return root
}

// result is the output of --json. The worktree fields appear only with --worktree.
type result struct {
	URL    string      `json:"url"`
	Kind   target.Kind `json:"kind"`
	Owner  string      `json:"owner"`
	Repo   string      `json:"repo"`
	Number int         `json:"number,omitempty"`
	Clone  string      `json:"clone"`
	*worktreeResult
}

type worktreeResult struct {
	Worktree     string `json:"worktree"`
	Head         string `json:"head"`
	PreviousHead string `json:"previous_head"`
	Created      bool   `json:"created"`
	Updated      bool   `json:"updated"`
}

func runRoot(ctx context.Context, out, log io.Writer, opts *rootOptions, arg string) error {
	t, err := target.Parse(arg)
	if err != nil {
		return usage(err)
	}
	if opts.worktree && t.Kind == target.KindRepo {
		return usage(fmt.Errorf("%s: --worktree needs a pull request or an issue", arg))
	}
	if t.Kind == target.KindNumber && (opts.worktree || opts.json) {
		if t, err = resolve(opts, t); err != nil {
			return err
		}
	}

	if opts.clone || opts.worktree {
		unlock, err := lock(ctx, opts.lockPath)
		if err != nil {
			return err
		}
		defer unlock()
	}

	dir, err := opts.findClone(opts.roots, t)
	if errors.Is(err, clone.ErrNotFound) {
		if !opts.clone {
			return &exitError{code: exitNotFound, err: err}
		}
		dir, err = opts.makeClone(opts.roots[0], t, log)
	}
	if err != nil {
		return err
	}

	res := result{URL: t.URL(), Kind: t.Kind, Owner: t.Owner, Repo: t.Repo, Number: t.Number, Clone: dir}
	path := dir
	if opts.worktree {
		root, err := filepath.Abs(opts.worktreeRoot)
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
		res.worktreeResult = &worktreeResult{
			Worktree:     wt.Path,
			Head:         wt.Head,
			PreviousHead: wt.PreviousHead,
			Created:      wt.Created,
			Updated:      wt.Updated,
		}
		path = wt.Path
	}

	if opts.json {
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		return enc.Encode(res)
	}
	_, err = fmt.Fprintln(out, path)
	return err
}

// resolve asks GitHub whether OWNER/REPO#N is a pull request or an issue.
func resolve(opts *rootOptions, t target.Target) (target.Target, error) {
	client, err := opts.newClient()
	if err != nil {
		return t, err
	}
	i, err := client.Issue(t)
	if github.IsNotFound(err) {
		return t, fmt.Errorf("%s#%d: no such pull request or issue", t.FullName(), t.Number)
	}
	if err != nil {
		return t, err
	}
	t.Kind = i.Kind
	return t, nil
}

// lock waits until no other gh local writes to clones or worktrees.
func lock(ctx context.Context, path string) (func(), error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	fl := flock.New(path)
	if _, err := fl.TryLockContext(ctx, lockRetryDelay); err != nil {
		return nil, err
	}
	return func() { fl.Unlock() }, nil
}

func execute(root *cobra.Command, args []string) error {
	root.SetArgs(args)
	err := root.ExecuteContext(context.Background())
	if err != nil {
		fmt.Fprintln(root.ErrOrStderr(), err)
	}
	return err
}

// Execute runs the root command with the process arguments and exits with the code of the error.
func Execute() {
	if err := execute(RootCmd(), os.Args[1:]); err != nil {
		os.Exit(exitCode(err))
	}
}
