package clone

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tchssk/gh-local/internal/git"
	"github.com/tchssk/gh-local/internal/target"
)

func repo(owner, name string) target.Target {
	return target.Target{Kind: target.KindRepo, Owner: owner, Repo: name}
}

// makeClone makes a git repository at dir with origin, or with no remote when origin is empty.
func makeClone(t *testing.T, dir, origin string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(dir, 0o755))
	_, err := git.Run(dir, "init", "--quiet")
	require.NoError(t, err)
	if origin != "" {
		_, err = git.Run(dir, "remote", "add", "origin", origin)
		require.NoError(t, err)
	}
}

func TestFind(t *testing.T) {
	t.Run("ssh and https origins", func(t *testing.T) {
		root := t.TempDir()
		makeClone(t, filepath.Join(root, "o", "a"), "git@github.com:o/a.git")
		makeClone(t, filepath.Join(root, "o", "b"), "https://github.com/o/b")

		a, err := Find([]string{root}, repo("o", "a"))
		require.NoError(t, err)
		b, err := Find([]string{root}, repo("o", "b"))
		require.NoError(t, err)

		assert.Equal(t, filepath.Join(root, "o", "a"), a)
		assert.Equal(t, filepath.Join(root, "o", "b"), b)
	})

	t.Run("ignores case", func(t *testing.T) {
		root := t.TempDir()
		makeClone(t, filepath.Join(root, "Owner", "Repo"), "git@github.com:OWNER/REPO.git")

		got, err := Find([]string{root}, repo("owner", "repo"))

		require.NoError(t, err)
		assert.Equal(t, filepath.Join(root, "Owner", "Repo"), got)
	})

	t.Run("first root wins", func(t *testing.T) {
		r1, r2 := t.TempDir(), t.TempDir()
		makeClone(t, filepath.Join(r1, "o", "r"), "git@github.com:o/r.git")
		makeClone(t, filepath.Join(r2, "o", "r"), "git@github.com:o/r.git")

		got, err := Find([]string{r1, r2}, repo("o", "r"))

		require.NoError(t, err)
		assert.Equal(t, filepath.Join(r1, "o", "r"), got)
	})

	t.Run("skips what is not the clone", func(t *testing.T) {
		missing := filepath.Join(t.TempDir(), "none")
		plain := t.TempDir()
		require.NoError(t, os.MkdirAll(filepath.Join(plain, "o", "r"), 0o755))
		fork := t.TempDir()
		makeClone(t, filepath.Join(fork, "o", "r"), "git@github.com:someone/r.git")
		noRemote := t.TempDir()
		makeClone(t, filepath.Join(noRemote, "o", "r"), "")
		other := t.TempDir()
		makeClone(t, filepath.Join(other, "o", "r"), "git@gitlab.com:o/r.git")
		// A plain directory inside a clone of the same repository.
		nested := t.TempDir()
		makeClone(t, nested, "git@github.com:o/r.git")
		require.NoError(t, os.MkdirAll(filepath.Join(nested, "o", "r"), 0o755))
		good := t.TempDir()
		makeClone(t, filepath.Join(good, "o", "r"), "git@github.com:o/r.git")

		got, err := Find([]string{missing, plain, fork, noRemote, other, nested, good}, repo("o", "r"))

		require.NoError(t, err)
		assert.Equal(t, filepath.Join(good, "o", "r"), got)
	})

	t.Run("not found", func(t *testing.T) {
		root := t.TempDir()

		_, err := Find([]string{root}, repo("o", "r"))

		assert.ErrorIs(t, err, ErrNotFound)
		assert.ErrorContains(t, err, root)
	})

	t.Run("relative root", func(t *testing.T) {
		root := t.TempDir()
		makeClone(t, filepath.Join(root, "o", "r"), "git@github.com:o/r.git")
		t.Chdir(root)

		got, err := Find([]string{"."}, repo("o", "r"))

		require.NoError(t, err)
		assert.True(t, filepath.IsAbs(got))
		assert.Equal(t, "r", filepath.Base(got))
	})
}

// fakeGH writes a gh that records its arguments and makes the clone directory.
func fakeGH(t *testing.T, script string) string {
	t.Helper()
	dir := t.TempDir()
	args := filepath.Join(dir, "args")
	gh := filepath.Join(dir, "gh")
	require.NoError(t, os.WriteFile(gh, []byte("#!/bin/sh\necho \"$@\" > "+args+"\n"+script), 0o755))
	t.Setenv("GH_PATH", gh)
	return args
}

func TestClone(t *testing.T) {
	t.Run("clone", func(t *testing.T) {
		args := fakeGH(t, `mkdir -p "$4"; echo "Cloning into '$4'..."`)
		root := t.TempDir()
		var log bytes.Buffer

		got, err := Clone(root, repo("o", "r"), &log)

		require.NoError(t, err)
		want := filepath.Join(root, "o", "r")
		assert.Equal(t, want, got)
		assert.DirExists(t, want)
		b, err := os.ReadFile(args)
		require.NoError(t, err)
		assert.Equal(t, "repo clone o/r "+want+"\n", string(b))
		assert.Contains(t, log.String(), "Cloning into")
	})

	t.Run("gh fails", func(t *testing.T) {
		fakeGH(t, `echo "repository not found" >&2; exit 1`)
		var log bytes.Buffer

		_, err := Clone(t.TempDir(), repo("o", "r"), &log)

		var ee *exec.ExitError
		assert.True(t, errors.As(err, &ee))
		assert.Contains(t, log.String(), "repository not found")
	})

	t.Run("directory exists", func(t *testing.T) {
		args := fakeGH(t, "")
		root := t.TempDir()
		require.NoError(t, os.MkdirAll(filepath.Join(root, "o", "r"), 0o755))

		_, err := Clone(root, repo("o", "r"), &bytes.Buffer{})

		assert.ErrorContains(t, err, "already exists")
		assert.NoFileExists(t, args)
	})
}
