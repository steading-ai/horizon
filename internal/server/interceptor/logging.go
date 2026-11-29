package interceptor

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"connectrpc.com/connect/v2"
)

// Record is what the log line of one call says, filled in by the
// interceptors and the handler beneath the logging one: who called,
// through which client, and the ChangeSet a mutation wrote.
type Record struct {
	Principal string
	Client    string
	ChangeSet string
}

type recordKey struct{}

// RecordFromContext is the call's log record, when the logging interceptor
// is in front of it.
func RecordFromContext(ctx context.Context) *Record {
	r, _ := ctx.Value(recordKey{}).(*Record)
	return r
}

// NoteChangeSet records the ChangeSet a mutation wrote on its call's log
// line.
func NoteChangeSet(ctx context.Context, id string) {
	if r := RecordFromContext(ctx); r != nil {
		r.ChangeSet = id
	}
}

// NewLogging logs one line per call: the procedure, its result, how long it
// took, who called through which client, and the ChangeSet a mutation
// wrote. It never logs a request or response body, which may hold record
// content, excerpts, or credentials. It goes first, so a call refused by a
// later interceptor is logged too.
func NewLogging(log *slog.Logger) connect.ServerInterceptor {
	return func(next connect.ServerFunc) connect.ServerFunc {
		return func(ctx context.Context, spec connect.Spec, stream connect.ServerStream) error {
			start := time.Now()
			rec := &Record{}
			err := next(context.WithValue(ctx, recordKey{}, rec), spec, stream)
			result := "ok"
			if err != nil {
				result = connect.CodeOf(err).String()
			}
			attrs := []any{"procedure", spec.Procedure, "result", result, "duration_ms", time.Since(start).Milliseconds()}
			if rec.Principal != "" {
				attrs = append(attrs, "principal", rec.Principal)
			}
			if rec.Client != "" {
				attrs = append(attrs, "client", rec.Client)
			}
			if rec.ChangeSet != "" {
				attrs = append(attrs, "changeset", rec.ChangeSet)
			}
			// An internal or authentication failure reaches the caller as a
			// fixed message; its cause is recorded here, where an operator
			// can read it.
			var cerr *connect.Error
			if errors.As(err, &cerr) && (cerr.Code() == connect.CodeInternal || cerr.Code() == connect.CodeUnauthenticated) {
				if cause := cerr.Unwrap(); cause != nil {
					attrs = append(attrs, "cause", cause.Error())
				}
			}
			log.Info("rpc", attrs...)
			return err
		}
	}
}
