import type { BotJob, ModelPick } from "../../api";

// 新建智能体时填的内容，存在这台设备上：
// now 是表单里正在写的；sent 是点了“创建”、还没有结果的，建好就丢掉，没建成就放进 back，下次点“新建”时回到表单里。

export interface BotForm {
  name: string;
  duty: string;
  persona: string;
  face: string;
  home: string;
  pick: ModelPick;
  target?: { version: 1; url: string; instance: string }; // 推荐入口提交时明确选中的面板和容器
  job?: BotJob; // 上次没建成的那一个，改好以后接着做完
}
interface Box {
  now?: BotForm;
  sent: Record<string, BotForm>;
  back: BotForm[];
}

const KEY = "aleph.bot.form"; // 退出登录时清掉（offline.ts）
const flying = new Set<string>(); // 这一页里还没有回音的

function change<T>(f: (b: Box) => T): T {
  let b: Box = { sent: {}, back: [] };
  try {
    b = { ...b, ...(JSON.parse(localStorage.getItem(KEY) || "{}") as Partial<Box>) };
  } catch {
    // 存坏了就当没有
  }
  const was = JSON.stringify(b);
  const out = f(b);
  if (JSON.stringify(b) !== was)
    try {
      localStorage.setItem(KEY, JSON.stringify(b));
    } catch {
      // 存不下就算了
    }
  return out;
}

export const jobKey = (p: { host: string; profile?: string }) => `${p.host}/${p.profile}`;
export function jobPath(host: string, profile: string, panel?: string) {
  const url = panel || change((b) => b.sent[jobKey({ host, profile })]?.target?.url);
  return `/hostower/bots/${encodeURIComponent(host)}/${encodeURIComponent(profile)}` + (url ? "?url=" + encodeURIComponent(url) : "");
}

// takeForm 是打开空表单时该放什么：上次没写完的，或者没建成的。
export const takeForm = () => change((b) => (b.now ??= b.back.shift()));
export const keepForm = (f: BotForm) => change((b) => void (b.now = f.name.trim() || f.duty.trim() || f.persona.trim() ? f : undefined));

// holdForm 在点“创建”时调用；返回的编号等有了回音再换成那个智能体的（tieForm）。
export function holdForm(f: BotForm): string {
  const k = `?${Date.now()}`;
  flying.add(k);
  change((b) => {
    b.sent[k] = f;
    if (!f.target) b.now = undefined;
  });
  return k;
}
export function tieForm(k: string, job: BotJob) {
  flying.delete(k);
  change((b) => {
    if (b.sent[k]) b.sent[jobKey(job)] = b.sent[k];
    delete b.sent[k];
  });
}

// pullForm 取出交出去的那一份；backForm 是把它放回去，等下次点“新建”。
export function pullForm(k: string): BotForm | undefined {
  flying.delete(k);
  return change((b) => {
    const f = b.sent[k];
    delete b.sent[k];
    return f;
  });
}
export function backForm(k: string, job?: BotJob) {
  const f = pullForm(k);
  if (f) change((b) => void b.back.push({ ...f, job }));
  return f;
}

// openForms 是交出去还没有结果的。发出去以后一直没有回音（页面中途关掉了）的，放回去。
export function openForms(): string[] {
  const all = change((b) => Object.keys(b.sent));
  for (const k of all) if (k.startsWith("?") && !flying.has(k) && Date.now() - Number(k.slice(1)) > 60_000) backForm(k);
  return all.filter((k) => !k.startsWith("?"));
}
