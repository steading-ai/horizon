package server

import (
	"context"
	"errors"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connectproto"

	horizonv1 "github.com/steading-ai/horizon/gen/horizon/v1"
	"github.com/steading-ai/horizon/internal/domain"
)

// codes maps each error reason to the Connect code docs/api.md §6 gives it.
var codes = map[horizonv1.ErrorReason]connect.Code{
	horizonv1.ErrorReason_ERROR_REASON_INVALID_FIELD:           connect.CodeInvalidArgument,
	horizonv1.ErrorReason_ERROR_REASON_INVALID_MASK:            connect.CodeInvalidArgument,
	horizonv1.ErrorReason_ERROR_REASON_INVALID_ALIAS:           connect.CodeInvalidArgument,
	horizonv1.ErrorReason_ERROR_REASON_INVALID_ENDPOINT:        connect.CodeInvalidArgument,
	horizonv1.ErrorReason_ERROR_REASON_INVALID_PAGE_TOKEN:      connect.CodeInvalidArgument,
	horizonv1.ErrorReason_ERROR_REASON_CONFLICTING_MUTATIONS:   connect.CodeInvalidArgument,
	horizonv1.ErrorReason_ERROR_REASON_LOCAL_ID_REUSED:         connect.CodeInvalidArgument,
	horizonv1.ErrorReason_ERROR_REASON_NOT_FOUND:               connect.CodeNotFound,
	horizonv1.ErrorReason_ERROR_REASON_FOREIGN_INSTANCE:        connect.CodeNotFound,
	horizonv1.ErrorReason_ERROR_REASON_DUPLICATE_EXTERNAL_KEY:  connect.CodeAlreadyExists,
	horizonv1.ErrorReason_ERROR_REASON_DUPLICATE_RELATION:      connect.CodeAlreadyExists,
	horizonv1.ErrorReason_ERROR_REASON_DUPLICATE_PLACEMENT:     connect.CodeAlreadyExists,
	horizonv1.ErrorReason_ERROR_REASON_IDEMPOTENCY_KEY_REUSED:  connect.CodeAlreadyExists,
	horizonv1.ErrorReason_ERROR_REASON_REVISION_CONFLICT:       connect.CodeAborted,
	horizonv1.ErrorReason_ERROR_REASON_CYCLE:                   connect.CodeFailedPrecondition,
	horizonv1.ErrorReason_ERROR_REASON_INVALID_TRANSITION:      connect.CodeFailedPrecondition,
	horizonv1.ErrorReason_ERROR_REASON_MISSING_AUTHORITY_BASIS: connect.CodeFailedPrecondition,
	horizonv1.ErrorReason_ERROR_REASON_INVALID_PLACEMENT:       connect.CodeFailedPrecondition,
	horizonv1.ErrorReason_ERROR_REASON_INVALID_ANCHOR:          connect.CodeFailedPrecondition,
	horizonv1.ErrorReason_ERROR_REASON_ARCHIVED:                connect.CodeFailedPrecondition,
	horizonv1.ErrorReason_ERROR_REASON_ALREADY_SUPERSEDED:      connect.CodeFailedPrecondition,
	horizonv1.ErrorReason_ERROR_REASON_INVARIANT_VIOLATED:      connect.CodeFailedPrecondition,
	horizonv1.ErrorReason_ERROR_REASON_CURSOR_EXPIRED:          connect.CodeFailedPrecondition,
	horizonv1.ErrorReason_ERROR_REASON_MISSING_ADOPTION_TARGET: connect.CodeFailedPrecondition,
	horizonv1.ErrorReason_ERROR_REASON_MISSING_REPLACEMENT:     connect.CodeFailedPrecondition,
	horizonv1.ErrorReason_ERROR_REASON_LIMIT_EXCEEDED:          connect.CodeResourceExhausted,
	horizonv1.ErrorReason_ERROR_REASON_UNAUTHENTICATED:         connect.CodeUnauthenticated,
	horizonv1.ErrorReason_ERROR_REASON_PERMISSION_DENIED:       connect.CodePermissionDenied,
	horizonv1.ErrorReason_ERROR_REASON_UNAVAILABLE:             connect.CodeUnavailable,
}

// Code is the Connect code a reason is returned under.
func Code(reason horizonv1.ErrorReason) connect.Code {
	if code, ok := codes[reason]; ok {
		return code
	}
	return connect.CodeInternal
}

// connectError is the Connect error a handler returns for err: a domain
// error under its reason's code with its ErrorDetail attached, a
// cancellation as such, and anything else as internal, without its
// message, which may name internals.
func connectError(err error) error {
	if err == nil {
		return nil
	}
	var cerr *connect.Error
	if errors.As(err, &cerr) {
		return err
	}
	var derr *domain.Error
	switch {
	case errors.As(err, &derr):
		return withDetail(connect.NewError(Code(derr.Reason()), derr.Message), derr.Detail)
	case errors.Is(err, context.Canceled):
		return connect.NewError(connect.CodeCanceled, err.Error())
	case errors.Is(err, context.DeadlineExceeded):
		return connect.NewError(connect.CodeDeadlineExceeded, err.Error())
	}
	return connect.NewError(connect.CodeInternal, "internal error").WithCause(err)
}

// unavailable is the error for a call made while the server is not ready.
func unavailable(cause error) error {
	return withDetail(connect.NewError(connect.CodeUnavailable, "horizon is not ready: "+cause.Error()),
		&horizonv1.ErrorDetail{Reason: horizonv1.ErrorReason_ERROR_REASON_UNAVAILABLE})
}

// withDetail attaches detail to e.
func withDetail(e *connect.Error, detail *horizonv1.ErrorDetail) *connect.Error {
	if d, err := connectproto.NewErrorDetail(detail); err == nil {
		return e.WithDetail(d)
	}
	return e
}
