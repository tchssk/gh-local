package worktree

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tchssk/gh-local/internal/git"
	"github.com/tchssk/gh-local/internal/target"
)

// fixture is an origin on disk, a clone of it, and an empty worktree root.
// seed is where commits are made and pushed to origin.
type fixture struct {
	seed, clone, root string
}

func run(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := git.Run(dir, args...)
	require.NoError(t, err)
	return out
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_AUTHOR_NAME", "a")
	t.Setenv("GIT_AUTHOR_EMAIL", "a@example.com")
	t.Setenv("GIT_COMMITTER_NAME", "a")
	t.Setenv("GIT_COMMITTER_EMAIL", "a@example.com")
	dir := t.TempDir()
	f := &fixture{
		seed:  filepath.Join(dir, "seed"),
		clone: filepath.Join(dir, "clone"),
		root:  filepath.Join(dir, "worktrees"),
	}
	origin := filepath.Join(dir, "origin.git")
	run(t, dir, "init", "--quiet", "--bare", "--initial-branch=main", origin)
	run(t, dir, "init", "--quiet", "--initial-branch=main", f.seed)
	run(t, f.seed, "remote", "add", "origin", origin)
	f.commit(t, "main")
	run(t, dir, "clone", "--quiet", origin, f.clone)
	return f
}

// commit makes a commit with a.txt on top of what seed has and pushes it to ref on origin.
func (f *fixture) commit(t *testing.T, ref string) string {
	t.Helper()
	require.NoError(t, os.WriteFile(filepath.Join(f.seed, "a.txt"), []byte("x"), 0o644))
	run(t, f.seed, "add", "a.txt")
	run(t, f.seed, "commit", "--quiet", "--allow-empty", "-m", ref)
	run(t, f.seed, "push", "--quiet", "--force", "origin", "HEAD:"+refName(ref))
	return run(t, f.seed, "rev-parse", "HEAD")
}

func refName(ref string) string {
	if ref == "main" {
		return "refs/heads/main"
	}
	return "refs/" + ref
}

func pr(n int) target.Target {
	return target.Target{Kind: target.KindPR, Owner: "o", Repo: "r", Number: n}
}

func issue(n int) target.Target {
	return target.Target{Kind: target.KindIssue, Owner: "o", Repo: "r", Number: n}
}

func TestPath(t *testing.T) {
	assert.Equal(t, filepath.Join("/w", "o", "r", "12", "r"), Path("/w", pr(12)))
}

func TestEnsurePullRequest(t *testing.T) {
	t.Run("create, keep, and update", func(t *testing.T) {
		f := newFixture(t)
		head1 := f.commit(t, "pull/1/head")
		refs := run(t, f.clone, "for-each-ref")

		res, err := Ensure(f.clone, f.root, pr(1), false)

		require.NoError(t, err)
		assert.Equal(t, Result{Path: Path(f.root, pr(1)), Head: head1, Created: true}, res)
		assert.Equal(t, head1, run(t, res.Path, "rev-parse", "HEAD"))
		_, err = git.Run(res.Path, "symbolic-ref", "HEAD")
		assert.Error(t, err, "detached")
		assert.Equal(t, refs, run(t, f.clone, "for-each-ref"), "no local refs")

		res, err = Ensure(f.clone, f.root, pr(1), false)

		require.NoError(t, err)
		assert.Equal(t, Result{Path: Path(f.root, pr(1)), Head: head1}, res)

		head2 := f.commit(t, "pull/1/head")
		require.NoError(t, os.WriteFile(filepath.Join(res.Path, "untracked.txt"), nil, 0o644))

		res, err = Ensure(f.clone, f.root, pr(1), true)

		require.NoError(t, err)
		assert.Equal(t, Result{Path: Path(f.root, pr(1)), Head: head2, PreviousHead: head1, Updated: true}, res)
		assert.NoFileExists(t, filepath.Join(res.Path, "untracked.txt"))
	})

	t.Run("changes", func(t *testing.T) {
		f := newFixture(t)
		head1 := f.commit(t, "pull/1/head")
		res, err := Ensure(f.clone, f.root, pr(1), false)
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(filepath.Join(res.Path, "a.txt"), []byte("mine"), 0o644))

		_, err = Ensure(f.clone, f.root, pr(1), false)
		require.NoError(t, err, "up to date, so the changes stay")

		f.commit(t, "pull/1/head")
		_, err = Ensure(f.clone, f.root, pr(1), false)

		require.ErrorContains(t, err, "has changes")
		assert.Equal(t, head1, run(t, res.Path, "rev-parse", "HEAD"))
		b, err := os.ReadFile(filepath.Join(res.Path, "a.txt"))
		require.NoError(t, err)
		assert.Equal(t, "mine", string(b))

		res, err = Ensure(f.clone, f.root, pr(1), true)

		require.NoError(t, err)
		assert.True(t, res.Updated)
		dirty, err := Dirty(res.Path)
		require.NoError(t, err)
		assert.False(t, dirty)
	})

	t.Run("deleted by hand", func(t *testing.T) {
		f := newFixture(t)
		head := f.commit(t, "pull/1/head")
		res, err := Ensure(f.clone, f.root, pr(1), false)
		require.NoError(t, err)
		require.NoError(t, os.RemoveAll(res.Path))

		res, err = Ensure(f.clone, f.root, pr(1), false)

		require.NoError(t, err)
		assert.True(t, res.Created)
		assert.Equal(t, head, res.Head)
	})

	t.Run("no such pull request", func(t *testing.T) {
		f := newFixture(t)

		_, err := Ensure(f.clone, f.root, pr(9), false)

		assert.ErrorContains(t, err, "git fetch")
		assert.NoDirExists(t, Path(f.root, pr(9)))
	})
}

func TestEnsureIssue(t *testing.T) {
	f := newFixture(t)
	main1 := run(t, f.seed, "rev-parse", "HEAD")

	res, err := Ensure(f.clone, f.root, issue(2), false)

	require.NoError(t, err)
	assert.Equal(t, Result{Path: Path(f.root, issue(2)), Head: main1, Created: true}, res)

	f.commit(t, "main")
	res, err = Ensure(f.clone, f.root, issue(2), false)

	require.NoError(t, err)
	assert.Equal(t, Result{Path: Path(f.root, issue(2)), Head: main1}, res, "stays where it was made")
}

func TestEnsureRefuses(t *testing.T) {
	t.Run("repository", func(t *testing.T) {
		f := newFixture(t)

		_, err := Ensure(f.clone, f.root, target.Target{Kind: target.KindRepo, Owner: "o", Repo: "r"}, false)

		assert.ErrorContains(t, err, "no worktree for repo")
	})

	t.Run("plain directory", func(t *testing.T) {
		f := newFixture(t)
		f.commit(t, "pull/1/head")
		require.NoError(t, os.MkdirAll(Path(f.root, pr(1)), 0o755))

		_, err := Ensure(f.clone, f.root, pr(1), true)

		assert.ErrorContains(t, err, "not a worktree")
	})

	t.Run("directory inside another repository", func(t *testing.T) {
		f := newFixture(t)
		f.commit(t, "pull/1/head")
		run(t, f.seed, "init", "--quiet", f.root)
		require.NoError(t, os.MkdirAll(Path(f.root, pr(1)), 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(Path(f.root, pr(1)), "keep.txt"), nil, 0o644))

		_, err := Ensure(f.clone, f.root, pr(1), true)

		assert.ErrorContains(t, err, "is inside")
		assert.FileExists(t, filepath.Join(Path(f.root, pr(1)), "keep.txt"), "not cleaned")
	})

	t.Run("worktree of another clone", func(t *testing.T) {
		f := newFixture(t)
		f.commit(t, "pull/1/head")
		other := filepath.Join(t.TempDir(), "other")
		run(t, f.seed, "clone", "--quiet", f.seed, other)
		run(t, other, "worktree", "add", "--quiet", "--detach", Path(f.root, pr(1)))

		_, err := Ensure(f.clone, f.root, pr(1), true)

		assert.ErrorContains(t, err, "is a worktree of")
	})
}

func TestListAndRemove(t *testing.T) {
	f := newFixture(t)
	f.commit(t, "pull/1/head")
	_, err := Ensure(f.clone, f.root, pr(1), false)
	require.NoError(t, err)
	_, err = Ensure(f.clone, f.root, issue(2), false)
	require.NoError(t, err)
	// Not worktrees of gh-local.
	require.NoError(t, os.MkdirAll(filepath.Join(f.root, "o", "r", "x", "r"), 0o755))
	require.NoError(t, os.MkdirAll(filepath.Join(f.root, "o", "r", "3", "other"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(f.root, "o", "file"), nil, 0o644))

	t.Run("list", func(t *testing.T) {
		es := List(f.root)

		assert.Equal(t, []Entry{
			{Target: target.Target{Kind: target.KindNumber, Owner: "o", Repo: "r", Number: 1}, Path: Path(f.root, pr(1))},
			{Target: target.Target{Kind: target.KindNumber, Owner: "o", Repo: "r", Number: 2}, Path: Path(f.root, issue(2))},
		}, es)
		assert.Empty(t, List(filepath.Join(f.root, "none")))
	})

	t.Run("clone", func(t *testing.T) {
		got, err := Clone(Path(f.root, pr(1)))

		require.NoError(t, err)
		assert.True(t, samePath(f.clone, got))
	})

	t.Run("remove with changes", func(t *testing.T) {
		p := Path(f.root, pr(1))
		require.NoError(t, os.WriteFile(filepath.Join(p, "a.txt"), []byte("mine"), 0o644))

		err := Remove(f.root, p, false)

		require.Error(t, err)
		assert.DirExists(t, p)

		require.NoError(t, Remove(f.root, p, true))

		assert.NoDirExists(t, filepath.Dir(p), "number directory")
		assert.DirExists(t, filepath.Join(f.root, "o", "r"), "has other worktrees")
		assert.NotContains(t, run(t, f.clone, "worktree", "list"), p)
	})

	t.Run("remove the last one", func(t *testing.T) {
		require.NoError(t, os.RemoveAll(filepath.Join(f.root, "o", "r", "x")))
		require.NoError(t, os.RemoveAll(filepath.Join(f.root, "o", "r", "3")))
		require.NoError(t, os.Remove(filepath.Join(f.root, "o", "file")))

		require.NoError(t, Remove(f.root, Path(f.root, issue(2)), false))

		assert.NoDirExists(t, filepath.Join(f.root, "o"))
		assert.DirExists(t, f.root, "root stays")
		assert.Empty(t, List(f.root))
	})
}
