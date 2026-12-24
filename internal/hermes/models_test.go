package hermes

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestParseProviders(t *testing.T) {
	var raw any
	err := json.Unmarshal([]byte(`{"provider":"gemini","model":"g-2","providers":[
		{"slug":"nous","name":"Nous Portal","source":"hermes","authenticated":true,"models":["a/paid","b/free"],"unavailable_models":["a/paid"]},
		{"slug":"openai-api","name":"OpenAI API","source":"built-in","is_user_defined":false,"authenticated":true,"models":["o-1"]},
		{"slug":"alibaba-cn","name":"DashScope","source":"canonical","authenticated":true,"models":["q-1"]},
		{"slug":"llamacpp","name":"Local","source":"local-runtime","authenticated":true,"models":["l-1"]},
		{"slug":"custom:home","name":"家里的","source":"user-config","is_user_defined":true,"authenticated":true,"models":["h-1"]},
		{"slug":"locked","name":"全用不了","authenticated":true,"models":["x"],"unavailable_models":["x"]},
		{"slug":"anthropic","name":"Anthropic","authenticated":false,"models":["c"]},
		{"slug":"openrouter","name":"OpenRouter","authenticated":false,"models":[]},
		{"slug":"gemini","name":"Google","is_current":true,"models":[{"id":"g-1"},"g-2"]}]}`), &raw)
	if err != nil {
		t.Fatal(err)
	}
	want := []Provider{
		{ID: "gemini", Name: "Google", Models: []string{"g-1", "g-2"}, Current: true},
		{ID: "nous", Name: "Nous Portal", Models: []string{"b/free"}},
		{ID: "openai-api", Name: "OpenAI API", Models: []string{"o-1"}, Own: true},
		{ID: "alibaba-cn", Name: "DashScope", Models: []string{"q-1"}},
		{ID: "llamacpp", Name: "Local", Models: []string{"l-1"}, Own: true},
		{ID: "custom:home", Name: "家里的", Models: []string{"h-1"}, Own: true},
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

func TestMark(t *testing.T) {
	list := []Provider{{ID: "gemini", Current: true}, {ID: "nous"}, {ID: "custom:home", Own: true}, {ID: "openrouter"}}
	hidden := func(l []Provider) (out []string) {
		for _, p := range l {
			if p.Hidden {
				out = append(out, p.ID)
			}
		}
		return
	}
	for _, c := range []struct {
		name string
		list []Provider
		set  map[string]bool
		want []string
	}{
		{"默认只列正在用的和自己配的", list, nil, []string{"nous", "openrouter"}},
		{"打开一家、关掉自己加的", list, map[string]bool{"nous": true, "custom:home": false}, []string{"custom:home", "openrouter"}},
		{"正在用的关不掉", list, map[string]bool{"gemini": false}, []string{"nous", "openrouter"}},
		{"认不出正在用哪家就全列", list[1:], nil, nil},
	} {
		if got := hidden(Mark(c.list, c.set)); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s：不列的是 %v，应该是 %v", c.name, got, c.want)
		}
	}
	if len(hidden(list)) != 0 {
		t.Error("不该改动传进来的列表")
	}
}
