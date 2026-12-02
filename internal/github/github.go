// Package github calls the GitHub REST API.
package github

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/cli/go-gh/v2/pkg/api"
	"github.com/tchssk/gh-local/internal/target"
)

// State is the state of a pull request or an issue.
type State string

const (
	StateOpen   State = "open"
	StateClosed State = "closed"
	StateMerged State = "merged"
)

// Issue is an issue or a pull request.
type Issue struct {
	Kind  target.Kind // KindPR or KindIssue
	State State
}

// Client wraps GitHub API operations.
type Client struct {
	rest *api.RESTClient
}

// NewClient returns a client authenticated as the gh user.
func NewClient() (*Client, error) {
	return newClient(api.ClientOptions{})
}

func newClient(opts api.ClientOptions) (*Client, error) {
	r, err := api.NewRESTClient(opts)
	if err != nil {
		return nil, err
	}
	return &Client{rest: r}, nil
}

// Issue returns the issue or the pull request numbered t.Number.
func (c *Client) Issue(t target.Target) (*Issue, error) {
	var res struct {
		State       string `json:"state"`
		PullRequest *struct {
			MergedAt *string `json:"merged_at"`
		} `json:"pull_request"`
	}
	if err := c.rest.Get(fmt.Sprintf("repos/%s/issues/%d", t.FullName(), t.Number), &res); err != nil {
		return nil, err
	}
	i := &Issue{Kind: target.KindIssue, State: State(res.State)}
	if res.PullRequest != nil {
		i.Kind = target.KindPR
		if res.PullRequest.MergedAt != nil {
			i.State = StateMerged
		}
	}
	return i, nil
}

// IsNotFound reports whether err is a 404, such as for a missing repository or number.
func IsNotFound(err error) bool {
	var he *api.HTTPError
	return errors.As(err, &he) && he.StatusCode == http.StatusNotFound
}
