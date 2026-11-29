package domain

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"

	horizonv1 "github.com/steading-ai/horizon/gen/horizon/v1"
)

// A page token carries the snapshot the first page was read at, where the
// next page starts, and a fingerprint of the query, so later pages see the
// same versions and a token cannot continue a different query
// (docs/api.md §3). It is opaque to callers.
type pageToken struct {
	Snapshot int64           `json:"s"`
	Offset   int             `json:"o,omitempty"`
	After    json.RawMessage `json:"a,omitempty"`
	Query    []byte          `json:"q"`
}

// page is where one list read starts and how much it returns.
type page struct {
	snapshot int64
	offset   int
	// after is the keyset position a keyset list continues after; nil on
	// the first page.
	after []byte
	size  int
	query []byte
}

// paging reads a list request's page size and token. A request with no
// token starts at snapshot. The query fingerprint is the request with its
// paging fields cleared.
func paging(req proto.Message, size int32, token string, snapshot func() (int64, error)) (page, error) {
	switch {
	case size < 0:
		return page{}, invalidField("page_size", "page_size %d is negative", size)
	case size == 0:
		size = DefaultPageSize
	case size > MaxPageSize:
		return page{}, limitExceeded("max_page_size", MaxPageSize, "page_size %d is above the most a page returns, %d", size, MaxPageSize).at("page_size")
	}
	fp := fingerprint(req)
	if token == "" {
		s, err := snapshot()
		if err != nil {
			return page{}, err
		}
		return page{snapshot: s, size: int(size), query: fp}, nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(token)
	var t pageToken
	if err == nil {
		err = json.Unmarshal(raw, &t)
	}
	if err != nil || t.Offset < 0 {
		return page{}, newError(horizonv1.ErrorReason_ERROR_REASON_INVALID_PAGE_TOKEN, "the page token is not one horizon issued").at("page_token")
	}
	if string(t.Query) != string(fp) {
		return page{}, newError(horizonv1.ErrorReason_ERROR_REASON_INVALID_PAGE_TOKEN, "the page token continues a different query; start again without it").at("page_token")
	}
	return page{snapshot: t.Snapshot, offset: t.Offset, after: t.After, size: int(size), query: fp}, nil
}

// next is the token for the page after this one, given how many items the
// whole result holds; empty on the last page.
func (p page) next(total int) string {
	if p.offset+p.size >= total {
		return ""
	}
	raw, _ := json.Marshal(pageToken{Snapshot: p.snapshot, Offset: p.offset + p.size, Query: p.query})
	return base64.RawURLEncoding.EncodeToString(raw)
}

// nextAfter is the token for the page of a keyset list that continues
// after position, whose JSON form only the list reads back.
func (p page) nextAfter(position any) string {
	after, _ := json.Marshal(position)
	raw, _ := json.Marshal(pageToken{Snapshot: p.snapshot, After: after, Query: p.query})
	return base64.RawURLEncoding.EncodeToString(raw)
}

// window is the slice of n items this page covers.
func (p page) window(n int) (int, int) {
	start := min(p.offset, n)
	return start, min(start+p.size, n)
}

// fingerprint hashes a request with its paging fields cleared.
func fingerprint(req proto.Message) []byte {
	m := proto.Clone(req)
	r := m.ProtoReflect()
	for _, name := range []protoreflect.Name{"page_size", "page_token"} {
		if f := r.Descriptor().Fields().ByName(name); f != nil {
			r.Clear(f)
		}
	}
	raw, _ := proto.MarshalOptions{Deterministic: true}.Marshal(m)
	sum := sha256.Sum256(append([]byte(r.Descriptor().FullName()+"\x00"), raw...))
	return sum[:12]
}

// snapshotOf is the Snapshot a read reports.
func snapshotOf(watermark int64) *horizonv1.Snapshot {
	return &horizonv1.Snapshot{Watermark: watermark, ObservedAt: nowStamp()}
}
