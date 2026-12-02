package github

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/cli/go-gh/v2/pkg/api"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tchssk/gh-local/internal/target"
)

type response struct {
	status int
	body   string
}

// fakeTransport answers each path with a response, and 404 for the rest.
type fakeTransport map[string]response

func (f fakeTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	res, ok := f[r.URL.Path]
	if !ok {
		res.status, res.body = http.StatusNotFound, `{"message":"Not Found"}`
	}
	return &http.Response{
		StatusCode: res.status,
		Header:     http.Header{"Content-Type": {"application/json"}},
		Body:       io.NopCloser(strings.NewReader(res.body)),
		Request:    r,
	}, nil
}

func ok(body string) response { return response{http.StatusOK, body} }

func client(t *testing.T, f fakeTransport) *Client {
	t.Helper()
	c, err := newClient(api.ClientOptions{Host: "github.com", AuthToken: "x", Transport: f})
	require.NoError(t, err)
	return c
}

func number(n int) target.Target {
	return target.Target{Kind: target.KindNumber, Owner: "o", Repo: "r", Number: n}
}

func TestIssue(t *testing.T) {
	// The bodies are trimmed from api.github.com responses.
	c := client(t, fakeTransport{
		"/repos/o/r/issues/1": ok(`{"state":"closed","pull_request":{"merged_at":"2019-10-04T16:01:04Z"}}`),
		"/repos/o/r/issues/2": ok(`{"state":"closed","pull_request":{"merged_at":null}}`),
		"/repos/o/r/issues/3": ok(`{"state":"open","pull_request":{"merged_at":null}}`),
		"/repos/o/r/issues/4": ok(`{"state":"closed"}`),
		"/repos/o/r/issues/5": ok(`{"state":"open","pull_request":null}`),
	})

	for n, want := range map[int]Issue{
		1: {Kind: target.KindPR, State: StateMerged},
		2: {Kind: target.KindPR, State: StateClosed},
		3: {Kind: target.KindPR, State: StateOpen},
		4: {Kind: target.KindIssue, State: StateClosed},
		5: {Kind: target.KindIssue, State: StateOpen},
	} {
		got, err := c.Issue(number(n))

		require.NoError(t, err)
		assert.Equal(t, &want, got, "#%d", n)
	}

	t.Run("not found", func(t *testing.T) {
		_, err := c.Issue(number(99))

		assert.True(t, IsNotFound(err))
	})
}

func TestIsNotFound(t *testing.T) {
	c := client(t, fakeTransport{"/repos/o/r/issues/1": {status: http.StatusForbidden, body: `{"message":"Forbidden"}`}})

	_, err := c.Issue(number(1))

	require.Error(t, err)
	assert.False(t, IsNotFound(err))
	assert.False(t, IsNotFound(nil))
}
