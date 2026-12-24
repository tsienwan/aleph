package names

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// maxName 是片名最多占的字节数。加上年份、季集、清晰度和扩展名以后，离各种存储的上限还有余地
// （加密存储按编码规则算，一段名字大约只能有 143 字节）。
const maxName = 90

// wide 把文件名里不能用的符号换成长得一样的全角字，免得片名只有一个“?”时变成空的。
var wide = map[rune]rune{'*': '＊', '?': '？', '"': '＂', '<': '＜', '>': '＞', '|': '｜', ':': '：'}

// Clean 把片名整理成能当文件夹名、文件名的样子。整理两次和一次的结果相同；什么都不剩时返回空字符串。
// 界面上显示的、交给 Lumibox 的都是它的结果，别处不要另写一套。
func Clean(s string) string {
	out := make([]rune, 0, min(len(s), 256))
	space := false
	put := func(r rune) {
		if space && len(out) > 0 {
			out = append(out, ' ')
		}
		space = false
		out = append(out, r)
	}
	rs := []rune(s)
	for i, r := range rs {
		switch {
		case r == '/' || r == '\\' || unicode.IsSpace(r) || invisible(r):
			space = true
		case r == utf8.RuneError || !unicode.IsGraphic(r):
			// 控制字符、看不见的字符、反向书写符、读坏的字节
		case r == ':' && i+1 < len(rs) && unicode.IsSpace(rs[i+1]):
			space = true
			put('-')
			space = true
		default:
			if w, ok := wide[r]; ok {
				r = w
			}
			put(r)
		}
		if len(out) > 4*maxName {
			break
		}
	}
	t := trimName(string(out))
	if reserved(t) {
		// Windows 上的设备名，带扩展名也不行。先加下划线再截断，不然会超长
		i := strings.IndexByte(t, '.')
		if i < 0 {
			i = len(t)
		}
		t = strings.TrimRight(t[:i], " ") + "_" + t[i:]
	}
	if len(t) > maxName {
		n := maxName
		for !utf8.RuneStart(t[n]) {
			n--
		}
		// 不把附加符号和它的字母切开
		for n > 0 {
			r, _ := utf8.DecodeRuneInString(t[n:])
			if !unicode.IsMark(r) {
				break
			}
			_, w := utf8.DecodeLastRuneInString(t[:n])
			n -= w
		}
		t = trimName(t[:n])
	}
	return t
}

// trimName 去掉两头的空格和点，以及开头的 ^（媒体库用它标记并排放的一集）。
func trimName(s string) string {
	return strings.TrimRight(strings.TrimLeft(s, " .^"), " .")
}

func reserved(s string) bool {
	base, _, _ := strings.Cut(s, ".")
	base = strings.ToUpper(strings.TrimRight(base, " "))
	switch base {
	case "CON", "PRN", "AUX", "NUL", "CONIN$", "CONOUT$":
		return true
	}
	if rest, ok := strings.CutPrefix(base, "COM"); ok || strings.HasPrefix(base, "LPT") {
		if !ok {
			rest = base[3:]
		}
		return len(rest) == 1 && rest[0] >= '0' && rest[0] <= '9' || rest == "¹" || rest == "²" || rest == "³"
	}
	return false
}

// plain 是带附加符号的字母去掉符号以后的样子：资源名里常常不写符号。
var plain = func() map[rune]string {
	m := map[rune]string{'ß': "ss", 'æ': "ae", 'œ': "oe", 'ø': "o", 'đ': "d", 'ð': "d", 'þ': "th", 'ł': "l", 'ı': "i", '&': "and"}
	for to, from := range map[string]string{
		"a": "àáâãäåāăą", "c": "çćĉċč", "d": "ď", "e": "èéêëēĕėęě", "g": "ĝğġģ", "h": "ĥħ", "i": "ìíîïĩīĭį", "j": "ĵ", "k": "ķ", "l": "ĺļľ",
		"n": "ñńņň", "o": "òóôõöōŏő", "r": "ŕŗř", "s": "śŝşšș", "t": "ţťŧț", "u": "ùúûüũūŭůűų", "w": "ŵ", "y": "ýÿŷ", "z": "źżž",
	} {
		for _, r := range from {
			m[r] = to
		}
	}
	return m
}()

// Key 把片名变成比较用的样子：去掉空格和标点，统一大小写、全半角和附加符号，& 当成 and。
// 不换算简体和繁体，也不去掉季。没有字的名字得到空字符串，它和谁都不算相同。
func Key(s string) string {
	var sb strings.Builder
	sb.Grow(len(s))
	for _, r := range s {
		r = fold(r)
		if r < 0x80 && isWord(r) {
			sb.WriteByte(byte(r))
			continue
		}
		if p, ok := plain[r]; ok {
			sb.WriteString(p)
			continue
		}
		if isCJK(r) || r > 0x80 && !invisible(r) && (unicode.IsLetter(r) || unicode.IsNumber(r)) {
			sb.WriteRune(r)
		}
	}
	return sb.String()
}

// Same 报告两个片名是不是同一个。
func Same(a, b string) bool {
	k := Key(a)
	return k != "" && k == Key(b)
}
