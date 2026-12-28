package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"math"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/tsienwan/aleph/internal/names"
	"github.com/tsienwan/aleph/internal/store"
)

// 联网查作品资料的几个来源：TMDB（影视，要所有者自己的 API 密钥）、Bangumi（动画、漫画、书，不要密钥）、
// Open Library（书，不要密钥）。这里只管搜索、按编号取一条，换成同一种样子；存起来、给页面看、以后补全在 metainfo.go，
// 图片在 metaimage.go。浏览器只拿到 Aleph 转发的图片，不直接访问这些网站。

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
	maxMetaJSON    = 8 << 20 // 播了很多年的剧，全剧的演职人员有好几 MB
	maxMetaResults = 12
	metaUA         = "Aleph-media-library/1.0"
)

var (
	errMetaNoKey = errors.New("还没有填 TMDB 的 API 密钥")
	errMetaBig   = errors.New("资料网站的回应太大")
	tmdbIDRe     = regexp.MustCompile(`^(movie|tv):[0-9]{1,12}$`)
	backdropRe   = regexp.MustCompile(`^/[A-Za-z0-9_-]{1,160}\.(jpg|jpeg|png|webp)$`)
	countryRe    = regexp.MustCompile(`^[A-Z]{2}$`)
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
	Author   string `json:"author"` // 漫画、小说的作者，几位时是第一位；影视是空的
	Year     string `json:"year"`
	Overview string `json:"overview"`
	Poster   string `json:"poster"`
	// 下面两样只有 Bangumi 有：是哪一类书（漫画、小说、画集……）或影视（TV、剧场版……），是不是整个系列的条目（单行本不是）。
	Platform string   `json:"platform,omitempty"`
	Series   bool     `json:"series,omitempty"`
	poster   string   // 原始的图片地址
	backdrop string   // 横图地址，只在首页需要时取图
	authors  []string // 作者的各种写法：作者、作画、原作都算，核对时和哪个对上都行
	names    []string // 来源给的全部正式名字，不管界面是什么语言；核对片名用
	aliases  []string // 别名
	// 下面这些只在选定之后取详细资料时才有。
	lang      string // 简介是哪种语言，空的是来源没说
	genres    []string
	rating    float64
	tagline   string
	minutes   int
	countries []string
	people    []metaPerson
	partial   bool // 演职人员没取全：以前存的不要换掉
}

// metaPerson 是资料网站上的一位演职人员；photo 是原始的照片地址。
// ref 是他在人物库里的编号；没有的是漫画、小说的角色，about 是角色的介绍。
type metaPerson struct {
	ref, name, role, job, photo, about string
}

// 演职人员最多取几位：主创（导演、作者这类）和演员（角色）分开数。
const (
	maxCrew = 4
	maxCast = 12
)

// addPerson 加一位演职人员。同一个人担任多个职务时只留第一次，演几个角色时写在一起。
// 认人按编号：同一部里可能有两位同名的导演；没有编号的才按名字。
func addPerson(list []metaPerson, p metaPerson) []metaPerson {
	p.name, p.role = lineText(p.name, 80), lineText(p.role, 80)
	if p.name == "" {
		return list
	}
	for i, q := range list {
		if q.ref != p.ref || q.ref == "" && q.name != p.name || (q.job == "") != (p.job == "") {
			continue
		}
		if p.job == "" && p.role != "" && q.role != p.role {
			list[i].role = clipText(strings.TrimPrefix(q.role+" / "+p.role, " / "), 80)
		}
		return list
	}
	return append(list, p)
}

// bodyText 整理资料网站给的一段文字：去掉控制字符和会打乱文字方向的字符，留着换行，最多 n 字。
func bodyText(s string, n int) string {
	return clipText(strings.Map(func(r rune) rune {
		switch {
		case r == '\n' || r == '\u200d' || r == '\u200c':
			return r
		case r == '\t':
			return ' '
		case unicode.IsControl(r) || unicode.Is(unicode.Cf, r):
			return -1
		}
		return r
	}, strings.ReplaceAll(s, "\r\n", "\n")), n)
}

// lineText 整理名字、标题这类只占一行的文字。
func lineText(s string, n int) string {
	return clipText(strings.Join(strings.Fields(bodyText(s, 1<<20)), " "), n)
}

// refOf 拼出人物编号；来源没给编号时是空的。
func refOf(source string, id int64) string {
	if id <= 0 {
		return ""
	}
	return source + ":" + strconv.FormatInt(id, 10)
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

// metaError 是资料网站没给出资料；status 是它的状态码，连不上时是 0。
type metaError struct {
	msg    string
	status int
}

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
		return &metaError{"连不上资料网站：" + req.URL.Host, 0}
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusUnauthorized {
		return &metaError{"资料网站不认这个 API 密钥", res.StatusCode}
	}
	if res.StatusCode == http.StatusNotFound {
		return &metaError{"资料网站上没有这一条", res.StatusCode}
	}
	if res.StatusCode/100 != 2 {
		return &metaError{fmt.Sprintf("资料网站返回了 %d", res.StatusCode), res.StatusCode}
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, maxMetaJSON+1))
	if err != nil {
		return &metaError{"连不上资料网站：" + req.URL.Host, 0}
	}
	if len(b) > maxMetaJSON {
		return errMetaBig
	}
	if json.Unmarshal(b, out) != nil {
		return &metaError{"资料网站的回应读不懂", res.StatusCode}
	}
	return nil
}

// metaStatus 是资料网站返回的状态码；不是网站回的错误、或者连不上时是 0。
func metaStatus(err error) int {
	var me *metaError
	if errors.As(err, &me) {
		return me.status
	}
	return 0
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
	BackdropPath  string  `json:"backdrop_path"`
	Tagline       string  `json:"tagline"`
	VoteAverage   float64 `json:"vote_average"`
	Genres        []struct {
		Name string `json:"name"`
	} `json:"genres"`
	Runtime             int      `json:"runtime"`
	OriginCountry       []string `json:"origin_country"`
	ProductionCountries []struct {
		Code string `json:"iso_3166_1"`
	} `json:"production_countries"`
	CreatedBy    []tmdbPerson `json:"created_by"`
	Credits      *tmdbCredits `json:"credits"`           // 电影的
	Aggregate    *tmdbCredits `json:"aggregate_credits"` // 剧集整部的；剧集的 credits 只有最新一季的人
	Translations tmdbTexts    `json:"translations"`
}

type tmdbCredits struct {
	Cast []tmdbPerson `json:"cast"`
	Crew []tmdbPerson `json:"crew"`
}

type tmdbPerson struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Character   string `json:"character"`
	Job         string `json:"job"`
	ProfilePath string `json:"profile_path"`
	Order       int    `json:"order"`
	// 剧集整部的演职人员把每个角色、每样职务分开写，各有演了几集、做了几集
	Roles []struct {
		Character string `json:"character"`
		Episodes  int    `json:"episode_count"`
	} `json:"roles"`
	Jobs []struct {
		Job      string `json:"job"`
		Episodes int    `json:"episode_count"`
	} `json:"jobs"`
}

// role 是他演的角色；整部剧里演过几个时取集数最多的。
func (p tmdbPerson) role() string {
	name, most := p.Character, -1
	for _, r := range p.Roles {
		if r.Character != "" && r.Episodes > most {
			name, most = r.Character, r.Episodes
		}
	}
	return name
}

// directed 是他导了几集，电影算一集；不是导演时是 0。
func (p tmdbPerson) directed() (n int) {
	if p.Job == "Director" {
		n = 1
	}
	for _, j := range p.Jobs {
		if j.Job == "Director" {
			n += max(j.Episodes, 1)
		}
	}
	return n
}

// tmdbTexts 是一部作品、一个人的各种语言的介绍。
type tmdbTexts struct {
	List []struct {
		Lang   string `json:"iso_639_1"`
		Region string `json:"iso_3166_1"`
		Data   struct {
			Overview  string `json:"overview"`
			Biography string `json:"biography"`
		} `json:"data"`
	} `json:"translations"`
}

// texts 按语言整理：中文分成 zh-CN 和 zh-TW，别的只看语言、不看地区。同一种语言有几份时用先给的。
func (t tmdbTexts) texts() map[string]string {
	out := map[string]string{}
	for _, x := range t.List {
		s := strings.TrimSpace(x.Data.Overview + x.Data.Biography) // 作品只有前一样，人只有后一样
		code := strings.ToLower(x.Lang)
		if code == "zh" {
			code = "zh-CN"
			if r := strings.ToUpper(x.Region); r == "TW" || r == "HK" || r == "MO" {
				code = "zh-TW"
			}
		}
		if s != "" && code != "" && out[code] == "" {
			out[code] = s
		}
	}
	return out
}

// textLang 是界面语言对应的文字语言。
func textLang(lang string) string {
	if lang == "" || lang == "zh" {
		return "zh-CN"
	}
	return lang
}

// pickText 挑一种语言的文字：界面语言，没有时简体和繁体互相顶上，再没有用英文，最后有什么用什么。got 是实际用的语言。
func pickText(texts map[string]string, lang string) (s, got string) {
	want := textLang(lang)
	order := []string{want}
	switch want {
	case "zh-CN":
		order = append(order, "zh-TW")
	case "zh-TW":
		order = append(order, "zh-CN")
	}
	order = append(append(order, "en"), slices.Sorted(maps.Keys(texts))...)
	for _, l := range order {
		if texts[l] != "" {
			return texts[l], l
		}
	}
	return "", ""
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
	r.names = filled(r.Title, r.Original)
	if t.PosterPath != "" && strings.HasPrefix(t.PosterPath, "/") && !strings.Contains(t.PosterPath, "..") {
		r.poster = tmdbImage + "w500" + t.PosterPath
	}
	if backdropRe.MatchString(t.BackdropPath) {
		r.backdrop = tmdbImage + "w1280" + t.BackdropPath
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
	// 演职人员太多、一次读不下来时退一步，最后宁可没有演职人员，也不让整次失败
	extras := []string{"credits,translations", "translations"}
	if typ == "tv" {
		extras = append([]string{"aggregate_credits,translations"}, extras...)
	}
	var it tmdbItem
	for _, x := range extras {
		it = tmdbItem{}
		v := url.Values{"language": {tmdbLang(lang)}, "append_to_response": {x}}
		h := tmdbAuth(key, v)
		err := metaGet(ctx, "GET", tmdbAPI+"/"+typ+"/"+num+"?"+v.Encode(), nil, h, &it)
		if err == nil {
			break
		}
		if !errors.Is(err, errMetaBig) || x == "translations" {
			return metaResult{}, err
		}
	}
	r := it.result(typ)
	if s, l := pickText(it.Translations.texts(), lang); s != "" {
		r.Overview, r.lang = s, l
	}
	r.tagline, r.rating, r.minutes = it.Tagline, it.VoteAverage, it.Runtime
	for _, g := range it.Genres {
		if len(r.genres) < 4 && g.Name != "" {
			r.genres = append(r.genres, lineText(g.Name, 20))
		}
	}
	codes := it.OriginCountry
	if len(codes) == 0 {
		for _, c := range it.ProductionCountries {
			codes = append(codes, c.Code)
		}
	}
	for _, c := range codes {
		if len(r.countries) < 3 && countryRe.MatchString(c) && !slices.Contains(r.countries, c) {
			r.countries = append(r.countries, c)
		}
	}
	for _, p := range it.CreatedBy {
		if len(r.people) < maxCrew {
			r.people = addPerson(r.people, metaPerson{ref: refOf("tmdb", p.ID), name: p.Name, job: "creator", photo: tmdbPhoto(p.ProfilePath)})
		}
	}
	credits := it.Aggregate
	if credits == nil {
		credits = it.Credits
	}
	if credits == nil {
		r.partial = true
		return r, nil
	}
	if typ == "movie" || len(r.people) == 0 { // 剧集先列主创，没有主创才列导演，导得多的在前
		crew := slices.Clone(credits.Crew)
		slices.SortStableFunc(crew, func(x, y tmdbPerson) int { return y.directed() - x.directed() })
		for _, p := range crew {
			if p.directed() > 0 && len(r.people) < maxCrew {
				r.people = addPerson(r.people, metaPerson{ref: refOf("tmdb", p.ID), name: p.Name, job: "director", photo: tmdbPhoto(p.ProfilePath)})
			}
		}
	}
	cast := slices.Clone(credits.Cast)
	slices.SortStableFunc(cast, func(x, y tmdbPerson) int { return x.Order - y.Order })
	for _, p := range cast[:min(len(cast), maxCast)] {
		r.people = addPerson(r.people, metaPerson{ref: refOf("tmdb", p.ID), name: p.Name, role: p.role(), photo: tmdbPhoto(p.ProfilePath)})
	}
	return r, nil
}

// tmdbSeason 一次取一季的集名、播出日期和片长。海报和简介只用整部剧的。
func tmdbSeason(ctx context.Context, key, id string, season int, lang string) ([]store.Episode, error) {
	if key == "" {
		return nil, errMetaNoKey
	}
	_, num, _ := strings.Cut(id, ":")
	v := url.Values{"language": {tmdbLang(lang)}}
	h := tmdbAuth(key, v)
	var out struct {
		Episodes []struct {
			N       int    `json:"episode_number"`
			Name    string `json:"name"`
			Date    string `json:"air_date"`
			Runtime int    `json:"runtime"`
		} `json:"episodes"`
	}
	if err := metaGet(ctx, "GET", tmdbAPI+"/tv/"+num+"/season/"+strconv.Itoa(season)+"?"+v.Encode(), nil, h, &out); err != nil {
		return nil, err
	}
	list := []store.Episode{}
	for _, e := range out.Episodes {
		list = append(list, episodeInfo(season, float64(e.N), 0, e.Name, e.Date, e.Runtime))
	}
	return list, nil
}

// blankTitleRe 认出“第 7 集”“Episode 7”这种等于没有的标题。
var blankTitleRe = regexp.MustCompile(`(?i)^(?:第\s*\d+\s*[集話话回]|(?:episode|épisode|episodio|folge|ep\.?|エピソード|에피소드)\s*\d+|\d+\s*화|제\s*\d+\s*화|#?\d{1,3})$`)

// episodeInfo 整理一集的资料。集数不是整数的（12.5 集这种）对不上文件，返回的 E 是 0。
func episodeInfo(season int, ep, total float64, title, date string, minutes int) store.Episode {
	e := store.Episode{S: season, Title: lineText(title, 120), Date: dayText(date), Minutes: minutes}
	if ep == math.Trunc(ep) && ep > 0 {
		e.E = int(ep)
	}
	if total == math.Trunc(total) && total > 0 && total != ep {
		e.N = int(total)
	}
	if blankTitleRe.MatchString(e.Title) {
		e.Title = ""
	}
	if e.Minutes < 0 || e.Minutes > 24*60 {
		e.Minutes = 0
	}
	return e
}

var airDateRe = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

// dayText 只认“2021-05-02”这样的日期，别的当作没有。
func dayText(s string) string {
	if s = strings.TrimSpace(s); !airDateRe.MatchString(s) || strings.HasPrefix(s, "0000") {
		return ""
	}
	return s
}

type bgmSubject struct {
	ID      int64  `json:"id"`
	Type    int    `json:"type"`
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
	MetaTags []string   `json:"meta_tags"` // Bangumi 官方的分类（科幻、冒险这类）；tags 是用户打的标签，常有人名
	Platform string     `json:"platform"`
	Series   bool       `json:"series"`
	Infobox  bgmInfobox `json:"infobox"`
}

// bgmInfobox 是条目旁边那张表：每一行的值是一段文字，或者几段（[{"v":"…"}]）。写法不认识的那一行跳过。
type bgmInfobox []struct {
	Key   string          `json:"key"`
	Value json.RawMessage `json:"value"`
}

func (b bgmInfobox) get(key string) (out []string) {
	for _, row := range b {
		if row.Key != key {
			continue
		}
		var one string
		var many []struct {
			V string `json:"v"`
		}
		if json.Unmarshal(row.Value, &one) == nil {
			out = append(out, one)
		} else if json.Unmarshal(row.Value, &many) == nil {
			for _, x := range many {
				out = append(out, x.V)
			}
		}
	}
	return out
}

// authors 是书的作者的各种写法，第一个最要紧：漫画的作画和原作分开写时，作画在前。
func (b bgmInfobox) authors() (out []string) {
	for _, key := range []string{"作者", "作画", "原作"} {
		for _, v := range b.get(key) {
			for _, one := range strings.FieldsFunc(v, func(r rune) bool { return strings.ContainsRune("、/／&＆×,，;；\n", r) }) {
				if one = names.Author(lineText(one, 80)); one != "" && !slices.Contains(out, one) && len(out) < 6 {
					out = append(out, one)
				}
			}
		}
	}
	return out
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
	{"导演", "director"}, {"原作", "original"}, {"作者", "author"}, {"作画", "art"}, {"系列构成", "script"}, {"脚本", "script"},
	{"人物设定", "character_design"}, {"插图", "illustration"}, {"音乐", "music"},
}

func (s bgmSubject) result(lang string) metaResult {
	r := metaResult{Source: "bangumi", ID: strconv.FormatInt(s.ID, 10), Title: s.Name, Year: year(s.Date), Overview: s.Summary}
	if s.NameCN != "" && (lang == "" || strings.HasPrefix(lang, "zh")) { // 中文名只给用中文界面的人；别的语言看原名
		r.Title, r.Original = s.NameCN, s.Name
	}
	r.names, r.aliases = filled(s.Name, s.NameCN), filled(s.Infobox.get("别名")...)
	img := s.Images.Large
	if img == "" {
		img = s.Images.Common
	}
	r.poster = httpsURL(img)
	r.Platform, r.Series = lineText(s.Platform, 40), s.Series
	if s.Type == 1 {
		if r.authors = s.Infobox.authors(); len(r.authors) > 0 {
			r.Author = r.authors[0]
		}
	}
	return r
}

// filled 去掉空的和重复的。
func filled(list ...string) (out []string) {
	for _, s := range list {
		if s = lineText(s, 200); s != "" && !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out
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
		ID       int64     `json:"id"`
		Name     string    `json:"name"`
		Relation string    `json:"relation"`
		Images   bgmImages `json:"images"`
	}
	if metaGet(ctx, "GET", bgmAPI+"/v0/subjects/"+id+"/persons", nil, nil, &persons) == nil {
		for _, j := range bgmJobs {
			for _, p := range persons {
				if p.Relation == j.relation && len(r.people) < maxCrew {
					r.people = addPerson(r.people, metaPerson{ref: refOf("bangumi", p.ID), name: p.Name, job: j.job, photo: p.Images.best()})
				}
			}
		}
	} else {
		r.partial = true
	}
	var chars []struct {
		Name     string    `json:"name"`
		Relation string    `json:"relation"`
		Summary  string    `json:"summary"`
		Images   bgmImages `json:"images"`
		Actors   []struct {
			ID     int64     `json:"id"`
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
					r.people = addPerson(r.people, metaPerson{ref: refOf("bangumi", c.Actors[0].ID), name: c.Actors[0].Name, role: c.Name, photo: c.Actors[0].Images.best()})
				} else {
					r.people = addPerson(r.people, metaPerson{name: c.Name, job: "character", photo: c.Images.best(), about: bodyText(c.Summary, 1000)})
				}
				cast++
			}
		}
	} else {
		r.partial = true
	}
	r.genres = bgmGenres(s, r.people)
	return r, nil
}

const bgmPage = 200 // Bangumi 的章节一页最多给几条

// bgmEpisodes 取一个条目的本篇集名、播出日期和片长，算作第 season 季。want 是文件夹里有的集：
// 超过一页的长篇再取一页，取有的集最多的那一页。
func bgmEpisodes(ctx context.Context, id string, season int, want []int, lang string) ([]store.Episode, error) {
	list := []store.Episode{}
	page := func(offset int) (total int, err error) {
		var out struct {
			Total int `json:"total"`
			Data  []struct {
				Ep      float64 `json:"ep"`
				Sort    float64 `json:"sort"`
				Name    string  `json:"name"`
				NameCN  string  `json:"name_cn"`
				Date    string  `json:"airdate"`
				Seconds int     `json:"duration_seconds"`
			} `json:"data"`
		}
		v := url.Values{"subject_id": {id}, "type": {"0"}, "limit": {strconv.Itoa(bgmPage)}, "offset": {strconv.Itoa(offset)}}
		if err := metaGet(ctx, "GET", bgmAPI+"/v0/episodes?"+v.Encode(), nil, nil, &out); err != nil {
			return 0, err
		}
		for _, e := range out.Data {
			title := e.Name
			if e.NameCN != "" && strings.HasPrefix(textLang(lang), "zh") {
				title = e.NameCN
			}
			list = append(list, episodeInfo(season, e.Ep, e.Sort, title, e.Date, (e.Seconds+30)/60))
		}
		return out.Total, nil
	}
	total, err := page(0)
	if err != nil || total <= bgmPage {
		return list, err
	}
	count := map[int]int{}
	best := 0
	for _, e := range want {
		if n := (e - 1) / bgmPage; n > 0 && n*bgmPage < total {
			if count[n]++; best == 0 || count[n] > count[best] {
				best = n
			}
		}
	}
	if best > 0 {
		_, err = page(best * bgmPage)
	}
	return list, err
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
	r := metaResult{Source: "openlibrary", ID: d.Key, Title: d.Title, names: filled(d.Title)}
	if d.Year > 0 {
		r.Year = strconv.Itoa(d.Year)
	}
	for _, au := range d.Authors {
		if au = names.Author(lineText(au, 80)); au != "" && len(r.authors) < 6 {
			r.authors = append(r.authors, au)
		}
	}
	if len(r.authors) > 0 {
		r.Author = r.authors[0]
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

// olText 读 Open Library 的一段文字：有时直接是文字，有时包了一层 {"value": "…"}。
func olText(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var o struct {
		Value string `json:"value"`
	}
	json.Unmarshal(raw, &o)
	return o.Value
}

// olPhoto 是作者的照片。
func olPhoto(ids []int64) string {
	for _, id := range ids {
		if id > 0 {
			return olCovers + "/a/id/" + strconv.FormatInt(id, 10) + "-M.jpg"
		}
	}
	return ""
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
	r := metaResult{Source: "openlibrary", ID: id, Title: w.Title, names: filled(w.Title)}
	r.Overview = olText(w.Description)
	for _, c := range w.Covers {
		if c > 0 {
			r.poster = olCovers + "/b/id/" + strconv.FormatInt(c, 10) + "-L.jpg"
			break
		}
	}
	for _, s := range w.Subjects {
		if len(r.genres) < 4 && s != "" && len(s) <= 40 {
			r.genres = append(r.genres, lineText(s, 40))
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
			r.partial = true
			continue
		}
		p := metaPerson{ref: "openlibrary:" + path.Base(au.Author.Key), name: a.Name, job: "author", photo: olPhoto(a.Photos)}
		r.people = addPerson(r.people, p)
		if one := names.Author(lineText(a.Name, 80)); one != "" {
			r.authors = append(r.authors, one)
			r.Author = r.authors[0]
		}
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
	list, err := a.metaFind(ctx, source, kind, text, lang)
	if err != nil {
		metaFail(w, err)
		return
	}
	if len(list) > maxMetaResults {
		list = list[:maxMetaResults]
	}
	list = slices.Clone(list) // 记着的那份以后还要用，不能改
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

// metaPoster 转发搜索结果里的封面图片，给选的时候看。
func (a *lb) metaPoster(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	b, ctype, err := fetchImage(ctx, r.URL.Query().Get("u"), maxMetaImage)
	if err != nil {
		http.Error(w, "取不到这张图", http.StatusBadGateway)
		return
	}
	w.Header().Set("Content-Type", ctype)
	w.Header().Set("Cache-Control", "private, max-age=86400")
	w.Write(b)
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
