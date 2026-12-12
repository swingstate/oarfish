package strictjson

import "testing"

func code(err error) string {
	if e, ok := AsError(err); ok {
		return e.Code
	}
	return ""
}

func TestParseRefusals(t *testing.T) {
	for in, want := range map[string]string{
		`{"a":1,"a":2}`:    CodeDuplicate,
		`{"a":null}`:       CodeNull,
		`[1,null]`:         CodeNull,
		`{"a":1} {}`:       CodeTrailing,
		`{"a":1}x`:         CodeSyntax,
		`{"a" 1}`:          CodeSyntax,
		`{"a":[[[[1]]]]}`:  CodeDepth,
		"{\"a\":\"\xff\"}": CodeUTF8,
		``:                 CodeSyntax,
		`{"a":1,}`:         CodeSyntax,
	} {
		if _, err := Parse([]byte(in), 4); code(err) != want {
			t.Errorf("%q: got %v, want %s", in, err, want)
		}
	}
	if _, err := Parse([]byte(`{"a":[1,{"b":true}],"c":"x"}`), 4); err != nil {
		t.Fatal(err)
	}
}

func TestFields(t *testing.T) {
	v, _ := Parse([]byte(`{"Id":1}`), 4)
	if _, err := v.Fields("", []string{"id"}, nil); code(err) != CodeCase {
		t.Errorf("case: %v", err)
	}
	if _, err := v.Fields("", []string{"name"}, nil); code(err) != CodeUnknown {
		t.Errorf("unknown: %v", err)
	}
	v, _ = Parse([]byte(`{"id":1}`), 4)
	if _, err := v.Fields("", []string{"id", "x"}, []string{"x"}); code(err) != CodeMissing {
		t.Errorf("missing: %v", err)
	}
	a, _ := Parse([]byte(`[1]`), 4)
	if _, err := a.Fields("", nil, nil); code(err) != CodeWrongType {
		t.Errorf("type: %v", err)
	}
}

func TestInt(t *testing.T) {
	for in, ok := range map[string]bool{"1": true, "0": true, "-1": false, "01": false, "1.0": false, "1e2": false, "99999999999999999999": false} {
		v, err := Parse([]byte(in), 4)
		if err != nil {
			if ok {
				t.Fatal(in, err)
			}
			continue // "01" is already refused by the parser
		}
		_, err = v.Int("", 0, 1<<40)
		if (err == nil) != ok {
			t.Errorf("%s: %v", in, err)
		}
	}
}
