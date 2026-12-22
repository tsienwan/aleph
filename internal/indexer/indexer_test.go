package indexer

import "testing"

// TestSecure：索引填的是 https 时，它给的同一台主机的 http 下载地址要改回 https，别的主机的不动、也不能用。
func TestSecure(t *testing.T) {
	c := New("https://prowlarr.example.com", "k", Prowlarr)
	for in, want := range map[string]string{
		"http://prowlarr.example.com/1/download?apikey=k":  "https://prowlarr.example.com/1/download?apikey=k",
		"https://prowlarr.example.com/1/download?apikey=k": "https://prowlarr.example.com/1/download?apikey=k",
		"http://other.example.com/x":                       "http://other.example.com/x",
		"magnet:?xt=urn:btih:abc":                          "magnet:?xt=urn:btih:abc",
	} {
		if got := c.secure(in); got != want {
			t.Errorf("secure(%q) = %q，想要 %q", in, got, want)
		}
	}
	if c.usable("http://prowlarr.example.com/1") || c.usable("https://other.example.com/x") || !c.usable("https://prowlarr.example.com/1") {
		t.Error("只能用索引自己的 https 地址")
	}
	if lan := New("http://192.0.2.10:9696", "k", Prowlarr); lan.secure("http://192.0.2.10:9696/1") != "http://192.0.2.10:9696/1" || !lan.usable("http://192.0.2.10:9696/1") {
		t.Error("内网的 http 地址照旧")
	}
}
