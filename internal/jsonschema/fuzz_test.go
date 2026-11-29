package jsonschema

import (
	"encoding/json"
	"testing"
	"time"
)

func FuzzValidateToolArguments(f *testing.F) {
	for _, seed := range [][2]string{
		{`{"type":"object","properties":{"path":{"type":"string"},"limit":{"type":"integer","minimum":1}},"required":["path"]}`, `{"path":"a","limit":"3"}`},
		{`{"type":"object","properties":{"a":{"anyOf":[{"type":"number"},{"type":"boolean"}]}},"additionalProperties":false}`, `{"a":"true","b":1}`},
		{`{"$defs":{"n":{"type":"object","properties":{"next":{"$ref":"#/$defs/n"}}}},"$ref":"#/$defs/n"}`, `{"next":{"next":{"next":1}}}`},
		{`{"$ref":"#"}`, `{}`},
		{`{"type":"array","items":{"type":"string","pattern":"^[a-z]+$","format":"date-time"},"minItems":1,"uniqueItems":true}`, `["a","a"]`},
		{`{"oneOf":[{"const":1},{"enum":[1,"1",null]}],"not":{"type":"null"}}`, `"1"`},
		{`{"type":"object","patternProperties":{"^x-":{"type":"integer"}},"propertyNames":{"maxLength":4},"dependentRequired":{"a":["b"]}}`, `{"x-1":"2","a":0}`},
		{`true`, `{}`},
	} {
		f.Add(seed[0], seed[1])
	}
	f.Fuzz(func(t *testing.T, schema, arguments string) {
		if !json.Valid([]byte(schema)) || !json.Valid([]byte(arguments)) {
			return
		}
		started := time.Now()
		_, _ = ValidateToolArgumentsJSON("tool", Schema(schema), []byte(arguments), "")
		var value any
		if json.Unmarshal([]byte(arguments), &value) == nil {
			_, _ = Validate(Schema(schema), value)
		}
		if elapsed := time.Since(started); elapsed > 5*time.Second {
			t.Fatalf("validating %d bytes against a %d-byte schema took %s", len(arguments), len(schema), elapsed)
		}
	})
}
