package cmd

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/cli/go-gh/v2/pkg/api"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tchssk/gh-local/internal/github"
	"github.com/tchssk/gh-local/internal/target"
	"github.com/tchssk/gh-local/internal/worktree"
)

// gcFixture makes worktrees of o/r: #1 merged, #2 open, #3 closed with changes, and #4 deleted on GitHub.
func gcFixture(t *testing.T) (*gcOptions, func(int) string) {
	t.Helper()
	cl, _ := newClone(t)
	root := filepath.Join(t.TempDir(), "worktrees")
	kinds := map[int]target.Kind{1: target.KindPR, 2: target.KindIssue, 3: target.KindIssue, 4: target.KindIssue}
	path := func(n int) string {
		return worktree.Path(root, target.Target{Owner: "o", Repo: "r", Number: n})
	}
	for n := 1; n <= 4; n++ {
		_, err := worktree.Ensure(cl, root, target.Target{Kind: kinds[n], Owner: "o", Repo: "r", Number: n}, false)
		require.NoError(t, err)
	}
	require.NoError(t, os.WriteFile(filepath.Join(path(3), "mine.txt"), nil, 0o644))

	states := map[int]github.State{1: github.StateMerged, 2: github.StateOpen, 3: github.StateClosed}
	opts := &gcOptions{
		worktreeRoot: &root,
		lockPath:     filepath.Join(t.TempDir(), "lock"),
		newClient: func() (github.ClientOps, error) {
			return &github.MockClient{IssueFn: func(tg target.Target) (*github.Issue, error) {
				s, ok := states[tg.Number]
				if !ok {
					return nil, &api.HTTPError{StatusCode: 404}
				}
				return &github.Issue{Kind: kinds[tg.Number], State: s}, nil
			}}, nil
		},
	}
	return opts, path
}

func TestRunGC(t *testing.T) {
	t.Run("remove closed", func(t *testing.T) {
		opts, path := gcFixture(t)
		var out, log bytes.Buffer

		require.NoError(t, runGC(context.Background(), &out, &log, opts))

		assert.Equal(t, path(1)+"\n", out.String())
		assert.NoDirExists(t, path(1))
		assert.DirExists(t, path(2), "open")
		assert.DirExists(t, path(3), "has changes")
		assert.DirExists(t, path(4), "not found")
		assert.Contains(t, log.String(), "skipped "+path(3)+": has changes")
		assert.Contains(t, log.String(), "skipped "+path(4)+": https://github.com/o/r/issues/4 is not found")
		assert.FileExists(t, opts.lockPath)
	})

	t.Run("force", func(t *testing.T) {
		opts, path := gcFixture(t)
		opts.force = true
		var out bytes.Buffer

		require.NoError(t, runGC(context.Background(), &out, &bytes.Buffer{}, opts))

		assert.Equal(t, path(1)+"\n"+path(3)+"\n", out.String())
		assert.NoDirExists(t, path(3))
		assert.DirExists(t, path(4), "not found is kept even with --force")
	})

	t.Run("dry run", func(t *testing.T) {
		opts, path := gcFixture(t)
		opts.dryRun = true
		var out bytes.Buffer

		require.NoError(t, runGC(context.Background(), &out, &bytes.Buffer{}, opts))

		assert.Equal(t, path(1)+"\n", out.String())
		assert.DirExists(t, path(1))
		assert.NoFileExists(t, opts.lockPath)
	})

	t.Run("no worktrees", func(t *testing.T) {
		root := filepath.Join(t.TempDir(), "none")
		opts := &gcOptions{
			worktreeRoot: &root,
			lockPath:     filepath.Join(t.TempDir(), "lock"),
			newClient:    func() (github.ClientOps, error) { panic("no API calls expected") },
		}
		var out bytes.Buffer

		require.NoError(t, runGC(context.Background(), &out, &bytes.Buffer{}, opts))

		assert.Empty(t, out.String())
	})

	t.Run("api error", func(t *testing.T) {
		opts, path := gcFixture(t)
		opts.newClient = func() (github.ClientOps, error) {
			return &github.MockClient{IssueFn: func(tg target.Target) (*github.Issue, error) {
				if tg.Number == 2 {
					return nil, &api.HTTPError{StatusCode: 500, Message: "boom"}
				}
				return &github.Issue{Kind: target.KindIssue, State: github.StateClosed}, nil
			}}, nil
		}
		var out bytes.Buffer

		err := runGC(context.Background(), &out, &bytes.Buffer{}, opts)

		assert.ErrorContains(t, err, "https://github.com/o/r/issues/2")
		assert.Contains(t, out.String(), path(1), "the others go on")
		assert.DirExists(t, path(2))
	})
}

func TestGCCmd(t *testing.T) {
	root := RootCmd()
	root.SetOut(&bytes.Buffer{})
	root.SetErr(&bytes.Buffer{})

	err := execute(root, []string{"gc", "extra"})

	assert.Equal(t, exitUsage, exitCode(err))
}
