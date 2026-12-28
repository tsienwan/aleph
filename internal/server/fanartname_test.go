package server

import (
	"errors"
	"strings"
	"testing"

	"github.com/tsienwan/aleph/internal/lumibox"
)

func TestFanartName(t *testing.T) {
	for _, tt := range []struct {
		e           lumibox.Entry
		ctype, want string
	}{
		{lumibox.Entry{Name: "雾港", IsDir: true}, "image/jpeg", "fanart.jpg"},
		{lumibox.Entry{Name: "雾港 (2023).4K.MKV"}, "image/webp", "雾港 (2023).4K-fanart.webp"},
		{lumibox.Entry{Name: "雾港.mp4"}, "image/png", "雾港-fanart.png"},
		{lumibox.Entry{Name: "雾港.mp4"}, "image/svg+xml", ""},
		{lumibox.Entry{Name: "雾港.jpg"}, "image/jpeg", ""},
		{lumibox.Entry{Name: "雾港/../别处", IsDir: true}, "image/jpeg", ""},
		{lumibox.Entry{Name: "雾港\r\n.mp4"}, "image/jpeg", ""},
		{lumibox.Entry{Name: ".mp4"}, "image/jpeg", ""},
		{lumibox.Entry{Name: strings.Repeat("星", 82) + ".mkv"}, "image/jpeg", ""},
	} {
		if got := fanartName(tt.e, tt.ctype); got != tt.want {
			t.Errorf("%q %s：横图名 %q，应为 %q", tt.e.Name, tt.ctype, got, tt.want)
		}
	}
}

func TestFindFanart(t *testing.T) {
	dir := lumibox.Entry{Name: "雾港", IsDir: true}
	movie := lumibox.Entry{Name: "雾港.mkv"}
	entries := []lumibox.Entry{
		{Name: "雾港-poster.jpg"}, {Name: "别的影片-fanart.png"}, {Name: "雾港.jpg"},
		{Name: "雾港-fanart.jpg", IsDir: true}, {Name: "../雾港-fanart.jpg"}, {Name: "雾港-fanart.svg"},
		{Name: "雾港来信-fanart.jpg"}, {Name: "雾港 (2022)-fanart.jpg"},
	}
	check := func(e lumibox.Entry, want string) {
		t.Helper()
		got, ok := findFanart(entries, e)
		if ok != (want != "") || got.Name != want {
			t.Errorf("%s：找到 %q，应为 %q", e.Name, got.Name, want)
		}
	}
	check(dir, "")
	check(movie, "")
	entries = append(entries, lumibox.Entry{Name: "雾港-Backdrop.WebP"})
	check(dir, "雾港-Backdrop.WebP")
	check(movie, "雾港-Backdrop.WebP")
	entries = append(entries, lumibox.Entry{Name: "BACKDROP.JPEG"}, lumibox.Entry{Name: "FANART.JPG"})
	check(dir, "FANART.JPG")
	check(movie, "雾港-Backdrop.WebP")
	entries = append(entries, lumibox.Entry{Name: "雾港-FANART.PNG"}, lumibox.Entry{Name: "雾港.mp4"}, lumibox.Entry{Name: "雾港.txt"})
	check(movie, "雾港-FANART.PNG")
	entries = append(entries, lumibox.Entry{Name: "雾港-fanart.mkv"})
	check(movie, "")
	if !fanartConflict(entries, movie) {
		t.Fatal("散片横图与另一部电影的海报重名")
	}
}

func TestFanartSeparatePoster(t *testing.T) {
	_, h := newTree(t, map[string][]string{
		"/影视/雾港": {"fanart.jpg", "雾港-backdrop.jpg"},
		"/影视/归航": {"fanart.jpg", "poster.png"},
	})
	a := newLB(Options{Store: h.st})
	cfg := h.st.Lumibox()
	c := lumibox.New(cfg.URL, cfg.Token)
	cover := func(kind, name string) (coverRef, error) {
		return a.resolveCover(t.Context(), c, kind, "/影视", nil, lumibox.Entry{Name: name, IsDir: true})
	}
	if ref, err := cover("video", "雾港"); !errors.Is(err, errNoCover) || ref.file != "" {
		t.Fatalf("横图不能顶替海报：%+v %v", ref, err)
	}
	if ref, err := cover("video", "归航"); err != nil || ref.file != "/影视/归航/poster.png" {
		t.Fatalf("已有海报：%+v %v", ref, err)
	}
	if ref, err := cover("comic", "雾港"); err != nil || ref.file != "/影视/雾港/fanart.jpg" {
		t.Fatalf("不能改动漫画的封面规则：%+v %v", ref, err)
	}
}
