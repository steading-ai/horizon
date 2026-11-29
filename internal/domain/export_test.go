package domain

import "context"

// SetCommitHook runs hook after each version a commit writes, for specs that
// fail or hold a commit midway, and returns what restores it.
func SetCommitHook(hook func(context.Context) error) func() {
	commitHook = hook
	return func() { commitHook = nil }
}
