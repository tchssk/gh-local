package git

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRun(t *testing.T) {
	t.Run("output", func(t *testing.T) {
		dir := t.TempDir()
		_, err := Run(dir, "init", "--quiet", "--initial-branch=main")
		require.NoError(t, err)

		out, err := Run(dir, "symbolic-ref", "HEAD")

		require.NoError(t, err)
		assert.Equal(t, "refs/heads/main", out)
	})

	t.Run("dir", func(t *testing.T) {
		dir := t.TempDir()
		_, err := Run(dir, "init", "--quiet")
		require.NoError(t, err)

		out, err := Run(dir, "rev-parse", "--show-toplevel")

		require.NoError(t, err)
		want, err := filepath.EvalSymlinks(dir)
		require.NoError(t, err)
		assert.Equal(t, want, out)
	})

	t.Run("error has stderr", func(t *testing.T) {
		_, err := Run(t.TempDir(), "rev-parse", "HEAD")

		assert.ErrorContains(t, err, "git rev-parse HEAD: fatal: not a git repository")
	})

	t.Run("missing dir", func(t *testing.T) {
		_, err := Run(filepath.Join(t.TempDir(), "none"), "status")

		assert.ErrorContains(t, err, "git status: ")
	})

	t.Run("no prompt", func(t *testing.T) {
		out, err := Run(t.TempDir(), "-c", "alias.prompt=!printenv GIT_TERMINAL_PROMPT", "prompt")

		require.NoError(t, err)
		assert.Equal(t, "0", out)
	})
}
