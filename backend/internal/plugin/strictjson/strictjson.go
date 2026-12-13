// Package strictjson parses one JSON document into a tree and refuses what a
// lenient decoder lets through: a duplicate member, null, data after the
// document, invalid UTF-8 and nesting beyond a bound. It knows no schema; the
// manifest decoder and the plugin SDK walk the tree with exact member names,
// so that a member in the wrong letter case is not matched silently (the
// standard decoder matches member names without regard to case).
package strictjson

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"unicode/utf8"
)

// Kind is the kind of a value.
type Kind int

const (
	Object Kind = iota + 1
	Array
	String
	Number
	Bool
)

func (k Kind) String() string {
	switch k {
	case Object:
		return "object"
	case Array:
		return "array"
	case String:
		return "string"
	case Number:
		return "number"
	case Bool:
		return "bool"
	}
	return "unknown"
}

// Member is one member of an object, in document order.
type Member struct {
	Name  string
	Value *Value
}

// Value is one parsed value.
type Value struct {
	Kind    Kind
	Members []Member // Object
	Items   []*Value // Array
	Str     string   // String
	Num     string   // Number, as written
	Bool    bool     // Bool
}

// Error codes of Parse.
const (
	CodeSyntax    = "syntax"
	CodeTrailing  = "trailing_data"
	CodeNull      = "null_value"
	CodeDuplicate = "duplicate_member"
	CodeDepth     = "too_deep"
	CodeUTF8      = "not_utf8"
)

// Error is a refusal of Parse. Path names the place ("" is the document,
// ".a.b" a member, "[2]" an item); it never repeats the document's data
// beyond member names, which the caller bounds.
type Error struct {
	Code string
	Path string
}

func (e *Error) Error() string { return "strictjson: " + e.Code + " at " + e.where() }

func (e *Error) where() string {
	if e.Path == "" {
		return "document"
	}
	return e.Path
}

// Parse parses data as exactly one JSON value, nested at most maxDepth deep.
func Parse(data []byte, maxDepth int) (*Value, error) {
	if !utf8.Valid(data) {
		return nil, &Error{Code: CodeUTF8}
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	p := &parser{dec: dec, max: maxDepth}
	v, err := p.value("", 0)
	if err != nil {
		return nil, err
	}
	if _, err := dec.Token(); err != io.EOF {
		if err == nil {
			return nil, &Error{Code: CodeTrailing}
		}
		return nil, &Error{Code: CodeSyntax}
	}
	return v, nil
}

type parser struct {
	dec *json.Decoder
	max int
}

func (p *parser) value(path string, depth int) (*Value, error) {
	tok, err := p.dec.Token()
	if err != nil {
		return nil, &Error{Code: CodeSyntax, Path: path}
	}
	return p.fromToken(tok, path, depth)
}

func (p *parser) fromToken(tok json.Token, path string, depth int) (*Value, error) {
	switch t := tok.(type) {
	case nil:
		return nil, &Error{Code: CodeNull, Path: path}
	case bool:
		return &Value{Kind: Bool, Bool: t}, nil
	case string:
		return &Value{Kind: String, Str: t}, nil
	case json.Number:
		return &Value{Kind: Number, Num: string(t)}, nil
	case json.Delim:
		if depth >= p.max {
			return nil, &Error{Code: CodeDepth, Path: path}
		}
		switch t {
		case '{':
			return p.object(path, depth+1)
		case '[':
			return p.array(path, depth+1)
		}
	}
	return nil, &Error{Code: CodeSyntax, Path: path}
}

func (p *parser) object(path string, depth int) (*Value, error) {
	v := &Value{Kind: Object}
	seen := map[string]bool{}
	for {
		tok, err := p.dec.Token()
		if err != nil {
			return nil, &Error{Code: CodeSyntax, Path: path}
		}
		if d, ok := tok.(json.Delim); ok && d == '}' {
			return v, nil
		}
		name, ok := tok.(string)
		if !ok {
			return nil, &Error{Code: CodeSyntax, Path: path}
		}
		mp := path + "." + name
		if seen[name] {
			return nil, &Error{Code: CodeDuplicate, Path: mp}
		}
		seen[name] = true
		mv, err := p.value(mp, depth)
		if err != nil {
			return nil, err
		}
		v.Members = append(v.Members, Member{Name: name, Value: mv})
	}
}

func (p *parser) array(path string, depth int) (*Value, error) {
	v := &Value{Kind: Array}
	for i := 0; ; i++ {
		tok, err := p.dec.Token()
		if err != nil {
			return nil, &Error{Code: CodeSyntax, Path: path}
		}
		if d, ok := tok.(json.Delim); ok && d == ']' {
			return v, nil
		}
		iv, err := p.fromToken(tok, path+"["+itoa(i)+"]", depth)
		if err != nil {
			return nil, err
		}
		v.Items = append(v.Items, iv)
	}
}

func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	var b [20]byte
	n := len(b)
	for i > 0 {
		n--
		b[n] = byte('0' + i%10)
		i /= 10
	}
	return string(b[n:])
}

// AsError returns the *Error inside err, if any.
func AsError(err error) (*Error, bool) {
	var e *Error
	ok := errors.As(err, &e)
	return e, ok
}

// Codes of the schema helpers.
const (
	CodeWrongType = "wrong_type"
	CodeUnknown   = "unknown_member"
	CodeCase      = "member_case"
	CodeMissing   = "missing_member"
)

// Fields checks that v is an object whose member names are exactly among
// names (letter case included) and that every name in required is present.
// A member that differs from a known name only in letter case is reported as
// CodeCase, any other unknown member as CodeUnknown.
func (v *Value) Fields(path string, names, required []string) (map[string]*Value, error) {
	if v.Kind != Object {
		return nil, &Error{Code: CodeWrongType, Path: path}
	}
	out := make(map[string]*Value, len(v.Members))
	for _, m := range v.Members {
		known := false
		for _, n := range names {
			if m.Name == n {
				known = true
				break
			}
		}
		if !known {
			for _, n := range names {
				if equalFold(m.Name, n) {
					return nil, &Error{Code: CodeCase, Path: path + "." + n}
				}
			}
			return nil, &Error{Code: CodeUnknown, Path: path}
		}
		out[m.Name] = m.Value
	}
	for _, r := range required {
		if _, ok := out[r]; !ok {
			return nil, &Error{Code: CodeMissing, Path: path + "." + r}
		}
	}
	return out, nil
}

// equalFold is ASCII case folding; member names of the schemas are ASCII.
func equalFold(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := 0; i < len(a); i++ {
		x, y := a[i], b[i]
		if 'A' <= x && x <= 'Z' {
			x += 'a' - 'A'
		}
		if 'A' <= y && y <= 'Z' {
			y += 'a' - 'A'
		}
		if x != y {
			return false
		}
	}
	return true
}

// Int returns the value as an integer written without fraction or exponent,
// within [min, max].
func (v *Value) Int(path string, min, max int64) (int64, error) {
	if v.Kind != Number || !intLiteral(v.Num) {
		return 0, &Error{Code: CodeWrongType, Path: path}
	}
	var n int64
	neg := v.Num[0] == '-'
	digits := v.Num
	if neg {
		digits = digits[1:]
	}
	for i := 0; i < len(digits); i++ {
		d := int64(digits[i] - '0')
		if n > (1<<62)/10 {
			return 0, &Error{Code: CodeWrongType, Path: path}
		}
		n = n*10 + d
	}
	if neg {
		n = -n
	}
	if n < min || n > max {
		return 0, &Error{Code: CodeWrongType, Path: path}
	}
	return n, nil
}

func intLiteral(s string) bool {
	if s == "" {
		return false
	}
	if s[0] == '-' {
		s = s[1:]
	}
	if s == "" || (len(s) > 1 && s[0] == '0') {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// Text returns the value as a string.
func (v *Value) Text(path string) (string, error) {
	if v.Kind != String {
		return "", &Error{Code: CodeWrongType, Path: path}
	}
	return v.Str, nil
}

// Flag returns the value as a bool.
func (v *Value) Flag(path string) (bool, error) {
	if v.Kind != Bool {
		return false, &Error{Code: CodeWrongType, Path: path}
	}
	return v.Bool, nil
}

// List returns the items of an array of at most max items.
func (v *Value) List(path string, max int) ([]*Value, error) {
	if v.Kind != Array {
		return nil, &Error{Code: CodeWrongType, Path: path}
	}
	if len(v.Items) > max {
		return nil, &Error{Code: CodeTooMany, Path: path}
	}
	return v.Items, nil
}

// CodeTooMany: an array is longer than its bound.
const CodeTooMany = "too_many"
