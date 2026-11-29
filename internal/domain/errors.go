package domain

import (
	horizonv1 "github.com/steading-ai/horizon/gen/horizon/v1"
)

// Error is a domain failure a caller can act on: a reason from the
// contract's closed set and the detail that goes with it
// (docs/adrs/004-wire-formats-and-error-details.md). Every transport maps
// it to the same Connect code and attaches the same detail.
type Error struct {
	// Detail is the structured detail; its Reason is always set.
	Detail *horizonv1.ErrorDetail
	// Message says the same in prose, for a person.
	Message string
}

func (e *Error) Error() string { return e.Message }

// Reason is the error's machine-readable reason.
func (e *Error) Reason() horizonv1.ErrorReason { return e.Detail.GetReason() }
