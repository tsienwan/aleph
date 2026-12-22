package hermes

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

// 应答审批时，Hermes 给了什么编号就带什么，没给的不带。
func TestApprove(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got = r.URL.Path + " " + string(b)
		w.Write([]byte("{}"))
	}))
	defer srv.Close()
	for _, c := range []struct {
		raw  map[string]any
		want string
	}{
		{map[string]any{"prompt_id": "p-1", "execution_generation": 3.0}, `{"choice":"deny","execution_generation":3,"request_id":"p-1"}`},
		{map[string]any{"request_id": "r-1"}, `{"choice":"deny","request_id":"r-1"}`},
		{map[string]any{}, `{"choice":"deny"}`},
	} {
		if err := New(srv.URL, "k").Approve(context.Background(), "run-1", PromptOf(Event{Raw: c.raw}), "deny"); err != nil {
			t.Fatal(err)
		}
		if got != "/v1/runs/run-1/approval "+c.want {
			t.Errorf("发出去的是 %s，应该是 %s", got, c.want)
		}
	}
}
