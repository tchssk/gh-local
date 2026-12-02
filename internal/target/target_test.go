package target

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParse(t *testing.T) {
	repo := Target{Kind: KindRepo, Owner: "o", Repo: "r"}
	pr := Target{Kind: KindPR, Owner: "o", Repo: "r", Number: 123}
	issue := Target{Kind: KindIssue, Owner: "o", Repo: "r", Number: 123}

	for _, tc := range []struct {
		in   string
		want Target
	}{
		{"https://github.com/o/r", repo},
		{"https://github.com/o/r/", repo},
		{"https://github.com/o/r.git", repo},
		{"http://github.com/o/r", repo},
		{"https://GitHub.com/o/r", repo},
		{"https://github.com/o/r/pull/123", pr},
		{"https://github.com/o/r/pull/123/files", pr},
		{"https://github.com/o/r/pull/123/files?diff=split#r1", pr},
		{"https://github.com/o/r/issues/123", issue},
		{"https://github.com/o/r/issues/123#issuecomment-1", issue},
		{"https://github.com/o/r/pulls", repo},
		{"https://github.com/o/r/issues", repo},
		{"https://github.com/o/r/blob/main/a.go#L10", repo},
		{"https://github.com/o/r/tree/main", repo},
		{"https://github.com/o/r/commit/9704d2f", repo},
		{"https://github.com/o/r/actions/runs/1", repo},
		{"git@github.com:o/r.git", repo},
		{"git@github.com:o/r", repo},
		{"github.com:o/r.git", repo},
		{"ssh://git@github.com/o/r.git", repo},
		{"git://github.com/o/r.git", repo},
		{"o/r", repo},
		{"o/r#123", Target{Kind: KindNumber, Owner: "o", Repo: "r", Number: 123}},
		{" o/r\n", repo},
		{"O-1/R_2.x", Target{Kind: KindRepo, Owner: "O-1", Repo: "R_2.x"}},
	} {
		t.Run(tc.in, func(t *testing.T) {
			got, err := Parse(tc.in)

			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestParseError(t *testing.T) {
	for _, in := range []string{
		"",
		"o",
		"https://github.com/o",
		"https://gitlab.com/o/r",
		"https://github.example.com/o/r",
		"ftp://github.com/o/r",
		"git@gitlab.com:o/r.git",
		"git@github.com:o/r/pull/1",
		"https://github.com/o/r/pull/x",
		"https://github.com/o/r/pull/0",
		"https://github.com/o/r/issues/-1",
		"o/r#",
		"o/r#x",
		"o/r#+1",
		"o/r/x",
		"-o/r",
		"o-/r",
		"o_o/r",
		"o/..",
		"o/.",
		"../r",
		"o/r r",
	} {
		t.Run(in, func(t *testing.T) {
			_, err := Parse(in)

			assert.Error(t, err)
		})
	}
}

func TestTarget(t *testing.T) {
	t.Run("full name", func(t *testing.T) {
		assert.Equal(t, "o/r", Target{Owner: "o", Repo: "r"}.FullName())
	})

	t.Run("url", func(t *testing.T) {
		for _, tc := range []struct {
			in   Target
			want string
		}{
			{Target{Kind: KindRepo, Owner: "o", Repo: "r"}, "https://github.com/o/r"},
			{Target{Kind: KindPR, Owner: "o", Repo: "r", Number: 1}, "https://github.com/o/r/pull/1"},
			{Target{Kind: KindIssue, Owner: "o", Repo: "r", Number: 1}, "https://github.com/o/r/issues/1"},
			{Target{Kind: KindNumber, Owner: "o", Repo: "r", Number: 1}, "https://github.com/o/r/issues/1"},
		} {
			assert.Equal(t, tc.want, tc.in.URL())
		}
	})

	t.Run("same repo", func(t *testing.T) {
		a := Target{Owner: "Owner", Repo: "Repo"}

		assert.True(t, a.SameRepo(Target{Owner: "owner", Repo: "repo", Kind: KindPR, Number: 1}))
		assert.False(t, a.SameRepo(Target{Owner: "owner", Repo: "other"}))
		assert.False(t, a.SameRepo(Target{Owner: "other", Repo: "repo"}))
	})
}
