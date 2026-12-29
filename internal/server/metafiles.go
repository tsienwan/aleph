package server

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"io"
	"net/http"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/tsienwan/aleph/internal/lumibox"
	"github.com/tsienwan/aleph/internal/names"
	"github.com/tsienwan/aleph/internal/store"
)

// 选定资料、下载完成以后写回 Lumibox 的海报、影视横图和标准资料文件（简介、演职人员等）。
// 以后换了设备、清了 Aleph 的数据，或者用别的播放器，都不用再联网查。
//
// 只新建，不覆盖别人的。写过什么（文件名和内容的 SHA-256）记在作品资料里：所有者换一条资料时，
// 先把那个文件读回来核对，还是当初写的那份才换掉。自动存的写过一次就不再写，所有者删掉的不会又冒出来。
// 演员的照片、每集的资料都不放。横图独立补齐，始终只新建，见 fanart.go。

// 写的结果，界面上翻译。
const (
	fileSaved       = "saved"
	fileExists      = "exists"      // 那里已经有了，不是 Aleph 写的（或者说不准是谁写的）
	fileEdited      = "edited"      // 是 Aleph 写的，但后来被改过，没有动
	fileReadOnly    = "read_only"   // 令牌只读，或者这个目录不能写
	fileDenied      = "denied"      // 能新建，不能换掉旧的：令牌的主人没有删改的权限
	fileUnsupported = "unsupported" // 图片格式不认识，或者名字太长
	fileFailed      = "failed"      // 没取到封面，或者读写 Lumibox 时出错
)

// fileState 是一个文件写得怎么样。Name 是相对库目录的路径。
type fileState struct {
	Kind  string `json:"kind"` // cover、info 或 fanart
	State string `json:"state"`
	Name  string `json:"name"`
}

// applyInfo 给一部作品用一条资料：取回来存下，再写一份到 Lumibox。网页上选定的和下载完成后自动存的都走这里。
// 所选目录不是媒体库时不存，照样写。files 里没有的是不该写的，不用提。
func (a *lb) applyInfo(ctx context.Context, t target, p pick) (got applied, files []fileState, err error) {
	if got, err = a.takeInfo(ctx, t, p); err != nil {
		return got, nil, err
	}
	if p.manual && !got.kept || !t.infoAllowed(a.o.Store.Lumibox(), got.info.Connection, p.manual) {
		return applied{}, nil, errDownloadStale
	}
	files = a.writeBeside(ctx, t, got, p.manual)
	if result := a.writeFanart(ctx, t, got.info, got.kept); result != nil {
		files = append(files, *result)
	}
	// 人物照片数量可能很多，不让它们在作品横图之前占满图片队列。
	if got.kept && t.infoAllowed(a.o.Store.Lumibox(), got.info.Connection, true) {
		a.pics.prefetch(got.info)
	}
	return got, files, nil
}

// posterSuffix 是写回 Lumibox 的封面在文件名后面加的后缀：电影.mkv 的封面叫 电影-poster.jpg。
const posterSuffix = "-poster"

var imageExtOf = map[string]string{"image/jpeg": "jpg", "image/png": "png", "image/webp": "webp", "image/gif": "gif", "image/avif": "avif", "image/bmp": "bmp"}

// coverBeside 决定写回 Lumibox 的封面放在哪个目录、叫什么名字。用的是 Jellyfin、Kodi、Plex 都认的名字，Aleph 自己也认：
// 文件夹（一部剧、一部电影、一套漫画或小说）放在里面，叫 poster.jpg；它不算漫画的一页（见 loosePages）。
// 单个文件放在它旁边，叫 文件名（去掉扩展名）-poster.jpg。
func coverBeside(dir string, e lumibox.Entry, ctype string) (into, name string) {
	ext := imageExtOf[ctype]
	switch {
	case ext == "":
		return "", ""
	case e.IsDir:
		return path.Join(dir, e.Name), "poster." + ext
	}
	stem, _ := splitExt(e.Name)
	return dir, stem + posterSuffix + "." + ext
}

func wroteKind(it store.Info, kind string) bool {
	return slices.ContainsFunc(it.Wrote, func(w store.Wrote) bool { return fileKind(w.Name) == kind })
}

// writeBeside 把海报和资料文件写进作品的文件夹，单部电影的写在旁边。manual 是所有者自己点的：
// 以前 Aleph 写的、没改过的那份换成新的；自动的只新建，而且写过一次就不再写。写不进去不影响已经存下的资料。
func (a *lb) writeBeside(ctx context.Context, t target, x applied, manual bool) []fileState {
	if t.kind == "video" && !strings.HasPrefix(x.info.SourceID, "movie:") &&
		(!t.e.IsDir && strings.HasPrefix(x.info.SourceID, "tv:") || episodeEntryName(t.e.Name)) {
		// 散放的单集和以单集命名的目录没有独占的整剧目录，也不能把资料写进公共库根目录。
		return nil
	}
	wrote := func(kind string) bool { // 自动的：这一种写过一次就不再写
		return !manual && wroteKind(x.info, kind)
	}
	if wrote("cover") && wrote("info") {
		return nil
	}
	into, prefix := t.dir, ""
	if t.e.IsDir {
		into, prefix = t.full, t.e.Name+"/"
	}
	list, listErr := a.parts(ctx, t)
	infoName, body := "", []byte(nil)
	if listErr == nil {
		infoName, body = infoFile(t, x, list)
	}
	hasCover := x.info.CoverFile() != "" && !wrote("cover")
	if wrote("info") {
		infoName = ""
	}
	if !hasCover && infoName == "" {
		return nil
	}
	b := &beside{a: a, c: t.c, into: into, prefix: prefix, manual: manual}
	b.allowed = func() bool {
		cfg := a.o.Store.Lumibox()
		return !cfg.ReadOnly && a.visibleMedia(ctx, cfg, into) && t.infoAllowed(cfg, x.info.Connection, manual || x.kept)
	}
	for _, w := range x.info.Wrote {
		if name, ok := strings.CutPrefix(w.Name, prefix); ok && !strings.Contains(name, "/") {
			b.wrote = append(b.wrote, store.Wrote{Name: name, Sum: w.Sum})
		}
	}
	if err := a.acquire(ctx); err == nil {
		b.list, err = t.c.Dir(ctx, into)
		a.release()
		if err == nil {
			err = a.checkListing(ctx, a.o.Store.Lumibox(), into, b.list, false)
		}
		b.broken = err != nil
	} else {
		b.broken = true
	}
	var out []fileState
	put := func(kind, name string, body []byte, rival func(e lumibox.Entry) bool) {
		state := b.put(ctx, kind, name, body, rival)
		out = append(out, fileState{Kind: kind, State: state, Name: prefix + name})
		if state == fileSaved && x.kept {
			a.noteWritten(x.info, kind, prefix+name, body)
		}
	}
	if hasCover {
		_, name := coverBeside(t.dir, t.e, x.ctype)
		switch {
		case len(x.img) == 0:
			out = append(out, fileState{Kind: "cover", State: fileFailed})
		case name == "" || len(name) > 255:
			out = append(out, fileState{Kind: "cover", State: fileUnsupported})
		default:
			stem, _ := splitExt(name)
			var beside []lumibox.Entry
			if t.e.IsDir { // 以前漫画、小说的封面写在文件夹旁边：旧的在就算已经有了
				beside, _ = a.list(ctx, t.c, t.dir)
			}
			_, old := besideCover(beside, t.e.Name)
			put("cover", name, x.img, func(e lumibox.Entry) bool {
				s, ext := splitExt(e.Name)
				if e.IsDir || !imageExt[ext] {
					return old
				}
				if t.e.IsDir {
					return old || slices.ContainsFunc(coverStems, func(cs string) bool { return strings.EqualFold(cs, s) })
				}
				return s == stem || s == strings.TrimSuffix(stem, posterSuffix)
			})
		}
	}
	if infoName != "" {
		foreign := t.kind == "video" && t.e.IsDir && b.foreignNFO(ctx)
		put("info", infoName, body, func(e lumibox.Entry) bool {
			_, ext := splitExt(e.Name)
			return foreign || strings.EqualFold(e.Name, infoName) || t.kind == "novel" && ext == "opf" ||
				infoName == "tvshow.nfo" && strings.EqualFold(e.Name, "season.nfo")
		})
	}
	if slices.ContainsFunc(out, func(f fileState) bool { return f.State == fileSaved }) {
		a.cache.reset()
	}
	return out
}

func (a *lb) noteWritten(info store.Info, kind, name string, body []byte) {
	record := store.Wrote{Name: name, Sum: sum(body)}
	a.o.Infos.Change(info.Kind, info.Dir, info.Name, func(it *store.Info, had bool) ([]store.Person, bool) {
		if !had || it.Connection != info.Connection || it.Source != info.Source || it.SourceID != info.SourceID || it.Updated != info.Updated {
			return nil, false
		}
		it.Wrote = slices.DeleteFunc(it.Wrote, func(w store.Wrote) bool { return fileKind(w.Name) == kind })
		it.Wrote = append(it.Wrote, record)
		return nil, true
	})
}

func sum(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// fileKind 是写过的一个文件属于哪一种。
func fileKind(name string) string {
	if stem, ext := splitExt(path.Base(name)); imageExt[ext] {
		if stem == "fanart" || strings.HasSuffix(stem, "-fanart") {
			return "fanart"
		}
		return "cover"
	}
	return "info"
}

// beside 是往一个目录里写的这一次：目录只列一遍，海报和资料文件共用。
type beside struct {
	a       *lb
	c       *lumibox.Client
	into    string
	prefix  string
	manual  bool
	list    lumibox.Listing
	broken  bool
	allowed func() bool   // 写海报和资料前复核，排队或等待读回旧文件时也可能撤权
	wrote   []store.Wrote // Aleph 以前写在这个目录里的
}

// put 写一个文件。rival 认出目录里哪些文件说明“已经有了”。
func (b *beside) put(ctx context.Context, kind, name string, body []byte, rival func(lumibox.Entry) bool) string {
	switch {
	case b.broken:
		return fileFailed
	case !b.list.Write || b.allowed != nil && !b.allowed():
		return fileReadOnly
	}
	// 所有者换一条资料：找到以前写的那份
	mine := store.Wrote{}
	for _, w := range b.wrote {
		if fileKind(w.Name) == kind && slices.ContainsFunc(b.list.Items, func(e lumibox.Entry) bool { return e.Name == w.Name && !e.IsDir }) {
			mine = w
		}
	}
	for _, e := range b.list.Items {
		if e.Name != mine.Name && rival(e) {
			return fileExists
		}
	}
	overwrite := false
	if mine.Name != "" {
		if !b.manual {
			return fileExists
		}
		now, err := b.read(ctx, mine.Name, maxMetaImage)
		if err != nil {
			return fileFailed
		}
		if sum(now) != mine.Sum {
			return fileEdited
		}
		if mine.Name == name && bytes.Equal(now, body) {
			return fileSaved
		}
		overwrite = mine.Name == name
		if !overwrite && !slices.Contains(b.list.Perms, "delete") {
			return fileDenied
		}
	}
	err := b.do(ctx, func() error {
		send := b.c.Upload
		if overwrite {
			send = b.c.Replace
		}
		return send(ctx, b.into, name, bytes.NewReader(body), int64(len(body)))
	})
	if err != nil {
		if overwrite {
			return refused(err, fileDenied)
		}
		return refused(err, fileReadOnly)
	}
	if mine.Name != "" && !overwrite {
		// 例如 poster.jpg 换成 poster.png。新文件写成了才清理旧的，再核对一次，上传期间改过的保留。
		now, err := b.read(ctx, mine.Name, maxMetaImage)
		if err != nil {
			return fileFailed
		}
		if sum(now) != mine.Sum {
			return fileEdited
		}
		if err := b.do(ctx, func() error { return b.c.Remove(ctx, path.Join(b.into, mine.Name)) }); err != nil {
			return refused(err, fileDenied)
		}
	}
	return fileSaved
}

// refused 把写不进去的原因分开：denied 是没有权限时的说法。
func refused(err error, denied string) string {
	var le *lumibox.Error
	switch {
	case !errors.As(err, &le):
		return fileFailed
	case le.Status == http.StatusConflict:
		return fileExists // 列完目录以后有人先写了
	case le.Status == http.StatusForbidden:
		return denied
	}
	return fileFailed
}

func (b *beside) do(ctx context.Context, fn func() error) error {
	if err := b.a.acquire(ctx); err != nil {
		return err
	}
	defer b.a.release()
	if b.allowed != nil && !b.allowed() {
		return errDownloadStale
	}
	return fn()
}

func (b *beside) read(ctx context.Context, name string, limit int64) (body []byte, err error) {
	err = b.do(ctx, func() error {
		res, err := b.c.Download(ctx, path.Join(b.into, name), "", "")
		if err != nil {
			return err
		}
		defer res.Body.Close()
		body, err = io.ReadAll(io.LimitReader(res.Body, limit+1))
		return err
	})
	return body, err
}

// foreignNFO 报告目录里有没有别人写的媒体资料文件；资源里带的说明性 .nfo 不算。最多看三个。
func (b *beside) foreignNFO(ctx context.Context) bool {
	seen := 0
	for _, e := range b.list.Items {
		_, ext := splitExt(e.Name)
		if e.IsDir || ext != "nfo" || e.Size > maxDesc || seen == 3 || slices.ContainsFunc(b.wrote, func(w store.Wrote) bool { return w.Name == e.Name }) {
			continue
		}
		seen++
		if s, err := b.read(ctx, e.Name, maxDesc); err == nil && nfoRe.Match(s) {
			return true
		}
	}
	return false
}

var nfoRe = regexp.MustCompile(`(?i)<(?:movie|tvshow|season)\b`)

// infoFile 决定这部作品写哪一种资料文件，叫什么名字；不该写的返回空名字。
//
// 电影 movie.nfo，剧集 tvshow.nfo，放在文件夹最外层；散放的一部电影写在旁边，叫 文件名.nfo。
// 文件夹里有两部不同的电影时不写：Kodi 会把同一份套给每一部。小说写 metadata.opf，也只在文件夹里就一本书时写，
// 不然 Jellyfin 会把它用在每一本上。漫画的文件夹写 ComicInfo.xml。散放的漫画、小说不写。
func infoFile(t target, x applied, list []part) (name string, body []byte) {
	var doc any
	tail := ""
	switch t.kind {
	case "video":
		different, seasons := 0, false
		for _, p := range list {
			if !p.Same {
				different++
			}
			dir, _ := splitPart(p.ID)
			seasons = seasons || dir != ""
		}
		typ, num, _ := strings.Cut(x.info.SourceID, ":")
		show := typ == "tv"
		if x.info.Source != "tmdb" {
			// Bangumi 电影和番剧的编号不区分类型，不能等第二集到齐才认作剧集。
			_, _, season := names.ReadFolder(t.e.Name)
			_, seasonDir := names.ReadSeasonFolder(t.e.Name)
			show = t.series || seasons || different > 1 || season != nil || seasonDir ||
				len(list) > 0 && episodeEntryName(list[0].ID)
		}
		switch {
		case show && !t.e.IsDir, !show && different > 1:
			return "", nil
		case show:
			name, doc = "tvshow.nfo", nfoOf("tvshow", x)
		case t.e.IsDir:
			name, doc = "movie.nfo", nfoOf("movie", x)
		default:
			stem, _ := splitExt(t.e.Name)
			name, doc = stem+".nfo", nfoOf("movie", x)
		}
		if x.info.Source == "tmdb" { // Kodi 只认这一行网址，Jellyfin 也允许后面跟着它
			tail = "\nhttps://www.themoviedb.org/" + typ + "/" + num + "\n"
		}
	case "novel":
		books := map[string]bool{}
		for _, p := range list {
			stem, _ := splitExt(p.ID)
			books[names.Key(stem)] = true
		}
		if !t.e.IsDir || len(books) != 1 {
			return "", nil
		}
		name, doc = "metadata.opf", opfOf(x)
	case "comic":
		if !t.e.IsDir {
			return "", nil
		}
		name, doc = "ComicInfo.xml", comicInfoOf(x)
	default:
		return "", nil
	}
	b, err := xml.MarshalIndent(doc, "", "  ")
	if err != nil || len(name) > 255 {
		return "", nil
	}
	body = []byte(xml.Header + string(b) + "\n" + strings.TrimPrefix(tail, "\n"))
	if len(body) >= maxDesc { // 再大 Aleph 自己也不读
		return "", nil
	}
	return name, body
}

// nfoMark 写在文件开头：Kodi 见到它，单集的资料还会自己去查，不当成“资料已经齐了”。
const nfoMark = " Aleph [scrape url] "

type nfoDoc struct {
	XMLName  xml.Name
	Note     string     `xml:",comment"`
	Title    string     `xml:"title"`
	Original string     `xml:"originaltitle,omitempty"`
	Year     string     `xml:"year,omitempty"`
	Plot     string     `xml:"plot,omitempty"`
	Tagline  string     `xml:"tagline,omitempty"`
	Minutes  int        `xml:"runtime,omitempty"`
	Genres   []string   `xml:"genre"`
	Director []string   `xml:"director"`
	Writers  []string   `xml:"credits"`
	ID       nfoID      `xml:"uniqueid"`
	Actors   []nfoActor `xml:"actor"`
}

type nfoID struct {
	Type    string `xml:"type,attr"`
	Default bool   `xml:"default,attr"`
	Value   string `xml:",chardata"`
}

type nfoActor struct {
	Name  string `xml:"name"`
	Role  string `xml:"role,omitempty"`
	Order int    `xml:"order"`
	TMDB  string `xml:"tmdbid,omitempty"`
	Thumb string `xml:"thumb,omitempty"`
}

func nfoOf(root string, x applied) nfoDoc {
	it := x.info
	_, num, ok := strings.Cut(it.SourceID, ":")
	if !ok {
		num = it.SourceID
	}
	d := nfoDoc{XMLName: xml.Name{Local: root}, Note: nfoMark, Title: it.Title, Original: it.Original, Year: it.Year, Plot: it.Overview,
		Tagline: it.Tagline, Minutes: it.Minutes, Genres: it.Genres, ID: nfoID{it.Source, true, num}}
	for _, p := range x.cast {
		switch p.Job {
		case "director":
			d.Director = append(d.Director, p.Name)
		case "script", "original":
			d.Writers = append(d.Writers, p.Name)
		case "":
			a := nfoActor{Name: p.Name, Role: p.Role, Order: len(d.Actors), Thumb: p.Photo}
			if id, ok := strings.CutPrefix(p.Ref, "tmdb:"); ok {
				a.TMDB, a.Thumb = id, strings.Replace(p.Photo, "/w185/", "/h632/", 1) // 别的播放器自己去取，给它大一点的
			}
			d.Actors = append(d.Actors, a)
		}
	}
	return d
}

type opfDoc struct {
	XMLName xml.Name `xml:"package"`
	NS      string   `xml:"xmlns,attr"`
	Version string   `xml:"version,attr"`
	Unique  string   `xml:"unique-identifier,attr"`
	Note    string   `xml:",comment"`
	Meta    struct {
		DC      string   `xml:"xmlns:dc,attr"`
		OPF     string   `xml:"xmlns:opf,attr"`
		Title   string   `xml:"dc:title"`
		Authors []opfBy  `xml:"dc:creator"`
		About   string   `xml:"dc:description,omitempty"`
		Lang    string   `xml:"dc:language,omitempty"`
		Date    string   `xml:"dc:date,omitempty"`
		Tags    []string `xml:"dc:subject"`
		ID      struct {
			ID     string `xml:"id,attr"`
			Scheme string `xml:"opf:scheme,attr"`
			Value  string `xml:",chardata"`
		} `xml:"dc:identifier"`
	} `xml:"metadata"`
}

type opfBy struct {
	Role string `xml:"opf:role,attr"`
	Name string `xml:",chardata"`
}

// authorsOf 是书的作者，按资料里的顺序；没有时用起文件夹名的那一位。
func authorsOf(x applied) (out []string) {
	for _, p := range x.cast {
		if (p.Job == "author" || p.Job == "original" || p.Job == "art") && !slices.Contains(out, p.Name) {
			out = append(out, p.Name)
		}
	}
	if len(out) == 0 && x.info.Author != "" {
		out = []string{x.info.Author}
	}
	return out
}

func opfOf(x applied) opfDoc {
	d := opfDoc{NS: "http://www.idpf.org/2007/opf", Version: "2.0", Unique: "id", Note: " Aleph "}
	m := &d.Meta
	m.DC, m.OPF = "http://purl.org/dc/elements/1.1/", "http://www.idpf.org/2007/opf"
	m.Title, m.About, m.Lang, m.Date, m.Tags = x.info.Title, x.info.Overview, x.info.Lang, x.info.Year, x.info.Genres
	for _, n := range authorsOf(x) {
		m.Authors = append(m.Authors, opfBy{"aut", n})
	}
	m.ID.ID, m.ID.Scheme, m.ID.Value = "id", x.info.Source, x.info.SourceID
	return d
}

// comicInfoDoc 不写书名和话数：它管着整个文件夹，写了每一话都会变成同一个名字。
type comicInfoDoc struct {
	XMLName xml.Name `xml:"ComicInfo"`
	Note    string   `xml:",comment"`
	Series  string   `xml:"Series"`
	Summary string   `xml:"Summary,omitempty"`
	Year    string   `xml:"Year,omitempty"`
	Writer  string   `xml:"Writer,omitempty"`
	Genre   string   `xml:"Genre,omitempty"`
}

func comicInfoOf(x applied) comicInfoDoc {
	return comicInfoDoc{Note: " Aleph ", Series: x.info.Title, Summary: x.info.Overview, Year: x.info.Year,
		Writer: strings.Join(authorsOf(x), ", "), Genre: strings.Join(x.info.Genres, ", ")}
}
