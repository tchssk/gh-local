package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tchssk/gh-local/internal/clone"
	"github.com/tchssk/gh-local/internal/github"
	"github.com/tchssk/gh-local/internal/target"
)

func addOptionsFor(t *testing.T, clonePath string) *addOptions {
	root := filepath.Join(t.TempDir(), "worktrees")
	return &addOptions{
		cloneOptions: testCloneOptions(t, clonePath),
		worktreeRoot: &root,
		newClient:    kindClient(target.KindPR),
	}
}

// kindClient answers that any number is an open pull request or issue of kind k.
func kindClient(k target.Kind) func() (github.ClientOps, error) {
	return func() (github.ClientOps, error) {
		return &github.MockClient{IssueFn: func(target.Target) (*github.Issue, error) {
			return &github.Issue{Kind: k, State: github.StateOpen}, nil
		}}, nil
	}
}

func TestRunAdd(t *testing.T) {
	t.Run("json, then path", func(t *testing.T) {
		cl, head := newClone(t)
		opts := addOptionsFor(t, cl)
		opts.json = true
		wt := filepath.Join(*opts.worktreeRoot, "o", "r", "1", "r")
		var out, log bytes.Buffer

		require.NoError(t, runAdd(context.Background(), &out, &log, opts, "https://github.com/o/r/pull/1"))

		var m map[string]any
		require.NoError(t, json.Unmarshal(out.Bytes(), &m))
		assert.Equal(t, map[string]any{
			"url": "https://github.com/o/r/pull/1", "kind": "pr", "owner": "o", "repo": "r", "number": float64(1),
			"clone": cl, "worktree": wt, "head": head, "previous_head": "", "created": true, "updated": false,
		}, m)
		assert.Equal(t, fmt.Sprintf("created %s at %s\n", wt, head), log.String())
		assert.FileExists(t, opts.lockPath)

		out.Reset()
		log.Reset()
		opts.json = false
		require.NoError(t, runAdd(context.Background(), &out, &log, opts, "https://github.com/o/r/pull/1"))

		assert.Equal(t, wt+"\n", out.String())
		assert.Empty(t, log.String(), "nothing changed")
	})

	// The kind comes from GitHub, not from the target.
	for _, tc := range []struct {
		name, arg, url string
		kind           target.Kind
		pr             bool // whether the worktree is at the pull request's head, not the default branch
	}{
		{"number", "o/r#1", "https://github.com/o/r/pull/1", target.KindPR, true},
		{"issue URL of a pull request", "https://github.com/o/r/issues/1", "https://github.com/o/r/pull/1", target.KindPR, true},
		{"pull request URL of an issue", "https://github.com/o/r/pull/1", "https://github.com/o/r/issues/1", target.KindIssue, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cl, prHead := newClone(t)
			opts := addOptionsFor(t, cl)
			opts.newClient = kindClient(tc.kind)
			opts.json = true
			var out bytes.Buffer

			require.NoError(t, runAdd(context.Background(), &out, io.Discard, opts, tc.arg))

			var m map[string]any
			require.NoError(t, json.Unmarshal(out.Bytes(), &m))
			assert.Equal(t, tc.url, m["url"])
			assert.Equal(t, tc.pr, m["head"] == prHead)
		})
	}

	t.Run("not found", func(t *testing.T) {
		cl, _ := newClone(t)
		opts := addOptionsFor(t, cl)
		opts.newClient = func() (github.ClientOps, error) {
			return &github.MockClient{IssueFn: func(target.Target) (*github.Issue, error) {
				return nil, notFound(t)
			}}, nil
		}

		err := runAdd(context.Background(), io.Discard, io.Discard, opts, "https://github.com/o/r/pull/1")

		assert.ErrorContains(t, err, "o/r#1: no such pull request or issue")
		assert.NoFileExists(t, opts.lockPath)
	})

	t.Run("relative worktree root", func(t *testing.T) {
		cl, _ := newClone(t)
		opts := addOptionsFor(t, cl)
		opts.newClient = kindClient(target.KindIssue)
		rel := "wt"
		opts.worktreeRoot = &rel
		t.Chdir(t.TempDir())
		var out bytes.Buffer

		require.NoError(t, runAdd(context.Background(), &out, io.Discard, opts, "https://github.com/o/r/issues/2"))

		assert.True(t, filepath.IsAbs(out.String()))
	})

	t.Run("repository", func(t *testing.T) {
		opts := addOptionsFor(t, "/src/o/r")

		err := runAdd(context.Background(), io.Discard, io.Discard, opts, "o/r")

		assert.Equal(t, exitUsage, exitCode(err))
		assert.NoFileExists(t, opts.lockPath)
	})

	t.Run("clone not found", func(t *testing.T) {
		opts := addOptionsFor(t, "")
		opts.findClone = func([]string, target.Target) (string, error) { return "", clone.ErrNotFound }

		err := runAdd(context.Background(), io.Discard, io.Discard, opts, "https://github.com/o/r/pull/1")

		assert.Equal(t, exitNotFound, exitCode(err))
	})
}

func TestWorktreeCmd(t *testing.T) {
	root := RootCmd()

	for _, path := range [][]string{{"worktree", "add"}, {"worktree", "list"}, {"worktree", "gc"}} {
		cmd, _, err := root.Find(path)

		require.NoError(t, err)
		assert.Equal(t, "gh local "+path[0]+" "+path[1], cmd.CommandPath())
		assert.NotNil(t, cmd.Flag("worktree-root"), "inherited")
	}
	for _, name := range []string{"gc", "list"} {
		cmd, args, err := root.Find([]string{name})

		require.NoError(t, err)
		assert.Equal(t, root, cmd, "%s is not a command of the root", name)
		assert.Equal(t, []string{name}, args)
	}
}
