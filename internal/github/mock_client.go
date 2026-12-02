package github

import "github.com/tchssk/gh-local/internal/target"

// MockClient is a test double for GitHub API operations.
// Each field is an optional function that, when set, handles the corresponding
// ClientOps method call. When nil, a reasonable default is returned.
type MockClient struct {
	IssueFn func(target.Target) (*Issue, error)
}

// Compile-time check that MockClient satisfies ClientOps.
var _ ClientOps = (*MockClient)(nil)

func (m *MockClient) Issue(t target.Target) (*Issue, error) {
	if m.IssueFn != nil {
		return m.IssueFn(t)
	}
	return &Issue{Kind: target.KindIssue, State: StateOpen}, nil
}
