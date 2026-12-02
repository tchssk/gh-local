package cmd

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tchssk/gh-local/internal/github"
	"github.com/tchssk/gh-local/internal/worktree"
)

func TestRunList(t *testing.T) {
	root, path := makeWorktrees(t)
	head := func(n int) string {
		h, err := worktree.Head(path(n))
		require.NoError(t, err)
		return h
	}
	noAPI := func() (github.ClientOps, error) { panic("no API calls expected") }

	t.Run("text", func(t *testing.T) {
		var out bytes.Buffer

		require.NoError(t, runList(&out, &bytes.Buffer{}, &listOptions{worktreeRoot: &root, newClient: noAPI}))

		lines := []string{}
		for n := 1; n <= 4; n++ {
			lines = append(lines, fmt.Sprintf("https://github.com/o/r/issues/%d", n))
		}
		got := out.String()
		for n, l := range lines {
			assert.Contains(t, got, l+"  "+path(n+1)+"  "+head(n + 1)[:7])
		}
		assert.Contains(t, got, head(3)[:7]+"  changed\n")
		assert.NotContains(t, got, " \n", "no trailing spaces")
	})

	t.Run("json with state", func(t *testing.T) {
		var out, log bytes.Buffer

		require.NoError(t, runList(&out, &log, &listOptions{json: true, state: true, worktreeRoot: &root, newClient: fixtureClient}))

		var items []listItem
		require.NoError(t, json.Unmarshal(out.Bytes(), &items))
		assert.Equal(t, []listItem{
			{URL: "https://github.com/o/r/pull/1", Path: path(1), Head: head(1), Kind: "pr", State: github.StateMerged},
			{URL: "https://github.com/o/r/issues/2", Path: path(2), Head: head(2), Kind: "issue", State: github.StateOpen},
			{URL: "https://github.com/o/r/issues/3", Path: path(3), Head: head(3), Changed: true, Kind: "issue", State: github.StateClosed},
			{URL: "https://github.com/o/r/issues/4", Path: path(4), Head: head(4)},
		}, items)
		assert.Equal(t, "https://github.com/o/r/issues/4 is not found\n", log.String())
	})

	t.Run("json keys without state", func(t *testing.T) {
		var out bytes.Buffer

		require.NoError(t, runList(&out, &bytes.Buffer{}, &listOptions{json: true, worktreeRoot: &root, newClient: noAPI}))

		var items []map[string]any
		require.NoError(t, json.Unmarshal(out.Bytes(), &items))
		require.Len(t, items, 4)
		assert.Equal(t, map[string]any{
			"url": "https://github.com/o/r/issues/1", "path": path(1), "head": head(1), "changed": false,
		}, items[0])
	})

	t.Run("empty", func(t *testing.T) {
		none := filepath.Join(t.TempDir(), "none")
		var out bytes.Buffer

		require.NoError(t, runList(&out, &bytes.Buffer{}, &listOptions{json: true, state: true, worktreeRoot: &none, newClient: noAPI}))

		assert.Equal(t, "[]\n", out.String())
	})
}
