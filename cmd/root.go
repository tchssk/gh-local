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
	"github.com/spf13/pflag"
	"github.com/tchssk/gh-local/internal/clone"
	"github.com/tchssk/gh-local/internal/github"
	"github.com/tchssk/gh-local/internal/target"
)

// cloneOptions finds the clone, and makes it with --clone. The root command and worktree add use it.
type cloneOptions struct {
	roots []string
	clone bool

	lockPath  string
	findClone func([]string, target.Target) (string, error)
	makeClone func(string, target.Target, io.Writer) (string, error)
}

func (o *cloneOptions) addFlags(fs *pflag.FlagSet) {
	fs.StringArrayVar(&o.roots, "root", []string{"."}, "Directory to look for clones in; repeat for more")
	fs.BoolVar(&o.clone, "clone", false, "Clone the repository into the first root when no clone is found")
}

// locate returns the clone of t, cloning it with --clone. The caller holds the lock when cloning.
func (o *cloneOptions) locate(t target.Target, log io.Writer) (string, error) {
	dir, err := o.findClone(o.roots, t)
	if errors.Is(err, clone.ErrNotFound) {
		if !o.clone {
			return "", &exitError{code: exitNotFound, err: err}
		}
		return o.makeClone(o.roots[0], t, log)
	}
	return dir, err
}

type rootOptions struct {
	cloneOptions
	json bool

	newClient func() (github.ClientOps, error)
}

// RootCmd returns the root "local" command.
func RootCmd() *cobra.Command {
	opts := &rootOptions{
		cloneOptions: cloneOptions{
			lockPath:  filepath.Join(ghconfig.StateDir(), "gh-local", "lock"),
			findClone: clone.Find,
			makeClone: clone.Clone,
		},
		newClient: func() (github.ClientOps, error) { return github.NewClient() },
	}

	root := &cobra.Command{
		Use:   "local <target>",
		Short: "Find the local clone of a GitHub URL",
		Long: `Print the path of the local clone of a GitHub repository, pull request, or issue.

The target is a URL such as https://github.com/OWNER/REPO/pull/123, OWNER/REPO,
OWNER/REPO#123, or a git remote URL. The clone is looked for at <root>/OWNER/REPO.`,
		Example: `  # Go to the clone
  $ cd "$(gh local https://github.com/OWNER/REPO/pull/123)"

  # Go to the clone, cloning the repository if needed
  $ cd "$(gh local --root ~/src --clone OWNER/REPO)"`,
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

	opts.addFlags(root.Flags())
	root.Flags().BoolVar(&opts.json, "json", false, "Print JSON instead of the path")

	root.AddCommand(WorktreeCmd(opts))

	return root
}

// result is the output of --json.
type result struct {
	URL    string      `json:"url"`
	Kind   target.Kind `json:"kind"`
	Owner  string      `json:"owner"`
	Repo   string      `json:"repo"`
	Number int         `json:"number,omitempty"`
	Clone  string      `json:"clone"`
}

func newResult(t target.Target, clone string) result {
	return result{URL: t.URL(), Kind: t.Kind, Owner: t.Owner, Repo: t.Repo, Number: t.Number, Clone: clone}
}

func runRoot(ctx context.Context, out, log io.Writer, opts *rootOptions, arg string) error {
	t, err := target.Parse(arg)
	if err != nil {
		return usage(err)
	}
	if t.Kind == target.KindNumber && opts.json {
		if t, err = resolve(opts.newClient, t); err != nil {
			return err
		}
	}
	if opts.clone {
		unlock, err := lock(ctx, opts.lockPath)
		if err != nil {
			return err
		}
		defer unlock()
	}
	dir, err := opts.locate(t, log)
	if err != nil {
		return err
	}
	if opts.json {
		return printJSON(out, newResult(t, dir))
	}
	_, err = fmt.Fprintln(out, dir)
	return err
}

func printJSON(out io.Writer, v any) error {
	enc := json.NewEncoder(out)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

// resolve asks GitHub whether OWNER/REPO#N is a pull request or an issue.
func resolve(newClient func() (github.ClientOps, error), t target.Target) (target.Target, error) {
	client, err := newClient()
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
