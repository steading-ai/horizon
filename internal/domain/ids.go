package domain

import (
	"regexp"
	"strings"

	horizonv1 "github.com/steading-ai/horizon/gen/horizon/v1"
	"github.com/steading-ai/horizon/internal/codec"
	"github.com/steading-ai/horizon/internal/ulid"
)

// typeName is a resource type's short name, as resource URIs and messages
// write it: area, record, reference.
func typeName(t horizonv1.ResourceType) string {
	return codec.EnumName(t)
}

// URI is a resource's URI: horizon:<instance>/<type>/<id>
// (docs/adrs/006-identifiers-and-resource-uris.md).
func URI(instance string, t horizonv1.ResourceType, id string) string {
	return "horizon:" + instance + "/" + typeName(t) + "/" + id
}

// parseURI splits a resource URI into its instance, type, and ID.
func parseURI(uri string) (instance string, t horizonv1.ResourceType, id string, ok bool) {
	rest, found := strings.CutPrefix(uri, "horizon:")
	if !found {
		return "", 0, "", false
	}
	parts := strings.Split(rest, "/")
	if len(parts) != 3 || !ulid.Valid(parts[0]) || !ulid.Valid(parts[2]) {
		return "", 0, "", false
	}
	v, found := codec.Value(horizonv1.ResourceType(0).Descriptor(), parts[1])
	if !found || v.Number() == 0 {
		return "", 0, "", false
	}
	return parts[0], horizonv1.ResourceType(v.Number()), parts[2], true
}

// aliasPattern is what a request-local alias may look like. It is never
// ULID-shaped, so it can never be read as an ID.
var aliasPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,63}$`)

func ref(t horizonv1.ResourceType, id string) *horizonv1.ResourceRef {
	return &horizonv1.ResourceRef{Type: t, Id: id}
}
