// Package worktree makes, updates, lists, and removes the detached worktrees of pull requests and issues.
package worktree

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"

	"github.com/tchssk/gh-local/internal/git"
	"github.com/tchssk/gh-local/internal/target"
)

// Result is what Ensure did.
type Result struct {
	Path         string
	Head         string
	PreviousHead string // empty when created
	Created      bool
	Updated      bool
}

// Path returns <root>/OWNER/REPO/<number>/REPO. The last element is the repository name
// so that tools which group folders by name show the worktree with its repository.
func Path(root string, t target.Target) string {
	return filepath.Join(root, t.Owner, t.Repo, strconv.Itoa(t.Number), t.Repo)
}

// source is what a worktree of each kind checks out.
var source = map[target.Kind]struct {
	ref    func(n int) string // fetched from origin
	update bool               // whether an existing worktree moves to the latest ref
}{
	// pull/N/head also has pull requests from forks. Fetching it writes only FETCH_HEAD.
	target.KindPR:    {ref: func(n int) string { return fmt.Sprintf("pull/%d/head", n) }, update: true},
	target.KindIssue: {ref: func(int) string { return "HEAD" }, update: false},
}

// Ensure makes the worktree of t from the clone, or brings an existing one up to date.
// A pull request moves to its head; an issue stays at the commit it was made at.
// An existing worktree with changes is an error unless force is set, which discards them.
func Ensure(clone, root string, t target.Target, force bool) (Result, error) {
	src, ok := source[t.Kind]
	if !ok {
		return Result{}, fmt.Errorf("%s: no worktree for %s", t.URL(), t.Kind)
	}
	path := Path(root, t)
	res := Result{Path: path}

	_, err := os.Lstat(path)
	exists := err == nil
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return res, err
	}
	if exists {
		if err := checkWorktree(clone, path); err != nil {
			return res, err
		}
		if res.Head, err = Head(path); err != nil {
			return res, err
		}
		if !src.update {
			return res, nil
		}
	}

	if _, err := git.Run(clone, "fetch", "--quiet", "origin", src.ref(t.Number)); err != nil {
		return res, err
	}
	sha, err := git.Run(clone, "rev-parse", "--verify", "FETCH_HEAD^{commit}")
	if err != nil {
		return res, err
	}

	if !exists {
		// A worktree whose directory was deleted by hand is still registered; forget it first.
		if _, err := git.Run(clone, "worktree", "prune"); err != nil {
			return res, err
		}
		if _, err := git.Run(clone, "worktree", "add", "--quiet", "--detach", path, sha); err != nil {
			return res, err
		}
		res.Head, res.Created = sha, true
		return res, nil
	}

	if res.Head == sha {
		return res, nil
	}
	dirty, err := Dirty(path)
	if err != nil {
		return res, err
	}
	if dirty && !force {
		return res, fmt.Errorf("%s: has changes; use --force to discard them", path)
	}
	if _, err := git.Run(path, "checkout", "--quiet", "--detach", "--force", sha); err != nil {
		return res, err
	}
	if _, err := git.Run(path, "clean", "-fd", "--quiet"); err != nil {
		return res, err
	}
	res.PreviousHead, res.Head, res.Updated = res.Head, sha, true
	return res, nil
}

// checkWorktree makes sure that path is the top of a worktree of clone,
// so that checkout and clean never run in another repository.
func checkWorktree(clone, path string) error {
	top, err := git.Run(path, "rev-parse", "--show-toplevel")
	if err != nil {
		return fmt.Errorf("%s: exists but is not a worktree: %w", path, err)
	}
	if !samePath(top, path) {
		return fmt.Errorf("%s: exists but is not a worktree; it is inside %s", path, top)
	}
	common, err := commonDir(path)
	if err != nil {
		return err
	}
	cloneCommon, err := commonDir(clone)
	if err != nil {
		return err
	}
	if !samePath(common, cloneCommon) {
		return fmt.Errorf("%s: is a worktree of %s, not of %s", path, filepath.Dir(common), clone)
	}
	return nil
}

// Entry is a worktree found under the root.
type Entry struct {
	Target target.Target // KindNumber, since the path does not tell a pull request from an issue
	Path   string
}

// List returns the worktrees under root, which are the directories shaped OWNER/REPO/<number>/REPO.
// A missing root has none.
func List(root string) []Entry {
	var es []Entry
	for _, owner := range dirs(root) {
		for _, repo := range dirs(filepath.Join(root, owner)) {
			for _, num := range dirs(filepath.Join(root, owner, repo)) {
				n, err := strconv.Atoi(num)
				if err != nil || n <= 0 {
					continue
				}
				t := target.Target{Kind: target.KindNumber, Owner: owner, Repo: repo, Number: n}
				p := Path(root, t)
				if fi, err := os.Stat(p); err == nil && fi.IsDir() {
					es = append(es, Entry{Target: t, Path: p})
				}
			}
		}
	}
	return es
}

// dirs returns the names of the directories in dir. A directory that cannot be read has none.
func dirs(dir string) []string {
	des, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var names []string
	for _, de := range des {
		if de.IsDir() {
			names = append(names, de.Name())
		}
	}
	return names
}

// Remove removes the worktree at path, which is under root, and then the directories
// that it leaves empty up to root. Changes make it fail unless force is set.
func Remove(root, path string, force bool) error {
	clone, err := Clone(path)
	if err != nil {
		return err
	}
	args := []string{"worktree", "remove", path}
	if force {
		args = append(args, "--force")
	}
	if _, err := git.Run(clone, args...); err != nil {
		return err
	}
	for dir := filepath.Dir(path); isUnder(root, dir); dir = filepath.Dir(dir) {
		if os.Remove(dir) != nil {
			break // not empty
		}
	}
	_, err = git.Run(clone, "worktree", "prune")
	return err
}

// isUnder reports whether path is inside root, not root itself.
func isUnder(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && rel != "." && filepath.IsLocal(rel)
}

// Head returns the commit that the worktree has checked out.
func Head(path string) (string, error) {
	return git.Run(path, "rev-parse", "HEAD")
}

// Dirty reports whether the worktree has changes, including untracked files.
func Dirty(path string) (bool, error) {
	out, err := git.Run(path, "status", "--porcelain")
	return out != "", err
}

// Clone returns the main worktree of the repository that path belongs to.
func Clone(path string) (string, error) {
	common, err := commonDir(path)
	if err != nil {
		return "", err
	}
	return filepath.Dir(common), nil
}

func commonDir(path string) (string, error) {
	return git.Run(path, "rev-parse", "--path-format=absolute", "--git-common-dir")
}

// samePath reports whether a and b are the same directory, through symbolic links and case differences.
func samePath(a, b string) bool {
	fa, err1 := os.Stat(a)
	fb, err2 := os.Stat(b)
	return err1 == nil && err2 == nil && os.SameFile(fa, fb)
}
