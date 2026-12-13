package schema

import (
	"encoding/json"
	"strings"
	"testing"
)

type tailInner struct {
	N      int    `json:"n"`
	Hidden string `json:"-"`
	Plain  string
}

type tailSample struct {
	Name     string  `json:"name"`
	Ratio    float64 `json:"ratio,omitempty"`
	Count    int     `json:"count"`
	Flag     bool    `json:"flag"`
	Skipped  string  `json:"-"`
	Untagged string
	Anything chan int `json:"anything,omitempty"`
	Inline   struct {
		X string `json:"x"`
	} `json:"inline"`
	Nested tailInner              `json:"nested"`
	Again  tailInner              `json:"again"`
	List   []tailInner            `json:"list"`
	Free   map[string]interface{} `json:"free"`
}

func TestGenerateForEveryKindOfField(t *testing.T) {
	g := NewGenerator()
	s := g.Generate(&tailSample{}) // a pointer is followed
	data, err := s.ToJSON()
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatal(err)
	}
	props := out["properties"].(map[string]any)
	for name, typ := range map[string]string{"ratio": "number", "count": "integer", "flag": "boolean", "name": "string", "anything": "object", "inline": "object", "free": "object", "list": "array"} {
		if got := props[name].(map[string]any)["type"]; got != typ {
			t.Errorf("%s: %v, want %s", name, got, typ)
		}
	}
	if _, ok := props["Untagged"]; ok {
		t.Error("a field without a JSON tag is not in the schema")
	}
	if _, ok := props["-"]; ok {
		t.Error("a field tagged - is not in the schema")
	}
	// A type that is used twice is defined once and referred to.
	if props["again"].(map[string]any)["$ref"] != "#/definitions/tailInner" || props["nested"].(map[string]any)["$ref"] != "#/definitions/tailInner" {
		t.Errorf("references: %v %v", props["nested"], props["again"])
	}
	required := out["required"].([]any)
	if strings.Contains(strings.Join(anyStrings(required), ","), "ratio") {
		t.Errorf("an omitempty field is not required: %v", required)
	}
	if hasOmitempty("name") || hasOmitempty("name,omitempty") == false || hasOmitempty("name,string") {
		t.Error("hasOmitempty")
	}
}

func anyStrings(in []any) []string {
	out := make([]string, len(in))
	for i, v := range in {
		out[i] = v.(string)
	}
	return out
}
