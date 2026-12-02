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
	"github.com/tchssk/gh-local/internal/target"
)

func addOptionsFor(t *testing.T, clonePath string) *addOptions {
	root := filepath.Join(t.TempDir(), "worktrees")
	return &addOptions{
		cloneOptions: testCloneOptions(t, clonePath),
		worktreeRoot: &root,
		newClient:    noAPI,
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

	t.Run("number", func(t *testing.T) {
		cl, head := newClone(t)
		opts := addOptionsFor(t, cl)
		opts.newClient = prClient
		var out bytes.Buffer

		require.NoError(t, runAdd(context.Background(), &out, io.Discard, opts, "o/r#1"))

		assert.Equal(t, filepath.Join(*opts.worktreeRoot, "o", "r", "1", "r")+"\n", out.String())
		assert.Equal(t, head, gitRun(t, filepath.Join(*opts.worktreeRoot, "o", "r", "1", "r"), "rev-parse", "HEAD"))
	})

	t.Run("relative worktree root", func(t *testing.T) {
		cl, _ := newClone(t)
		opts := addOptionsFor(t, cl)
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
