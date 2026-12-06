# gh-local

A [GitHub CLI](https://cli.github.com/) extension that prints the path of the local clone of a GitHub URL. It can also make a worktree for a pull request or an issue.

It runs on macOS, Linux and FreeBSD. Windows is not supported.

## Installation

```sh
gh extension install tchssk/gh-local
```

## Usage

```sh
# Go to the clone of a pull request's repository
cd "$(gh local https://github.com/OWNER/REPO/pull/123)"

# Go to a worktree of the pull request
cd "$(gh local worktree add https://github.com/OWNER/REPO/pull/123)"
```

The target is a URL of a repository, a pull request, or an issue, `OWNER/REPO`, `OWNER/REPO#123`, or a git remote URL such as `git@github.com:OWNER/REPO.git`. Other URLs in a repository, such as `/blob/...`, mean the repository. Only github.com is supported.

The path goes to standard output, and everything else to standard error. With `--json`, JSON goes to standard output instead.

### Clones

gh-local looks for the clone at `<root>/OWNER/REPO`, and uses it when its `origin` points to the repository. OWNER and REPO match ignoring case. The root is the current directory; give `--root` to look elsewhere, once for each directory.

```sh
# Look in ~/src, and clone the repository there if it is not found
gh local --root ~/src --clone OWNER/REPO
```

To always look in the same directories, make an alias:

```sh
gh alias set --shell l 'gh local --root ~/src "$@"'
```

### Worktrees

`gh local worktree add` prints the path of a worktree at `<worktree-root>/OWNER/REPO/<number>/REPO`. The worktree root is `~/.local/share/gh/gh-local/worktrees`; give `--worktree-root` to change it. It takes `--root` and `--clone` to find the clone. It asks GitHub whether the number is a pull request or an issue, so a URL with `/issues/` that points to a pull request works too.

- A pull request's worktree moves to the latest head each time. It fetches `pull/<number>/head`, so pull requests from forks work too.
- An issue's worktree is made at the head of the default branch and stays there.
- The worktree has no branch. To commit, run `git switch -c <name>` in it.
- When a worktree that needs to move has changes, it is an error. `--force` discards the changes.

```sh
# List the worktrees, with the state of each pull request or issue
gh local worktree list --state

# Show the worktrees whose pull request or issue is closed or merged
gh local worktree gc --dry-run

# Remove them
gh local worktree gc
```

`gc` keeps a worktree with changes unless `--force` is given. It does not delete branches.

### What gh-local writes

Without `--clone`, `gh local` only reads. `--clone` runs `gh repo clone`.

`gh local worktree add` and `gc` write only these to the clone: `git fetch`, which makes no local refs, and `git worktree add`, `remove`, and `prune`. They never check out or clean anything outside the worktree root.

gh-local does not write to GitHub.

### Exit status

| Status | Meaning |
|---|---|
| 0 | Success |
| 1 | Error, such as a failed git command or a worktree with changes |
| 2 | Wrong usage, such as a target that cannot be parsed |
| 3 | No clone is found, and `--clone` is not given |

### With gh-on

With [gh-on](https://github.com/tchssk/gh-on), a rule can keep a worktree for each pull request that you are asked to review:

```yaml
command: |
  gh local worktree gc
  for url in "$@"; do
    gh local worktree add --root ~/src --clone "$url" || exit 1
  done
```

## Security

A worktree holds code written by the author of the pull request, who may be outside your organization when the pull request comes from a fork. Building it, running its tests, or running an AI agent in it can run that code. Do it only for repositories you trust.
