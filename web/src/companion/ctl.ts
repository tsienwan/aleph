import { character, onCharacter } from "./characters";
import { haptic } from "../haptics";
import { STILL, mainMoves, modelFile, still } from "./files";
import type { Context } from "./chatter";
import { onPrefs, pref } from "./prefs";
import type { Cat, Mode, Side, Spot } from "./spot";
import { aside, defaultSpot, saveSpot, savedSpot, spotOf } from "./spot";
import type { Cue, Form, Mood, Sunny } from "./sunny";
import type { Sky } from "./weather";

// 全应用只有一个小葵，由这里管：一块画布、一份模型，在 Agent 输入框和自己的浮动层之间搬（和全局唯一的 <video> 一个办法）。
// 她待在哪、怎么被拎起来、松手后去哪、什么时候先让开，都在这里；身体怎么动在 sunny.ts。
// three.js 和模型第一次要显示时才下载；加载失败就安静地不显示，不影响别的功能。

const calmQuery = window.matchMedia("(prefers-reduced-motion: reduce)");
const EDGE_IN = 56; // 松手时身体中线离屏幕边不到这么多：只从边上探出半个头
const TUCK_IN = 18; // 再靠外：收起来
const PEEK_W = 0.42; // 探头时露出来的那半个头有多宽、多高（身高的比例），点按区只盖住它
const PEEK_H = 0.68;
const PEEK_IN = 0.3; // 模型还没到时，静态图的挂点在屏幕边里面多远（和 sunny.ts 的 PEEK.into 一样）
const HOME_UP = 64; // 在和 Agent 对话的页面松手时，脚离输入框上沿不到这么高：站回输入框上
const PEEK_UP = 0.71; // 露出来的半个头，中间比（歪过去之前的）脚底高这么多个身高

export interface View {
  mode: Mode | "held" | "dock" | "off"; // dock 是站在 Agent 输入框上，off 是没显示
  chat: boolean;
  side: Side; // 聊天框开在哪边
  ready: boolean; // 模型加载好了
  home: boolean; // 在和 Agent 对话的页面，她是不是站在输入框上（对话最后几行要给她让出位置）
}


// idle 等浏览器闲下来（最多等一秒半）
const idle = () =>
  new Promise<void>((ok) => {
    if ("requestIdleCallback" in window) window.requestIdleCallback(() => ok(), { timeout: 1500 });
    else setTimeout(ok, 300); // Safari 没有 requestIdleCallback
  });

// 会话页底下占着那一行的：平时是输入框，查找时是查找条
const SEAT = ".agent-main > .composer, .agent-main > .find-bar";
const shown = (q: string) => [...document.querySelectorAll(q)].map((x) => x.getBoundingClientRect()).find((r) => r.height > 0);

class Ctl {
  private stage = document.createElement("div");
  private layer: HTMLElement | null = null;
  private hit: HTMLButtonElement | null = null;
  private img: HTMLImageElement | null = null; // 模型到之前的静态图
  private sunny: Sunny | null = null;
  private loading = false;
  private broken = false;
  private fails = 0; // 连着几次没下成
  private perch: HTMLElement | null = null; // Agent 输入框给她留的位置；页面上没有这个输入框时是 null
  private slot: HTMLElement | null = null; // 她正站在上面时就是 perch；被拎走了是 null
  private grab = document.createElement("div"); // 站在输入框上时盖在她身上的那块，按住能拎起来
  private grabX = NaN;
  private agent: { mood: Mood; ctx: Context } = { mood: "idle", ctx: { idle: true, fresh: false, runId: null } };
  private cat: Cat | null = null; // null 是不该出现的页面
  private spot: Spot = defaultSpot("page");
  private held: { id: number; x: number; y: number; tx: number; ty: number; vx: number; t: number; from: Spot; home: boolean; k: number } | null = null; // home：从输入框上拎起来的
  private x = 0; // 脚底现在画在屏幕哪里
  private y = 0;
  private hop = 0; // 换地方时跳起来多高
  private chat = false;
  private sky: Sky | null = null;
  private capTop = 0; // 手机上聊天胶囊的上沿，她站在上面；0 是留在原地
  private onMove: (() => void) | null = null; // 聊天框摆在她身边时，她换了地方要跟着摆
  private busyPage = false; // 正在看片、看书：她不自己找话说
  private blocked = false;
  private timer = 0;
  private loadNo = 0;
  private subs = new Set<() => void>();
  private view: View = { mode: "off", chat: false, side: "right", ready: false, home: !savedSpot("chat") };

  constructor() {
    this.stage.className = "sunny-stage";
    this.stage.setAttribute("aria-hidden", "true");
    this.grab.className = "sunny-grab";
    this.grab.addEventListener("pointerdown", this.down);
    this.grab.addEventListener("pointermove", this.move);
    this.grab.addEventListener("pointerup", this.up);
    this.grab.addEventListener("pointercancel", this.lost);
    this.grab.addEventListener("lostpointercapture", this.lost);
    this.grab.addEventListener("contextmenu", (e) => e.preventDefault());
    // 手指在她身上上下滑照样滚动页面；按住拎起来以后才不让页面跟着动
    this.grab.addEventListener("touchmove", (e) => this.held && e.cancelable && e.preventDefault(), { passive: false });
  }

  // ---------- 给界面看的状态 ----------

  subscribe = (f: () => void) => {
    this.subs.add(f);
    return () => {
      this.subs.delete(f);
    };
  };
  snapshot = () => this.view;
  private emit() {
    this.grab.classList.toggle("on", !!this.slot || !!this.held?.home);
    // 收着时先不下载她的模型，但小把手已经在了，要算“收起来”
    const tucked = this.wanted() && !this.slot && !this.held && this.spot.mode === "tucked";
    const mode: View["mode"] = tucked ? "tucked" : !this.visible() ? "off" : this.slot ? "dock" : this.held ? "held" : this.spot.mode;
    const o = this.view;
    const home = this.held ? o.home : this.perch ? !!this.slot : !savedSpot("chat"); // 拎着的时候先不收位置，免得正文跳一下
    const v: View = { mode, chat: this.chat, side: this.chatSide(), ready: !!this.sunny, home };
    if (o.mode === v.mode && o.chat === v.chat && o.side === v.side && o.ready === v.ready && o.home === v.home) return;
    this.view = v;
    this.subs.forEach((f) => f());
  }

  // ---------- 挂上、换页面 ----------

  /** mount：登录后最外层挂上浮动层和那个透明的按钮。 */
  mount(layer: HTMLElement, hit: HTMLButtonElement) {
    this.layer = layer;
    this.hit = hit;
    layer.prepend(this.stage);
    const off = [
      onPrefs(() => this.refresh()),
      onCharacter(() => { if (!this.sunny) this.refresh(); }),
      this.on(window, "resize", () => this.settle(false)),
      this.on(document, "fullscreenchange", () => this.check()),
      this.on(hit, "pointerdown", this.down),
      this.on(hit, "pointermove", this.move),
      this.on(hit, "pointerup", this.up),
      this.on(hit, "pointercancel", this.lost),
      this.on(hit, "lostpointercapture", this.lost),
      this.on(hit, "contextmenu", (e: Event) => e.preventDefault()),
      this.on(hit, "keydown", this.key),
      this.on(hit, "click", (e: MouseEvent) => e.detail === 0 && this.tap()), // 键盘按回车、空格
      this.on(calmQuery, "change", () => this.sunny && (this.sunny.calm = calmQuery.matches)),
    ];
    this.timer = window.setInterval(() => this.check(), 400);
    this.refresh();
    return () => {
      off.forEach((f) => f());
      window.clearInterval(this.timer);
      this.sunny?.dispose();
      this.sunny = null;
      this.img?.remove();
      this.img = null;
      this.letGo();
      this.loadNo++;
      this.loading = false;
      this.layer = this.hit = null;
      this.chat = false;
      this.stage.remove();
      this.stage.replaceChildren();
      this.emit();
    };
  }
  private on<T extends EventTarget>(el: T, name: string, f: (e: never) => unknown) {
    const g = f as EventListener;
    el.addEventListener(name, g);
    return () => el.removeEventListener(name, g);
  }

  /** page：现在是哪一类页面；null 是不该出现的页面。reading 是正在看片或看书。 */
  page(cat: Cat | null) {
    if (cat === this.cat) return;
    this.cat = cat;
    this.busyPage = cat !== null && cat !== "page";
    if (this.held) this.lost();
    if (this.chat) this.closeChat();
    if (cat && !this.perch) this.spot = spotOf(cat);
    this.refresh();
  }

  /** dock：Agent 的输入框给她留了位置：平时站在上面，上次被拎到边上的就还待在边上。返回的函数是把位置收回去。 */
  dock(perch: HTMLElement) {
    this.letGo();
    this.perch = perch;
    this.chat = false;
    perch.append(this.grab);
    const s = savedSpot("chat");
    if (s) {
      this.spot = s;
      this.refresh();
    } else this.sit();
    return () => {
      if (this.perch !== perch) return;
      const free = !this.slot;
      this.perch = this.slot = null;
      this.letGo();
      this.grab.remove();
      this.agent = { mood: "idle", ctx: { idle: true, fresh: false, runId: null } };
      if (free) {
        // 换一段对话时输入框会马上再挂上来：等一下再看是不是真的走了，免得她来回跑
        queueMicrotask(() => {
          if (this.perch) return;
          this.sunny?.setMood("idle");
          if (this.cat) this.spot = spotOf(this.cat);
          this.refresh();
        });
        return;
      }
      this.layer?.prepend(this.stage);
      if (this.cat) this.spot = spotOf(this.cat);
      this.applyDock();
      this.refresh();
    };
  }
  // sit 站到输入框上。x 是从手里放下来的时候脚在屏幕哪里，就落在那里
  private sit(x?: number) {
    if (!this.perch) return;
    const from = this.y;
    this.slot = this.perch;
    this.slot.prepend(this.stage);
    this.stage.classList.remove("sunny-free");
    this.stage.style.transform = "";
    this.img?.remove(); // 在别的位置等模型时放的静态图
    this.img = null;
    this.grabX = NaN;
    this.applyDock(x);
    this.refresh();
    if (x === undefined || calmQuery.matches) return;
    const down = this.perch.closest(".composer")!.getBoundingClientRect().top - from;
    this.stage.animate([{ transform: `translateY(${-down}px)` }, { transform: "none" }], { duration: 170, easing: "cubic-bezier(0.4, 0, 1, 1)" });
  }
  // goHome 拖回输入框上，或者选了“回到默认的位置”
  private goHome(x?: number) {
    const back = !this.view.home;
    this.letGo();
    saveSpot("chat", null);
    this.sit(x);
    if (!back) return;
    // 对话最后几行给她让出了位置：本来就在最下面的话跟着往下，别让她压着字
    const doc = document.documentElement;
    requestAnimationFrame(() => doc.scrollHeight - window.innerHeight - window.scrollY < 220 && window.scrollTo({ top: doc.scrollHeight, behavior: calmQuery.matches ? "auto" : "smooth" }));
  }
  // letGo 手里没有东西了：按着的、拎着的都不算数，屏幕边的提示也收掉
  private letGo() {
    if (this.press) window.clearTimeout(this.press.timer);
    this.press = this.held = null;
    if (this.layer) this.layer.dataset.hint = "";
  }
  private applyDock(x?: number) {
    const s = this.sunny;
    if (!s) return;
    if (this.slot) {
      const box = this.slot.closest<HTMLElement>(".composer");
      s.onStep = () => this.cover();
      s.dock(box, x === undefined || !box ? undefined : x - box.getBoundingClientRect().left);
      s.setContext(this.agent.ctx, pref("talk"));
      if (x === undefined) s.setMood(this.agent.mood);
      else this.after(); // 先让她落地站稳
      this.cover();
    } else {
      this.stage.classList.add("sunny-free");
      s.dock(null);
      s.onStep = (dt) => this.step(dt);
      this.settle(true);
      s.redraw(); // 马上画出摆好的样子：和刚拿走的静态图接得上，不会先看到她直直站着
    }
  }

  /** agentState：Agent 这一轮的状态（只有站在输入框上时有用）。 */
  agentState(mood: Mood, ctx: Context, tool = "") {
    this.agent = { mood, ctx };
    this.sunny?.setTool(tool);
    this.tell();
    if (this.acting) this.sunny?.setMood(mood);
  }
  cue(c: Cue, secs?: number) {
    if (this.acting) this.sunny?.cue(c, secs);
  }
  // acting：她这会儿跟不跟着 Agent 的进度演。站在输入框上、或者被放到页面上站着时演；从边上探着头、拎着、和她聊天时不演
  private get acting() {
    return !!this.slot || (!!this.perch && !this.chat && !this.held && this.spot.mode === "stand");
  }
  // after 被放下来、聊完天以后，等她站稳了再接着演 Agent 现在的样子
  private after() {
    window.setTimeout(() => {
      if (!this.perch || this.held || this.chat) return;
      this.sunny?.setMood("idle");
      if (this.acting) this.sunny?.setMood(this.agent.mood);
    }, 700);
  }
  // tell 告诉她现在忙不忙：该不该说话由她自己按这个决定
  private tell() {
    const c = this.agent.ctx;
    const ctx = !this.perch || this.chat ? { idle: !this.busyPage && !this.chat, fresh: false, runId: null } : this.acting ? c : { idle: c.idle, fresh: false, runId: null };
    this.sunny?.setContext(ctx, pref("talk"));
  }

  // ---------- 显示、让开 ----------

  private wanted() {
    if (!pref("show") || this.broken || !this.layer) return false;
    return !!this.perch || (!!this.cat && pref("everywhere"));
  }
  private visible() {
    return this.wanted() && !!this.sunny;
  }

  private refresh() {
    if (this.wanted() && !this.sunny && !this.loading && (this.slot || this.spot.mode !== "tucked" || this.chat)) this.load();
    if (!this.wanted() && this.chat) this.closeChat();
    this.tell();
    this.check(true);
    if (!this.slot) this.settle(false);
    this.emit();
  }

  private load() {
    if (this.loading) return; // 还没下完时又拖她、又点她，不能再建一个
    this.loading = true;
    const layer = this.layer;
    const no = ++this.loadNo; // 载入期间整个收掉过：这一次作废
    const stale = () => no !== this.loadNo;
    let made: Sunny | null = null;
    // 脚本、模型和动作同时开始下。你没有点名找她时，等页面自己忙完再搭起来（解模型、建画布会占住页面一会儿）
    const code = import("./sunny");
    const files = Promise.all([modelFile(), mainMoves()]);
    for (const p of [code, files]) p.catch(() => null); // 出错在下面统一处理
    const calmDown = this.slot || this.chat || this.press ? Promise.resolve() : idle();
    calmDown
      .then(() => code)
      .then(async (m) => {
        if (stale() || !layer) return;
        const s = (made = new m.Sunny(this.stage, calmQuery.matches));
        await s.load(files);
        if (stale()) return s.dispose();
        // 下载期间实例还没交给监听器，补上此时系统实际的动效偏好。
        s.calm = calmQuery.matches;
        this.sunny = s;
        this.fails = 0;
        s.setSky(this.sky);
        this.applyDock();
        this.refresh();
      })
      .catch((e: unknown) => {
        console.warn("小葵没能显示：", e);
        made?.dispose(); // 没下全的那个还占着显卡、空转着
        if (stale()) return;
        this.broken = true;
        this.stage.replaceChildren();
        // 连同那块透明的按钮一起收掉，别挡着页面；正聊着天就先不动，写了一半的话还在
        if (this.chat) this.emit();
        else this.refresh();
        // 多半是网络断了一下：过一会儿再试，最多试三次
        if (++this.fails <= 3) {
          window.setTimeout(() => {
            this.broken = false;
            this.refresh();
          }, 20_000 * this.fails);
        }
      })
      .finally(() => {
        if (!stale()) this.loading = false;
      });
  }

  // check 隔一会儿看一下要不要先让开：全屏播放、开着弹窗（选项单和她自己的“更多”不算，选完位置要看着她走过去）、手机键盘弹着（又不是在和她聊天）
  private check(force = false) {
    const vv = window.visualViewport;
    const keyboard = !!vv && vv.height < window.innerHeight * 0.75;
    const native = [...document.querySelectorAll<HTMLVideoElement & { webkitDisplayingFullscreen?: boolean }>("video")].some((v) => v.webkitDisplayingFullscreen);
    const blocked = !!document.fullscreenElement || native || !!document.querySelector("dialog[open]:not(.lang-pop, :has(.sunny-menu)), .preview, [role=dialog]:not(.sunny-chat)") || (keyboard && !this.chat && !this.held);
    if (blocked === this.blocked && !force) {
      if (!blocked && !this.slot && !this.held) this.settle(false);
      return;
    }
    this.blocked = blocked;
    const free = !this.slot;
    const off = !this.wanted() || (free && (blocked || (this.spot.mode === "tucked" && !this.held && !this.chat)));
    this.sunny?.setBlocked(off);
    this.stage.classList.toggle("sunny-off", off);
    this.stage.classList.toggle("sunny-wait", !this.sunny);
    this.layer?.classList.toggle("sunny-gone", !this.wanted() || !!this.slot || blocked);
    if (free) this.tell();
  }

  // ---------- 待在哪 ----------

  private chatSide(): Side {
    return this.spot.mode === "stand" ? (this.spot.x < 0.5 ? "left" : "right") : this.spot.side;
  }

  // inset：手机横着拿时，左右被刘海和圆角占掉多少（.sunny-layer 的内边距）
  private inset(side: Side) {
    const p = this.layer && getComputedStyle(this.layer);
    return (p && parseFloat(side === "left" ? p.paddingLeft : p.paddingRight)) || 0;
  }
  // wall：探头、收起来时贴着的那条边在屏幕边里面多远。iPhone 横着拿时两侧报的一样宽，其实只有一侧有刘海：
  // 有刘海的那侧从刘海后面探出来，另一侧还是贴着屏幕边，让开了反而整个人悬在半空。看不出是哪一侧时两边都让
  private wall(side: Side) {
    const turn = (window as { orientation?: number }).orientation; // 90 是顶端朝左，-90 是朝右
    if ((turn === 90 && side === "right") || (turn === -90 && side === "left")) return 0;
    return this.inset(side);
  }

  // target 算出脚底该在屏幕哪里、用什么姿势
  private target(): { x: number; y: number; form: Form } {
    const W = window.innerWidth;
    const H = window.innerHeight;
    const s = this.sunny;
    const CH = s ? s.height : W >= 900 ? 120 : 96;
    const half = CH * 0.36;
    const beside = this.chatSide() === "left" ? this.inset("left") + 14 + half : W - this.inset("right") - 14 - half;
    if (this.chat && this.capTop) return { x: beside, y: this.capTop - 6, form: "stand" };
    const sp = this.spot;
    if (sp.mode !== "stand") {
      const at = this.peek(CH, sp.side, sp.y, sp.mode === "tucked");
      if (!this.chat) return at;
      return { ...this.ground(beside, at.y, CH), form: "stand" }; // 聊天时从边上走出来一步，还在这个高度
    }
    let at = this.ground(sp.x * W, sp.y * H, CH);
    // 新建智能体的页面不够高时滚不动，她站在右下角就一直压着“模型”那几行
    const look = W >= 900 && shown(".nb-look");
    const form = look && shown(".nb-form");
    if (look && form) {
      const x = aside(at.x, at.y, half, CH, form, look);
      if (x === null && !this.chat) return this.peek(CH, "right", 0.6);
      if (x !== null && x !== at.x) at = this.ground(x, sp.y * H, CH);
    }
    return this.chat ? { ...at, form: "stand" } : at; // 聊天时就在原地
  }
  // peek 从屏幕边探出半个头：at 是露出来那部分中间的高度。收起来时整个人在屏幕外面，点一下小把手就从那里探进来
  private peek(CH: number, side: Side, at: number, away = false): { x: number; y: number; form: Form } {
    const form = side === "left" ? "edge-left" : "edge-right";
    const into = this.wall(side) + (away ? -0.25 : this.sunny ? this.sunny.peek(form) : PEEK_IN) * CH;
    const mid = Math.max(64 + (CH * PEEK_H) / 2, Math.min(this.low() - 8 - (CH * PEEK_H) / 2, at * window.innerHeight));
    return { x: side === "left" ? into : window.innerWidth - into, y: mid + PEEK_UP * CH, form };
  }
  // ground 站在 x 这里、脚想放在 want 这么高时，实际站在哪、用什么姿势
  private ground(sx: number, want: number, CH: number): { x: number; y: number; form: Form } {
    const W = window.innerWidth;
    const H = window.innerHeight;
    const half = CH * 0.36;
    const x = Math.max(this.inset("left") + half + 8, Math.min(W - this.inset("right") - half - 8, sx));
    // 地面：屏幕底边；有页签栏、小窗时站在它们上沿
    const pad = this.layer ? parseFloat(getComputedStyle(this.layer).paddingBottom) || 0 : 0;
    let floor = H - pad - 10;
    const top = (q: string) => {
      const r = shown(q);
      return r && x > r.left - half && x < r.right + half ? r.top : Infinity;
    };
    floor = Math.min(floor, top(".tabbar") - 6);
    if (this.perch) floor = Math.min(floor, top(SEAT));
    const mini = top(".mini");
    let y = Math.max(64 + CH, Math.min(floor, want));
    let form: Form = this.cat === "video" ? "watch" : "stand";
    if (mini < Infinity && y > mini - CH * 0.3) {
      y = W >= 900 ? mini : mini - 4;
      if (W >= 900) form = "sit"; // 电脑上坐在小窗沿上晃腿
    }
    return { x, y, form };
  }

  // low：从边上探头、收起来时最低到哪里。手机上输入框几乎和屏幕一样宽，她不能挡着发送
  private low() {
    const r = this.perch && shown(SEAT);
    return r && (this.spot.side === "left" ? r.left < 44 : window.innerWidth - r.right < 44) ? r.top : window.innerHeight;
  }
  // cover 把能拎的那块摆到她身上（站在输入框上时）
  private cover() {
    const s = this.sunny;
    if (!s || !this.slot || s.at === this.grabX) return;
    const w = Math.round(s.height * 0.5);
    this.grabX = s.at;
    this.grab.style.width = `${w}px`;
    this.grab.style.height = `${Math.round(s.height * 0.95)}px`;
    this.grab.style.transform = `translateX(${(s.at - w / 2).toFixed(1)}px)`;
  }

  // settle 让她去该去的地方。jump 是直接到位，不走过去
  private settle(jump: boolean) {
    const s = this.sunny;
    if (this.slot || this.held || !this.hit) return;
    const t = this.target();
    if (s) {
      if (t.form === "watch") s.setWatch(...this.gaze(t.x, t.y));
      s.setForm(t.form);
      if (jump || calmQuery.matches || this.blocked || (this.spot.mode === "tucked" && !this.chat)) {
        this.x = t.x;
        this.y = t.y;
        this.hop = 0;
        s.snap();
      }
      if (jump) this.put();
    }
    this.button(t);
    this.poster(t);
    this.onMove?.();
  }
  // poster 模型还没下完时，先在她该在的地方放一张静态图；模型画出来之后再拿走
  private poster(t: { x: number; y: number; form: Form }) {
    // 会话页刚打开、输入框还没出来：她多半是要站到输入框上的，先不在边上闪一下
    const early = !this.perch && location.pathname === "/agent" && (window.innerWidth >= 900 || new URLSearchParams(location.search).has("c"));
    const url = !this.sunny && !early && this.wanted() && !this.blocked && (this.spot.mode !== "tucked" || this.chat) ? still(character(), t.form) : undefined;
    const old = this.img;
    if (!url) {
      old?.remove(); // 模型的第一帧已经画好了（applyDock），一起换，不会两个她叠着
      this.img = null;
      return;
    }
    const img = (this.img ??= new Image());
    if (!img.src.endsWith(url)) img.src = url;
    const k = (window.innerWidth >= 900 ? 120 : 96) / STILL.tall;
    img.className = "sunny-still";
    img.alt = "";
    img.style.transform = `translate(${(t.x - (STILL.w / 2) * k).toFixed(1)}px, ${(t.y + (STILL.ground - STILL.h) * k).toFixed(1)}px) scale(${k})`;
    if (!img.isConnected) this.layer?.prepend(img);
  }
  // gaze：陪看时朝画面那边转多少、抬多少头
  private gaze(x: number, y: number): [number, number] {
    const r = document.querySelector(".watch-stage")?.getBoundingClientRect();
    if (!r || !r.width) return [-0.3, 0.1];
    const dx = (r.left + r.right) / 2 - x;
    const dy = y - (r.top + r.bottom) / 2;
    return [Math.max(-0.5, Math.min(0.5, dx / 700)), Math.max(0.04, Math.min(0.2, dy / 2200))];
  }

  // button 把透明按钮（收起时是小把手）摆到她身上：只盖住身体，别的地方照样点得到页面
  private button(t: { x: number; y: number; form: Form }) {
    const b = this.hit;
    if (!b) return;
    const W = window.innerWidth;
    const CH = this.sunny?.height ?? (W >= 900 ? 120 : 96);
    const tucked = this.spot.mode === "tucked" && !this.chat;
    const gap = this.wall(this.spot.side);
    b.dataset.mode = tucked ? "tucked" : t.form;
    b.dataset.side = this.spot.side;
    b.toggleAttribute("data-inset", gap > 0);
    let w = CH * 0.5;
    let h = CH * 0.95;
    let x = t.x - w / 2;
    let y = t.y - h;
    if (tucked) {
      w = 44;
      h = 60;
      x = this.spot.side === "left" ? gap : W - gap - w;
      y = Math.max(70, Math.min(this.low() - h - 20, this.spot.y * window.innerHeight - h / 2));
    } else if (t.form === "edge-left" || t.form === "edge-right") {
      w = Math.max(44, CH * PEEK_W);
      h = CH * PEEK_H;
      y = t.y - PEEK_UP * CH - h / 2;
      x = t.form === "edge-left" ? gap : W - gap - w;
    } else if (t.form === "sit") y += CH * 0.12;
    b.style.width = `${Math.round(w)}px`;
    b.style.height = `${Math.round(h)}px`;
    b.style.transform = `translate(${Math.round(x)}px, ${Math.round(y)}px)`;
  }

  private step(dt: number) {
    const h = this.held;
    if (h) {
      // 手指捏着后领：身体挂在手指下面，刚拎起来时用一小会儿追上手指
      h.k = Math.min(1, h.k + dt / 0.14);
      const CH = this.sunny?.height ?? 100;
      const ease = h.k * (2 - h.k);
      this.x += (h.tx - this.x) * (h.k < 1 ? ease * 0.5 : 1);
      this.y += (h.ty + CH * 0.93 - this.y) * (h.k < 1 ? ease * 0.5 : 1);
    } else {
      const t = this.target();
      const d = Math.hypot(t.x - this.x, t.y - this.y);
      const k = 1 - Math.exp(-dt * 9);
      this.x += (t.x - this.x) * k;
      this.y += (t.y - this.y) * k;
      this.hop = Math.min(18, d * 0.12);
      if (d < 0.5) {
        this.x = t.x;
        this.y = t.y;
        this.hop = 0;
      }
    }
    this.put();
  }
  private put() {
    const s = this.sunny;
    if (!s || this.slot) return;
    const { w, h, ground } = s.size;
    const left = this.x - w / 2;
    s.left = left;
    this.stage.style.transform = `translate(${left.toFixed(1)}px, ${(this.y - this.hop + ground - h).toFixed(1)}px)`;
  }

  // ---------- 手势 ----------

  private press: { id: number; x: number; y: number; timer: number } | null = null;

  private down = (e: PointerEvent) => {
    if (e.button !== 0 || this.press || this.held) return;
    (e.currentTarget as HTMLElement).setPointerCapture(e.pointerId);
    const p = { id: e.pointerId, x: e.clientX, y: e.clientY, timer: 0 };
    p.timer = window.setTimeout(() => this.press === p && this.lift(p.id, p.x, p.y), 280);
    this.press = p;
  };
  private move = (e: PointerEvent) => {
    const p = this.press;
    if (p && e.pointerId === p.id) {
      if (Math.hypot(e.clientX - p.x, e.clientY - p.y) <= 8) return;
      // 站在输入框上时她身后就是对话：手指一上来就滑是要翻页，按住一会儿才拎
      if (this.slot && e.pointerType === "touch") this.letGo();
      else this.lift(p.id, e.clientX, e.clientY);
      return;
    }
    const h = this.held;
    if (!h || e.pointerId !== h.id) return;
    const now = performance.now();
    const dt = Math.max(0.004, (now - h.t) / 1000);
    const v = (e.clientX - h.tx) / dt;
    const sm = 1 - Math.exp(-dt / 0.07); // 手指的速度先平滑 70 毫秒
    const nv = h.vx + (v - h.vx) * sm;
    this.sunny?.drag((nv - h.vx) / dt, Math.hypot(v, (e.clientY - h.ty) / dt));
    Object.assign(h, { vx: nv, tx: e.clientX, ty: e.clientY, t: now });
    this.hint(this.dropAt(e.clientX));
  };
  private lift(id: number, x: number, y: number) {
    if (this.press) window.clearTimeout(this.press.timer);
    this.press = null;
    if (this.chat) this.closeChat();
    const start = () => {
      const s = this.sunny;
      if (!s) return;
      haptic("tap");
      const from = this.spot;
      const home = !!this.slot;
      if (home) {
        // 手机键盘开着：先收起来，不然放下以后她要让开，看不见
        const vv = window.visualViewport;
        if (vv && vv.height < window.innerHeight * 0.75) (document.activeElement as HTMLElement | null)?.blur();
        // 从输入框上拎起来：画布搬到最外层，位置先接着原来的；手指还由输入框上的那块跟着
        const r = this.stage.getBoundingClientRect();
        this.x = r.left + s.at;
        this.y = r.bottom - s.size.ground;
        this.slot = null;
        this.layer?.prepend(this.stage);
        this.stage.classList.add("sunny-free");
        this.layer?.classList.remove("sunny-gone");
        s.dock(null);
        s.onStep = (dt) => this.step(dt);
        this.put();
      } else if (from.mode === "tucked") {
        // 从边上的小把手往外拎：先从屏幕外面出来
        this.x = from.side === "left" ? -30 : window.innerWidth + 30;
        this.y = y + s.height * 0.6;
      }
      this.held = { id, x, y, tx: x, ty: y, vx: 0, t: performance.now(), from, home, k: 0 };
      this.hit!.dataset.mode = "held";
      this.check(true);
      s.setForm("held");
      this.emit();
    };
    if (this.sunny) start();
    else this.load(); // 一直收着、模型还没下载：先下载，这一次拎不起来
  }
  // swallow：手指抬起以后浏览器还会补一个 click，她这时可能已经走开了，会点到原来在她身后的链接：这一下不算
  private swallow() {
    const eat = (e: MouseEvent) => {
      if (this.hit?.contains(e.target as Node)) return;
      e.preventDefault();
      e.stopPropagation();
    };
    window.addEventListener("click", eat, { capture: true, once: true });
    window.setTimeout(() => window.removeEventListener("click", eat, true), 400);
  }
  private dropAt(x: number): Mode {
    const d = Math.min(x, window.innerWidth - x);
    return d <= TUCK_IN ? "tucked" : d <= EDGE_IN ? "edge" : "stand";
  }
  // hint：快到边上时那一侧亮一下，松手前就知道会探头还是收起来
  private hint(m: Mode | null) {
    if (!this.layer || !this.held) return;
    const side: Side = this.held.tx < window.innerWidth / 2 ? "left" : "right";
    this.layer.dataset.hint = m && m !== "stand" ? `${m}-${side}` : "";
  }
  private up = (e: PointerEvent) => {
    const p = this.press;
    if (p && e.pointerId === p.id) {
      window.clearTimeout(p.timer);
      this.press = null;
      if (this.slot) return; // 站在输入框上时，轻点一下由 sunny.ts 自己管（戳一下）
      this.tap(e.clientY < this.y - (this.sunny?.height ?? 100) * 0.52);
      this.swallow();
      return;
    }
    const h = this.held;
    if (!h || e.pointerId !== h.id) return;
    const W = window.innerWidth;
    const mode = this.dropAt(h.tx);
    const side: Side = h.tx < W / 2 ? "left" : "right";
    const box = this.perch?.closest(".composer")?.getBoundingClientRect();
    if (mode === "stand" && box && box.height > 0 && this.y > box.top - HOME_UP && h.tx > box.left - 20 && h.tx < box.right + 20) return this.goHome(this.x);
    this.moveTo(mode === "stand" ? { mode, side, x: h.tx / W, y: Math.min(1, this.y / window.innerHeight) } : { mode, side, x: side === "left" ? 0 : 1, y: h.ty / window.innerHeight });
  };
  // 系统把手势拿走了（侧滑返回、来电话）：放回原来的地方
  private lost = (e?: PointerEvent) => {
    if (e && e.pointerId !== (this.press ?? this.held)?.id) return; // 别的手指
    if (this.press) window.clearTimeout(this.press.timer);
    this.press = null;
    if (this.held?.home) this.goHome();
    else if (this.held) this.moveTo(this.held.from, false);
  };

  /** moveTo 去一个新位置并记住。 */
  moveTo(s: Spot, save = true) {
    const hidden = this.spot.mode === "tucked" && !this.held;
    this.held = null;
    if (this.layer) this.layer.dataset.hint = "";
    this.spot = s;
    if (save && this.perch) saveSpot("chat", s);
    else if (save && this.cat) saveSpot(this.cat, s);
    if (this.slot) {
      // 站在输入框上时选了别的位置
      this.slot = null;
      this.layer?.prepend(this.stage);
      this.applyDock();
    }
    this.refresh();
    this.check(true);
    this.settle(false);
    if (this.perch) this.after();
    if (hidden && this.sunny && !this.slot) {
      // 收着时画面停在上一次的样子，露面之前先画一帧新的，免得闪一下
      this.sunny.redraw();
      this.put();
    }
  }
  /** reset 回到这类页面默认的位置。 */
  reset() {
    if (this.perch) return this.goHome();
    if (!this.cat) return;
    saveSpot(this.cat, null);
    this.moveTo(defaultSpot(this.cat), false);
  }
  /** put：菜单和键盘用的，不用拖。 */
  place(mode: Mode, side: Side) {
    this.closeChat();
    if (this.perch && mode === "stand") return this.goHome(side === "left" ? 0 : window.innerWidth);
    this.moveTo({ mode, side, x: side === "left" ? 0.12 : 1, y: mode === "stand" ? 1 : 0.55 });
  }

  private key = (e: KeyboardEvent) => {
    const d = e.shiftKey ? 0.06 : 0.02;
    const s = { ...this.spot };
    if (e.key === "ArrowUp") s.y = Math.max(0.15, s.y - d);
    else if (e.key === "ArrowDown") s.y = Math.min(1, s.y + d);
    else if (e.key === "ArrowLeft" || e.key === "ArrowRight") {
      const dir = e.key === "ArrowLeft" ? -1 : 1;
      if (s.mode === "stand") s.x = Math.max(0, Math.min(1, s.x + dir * d));
      else s.side = dir < 0 ? "left" : "right";
    } else return;
    e.preventDefault();
    e.stopPropagation();
    this.moveTo(s);
  };

  private tap(head?: boolean) {
    haptic("tap");
    if (this.spot.mode === "tucked" && !this.chat) {
      // 收着的时候点一下：先探出来
      this.moveTo({ ...this.spot, mode: "edge" });
      return;
    }
    if (this.perch && !this.chat) this.sunny?.setMood("idle"); // 要聊天了：先不跟着 Agent 的进度演，关掉聊天再接上
    this.sunny?.poke(this.chat, head);
    if (!this.chat) this.openChat();
  }

  // ---------- 聊天 ----------

  openChat() {
    if (this.slot || this.chat) return;
    this.chat = true;
    this.sunny?.mute(true);
    this.refresh();
    this.check(true);
    this.emit();
  }
  closeChat() {
    if (!this.chat) return;
    this.chat = false;
    this.capTop = 0;
    this.sunny?.mute(false);
    this.sunny?.setMood("idle");
    this.check(true);
    this.settle(false);
    if (this.perch) this.after();
    this.emit();
  }
  /** capsule：手机上聊天胶囊摆好以后告诉她上沿在哪，她站上去；0 是她留在原地。 */
  capsule(top: number) {
    if (top === this.capTop) return;
    this.capTop = top;
    this.settle(false);
  }
  /** follow：聊天框摆在她身边，她换了地方（窗口变了、小窗出来了）就叫它重新摆。 */
  follow(f: (() => void) | null) {
    this.onMove = f;
  }
  /** feet 是她脚底在屏幕哪里、有多高。 */
  get feet() {
    const { x, y } = this.target();
    return { x, y, tall: this.sunny?.height ?? (window.innerWidth >= 900 ? 120 : 96) };
  }
  /** think、talk、idle：你等她回答、她正在说、说完了。 */
  mood(m: "think" | "talk" | "idle") {
    if (!this.slot) this.sunny?.setMood(m);
  }
  smile() {
    if (!this.slot) this.sunny?.cue("ok");
  }
  get doing() {
    return this.sunny?.doing ?? "idle";
  }
  /** say 让她自己说一句（看剧时的反应）。她这会儿不方便说就算了。 */
  say(text: string) {
    return !this.chat && !this.blocked && this.spot.mode !== "tucked" && !!this.sunny?.line(text);
  }
  /** weather 外面的天气，她偶尔会提一句；null 是不知道。 */
  weather(s: Sky | null) {
    this.sky = s;
    this.sunny?.setSky(s);
  }
  /** present：她这会儿是不是在旁边陪着（收起来、关掉了都不算）。 */
  get present() {
    return !!this.sunny && !this.slot && this.wanted() && this.spot.mode !== "tucked";
  }
  /** canSpeak：这会儿有没有必要去问她想不想说（免得白花钱）。 */
  get canSpeak() {
    return !!this.sunny && !this.slot && (!this.perch || this.agent.ctx.idle) && !this.chat && !this.blocked && !this.held && this.spot.mode !== "tucked" && pref("talk") && document.visibilityState === "visible";
  }
}

export const ctl = new Ctl();
