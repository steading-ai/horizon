package domain

import (
	"errors"
	"fmt"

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

// newError is an Error with a reason and a message.
func newError(reason horizonv1.ErrorReason, format string, args ...any) *Error {
	return &Error{Detail: &horizonv1.ErrorDetail{Reason: reason}, Message: fmt.Sprintf(format, args...)}
}

// at sets the field path the error concerns, and returns it.
func (e *Error) at(path string) *Error {
	e.Detail.FieldPath = path
	return e
}

// on sets the resource the error concerns, and returns it.
func (e *Error) on(ref *horizonv1.ResourceRef) *Error {
	e.Detail.Resource = ref
	return e
}

// IsReason reports whether err is a domain error with the given reason.
func IsReason(err error, reason horizonv1.ErrorReason) bool {
	var e *Error
	return errors.As(err, &e) && e.Reason() == reason
}

func invalidField(path, format string, args ...any) *Error {
	return newError(horizonv1.ErrorReason_ERROR_REASON_INVALID_FIELD, format, args...).at(path)
}

func invalidMask(path, format string, args ...any) *Error {
	return newError(horizonv1.ErrorReason_ERROR_REASON_INVALID_MASK, format, args...).at(path)
}

func invalidAlias(path, format string, args ...any) *Error {
	return newError(horizonv1.ErrorReason_ERROR_REASON_INVALID_ALIAS, format, args...).at(path)
}

func notFound(ref *horizonv1.ResourceRef) *Error {
	return newError(horizonv1.ErrorReason_ERROR_REASON_NOT_FOUND, "%s %s does not exist", typeName(ref.GetType()), ref.GetId()).on(ref)
}

func revisionConflict(ref *horizonv1.ResourceRef, expected, current int64) *Error {
	e := newError(horizonv1.ErrorReason_ERROR_REASON_REVISION_CONFLICT,
		"%s %s is at revision %d, not the expected %d: reread it and apply the change deliberately",
		typeName(ref.GetType()), ref.GetId(), current, expected).on(ref)
	e.Detail.ExpectedRevision = &expected
	e.Detail.CurrentRevision = &current
	return e
}

func limitExceeded(name string, bound int64, format string, args ...any) *Error {
	e := newError(horizonv1.ErrorReason_ERROR_REASON_LIMIT_EXCEEDED, format, args...)
	e.Detail.LimitName = name
	e.Detail.Limit = &bound
	return e
}

// atMutation records which mutation of a ChangeSet an error came from. The
// error's field path stays relative to that mutation.
func atMutation(err error, index int, name string) error {
	var e *Error
	if !errors.As(err, &e) || e.Detail.MutationIndex != nil {
		return err
	}
	i := int32(index)
	e.Detail.MutationIndex = &i
	if e.Message != "" {
		e.Message = fmt.Sprintf("mutation %d (%s): %s", index, name, e.Message)
	}
	return e
}
