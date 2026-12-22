// 小葵的说话气泡：脸侧一个小气泡，逐字出现，出字时嘴一张一合，说完停一会儿淡出。
// 只管“怎么说、摆在哪”；“什么时候说、说什么”在 chatter.ts。
// 气泡是 DOM（不画进画布），文字只放进文本节点；它在输入框里面，输入框的 MutationObserver 只看子节点增删，
// 所以出字时只改文本节点的内容，不增删节点。
import type { Face } from "./sunny";

export type Tone = "plain" | "happy" | "sad" | "work" | "sleepy";

export interface Line {
  text: string;
  prio: number; // 越小越优先：2 等你批准，3 戳她，4 打招呼，5 陪你等，6 碎碎念
  tone?: Tone;
}

const COMMA = /[，、,;；:：]/;
const STOP = /[。！？!?]/;
const DOTS = /[…⋯~～]/;
const MAX_LINES = 2;
const GAP = 0.4; // 气泡离她身体中线多远（身高的比例；站着的动作朝气泡这一侧最宽约 0.35）

function graphemes(s: string): string[] {
  type Seg = new (l?: string, o?: { granularity: string }) => { segment(s: string): Iterable<{ segment: string }> };
  const S = (Intl as unknown as { Segmenter?: Seg }).Segmenter;
  if (S) return [...new S(document.documentElement.lang || undefined, { granularity: "grapheme" }).segment(s)].map((x) => x.segment);
  return Array.from(s);
}

export class Voice {
  private el: HTMLDivElement;
  private shown = document.createTextNode("");
  private rest = document.createTextNode("");
  private chars: string[] = [];
  private at: number[] = []; // 第 i 个字在什么时候出现
  private n = 0;
  private endAt = 0;
  private quiet: [number, number][] = []; // 这些时间段里嘴闭着（标点停顿）
  private mouthAt = 0;
  private mouthOpen = false;
  private mouthFace: Face = "talk";
  private side: 1 | -1 = 1;
  private w = 0;
  private h = 0;
  private pos = "";
  line: Line | null = null;
  calm = false;

  constructor(host: HTMLElement) {
    this.el = document.createElement("div");
    this.el.className = "sunny-say";
    const rest = document.createElement("span");
    rest.className = "sunny-say-rest"; // 还没出的字先占着位置（看不见），气泡大小一开始就定了
    rest.append(this.rest);
    this.el.append(this.shown, rest);
    host.appendChild(this.el);
  }

  /** typing 还在出字（不含说完后的停留）。 */
  get typing() {
    return !!this.line && this.n < this.chars.length;
  }

  /**
   * say 开始说一句。x 是她的位置，W 是能放气泡的整个宽度（在别的页面是屏幕宽度，不是她那块小画布）；放不下两行就不说，返回 false。
   */
  say(line: Line, now: number, x: number, W: number, CH: number): boolean {
    const off = CH * GAP + 8;
    const right = W - x - off - 8;
    const left = x - off - 8;
    this.side = right >= left ? 1 : -1;
    const room = Math.min(this.side === 1 ? right : left, W >= 600 ? 264 : 208);
    if (room < 96) return false;
    this.el.style.setProperty("--say-max", `${Math.floor(room)}px`);
    this.chars = graphemes(line.text);
    this.shown.nodeValue = "";
    this.rest.nodeValue = line.text;
    this.el.dataset.side = this.side === 1 ? "right" : "left";
    this.el.dataset.tone = line.tone ?? "plain";
    // 先按整句排好版量一下：超过两行就不说
    this.w = this.el.offsetWidth;
    this.h = this.el.offsetHeight;
    const lh = parseFloat(getComputedStyle(this.el).lineHeight) || 20;
    if (this.h > lh * MAX_LINES + 20) {
      this.rest.nodeValue = "";
      return false;
    }
    this.line = line;
    this.pos = "";
    // 出字时间轴：整句时长按字数算（和语言无关），标点再多停一下
    const total = Math.max(600, Math.min(1700, 450 + this.chars.length * 48));
    const step = total / Math.max(1, this.chars.length);
    this.at = [];
    this.quiet = [];
    let t = now + 60; // 气泡先淡入一点，再出第一个字
    for (const ch of this.chars) {
      this.at.push(t);
      t += step;
      const extra = DOTS.test(ch) ? 340 : STOP.test(ch) ? 260 : COMMA.test(ch) ? 150 : 0;
      if (extra) {
        this.quiet.push([t - step * 0.5, t + extra]);
        t += extra;
      }
    }
    this.n = 0;
    if (this.calm) {
      // 减少动态效果：整句直接出来，不动嘴
      this.n = this.chars.length;
      this.shown.nodeValue = line.text;
      this.rest.nodeValue = "";
    }
    this.endAt = (this.calm ? now : t) + this.holdMs();
    this.mouthAt = now + 30; // 比第一个字早一点张嘴
    this.mouthOpen = false;
    this.el.classList.add("on");
    return true;
  }

  /** hide 收起（淡出）。 */
  hide() {
    if (!this.line) return;
    this.line = null;
    this.el.classList.remove("on");
  }

  private holdMs() {
    return Math.max(2500, Math.min(4000, 1900 + this.chars.length * 90));
  }

  /** tick 每帧推进出字、跟着她挪位置；这句说完收起时返回 true。 */
  tick(now: number, x: number, ground: number, CH: number, sit: number, W: number, ox = 0): boolean {
    if (!this.line) return false;
    let n = this.n;
    while (n < this.chars.length && now >= this.at[n]) n++;
    if (n !== this.n) {
      this.n = n;
      this.shown.nodeValue = this.chars.slice(0, n).join("");
      this.rest.nodeValue = this.chars.slice(n).join("");
    }
    if (now >= this.endAt) {
      this.hide();
      return true;
    }
    // 位置：气泡下沿（尾巴在下角）对着她的下巴，站着 0.55 CH、坐着 0.28 CH；两行时往上长
    const off = CH * GAP + 8;
    let left = this.side === 1 ? x + off : x - off - this.w;
    left = Math.max(8, Math.min(W - 8 - this.w, left));
    const up = ground + Math.max(8, CH * (0.55 - 0.27 * sit));
    const pos = `${Math.round(left - ox)}px ${-Math.round(up)}px`; // ox 是画布左边在屏幕上的位置
    if (pos !== this.pos) {
      this.pos = pos;
      this.el.style.translate = pos;
    }
    return false;
  }

  /** mouth 现在该是什么脸：出字时嘴一张一合，标点停顿和出完字时闭嘴（返回 base）；不在说话时返回 null。 */
  mouth(now: number, base: Face): Face | null {
    const l = this.line;
    if (!l || this.calm) return null;
    if (!this.typing) return null;
    if (this.quiet.some(([a, b]) => now >= a && now < b)) return base;
    if (now >= this.mouthAt) {
      this.mouthOpen = !this.mouthOpen;
      // 张嘴 100–155 毫秒，闭嘴 65–120 毫秒；开心的话 20% 张大，平常 10%，委屈、困的话不张大
      this.mouthAt = now + (this.mouthOpen ? 100 + Math.random() * 55 : 65 + Math.random() * 55);
      const big = l.tone === "happy" ? 0.2 : l.tone === "sad" || l.tone === "sleepy" ? 0 : 0.1;
      this.mouthFace = Math.random() < big ? "open" : "talk";
    }
    return this.mouthOpen ? this.mouthFace : base;
  }

  dispose() {
    this.el.remove();
  }
}
