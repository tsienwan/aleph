import { t, tError } from "../i18n";
import { character } from "./characters";
import { ctl } from "./ctl";
import { pref } from "./prefs";
import { drawn, sceneNow } from "./scene";
import type { Scene } from "./scene";

// 和小葵聊天：发给后端 /sunny/chat，一边收一边交给 onText。后端那条路没有任何工具（internal/server/sunny.go）。

export interface Said {
  role: "user" | "assistant";
  text: string;
  at: number;
}

let lastAsk = -Infinity; // 你上次和她说话的时间：刚聊过就别再主动插嘴
export const sinceAsk = () => performance.now() - lastAsk;

/** scene 她现在看得到的：没同意让她看内容时，只知道你在用 Aleph。漫画的画面另外问；没同意就只说书名，后端没有位置也就取不到那一页。 */
const scene = (): Partial<Scene> => {
  const now = sceneNow(false);
  if (now.kind === "comic" && pref("pages") && drawn(now)) return now;
  if (!pref("context")) return { kind: "page" };
  return now.kind === "comic" ? { ...now, dir: "", name: "", file: "" } : sceneNow(true);
};

// 说完以后后端附带的：刚记住了哪条、你要忘的是不是这条、不肯记（像是密码）
export interface After {
  saved?: { id: string; text: string };
  forget?: { id: string; text: string };
  refused?: boolean;
}

async function post(body: object, signal: AbortSignal | undefined, onText: (t: string) => void): Promise<After> {
  const id = character();
  // 旧版服务端会拒绝不认识的 JSON 字段，查询参数能兼容旧版。
  const res = await fetch("/api/v1/sunny/chat" + (id === "sunny" ? "" : "?character=" + id), {
    method: "POST",
    credentials: "same-origin",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ lang: document.documentElement.lang, doing: ctl.doing, scene: scene(), tz: -new Date().getTimezoneOffset(), ...body }),
    signal,
  });
  if (!res.ok || !res.body) {
    const e = (await res.json().catch(() => null)) as { error?: { code?: string; message?: string } } | null;
    throw new Error(tError(e?.error?.code ?? "", e?.error?.message ?? t("请求失败（{status}）", { status: res.status })));
  }
  const reader = res.body.pipeThrough(new TextDecoderStream()).getReader();
  let buf = "";
  let after: After = {};
  for (;;) {
    const { done, value } = await reader.read();
    if (done) return after;
    buf += value;
    for (let i = buf.indexOf("\n\n"); i >= 0; i = buf.indexOf("\n\n")) {
      const line = buf.slice(0, i).replace(/^data: /, "");
      buf = buf.slice(i + 2);
      const ev = JSON.parse(line) as After & { t?: string; done?: boolean; error?: { code: string; message: string } };
      if (ev.error) throw new Error(tError(ev.error.code, ev.error.message));
      if (ev.t) onText(ev.t);
      if (ev.done) after = ev;
    }
  }
}

export function ask(text: string, signal: AbortSignal, onText: (t: string) => void) {
  lastAsk = performance.now();
  return post({ text }, signal, onText);
}

/** wonder 问她这会儿有没有忍不住想说的；没有就是空的，出错也当没有。 */
export async function wonder(): Promise<string> {
  let out = "";
  await post({ auto: true }, undefined, (s) => (out += s)).catch(() => null);
  return out.trim();
}

// 去 Agent 里继续：只带你自己打的那句话，先放进输入框，发不发由你。她的回答、字幕和正文都不带过去
// （那边的 Agent 能动工具，不能把不可信的内容悄悄塞给它）。
let handoff = "";
export const setHandoff = (s: string) => {
  handoff = s;
};
export const takeHandoff = () => {
  const s = handoff;
  handoff = "";
  return s;
};
