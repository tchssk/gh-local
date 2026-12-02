package cmd

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"
	"github.com/tchssk/gh-local/internal/github"
	"github.com/tchssk/gh-local/internal/target"
	"github.com/tchssk/gh-local/internal/worktree"
)

type listOptions struct {
	json  bool
	state bool

	worktreeRoot *string // the --worktree-root of the worktree command
	newClient    func() (github.ClientOps, error)
}

// ListCmd returns the "worktree list" command.
func ListCmd(root *rootOptions, worktreeRoot *string) *cobra.Command {
	opts := &listOptions{
		worktreeRoot: worktreeRoot,
		newClient:    root.newClient,
	}

	cmd := &cobra.Command{
		Use:   "list",
		Short: "List the worktrees",
		Long:  "List the worktrees made by worktree add with their commit and whether they have changes.",
		Example: `  # Show whether each pull request or issue is still open
  $ gh local worktree list --state`,
		Args: func(cmd *cobra.Command, args []string) error {
			return usage(cobra.NoArgs(cmd, args))
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			return runList(cmd.OutOrStdout(), cmd.ErrOrStderr(), opts)
		},
	}

	cmd.Flags().BoolVar(&opts.json, "json", false, "Print JSON")
	cmd.Flags().BoolVar(&opts.state, "state", false, "Look up the state of each pull request or issue on GitHub")

	return cmd
}

// listItem is a worktree in the output. Kind and State are known only with --state.
type listItem struct {
	URL     string       `json:"url"`
	Path    string       `json:"path"`
	Head    string       `json:"head"`
	Changed bool         `json:"changed"`
	Kind    target.Kind  `json:"kind,omitempty"`
	State   github.State `json:"state,omitempty"`
}

func runList(out, log io.Writer, opts *listOptions) error {
	root, err := filepath.Abs(*opts.worktreeRoot)
	if err != nil {
		return err
	}
	entries := worktree.List(root)
	var client github.ClientOps
	if opts.state && len(entries) > 0 {
		if client, err = opts.newClient(); err != nil {
			return err
		}
	}

	items := []listItem{}
	var errs []error
	for _, e := range entries {
		it := listItem{URL: e.Target.URL(), Path: e.Path}
		if it.Head, err = worktree.Head(e.Path); err != nil {
			errs = append(errs, err)
			continue
		}
		if it.Changed, err = worktree.Dirty(e.Path); err != nil {
			errs = append(errs, err)
			continue
		}
		if client != nil {
			i, err := client.Issue(e.Target)
			switch {
			case github.IsNotFound(err):
				fmt.Fprintf(log, "%s is not found\n", it.URL)
			case err != nil:
				errs = append(errs, fmt.Errorf("%s: %w", it.URL, err))
			default:
				t := e.Target
				t.Kind = i.Kind
				it.URL, it.Kind, it.State = t.URL(), i.Kind, i.State
			}
		}
		items = append(items, it)
	}

	if opts.json {
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		return errors.Join(append(errs, enc.Encode(items))...)
	}
	var b bytes.Buffer
	tw := tabwriter.NewWriter(&b, 0, 4, 2, ' ', 0)
	for _, it := range items {
		changed := ""
		if it.Changed {
			changed = "changed"
		}
		fmt.Fprintf(tw, "%s\t%s\t%.7s\t%s\t%s\n", it.URL, it.Path, it.Head, changed, it.State)
	}
	if err := tw.Flush(); err != nil {
		return err
	}
	// tabwriter pads the empty cells at the end of a line too.
	for line := range strings.Lines(b.String()) {
		fmt.Fprintln(out, strings.TrimRight(line, " \n"))
	}
	return errors.Join(errs...)
}
