package hermes

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestParseProviders(t *testing.T) {
	var raw any
	err := json.Unmarshal([]byte(`{"provider":"gemini","model":"g-2","providers":[
		{"slug":"nous","name":"Nous Portal","authenticated":true,"models":["a/paid","b/free"],"unavailable_models":["a/paid"]},
		{"slug":"locked","name":"全用不了","authenticated":true,"models":["x"],"unavailable_models":["x"]},
		{"slug":"anthropic","name":"Anthropic","authenticated":false,"models":["c"]},
		{"slug":"openrouter","name":"OpenRouter","authenticated":false,"models":[]},
		{"slug":"gemini","name":"Google","is_current":true,"models":[{"id":"g-1"},"g-2"]}]}`), &raw)
	if err != nil {
		t.Fatal(err)
	}
	want := []Provider{
		{ID: "gemini", Name: "Google", Models: []string{"g-1", "g-2"}},
		{ID: "nous", Name: "Nous Portal", Models: []string{"b/free"}},
	}
	if got := parseProviders(raw); !reflect.DeepEqual(got, want) {
		t.Fatalf("得到 %+v", got)
	}
	// 没有这些标记的列表照旧全列
	json.Unmarshal([]byte(`[{"id":"p","models":["m"]}]`), &raw)
	if got := parseProviders(raw); len(got) != 1 || got[0].Models[0] != "m" {
		t.Fatalf("得到 %+v", got)
	}
}
