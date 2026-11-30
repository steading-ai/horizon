// Command protoc-gen-horizon-surface is a protoc plugin that generates a
// Connect service's CLI command tree and MCP tool registry from its
// contract: the commands, flags, positional arguments, and fixed values a
// method's surface option names, the tools with their names, annotations,
// descriptions, and input schemas, and which procedure each calls. The
// output is Go tables and JSON schemas, committed like any generated code,
// that a small runtime package turns into cobra commands and MCP tools.
//
// The plugin knows no service of its own. It reads the options it is told
// to by name from the descriptors it is given, so the options, their words,
// and the runtime package all belong to the repository that runs it:
//
//	surface=<method option>, a message of CLI commands and an MCP exclusion
//	service_surface=<service option>, the notes and request conventions
//	field_behavior=<field option>, an enum with required and output-only
//	mask_of=<field option>, optional: the field a field mask's paths address
//	oneof_required=<oneof option>, optional: a oneof that needs a member
//	runtime=<Go import path of the runtime package>
//	reserved_flags=<flags the CLI root owns, separated by colons>
package main

import (
	"flag"
	"strings"

	"google.golang.org/protobuf/compiler/protogen"
	"google.golang.org/protobuf/types/pluginpb"
)

func main() {
	var flags flag.FlagSet
	var cfg config
	flags.StringVar(&cfg.surface, "surface", "", "full name of the method option naming each procedure's surface")
	flags.StringVar(&cfg.serviceSurface, "service_surface", "", "full name of the service option holding what every procedure's surface says")
	flags.StringVar(&cfg.fieldBehavior, "field_behavior", "", "full name of the field option marking required and output-only fields")
	flags.StringVar(&cfg.maskOf, "mask_of", "", "full name of the field option naming the field a mask's paths address")
	flags.StringVar(&cfg.oneofRequired, "oneof_required", "", "full name of the oneof option marking a oneof that needs a member")
	flags.StringVar(&cfg.runtime, "runtime", "", "Go import path of the runtime package the generated code calls")
	reserved := flags.String("reserved_flags", "", "CLI root flags no request field shadows, separated by colons")
	protogen.Options{ParamFunc: flags.Set}.Run(func(gen *protogen.Plugin) error {
		gen.SupportedFeatures = uint64(pluginpb.CodeGeneratorResponse_FEATURE_PROTO3_OPTIONAL)
		cfg.reserved = map[string]bool{}
		for _, f := range strings.Split(*reserved, ":") {
			if f != "" {
				cfg.reserved[f] = true
			}
		}
		return generate(gen, cfg)
	})
}
