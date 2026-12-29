const format = /(?:\.|\s+[·-]\s*)(?:azw3?|mobi|epub|pdf|cb[zr7]|zip|rar|7z|fb2|djvu|txt)$/i;
const domain = /^(?:https?:\/\/)?(?:[a-z0-9-]+\.)+[a-z]{2,}(?:\/[^\s]*)?$/i;
const group = /[（(【\[]([^()（）【】[\]]+)(?:[）)】\]]|$)/gu;

// 只去掉能认出的附注。出版年份、单独的版本名和副标题都可能用括号包着。
function clean(raw: string) {
  let text = raw.trim().replace(/\s+/gu, " ");
  for (;;) {
    const next = text.replace(/^《([^《》]+)》$/u, "$1").replace(format, "")
      .replace(group, (whole, body: string) => {
        const note = body.trim();
        // 下载建议名过长时，中间可能被省略，末尾仅留下半截域名和其余来源。
        const sites = note.replace(/^…(?:[a-z0-9.-]*[,，、])?\s*/iu, "");
        if (format.test("." + note) || sites.split(/[\s,，、;；]+/u).every(part => domain.test(part))) return "";
        if (/^(?:又名|别名|別名|原名|译名|譯名)\s*[:：]/u.test(note)) return "";
        if (/(?:全球|累计|累計|总|總)(?:发行量|發行量|销量|銷量|畅销|暢銷)|(?:重磅|倾情|傾情|聯合|联合)(?:推荐|推薦)/u.test(note)
          || /^[^，,]{1,10}版[，,](?:.{16,}[，,！!]|.*(?:…|\.{3}))/u.test(note)) return "";
        return whole;
      }).trim().replace(/\s+/gu, " ");
    // 书名截断后，来源标签前面的宣传语可能只有左括号。
    if (!next || next === text) return text;
    text = next;
  }
}

const number = String.raw`(?:[0-9０-９]{1,5}(?:[.．][0-9０-９]{1,2})?|[零〇一二三四五六七八九十百千两]{1,8})`;
const dash = String.raw`\s*[-－~～〜–—至]\s*`;
// 卷41～卷48、Vol.01-03、Ch.007.5。保留原文的单位和补零。
const prefix = new RegExp(String.raw`([卷巻册冊话話章]|(?<![a-z0-9])(?:vol(?:ume)?|ch(?:apter)?|part)\.?)\s*(${number})(?:${dash}(?:\1\s*)?(${number}))?$`, "iu");
// 第1至3卷、第1卷至第3卷。后一种的两个单位必须相同，不能把第1卷-第3话连成范围。
const suffix = new RegExp(String.raw`(第\s*)?(${number})(?:${dash}(?:第\s*)?(${number}))?\s*([部卷巻册冊话話章])(?:${dash}(?:第\s*)?(${number})\s*\4)?$`, "u");

function lastUnit(text: string) {
  const p = prefix.exec(text);
  if (p) {
    // “对话 2024”“画册 2”“长卷 2025”里的字属于书名。
    if (/\p{L}$/u.test(text.slice(0, p.index)) && (/^[册冊话話章]$/u.test(p[1])
      || /^[卷巻]$/u.test(p[1]) && /^(?:19|20)\d\d$/.test(p[2].normalize("NFKC")))) return;
    const space = /[a-z]$/i.test(p[1]) ? " " : "";
    return { start: p.index, unit: p[1], from: p[2], to: p[3], value: p[1] + space + p[2] + (p[3] ? "–" + p[3] : "") };
  }
  const s = suffix.exec(text);
  if (!s || s[3] && s[5]) return;
  if (!s[1] && (!/^[0-9０-９]/u.test(s[2]) || /[0-9０-９]$/u.test(text.slice(0, s.index)))) return;
  const end = s[3] || s[5];
  return { start: s.index, unit: s[4], from: s[2], to: end, value: (s[1] ? "第" : "") + s[2] + (end ? "–" + end : "") + s[4] };
}

// 复用标题清理的语法，避免书架和详情对同一个卷号有不同理解。
export function bookUnit(volume: string) {
  const value = volume.normalize("NFKC").trim();
  const match = lastUnit(value);
  if (match) return { ...match, parent: value.slice(0, match.start).trim() };
}

export function comicNameParts(raw: string): { title: string; volume: string } {
  const text = clean(raw);
  let title = text;
  const units: string[] = [];
  // 只从末尾读连续的部、卷、话，不拿书名里的年份或普通数字猜卷次。
  for (;;) {
    const unit = lastUnit(title.replace(/[\s)）】\]]+$/u, ""));
    if (!unit) break;
    const head = title.slice(0, unit.start).replace(/[\s(（【\[·:：_–—-]+$/u, "");
    if (!head) break;
    title = clean(head);
    units.unshift(unit.value.normalize("NFKC"));
  }
  // 括号里还写着副标题时保留整段，避免只去掉右半边。
  if (/[（(【\[][^)）】\]]*$/u.test(title)) return { title: text, volume: "" };
  if (units.length) {
    // 有卷次、两个中文名有共同的字，中间还连写着多词英文名时才按别名处理。
    const aliases = /^(\p{Script=Han}{2,20})[A-Z][a-zA-Z]+(?: [A-Z][a-zA-Z]+)+(\p{Script=Han}{2,20})$/u.exec(title);
    if (aliases && [...aliases[1]].some(c => aliases[2].includes(c))) title = aliases[1];
  }
  return { title, volume: units.join(" ") };
}

export function comicTitle(raw: string): string {
  const { title, volume } = comicNameParts(raw);
  return volume ? title + " · " + volume : title;
}
