// Package target parses the GitHub URLs and short forms that gh-local accepts.
package target

import (
	"errors"
	"fmt"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"
)

// Kind is what a target points at.
type Kind string

const (
	KindRepo  Kind = "repo"
	KindPR    Kind = "pr"
	KindIssue Kind = "issue"
	// KindNumber is OWNER/REPO#N, which can be a pull request or an issue.
	KindNumber Kind = "number"
)

const host = "github.com"

// Target is a repository, or a pull request or an issue in it.
type Target struct {
	Kind   Kind
	Owner  string
	Repo   string
	Number int // zero for KindRepo
}

// FullName returns OWNER/REPO.
func (t Target) FullName() string { return path.Join(t.Owner, t.Repo) }

// URL returns the web URL. KindNumber uses /issues/N, which GitHub redirects for pull requests.
func (t Target) URL() string {
	p := path.Join(host, t.Owner, t.Repo)
	switch t.Kind {
	case KindPR:
		p = path.Join(p, "pull", strconv.Itoa(t.Number))
	case KindIssue, KindNumber:
		p = path.Join(p, "issues", strconv.Itoa(t.Number))
	}
	return "https://" + p
}

// SameRepo reports whether u is in the same repository, ignoring case.
func (t Target) SameRepo(u Target) bool {
	return strings.EqualFold(t.Owner, u.Owner) && strings.EqualFold(t.Repo, u.Repo)
}

var (
	ownerRe = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9-]*[A-Za-z0-9])?$`)
	repoRe  = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
	// scpRe matches the scp-like form that git uses for ssh, e.g. git@github.com:OWNER/REPO.git.
	scpRe = regexp.MustCompile(`^(?:[^@/]+@)?([^:/]+):(.+)$`)
)

// Parse parses a web URL, a git remote URL, OWNER/REPO, or OWNER/REPO#N.
func Parse(s string) (Target, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return Target{}, errors.New("empty target")
	}
	if strings.Contains(s, "://") {
		return parseURL(s)
	}
	if m := scpRe.FindStringSubmatch(s); m != nil {
		return parsePath(s, m[1], m[2], false)
	}
	return parseShort(s)
}

func parseURL(s string) (Target, error) {
	u, err := url.Parse(s)
	if err != nil {
		return Target{}, err
	}
	switch u.Scheme {
	case "https", "http":
		return parsePath(s, u.Hostname(), u.Path, true)
	case "ssh", "git":
		return parsePath(s, u.Hostname(), u.Path, false)
	}
	return Target{}, fmt.Errorf("%s: unsupported scheme %q", s, u.Scheme)
}

// parsePath parses /OWNER/REPO[/...]. Only web URLs carry /pull/N or /issues/N.
func parsePath(s, h, p string, web bool) (Target, error) {
	if !strings.EqualFold(h, host) {
		return Target{}, fmt.Errorf("%s: host must be %s", s, host)
	}
	parts := strings.Split(strings.Trim(p, "/"), "/")
	if len(parts) < 2 {
		return Target{}, fmt.Errorf("%s: OWNER/REPO is missing", s)
	}
	t := Target{Kind: KindRepo, Owner: parts[0], Repo: strings.TrimSuffix(parts[1], ".git")}
	rest := parts[2:]
	if !web && len(rest) > 0 {
		return Target{}, fmt.Errorf("%s: not a repository", s)
	}
	if len(rest) >= 2 {
		var k Kind
		switch rest[0] {
		case "pull":
			k = KindPR
		case "issues":
			k = KindIssue
		}
		if k != "" {
			n, err := parseNumber(rest[1])
			if err != nil {
				return Target{}, fmt.Errorf("%s: %w", s, err)
			}
			t.Kind, t.Number = k, n
		}
	}
	return t.validate(s)
}

func parseShort(s string) (Target, error) {
	name, num, hasNum := strings.Cut(s, "#")
	owner, repo, ok := strings.Cut(name, "/")
	if !ok {
		return Target{}, fmt.Errorf("%s: must be a URL, OWNER/REPO, or OWNER/REPO#N", s)
	}
	t := Target{Kind: KindRepo, Owner: owner, Repo: repo}
	if hasNum {
		n, err := parseNumber(num)
		if err != nil {
			return Target{}, fmt.Errorf("%s: %w", s, err)
		}
		t.Kind, t.Number = KindNumber, n
	}
	return t.validate(s)
}

func parseNumber(s string) (int, error) {
	n, err := strconv.Atoi(s)
	if err != nil || n <= 0 || strings.HasPrefix(s, "+") {
		return 0, fmt.Errorf("invalid number %q", s)
	}
	return n, nil
}

// validate rejects names that GitHub does not allow. Owner and Repo become path elements,
// so this also keeps them from escaping the directories they are joined to.
func (t Target) validate(s string) (Target, error) {
	if !ownerRe.MatchString(t.Owner) {
		return Target{}, fmt.Errorf("%s: invalid owner %q", s, t.Owner)
	}
	if !repoRe.MatchString(t.Repo) || t.Repo == "." || t.Repo == ".." {
		return Target{}, fmt.Errorf("%s: invalid repository %q", s, t.Repo)
	}
	return t, nil
}
