package mcptools

import (
	"encoding/json"
	"errors"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connectproto"

	horizonv1 "github.com/steading-ai/horizon/gen/horizon/v1"
	"github.com/steading-ai/horizon/internal/client"
	"github.com/steading-ai/horizon/internal/codec"
)

// argumentError is a tool call whose arguments are not the request.
type argumentError struct{ err error }

func (e argumentError) Error() string { return e.err.Error() }

// toolError is the JSON a failed tool call carries: the API's code and
// details, the key a retry must reuse, and what to do next.
type toolError struct {
	Tool           string            `json:"tool"`
	Code           string            `json:"code"`
	Message        string            `json:"message"`
	Details        []json.RawMessage `json:"details,omitempty"`
	IdempotencyKey string            `json:"idempotency_key,omitempty"`
	NextStep       string            `json:"next_step,omitempty"`
}

// nextSteps say what an agent does about each reason.
var nextSteps = map[horizonv1.ErrorReason]string{
	horizonv1.ErrorReason_ERROR_REASON_REVISION_CONFLICT:       "Reread the resource with get_resource, reconcile with its current revision, and send the change again with that expected_revision.",
	horizonv1.ErrorReason_ERROR_REASON_IDEMPOTENCY_KEY_REUSED:  "This key already named a different request. Retry the original request unchanged, or give a new action a new key.",
	horizonv1.ErrorReason_ERROR_REASON_LIMIT_EXCEEDED:          "Narrow the request to within the limit named, or page through it; get_capabilities lists the bounds.",
	horizonv1.ErrorReason_ERROR_REASON_MISSING_AUTHORITY_BASIS: "Cite an authority basis: its kind, an explanation, and a decision or reference. Record the decision in the same ChangeSet when it is new.",
	horizonv1.ErrorReason_ERROR_REASON_NOT_FOUND:               "Check the ID or URI; search or lookup_external_key finds a resource you created before.",
	horizonv1.ErrorReason_ERROR_REASON_INVALID_FIELD:           "Fix the field named in field_path, as the tool's schema describes it, and try again.",
	horizonv1.ErrorReason_ERROR_REASON_INVALID_MASK:            "Name only fields the patch has in update_mask or clear_mask, never one in both, and never clear a required one.",
	horizonv1.ErrorReason_ERROR_REASON_INVALID_TRANSITION:      "Move the record to one of the allowed states instead.",
	horizonv1.ErrorReason_ERROR_REASON_INVALID_PLACEMENT:       "Remove or rehome the affected placements in the same ChangeSet as the change that strands them.",
	horizonv1.ErrorReason_ERROR_REASON_CONFLICTING_MUTATIONS:   "Two mutations of this ChangeSet set the same field differently; keep one.",
	horizonv1.ErrorReason_ERROR_REASON_DUPLICATE_EXTERNAL_KEY:  "Another resource already holds this key: look it up with lookup_external_key and update that one.",
	horizonv1.ErrorReason_ERROR_REASON_DUPLICATE_RELATION:      "That link already exists as the relation named; update it rather than adding another.",
	horizonv1.ErrorReason_ERROR_REASON_DUPLICATE_PLACEMENT:     "The subject already has a placement on this roadmap; edit it under its expected_revision.",
	horizonv1.ErrorReason_ERROR_REASON_CYCLE:                   "The change would make a loop; choose another parent or link.",
	horizonv1.ErrorReason_ERROR_REASON_MISSING_REPLACEMENT:     "Link a replacement strategy with a supersedes relation in the same ChangeSet.",
	horizonv1.ErrorReason_ERROR_REASON_MISSING_ADOPTION_TARGET: "Name the inquiry, outcome, or strategy the possibility becomes.",
	horizonv1.ErrorReason_ERROR_REASON_ALREADY_SUPERSEDED:      "Correct the replacement instead, which is named in the error.",
	horizonv1.ErrorReason_ERROR_REASON_UNAUTHENTICATED:         "The caller is not known to this horizon; a person runs horizon admin bootstrap for it.",
	horizonv1.ErrorReason_ERROR_REASON_PERMISSION_DENIED:       "The caller may not do this; a person must.",
	horizonv1.ErrorReason_ERROR_REASON_UNAVAILABLE:             "The service is not ready; try again shortly.",
	horizonv1.ErrorReason_ERROR_REASON_INVALID_PAGE_TOKEN:      "Start the list again without the page token.",
	horizonv1.ErrorReason_ERROR_REASON_INVALID_ANCHOR:          "Position before or after a current sibling in the same place, or at the end.",
	horizonv1.ErrorReason_ERROR_REASON_INVALID_ENDPOINT:        "Choose endpoints of the allowed types listed in the error.",
	horizonv1.ErrorReason_ERROR_REASON_INVARIANT_VIOLATED:      "The final state would break the rule the message names; change the request so it holds.",
	horizonv1.ErrorReason_ERROR_REASON_LOCAL_ID_REUSED:         "Give the changed criterion, assumption, or question a new local ID.",
	horizonv1.ErrorReason_ERROR_REASON_INVALID_ALIAS:           "Declare each alias once, on the mutation that creates it, in the pattern the field describes, and refer only to declared ones.",
	horizonv1.ErrorReason_ERROR_REASON_FOREIGN_INSTANCE:        "That URI names another horizon; use a URI or ID from this one.",
	horizonv1.ErrorReason_ERROR_REASON_ARCHIVED:                "Restore the archived resource first, or choose one that is not archived.",
	horizonv1.ErrorReason_ERROR_REASON_CURSOR_EXPIRED:          "Start again from get_change_head, or list changes from a recent cursor.",
}

// failure renders an error as a tool error.
func failure(tool string, err error, key string) Result {
	e := toolError{Tool: tool, Code: connect.CodeUnknown.String(), Message: err.Error(), IdempotencyKey: key}
	var arg argumentError
	var unreachable *client.UnreachableError
	var cerr *connect.Error
	switch {
	case errors.As(err, &arg):
		e.Code, e.NextStep = connect.CodeInvalidArgument.String(), "Fix the arguments as the tool's input schema describes them."
	case errors.As(err, &unreachable):
		e.Code, e.Message = connect.CodeUnavailable.String(), unreachable.Error()
		e.NextStep = "Check that horizon serve is running and that --socket or --address names it; horizon doctor says what is wrong."
	case errors.As(err, &cerr):
		e.Code, e.Message = cerr.Code().String(), cerr.Message()
		for _, d := range cerr.Details() {
			msg, derr := connectproto.UnmarshalErrorDetail(d)
			if derr != nil {
				continue
			}
			if detail, ok := msg.(*horizonv1.ErrorDetail); ok && e.NextStep == "" {
				e.NextStep = nextSteps[detail.GetReason()]
			}
			if raw, merr := codec.Marshal(msg); merr == nil {
				e.Details = append(e.Details, raw)
			}
		}
	}
	if key != "" && e.NextStep != "" {
		e.NextStep += " A retry of this same action reuses idempotency_key " + key + "."
	}
	text, _ := json.MarshalIndent(e, "", "  ")
	var structured map[string]any
	_ = json.Unmarshal(text, &structured)
	return Result{Text: string(text), Structured: structured, IsError: true}
}
