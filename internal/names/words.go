package names

// 认标记用的词表。加词之前先在 testdata/releases.txt 里加用例：片名里也可能有这些字。

// class 是标记的种类，判断类型时用。
type class uint8

const (
	cNoise   class = iota // 站点、发布渠道这类，和内容没有关系
	cVideo                // 清晰度、片源、视频编码、字幕：是影视的证据
	cAudio                // 音频编码。片子里也有，单独出现才说明是音乐
	cEdition              // 版本：导演剪辑版、加长版，常常写在年份前面
	cLang                 // 语言
	cMovie                // “电影”这类说明词
	cSeries               // “电视剧”“综艺”这类说明词
	cGenre                // “纪录片”“动漫”：说明词，但说不出是电影还是剧集
	cBook                 // 书、漫画、有声书
	cSoft                 // 软件、音乐专辑
)

type tag struct {
	class class
	weak  bool // 片名里也常见的词：旁边挨着别的标记才算
	soft  bool // cVideo：漫画、小说的资源名里也常写，不能拿来证明是影视
	res   int  // 清晰度的高度
}

// latinTags 是单独成词的外文标记（全小写）。
var latinTags = map[string]tag{}

func init() {
	add := func(t tag, words ...string) {
		for _, w := range words {
			latinTags[w] = t
		}
	}
	add(tag{class: cVideo, res: 2160}, "4k", "uhd")
	add(tag{class: cVideo, res: 4320}, "8k")
	add(tag{class: cVideo, res: 1440}, "2k", "qhd")
	add(tag{class: cVideo, res: 1080}, "fhd")
	add(tag{class: cVideo, soft: true}, "webrip")
	add(tag{class: cVideo}, "webdl", "bluray", "bdrip", "brrip", "bdremux", "bdmv", "bdiso", "remux", "dvdrip", "dvdscr", "dvdiso",
		"dvd", "dvd5", "dvd9", "hddvd", "hdtv", "hdtvrip", "tvrip", "pdtv", "hdrip", "hdcam", "camrip", "hdts", "hdtc", "x264", "x265", "h264", "h265",
		"hevc", "avc", "av1", "vp9", "xvid", "divx", "hdr", "hdr10", "hdr10plus", "hdr10p", "dovi", "hlg", "10bit", "8bit", "12bit", "hi10p", "hi10",
		"ma10p", "vfr", "webhd", "hdma", "ddp", "eac3", "truehd", "atmos")
	add(tag{class: cVideo, weak: true}, "web", "hd", "sd", "bd", "dv", "sdr", "ts", "tc", "cam", "r5", "sub", "subs", "subbed", "dubbed", "hq", "hfr", "nf", "amzn",
		"dsnp", "hmax", "atvp", "baha", "bilibili", "ntsc", "pal", "vostfr", "multisub", "multisubs", "softsub", "hardsub")
	add(tag{class: cAudio}, "flac", "aac", "ac3", "dts", "dtsx", "lpcm", "ost")
	add(tag{class: cAudio, weak: true}, "opus", "pcm", "ma", "dd", "audio", "audios", "dual", "multi", "dl", "kbps", "320k", "ogg")
	add(tag{class: cEdition, weak: true}, "extended", "uncut", "unrated", "remastered", "imax", "criterion", "theatrical", "3d", "hsbs", "sbs", "limited", "hybrid", "regraded", "opm")
	add(tag{class: cLang, weak: true}, "french", "truefrench", "german", "english", "korean", "japanese", "chinese", "mandarin", "cantonese", "hindi", "italian", "spanish",
		"russian", "ita", "eng", "jpn", "kor", "chi", "fre", "ger", "esp", "gb", "big5", "chs", "cht", "jp", "jpsc", "jptc", "sc", "tc", "cn", "tw", "hk", "en", "ja", "vff", "vf", "vfq", "vo")
	add(tag{class: cNoise, weak: true}, "tv", "repack", "proper", "internal", "complete", "final", "end", "fin", "batch", "v2", "v3", "rerip", "readnfo", "nfo", "sample",
		"mkv", "mp4", "avi", "ass", "srt", "pgs", "raw", "raws", "komplett", "integrale", "ona", "ex", "at", "x", "b", "global", "viutv", "iqiyi", "youku", "bbc", "nhk", "cctv", "abema", "cr", "crunchyroll")
	add(tag{class: cBook}, "epub", "mobi", "azw3", "pdf", "cbz", "cbr", "kindle", "audiobook", "mp3", "m4b", "ape", "manga", "txt")
	add(tag{class: cSoft}, "x64", "x86", "win32", "win64", "crack", "cracked", "keygen", "portable", "soundtrack")
}

// phrases 是几个词连着才算的标记；词之间可以是空格、点、下划线、短横。按第一个词查。
var phrases = map[string][]phrase{
	"tv":          {{words: []string{"series"}, tag: tag{class: cSeries}}, {words: []string{"mini", "series"}, tag: tag{class: cSeries}}},
	"ultimate":    {{words: []string{"cut"}, tag: tag{class: cEdition}}, {words: []string{"edition"}, tag: tag{class: cEdition}}},
	"special":     {{words: []string{"edition"}, tag: tag{class: cEdition}}},
	"anniversary": {{words: []string{"edition"}, tag: tag{class: cEdition}}},
	"mini":        {{words: []string{"series"}, kind: mDone}},
	"miniseries":  {{kind: mDone}},
	"web":         {{words: []string{"dl"}, tag: tag{class: cVideo}}, {words: []string{"rip"}, tag: tag{class: cVideo}}},
	"blu":         {{words: []string{"ray"}, tag: tag{class: cVideo}}},
	"bd":          {{words: []string{"rip"}, tag: tag{class: cVideo}}},
	"br":          {{words: []string{"rip"}, tag: tag{class: cVideo}}},
	"dvd":         {{words: []string{"rip"}, tag: tag{class: cVideo}}},
	"hd":          {{words: []string{"tv"}, tag: tag{class: cVideo}}, {words: []string{"rip"}, tag: tag{class: cVideo}}},
	"h":           {{words: []string{"264"}, tag: tag{class: cVideo}}, {words: []string{"265"}, tag: tag{class: cVideo}}},
	"x":           {{words: []string{"264"}, tag: tag{class: cVideo}}, {words: []string{"265"}, tag: tag{class: cVideo}}},
	"dolby":       {{words: []string{"vision"}, tag: tag{class: cVideo}}, {words: []string{"atmos"}, tag: tag{class: cVideo}}},
	"dts":         {{words: []string{"hd"}, tag: tag{class: cAudio}}},
	"director's":  {{words: []string{"cut"}, tag: tag{class: cEdition}}},
	"directors":   {{words: []string{"cut"}, tag: tag{class: cEdition}}},
	"director":    {{words: []string{"s", "cut"}, tag: tag{class: cEdition}}},
	"extended":    {{words: []string{"cut"}, tag: tag{class: cEdition}}, {words: []string{"edition"}, tag: tag{class: cEdition}}},
	"theatrical":  {{words: []string{"cut"}, tag: tag{class: cEdition}}},
	"criterion":   {{words: []string{"collection"}, tag: tag{class: cEdition}}},
	"the":         {{words: []string{"complete", "series"}, kind: mComplete}, {words: []string{"complete", "seasons"}, kind: mComplete}, {words: []string{"movie"}, kind: mMovie}, {words: []string{"final", "season"}, kind: mSeasonMaybe}, {words: []string{"final", "cut"}, tag: tag{class: cEdition}}},
	"complete":    {{words: []string{"series"}, kind: mComplete}, {words: []string{"seasons"}, kind: mComplete}},
	"final":       {{words: []string{"season"}, kind: mSeasonMaybe}},
	"box":         {{words: []string{"set"}, kind: mCollection}},
	"boxset":      {{kind: mCollection}},
	"trilogy":     {{kind: mCollection}},
	"collection":  {{kind: mCollection}},
	"anthology":   {{kind: mCollection}},
	"duology":     {{kind: mCollection}},
	"quadrilogy":  {{kind: mCollection}},
	"gekijouban":  {{kind: mMovie}},
	"movie":       {{kind: mMovie}},
	"movies":      {{kind: mCollection}},
	"specials":    {{kind: mSpecial}},
	"tokuten":     {{kind: mSpecial}},
	"first":       {{words: []string{"season"}, kind: mSeason, n: 1}},
	"second":      {{words: []string{"season"}, kind: mSeason, n: 2}},
	"third":       {{words: []string{"season"}, kind: mSeason, n: 3}},
	"fourth":      {{words: []string{"season"}, kind: mSeason, n: 4}},
}

type phrase struct {
	words []string // 第一个词后面还要跟着的词
	kind  markKind // 不写就是普通标记，用 tag
	tag   tag
	n     int
}

// seasonWords 后面跟数字是第几季。
var seasonWords = map[string]bool{"season": true, "seasons": true, "staffel": true, "saison": true, "temporada": true, "stagione": true, "series": true}

// cjkTag 是中文标记。一整段中文全由这些词拼成才算标记：“国语中字”算，“国语老师”不算。
type cjkTag struct {
	w []rune
	tag
	kind markKind
}

var cjkTags = map[rune][]cjkTag{}

func init() {
	add := func(k markKind, t tag, words ...string) {
		for _, w := range words {
			r := []rune(w)
			list := cjkTags[r[0]]
			i := 0
			for i < len(list) && len(list[i].w) >= len(r) {
				i++ // 长的排前面，先认长的
			}
			list = append(list, cjkTag{})
			copy(list[i+1:], list[i:])
			list[i] = cjkTag{w: r, tag: t, kind: k}
			cjkTags[r[0]] = list
		}
	}
	add(mTag, tag{class: cVideo}, "蓝光", "藍光", "蓝光版", "原盘", "原盤", "全高清", "标清", "杜比视界", "杜比全景声", "杜比", "高码", "高码率", "高码版", "帧", "臻彩",
		"双语字幕", "中文字幕", "中英字幕", "中英双字", "中英双字幕", "中英雙字", "官方中字", "内嵌", "內嵌", "内封", "內封", "外挂", "外掛")
	add(mTag, tag{class: cVideo, soft: true}, "高清", "高清版", "超清", "中字", "双字", "雙字", "字幕", "官方", "特效", "无水印", "無水印", "无字幕", "無字幕", "无字")
	add(mTag, tag{class: cVideo}, "国语", "國語", "粤语", "粵語", "国粤", "国英", "国日", "双音", "双音轨", "多音轨", "音轨", "台配", "中配", "国配", "普通话",
		"国语版", "粤语版", "國語版", "粵語版", "国语配音", "配音")
	add(mTag, tag{class: cVideo, soft: true}, "英国", "中英", "日英", "双语", "雙語", "英语", "日语", "韩语", "法语", "德语", "泰语",
		"简体", "簡體", "繁体", "繁體", "简中", "繁中", "简繁", "簡繁", "简日", "簡日", "繁日", "简英", "繁英", "中日", "日文", "中文", "英文")
	add(mTag, tag{class: cEdition}, "导演剪辑版", "導演剪輯版", "导演版", "加长版", "加長版", "未删减", "未删减版", "未刪減版", "未刪減", "无删减", "无删减版", "無刪減", "無刪減版", "完整版", "修复版", "修復版", "终极版", "終極版", "重映版", "院线版", "上下集",
		"正式版", "抢先版", "未分级版", "未分级", "纪念版", "珍藏版", "收藏版", "典藏版", "胶片版", "删减版", "修复")
	add(mTag, tag{class: cMovie}, "电影", "電影", "影片", "国产电影", "动画电影", "美国电影", "韩国电影", "日本电影", "香港电影", "剧情片", "动作片", "喜剧片", "爱情片", "科幻片", "悬疑片", "恐怖片", "惊悚片", "战争片", "犯罪片", "奇幻片")
	add(mTag, tag{class: cSeries}, "电视剧", "電視劇", "连续剧", "連續劇", "国产剧", "國產劇", "美剧", "美劇", "英剧", "日剧", "日劇", "韩剧", "韓劇", "港剧", "港劇", "台剧", "泰剧", "短剧", "短劇", "微短剧", "网剧", "網劇", "古装剧", "综艺", "綜藝", "真人秀", "剧集",
		"ドラマ", "金曜ドラマ", "土曜ドラマ", "水曜ドラマ", "日曜劇場", "連続ドラマ")
	add(mTag, tag{class: cGenre}, "纪录片", "紀錄片", "大型纪录片", "动漫", "動漫", "动画", "動畫", "动画片", "番剧", "番劇", "国漫", "國漫", "日漫", "新番", "央视", "央視", "国家地理", "国家地理频道")
	add(mTag, tag{class: cGenre}, "国产", "國產", "纪录电影")
	add(mTag, tag{class: cNoise}, "版", "完", "终", "終", "先导片", "加更", "加更版", "纯享版", "会员版", "招募", "招募翻译", "检索用", "搜索用", "漫画改", "漫画改编", "漫改", "小说改编", "网络小说改编", "同名小说改编", "连载", "連載", "连载中", "更新中")
	add(mDone, tag{}, "完结", "完結", "已完结", "已完結", "大结局", "大結局", "全剧终", "全剧", "全劇")
	add(mCollection, tag{}, "合集", "合辑", "合輯", "全系列", "系列", "系列合集")
	add(mCollection, tag{weak: true}, "上下部") // 也可能是一部片的上下两截
	add(mTag, tag{class: cBook}, "漫画", "漫畫", "小说", "小說", "有声书", "有聲書", "有声小说", "广播剧", "廣播劇", "评书", "电子书", "單行本", "单行本", "全本")
	add(mTag, tag{class: cSoft}, "破解版", "绿色版", "安装包", "无损", "無損")
	add(mSpecial, tag{}, "番外", "番外篇", "特别篇", "特別篇", "特典", "特典映像", "总集篇", "總集篇")
	add(mSeasonMaybe, tag{}, "最终季", "最終季", "最终章", "最終章", "终季", "終季", "完结篇", "完結篇", "完结季")
}

// 出现在哪里都算的几类词：不当标记切片名，只用来判断类型。
var (
	movieWords = words("剧场版", "劇場版", "电影版", "電影版", "大电影", "大電影", "극장판")
	setWords   = words("三部曲", "四部曲", "五部曲", "六部曲", "七部曲", "八部曲", "两部曲", "二部曲", "3部曲", "4部曲", "5部曲", "全系列")
	bookWords  = words("有声书", "有聲書", "有声小说", "广播剧", "单行本")
	classWords = words("教程", "课程", "課程", "公开课", "網課", "网课")
	musicWords = words("原声带", "原聲帶", "专辑", "專輯")
	groupWords = words("字幕", "压制", "壓制", "工作室", "汉化", "漢化", "搬运", "论坛", "論壇", "资源", "組", "组", "社", "sub", "raws", "fans", "studio", "encode", "team", "house", "&")
	adWords    = words("发布", "發布", "首发", "首發", "天堂", "之家", "下载", "下載", "影视网", "电影网", "影院", "资源网", "电影港", "字幕网")
)

func words(list ...string) [][]rune {
	out := make([][]rune, len(list))
	for i, w := range list {
		out[i] = []rune(w)
	}
	return out
}

// aloneTags 只有自己占一整对方括号时才算标记：[大陆]、[剧场版]。
var aloneTags = map[string]class{"大陆": cGenre, "大陸": cGenre, "内地": cGenre, "港台": cGenre, "香港": cGenre, "台湾": cGenre, "臺灣": cGenre, "欧美": cGenre, "歐美": cGenre,
	"日本": cGenre, "韩国": cGenre, "韓國": cGenre, "美国": cGenre, "英国": cGenre, "剧场版": cMovie, "劇場版": cMovie, "电影版": cMovie, "電影版": cMovie, "映画": cMovie, "movie": cMovie}

// channels 是写在片名前面的电视台。
var channels = map[string]bool{"bbc": true, "nhk": true, "pbs": true, "cctv": true}

// tailWords 是常跟在中文名后面、和它合成一个片名的外文词：“雾港来信 Zero”不能拆成两个名字。
var tailWords = map[string]bool{"zero": true, "one": true, "two": true, "returns": true, "reborn": true, "begins": true, "origin": true, "origins": true,
	"alternative": true, "extra": true, "plus": true, "max": true, "next": true, "go": true, "online": true, "movie": true, "final": true, "story": true,
	"stories": true, "girls": true, "boys": true, "alter": true, "side": true, "again": true, "forever": true, "love": true, "club": true, "project": true, "show": true, "season": true, "live": true}

// 视频文件的扩展名；别的认得的扩展名也从名字里去掉，但不说明是影视。
var (
	videoExt = map[string]bool{"mkv": true, "mp4": true, "avi": true, "ts": true, "m2ts": true, "mov": true, "wmv": true, "rmvb": true, "rm": true, "flv": true, "webm": true, "m4v": true, "mpg": true, "mpeg": true, "vob": true}
	bookExt  = map[string]bool{"pdf": true, "epub": true, "mobi": true, "azw3": true, "azw": true, "fb2": true, "txt": true, "cbz": true, "cbr": true, "cb7": true, "docx": true, "mp3": true, "m4a": true, "m4b": true, "ape": true, "wav": true}
	otherExt = map[string]bool{"iso": true, "zip": true, "rar": true, "7z": true, "exe": true, "dmg": true, "apk": true, "flac": true, "torrent": true, "srt": true, "ass": true, "ssa": true, "sup": true, "vtt": true, "nfo": true, "sub": true, "idx": true, "mka": true, "cue": true, "jpg": true, "png": true, "webp": true}
)

// 网址的顶级域。第二组也是常见的词，要更小心：“[纸鸢物语.TV]”不是网址。
var (
	tlds      = map[string]bool{"com": true, "net": true, "org": true, "cn": true, "xyz": true, "vip": true, "club": true, "site": true, "pro": true, "io": true, "biz": true}
	tldsShort = map[string]bool{"cc": true, "tv": true, "me": true, "co": true, "top": true, "info": true, "la": true, "app": true, "live": true}
)
