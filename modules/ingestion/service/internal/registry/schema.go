package registry

import (
	"fmt"
	"math"
	"slices"
	"sort"
)

// A schema is the part of JSON Schema a service's settings use (the
// contract's Info.settings_schema): flat properties of strings, numbers,
// integers, booleans and string maps, `required` and `enum`. A property with
// `writeOnly: true` is a secret.
type schema struct {
	fields   map[string]field
	required []string
}

type field struct {
	typ    string
	secret bool
	enum   []any
}

func parseSchema(raw map[string]any) (schema, error) {
	s := schema{fields: map[string]field{}}
	if raw == nil {
		return s, nil
	}
	props, _ := raw["properties"].(map[string]any)
	if _, has := raw["properties"]; has && props == nil {
		return s, fmt.Errorf("properties must be an object")
	}
	for name, v := range props {
		p, ok := v.(map[string]any)
		if !ok {
			return s, fmt.Errorf("property %q must be an object", name)
		}
		typ, _ := p["type"].(string)
		switch typ {
		case "string", "number", "integer", "boolean", "object":
		default:
			return s, fmt.Errorf("property %q has type %q; only string, number, integer, boolean and object (a map of strings) are supported", name, typ)
		}
		f := field{typ: typ}
		f.secret, _ = p["writeOnly"].(bool)
		f.enum, _ = p["enum"].([]any)
		s.fields[name] = f
	}
	if req, ok := raw["required"].([]any); ok {
		for _, r := range req {
			name, _ := r.(string)
			if _, known := s.fields[name]; !known {
				return s, fmt.Errorf("required names %q, which is not a property", name)
			}
			s.required = append(s.required, name)
		}
	}
	return s, nil
}

// secretNames are the secret properties, sorted.
func (s schema) secretNames() []string {
	var names []string
	for n, f := range s.fields {
		if f.secret {
			names = append(names, n)
		}
	}
	sort.Strings(names)
	return names
}

// check validates settings against the schema and returns a problem for each
// setting that does not fit. It never repeats a value in a message.
func (s schema) check(settings map[string]any) []Problem {
	var problems []Problem
	names := make([]string, 0, len(settings))
	for n := range settings {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, name := range names {
		f, ok := s.fields[name]
		if !ok {
			problems = append(problems, Problem{Setting: name, Message: "This setting is not known to the service."})
			continue
		}
		if msg := f.check(settings[name]); msg != "" {
			problems = append(problems, Problem{Setting: name, Message: msg})
		}
	}
	for _, name := range s.required {
		if isEmpty(settings[name]) {
			problems = append(problems, Problem{Setting: name, Message: "This setting is required."})
		}
	}
	return problems
}

func isEmpty(v any) bool {
	switch x := v.(type) {
	case nil:
		return true
	case string:
		return x == ""
	}
	return false
}

func (f field) check(v any) string {
	if v == nil {
		return "" // unset; `required` decides
	}
	switch f.typ {
	case "string":
		if _, ok := v.(string); !ok {
			return "Must be text."
		}
	case "boolean":
		if _, ok := v.(bool); !ok {
			return "Must be true or false."
		}
	case "number":
		if _, ok := v.(float64); !ok {
			return "Must be a number."
		}
	case "integer":
		n, ok := v.(float64)
		if !ok || n != math.Trunc(n) {
			return "Must be a whole number."
		}
	case "object":
		m, ok := v.(map[string]any)
		if !ok {
			return "Must be a map of text values."
		}
		for _, mv := range m {
			if _, ok := mv.(string); !ok {
				return "Must be a map of text values."
			}
		}
	}
	if len(f.enum) > 0 && !slices.Contains(f.enum, v) {
		return fmt.Sprintf("Must be one of %v.", f.enum)
	}
	return ""
}

// split separates settings into the public ones and the secrets.
func (s schema) split(settings map[string]any) (public, secret map[string]any) {
	public, secret = map[string]any{}, map[string]any{}
	for name, v := range settings {
		if f, ok := s.fields[name]; ok && f.secret {
			secret[name] = v
		} else {
			public[name] = v
		}
	}
	return public, secret
}
