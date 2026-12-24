package server

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/tsienwan/aleph/internal/store"
)

// 点开一个人：生平、生日这些第一次点开时才去取，取过的存在人物库里，先给旧的，太旧了再在后台更新。
// 只认这部作品里有的人，所以这个接口不能拿来随便访问外面的网站。

const (
	maxBio   = 3000
	maxWorks = 12
	askLater = 10 * time.Minute // 没取到的，多久以后再试
)

// personWait 是第一次点开一个人时最多等多久。测试里会改短。
var personWait = 8 * time.Second

// bioLangs 是界面有的七种语言，生平只存这几种。
var bioLangs = []string{"zh-CN", "zh-TW", "en", "ja", "ko", "fr", "de"}

// fetchPerson 按编号取一个人的照片、生日和各种语言的生平。
func (a *lb) fetchPerson(ctx context.Context, ref, lang string) (p store.Person, err error) {
	source, id, _ := strings.Cut(ref, ":")
	texts := map[string]string{}
	switch source {
	case "tmdb":
		key := a.o.Store.Get().Meta.TMDBKey
		if key == "" {
			return p, errMetaNoKey
		}
		v := url.Values{"language": {tmdbLang(lang)}, "append_to_response": {"translations"}}
		h := tmdbAuth(key, v)
		var out struct {
			Biography    string    `json:"biography"`
			Birthday     string    `json:"birthday"`
			Deathday     string    `json:"deathday"`
			Place        string    `json:"place_of_birth"`
			ProfilePath  string    `json:"profile_path"`
			Translations tmdbTexts `json:"translations"`
		}
		if err = metaGet(ctx, "GET", tmdbAPI+"/person/"+id+"?"+v.Encode(), nil, h, &out); err != nil {
			return p, err
		}
		p = store.Person{Photo: tmdbPhoto(out.ProfilePath), Born: dayText(out.Birthday), Died: dayText(out.Deathday), Place: out.Place}
		if texts = out.Translations.texts(); len(texts) == 0 {
			texts[""] = out.Biography
		}
	case "bangumi":
		var out struct {
			Summary string    `json:"summary"`
			Year    int       `json:"birth_year"`
			Month   int       `json:"birth_mon"`
			Day     int       `json:"birth_day"`
			Images  bgmImages `json:"images"`
		}
		if err = metaGet(ctx, "GET", bgmAPI+"/v0/persons/"+id, nil, nil, &out); err != nil {
			return p, err
		}
		p.Photo = out.Images.best()
		switch { // 常有只填了月日的，没有年份就不写
		case out.Year > 0 && out.Month > 0 && out.Day > 0:
			p.Born = fmt.Sprintf("%04d-%02d-%02d", out.Year, out.Month, out.Day)
		case out.Year > 0:
			p.Born = fmt.Sprintf("%04d", out.Year)
		}
		texts[""] = out.Summary
	case "openlibrary":
		var out struct {
			Bio    json.RawMessage `json:"bio"`
			Born   string          `json:"birth_date"`
			Died   string          `json:"death_date"`
			Photos []int64         `json:"photos"`
		}
		if err = metaGet(ctx, "GET", olAPI+"/authors/"+id+".json", nil, nil, &out); err != nil {
			return p, err
		}
		p = store.Person{Photo: olPhoto(out.Photos), Born: out.Born, Died: out.Died} // 日期照原文，像“31 July 1965”
		texts[""] = olText(out.Bio)
	default:
		return p, errNotFound
	}
	p.Born, p.Died, p.Place = lineText(p.Born, 40), lineText(p.Died, 40), lineText(p.Place, 120)
	p.Bios = map[string]string{}
	for l, s := range texts {
		if s = bodyText(s, maxBio); s != "" && (l == "" || slices.Contains(bioLangs, l)) {
			p.Bios[l] = s
		}
	}
	if s, l := pickText(texts, lang); len(p.Bios) == 0 && s != "" { // 只有别的语言的：总比没有好
		p.Bios[l] = bodyText(s, maxBio)
	}
	return p, nil
}

// ask 在后台取一个人的生平存下来，返回取完时关上的通道；同一个人正在取时等同一次，刚失败过的先不试。
func (a *lb) ask(ref, lang string) <-chan struct{} {
	if ch := a.asks.now(ref); ch != nil {
		return ch
	}
	if a.asked.resting(ref) {
		return fetched
	}
	return a.asks.do(ref, func() {
		defer a.o.Infos.Fetching()()
		ctx, cancel := context.WithTimeout(context.Background(), imageTry)
		defer cancel()
		got, err := a.fetchPerson(ctx, ref, lang)
		if err != nil && metaStatus(err) != http.StatusNotFound {
			a.asked.until(ref, askLater)
			return
		}
		a.o.Infos.Learn(ref, func(p *store.Person) {
			p.Read = time.Now().UnixMilli()
			if err != nil {
				return // 网站上已经没有这个人了，以前存的留着
			}
			p.Born, p.Died, p.Place = got.Born, got.Died, got.Place
			if len(got.Bios) > 0 {
				p.Bios = got.Bios
			}
			if got.Photo != "" {
				p.Photo = got.Photo
			}
		})
	})
}

// worksOf 是库里有这个人的别的作品，新的在前。同一部放在两个库里的只列一次，不列 now 自己。
func (a *lb) worksOf(now store.Info, ref string) []Item {
	out := []Item{}
	if ref == "" {
		return out
	}
	libs := a.o.Store.Lumibox().Libraries
	seen := map[string]bool{now.Source + ":" + now.SourceID: true}
	list := a.o.Infos.WorksOf(ref)
	slices.SortStableFunc(list, func(x, y store.Info) int {
		return cmp.Or(cmp.Compare(y.Year, x.Year), cmp.Compare(x.Title, y.Title), cmp.Compare(x.Dir, y.Dir))
	})
	for _, w := range list {
		id := w.Source + ":" + w.SourceID
		if seen[id] || w.Gone != 0 || !libs.Has(w.Kind, w.Dir) || len(out) == maxWorks {
			continue
		}
		seen[id] = true
		it := Item{ID: w.Name, Dir: w.Dir, Kind: w.Kind, Title: w.Name, Subtitle: w.Year,
			Cover: "/api/v1/cover?" + url.Values{"kind": {w.Kind}, "dir": {w.Dir}, "name": {w.Name}, "v": {"0"}}.Encode()}
		a.decorate(&it)
		out = append(out, it)
	}
	return out
}

// metaPerson 返回一个人的介绍，和他在库里的别的作品。ref 是编号；老资料里没有编号的，交名字和职务，先把这部作品补全再找他。
func (a *lb) metaPerson(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Kind string `json:"kind"`
		Dir  string `json:"dir"`
		Name string `json:"name"`
		Ref  string `json:"ref"`
		Who  string `json:"who"`
		Job  string `json:"job"`
		Lang string `json:"lang"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	t, err := a.lookup(r.Context(), in.Kind, in.Dir, in.Name)
	if err != nil {
		a.notFoundOrFail(w, err)
		return
	}
	if a.o.Infos == nil {
		a.notFoundOrFail(w, errNotFound)
		return
	}
	find := func() (it store.Info, p store.Shown, ok bool) {
		it, _ = a.o.Infos.Get(t.kind, t.dir, t.e.Name)
		cast, _ := a.o.Infos.Cast(it)
		for _, c := range cast {
			if in.Ref != "" && c.Ref == in.Ref || in.Ref == "" && c.Name == in.Who && c.Job == in.Job && (!ok || p.Ref == "") {
				p, ok = c, true
			}
		}
		return it, p, ok
	}
	it, p, ok := find()
	if !ok {
		a.notFoundOrFail(w, errNotFound)
		return
	}
	filled := true
	if p.Ref == "" && p.Job != "character" {
		if list, err := a.parts(r.Context(), t); err == nil {
			waitFor(r.Context(), a.fill(t, list, in.Lang, false), personWait)
		}
		if now, q, ok := find(); ok {
			it, p = now, q
		}
		filled = it.Filled != 0
	}
	state := "ok"
	who := store.Person{Bios: map[string]string{"": p.About}} // 角色的介绍在作品里
	source := it.Source
	if p.Ref != "" {
		source, _, _ = strings.Cut(p.Ref, ":")
		who, _ = a.o.Infos.Person(p.Ref)
		if time.Since(time.UnixMilli(who.Read)) > infoOld {
			ch := a.ask(p.Ref, in.Lang)
			if who.Read == 0 {
				waitFor(r.Context(), ch, personWait)
				who, _ = a.o.Infos.Person(p.Ref)
			}
		}
		filled = who.Read != 0
		_, p, _ = find() // 照片可能刚补上
	}
	if !filled {
		if state = "down"; source == "tmdb" && a.o.Store.Get().Meta.TMDBKey == "" {
			state = "no_key"
		}
	}
	about, lang := pickText(who.Bios, in.Lang)
	writeJSON(w, http.StatusOK, map[string]any{"state": state, "ref": p.Ref, "name": p.Name, "photo": imageURL(p.File), "born": who.Born, "died": who.Died, "place": who.Place,
		"about": about, "about_lang": lang, "source": source, "works": a.worksOf(it, p.Ref)})
}
