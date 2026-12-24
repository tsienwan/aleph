package brain

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// roundTrip 让测试假装成某个域名后面的服务，不真的连出去。
type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// fake 返回一个客户端：请求都交给 h，发过的请求体按顺序记在 sent 里。
func fake(base, model string, h func(body map[string]any) (int, string)) (*Client, *[]map[string]any) {
	sent := &[]map[string]any{}
	c := New(base, "test-key", model)
	c.sc = &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		var body map[string]any
		b, _ := io.ReadAll(r.Body)
		json.Unmarshal(b, &body)
		*sent = append(*sent, body)
		code, text := h(body)
		rec := httptest.NewRecorder()
		rec.WriteHeader(code)
		io.WriteString(rec, text)
		return rec.Result(), nil
	})}
	return c, sent
}

const said = "data: {\"choices\":[{\"delta\":{\"content\":\"在\"}}]}\n\ndata: [DONE]\n\n"

func say(t *testing.T, c *Client) string {
	t.Helper()
	var out strings.Builder
	if _, err := c.Chat(context.Background(), "人设", []Msg{{Role: "user", Text: "在吗"}}, 100, func(s string) { out.WriteString(s) }); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

// OpenAI 的新模型不收 max_tokens，默认还会先想一阵：要用新的字段名，并且把思考关掉。
func TestOpenAIFields(t *testing.T) {
	for _, base := range []string{"https://api.openai.com/v1", "https://eu.api.openai.com/v1"} {
		c, sent := fake(base, "gpt-6-luna", func(b map[string]any) (int, string) {
			if _, ok := b["max_tokens"]; ok {
				return 400, `{"error":{"message":"Unsupported parameter: 'max_tokens' is not supported with this model. Use 'max_completion_tokens' instead."}}`
			}
			return 200, said
		})
		if got := say(t, c); got != "在" {
			t.Fatalf("%s 回了 %q", base, got)
		}
		if len(*sent) != 1 {
			t.Fatalf("%s 发了 %d 次，应该一次就对", base, len(*sent))
		}
		b := (*sent)[0]
		if b["max_completion_tokens"] != float64(100) || b["reasoning_effort"] != "none" {
			t.Fatalf("%s 的字段不对：%v", base, b)
		}
	}
}

// DeepSeek 默认会先想一阵：要关掉。它收 max_tokens，每一块都带着空的 usage。
func TestDeepSeek(t *testing.T) {
	c, sent := fake("https://api.deepseek.com", "deepseek-flash", func(map[string]any) (int, string) {
		return 200, "data: {\"choices\":[{\"delta\":{\"content\":\"在\"}}],\"usage\":null}\n\ndata: {\"choices\":[{\"delta\":{\"content\":\"\"},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":7,\"completion_tokens\":1}}\n\ndata: [DONE]\n\n"
	})
	use, err := c.Chat(context.Background(), "人设", []Msg{{Role: "user", Text: "在吗"}}, 100, func(string) {})
	if err != nil || use != (Usage{In: 7, Out: 1}) {
		t.Fatalf("用量 %v，错误 %v", use, err)
	}
	b := (*sent)[0]
	if th, _ := b["thinking"].(map[string]any); len(*sent) != 1 || th["type"] != "disabled" || b["max_tokens"] != float64(100) {
		t.Fatalf("字段不对：%v", b)
	}
}

// 域名里带着这几个字的别家，不当成 OpenAI。
func TestNotOpenAI(t *testing.T) {
	for _, base := range []string{"https://api.openai.com.example.com/v1", "https://myapi.openai.com/v1", "https://api.example.com/v1"} {
		c, sent := fake(base, "some-model", func(map[string]any) (int, string) { return 200, said })
		say(t, c)
		b := (*sent)[0]
		if b["max_tokens"] != float64(100) || b["max_completion_tokens"] != nil || b["reasoning_effort"] != nil {
			t.Fatalf("%s 的字段不对：%v", base, b)
		}
	}
}

// 别的接口背后也可能是 OpenAI 的模型：它说只收新的字段名时，换过去再试。
func TestSwapsTokenField(t *testing.T) {
	c, sent := fake("https://api.example.com/v1", "gpt-6-luna", func(b map[string]any) (int, string) {
		if _, ok := b["max_tokens"]; ok {
			return 400, `{"error":{"message":"Unsupported parameter: 'max_tokens'. Use 'max_completion_tokens' instead."}}`
		}
		return 200, said
	})
	if got := say(t, c); got != "在" || len(*sent) != 2 {
		t.Fatalf("回了 %q，发了 %d 次", got, len(*sent))
	}
	if b := (*sent)[1]; b["max_completion_tokens"] != float64(100) || b["max_tokens"] != nil {
		t.Fatalf("第二次的字段不对：%v", b)
	}
}

// 不认可选字段的（比如 OpenAI 上不会思考的旧模型）去掉再试，字数上限要留着。
func TestDropsOptional(t *testing.T) {
	for base, limit := range map[string]string{"https://api.openai.com/v1": "max_completion_tokens", "https://open.bigmodel.cn/api/paas/v4": "max_tokens"} {
		c, sent := fake(base, "old", func(b map[string]any) (int, string) {
			for _, k := range []string{"reasoning_effort", "thinking", "stream_options"} {
				if _, ok := b[k]; ok {
					return 400, `{"error":{"message":"Unrecognized request argument supplied: ` + k + `"}}`
				}
			}
			return 200, said
		})
		if got := say(t, c); got != "在" || len(*sent) != 2 {
			t.Fatalf("%s 回了 %q，发了 %d 次", base, got, len(*sent))
		}
		if b := (*sent)[1]; b[limit] != float64(100) {
			t.Fatalf("%s 重试时丢了字数上限：%v", base, b)
		}
	}
}
