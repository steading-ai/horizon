// Package protodoc gives specs the contract's own documentation: the
// comment above every message, field, enum, value, service, and procedure
// in proto/horizon/v1, so a spec can hold an annotation to its comment, and
// the surface plugin's specs can generate from the contract as buf hands it
// over.
//
// The binary needs none of it: the CLI's help and the MCP tools'
// descriptions are generated with those comments
// (docs/adrs/010-clients-derived-from-the-contract.md). protoc-gen-go strips
// source information from the descriptors it embeds in gen/, so the build
// writes a descriptor set that keeps it, beside this file, and this package
// reads that.
package protodoc

import (
	_ "embed"
	"strings"
	"sync"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
	"google.golang.org/protobuf/types/descriptorpb"
)

// descriptors is every proto file of this module and its imports, with
// source information. Written by `make generate`; `make lint` fails when it
// lags proto/.
//
//go:embed descriptors.binpb
var descriptors []byte

// files is the embedded set as a registry whose descriptors carry their
// source locations.
var files = sync.OnceValue(func() *protoregistry.Files {
	var set descriptorpb.FileDescriptorSet
	if err := proto.Unmarshal(descriptors, &set); err != nil {
		// The set is embedded from the build, so a failure here is a
		// broken binary rather than a runtime condition.
		panic("protodoc: embedded descriptor set is unreadable: " + err.Error())
	}
	registry, err := protodesc.NewFiles(&set)
	if err != nil {
		panic("protodoc: embedded descriptor set does not link: " + err.Error())
	}
	return registry
})

// Files is the contract's descriptors with their source locations. A
// descriptor found here has the same full name as its counterpart in gen/.
func Files() *protoregistry.Files { return files() }

// Comment is the comment written above the declaration with the given full
// name, with each line's leading space and the trailing newline removed. It
// is empty when the name declares nothing or carries no comment.
func Comment(name protoreflect.FullName) string {
	d, err := files().FindDescriptorByName(name)
	if err != nil {
		return ""
	}
	return clean(d.ParentFile().SourceLocations().ByDescriptor(d).LeadingComments)
}

// clean removes the single space protoc keeps after each comment's slashes,
// and the trailing newline.
func clean(raw string) string {
	lines := strings.Split(strings.TrimRight(raw, "\n"), "\n")
	for i, line := range lines {
		lines[i] = strings.TrimPrefix(line, " ")
	}
	return strings.Join(lines, "\n")
}
