package github

import "github.com/tchssk/gh-local/internal/target"

// ClientOps defines the GitHub API operations gh-local uses.
// The concrete Client type satisfies this interface.
// Tests can substitute a MockClient.
type ClientOps interface {
	Issue(t target.Target) (*Issue, error)
}

// Compile-time check that Client satisfies ClientOps.
var _ ClientOps = (*Client)(nil)
