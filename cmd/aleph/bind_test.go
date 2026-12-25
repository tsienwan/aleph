package main

import (
	"context"
	"crypto/rand"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tsienwan/aleph/internal/hermes"
	"github.com/tsienwan/aleph/internal/store"
)

func testBind() (bindRequest, hermes.LinkDirectory) {
	id := store.NewID() + store.NewID()
	suffix := "-hw-ab-" + id[:20]
	r := bindRequest{ID: id, Key: rand.Text(), Base: "http://bot" + suffix + ":8642", Callback: "http://library" + suffix + ":8660"}
	return r, hermes.LinkDirectory{Instance: store.NewID() + store.NewID(), Binding: id, URL: r.Callback + "/agent-resources"}
}

func TestBindRoutes(t *testing.T) {
	r, _ := testBind()
	base, callback := r.Base, r.Callback
	tunnel := "http://" + netip.AddrFrom4([4]byte{100, 64, 1, 1}).String() + ":8642"
	secure := "https://library.example.com"
	for _, pair := range [][2]string{
		{base, callback}, {base, secure}, {tunnel, secure}, {tunnel, "http://10.0.0.2:8660"},
		{"https://bot.example.com:8443", secure},
	} {
		r.Base, r.Callback = pair[0], pair[1]
		if !r.valid() {
			t.Errorf("误拒绝 %v", pair)
		}
	}
	for _, pair := range [][2]string{
		{base, strings.Replace(callback, "library", "bot", 1)},
		{base, strings.Replace(callback, r.ID[:20], store.NewID(), 1)},
		{base, callback + "0"}, {base, "http://10.0.0.2:8660"}, {tunnel, callback},
		{base, "http://library:8660"}, {base, "http://127.0.0.1:8660"},
		{"http://bot.example.com:8642", secure}, {"http://192.0.2.1:8642", secure},
		{base, "https://[library.example.com]"}, {base, "https://127.0.0.1"}, {base, "https://127.1"},
		{base, "https://other.localhost"}, {base, "https://user@library.example.com"},
		{base, secure + "?"}, {base, secure + "#"}, {base, secure + "/"}, {base, secure + ":0443"}, {base, secure + ":65536"},
	} {
		r.Base, r.Callback = pair[0], pair[1]
		if r.valid() {
			t.Errorf("不可接受 %v", pair)
		}
	}
	if _, err := hermes.CleanURL(base); err == nil {
		t.Fatal("容器别名不适用于手工设置")
	}
	r.Base, r.Callback = base, callback
	for _, key := range []string{"", rand.Text()[:15], rand.Text() + "\nextra", strings.Repeat("x", 513)} {
		if r.send(strings.NewReader(key)) != bindInvalid {
			t.Fatal("接受了错误的标准输入")
		}
	}
	r.ID = "bad"
	if r.valid() {
		t.Fatal("编号过短")
	}
}

func TestBindLifecycle(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	st.DisableHosts()
	r, d := testBind()
	probe := func(ctx context.Context, base, key string) (hermes.LinkDirectory, error) {
		if base != r.Base || key != r.Key {
			t.Fatal("给错误目标发了密钥")
		}
		return d, nil
	}
	check := r
	check.Check = true
	if check.apply(t.Context(), st, nil) != bindReady || st.Hermes().URL != "" {
		t.Fatal("预检不应写入设置")
	}
	d.Binding = ""
	if r.apply(t.Context(), st, probe) != bindConflict {
		t.Fatal("未核对插件绑定编号")
	}
	d.Binding = r.ID
	d.URL += "x"
	if r.apply(t.Context(), st, probe) != bindConflict || st.Hermes().URL != "" {
		t.Fatal("不应接管不同回连地址")
	}
	d.URL = r.Callback + "/agent-resources"
	if r.apply(t.Context(), st, probe) != bindBound || check.apply(t.Context(), st, nil) != bindBound {
		t.Fatal("无法绑定")
	}
	b, err := os.ReadFile(filepath.Join(dir, "config.json"))
	if err != nil || strings.Contains(string(b), r.Key) {
		t.Fatal("密钥不能明文保存")
	}
	st, err = store.Open(dir, "")
	if err != nil || st.Hermes().Key != r.Key || st.Get().HermesBinding.Instance != d.Instance || r.apply(t.Context(), st, probe) != bindBound {
		t.Fatal("重启后应保持绑定，重复操作成功")
	}
	d.Instance = store.NewID() + store.NewID()
	if r.apply(t.Context(), st, probe) != bindConflict {
		t.Fatal("不能自动接管重建后身份不同的实例")
	}
	other, _ := testBind()
	other.Check = true
	if other.apply(t.Context(), st, nil) != bindConflict {
		t.Fatal("不应允许换绑")
	}
	unbind := bindRequest{ID: r.ID, Unbind: true}
	for range 2 {
		if unbind.apply(t.Context(), st, nil) != bindUnbound || st.Hermes().URL != "" || st.Get().HermesBinding.ID != "" {
			t.Fatal("离线解除不幂等")
		}
	}
}

func TestBindExisting(t *testing.T) {
	st, err := store.Open(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	r, d := testBind()
	r.Existing = true
	r.Base = "https://bot.example.com"
	r.Callback = "https://library.example.com"
	d.URL = r.Callback + "/agent-resources"
	for _, h := range []store.Hermes{
		{}, {URL: "https://other.example.com", Key: r.Key}, {URL: r.Base, Key: rand.Text()},
	} {
		if err := st.SetHermes(h); err != nil {
			t.Fatal(err)
		}
		for _, check := range []bool{true, false} {
			r.Check = check
			if r.apply(t.Context(), st, nil) != bindConflict {
				t.Fatal("手填地址未在本机验证，不能对外发送凭据")
			}
		}
	}
	if err := st.SetHermes(store.Hermes{URL: r.Base, Key: r.Key}); err != nil {
		t.Fatal(err)
	}
	r.Check = true
	if r.apply(t.Context(), st, nil) != bindReady {
		t.Fatal("应允许完全匹配的手填连接")
	}
	r.Check = false
	if r.apply(t.Context(), st, func(context.Context, string, string) (hermes.LinkDirectory, error) { return d, nil }) != bindBound ||
		!st.Get().HermesBinding.Manual {
		t.Fatal("手动连接的来源不能改变")
	}
}

func TestBindManualAndConcurrentChanges(t *testing.T) {
	st, err := store.Open(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	r, d := testBind()
	old := store.Hermes{URL: "https://bot.example.com", Key: r.Key, Host: "web-1"}
	if st.SetHermes(old) != nil || st.SetHermesProvider("demo", true) != nil {
		t.Fatal("设置手动连接失败")
	}
	check := r
	check.Check = true
	check.Key = rand.Text()
	if check.apply(t.Context(), st, nil) != bindConflict {
		t.Fatal("不能接管不同密钥的连接")
	}
	another := true
	probe := func(_ context.Context, url, key string) (hermes.LinkDirectory, error) {
		got := d
		if url == old.URL && another {
			got.Instance = store.NewID() + store.NewID()
		}
		return got, nil
	}
	if r.apply(t.Context(), st, probe) != bindConflict {
		t.Fatal("相同密钥不足以证明是同一实例")
	}
	another = false
	if r.apply(t.Context(), st, probe) != bindBound || st.Hermes() != old || !st.Get().HermesBinding.Manual {
		t.Fatal("应保留旧地址和合并设置")
	}
	unbind := bindRequest{Unbind: true, ID: r.ID}
	if unbind.apply(t.Context(), st, nil) != bindUnbound || st.Hermes() != old || !st.HermesProviders()["demo"] {
		t.Fatal("解除不应更改手动设置")
	}
	changed := store.Hermes{URL: "https://other.example.com", Key: rand.Text()}
	result := r.apply(t.Context(), st, func(context.Context, string, string) (hermes.LinkDirectory, error) {
		if err := st.SetHermes(changed); err != nil {
			t.Fatal(err)
		}
		return d, nil
	})
	if result != bindConflict || st.Hermes() != changed || st.Get().HermesBinding.ID != "" {
		t.Fatal("不能覆盖探测期间的更改")
	}
	if st.SetHermes(old) != nil || r.apply(t.Context(), st, probe) != bindBound || st.SetHermes(changed) != nil ||
		unbind.apply(t.Context(), st, nil) != bindUnbound || st.Hermes() != changed {
		t.Fatal("解除不能删除新的手动连接")
	}
}

func TestBindPreservesGrants(t *testing.T) {
	r, d := testBind()
	check := r
	check.Check = true
	direct := store.ResourceTarget{Kind: "plugin", Host: "direct", Instance: d.Instance}
	for _, pending := range []bool{false, true} {
		st, err := store.Open(t.TempDir(), "")
		if err != nil {
			t.Fatal(err)
		}
		grant := func(next *store.State) {
			if pending {
				next.LinkPending = []store.LinkOperation{{Target: direct}}
			} else {
				next.AgentRes.Grants = []store.ResourceGrant{{ID: store.NewID(), Target: direct}}
			}
		}
		if st.Update(grant) != nil || check.apply(t.Context(), st, nil) != bindInUse {
			t.Fatal("旧授权或待清理的操作不应换路")
		}
		st, err = store.Open(t.TempDir(), "")
		if err != nil {
			t.Fatal(err)
		}
		if r.apply(t.Context(), st, func(context.Context, string, string) (hermes.LinkDirectory, error) { return d, nil }) != bindBound || st.Update(grant) != nil {
			t.Fatal("无法创建绑定测试数据")
		}
		unbind := bindRequest{Check: true, Unbind: true, ID: r.ID}
		if unbind.apply(t.Context(), st, nil) != bindInUse || st.SetHermes(store.Hermes{}) != store.ErrHermesInUse {
			t.Fatal("未保护关联中的授权")
		}
		unbind.Check = false
		if unbind.apply(t.Context(), st, nil) != bindInUse || st.Hermes().URL == "" {
			t.Fatal("不应解除")
		}
	}
}
