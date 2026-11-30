package main

import (
	"errors"
	"fmt"

	"google.golang.org/protobuf/compiler/protogen"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
	"google.golang.org/protobuf/types/dynamicpb"
)

// config is the plugin's parameters.
type config struct {
	surface, serviceSurface, fieldBehavior string
	// maskOf and oneofRequired are optional: a contract that names no mask
	// or required oneof leaves them out.
	maskOf, oneofRequired string
	runtime               string
	reserved              map[string]bool
}

// options reads custom options the plugin was not compiled against: each
// is found by name among the descriptors protoc hands over, and an
// option's bytes are decoded again with it registered.
type options struct {
	types                           *protoregistry.Types
	surface, service, fieldBehavior protoreflect.ExtensionType
	// maskOfExt and oneofRequiredExt are nil when the contract has none.
	maskOfExt, oneofRequiredExt protoreflect.ExtensionType
}

func loadOptions(gen *protogen.Plugin, cfg config) (*options, error) {
	if cfg.surface == "" || cfg.serviceSurface == "" || cfg.fieldBehavior == "" || cfg.runtime == "" {
		return nil, errors.New("the surface, service_surface, field_behavior, and runtime parameters are all required")
	}
	o := &options{types: new(protoregistry.Types)}
	for _, want := range []struct {
		name string
		into *protoreflect.ExtensionType
	}{{cfg.surface, &o.surface}, {cfg.serviceSurface, &o.service}, {cfg.fieldBehavior, &o.fieldBehavior}, {cfg.maskOf, &o.maskOfExt}, {cfg.oneofRequired, &o.oneofRequiredExt}} {
		if want.name == "" {
			continue
		}
		xd := findExtension(gen, protoreflect.FullName(want.name))
		if xd == nil {
			return nil, fmt.Errorf("no extension named %s among the files given", want.name)
		}
		xt := dynamicpb.NewExtensionType(xd)
		if err := o.types.RegisterExtension(xt); err != nil {
			return nil, err
		}
		*want.into = xt
	}
	return o, nil
}

func findExtension(gen *protogen.Plugin, name protoreflect.FullName) protoreflect.ExtensionDescriptor {
	for _, f := range gen.Files {
		exts := f.Desc.Extensions()
		for i := range exts.Len() {
			if exts.Get(i).FullName() == name {
				return exts.Get(i)
			}
		}
	}
	return nil
}

// get is the value of the extension xt in opts, and whether it is set.
func (o *options) get(opts proto.Message, xt protoreflect.ExtensionType) (protoreflect.Value, bool, error) {
	if opts == nil || !opts.ProtoReflect().IsValid() {
		return protoreflect.Value{}, false, nil
	}
	raw, err := proto.Marshal(opts)
	if err != nil {
		return protoreflect.Value{}, false, err
	}
	fresh := opts.ProtoReflect().New().Interface()
	if err := (proto.UnmarshalOptions{Resolver: o.types}).Unmarshal(raw, fresh); err != nil {
		return protoreflect.Value{}, false, err
	}
	m := fresh.ProtoReflect()
	if !m.Has(xt.TypeDescriptor()) {
		return protoreflect.Value{}, false, nil
	}
	return m.Get(xt.TypeDescriptor()), true, nil
}

// message is a message-typed option, or nil when it is unset.
func (o *options) message(opts proto.Message, xt protoreflect.ExtensionType) (protoreflect.Message, error) {
	v, ok, err := o.get(opts, xt)
	if err != nil || !ok {
		return nil, err
	}
	return v.Message(), nil
}

// behavior is a field's behavior in its short form, such as "required",
// or empty when it has none.
func (o *options) behavior(fd protoreflect.FieldDescriptor) (string, error) {
	v, ok, err := o.get(fd.Options(), o.fieldBehavior)
	if err != nil || !ok {
		return "", err
	}
	ed := o.fieldBehavior.TypeDescriptor().Enum()
	value := ed.Values().ByNumber(v.Enum())
	if value == nil || value.Number() == 0 {
		return "", nil
	}
	return short(ed, string(value.Name())), nil
}

// maskOf is the sibling field a field mask's paths address, or empty when
// the mask names none.
func (o *options) maskOf(fd protoreflect.FieldDescriptor) (string, error) {
	if o.maskOfExt == nil {
		return "", nil
	}
	v, ok, err := o.get(fd.Options(), o.maskOfExt)
	if err != nil || !ok {
		return "", err
	}
	return v.String(), nil
}

// oneofRequired reports whether a request must choose one of a oneof's
// members.
func (o *options) oneofRequired(od protoreflect.OneofDescriptor) (bool, error) {
	if o.oneofRequiredExt == nil {
		return false, nil
	}
	v, ok, err := o.get(od.Options(), o.oneofRequiredExt)
	if err != nil || !ok {
		return false, err
	}
	return v.Bool(), nil
}

// The accessors below read a dynamic option message by field name, so the
// option's shape is the only thing the plugin assumes about it.

func field(m protoreflect.Message, name string) protoreflect.FieldDescriptor {
	if m == nil {
		return nil
	}
	return m.Descriptor().Fields().ByName(protoreflect.Name(name))
}

func str(m protoreflect.Message, name string) string {
	if f := field(m, name); f != nil {
		return m.Get(f).String()
	}
	return ""
}

func boolean(m protoreflect.Message, name string) bool {
	if f := field(m, name); f != nil {
		return m.Get(f).Bool()
	}
	return false
}

func strs(m protoreflect.Message, name string) []string {
	f := field(m, name)
	if f == nil {
		return nil
	}
	l := m.Get(f).List()
	out := make([]string, 0, l.Len())
	for i := range l.Len() {
		out = append(out, l.Get(i).String())
	}
	return out
}

func messages(m protoreflect.Message, name string) []protoreflect.Message {
	f := field(m, name)
	if f == nil {
		return nil
	}
	l := m.Get(f).List()
	out := make([]protoreflect.Message, 0, l.Len())
	for i := range l.Len() {
		out = append(out, l.Get(i).Message())
	}
	return out
}

func strMap(m protoreflect.Message, name string) map[string]string {
	f := field(m, name)
	if f == nil {
		return nil
	}
	out := map[string]string{}
	m.Get(f).Map().Range(func(k protoreflect.MapKey, v protoreflect.Value) bool {
		out[k.String()] = v.String()
		return true
	})
	return out
}
