import { character, nameOf } from "./characters";
// 小葵什么时候说话、说什么。规则：
// 低频、短促；Agent 出字时不说；你在打字、翻历史、开菜单时不说；不排队，现在不能说的话直接丢掉；
// 她记得自己刚才在做什么（戳她时接着说），也记得你今天来过没有。不读对话内容，本机只存几个时间。
import { t } from "../i18n";
import { LINES, type Pool, type Said, type Topic } from "./lines";
import type { Mood } from "./sunny";
import { Voice } from "./voice";
import { skyPool, type Sky } from "./weather";

/** 页面告诉她的事：真的空闲（没在等回答、没在停、没断线）、空对话页、这一轮的编号。 */
export interface Context {
  idle: boolean;
  fresh: boolean;
  runId: string | null;
}

/** Body：她身体那一边（sunny.ts）给说话这边看的东西。 */
export interface Body {
  pose(): string;
  moving(): boolean;
  shown(): boolean; // 画着、没在让开
  wave(): void;
  where(): { x: number; ground: number; CH: number; sit: number; W: number; ox: number };
  composer(): HTMLElement | null;
}

// 本机记住的：有没有介绍过自己、上次见面是什么时候（分钟）、哪天打过招呼。不存任何对话内容。
const MEM = "aleph.sunny.mem";
interface Mem {
  v: 1;
  introduced: boolean;
  lastSeen: number;
  greetedDay: string;
}
function loadMem(): Mem {
  try {
    const m = JSON.parse(localStorage.getItem(MEM) ?? "null") as Mem | null;
    if (m && m.v === 1) return m;
  } catch {
    // 无痕模式、存储坏了：当作第一次见面，只放在内存里
  }
  return { v: 1, introduced: false, lastSeen: 0, greetedDay: "" };
}
function today() {
  const d = new Date();
  return `${d.getFullYear()}-${d.getMonth() + 1}-${d.getDate()}`;
}

const MIN = 60_000;
const HOUR = 60 * MIN;
// 戳她时接着她刚才的事说，这件事过了多久就忘了
const TOPIC_TTL: Record<Topic, number> = { petals: 30_000, song: 30_000, half: 30_000, held: 20_000, sleep: 12_000, sit: 10_000, run: 5_000, walk: 0 };
const AUTO = 4; // 优先级 ≥ 4 的是她自己主动说的（打招呼、陪你等、碎碎念）

export class Chatter {
  readonly voice: Voice;
  on = true; // 设置里的“让小葵说话”
  muted = false; // 正在和你聊天：碎碎念先停
  sky: Sky | null = null; // 外面的天气
  private skyAt = -Infinity; // 上次提起天气的时间：隔三个小时再说
  private heldAt = -Infinity; // 上次被拎时开口的时间
  ctx: Context = { idle: true, fresh: false, runId: null };
  private mood: Mood = "idle";
  private mem = loadMem();
  private autoSaid: number[] = []; // 最近 60 秒里她自己主动说的（最多 2 句）；戳她、等你批准不限
  private lastAuto = -Infinity;
  private used = new Map<string, number>(); // 每句话上次说的时间：30 分钟内不重复（戳她的除外）
  private lastOf = new Map<string, string>(); // 每组上一句：不连着说同一句
  private lastInput = -Infinity;
  private lastScroll = -Infinity;
  private composing = false;
  private pending: { at: number; run: () => void } | null = null; // 先有动作再开口：动作开始后过一会儿才说
  private topic: { t: Topic; at: number } | null = null;
  private pokes: number[] = [];
  private lastPokeLine = -Infinity;
  private idleFrom = performance.now(); // 这一段真的空闲从什么时候开始（你一动就重新算）
  private muses = 0; // 这一段空闲里碎碎念了几句
  private lastMuse = -Infinity;
  private moodFrom = performance.now();
  private waitRolled = ""; // 哪一轮已经抽过“陪你等”
  private askSaid = "";
  private greetBy = -1; // 进页面后多久之内找机会打招呼，过了就算了；-1 是还没开始算（模型还在下载）

  constructor(
    host: HTMLElement,
    private body: Body,
  ) {
    this.voice = new Voice(host);
    window.addEventListener("scroll", this.onScroll, { passive: true });
    window.addEventListener("pagehide", this.remember);
    document.addEventListener("visibilitychange", this.onVisible);
  }

  dispose() {
    this.remember();
    this.dock(this.body.composer(), null);
    window.removeEventListener("scroll", this.onScroll);
    window.removeEventListener("pagehide", this.remember);
    document.removeEventListener("visibilitychange", this.onVisible);
    this.voice.dispose();
  }

  set calm(v: boolean) {
    this.voice.calm = v;
  }

  /** dock 换到另一个输入框上（或者离开输入框，next 是 null）。 */
  dock(prev: HTMLElement | null, next: HTMLElement | null) {
    prev?.removeEventListener("input", this.onInput);
    prev?.removeEventListener("compositionstart", this.onCompose);
    prev?.removeEventListener("compositionend", this.onCompose);
    next?.addEventListener("input", this.onInput);
    next?.addEventListener("compositionstart", this.onCompose);
    next?.addEventListener("compositionend", this.onCompose);
    this.composing = false;
    this.cancel();
  }

  // ---------- 记忆 ----------

  private save() {
    try {
      localStorage.setItem(MEM, JSON.stringify(this.mem));
    } catch {
      // 存不下就只记在内存里
    }
  }
  /** remember 记下“现在还见着面”（离开页面、切到后台时）。分钟精度就够了。 */
  private remember = () => {
    this.mem.lastSeen = Math.floor(Date.now() / MIN) * MIN;
    this.save();
  };
  private onVisible = () => {
    if (document.visibilityState === "hidden") {
      this.remember();
      this.cancel();
      return;
    }
    // 切出去很久再回来（页面一直开着）：当作重新见面
    if (Date.now() - this.mem.lastSeen >= 4 * HOUR) this.greetBy = performance.now() + 12_000;
    this.pending = null;
  };

  // ---------- 你在做什么 ----------

  private onInput = () => {
    this.lastInput = performance.now();
    this.userActive();
    this.cancel();
  };
  private onCompose = (e: Event) => {
    this.composing = e.type === "compositionstart";
    this.onInput();
  };
  private onScroll = () => {
    this.lastScroll = performance.now();
    if (this.voice.line && this.farFromBottom()) this.cancel(); // 气泡比她更怕挡字：一往上翻就收起
  };
  private farFromBottom() {
    if (!this.body.composer()) return false; // 只有站在输入框上时，往上翻才会让气泡压到正文
    const d = document.documentElement;
    return d.scrollHeight - (window.innerHeight + window.scrollY) > 32;
  }
  private userActive() {
    this.idleFrom = performance.now();
    this.muses = 0;
  }

  cancel() {
    this.voice.hide();
    this.pending = null;
  }

  // ---------- 页面和身体告诉她的事 ----------

  setMood(m: Mood) {
    if (m === this.mood) return;
    this.mood = m;
    this.moodFrom = performance.now();
    this.pending = null;
    this.userActive(); // 刚答完你多半在读，空闲也从头算
    // Agent 开始出字、断线：马上闭嘴，把舞台交给正文
    if (m === "talk" || m === "wait") this.cancel();
    // 她自己主动说的话，状态一变就收起
    else if (this.voice.line && this.voice.line.prio >= AUTO) this.cancel();
    if (m === "ask" && this.ctx.runId && this.askSaid !== this.ctx.runId) {
      const run = this.ctx.runId;
      this.later(550, () => {
        // 手举起来再说；一轮只说一次
        if (this.mood === "ask" && this.speak("ask", 2)) this.askSaid = run;
      });
    }
  }

  /** done：一轮答完了，等了多少秒。 */
  done(secs: number) {
    if (secs >= 30 && Math.random() < 0.4) this.later(700, () => this.speak("longDone", 4, true));
  }

  /** poke：被戳了一下。before 是戳之前她在做的动作。 */
  poke(before: string) {
    const now = performance.now();
    this.userActive();
    this.pokes = this.pokes.filter((x) => now - x < 8000);
    this.pokes.push(now);
    const n = this.pokes.length;
    if (n > 3 || now - this.lastPokeLine < 700) return; // 连戳四下以后只有动作
    let pool: Said[] | null = null;
    const tp = this.topic && now - this.topic.at < TOPIC_TTL[this.topic.t] ? this.topic.t : before === "walk" || before === "run" ? "walk" : null;
    if (n === 1 && tp) pool = LINES.pokeAfter[tp];
    this.topic = null;
    // 先愣一下、睁开眼再说
    this.later(550, () => {
      if (this.say(pool ?? LINES[n === 1 ? "poke1" : n === 2 ? "poke2" : "poke3"], n === 1 && tp ? `pokeAfter.${tp}` : `poke${n}`, 3, false)) this.lastPokeLine = performance.now();
    });
  }

  /** doing 她刚才在做什么（还没忘的话）。 */
  doing(): string | null {
    const now = performance.now();
    if (this.topic && now - this.topic.at < TOPIC_TTL[this.topic.t]) return this.topic.t;
    return this.pokes.length && now - this.pokes[this.pokes.length - 1] < 8000 ? "poked" : null;
  }

  /** held：被拎起来了。过一会儿再开口，手放得快就不说了；一次最多两句。 */
  held(show: string) {
    this.userActive();
    const now = performance.now();
    this.topic = { t: "held", at: now };
    this.voice.hide();
    this.pending = null;
    if (Math.random() < (now - this.heldAt < 20_000 ? 0.2 : 0.5)) {
      this.later(show === "good" ? 1500 : 800, () => {
        if (this.say(LINES[show === "good" ? "heldGood" : show === "scare" ? "heldScare" : "heldFuss"], "held", 3)) this.heldAt = performance.now();
        if (Math.random() < 0.4) this.later(8000, () => this.say(LINES.heldLong, "heldLong", 3));
      });
    }
  }
  /** released：放下来了。没来得及说的就不说了。 */
  released(ground: boolean) {
    this.pending = null;
    this.topic = { t: "held", at: performance.now() };
    if (this.voice.line) this.voice.hide();
    else if (ground && Math.random() < 0.25) this.later(700, () => this.say(LINES.landed, "landed", 3));
  }

  /** free 说一句现成的话（模型写的），规则和碎碎念一样。 */
  free(text: string): boolean {
    return this.say([{ key: text }], "free", 6, true);
  }

  /** act：她刚做完（或正要开始）一个空闲小动作，看要不要配一句碎碎念。 */
  act(kind: "think" | "thought" | "waved" | "arrive" | "ranArrive" | "sat" | "sitting" | "yawned") {
    const now = performance.now();
    if (kind === "ranArrive") this.topic = { t: "run", at: now };
    if (kind === "sat") this.topic = { t: "sit", at: now };
    if (kind === "yawned") this.topic = { t: "sleep", at: now };
    // 数花瓣数到一半被打断（托腮结束）：自己接一句
    if (kind === "thought") {
      if (this.topic?.t === "petals" && now - this.topic.at < 8000 && Math.random() < 0.5) this.later(300, () => this.speak("museDone", 6, true));
      return;
    }
    if (!this.museOK(now, kind === "yawned")) return;
    let pool: Pool | null =
      kind === "think" ? "muse"
      : kind === "waved" ? "stand"
      : kind === "arrive" ? (Math.random() < 0.4 ? "hum" : "arrive")
      : kind === "ranArrive" ? "ranArrive"
      : kind === "sat" ? "sit"
      : kind === "sitting" ? (Math.random() < 0.5 ? "muse" : "sit")
      : kind === "yawned" ? "yawned"
      : null;
    if (!pool) return;
    // 托腮想事、站着发呆时，有时会说起天气
    if ((pool === "muse" || pool === "stand") && Math.random() < 0.4 && this.skyDue()) pool = this.skyNow();
    // 先有动作再开口：托腮托稳了、坐下晃两下腿、跑完站稳、哈欠打完再说
    const delay = kind === "think" ? 700 : kind === "sat" ? 1500 : kind === "ranArrive" || kind === "arrive" ? 350 : 200;
    this.later(delay, () => {
      if (this.speak(pool, 6)) {
        if (pool.startsWith("sky")) this.skyAt = performance.now();
        this.lastMuse = performance.now();
        this.muses++;
      }
    });
  }

  private skyDue() {
    return !!this.sky && performance.now() - this.skyAt > 3 * HOUR;
  }
  private skyNow(): Pool {
    return skyPool(this.sky!);
  }

  private museOK(now: number, yawn: boolean) {
    // 空闲 90 秒以后才开始（打哈欠本来就是 45 秒没人理才有，不用再等），两句之间至少 4 分钟，一段空闲最多 3 句，每次小动作 30% 的机会
    if (!this.on || this.muted || this.voice.calm || !this.ctx.idle || this.mood !== "idle") return false;
    if ((!yawn && now - this.idleFrom < 90_000) || now - this.lastMuse < 4 * MIN || this.muses >= 3) return false;
    return Math.random() < 0.3;
  }

  // ---------- 每帧 ----------

  tick(now: number) {
    const b = this.body.where();
    this.voice.tick(now, b.x + b.ox, b.ground, b.CH, b.sit, b.W, b.ox);
    if (this.voice.line && !this.allowed(this.voice.line.prio, now, true)) this.cancel();
    if (this.pending && now >= this.pending.at) {
      const p = this.pending;
      this.pending = null;
      p.run();
    }
    if (!this.on) return;
    // 进页面（或者隔了很久回来）后稳定 2 秒：打个招呼
    if (this.greetBy < 0) this.greetBy = now + 12_000;
    if (now < this.greetBy) {
      if (this.ctx.idle && this.mood === "idle" && now - this.lastInput > 2000 && now - this.lastScroll > 2000 && now > this.greetBy - 10_000 && this.greet()) this.greetBy = 0;
    } else this.greetBy = 0;
    // 同一轮等了 25 秒以上（想事情或工具在跑）：35% 的机会陪你等一句，每轮只抽一次
    const run = this.ctx.runId;
    if (run && (this.mood === "think" || this.mood === "tool") && now - this.moodFrom > 25_000 && this.waitRolled !== run) {
      this.waitRolled = run;
      if (Math.random() < 0.35) this.speak("wait", 5);
    }
  }

  private greet(): boolean {
    if (!this.allowed(4, performance.now(), false)) return false;
    const m = this.mem;
    const gap = Date.now() - m.lastSeen;
    const day = today();
    let ok = false;
    // 挥手，过 400 毫秒开口；真的说出来了才记下，没说成（你刚好开始打字）下次再打招呼
    const met = (intro = false) => () => {
      m.greetedDay = day;
      if (intro) m.introduced = true;
      this.remember();
      // 当天第一次见面，打完招呼有一半的机会接着说天气
      if (!intro && this.skyDue() && Math.random() < 0.5)
        this.later(3400, () => {
          if (this.speak(this.skyNow(), 4, true)) this.skyAt = performance.now();
        });
    };
    if (!m.introduced) {
      ok = this.say(LINES.intro, "intro", 4, true, 400, met(true));
    } else if (m.greetedDay !== day && gap >= 4 * HOUR) {
      // 打招呼和“回来啦”共用每天一次
      const h = new Date().getHours();
      const pool: Pool = gap >= 48 * HOUR ? "longBack" : this.ctx.fresh ? "greetPlain" : h >= 5 && h < 11 ? "morning" : h < 13 && h >= 11 ? "noon" : h >= 13 && h < 18 ? "afternoon" : h >= 18 && h < 23 ? "evening" : "night";
      ok = this.say(LINES[pool], pool, 4, true, 400, met());
    } else if (m.greetedDay === day && gap >= 4 * HOUR) {
      ok = this.say(LINES[gap >= 48 * HOUR ? "longBack" : "back"], "back", 4, true, 400, met());
    } else return true; // 刚见过：不用说
    if (ok) this.body.wave();
    return ok;
  }

  // ---------- 说 ----------

  private later(ms: number, fn: () => void) {
    this.pending = { at: performance.now() + ms, run: fn }; // 只留最新的一件，不排队
  }

  private speak(pool: Pool, prio: number, chain = false) {
    return this.say(LINES[pool], pool, prio, chain);
  }

  /** allowed 现在能不能说（或者继续说）这个优先级的话。 */
  private allowed(prio: number, now: number, going: boolean) {
    if (!this.on || !this.body.shown()) return false;
    if (this.mood === "talk" || this.mood === "wait") return false;
    if (this.composing || now - this.lastInput < 3000) return false;
    if (this.farFromBottom() || document.querySelector("[role=dialog], dialog[open]")) return false;
    if (String(window.getSelection() ?? "")) return false;
    if (going) return true;
    if (prio >= AUTO) {
      if (this.muted) return false;
      // 她自己主动开口：你在写东西、刚滚动过、她在走路时都不说
      const box = this.body.composer();
      const ta = box?.querySelector("textarea");
      if (ta?.value || box?.querySelector(".tray") || document.activeElement === ta) return false;
      if (now - this.lastScroll < 2000 || this.body.moving()) return false;
    }
    return true;
  }

  /** say 从一组里挑一句说。chain 是同一段表演里的下一句（不受 45 秒间隔和自主上限的限制）。 */
  private say(pool: Said[], name: string, prio: number, chain = false, delay = 0, said?: () => void): boolean {
    const now = performance.now();
    if (!this.allowed(prio, now, false)) return false;
    const cur = this.voice.line;
    const poke = name.startsWith("poke");
    // 一次一个气泡，只有更要紧的话能打断；再戳她一下、或者同一段表演里的下一句，可以顶掉自己的上一句
    if (cur && prio >= cur.prio && !((poke || chain) && cur.prio === prio)) return false;
    this.autoSaid = this.autoSaid.filter((x) => now - x < 60_000);
    const auto = prio >= AUTO;
    if (auto && !chain && (this.autoSaid.length >= 2 || now - this.lastAuto < 45_000)) return false;
    const fresh = pool.filter((x) => x.key !== this.lastOf.get(name) && (poke || now - (this.used.get(x.key) ?? -Infinity) > 30 * MIN));
    const pick = (fresh.length ? fresh : poke ? pool : [])[Math.floor(Math.random() * (fresh.length || (poke ? pool.length : 0)))];
    if (!pick) return false;
    const go = () => {
      const b = this.body.where();
      const ok = this.voice.say({ text: t(pick.key, { name: nameOf(character()) }), prio, tone: pick.tone }, performance.now(), b.x + b.ox, b.W, b.CH);
      if (ok) said?.();
      return ok;
    };
    if (delay) {
      // 先挥手，过一会儿再出字
      this.later(delay, () => {
        if (this.allowed(prio, performance.now(), false)) go();
      });
    } else if (!go()) return false;
    if (auto) {
      this.autoSaid.push(now);
      this.lastAuto = now;
    }
    this.used.set(pick.key, now);
    this.lastOf.set(name, pick.key);
    if (pick.topic) this.topic = { t: pick.topic, at: now };
    return true;
  }
}
