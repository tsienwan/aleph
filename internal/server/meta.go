package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/tsienwan/aleph/internal/lumibox"
	"github.com/tsienwan/aleph/internal/store"
)

// 联网查封面和简介：从 TMDB（影视，要所有者自己的 API 密钥）、Bangumi（动画、漫画、书，不要密钥）、
// Open Library（书，不要密钥）搜索，由所有者在详情页上选定一条。选定后 Aleph 按来源和编号重新取一次资料、
// 下载封面，存在自己的数据目录里；Lumibox 令牌能写时，封面再写一份放在作品旁边（见 saveCoverBeside），
// 以后换了设备、清了 Aleph 的数据，或者用别的播放器，都不用再联网下载。简介和演职人员只存在 Aleph 里。
// 浏览器只拿到 Aleph 转发的图片，不直接访问这些网站。

// 这几个地址在测试里会换成本地的假服务。
var (
	tmdbAPI   = "https://api.themoviedb.org/3"
	tmdbImage = "https://image.tmdb.org/t/p/"
	bgmAPI    = "https://api.bgm.tv"
	olAPI     = "https://openlibrary.org"
	olCovers  = "https://covers.openlibrary.org"
	// imageHosts 是允许下载封面的主机（包括跳转之后的）；以点开头的表示这个域名下的所有主机。
	imageHosts = []string{"image.tmdb.org", "lain.bgm.tv", "covers.openlibrary.org", ".archive.org"}
)

const (
	maxMetaImage   = 8 << 20
	maxPhoto       = 2 << 20
	maxMetaJSON    = 2 << 20
	maxMetaResults = 12
	metaUA         = "Aleph-media-library/1.0"
)

var (
	errMetaNoKey = errors.New("还没有填 TMDB 的 API 密钥")
	tmdbIDRe     = regexp.MustCompile(`^(movie|tv):[0-9]{1,12}$`)
	bgmIDRe      = regexp.MustCompile(`^[0-9]{1,12}$`)
	olIDRe       = regexp.MustCompile(`^/works/OL[0-9]{1,12}W$`)
	olAuthorRe   = regexp.MustCompile(`^/authors/OL[0-9]{1,12}A$`)
)

// metaClient 访问这几个资料网站：有超时，跳转只能跳到允许的图片主机。
var metaClient = &http.Client{
	Timeout: 20 * time.Second,
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 3 || !imageHostOK(req.URL) {
			return errors.New("跳到了不认识的地址")
		}
		return nil
	},
}

func imageHostOK(u *url.URL) bool {
	if u.Scheme != "https" && !testMeta {
		return false
	}
	h := strings.ToLower(u.Hostname())
	for _, want := range imageHosts {
		if h == want || (strings.HasPrefix(want, ".") && strings.HasSuffix(h, want)) {
			return true
		}
	}
	return false
}

// testMeta 在测试里为真：允许假服务用 http。
var testMeta = false

// metaResult 是搜索结果里的一条。Poster 是 Aleph 转发的图片地址。
type metaResult struct {
	Source   string `json:"source"`
	ID       string `json:"id"`
	Title    string `json:"title"`
	Original string `json:"original"`
	Year     string `json:"year"`
	Overview string `json:"overview"`
	Poster   string `json:"poster"`
	poster   string // 原始的图片地址
	// 下面这些只在选定之后取详细资料时才有。
	genres  []string
	rating  float64
	tagline string
	people  []metaPerson
}

// metaPerson 是资料网站上的一位演职人员；photo 是原始的照片地址。
type metaPerson struct {
	name, role, job, photo string
}

// 演职人员最多取几位：主创（导演、作者这类）和演员（角色）分开数。
const (
	maxCrew = 4
	maxCast = 12
)

// addPerson 加一位演职人员；同一个人担任多个职务时只留第一次。
func addPerson(list []metaPerson, p metaPerson) []metaPerson {
	p.name, p.role = clipText(p.name, 80), clipText(p.role, 80)
	if p.name == "" {
		return list
	}
	for _, q := range list {
		if q.name == p.name && q.job != "" && p.job != "" {
			return list
		}
	}
	return append(list, p)
}

// httpsURL 把资料网站给的 http 图片地址换成 https（测试里的假服务除外）。
func httpsURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || raw == "" {
		return ""
	}
	if u.Scheme == "http" && !testMeta {
		u.Scheme = "https"
	}
	return u.String()
}

type metaError struct{ msg string }

func (e *metaError) Error() string { return e.msg }

func metaGet(ctx context.Context, method, u string, body any, header http.Header, out any) error {
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, rd)
	if err != nil {
		return err
	}
	for k, v := range header {
		req.Header[k] = v
	}
	req.Header.Set("User-Agent", metaUA)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := metaClient.Do(req)
	if err != nil {
		return &metaError{"连不上资料网站：" + req.URL.Host}
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusUnauthorized {
		return &metaError{"资料网站不认这个 API 密钥"}
	}
	if res.StatusCode == http.StatusNotFound {
		return &metaError{"资料网站上没有这一条"}
	}
	if res.StatusCode/100 != 2 {
		return &metaError{fmt.Sprintf("资料网站返回了 %d", res.StatusCode)}
	}
	return json.NewDecoder(io.LimitReader(res.Body, maxMetaJSON)).Decode(out)
}

// tmdbAuth 把密钥放进请求：v4 的读令牌（很长，eyJ 开头）放在头里，v3 的 API 密钥放在参数里。
func tmdbAuth(key string, q url.Values) http.Header {
	if strings.HasPrefix(key, "eyJ") {
		return http.Header{"Authorization": {"Bearer " + key}}
	}
	q.Set("api_key", key)
	return nil
}

// tmdbLang 把界面语言换成 TMDB 认的语言代码；没传（老页面）按简体中文。
func tmdbLang(lang string) string {
	switch lang {
	case "", "zh":
		return "zh-CN"
	case "zh-TW":
		return "zh-TW"
	case "ja":
		return "ja-JP"
	case "ko":
		return "ko-KR"
	case "fr":
		return "fr-FR"
	case "de":
		return "de-DE"
	}
	return "en-US"
}

func year(date string) string {
	if len(date) >= 4 {
		return date[:4]
	}
	return ""
}

func clipText(s string, n int) string {
	s = strings.TrimSpace(strings.ReplaceAll(s, "\r\n", "\n"))
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

type tmdbItem struct {
	ID            int64   `json:"id"`
	MediaType     string  `json:"media_type"`
	Title         string  `json:"title"`
	Name          string  `json:"name"`
	OriginalTitle string  `json:"original_title"`
	OriginalName  string  `json:"original_name"`
	ReleaseDate   string  `json:"release_date"`
	FirstAirDate  string  `json:"first_air_date"`
	Overview      string  `json:"overview"`
	PosterPath    string  `json:"poster_path"`
	Tagline       string  `json:"tagline"`
	VoteAverage   float64 `json:"vote_average"`
	Genres        []struct {
		Name string `json:"name"`
	} `json:"genres"`
	CreatedBy []tmdbPerson `json:"created_by"`
	Credits   struct {
		Cast []tmdbPerson `json:"cast"`
		Crew []tmdbPerson `json:"crew"`
	} `json:"credits"`
}

type tmdbPerson struct {
	Name        string `json:"name"`
	Character   string `json:"character"`
	Job         string `json:"job"`
	ProfilePath string `json:"profile_path"`
}

func tmdbPhoto(p string) string {
	if p == "" || !strings.HasPrefix(p, "/") || strings.Contains(p, "..") {
		return ""
	}
	return tmdbImage + "w185" + p
}

func (t tmdbItem) result(mediaType string) metaResult {
	r := metaResult{Source: "tmdb", ID: mediaType + ":" + strconv.FormatInt(t.ID, 10), Title: t.Title, Original: t.OriginalTitle, Year: year(t.ReleaseDate), Overview: t.Overview}
	if mediaType == "tv" {
		r.Title, r.Original, r.Year = t.Name, t.OriginalName, year(t.FirstAirDate)
	}
	if t.PosterPath != "" && strings.HasPrefix(t.PosterPath, "/") && !strings.Contains(t.PosterPath, "..") {
		r.poster = tmdbImage + "w500" + t.PosterPath
	}
	return r
}

func tmdbSearch(ctx context.Context, key, q, lang string) ([]metaResult, error) {
	if key == "" {
		return nil, errMetaNoKey
	}
	v := url.Values{"query": {q}, "language": {tmdbLang(lang)}, "include_adult": {"false"}}
	h := tmdbAuth(key, v)
	var out struct {
		Results []tmdbItem `json:"results"`
	}
	if err := metaGet(ctx, "GET", tmdbAPI+"/search/multi?"+v.Encode(), nil, h, &out); err != nil {
		return nil, err
	}
	list := []metaResult{}
	for _, it := range out.Results {
		if it.MediaType == "movie" || it.MediaType == "tv" {
			list = append(list, it.result(it.MediaType))
		}
	}
	return list, nil
}

func tmdbDetail(ctx context.Context, key, id, lang string) (metaResult, error) {
	if key == "" {
		return metaResult{}, errMetaNoKey
	}
	typ, num, _ := strings.Cut(id, ":")
	v := url.Values{"language": {tmdbLang(lang)}, "append_to_response": {"credits"}}
	h := tmdbAuth(key, v)
	var it tmdbItem
	if err := metaGet(ctx, "GET", tmdbAPI+"/"+typ+"/"+num+"?"+v.Encode(), nil, h, &it); err != nil {
		return metaResult{}, err
	}
	r := it.result(typ)
	r.tagline, r.rating = it.Tagline, it.VoteAverage
	for _, g := range it.Genres {
		if len(r.genres) < 4 && g.Name != "" {
			r.genres = append(r.genres, clipText(g.Name, 20))
		}
	}
	crew := 0
	for _, p := range it.CreatedBy {
		if crew < maxCrew {
			r.people, crew = addPerson(r.people, metaPerson{name: p.Name, job: "creator", photo: tmdbPhoto(p.ProfilePath)}), crew+1
		}
	}
	for _, p := range it.Credits.Crew {
		if p.Job == "Director" && crew < maxCrew {
			r.people, crew = addPerson(r.people, metaPerson{name: p.Name, job: "director", photo: tmdbPhoto(p.ProfilePath)}), crew+1
		}
	}
	for i, p := range it.Credits.Cast {
		if i >= maxCast {
			break
		}
		r.people = addPerson(r.people, metaPerson{name: p.Name, role: p.Character, photo: tmdbPhoto(p.ProfilePath)})
	}
	return r, nil
}

type bgmSubject struct {
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	NameCN  string `json:"name_cn"`
	Summary string `json:"summary"`
	Date    string `json:"date"`
	Images  struct {
		Large  string `json:"large"`
		Common string `json:"common"`
	} `json:"images"`
	Rating struct {
		Score float64 `json:"score"`
	} `json:"rating"`
	Tags []struct {
		Name string `json:"name"`
	} `json:"tags"`
	MetaTags []string `json:"meta_tags"` // Bangumi 官方的分类（科幻、冒险这类）；tags 是用户打的标签，常有人名
}

// bgmImages 是 Bangumi 人物和角色的照片；grid 是裁好的小方形头像。
type bgmImages struct {
	Medium string `json:"medium"`
	Grid   string `json:"grid"`
}

func (i bgmImages) best() string {
	if i.Medium != "" {
		return httpsURL(i.Medium)
	}
	return httpsURL(i.Grid)
}

// bgmJobs 把 Bangumi 的职务换成代号，按显示的先后排；不在这里的职务不显示。
var bgmJobs = []struct{ relation, job string }{
	{"导演", "director"}, {"原作", "original"}, {"作者", "author"}, {"系列构成", "script"}, {"脚本", "script"},
	{"人物设定", "character_design"}, {"插图", "illustration"}, {"音乐", "music"},
}

func (s bgmSubject) result(lang string) metaResult {
	r := metaResult{Source: "bangumi", ID: strconv.FormatInt(s.ID, 10), Title: s.Name, Year: year(s.Date), Overview: s.Summary}
	if s.NameCN != "" && (lang == "" || strings.HasPrefix(lang, "zh")) { // 中文名只给用中文界面的人；别的语言看原名
		r.Title, r.Original = s.NameCN, s.Name
	}
	img := s.Images.Large
	if img == "" {
		img = s.Images.Common
	}
	r.poster = httpsURL(img)
	return r
}

// bgmTypes 是每类媒体在 Bangumi 里对应的条目类型：1 书籍、2 动画、6 三次元。
var bgmTypes = map[string][]int{"video": {2, 6}, "comic": {1}, "novel": {1}}

func bgmSearch(ctx context.Context, kind, q, lang string) ([]metaResult, error) {
	var out struct {
		Data []bgmSubject `json:"data"`
	}
	body := map[string]any{"keyword": q, "filter": map[string]any{"type": bgmTypes[kind], "nsfw": false}}
	if err := metaGet(ctx, "POST", bgmAPI+"/v0/search/subjects?limit="+strconv.Itoa(maxMetaResults), body, nil, &out); err != nil {
		return nil, err
	}
	list := []metaResult{}
	for _, s := range out.Data {
		list = append(list, s.result(lang))
	}
	return list, nil
}

func bgmDetail(ctx context.Context, id, lang string) (metaResult, error) {
	var s bgmSubject
	if err := metaGet(ctx, "GET", bgmAPI+"/v0/subjects/"+id, nil, nil, &s); err != nil {
		return metaResult{}, err
	}
	r := s.result(lang)
	r.rating = s.Rating.Score
	// 演职人员在另外两个接口里；取不到不影响别的资料。
	var persons []struct {
		Name     string    `json:"name"`
		Relation string    `json:"relation"`
		Images   bgmImages `json:"images"`
	}
	if metaGet(ctx, "GET", bgmAPI+"/v0/subjects/"+id+"/persons", nil, nil, &persons) == nil {
		crew := 0
		for _, j := range bgmJobs {
			for _, p := range persons {
				if p.Relation == j.relation && crew < maxCrew {
					before := len(r.people)
					r.people = addPerson(r.people, metaPerson{name: p.Name, job: j.job, photo: p.Images.best()})
					if len(r.people) > before {
						crew++
					}
				}
			}
		}
	}
	var chars []struct {
		Name     string    `json:"name"`
		Relation string    `json:"relation"`
		Images   bgmImages `json:"images"`
		Actors   []struct {
			Name   string    `json:"name"`
			Images bgmImages `json:"images"`
		} `json:"actors"`
	}
	if metaGet(ctx, "GET", bgmAPI+"/v0/subjects/"+id+"/characters", nil, nil, &chars) == nil {
		cast := 0
		for _, main := range []bool{true, false} {
			for _, c := range chars {
				if (c.Relation == "主角") != main || cast >= maxCast {
					continue
				}
				if len(c.Actors) > 0 {
					// 有配音或演员时显示演员本人和他演的角色，和影视一样
					r.people = addPerson(r.people, metaPerson{name: c.Actors[0].Name, role: c.Name, photo: c.Actors[0].Images.best()})
				} else {
					r.people = addPerson(r.people, metaPerson{name: c.Name, job: "character", photo: c.Images.best()})
				}
				cast++
			}
		}
	}
	r.genres = bgmGenres(s, r.people)
	return r, nil
}

// bgmGenres 优先用官方分类；没有时才用用户标签，去掉人名、年份和作品名本身。
func bgmGenres(s bgmSubject, people []metaPerson) []string {
	tags := s.MetaTags
	if len(tags) == 0 {
		for _, t := range s.Tags {
			tags = append(tags, t.Name)
		}
	}
	skip := map[string]bool{s.Name: true, s.NameCN: true}
	for _, p := range people {
		skip[p.name] = true
	}
	var out []string
	for _, t := range tags {
		if len(out) >= 4 {
			break
		}
		t = strings.TrimSpace(t)
		if t == "" || skip[t] || strings.Trim(t, "0123456789年") == "" || (len(s.MetaTags) == 0 && len([]rune(t)) > 8) {
			continue
		}
		skip[t] = true
		out = append(out, clipText(t, 20))
	}
	return out
}

type olDoc struct {
	Key     string   `json:"key"`
	Title   string   `json:"title"`
	Authors []string `json:"author_name"`
	Year    int      `json:"first_publish_year"`
	Cover   int64    `json:"cover_i"`
}

func (d olDoc) result() metaResult {
	r := metaResult{Source: "openlibrary", ID: d.Key, Title: d.Title}
	if d.Year > 0 {
		r.Year = strconv.Itoa(d.Year)
	}
	if len(d.Authors) > 0 {
		r.Original = strings.Join(d.Authors[:min(len(d.Authors), 3)], "、")
	}
	if d.Cover > 0 {
		r.poster = olCovers + "/b/id/" + strconv.FormatInt(d.Cover, 10) + "-L.jpg"
	}
	return r
}

func olSearch(ctx context.Context, q string) ([]metaResult, error) {
	v := url.Values{"q": {q}, "limit": {strconv.Itoa(maxMetaResults)}, "fields": {"key,title,author_name,first_publish_year,cover_i"}}
	var out struct {
		Docs []olDoc `json:"docs"`
	}
	if err := metaGet(ctx, "GET", olAPI+"/search.json?"+v.Encode(), nil, nil, &out); err != nil {
		return nil, err
	}
	list := []metaResult{}
	for _, d := range out.Docs {
		if olIDRe.MatchString(d.Key) {
			list = append(list, d.result())
		}
	}
	return list, nil
}

func olDetail(ctx context.Context, id string) (metaResult, error) {
	var w struct {
		Title       string          `json:"title"`
		Description json.RawMessage `json:"description"`
		Covers      []int64         `json:"covers"`
		Subjects    []string        `json:"subjects"`
		Authors     []struct {
			Author struct {
				Key string `json:"key"`
			} `json:"author"`
		} `json:"authors"`
	}
	if err := metaGet(ctx, "GET", olAPI+id+".json", nil, nil, &w); err != nil {
		return metaResult{}, err
	}
	r := metaResult{Source: "openlibrary", ID: id, Title: w.Title}
	var s string
	if json.Unmarshal(w.Description, &s) != nil {
		var o struct {
			Value string `json:"value"`
		}
		json.Unmarshal(w.Description, &o)
		s = o.Value
	}
	r.Overview = s
	for _, c := range w.Covers {
		if c > 0 {
			r.poster = olCovers + "/b/id/" + strconv.FormatInt(c, 10) + "-L.jpg"
			break
		}
	}
	for _, s := range w.Subjects {
		if len(r.genres) < 4 && s != "" && len(s) <= 40 {
			r.genres = append(r.genres, s)
		}
	}
	// 作者的名字和照片在另一个接口里，最多取三位；取不到就算了。
	for i, au := range w.Authors {
		if i >= 3 || !olAuthorRe.MatchString(au.Author.Key) {
			continue
		}
		var a struct {
			Name   string  `json:"name"`
			Photos []int64 `json:"photos"`
		}
		if metaGet(ctx, "GET", olAPI+au.Author.Key+".json", nil, nil, &a) != nil {
			continue
		}
		p := metaPerson{name: a.Name, job: "author"}
		for _, ph := range a.Photos {
			if ph > 0 {
				p.photo = olCovers + "/a/id/" + strconv.FormatInt(ph, 10) + "-M.jpg"
				break
			}
		}
		r.people = addPerson(r.people, p)
	}
	return r, nil
}

// metaSources 是每类媒体能用的来源，按推荐的顺序。
func metaSources(kind string, hasTMDB bool) []string {
	switch kind {
	case "video":
		if hasTMDB {
			return []string{"tmdb", "bangumi"}
		}
		return []string{"bangumi", "tmdb"}
	case "comic":
		return []string{"bangumi"}
	case "novel":
		return []string{"bangumi", "openlibrary"}
	}
	return nil
}

// posterURL 把原始图片地址变成 Aleph 转发的地址。
func posterURL(raw string) string {
	if raw == "" {
		return ""
	}
	return "/api/v1/meta/poster?" + url.Values{"u": {raw}}.Encode()
}

func (a *lb) metaSearch(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	kind, source, lang := q.Get("kind"), q.Get("source"), q.Get("lang")
	text := strings.TrimSpace(q.Get("q"))
	if text == "" || len(text) > 200 || !slices.Contains(metaSources(kind, true), source) {
		writeErr(w, http.StatusBadRequest, "bad_request", "搜索的内容不对。")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	var list []metaResult
	var err error
	switch source {
	case "tmdb":
		list, err = tmdbSearch(ctx, a.o.Store.Get().Meta.TMDBKey, text, lang)
	case "bangumi":
		list, err = bgmSearch(ctx, kind, text, lang)
	case "openlibrary":
		list, err = olSearch(ctx, text)
	}
	if err != nil {
		metaFail(w, err)
		return
	}
	if len(list) > maxMetaResults {
		list = list[:maxMetaResults]
	}
	for i := range list {
		list[i].Overview = clipText(list[i].Overview, 300)
		list[i].Poster = posterURL(list[i].poster)
	}
	writeJSON(w, http.StatusOK, map[string]any{"results": list})
}

func metaFail(w http.ResponseWriter, err error) {
	var me *metaError
	switch {
	case errors.Is(err, errMetaNoKey):
		writeErr(w, http.StatusConflict, "tmdb_key_required", "还没有填 TMDB 的 API 密钥：在设置里填上之后才能查 TMDB。")
	case errors.As(err, &me):
		writeErr(w, http.StatusBadGateway, "meta_failed", me.msg)
	default:
		writeErr(w, http.StatusBadGateway, "meta_failed", "查资料失败："+err.Error())
	}
}

// fetchImage 下载一张封面：只从允许的主机下载，只认图片，有大小上限。
func fetchImage(ctx context.Context, raw string) ([]byte, string, error) {
	u, err := url.Parse(raw)
	if err != nil || !imageHostOK(u) {
		return nil, "", errors.New("不认识的图片地址")
	}
	req, err := http.NewRequestWithContext(ctx, "GET", u.String(), nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("User-Agent", metaUA)
	res, err := metaClient.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer res.Body.Close()
	ctype := strings.ToLower(strings.TrimSpace(strings.Split(res.Header.Get("Content-Type"), ";")[0]))
	if res.StatusCode != http.StatusOK || !imageTypes[ctype] || res.ContentLength > maxMetaImage {
		return nil, "", errors.New("不是可用的图片")
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, maxMetaImage+1))
	if err != nil || len(b) > maxMetaImage {
		return nil, "", errors.New("图片太大了")
	}
	return b, ctype, nil
}

// fetchPhotos 同时下载演职人员的照片（最多四张一起），下载不到的那位就没有照片。
func fetchPhotos(ctx context.Context, people []metaPerson) ([][]byte, []string) {
	photos, types := make([][]byte, len(people)), make([]string, len(people))
	sem := make(chan struct{}, 4)
	var wg sync.WaitGroup
	for i, p := range people {
		if p.photo == "" {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			if b, ctype, err := fetchImage(ctx, p.photo); err == nil && len(b) <= maxPhoto {
				photos[i], types[i] = b, ctype
			}
		}()
	}
	wg.Wait()
	return photos, types
}

// metaPhoto 发一项第 n 位演职人员的照片。
func (a *lb) metaPhoto(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	kind, name := q.Get("kind"), q.Get("name")
	dir := libDir(a.o.Store.Lumibox().Libraries, kind, q.Get("dir"))
	n, err := strconv.Atoi(q.Get("n"))
	if dir == "" || !validName(name) || a.o.Infos == nil || err != nil || n < 0 {
		http.NotFound(w, r)
		return
	}
	info, ok := a.o.Infos.Get(kind, dir, name)
	if !ok || n >= len(info.People) || !imageTypes[info.People[n].Photo] {
		http.NotFound(w, r)
		return
	}
	b, err := os.ReadFile(a.o.Infos.PhotoPath(kind, dir, name, n))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	h := w.Header()
	h.Set("Content-Type", info.People[n].Photo)
	h.Set("Cache-Control", "private, max-age=604800, immutable")
	h.Set("Content-Length", strconv.Itoa(len(b)))
	w.Write(b)
}

// metaPoster 转发搜索结果里的封面图片，给选的时候看。
func (a *lb) metaPoster(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	b, ctype, err := fetchImage(ctx, r.URL.Query().Get("u"))
	if err != nil {
		http.Error(w, "取不到这张图", http.StatusBadGateway)
		return
	}
	w.Header().Set("Content-Type", ctype)
	w.Header().Set("Cache-Control", "private, max-age=86400")
	w.Write(b)
}

// metaApply 用选定的一条资料：按来源和编号重新取一次（不信浏览器交来的标题和图片地址），下载封面，存起来。
func (a *lb) metaApply(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Kind   string `json:"kind"`
		Dir    string `json:"dir"`
		Name   string `json:"name"`
		Source string `json:"source"`
		ID     string `json:"id"`
		Lang   string `json:"lang"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	dir := libDir(a.o.Store.Lumibox().Libraries, in.Kind, in.Dir)
	okID := map[string]*regexp.Regexp{"tmdb": tmdbIDRe, "bangumi": bgmIDRe, "openlibrary": olIDRe}[in.Source]
	if dir == "" || !validName(in.Name) || okID == nil || !okID.MatchString(in.ID) || !slices.Contains(metaSources(in.Kind, true), in.Source) {
		writeErr(w, http.StatusBadRequest, "bad_request", "选的这一条不对。")
		return
	}
	if a.o.Infos == nil {
		writeErr(w, http.StatusInternalServerError, "save_failed", "没有地方保存资料。")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	c := lumibox.New(a.o.Store.Lumibox().URL, a.o.Store.Lumibox().Token)
	target, err := a.find(ctx, c, dir, in.Name)
	if err != nil {
		a.notFoundOrFail(w, err)
		return
	}
	var d metaResult
	switch in.Source {
	case "tmdb":
		d, err = tmdbDetail(ctx, a.o.Store.Get().Meta.TMDBKey, in.ID, in.Lang)
	case "bangumi":
		d, err = bgmDetail(ctx, in.ID, in.Lang)
	case "openlibrary":
		d, err = olDetail(ctx, in.ID)
	}
	if err != nil {
		metaFail(w, err)
		return
	}
	info := store.Info{Kind: in.Kind, Dir: dir, Name: in.Name, Source: in.Source, SourceID: in.ID,
		Title: clipText(d.Title, 200), Year: d.Year, Overview: clipText(d.Overview, maxDescRunes), Updated: time.Now().UnixMilli(),
		Genres: d.genres, Tagline: clipText(d.tagline, 200)}
	if d.rating > 0 && d.rating <= 10 {
		info.Rating = math.Round(d.rating*10) / 10
	}
	if len(d.people) > store.MaxPeople {
		d.people = d.people[:store.MaxPeople]
	}
	photos, types := fetchPhotos(ctx, d.people)
	for i, p := range d.people {
		info.People = append(info.People, store.Person{Name: p.name, Role: p.role, Job: p.job, Photo: types[i]})
	}
	var img []byte
	if d.poster != "" {
		if img, info.Cover, err = fetchImage(ctx, d.poster); err != nil {
			img, info.Cover = nil, ""
		}
	}
	if img == nil {
		img = []byte{} // 新选的这条没有封面：清掉以前存的那张，改用 Lumibox 里的
	}
	if err := a.o.Infos.Put(info, img, photos); err != nil {
		writeErr(w, http.StatusInternalServerError, "save_failed", "保存失败："+err.Error())
		return
	}
	out := map[string]any{"ok": true, "title": info.Title, "has_cover": info.Cover != ""}
	if len(img) > 0 {
		saved, skipped := a.saveCoverBeside(ctx, c, in.Kind, dir, target, img, info.Cover)
		out["saved"], out["skipped"] = saved, skipped
	}
	writeJSON(w, http.StatusOK, out)
}

// posterSuffix 是写回 Lumibox 的封面在文件名后面加的后缀：电影.mkv 的封面叫 电影-poster.jpg。
const posterSuffix = "-poster"

var imageExtOf = map[string]string{"image/jpeg": "jpg", "image/png": "png", "image/webp": "webp", "image/gif": "gif", "image/avif": "avif", "image/bmp": "bmp"}

// coverBeside 决定写回 Lumibox 的封面放在哪个目录、叫什么名字。用的是 Jellyfin、Kodi、Plex 都认的名字，Aleph 自己也认：
// 视频文件夹（一部剧、一部带花絮的电影）放在文件夹里面，叫 poster.jpg，和里面的视频在一起；
// 漫画和小说的文件夹放在文件夹旁边，叫 文件夹名-poster.jpg，免得被当成漫画的一页；
// 单个文件放在它旁边，叫 文件名（去掉扩展名）-poster.jpg。
func coverBeside(kind, dir string, target lumibox.Entry, ctype string) (into, name string) {
	ext := imageExtOf[ctype]
	if ext == "" {
		return "", ""
	}
	if target.IsDir && kind == "video" {
		return path.Join(dir, target.Name), "poster." + ext
	}
	stem := target.Name
	if !target.IsDir {
		stem, _ = splitExt(target.Name)
	}
	return dir, stem + posterSuffix + "." + ext
}

// saveCoverBeside 把选定的封面写一份到 Lumibox 里作品旁边。只新建、不覆盖：那里已经有封面图时（不管是你自己放的，
// 还是以前写进去的）就不写，Aleph 照样优先用自己存的这一张。返回写进去的文件（相对库目录），或者没写的原因（代码，界面上翻译）。
// 写不进去不影响这次选定的资料。
func (a *lb) saveCoverBeside(ctx context.Context, c *lumibox.Client, kind, dir string, target lumibox.Entry, img []byte, ctype string) (saved, skipped string) {
	const (
		failed      = "failed"      // 读写 Lumibox 时出错
		readOnly    = "read_only"   // 令牌只读，或者这个目录不能写
		exists      = "exists"      // 那里已经有封面图
		unsupported = "unsupported" // 图片格式不认识，或者名字太长
	)
	into, name := coverBeside(kind, dir, target, ctype)
	if name == "" {
		return "", unsupported
	}
	if len(name) > 255 {
		return "", unsupported
	}
	if a.o.Store.Lumibox().ReadOnly {
		return "", readOnly
	}
	if err := a.acquire(ctx); err != nil {
		return "", failed
	}
	l, err := c.Dir(ctx, into)
	a.release()
	if err != nil {
		return "", failed
	}
	if !l.Write {
		return "", readOnly
	}
	stem, _ := splitExt(name)
	for _, e := range l.Items {
		s, x := splitExt(e.Name)
		if e.IsDir || !imageExt[x] {
			continue
		}
		// 视频文件夹里已经有 cover、poster、folder 这类封面图；或者旁边已经有这一项自己的封面图
		if (target.IsDir && kind == "video" && slices.ContainsFunc(coverStems, func(cs string) bool { return strings.EqualFold(cs, s) })) ||
			s == stem || s == strings.TrimSuffix(stem, posterSuffix) {
			return "", exists
		}
	}
	if err := a.acquire(ctx); err != nil {
		return "", failed
	}
	err = c.Upload(ctx, into, name, bytes.NewReader(img), int64(len(img)))
	a.release()
	if err != nil {
		return "", failed
	}
	a.cache.reset()
	rel := name
	if into != dir {
		rel = path.Join(target.Name, name)
	}
	return rel, ""
}

// metaClear 不用联网查来的资料了，回到 Lumibox 里的封面和简介。
func (a *lb) metaClear(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	kind, name := q.Get("kind"), q.Get("name")
	dir := libDir(a.o.Store.Lumibox().Libraries, kind, q.Get("dir"))
	if dir == "" || !validName(name) || a.o.Infos == nil {
		writeErr(w, http.StatusBadRequest, "bad_request", "没有这一项。")
		return
	}
	if err := a.o.Infos.Delete(kind, dir, name); err != nil {
		writeErr(w, http.StatusInternalServerError, "save_failed", "保存失败："+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// metaSettings 返回联网查资料的设置；密钥本身永远不返回。
func (a *lb) metaSettings(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"tmdb": a.o.Store.Get().Meta.TMDBKey != ""})
}

// setMetaKey 保存 TMDB 的 API 密钥；保存前先用它访问一次 TMDB。空字符串表示删掉。
func (a *lb) setMetaKey(w http.ResponseWriter, r *http.Request) {
	var in struct {
		TMDBKey string `json:"tmdb_key"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	key := strings.TrimSpace(in.TMDBKey)
	if len(key) > 1024 || strings.ContainsAny(key, " \r\n\t") {
		writeErr(w, http.StatusBadRequest, "bad_token", "密钥的格式不对。")
		return
	}
	if key != "" {
		ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
		defer cancel()
		v := url.Values{}
		h := tmdbAuth(key, v)
		var out struct{}
		if err := metaGet(ctx, "GET", tmdbAPI+"/configuration?"+v.Encode(), nil, h, &out); err != nil {
			metaFail(w, err)
			return
		}
	}
	if err := a.o.Store.Update(func(s *store.State) { s.Meta.TMDBKey = key }); err != nil {
		writeErr(w, http.StatusInternalServerError, "save_failed", "保存失败："+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"tmdb": key != ""})
}

// serveInfoCover 发联网查来的封面；没有时返回 false。
func (a *lb) serveInfoCover(w http.ResponseWriter, kind, dir, name string) bool {
	if a.o.Infos == nil {
		return false
	}
	info, ok := a.o.Infos.Get(kind, dir, name)
	if !ok || info.Cover == "" || !imageTypes[info.Cover] {
		return false
	}
	b, err := os.ReadFile(a.o.Infos.CoverPath(kind, dir, name))
	if err != nil {
		return false
	}
	h := w.Header()
	h.Set("Content-Type", info.Cover)
	h.Set("Cache-Control", "private, max-age=604800, immutable")
	h.Set("Content-Length", strconv.Itoa(len(b)))
	w.Write(b)
	return true
}
