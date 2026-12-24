package indexer

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
)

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

// TestCategories：两种接口给的分类都取出来，去掉重复的，不是数字的不认；没有分类也照样能搜。
func TestCategories(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/search" {
			w.Write([]byte(`[
				{"title":"Fog.Harbor.Letters.2021.1080p","size":1,"seeders":3,"magnetUrl":"magnet:?xt=urn:btih:a","categories":[{"id":2000,"name":"Movies","subCategories":[{"id":2040}]},{"id":2040,"name":"Movies/HD"},{"id":2000}]},
				{"title":"雾港来信","size":2,"seeders":2,"magnetUrl":"magnet:?xt=urn:btih:b","categories":[]},
				{"title":"群星渡口","size":3,"seeders":1,"magnetUrl":"magnet:?xt=urn:btih:c"}]`))
			return
		}
		w.Write([]byte(`<?xml version="1.0"?><rss xmlns:torznab="http://torznab.com/schemas/2015/feed"><channel>
			<item><title>Ferry.of.Stars.S01E07.1080p</title><size>1</size><category>5000</category><category>5040</category>
				<torznab:attr name="category" value="5040"/><torznab:attr name="category" value="100012"/><torznab:attr name="seeders" value="3"/>
				<torznab:attr name="magneturl" value="magnet:?xt=urn:btih:d"/></item>
			<item><title>纸鸢物语</title><size>2</size><category>TV &gt; Anime</category>
				<torznab:attr name="magneturl" value="magnet:?xt=urn:btih:e"/></item>
		</channel></rss>`))
	}))
	defer srv.Close()
	for kind, want := range map[string][][]int{
		Prowlarr: {{2000, 2040}, nil, nil},
		Torznab:  {{5000, 5040, 100012}, nil},
	} {
		items, err := New(srv.URL, "k", kind).Search(context.Background(), "x")
		if err != nil || len(items) != len(want) {
			t.Fatalf("%s：%v %v", kind, items, err)
		}
		for i, it := range items {
			if !slices.Equal(it.Cats, want[i]) {
				t.Errorf("%s 的 %s：分类 %v，想要 %v", kind, it.Title, it.Cats, want[i])
			}
		}
	}
}
