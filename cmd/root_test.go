package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/cli/go-gh/v2/pkg/api"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tchssk/gh-local/internal/clone"
	"github.com/tchssk/gh-local/internal/git"
	"github.com/tchssk/gh-local/internal/github"
	"github.com/tchssk/gh-local/internal/target"
)

func gitRun(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := git.Run(dir, args...)
	require.NoError(t, err)
	return out
}

// newClone makes a clone of an origin on disk that has a commit on main and pull/1/head.
// It returns the clone and the head of the pull request.
func newClone(t *testing.T) (string, string) {
	t.Helper()
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_AUTHOR_NAME", "a")
	t.Setenv("GIT_AUTHOR_EMAIL", "a@example.com")
	t.Setenv("GIT_COMMITTER_NAME", "a")
	t.Setenv("GIT_COMMITTER_EMAIL", "a@example.com")
	dir := t.TempDir()
	origin, seed, cl := filepath.Join(dir, "origin.git"), filepath.Join(dir, "seed"), filepath.Join(dir, "clone")
	gitRun(t, dir, "init", "--quiet", "--bare", "--initial-branch=main", origin)
	gitRun(t, dir, "init", "--quiet", "--initial-branch=main", seed)
	gitRun(t, seed, "commit", "--quiet", "--allow-empty", "-m", "main")
	gitRun(t, seed, "push", "--quiet", origin, "HEAD:refs/heads/main")
	gitRun(t, seed, "commit", "--quiet", "--allow-empty", "-m", "pr")
	gitRun(t, seed, "push", "--quiet", origin, "HEAD:refs/pull/1/head")
	gitRun(t, dir, "clone", "--quiet", origin, cl)
	return cl, gitRun(t, seed, "rev-parse", "HEAD")
}

// testOptions finds clonePath for any target and fails on GitHub API calls.
func testOptions(t *testing.T, clonePath string) *rootOptions {
	return &rootOptions{
		roots:        []string{"/roots/a", "/roots/b"},
		worktreeRoot: filepath.Join(t.TempDir(), "worktrees"),
		lockPath:     filepath.Join(t.TempDir(), "lock"),
		newClient: func() (github.ClientOps, error) {
			return nil, errors.New("no API calls expected")
		},
		findClone: func([]string, target.Target) (string, error) { return clonePath, nil },
		makeClone: func(string, target.Target, io.Writer) (string, error) {
			return "", errors.New("no clone expected")
		},
	}
}

func runJSON(t *testing.T, opts *rootOptions, arg string) map[string]any {
	t.Helper()
	opts.json = true
	var out bytes.Buffer
	require.NoError(t, runRoot(context.Background(), &out, io.Discard, opts, arg))
	var m map[string]any
	require.NoError(t, json.Unmarshal(out.Bytes(), &m))
	return m
}

func TestRunRoot(t *testing.T) {
	t.Run("path", func(t *testing.T) {
		opts := testOptions(t, "/src/o/r")
		var out bytes.Buffer

		require.NoError(t, runRoot(context.Background(), &out, io.Discard, opts, "https://github.com/o/r/pull/1/files"))

		assert.Equal(t, "/src/o/r\n", out.String())
		assert.NoFileExists(t, opts.lockPath, "reading takes no lock")
	})

	t.Run("json", func(t *testing.T) {
		m := runJSON(t, testOptions(t, "/src/o/r"), "https://github.com/o/r/pull/1")

		assert.Equal(t, map[string]any{
			"url": "https://github.com/o/r/pull/1", "kind": "pr", "owner": "o", "repo": "r",
			"number": float64(1), "clone": "/src/o/r",
		}, m)
	})

	t.Run("json of a repository", func(t *testing.T) {
		m := runJSON(t, testOptions(t, "/src/o/r"), "o/r")

		assert.NotContains(t, m, "number")
		assert.Equal(t, "repo", m["kind"])
	})

	t.Run("number without json needs no API", func(t *testing.T) {
		var out bytes.Buffer

		require.NoError(t, runRoot(context.Background(), &out, io.Discard, testOptions(t, "/src/o/r"), "o/r#5"))

		assert.Equal(t, "/src/o/r\n", out.String())
	})

	t.Run("number resolved", func(t *testing.T) {
		opts := testOptions(t, "/src/o/r")
		opts.newClient = func() (github.ClientOps, error) {
			return &github.MockClient{IssueFn: func(target.Target) (*github.Issue, error) {
				return &github.Issue{Kind: target.KindPR, State: github.StateOpen}, nil
			}}, nil
		}

		m := runJSON(t, opts, "o/r#5")

		assert.Equal(t, "pr", m["kind"])
		assert.Equal(t, "https://github.com/o/r/pull/5", m["url"])
	})

	t.Run("number not found", func(t *testing.T) {
		opts := testOptions(t, "/src/o/r")
		opts.json = true
		opts.newClient = func() (github.ClientOps, error) {
			return &github.MockClient{IssueFn: func(target.Target) (*github.Issue, error) {
				return nil, notFound(t)
			}}, nil
		}

		err := runRoot(context.Background(), io.Discard, io.Discard, opts, "o/r#5")

		assert.ErrorContains(t, err, "o/r#5: no such pull request or issue")
		assert.Equal(t, exitFailure, exitCode(err))
	})

	t.Run("clone not found", func(t *testing.T) {
		opts := testOptions(t, "")
		opts.findClone = func(_ []string, tg target.Target) (string, error) {
			return "", fmt.Errorf("%s: %w", tg.FullName(), clone.ErrNotFound)
		}

		err := runRoot(context.Background(), io.Discard, io.Discard, opts, "o/r")

		assert.Equal(t, exitNotFound, exitCode(err))
	})

	t.Run("clone", func(t *testing.T) {
		opts := testOptions(t, "")
		opts.clone = true
		opts.findClone = func([]string, target.Target) (string, error) { return "", clone.ErrNotFound }
		var root string
		opts.makeClone = func(r string, tg target.Target, log io.Writer) (string, error) {
			root = r
			fmt.Fprintln(log, "Cloning...")
			return filepath.Join(r, tg.Owner, tg.Repo), nil
		}
		var out, log bytes.Buffer

		require.NoError(t, runRoot(context.Background(), &out, &log, opts, "o/r"))

		assert.Equal(t, "/roots/a", root)
		assert.Equal(t, "/roots/a/o/r\n", out.String())
		assert.Equal(t, "Cloning...\n", log.String())
		assert.FileExists(t, opts.lockPath)
	})

	t.Run("worktree", func(t *testing.T) {
		cl, head := newClone(t)
		opts := testOptions(t, cl)
		opts.worktree = true
		wt := filepath.Join(opts.worktreeRoot, "o", "r", "1", "r")

		m := runJSON(t, opts, "https://github.com/o/r/pull/1")

		assert.Equal(t, map[string]any{
			"url": "https://github.com/o/r/pull/1", "kind": "pr", "owner": "o", "repo": "r", "number": float64(1),
			"clone": cl, "worktree": wt, "head": head, "previous_head": "", "created": true, "updated": false,
		}, m)
		assert.FileExists(t, opts.lockPath)

		var out, log bytes.Buffer
		opts.json = false
		require.NoError(t, runRoot(context.Background(), &out, &log, opts, "https://github.com/o/r/pull/1"))

		assert.Equal(t, wt+"\n", out.String())
		assert.Empty(t, log.String(), "nothing changed")
	})

	t.Run("relative worktree root", func(t *testing.T) {
		cl, _ := newClone(t)
		opts := testOptions(t, cl)
		opts.worktree = true
		opts.worktreeRoot = "wt"
		t.Chdir(t.TempDir())
		var out bytes.Buffer

		require.NoError(t, runRoot(context.Background(), &out, io.Discard, opts, "https://github.com/o/r/issues/2"))

		assert.True(t, filepath.IsAbs(out.String()))
	})
}

func notFound(t *testing.T) error {
	t.Helper()
	return &api.HTTPError{StatusCode: http.StatusNotFound}
}

func TestExitCode(t *testing.T) {
	for name, tc := range map[string]struct {
		args []string
		code int
	}{
		"no target":          {[]string{}, exitUsage},
		"two targets":        {[]string{"o/r", "o/s"}, exitUsage},
		"unknown flag":       {[]string{"--nope", "o/r"}, exitUsage},
		"invalid target":     {[]string{"https://gitlab.com/o/r"}, exitUsage},
		"worktree of a repo": {[]string{"--worktree", "o/r"}, exitUsage},
		"clone not found":    {[]string{"--root", "/nonexistent", "o/r"}, exitNotFound},
		"flag without value": {[]string{"--worktree-root"}, exitUsage},
	} {
		t.Run(name, func(t *testing.T) {
			root := RootCmd()
			root.SetOut(io.Discard)
			root.SetErr(io.Discard)

			err := execute(root, tc.args)

			require.Error(t, err)
			assert.Equal(t, tc.code, exitCode(err))
		})
	}

	t.Run("other errors", func(t *testing.T) {
		assert.Equal(t, exitFailure, exitCode(errors.New("x")))
	})
}

func TestRootCmd(t *testing.T) {
	t.Run("help", func(t *testing.T) {
		root := RootCmd()
		var stdout, stderr bytes.Buffer
		root.SetOut(&stdout)
		root.SetErr(&stderr)

		require.NoError(t, execute(root, []string{"--help"}))

		output := stdout.String() + stderr.String()
		assert.Contains(t, output, "Print the path of the local clone of a GitHub repository, pull request, or issue.")
	})

	t.Run("command path", func(t *testing.T) {
		root := RootCmd()

		assert.Equal(t, "gh local", root.CommandPath())
	})

	t.Run("version", func(t *testing.T) {
		root := RootCmd()
		var stdout bytes.Buffer
		root.SetOut(&stdout)

		require.NoError(t, execute(root, []string{"--version"}))

		assert.Equal(t, "gh local version dev\n", stdout.String())
	})

	t.Run("unknown flag", func(t *testing.T) {
		root := RootCmd()
		var stderr bytes.Buffer
		root.SetOut(&bytes.Buffer{})
		root.SetErr(&stderr)

		err := execute(root, []string{"--no-such-flag"})

		require.Error(t, err)
		assert.Contains(t, stderr.String(), "unknown flag: --no-such-flag")
	})
}
