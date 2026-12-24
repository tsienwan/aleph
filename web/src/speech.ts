import { useEffect, useState } from "react";

// 朗读用的是这台设备自带的声音（浏览器的 speechSynthesis），文字不发给别的服务。

const rateKey = "aleph.speak.rate";
const voiceKey = "aleph.speak.voice."; // 后面跟语言，每种语言各记一个声音

export const SPEEDS = [0.8, 1, 1.2, 1.5, 1.8, 2, 2.5];

export const canSpeak = () => "speechSynthesis" in window && "SpeechSynthesisUtterance" in window;

export function loadSpeed(): number {
  const n = Number(localStorage.getItem(rateKey) ?? 1);
  return n >= 0.5 && n <= 3 ? n : 1;
}
export const saveSpeed = (n: number) => localStorage.setItem(rateKey, String(n));

// scriptLang 按书里用的文字判断该用哪种语言的声音；分不出来时用页面的语言。
export function scriptLang(text: string): string {
  const s = text.slice(0, 6000);
  const count = (re: RegExp) => s.match(re)?.length ?? 0;
  const han = count(/\p{Script=Han}/gu);
  const kana = count(/[\p{Script=Hiragana}\p{Script=Katakana}]/gu);
  const hangul = count(/\p{Script=Hangul}/gu);
  const latin = count(/\p{Script=Latin}/gu);
  const page = document.documentElement.lang || "zh-CN";
  if (hangul > han && hangul > latin / 4) return "ko-KR";
  if (kana > (han + kana) * 0.1) return "ja-JP";
  if (han > latin / 4) return page.startsWith("zh") ? page : "zh-CN";
  return /^(zh|ja|ko)/.test(page) ? "en-US" : page;
}

const base = (lang: string) => lang.toLowerCase().split(/[-_]/)[0];

// useVoices 列出能读这种语言的声音，同一个地方的挨在一起，和书对得上的排前面。有的浏览器要等一会儿才给出来。
export function useVoices(lang: string): SpeechSynthesisVoice[] {
  const [list, setList] = useState<SpeechSynthesisVoice[]>([]);
  useEffect(() => {
    if (!canSpeak()) return;
    const place = (v: string) => v.toLowerCase().split(/[-_]/).slice(0, 2).join("-");
    const rank = (v: SpeechSynthesisVoice) => (place(v.lang) === place(lang) ? "" : place(v.lang));
    const read = () =>
      setList(
        speechSynthesis
          .getVoices()
          .filter((v) => base(v.lang) === base(lang))
          .sort((a, b) => rank(a).localeCompare(rank(b))),
      );
    read();
    speechSynthesis.addEventListener?.("voiceschanged", read);
    return () => speechSynthesis.removeEventListener?.("voiceschanged", read);
  }, [lang]);
  return list;
}

export const savedVoice = (lang: string) => localStorage.getItem(voiceKey + base(lang)) ?? "";
export const saveVoice = (lang: string, uri: string) => localStorage.setItem(voiceKey + base(lang), uri);

const longest = 160; // 一次最多读这么多字：太长的一句，有的浏览器读到一半会停住

// sentences 把一段文字切成一句一句，返回每句的起止位置；只有符号的不读。
export function sentences(text: string, lang: string): [number, number][] {
  const out: [number, number][] = [];
  const push = (a: number, b: number) => {
    while (b - a > longest) {
      const cut = text.slice(a, a + longest).search(/[，,、；;：:\s][^，,、；;：:\s]*$/);
      const to = a + (cut > 20 ? cut + 1 : longest);
      if (/[\p{L}\p{N}]/u.test(text.slice(a, to))) out.push([a, to]);
      a = to;
    }
    if (/[\p{L}\p{N}]/u.test(text.slice(a, b))) out.push([a, b]);
  };
  if ("Segmenter" in Intl) {
    let from = 0;
    for (const s of new Intl.Segmenter(lang, { granularity: "sentence" }).segment(text)) {
      // 紧跟着的前引号会被算在上一句末尾，把它让给下一句
      const to = s.index + s.segment.replace(/[“‘「『（(《\s]+$/, "").length;
      push(from, to);
      from = to;
    }
  } else for (const m of text.matchAll(/[^。！？!?.\n]+[。！？!?.]*[”’」』"'）)]*\s*/g)) push(m.index, m.index + m[0].length);
  return out;
}
