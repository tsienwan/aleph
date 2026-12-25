package hermes

import (
	"crypto/rand"
	"net/http"
	"testing"

	"github.com/tsienwan/aleph/internal/httpx"
)

func TestBindNetwork(t *testing.T) {
	for _, test := range []struct {
		managed, base string
		direct        bool
	}{
		{"hostower", "http://10.0.0.2:8642", true},
		{"hostower", "https://bot.example.com", false},
		{"", "http://10.0.0.2:8642", false},
	} {
		t.Setenv("ALEPH_MANAGED_BY", test.managed)
		c := NewBot(test.base, rand.Text(), "demo")
		for _, client := range []*http.Client{c.hc, c.sc} {
			transport := client.Transport.(*http.Transport)
			if (transport.Proxy == nil) != test.direct || client.CheckRedirect == nil || transport.TLSHandshakeTimeout == 0 {
				t.Fatal("代理或保护设置不符合预期")
			}
		}
		if httpx.Stream().Transport.(*http.Transport).Proxy == nil {
			t.Fatal("不能更改其他服务的代理设置")
		}
	}
}
