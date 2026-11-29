package main

import (
	"slices"
	"strings"
	"unicode"

	"google.golang.org/protobuf/reflect/protoreflect"
)

// comment is the comment above a declaration, with the single space protoc
// keeps after each line's slashes and the trailing newline removed. It is
// empty for a declaration whose file came without source information.
func comment(d protoreflect.Descriptor) string {
	raw := d.ParentFile().SourceLocations().ByDescriptor(d).LeadingComments
	lines := strings.Split(strings.TrimRight(raw, "\n"), "\n")
	for i, line := range lines {
		lines[i] = strings.TrimPrefix(line, " ")
	}
	return strings.Join(lines, "\n")
}

// unwrap joins a comment's wrapped lines into paragraphs, which is how help
// and tool descriptions read best at any width.
func unwrap(text string) string {
	paragraphs := strings.Split(text, "\n\n")
	for i, p := range paragraphs {
		paragraphs[i] = strings.Join(strings.Fields(p), " ")
	}
	return strings.Join(paragraphs, "\n\n")
}

// unwrapTrimmed is unwrap without leading or trailing space, as tool
// descriptions carry it.
func unwrapTrimmed(text string) string { return strings.TrimSpace(unwrap(text)) }

// helpSentence is a command's short help: the text up to and including
// the first full stop followed by a space, in whichever paragraph.
func helpSentence(text string) string {
	if i := strings.Index(text, ". "); i >= 0 {
		return text[:i+1]
	}
	return text
}

// firstSentence is the text up to and including the first full stop
// followed by a space or a line break.
func firstSentence(text string) string {
	for i := 0; i+1 < len(text); i++ {
		if text[i] == '.' && (text[i+1] == ' ' || text[i+1] == '\n') {
			return text[:i+1]
		}
	}
	return text
}

func kebab(name string) string { return strings.ReplaceAll(name, "_", "-") }

func lastSegment(path string) string { return path[strings.LastIndex(path, ".")+1:] }

// snake is a procedure's name as a tool name: CreateRecord is create_record.
func snake(name string) string {
	var b strings.Builder
	for i, r := range name {
		if unicode.IsUpper(r) {
			if i > 0 {
				b.WriteByte('_')
			}
			r = unicode.ToLower(r)
		}
		b.WriteRune(r)
	}
	return b.String()
}

// lowerFirst is a Go identifier's unexported form.
func lowerFirst(name string) string {
	return strings.ToLower(name[:1]) + name[1:]
}

// plural is a command group's noun in the plural: a consonant and y
// becomes ies, as inquiry and inquiries.
func plural(word string) string {
	switch {
	case strings.HasSuffix(word, "s"):
		return word
	case strings.HasSuffix(word, "y") && len(word) > 1 && !strings.ContainsRune("aeiou", rune(word[len(word)-2])):
		return word[:len(word)-1] + "ies"
	}
	return word + "s"
}

// Enum values are spelled the short way: the value's name less the prefix
// that repeats the enum's own name, lowercased, so PRIORITY_P2 is p2. The
// runtime's codec reads and writes the same spelling.

// short is the short form of the value of ed named name. A name that
// does not carry the prefix, or whose short form would not resolve back to
// the same value, is kept as it is.
func short(ed protoreflect.EnumDescriptor, name string) string {
	if ed.Values().ByName(protoreflect.Name(name)) == nil {
		return name
	}
	s := strings.ToLower(strings.TrimPrefix(name, enumPrefix(ed)))
	if v := enumValue(ed, s); v == nil || string(v.Name()) != name {
		return name
	}
	return s
}

// enumValue resolves a spelling of a value of ed: its name, the name less
// the prefix, or either lowercased, with hyphens for underscores.
func enumValue(ed protoreflect.EnumDescriptor, spelling string) protoreflect.EnumValueDescriptor {
	if spelling == "" {
		return nil
	}
	if v := ed.Values().ByName(protoreflect.Name(spelling)); v != nil {
		return v
	}
	key := strings.ToUpper(strings.ReplaceAll(spelling, "-", "_"))
	if v := ed.Values().ByName(protoreflect.Name(key)); v != nil {
		return v
	}
	return ed.Values().ByName(protoreflect.Name(enumPrefix(ed) + key))
}

func enumPrefix(ed protoreflect.EnumDescriptor) string {
	return screamingSnake(string(ed.Name())) + "_"
}

// enumNames are an enum's values but its zero, short and sorted.
func enumNames(ed protoreflect.EnumDescriptor) []string {
	names := make([]string, 0, ed.Values().Len())
	for i := range ed.Values().Len() {
		v := ed.Values().Get(i)
		if v.Number() != 0 {
			names = append(names, short(ed, string(v.Name())))
		}
	}
	slices.Sort(names)
	return names
}

// screamingSnake renders a CamelCase identifier as SCREAMING_SNAKE.
func screamingSnake(name string) string {
	var b strings.Builder
	runes := []rune(name)
	for i, r := range runes {
		if unicode.IsUpper(r) && i > 0 {
			prev := runes[i-1]
			next := rune(0)
			if i+1 < len(runes) {
				next = runes[i+1]
			}
			if !unicode.IsUpper(prev) || unicode.IsLower(next) {
				b.WriteByte('_')
			}
		}
		b.WriteRune(unicode.ToUpper(r))
	}
	return b.String()
}
