package cmd

import (
	"errors"
	"time"
)

// Exit codes. Other errors exit with 1.
const (
	exitFailure  = 1
	exitUsage    = 2 // the target or the flags are wrong
	exitNotFound = 3 // no clone, and no --clone
)

// lockRetryDelay is how often a waiting gh local tries the lock again.
const lockRetryDelay = 100 * time.Millisecond

// exitError carries an exit code other than 1.
type exitError struct {
	code int
	err  error
}

func (e *exitError) Error() string { return e.err.Error() }
func (e *exitError) Unwrap() error { return e.err }

// usage marks err as a usage error. It returns nil for nil.
func usage(err error) error {
	if err == nil {
		return nil
	}
	return &exitError{code: exitUsage, err: err}
}

func exitCode(err error) int {
	if ee, ok := errors.AsType[*exitError](err); ok {
		return ee.code
	}
	return exitFailure
}
