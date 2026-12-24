// 外挂字幕：把 srt、vtt、ass/ssa 的文字转成一条条字幕（开始、结束、文字），交给播放器显示。
// 只取文字和时间：样式、位置、特效都不要；ass 里画图形的行跳过。这个文件不依赖别的模块，方便单独测试。

export interface Cue {
  start: number; // 秒
  end: number;
  text: string; // 纯文字，可以有换行
}

export interface SubInfo {
  id: string; // 文件名
  label: string; // 文件名里视频名和扩展名之间的部分，比如 chs、en；没有时为空
  format: string; // srt | vtt | ass | ssa
  name?: string; // 视频里自带的字幕：字幕轨的名字
  embedded?: boolean; // 视频里自带的字幕，id 是“embed:N”，label 是语言代码
  default?: boolean;
}

// 字幕轨常用 ISO 639-2 的旧写法（ger、fre、chi），浏览器的 Intl.DisplayNames 只认 deu、fra、zho 这种。
const bibliographic: Record<string, string> = {
  alb: "sqi", arm: "hye", baq: "eus", bur: "mya", chi: "zho", cze: "ces", dut: "nld", fre: "fra", geo: "kat",
  ger: "deu", gre: "ell", ice: "isl", mac: "mkd", mao: "mri", may: "msa", per: "fas", rum: "ron", slo: "slk", tib: "bod", wel: "cym",
};

// langName 把语言代码说成界面语言里的名字（eng → 英语），认不出时原样返回。
export function langName(code: string, uiLang: string): string {
  if (!code) return "";
  try {
    const name = new Intl.DisplayNames([uiLang], { type: "language" }).of(bibliographic[code.toLowerCase()] ?? code);
    return name && name.toLowerCase() !== code.toLowerCase() ? name : code;
  } catch {
    return code;
  }
}

// 字幕文件名里常见的简写：不是标准的语言代码，或者撞上了别的语言（sc 本来是撒丁语）。
const alias: Record<string, string> = {
  chs: "zh-Hans", sc: "zh-Hans", gb: "zh-Hans", cn: "zh-Hans", "zh-cn": "zh-Hans", "zh-sg": "zh-Hans", 简: "zh-Hans", 简体: "zh-Hans", 简中: "zh-Hans",
  cht: "zh-Hant", tc: "zh-Hant", big5: "zh-Hant", "zh-tw": "zh-Hant", "zh-hk": "zh-Hant", 繁: "zh-Hant", 繁体: "zh-Hant", 繁體: "zh-Hant", 繁中: "zh-Hant",
  jp: "ja", jap: "ja", kr: "ko",
};

// subLang 把外挂字幕文件名里的那一段说成语言的名字：zh → 中文，chs&eng → 简体中文 + 英语，en.forced → 英语 · forced。
// 只有开头那一截当语言看（后面的 sdh 是“听障用”，不是南库尔德语）；认不出来时返回空字符串。
export function subLang(label: string, uiLang: string): string {
  const [first, ...rest] = label.trim().replace(/_/g, "-").split(/[. ]+/);
  const names = first.split(/[&+]|-(?=(?:en|eng|chs|cht|jpn|kor)$)/i).map((code) => {
    const c = code.toLowerCase();
    try {
      return new Intl.DisplayNames([uiLang], { type: "language", fallback: "none" }).of(alias[c] ?? bibliographic[c] ?? code) ?? "";
    } catch {
      return ""; // 根本不是语言代码的写法
    }
  });
  return names.every(Boolean) ? [names.join(" + "), ...rest].join(" · ") : "";
}

// time 把“01:02:03,456”“02:03.456”“1:02:03.45”这样的时间说成秒；认不出时是 NaN。
function time(s: string): number {
  const m = /^(?:(\d+):)?(\d{1,2}):(\d{1,2})(?:[,.](\d{1,3}))?$/.exec(s.trim());
  if (!m) return NaN;
  const frac = m[4] ? Number(m[4]) / 10 ** m[4].length : 0;
  return Number(m[1] ?? 0) * 3600 + Number(m[2]) * 60 + Number(m[3]) + frac;
}

const entities: Record<string, string> = { amp: "&", lt: "<", gt: ">", quot: '"', apos: "'", nbsp: " " };

// clean 去掉标签和 {\…} 这样的特效代码，把实体还原成字符。
function clean(s: string): string {
  return s
    .replace(/\{\\[^}]*\}/g, "")
    .replace(/<[^>]*>/g, "")
    .replace(/&(amp|lt|gt|quot|apos|nbsp);/g, (_, e: string) => entities[e])
    .split("\n")
    .map((l) => l.trim())
    .filter(Boolean)
    .join("\n");
}

// srt 和 vtt 的格式差不多：空行隔开的一段段，每段里带“-->”的一行是时间，下面几行是文字。
function parseSrt(text: string): Cue[] {
  const out: Cue[] = [];
  for (const block of text.split(/\n[ \t]*\n/)) {
    const lines = block.split("\n");
    const i = lines.findIndex((l) => l.includes("-->"));
    if (i < 0) continue;
    const [a, b] = lines[i].split("-->");
    const start = time(a);
    const end = time(b.trim().split(/\s+/)[0] ?? ""); // vtt 的时间后面可能跟着位置设置
    const body = clean(lines.slice(i + 1).join("\n"));
    if (!Number.isNaN(start) && !Number.isNaN(end) && end > start && body) out.push({ start, end, text: body });
  }
  return out;
}

// ass、ssa：[Events] 里“Format:”一行说明每一列是什么，“Dialogue:”行按它拆开，最后一列是文字（文字里可以有逗号）。
function parseAss(text: string): Cue[] {
  const out: Cue[] = [];
  let inEvents = false;
  let fields: string[] = [];
  for (const raw of text.split("\n")) {
    const line = raw.trim();
    if (line.startsWith("[")) {
      inEvents = line.toLowerCase() === "[events]";
      continue;
    }
    if (!inEvents) continue;
    if (/^format\s*:/i.test(line)) {
      fields = line.slice(line.indexOf(":") + 1).split(",").map((f) => f.trim().toLowerCase());
      continue;
    }
    if (!/^dialogue\s*:/i.test(line) || fields.length === 0) continue;
    const cols = line.slice(line.indexOf(":") + 1).split(",");
    const textAt = fields.indexOf("text");
    if (textAt < 0 || cols.length < fields.length) continue;
    const value = (name: string) => cols[fields.indexOf(name)] ?? "";
    const body = cols.slice(textAt).join(",");
    if (/\{[^}]*\\p[1-9]/.test(body)) continue; // 画图形的行
    const start = time(value("start"));
    const end = time(value("end"));
    const words = clean(body.replace(/\\[Nn]/g, "\n").replace(/\\h/g, " "));
    if (!Number.isNaN(start) && !Number.isNaN(end) && end > start && words) out.push({ start, end, text: words });
  }
  // 特效字幕常把同一句叠好几层，只留一层。
  const seen = new Set<string>();
  return out
    .filter((c) => {
      const key = `${c.start}|${c.end}|${c.text}`;
      if (seen.has(key)) return false;
      seen.add(key);
      return true;
    })
    .sort((x, y) => x.start - y.start);
}

// parseSubtitle 按格式拆出字幕。text 已经按编码解好（见 files.ts 的 decodeText）。
export function parseSubtitle(format: string, text: string): Cue[] {
  const s = text.replace(/^\uFEFF/, "").replace(/\r\n?/g, "\n");
  return format === "ass" || format === "ssa" ? parseAss(s) : parseSrt(s);
}

const zhHans = /^(chs|sc|gb|zh|zho|chi|zh-?cn|zh-?hans|简|简体|简中|chs&eng|简英)/i;
const zhHant = /^(cht|tc|big5|zh-?tw|zh-?hk|zh-?hant|繁|繁体|繁中|繁體)/i;
const english = /^(en|eng|english|英)/i;
// 其余语言的代码较短，容易撞上别的词（de 和 default），所以要求代码后面是结尾或分隔符
const tagged = (codes: string, names: string) => new RegExp(`^((${codes})($|[-_ .&])|${names})`, "i");
const langTags: [string, RegExp][] = [
  ["hant", zhHant], // 先认繁体：“zh-tw”也以 zh 开头
  ["hans", zhHans],
  ["en", english],
  ["ja", tagged("ja|jp|jpn", "japanese|日本語|日文|日语")],
  ["ko", tagged("ko|kor", "korean|한국어|韩语|韓語")],
  ["fr", tagged("fr|fre|fra", "french|français|francais|法语")],
  ["de", tagged("de|ger|deu", "german|deutsch|德语")],
];
const tagOf = (l: string) => langTags.find(([, re]) => re.test(l))?.[0];

// 每种界面语言按顺序想要的字幕：中文界面先简体、再繁体，繁体界面反过来；别的语言先找自己的，再找英文。
const wantByLang: Record<string, string[]> = { zh: ["hans", "hant"], "zh-TW": ["hant", "hans"], en: ["en"] };

// pickSubtitle 选一个默认打开的字幕：先按界面语言找，找不到就选没写语言的，再不然选第一个。
export function pickSubtitle(subs: SubInfo[], uiLang: string): SubInfo | undefined {
  const want = wantByLang[uiLang] ?? (uiLang.startsWith("zh") ? wantByLang.zh : [uiLang, "en"]);
  // 内嵌字幕的名字（“简体中文”“繁體”）比语言代码（chi）说得更细，先看名字
  const tags = (s: SubInfo) => (s.name ? [s.name, s.label] : [s.label]);
  for (const ok of want) {
    const hit = subs.find((s) => {
      for (const l of tags(s)) {
        const tag = tagOf(l);
        if (tag) return tag === ok;
      }
      return false;
    });
    if (hit) return hit;
  }
  // 外挂字幕是特意放的，语言对不上也打开；内嵌的只在标了默认时打开，免得自动放一条看不懂的语言
  return subs.find((s) => !s.embedded && s.label === "") ?? subs.find((s) => !s.embedded) ?? subs.find((s) => s.default);
}
