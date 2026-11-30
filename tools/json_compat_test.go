package main

import (
	"strings"
	"testing"
)

func TestPreserveStandardJSON(t *testing.T) {
	const source = `package example
import (
	"encoding/json"
	"github.com/oapi-codegen/runtime"
)
// runtime.JSONMarshal in a comment must stay unchanged.
func convert(raw []byte, v any) ([]byte, error) {
	if err := runtime.JSONUnmarshal(raw, &v); err != nil { return nil, err }
	return runtime.JSONMarshal(v)
}`
	out, err := preserveStandardJSON(source)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"json.Unmarshal(raw, &v)", "json.Marshal(v)", "// runtime.JSONMarshal in a comment must stay unchanged."} {
		if !strings.Contains(out, want) {
			t.Errorf("generated output missing %q", want)
		}
	}
	if strings.Contains(out, `"github.com/oapi-codegen/runtime"`) {
		t.Fatal("runtime import remained")
	}
	for name, input := range map[string]string{
		"unexpected runtime method": strings.Replace(source, "runtime.JSONMarshal(v)", "runtime.Other(v)", 1),
		"aliased runtime":           strings.Replace(source, `"github.com/oapi-codegen/runtime"`, `other "github.com/oapi-codegen/runtime"`, 1),
		"missing json import":       strings.Replace(source, `"encoding/json"`, `"fmt"`, 1),
		"shadowed json":             strings.Replace(source, "func convert(raw []byte, v any)", "func convert(json int, raw []byte, v any)", 1),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := preserveStandardJSON(input); err == nil {
				t.Fatal("expected unsafe generated code to be rejected")
			}
		})
	}
}
