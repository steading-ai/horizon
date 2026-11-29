package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connectproto"

	"github.com/steading-ai/horizon/internal/client"
	"github.com/steading-ai/horizon/internal/codec"
)

// cliError is the JSON object a failure prints on stderr. code and details
// are the API's own, so a script reads the same reason an agent does.
type cliError struct {
	Code    string            `json:"code"`
	Message string            `json:"message"`
	Details []json.RawMessage `json:"details,omitempty"`
	// IdempotencyKey is the key the CLI minted for a mutation that failed,
	// so a retry of the same intended action can reuse it.
	IdempotencyKey string `json:"idempotency_key,omitempty"`
}

// keyedError carries the idempotency key the CLI minted for the request
// that failed.
type keyedError struct {
	err error
	key string
}

func (e keyedError) Error() string { return e.err.Error() }
func (e keyedError) Unwrap() error { return e.err }

func withKey(err error, key string) error {
	if key == "" {
		return err
	}
	return keyedError{err: err, key: key}
}

func toCLIError(err error) cliError {
	out := cliError{Code: connect.CodeUnknown.String(), Message: err.Error()}
	var keyed keyedError
	if errors.As(err, &keyed) {
		out.IdempotencyKey = keyed.key
	}
	var usage usageError
	var unreachable *client.UnreachableError
	var cerr *connect.Error
	switch {
	case errors.As(err, &usage):
		out.Code = connect.CodeInvalidArgument.String()
	case errors.As(err, &unreachable):
		out.Code, out.Message = connect.CodeUnavailable.String(), unreachable.Error()
	case errors.As(err, &cerr):
		out.Code, out.Message = cerr.Code().String(), cerr.Message()
		for _, d := range cerr.Details() {
			msg, err := connectproto.UnmarshalErrorDetail(d)
			if err != nil {
				continue
			}
			if raw, err := codec.Marshal(msg); err == nil {
				out.Details = append(out.Details, raw)
			}
		}
	}
	return out
}

func writeError(w io.Writer, err error) {
	raw, merr := json.Marshal(toCLIError(err))
	if merr != nil {
		raw = []byte(fmt.Sprintf(`{"code":"unknown","message":%q}`, err.Error()))
	}
	_, _ = fmt.Fprintf(w, "%s\n", raw)
}
