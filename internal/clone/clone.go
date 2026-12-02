// Package clone finds and makes the local clones of GitHub repositories.
package clone

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/cli/go-gh/v2"
	"github.com/tchssk/gh-local/internal/git"
	"github.com/tchssk/gh-local/internal/target"
)

// ErrNotFound means that no root has a clone of the repository.
var ErrNotFound = errors.New("clone not found")

// Find returns the absolute path of <root>/OWNER/REPO in the first root that has a clone
// whose origin is the repository. OWNER and REPO match directories ignoring case.
func Find(roots []string, t target.Target) (string, error) {
	for _, root := range roots {
		for _, owner := range entries(root, t.Owner) {
			for _, dir := range entries(owner, t.Repo) {
				if isClone(dir, t) {
					return filepath.Abs(dir)
				}
			}
		}
	}
	return "", fmt.Errorf("%s: %w in %s", t.FullName(), ErrNotFound, strings.Join(roots, ", "))
}

// entries returns the directories in dir named name, ignoring case.
// A directory that cannot be read has none.
func entries(dir, name string) []string {
	es, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var paths []string
	for _, e := range es {
		if e.IsDir() && strings.EqualFold(e.Name(), name) {
			paths = append(paths, filepath.Join(dir, e.Name()))
		}
	}
	return paths
}

// isClone reports whether dir is the top of a git repository whose origin is t's repository.
// Checking .git keeps a plain directory inside another repository from matching.
func isClone(dir string, t target.Target) bool {
	if _, err := os.Lstat(filepath.Join(dir, ".git")); err != nil {
		return false
	}
	u, err := git.Run(dir, "remote", "get-url", "origin")
	if err != nil {
		return false
	}
	origin, err := target.Parse(u)
	return err == nil && origin.SameRepo(t)
}

// Clone runs gh repo clone into <root>/OWNER/REPO and returns its absolute path.
// What gh prints goes to log, so that standard output stays for the path.
func Clone(root string, t target.Target, log io.Writer) (string, error) {
	dir, err := filepath.Abs(filepath.Join(root, t.Owner, t.Repo))
	if err != nil {
		return "", err
	}
	if _, err := os.Lstat(dir); !errors.Is(err, fs.ErrNotExist) {
		return "", fmt.Errorf("%s: already exists but is not a clone of %s", dir, t.FullName())
	}
	ghExe, err := gh.Path()
	if err != nil {
		return "", err
	}
	cmd := exec.Command(ghExe, "repo", "clone", t.FullName(), dir)
	cmd.Stdout = log
	cmd.Stderr = log
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("gh repo clone %s: %w", t.FullName(), err)
	}
	return dir, nil
}
