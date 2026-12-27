import { character, onCharacter } from "./characters";
import { wardrobe } from "./wardrobe";
import { antics } from "./antics";
import { gags } from "./gags";
import { buildFlair } from "./flair";
import { buildKeyboard } from "./keyboard";
import { comicEyes, reactions } from "./reactions";
// 小葵（英文名 Sunny）的身体：一个 3D 角色。在 Agent 对话页站在输入框上沿，在别的页面待在自己的一小块画布里（位置由 ctl.ts 管）。three.js 播放 glb 里的动作（每条 NLA 轨一个动画），动作之间交叉淡入。
// 动作、表情时间表、回看这些数值都是在 Blender 里对着模型量好的，改之前先逐帧看过效果。
// 头发和包的摆动已经在 Blender 里按动作烘进关键帧，这里不实时算。
// 坐标：画布里 1 个单位 = 1 个 CSS 像素，x 向右、y 向上，地面 y = GROUND（输入框上沿）。
// 这个文件连同 three.js 单独打包，只在打开对话、并且没关掉小葵时才下载。
import * as THREE from "three";
import { GLTFLoader } from "three/examples/jsm/loaders/GLTFLoader.js";
import type { GLTFParser } from "three/examples/jsm/loaders/GLTFLoader.js";
import { Chatter, type Context } from "./chatter";
import { moreMoves } from "./files";
import { clips, packed } from "./unpack";
import type { Sky } from "./weather";

const faceURLs = import.meta.glob<string>("./assets/face/*.webp", { eager: true, query: "?url", import: "default" });

const lerp = (a: number, b: number, t: number) => a + (b - a) * t;
// pick 按权重抽一个
function pick(w: Record<string, number>): string {
  let r = Math.random() * Object.values(w).reduce((a, b) => a + b, 0);
  for (const [k, v] of Object.entries(w)) if ((r -= v) <= 0) return k;
  return Object.keys(w)[0];
}
// 脸是一层贴花（设计图的正脸），换它的贴图就是换表情。neutral 在 glb 里，其余在 assets/face/。
// shut 笑眼（挥手、欢呼）；happy 笑眼加张嘴笑；blink 平静的闭眼；drowsy 困倦半睁；yawn_small / yawn_big 小、大哈欠；
// rub_right 揉眼（她的右眼闭、左眼半睁）；blink_calm 闭眼、嘴放松；sad 出错；work 专注（工具在跑）；talk 小圆嘴；open 张嘴。
export type Face = "neutral" | "half" | "shut" | "talk" | "open" | "happy" | "sad" | "work" | "blink" | "drowsy" | "yawn_small" | "yawn_big" | "rub_right" | "blink_calm";
const GROUND = 70; // 画布底边往上 70px 是输入框上沿（画布往下伸进输入框 70px，坐着时小腿垂在输入框前面）
const FADE = 0.22;
const SIT_DROP = 0.118; // 坐姿臀部底面离地（身高的比例），坐下时整个人往下挪这么多，正好坐在输入框沿上
const TILT = 0.16; // 镜头微微俯视（约 9°）
const YAW = { walk: Math.PI / 4, run: Math.PI / 3 }; // 走路转 45°、跑步转 60°；加上回看，脸对镜头只偏 20°、27°
const SPEED = { walk: 0.57 * Math.sin(YAW.walk), run: 2.0 * Math.sin(YAW.run) }; // 屏幕上每秒横移几个身高，脚不打滑
const LOOK_BACK = { walk: 0.55, run: 0.55 }; // 头往镜头回看身体转角的这么多
// 回看时后发不该跟着整片甩过来：发根跟头，往下每节把回看抵消一部分，到发梢全抵消
const HAIR_UNLOOK: [string[], number[]] = [["hairB0", "hairBL1", "hairBR1", "hairBL2", "hairBR2"], [0, 0.35, 0.7, 1.0]];
const ONCE = new Set([...Object.keys(reactions), "wave", "poked", "cheer", "sad", "yawn", "held_kick", "held_plead", "held_stiff", "land", "idle_sky", "idle_clip", "idle_stretch", "idle_toe", "poke_nuzzle", "poke_ticklish"]);
// 一次性动作的表情时间表：[到第几帧为止（30fps，从 0 数）, 表情]
const FACE_TIMELINE: Record<string, [number, Face][]> = {
  ...reactions,
  wave: [[8, "neutral"], [11, "half"], [14, "shut"], [55, "happy"], [59, "shut"], [62, "half"], [999, "neutral"]],
  cheer: [[7, "neutral"], [10, "half"], [13, "shut"], [43, "happy"], [48, "shut"], [52, "half"], [999, "neutral"]],
  poked: [[1, "neutral"], [8, "blink_calm"], [25, "talk"], [28, "half"], [999, "neutral"]], // 先吓得闭眼，再睁大眼愣一下
  sad: [[6, "neutral"], [11, "half"], [78, "sad"], [86, "half"], [999, "neutral"]],
  yawn: [[4, "neutral"], [11, "drowsy"], [15, "blink_calm"], [21, "yawn_small"], [52, "yawn_big"], [58, "yawn_small"], [71, "blink_calm"], [96, "rub_right"],
    [98, "drowsy"], [100, "blink"], [102, "half"], [106, "neutral"], [107, "half"], [109, "blink"], [111, "half"], [999, "neutral"]],
  // 被拎、落地
  held_kick: [[3, "blink"], [9, "open"], [15, "sad"], [18, "blink"], [28, "sad"], [33, "half"], [999, "neutral"]],
  held_plead: [[5, "neutral"], [11, "sad"], [21, "talk"], [24, "sad"], [28, "blink_calm"], [37, "talk"], [44, "sad"], [47, "half"], [999, "neutral"]],
  held_stiff: [[3, "blink"], [14, "open"], [18, "talk"], [999, "neutral"]],
  idle_sky: [[14, "neutral"], [40, "talk"], [44, "blink"], [999, "neutral"]],
  idle_clip: [[18, "neutral"], [22, "half"], [46, "shut"], [50, "half"], [999, "neutral"]],
  idle_stretch: [[8, "neutral"], [14, "blink_calm"], [22, "yawn_small"], [40, "happy"], [48, "shut"], [54, "half"], [999, "neutral"]],
  idle_toe: [[38, "neutral"], [43, "blink"], [80, "neutral"], [85, "blink"], [999, "neutral"]],
  poke_nuzzle: [[3, "blink"], [6, "half"], [34, "shut"], [38, "half"], [999, "neutral"]],
  poke_ticklish: [[4, "blink"], [11, "open"], [34, "happy"], [41, "shut"], [45, "half"], [999, "neutral"]],
  land: [[3, "half"], [8, "blink_calm"], [11, "half"], [16, "shut"], [999, "neutral"]],
};
// 循环动作的表情：同一个动作备几套，每转一圈换一套（不连着重复），看着不像循环。没写到的帧是平常脸，照常眨眼
const FACE_LOOPS: Record<string, [number, Face][][]> = {
  held_good: [[[48, "neutral"]], [[14, "neutral"], [30, "talk"], [48, "neutral"]], [[16, "neutral"], [34, "shut"], [48, "neutral"]], [[48, "neutral"]]],
  held_limp: [[[54, "drowsy"]], [[16, "drowsy"], [40, "blink_calm"], [54, "drowsy"]], [[20, "drowsy"], [36, "yawn_small"], [54, "blink_calm"]]],
  wait_rock: [[[80, "neutral"]], [[14, "neutral"], [34, "shut"], [80, "neutral"]], [[30, "neutral"], [46, "talk"], [54, "neutral"], [66, "talk"], [80, "neutral"]]],
  work_bag: [[[42, "work"], [48, "blink"], [68, "talk"], [90, "work"]], [[46, "work"], [68, "sad"], [90, "work"]], [[48, "work"], [70, "neutral"], [90, "work"]]],
  work_palm: [[[38, "work"], [42, "blink"], [58, "neutral"], [70, "shut"], [90, "work"]], [[40, "work"], [68, "talk"], [90, "work"]]],
  work_fist: [[[5, "neutral"], [9, "shut"], [16, "happy"], [21, "shut"], [36, "happy"], [42, "shut"], [60, "neutral"]], [[4, "work"], [15, "open"], [21, "work"], [40, "happy"], [60, "neutral"]]],
};
// 眨眼约 5.5 帧（30fps）：半闭 1 帧 → 闭 2 帧 → 半闭 2.5 帧。专注（work）时直接闭 3 帧，不经过带笑的 half。
const BLINK = { down: 1 / 30, shut: 3 / 30, end: 5.5 / 30 };

// 状态：Agent 那一轮现在在干什么。由页面告诉她，她自己决定怎么演。
export type Mood = "idle" | "think" | "talk" | "tool" | "ask" | "wait";
// wait：和后端的连接断了一会儿（手机切网络、电脑睡眠）。安静地站着，不说话、不做小动作，连上后按最新状态接着演。
// 一次性的反应
export type Cue = "done" | "ok" | "failed" | "stopped";
// 在别的页面时的样子：站着 | 坐在小窗上沿 | 陪你看上面（左边）的画面 | 从屏幕左右边探出半个头 | 被拎着
export type Form = "stand" | "sit" | "watch" | "edge-left" | "edge-right" | "held";
const SHORT = 480; // 能看的地方比这还矮：她站在输入框上会把正文全占掉（14-sunny.css 里的留白也按这个收）
const FREE_GROUND = 44; // 自己那块小画布里，脚底离画布底边多高
// 被拎着时按钟摆摆：手指在后领上方。
const HANG = 0.95; // 挂点离脚底（身高的比例）
// 从屏幕边探头：绕头顶的挂点歪过去，头朝屏幕里，身子和脚都留在屏幕外面，只露半个头。再正一点（42° 以下）袖子和手就会露出来。
// into 是挂点在屏幕边里面多远（身高的比例，ctl.ts 按它摆位置），roll 歪多少度，yaw 脸往屏幕里转多少度（免得眼睛被屏幕边切开）。
// 花在她左边，不能镜像，所以左右两边各调各的。说话时再探出来一点（TALK_OUT）。
const PEEK = { "edge-left": { into: 0.3, roll: -47, yaw: 14 }, "edge-right": { into: 0.3, roll: 47, yaw: -14 } };
const TALK_OUT = { into: 0.03, roll: 4 };
const HAIR_FALL = [0, 0.15, 0.15, 0.15]; // 歪着的时候后发每一节往下垂回去多少（占歪的角度）
const RAD = Math.PI / 180;
const SWING_MAX = 0.384; // 最多摆 22°
type HeldPose = "held_good" | "held_kick" | "held_plead" | "held_limp" | "held_stiff";
const SWINGS: Record<HeldPose, [number, number, number]> = { held_good: [8.5, 0.72, 0.32], held_stiff: [11, 0.9, 0.25], held_kick: [9, 0.55, 0.38], held_plead: [8, 0.65, 0.34], held_limp: [7, 0.48, 0.42] };

// cspImages 让 glb 里的贴图不经过 blob: 地址：GLTFLoader 默认用 URL.createObjectURL 再 fetch 或 <img> 去读，
// 会被内容安全策略（connect-src、img-src 都只认 'self'）拦下。这里直接把那段字节交给 createImageBitmap。
function cspImages(parser: GLTFParser) {
  const p = parser as GLTFParser & { sourceCache: Record<number, Promise<THREE.Texture>> };
  p.loadImageSource = (index: number) => {
    const hit = p.sourceCache[index];
    if (hit !== undefined) return hit.then((t) => t.clone());
    const def = p.json.images[index] as { bufferView?: number; mimeType?: string };
    if (def.bufferView === undefined) return Promise.reject(new Error("小葵的贴图应该在 glb 里"));
    const done = p.getDependency("bufferView", def.bufferView).then(async (buf: ArrayBuffer) => {
      const blob = new Blob([buf], { type: def.mimeType });
      let img: ImageBitmap | HTMLImageElement;
      try {
        img = await createImageBitmap(blob, { premultiplyAlpha: "none", colorSpaceConversion: "none" });
      } catch {
        // 旧的 Safari 没有 createImageBitmap 或不认这些选项：转成 data: 地址交给 <img>（img-src 允许 data:）
        const url = await new Promise<string>((ok, fail) => {
          const fr = new FileReader();
          fr.onload = () => ok(fr.result as string);
          fr.onerror = () => fail(fr.error);
          fr.readAsDataURL(blob);
        });
        img = new Image();
        img.src = url;
        await img.decode();
      }
      const tex = new THREE.Texture(img);
      tex.userData.mimeType = def.mimeType;
      tex.needsUpdate = true;
      return tex;
    });
    p.sourceCache[index] = done;
    return done;
  };
  return { name: "aleph_csp_images" };
}

type Pose = "idle" | "walk" | "run" | "sit" | "wave" | "think" | "poked" | "cheer" | "sad" | "peek" | "ask" | "yawn" | HeldPose | "land" | "work_bag" | "work_palm" | "work_fist" | "work_snoop" | "work_aha" | "wait_rock" | IdlePose | "poke_nuzzle" | "poke_ticklish";
// 空闲时的小动作：看云、扶扶发夹、伸懒腰、脚尖画圈
type IdlePose = "idle_sky" | "idle_clip" | "idle_stretch" | "idle_toe" | "idle_sneeze" | "idle_dizzy";

export class Sunny {
  private host: HTMLElement;
  private renderer: THREE.WebGLRenderer;
  private scene = new THREE.Scene();
  private camera = new THREE.OrthographicCamera(0, 1, 1, 0, 1, 4000);
  private shadow: THREE.Mesh<THREE.PlaneGeometry, THREE.MeshBasicMaterial>;
  private body: THREE.Group | null = null;
  private mixer: THREE.AnimationMixer | null = null;
  private acts: Partial<Record<Pose, THREE.AnimationAction>> = {};
  private full = false; // 所有动作都下完了
  private cur: THREE.AnimationAction | null = null;
  private curName = "";
  private cast?: ReturnType<typeof wardrobe>;
  private flair?: ReturnType<typeof buildFlair>;
  private keyboard?: ReturnType<typeof buildKeyboard>;
  private eyes?: ReturnType<typeof comicEyes>;
  private detachCast?: () => void;
  private bones: Record<string, THREE.Object3D> = {};
  private sitMorph: [THREE.Mesh, number][] = [];
  // 小道具：平时的包、打开的包和它的盖子、记笔记的小本子和铅笔。没有这几个的旧模型也能用
  private props: Partial<Record<"sunny_bag" | "sunny_bagflap" | "sunny_bagin" | "sunny_note", THREE.Mesh>> = {};
  private bagOpen = 0; // 包打开了多少（0 合着，1 盖子全翻起来）
  private hairUndo: [THREE.Object3D, THREE.Quaternion][] = [];
  private faceMat: THREE.MeshBasicMaterial | null = null;
  private faceTex: Partial<Record<Face, THREE.Texture>> = {};
  private faceYaw = { value: 0 };
  private face: Face = "neutral"; // 当前持续的表情（眨眼和时间表在它上面叠）
  private blinkAt = performance.now() + 2500;
  private blinkStart = -1;
  private blinkTwice = false;
  private lookQ: THREE.Quaternion | null = null;
  private W = 1;
  private H = 1;
  private CH = 106; // 角色身高（像素）
  private X = 0;
  private yaw = 0;
  private yawT = 0;
  private yawV = 0;
  private drop = 0;
  private dropT = 0;
  private gen = 0; // 每开始一段新的表演加一；旧的那段看到不一样就自己停下
  private busy = false;
  private mood: Mood = "idle";
  private idleSince = performance.now();
  private lastTouch = performance.now();
  private yawned = false;
  private last = performance.now();
  private lastDt = 1 / 60;
  private raf = 0;
  private waiters: (() => void)[] = [];
  private visible = true;
  private onScreen = true;
  private dead = false;
  private ro: ResizeObserver;
  private io: IntersectionObserver;
  private mo: MutationObserver;
  private lost = false; // WebGL 上下文丢了（切后台太久、显存不够）：等浏览器还回来
  private away = false; // 手机键盘弹起、能看的地方很少：先让开
  private still = 0; // 连续多久没在动（秒）：站着不动时降到 30 帧
  private hidden = false; // 往上翻看历史、或者输入框上的菜单打开了：她会挡字、挡菜单，先淡出
  private sinceSwitch = 0; // 换到当前动作多久了（秒），减少动态效果时用来把循环动作停在一个姿势上
  private nextIdle = 20000; // 下一个空闲小动作隔多久（毫秒），18–35 秒随机
  private pokedAt = 0;
  private standAt = 0; // 坐下后什么时候自己站起来
  private composer: HTMLElement | null = null; // 站在哪个输入框上；null 是在别的页面、自己的小画布里
  private ground = GROUND;
  private blocked = false; // 外面叫她先别出来（全屏、弹窗、收起来了）
  private form: Form = "stand";
  private swing = 0; // 被拎着时的摆角
  private swingV = 0;
  private pull = 0; // 手指的横向加速度（像素/秒²，已经平滑过）
  private speed = 0; // 手指有多快（身高/秒）
  private roll = 0;
  private rollT = 0;
  private energy = 0.7; // 精力、受惊、疲劳：决定被拎时闹不闹
  private fatigue = 0;
  private lifts: number[] = [];
  private lastShow = "";
  /** 每帧画之前叫一次，管位置的那边用。 */
  onStep: ((dt: number) => void) | null = null;
  /** 在小画布里时，画布左边在屏幕上的位置（放气泡用）。 */
  left = 0;
  private down: { x: number; y: number; t: number } | null = null;
  private mo2: MutationObserver;
  private chat: Chatter;
  private pageIdle = true; // 页面说的“真的空闲”：没在等第一个字、没在停、没断线。只看 mood 会把这几种也当成空闲
  private calmOn = false;
  /** calm：系统开了“减少动态效果”。不溜达、不做空闲小动作，只在状态变了时换姿势。 */
  get calm() {
    return this.calmOn;
  }
  set calm(v: boolean) {
    const changed = this.calmOn !== v;
    this.calmOn = v;
    this.chat.calm = v;
    if (!changed || !this.mixer || this.dead) return;
    if (this.mood === "tool" && this.face === "work") this.perform((g) => this.working(g));
    else if (v && this.mood === "idle" && this.curName in reactions) this.perform(async () => this.play("idle", .2));
  }

  constructor(host: HTMLElement, calm: boolean) {
    this.host = host;
    const cv = document.createElement("canvas");
    cv.setAttribute("aria-hidden", "true");
    host.appendChild(cv);
    this.renderer = new THREE.WebGLRenderer({ canvas: cv, alpha: true, antialias: true, powerPreference: "low-power" });
    this.chat = new Chatter(host, {
      pose: () => this.curName,
      moving: () => this.curName === "walk" || this.curName === "run",
      shown: () => !!this.body && this.running(),
      // 打招呼：被拎着、探着头、坐着时只说话不挥手，免得抢走正在演的
      wave: () => (this.composer || this.form === "stand") && this.perform(async (g) => this.once("wave", 0.22, g)),
      where: () => ({ x: this.X, ground: this.ground, CH: this.CH, sit: Math.min(1, this.drop / SIT_DROP), W: this.composer ? this.W : window.innerWidth, ox: this.composer ? 0 : this.left }),
      composer: () => this.composer,
    });
    this.calm = calm;
    // 角色画布只有输入框上方一条，3 倍屏手机按 3 倍画才不糊
    this.renderer.setPixelRatio(Math.min(3, window.devicePixelRatio || 1));
    this.renderer.outputColorSpace = THREE.SRGBColorSpace;
    this.camera.position.set(0, 0, 2000);
    this.shadow = this.makeShadow();
    cv.addEventListener("webglcontextlost", (e) => {
      e.preventDefault(); // 告诉浏览器我们要它还回来
      this.lost = true;
    });
    cv.addEventListener("webglcontextrestored", () => {
      this.lost = false;
      this.wake();
    });
    // 浅色主题下影子换成浅一点的暖棕（纯白底上黑影偏脏）
    this.mo = new MutationObserver(() => this.paintShadow());
    this.mo.observe(document.documentElement, { attributes: true, attributeFilter: ["data-theme"] });
    window.visualViewport?.addEventListener("resize", this.onViewport);
    this.ro = new ResizeObserver(() => this.resize());
    this.ro.observe(host);
    this.io = new IntersectionObserver((e) => {
      this.onScreen = e.some((x) => x.isIntersecting);
      this.wake();
    });
    this.io.observe(host);
    document.addEventListener("visibilitychange", this.onVisible);
    window.addEventListener("pointerdown", this.onDown);
    window.addEventListener("pointerup", this.onUp);
    window.addEventListener("scroll", this.onHide, { passive: true });
    // 输入框上的模型、思考强度、草稿菜单打开时她让开（菜单往上弹，正好在她身上）
    this.mo2 = new MutationObserver(this.onHide);
  }

  /** dock 站到一个输入框上；null 是离开输入框，回到自己的小画布里。画布节点由外面搬，搬完再叫这个。
   *  at 是从手里放下来的时候落在输入框的哪里；不给就站在左边。 */
  dock(composer: HTMLElement | null, at?: number) {
    const prev = this.composer;
    if (prev !== composer) {
      prev?.removeEventListener("focusin", this.onViewport);
      prev?.removeEventListener("focusin", this.onInput);
      prev?.removeEventListener("focusout", this.onViewport);
      prev?.removeEventListener("input", this.onInput);
      this.mo2.disconnect();
      composer?.addEventListener("focusin", this.onViewport);
      composer?.addEventListener("focusin", this.onInput);
      composer?.addEventListener("focusout", this.onViewport);
      composer?.addEventListener("input", this.onInput);
      if (composer) this.mo2.observe(composer, { childList: true, subtree: true });
      this.chat.dock(prev, composer);
      this.composer = composer;
    }
    this.ground = composer ? GROUND : FREE_GROUND;
    this.renderer.setPixelRatio(Math.min(composer ? 3 : 2, window.devicePixelRatio || 1)); // 在别的页面多半同时放着视频，省着画
    this.away = this.hidden = false;
    this.host.classList.remove("sunny-away", "sunny-hide");
    this.dropT = this.drop = 0;
    this.down = null;
    if (this.form === "held") this.landed();
    this.form = "stand";
    this.rollT = this.roll = this.yawT = 0;
    if (composer) this.mood = "idle";
    this.resize();
    this.X = at === undefined ? this.homeX() : Math.min(Math.max(at, this.homeX()), Math.max(this.homeX(), this.rightX()));
    if (this.mixer) this.perform(async (g) => (at === undefined || this.calm ? this.play("idle", 0) : this.once("land", 0.08, g)));
    this.touched();
    this.onHide();
    this.onViewport();
    this.wake();
    if (this.body) this.redraw();
  }

  /** setBlocked：先别画（全屏播放、弹窗开着、收起来了）。 */
  setBlocked(v: boolean) {
    if (v === this.blocked) return;
    this.blocked = v;
    if (v) this.chat.cancel();
    this.wake();
  }
  redraw() {
    this.step(performance.now(), 0.001);
    this.renderer.render(this.scene, this.camera);
  }

  get height() {
    return this.CH;
  }
  /** at 她站在画布的哪里（离左边多远）。 */
  get at() {
    return this.X;
  }
  get size() {
    return { w: this.W, h: this.H, ground: this.ground };
  }

  private shadowCanvas = document.createElement("canvas");
  private makeShadow() {
    this.shadowCanvas.width = this.shadowCanvas.height = 64;
    const m = new THREE.Mesh(new THREE.PlaneGeometry(1, 1), new THREE.MeshBasicMaterial({ map: new THREE.CanvasTexture(this.shadowCanvas), transparent: true, depthWrite: false }));
    m.renderOrder = -1;
    this.scene.add(m);
    this.shadow = m;
    this.paintShadow();
    return m;
  }
  private paintShadow() {
    const light = document.documentElement.dataset.theme === "light";
    const g = this.shadowCanvas.getContext("2d") as CanvasRenderingContext2D;
    const gr = g.createRadialGradient(32, 32, 0, 32, 32, 32);
    gr.addColorStop(0, light ? "rgba(60,35,20,.2)" : "rgba(0,0,0,.42)");
    gr.addColorStop(1, light ? "rgba(60,35,20,0)" : "rgba(0,0,0,0)");
    g.clearRect(0, 0, 64, 64);
    g.fillStyle = gr;
    g.fillRect(0, 0, 64, 64);
    if (this.shadow?.material.map) this.shadow.material.map.needsUpdate = true;
  }

  private resize() {
    this.W = this.host.clientWidth;
    this.H = this.host.clientHeight;
    this.CH = this.composer ? (window.innerWidth >= 900 ? 126 : 106) : window.innerWidth >= 900 ? 120 : 96; // 和 Aleph 的桌面断点一致
    this.renderer.setSize(this.W, this.H, false);
    Object.assign(this.camera, { left: 0, right: this.W, top: this.H, bottom: 0 });
    this.camera.updateProjectionMatrix();
    if (this.body) this.body.scale.setScalar(this.CH);
    // 输入框变窄时（转屏、拉窗口）别让她站到外面去
    if (this.body) this.X = Math.min(Math.max(this.X, this.homeX()), Math.max(this.homeX(), this.rightX()));
  }

  // 远眼补宽：脸是一张平贴花，转过去时远侧那只眼会被压窄。绕那只眼的中心做一个平滑的局部场，按脸对镜头的偏角 12°–28° 渐入。
  private farEye(m: THREE.MeshBasicMaterial) {
    m.onBeforeCompile = (sh) => {
      sh.uniforms.uFaceYaw = this.faceYaw;
      sh.fragmentShader = "uniform float uFaceYaw;\n" + sh.fragmentShader.replace("#include <map_fragment>", `
  vec2 fuv = vMapUv;
  float ft = smoothstep(0.2094, 0.4887, abs(uFaceYaw));
  if (ft > 0.0) {
    float c = uFaceYaw > 0.0 ? 0.726 : 0.276;
    float toMid = sign(0.5 - c);
    vec2 d = (fuv - vec2(c, 0.565)) / vec2(0.13, 0.15);
    float w = exp(-2.5 * dot(d, d)) * ft;
    fuv.x = c + (fuv.x - c) / (1.0 + 0.12 * w) - toMid * 0.010 * w;
    vec2 n = (fuv - vec2(0.5, 0.69)) / vec2(0.08, 0.08);
    fuv.x += toMid * 0.005 * exp(-2.5 * dot(n, n)) * ft;
  }
  vec4 sampledDiffuseColor = texture2D(map, fuv);
  diffuseColor *= sampledDiffuseColor;`);
    };
    m.needsUpdate = true;
  }

  async load(files: Promise<[ArrayBuffer, ArrayBuffer]>) {
    const loader = new GLTFLoader();
    loader.register(cspImages);
    loader.register(packed);
    const [model, moves] = await files;
    if (this.dead) return;
    const gltf = await loader.parseAsync(model, "");
    if (this.dead) return;
    const body = new THREE.Group();
    body.add(gltf.scene);
    gltf.scene.traverse((o) => {
      if ((o as THREE.Bone).isBone) this.bones[o.name] = o;
      const mesh = o as THREE.Mesh;
      if (!mesh.isMesh) return;
      const old = mesh.material as THREE.MeshStandardMaterial;
      // 贴图里已经画好了明暗，按原色显示，和设计图一致；脸那层带透明边，叠在原来的脸上
      const m = new THREE.MeshBasicMaterial({ map: old.map, transparent: old.transparent, depthWrite: !old.transparent, side: old.side });
      mesh.material = m;
      // 脸这层在眼睛一圈有好几层叠着，俯视时前后层会错开；写深度让最前面那层说了算
      if (mesh.name.startsWith("sunny_face")) {
        this.faceMat = m;
        m.depthWrite = true;
        if (old.map) this.faceTex.neutral = old.map;
        mesh.renderOrder = 2;
        this.farEye(m);
        this.eyes = comicEyes(m);
      }
      old.dispose();
      mesh.frustumCulled = false;
      if (/^sunny_(bag|bagflap|bagin|note)$/.test(mesh.name)) {
        this.props[mesh.name as "sunny_bag"] = mesh;
        mesh.visible = mesh.name === "sunny_bag" || mesh.name === "sunny_bagflap"; // 里面的东西和小本子用到才出来
        m.side = THREE.DoubleSide;
      }
      const dict = mesh.morphTargetDictionary;
      if (dict && "SitSkirt" in dict) this.sitMorph.push([mesh, dict.SitSkirt]);
    });
    // 其余 13 张表情在后台取，先让她用默认的脸出来；哪张没取到就一直用默认的脸代替
    const tl = new THREE.TextureLoader();
    for (const [path, url] of Object.entries(faceURLs)) {
      const name = path.slice(path.lastIndexOf("/") + 1, -5) as Face;
      tl.loadAsync(url).then(
        (t) => {
          if (this.dead) return t.dispose();
          t.flipY = false; // 和 glb 里的贴图一样的约定
          t.colorSpace = THREE.SRGBColorSpace;
          this.faceTex[name] = t;
        },
        () => null,
      );
    }
    this.scene.add(body);
    this.body = body;
    const mixer = new THREE.AnimationMixer(gltf.scene);
    this.mixer = mixer;
    this.cast = wardrobe(gltf.scene);
    this.selectCharacter();
    this.detachCast = onCharacter(() => {
      this.chat.cancel(); // 清掉上个角色的自我介绍和排队的台词。
      this.selectCharacter();
      this.wake();
    });
    this.learn(clips(moves));
    this.learn(antics(gltf.scene));
    this.learn(gags(gltf.scene));
    this.flair = buildFlair(gltf.scene);
    this.resize();
    this.X = this.homeX();
    this.play("idle", 0);
    this.onHide();
    this.wake();
    void this.rest();
  }

  // rest 她已经出来了，再把其余动作取回来。没取到就先只会站、坐、走这几样，过一会儿再试
  private async rest(tries = 0): Promise<void> {
    try {
      const more = await moreMoves();
      if (this.dead) return;
      this.learn(clips(more));
      this.full = true;
      // 正好在做一件要用到新动作的事：按现在的状态重新演
      const m = this.mood;
      if (m !== "idle") {
        this.mood = "idle";
        this.setMood(m);
      }
    } catch {
      if (tries < 3) window.setTimeout(() => !this.dead && void this.rest(tries + 1), 15_000);
    }
  }

  private learn(list: THREE.AnimationClip[]) {
    if (!this.mixer) return;
    for (const clip of list) {
      const a = this.mixer.clipAction(clip);
      const once = ONCE.has(clip.name);
      a.setLoop(once ? THREE.LoopOnce : THREE.LoopRepeat, Infinity);
      a.clampWhenFinished = once;
      this.acts[clip.name as Pose] = a;
    }
  }

  /** topic 她刚才在做什么（聊天时告诉她的“大脑”，问她“刚才在干嘛”接得上）。 */
  get doing(): string {
    return this.form === "held" ? "held" : this.form.startsWith("edge") ? "edge" : (this.chat.doing() ?? (this.curName === "sit" ? "sit" : "idle"));
  }
  /** mute：正在聊天，她自己的碎碎念先停。 */
  mute(v: boolean) {
    this.chat.muted = v;
    if (v) this.chat.cancel();
  }
  /** line 说一句现成的话（模型写的碎碎念、看剧时的反应）。 */
  line(text: string): boolean {
    return this.chat.free(text);
  }

  dispose() {
    this.dead = true;
    cancelAnimationFrame(this.raf);
    this.ro.disconnect();
    this.io.disconnect();
    this.mo.disconnect();
    document.removeEventListener("visibilitychange", this.onVisible);
    window.removeEventListener("pointerdown", this.onDown);
    window.visualViewport?.removeEventListener("resize", this.onViewport);
    this.composer?.removeEventListener("focusin", this.onViewport);
    this.composer?.removeEventListener("focusin", this.onInput);
    this.composer?.removeEventListener("focusout", this.onViewport);
    this.composer?.removeEventListener("input", this.onInput);
    window.removeEventListener("pointerup", this.onUp);
    window.removeEventListener("scroll", this.onHide);
    this.mo2.disconnect();
    this.detachCast?.();
    this.flair?.dispose();
    this.chat.dispose();
    // ImageBitmap 不会被自动回收，要自己 close；不然在手机上反复进出几次会把显存和 WebGL 上下文耗光
    const close = (t: THREE.Texture | null | undefined) => {
      if (!t) return;
      const img = t.image as ImageBitmap | undefined;
      if (typeof ImageBitmap !== "undefined" && img instanceof ImageBitmap) img.close();
      t.dispose();
    };
    this.scene.traverse((o) => {
      const m = o as THREE.Mesh;
      if (!m.isMesh) return;
      m.geometry.dispose();
      const mat = m.material as THREE.MeshBasicMaterial;
      close(mat.map);
      mat.dispose();
    });
    for (const t of Object.values(this.faceTex)) close(t);
    this.renderer.dispose();
    this.renderer.forceContextLoss();
    this.renderer.domElement.remove();
  }

  // ---------- 页面给的状态和反应 ----------

  /** setContext：页面别的情况（真的空闲、空对话页、这一轮的编号）和“让小葵说话”的开关。要在 setMood 之前告诉她。 */
  setContext(c: Context, talk: boolean) {
    this.pageIdle = c.idle;
    this.chat.ctx = c;
    if (this.chat.on && !talk) this.chat.cancel();
    this.chat.on = talk;
  }

  setSky(s: Sky | null) {
    this.chat.sky = s;
  }

  /** setMood：Agent 这一轮的持续状态。和现在一样就什么也不做。 */
  setMood(m: Mood) {
    this.host.dataset.mood = m; // 只给自动测试和调试看
    if (m === this.mood) return;
    this.mood = m;
    this.touched();
    this.chat.setMood(m);
    if (!this.mixer) return;
    switch (m) {
      case "think":
        // Agent 想事情往往要几十秒：先托着腮想，想久了换成两手勾着左右晃（等着等着哼起歌来），两个轮着来
        this.perform(async (g) => {
          for (;;) {
            this.play("think", 0.3);
            if (this.calm) return this.until(g);
            if (!(await this.sleep(14000 + Math.random() * 10000, g))) return;
            if (!(await this.release(g))) return;
            this.play("wait_rock", 0.35);
            if (!(await this.sleep(9000 + Math.random() * 7000, g))) return;
            this.play("idle", 0.25);
            if (!(await this.sleep(300, g))) return;
          }
        });
        break;
      case "tool":
        this.perform((g) => this.working(g));
        break;
      case "ask":
        this.perform(async (g) => {
          if (!(await this.release(g))) return;
          this.play("ask", 0.28); // 举手；开口说的那句（“这里要你决定。”）由 chatter 安排，嘴型跟着气泡
          await this.until(g);
        });
        break;
      case "talk":
        // 流式出字：站着说话。嘴按不规则的“音节”一张一合，偶尔张大一点；说一两句停一下，闭嘴、照常眨眼
        this.perform(async (g) => {
          this.play("idle", 0.3);
          if (this.calm) return; // 减少动态效果：不一张一合
          for (;;) {
            const until = performance.now() + 1500 + Math.random() * 1500;
            while (performance.now() < until) {
              this.face = Math.random() < 0.15 ? "open" : "talk";
              if (!(await this.sleep(140 + Math.random() * 100, g))) return;
              this.face = "neutral";
              if (!(await this.sleep(140 + Math.random() * 100, g))) return;
            }
            if (!(await this.sleep(400 + Math.random() * 400, g))) return;
          }
        });
        break;
      case "idle":
      case "wait":
        this.perform(async () => {
          this.play("idle", 0.32);
        }, this.peeking); // 探着头时脸照样朝屏幕里
        break;
    }
  }

  // 工具在跑：先挑一个和工具对得上的（搜东西就张望、翻包，写东西就记笔记），
  // 同一个工具跑久了隔十几秒换一个，不连着重复。换之前手先放下来，免得从一个姿势直接扫到另一个
  private tool = "";
  setTool(name: string) {
    this.tool = name;
  }
  private lastWork: Pose = "peek";
  private nextReaction = 0;
  private async working(g: number) {
    this.face = "work";
    if (this.calm) {
      this.play("peek", 0.35);
      return this.until(g);
    }
    for (;;) {
      const t = this.tool.toLowerCase();
      const w: Record<string, number> = { peek: 30, work_bag: 14, work_palm: 24 };
      const searching = /search|web|browse|fetch|find|grep|glob|navigate|crawl/.test(t);
      const writing = /write|edit|patch|note|todo|plan/.test(t);
      if (searching) Object.assign(w, { work_palm: 36, work_bag: 34 });
      else if (/read|file|memory|list|view|open/.test(t)) Object.assign(w, { work_bag: 44, work_palm: 24 });
      else if (writing) Object.assign(w, { work_palm: 50 });
      else if (/exec|shell|terminal|bash|command|code|python|run/.test(t)) Object.assign(w, { peek: 56 });
      if (performance.now() >= this.nextReaction) {
        w.work_snoop = searching ? 67 : 10;
        w.work_aha = writing ? 38 : 17;
      }
      if (!this.cast?.hasBag) delete w.work_bag;
      if (this.lastWork in w) w[this.lastWork] *= 0.15;
      const next = pick(w) as Pose;
      const stay = 9000 + Math.random() * 7000;
      if (this.curName !== "idle") {
        this.play("idle", 0.22);
        if (!(await this.sleep(220, g))) return;
      }
      if (next === "work_snoop" || next === "work_aha") {
        // 工具运行时间不定。短动作只演一次，结束后安静工作，工具中断时立即让位。
        this.nextReaction = performance.now() + 30000;
        this.play(next, .28);
        const after = next === "work_snoop" ? "peek" : "work_palm";
        await this.done(next, g, after);
        if (g !== this.gen || this.dead) return;
      } else this.play(next, 0.32);
      if (!(await this.sleep(stay, g))) return;
    }
  }

  /** release 托腮的手先从下巴上拿开（切到待机 0.2 秒），再做举手、欢呼：直接交叉淡入时手会扫过脸和裙子（第十四轮 Codex 试算）。 */
  private async release(g: number) {
    if (this.curName !== "think") return true;
    this.play("idle", 0.2);
    return this.sleep(200, g);
  }

  /** cue：一次性的反应。做完回到当前状态。secs 是这一轮等了多少秒。 */
  cue(c: Cue, secs = 0): void {
    this.touched();
    if (c === "done") this.chat.done(secs);
    if (!this.mixer) return;
    switch (c) {
      case "done":
        if (this.calm) return this.cue("ok"); // 减少动态效果：不跳起来
        this.mood = "idle";
        this.perform(async (g) => {
          if (!(await this.release(g))) return;
          await this.once("cheer", 0.28, g);
        });
        break;
      case "ok":
        // 很快就答完的简短回答：不跳起来，笑一下就好
        this.mood = "idle";
        this.perform(async (g) => {
          this.play("idle", 0.3);
          this.face = "shut";
          await this.sleep(900, g);
        });
        break;
      case "failed":
        this.mood = "idle";
        this.perform(async (g) => {
          if (!(await this.release(g))) return;
          await this.once("sad", 0.28, g);
        });
        break;
      case "stopped":
        this.mood = "idle";
        this.perform(async () => {
          this.play("idle", 0.3);
        });
        break;
    }
  }

  // ---------- 表演 ----------

  private homeX = () => (this.composer ? this.CH * 0.69 : this.W / 2); // 输入框左侧；自己的小画布里站正中间
  private rightX = () => (this.composer ? this.W - this.CH * 0.69 : this.W / 2);
  private touched() {
    this.idleSince = this.lastTouch = performance.now();
    this.yawned = false;
  }

  /** perform 开始一段新的表演：先打断上一段，从坐着起来，转回正面。 */
  private perform(fn: (g: number) => Promise<void>, keepYaw = false) {
    const g = ++this.gen;
    this.busy = true;
    this.face = "neutral";
    void (async () => {
      if (this.curName === "sit") {
        this.dropT = 0;
        this.play("idle", 0.35);
        if (!(await this.sleep(380, g))) return;
      }
      if (!keepYaw) this.yawT = 0; // 走/跑以外的动作都正对镜头做
      await fn(g);
      if (g === this.gen) {
        this.busy = false;
        this.face = "neutral";
      }
    })();
  }

  private selectCharacter() {
    const id = character();
    this.cast?.change(id);
    if (this.cast?.hasBag) return;
    // 正在翻包或上一段翻包还在淡出时，立即移除整段姿势和包内道具。
    this.bagOpen = 0;
    if (this.curName === "work_bag") this.play("work_palm", 0);
    this.acts.work_bag?.stop();
    this.showProps(0);
  }

  private play(name: Pose, fade = FADE) {
    // 抽取动作后可能还要等上一个姿势收尾，等待期间也能切换角色。
    if (name === "work_bag" && !this.cast?.hasBag) name = "work_palm";
    const next = this.acts[name];
    // 这个动作还没下完：先站着
    if (!next) return void (name !== "idle" && !this.full && this.play(name.startsWith("held") ? "held_good" : "idle", fade));
    if (this.cur === next && next.loop !== THREE.LoopOnce) return;
    next.reset().setEffectiveWeight(1).setEffectiveTimeScale(1).play();
    if (this.cur && fade > 0) this.cur.crossFadeTo(next, fade, false);
    else if (this.cur) this.cur.stop();
    this.cur = next;
    this.curName = name;
    // 短动作收尾或切换无挎包的角色后，按实际停留的工作姿势降权，避免马上重复。
    if (name === "peek" || name === "work_palm" || name === "work_bag") this.lastWork = name;
    this.sinceSwitch = 0;
    this.host.dataset.pose = name; // 只给自动测试和调试看：现在在做哪个动作、站在哪
    this.host.dataset.x = String(Math.round(this.X));
  }

  /** once 播一个一次性动作，播完（或被打断）返回。 */
  private async once(name: Pose, fade: number, g: number) {
    this.play(name, fade);
    await this.done(name, g);
  }

  /** done 等一个一次性动作播完；没被打断时直接过渡到后续姿势。 */
  private async done(name: Pose, g: number, after: Pose = "idle") {
    const a = this.acts[name];
    if (!a) return this.nextFrame();
    // 播完时 three.js 会把它停在最后一帧（paused）；被打断时 gen 会变
    do await this.nextFrame();
    while (g === this.gen && !this.dead && a.isRunning());
    if (g === this.gen && !this.dead) this.play(after, 0.3);
  }

  /** sleep 等一段时间；中途被打断返回 false。 */
  private async sleep(ms: number, g: number) {
    const end = performance.now() + ms;
    while (performance.now() < end) {
      await this.nextFrame();
      if (g !== this.gen || this.dead) return false;
    }
    return true;
  }
  private async until(g: number) {
    while (g === this.gen && !this.dead) await this.nextFrame();
  }
  private nextFrame() {
    return new Promise<void>((r) => this.waiters.push(r));
  }

  private async moveTo(x: number, gait: "walk" | "run", g: number) {
    const dir = Math.sign(x - this.X) || 1;
    this.yawT = dir * YAW[gait];
    this.play(gait);
    const vmax = SPEED[gait] * this.CH;
    const acc = vmax / 0.35; // 0.35 秒加到全速，到点前按同样的减速度停下
    let v = 0;
    const a = this.acts[gait];
    while (g === this.gen && (x - this.X) * dir > 0.5) {
      await this.nextFrame();
      const left = Math.abs(x - this.X);
      const want = Math.min(vmax, Math.sqrt(2 * acc * left));
      v = v < want ? Math.min(want, v + acc * this.lastDt) : want;
      this.X += dir * Math.min(left, v * this.lastDt);
      a?.setEffectiveTimeScale(v / vmax); // 步子按实际走了多远往前推，不打滑
    }
    a?.setEffectiveTimeScale(1);
    if (g === this.gen) this.yawT = 0;
  }

  // 空闲时隔一会儿做个小动作：多半是在输入框上溜达，偶尔挥手、想事情；很久没人理打一个哈欠
  private idleTick(now: number) {
    if (this.busy || this.mood !== "idle" || this.calm || !this.pageIdle || !this.full) return;
    if (this.chat.voice.line) return; // 正说着话：说完再动
    if (!this.composer && this.form !== "stand") {
      // 坐在小窗上、探着头时不做站着的小动作，只偶尔自言自语
      if (this.form === "sit" && now - this.idleSince > this.nextIdle) {
        this.idleSince = now;
        this.chat.act("sitting");
      }
      return;
    }
    if (this.curName !== "idle") this.idleSince = Math.max(this.idleSince, now - 5000); // 动作做完至少站 2 秒
    if (now - this.idleSince < this.nextIdle) return;
    this.idleSince = now;
    this.nextIdle = 18000 + Math.random() * 17000; // 聊天页是用来读的：小动作别太勤
    if (now - this.lastTouch > 45000 && !this.yawned) {
      this.yawned = true;
      this.perform(async (g) => {
        await this.once("yawn", 0.28, g);
        if (g === this.gen) this.chat.act("yawned");
      });
      return;
    }
    const r = Math.random();
    // 好一会儿没人理、输入框是空的：坐到输入框沿上晃腿（有附件或打了字时不坐，垂下的小腿会挡住它们）
    if (now - this.lastTouch > 30000 && this.curName !== "sit" && this.composer && this.composerEmpty() && document.activeElement?.tagName !== "TEXTAREA" && Math.random() < 0.25) {
      this.standAt = now + 60000 + Math.random() * 60000;
      this.perform(async () => {
        this.play("sit", 0.45);
        this.dropT = SIT_DROP;
        this.chat.act("sat");
      });
      return;
    }
    if (this.curName === "sit") {
      // 坐一两分钟再站起来；坐着时偶尔自言自语
      if (now > this.standAt) this.perform(async () => this.play("idle", 0.35));
      else this.chat.act("sitting");
      return;
    }
    // 站着时的小动作：不和上一次的重复
    if (r < (this.composer ? 0.5 : 0.8)) {
      const w: Record<string, number> = { wave: 14, idle_sky: 24, idle_clip: 18, idle_stretch: 20, idle_toe: 24, idle_sneeze: 15, idle_dizzy: 10 };
      if (this.lastIdle in reactions) { delete w.idle_sneeze; delete w.idle_dizzy; }
      if (this.lastIdle in w) delete w[this.lastIdle];
      const next = pick(w) as Pose;
      this.lastIdle = next;
      this.perform(async (g) => {
        await this.once(next, 0.25, g);
        if (g === this.gen && !(next in reactions) && (next === "wave" || Math.random() < 0.4)) this.chat.act("waved");
      });
    } else if (r < 0.62 || !this.composer)
      this.perform(async (g) => {
        this.play("think", 0.3);
        this.chat.act("think");
        if (await this.sleep(4600, g)) {
          this.play("idle", 0.35);
          this.chat.act("thought");
        }
      });
    else this.perform((g) => this.wander(g), true);
  }

  private lastIdle = "";

  private composerEmpty() {
    const box = this.composer;
    const ta = box?.querySelector("textarea");
    return !!box && !box.querySelector(".tray") && !ta?.value;
  }

  private async wander(g: number) {
    const lo = this.homeX();
    const hi = this.rightX();
    if (hi - lo < this.CH) return; // 输入框太窄就不走了
    let x = lo + Math.random() * (hi - lo);
    if (Math.abs(x - this.X) < this.CH * 0.8) x = this.X - lo > hi - this.X ? lo + Math.random() * (this.X - lo) * 0.5 : hi - Math.random() * (hi - this.X) * 0.5;
    const gait = Math.abs(x - this.X) > (hi - lo) * 0.55 && Math.random() < 0.3 ? "run" : "walk";
    await this.moveTo(x, gait, g);
    if (g !== this.gen) return;
    this.play("idle", gait === "run" ? 0.18 : 0.3);
    this.chat.act(gait === "run" ? "ranArrive" : "arrive");
  }

  // 在她身上轻点一下（按下到抬起不超过 0.35 秒、没挪动超过 8px）就是“戳一下”。
  // 点在按钮、链接、输入框、菜单、审批卡上的不算（她只是站在前面）；拖动、滚动、选字也不算。
  private onDown = (e: PointerEvent) => {
    const el = e.target as Element | null;
    if (!this.composer) return; // 在别的页面由 ctl.ts 的按钮管
    this.down = el?.closest("button, a, textarea, input, select, label, [role=menu], [role=menuitemradio], .approval") ? null : { x: e.clientX, y: e.clientY, t: performance.now() };
  };
  private onUp = (e: PointerEvent) => {
    const d = this.down;
    this.down = null;
    if (!d || !this.body || !this.mixer || this.hidden) return;
    if (Math.hypot(e.clientX - d.x, e.clientY - d.y) > 8 || performance.now() - d.t > 350) return;
    if (String(window.getSelection() ?? "")) return;
    // 等你批准时不戳：举着的手放下来会让人以为批过了
    if (this.mood === "ask" || performance.now() - this.pokedAt < 1500) return;
    const r = this.host.getBoundingClientRect();
    const px = e.clientX - r.left;
    const py = r.bottom - e.clientY;
    const CH = this.CH;
    if (Math.abs(px - this.X) < CH * 0.24 && py > GROUND - this.drop * CH && py < GROUND + CH * (1 - this.drop)) this.poke(true, py > GROUND + CH * (0.52 - this.drop));
  };

  /** poke 戳她一下。戳到头多半歪过来蹭一蹭，戳到身上多半怕痒缩一下，突然一下会吓一跳；连着戳就轮着来，不连着做同一个。
   *  speak 是 false 时不说话（正要打开聊天）。 */
  private lastPoke = "";
  poke(speak = true, head = Math.random() < 0.4) {
    if (!this.mixer || performance.now() - this.pokedAt < 1500) return;
    this.touched();
    this.pokedAt = performance.now();
    if (speak) this.chat.poke(this.curName);
    if (this.peeking) {
      // 探着头的时候不跳：眨一下眼，笑一笑
      this.perform(async (g) => {
        this.face = "blink";
        if (!(await this.sleep(260, g))) return;
        this.face = "shut";
        await this.sleep(900, g);
      }, true);
      return;
    }
    const back = this.form;
    const w: Record<string, number> = head ? { poke_nuzzle: 60, poked: 25, poke_ticklish: 15 } : { poke_ticklish: 44, poked: 32, poke_nuzzle: 24 };
    if (this.lastPoke in w) w[this.lastPoke] *= 0.1;
    const how = this.calm ? "poke_nuzzle" : (pick(w) as Pose);
    this.lastPoke = how;
    this.perform(async (g) => {
      this.face = "blink";
      this.play(how, how === "poked" ? 0.08 : 0.14);
      if (!(await this.sleep(650, g))) return;
      this.face = "neutral";
      await this.done(how, g);
      if (g !== this.gen) return;
      if (!this.composer && back !== "stand" && back !== "held") return this.setForm(back, true);
      const m = this.mood; // 戳完回到 Agent 当时的状态
      this.mood = "idle";
      if (m !== "idle") this.setMood(m);
    });
  }

  // ---------- 在别的页面 ----------

  /** setForm 换一个样子。again 是就算一样也重新摆一遍。 */
  setForm(f: Form, again = false) {
    if (f === this.form && !again) return;
    const from = this.form;
    this.form = f;
    const peek = f === "edge-left" || f === "edge-right" ? PEEK[f] : null;
    this.rollT = (peek?.roll ?? 0) * RAD;
    if (from === "held" && f !== "held") this.landed();
    switch (f) {
      case "held":
        this.perform((g) => this.heldShow(g));
        break;
      case "edge-left":
      case "edge-right":
        this.perform(async (g) => {
          if (from !== "stand" && from !== "watch") {
            this.play("idle", 0.16); // 从坐着、被拎着换过来先回到站姿，免得手扫过身体
            if (!(await this.sleep(160, g))) return;
          }
          this.play("idle", 0.28);
          this.yawT = (peek?.yaw ?? 0) * RAD;
        });
        break;
      case "sit":
        this.perform(async (g) => {
          if (from === "held") await this.once("land", 0.12, g);
          if (g !== this.gen) return;
          this.play("sit", 0.4);
          this.dropT = SIT_DROP;
        });
        break;
      default:
        this.perform(async (g) => {
          if (from === "held" && !this.calm) await this.once("land", 0.12, g);
          else this.play("idle", 0.3);
          if (g === this.gen && f === "watch") this.yawT = this.watchYaw;
        });
    }
  }
  /** peek：从这一边探头时，头顶的挂点在屏幕里面多远（身高的比例）。 */
  peek(f: "edge-left" | "edge-right") {
    return PEEK[f].into;
  }
  /** snap：不用慢慢歪过去、转过去，直接到位。 */
  snap() {
    this.roll = this.rollT;
    if (this.form !== "edge-left" && this.form !== "edge-right") return;
    this.yaw = this.yawT = PEEK[this.form].yaw * RAD;
    this.yawV = 0;
  }
  /** 陪你看的时候朝哪边转（弧度，负的是她往屏幕左边看）、抬多少头。 */
  private watchYaw = -0.42;
  private watchUp = 0.14;
  setWatch(yaw: number, up: number) {
    this.watchYaw = yaw;
    this.watchUp = up;
    if (this.form === "watch" && !this.busy) this.yawT = yaw;
  }

  /** drag 告诉她手指怎么动：ax 是横向加速度（像素/秒²），v 是速度（像素/秒）。 */
  drag(ax: number, v: number) {
    const lim = 60 * this.CH;
    this.pull = Math.max(-lim, Math.min(lim, ax));
    this.speed = v / this.CH;
  }

  private landed() {
    this.chat.released(!this.peeking); // 探着头时脚没着地，不说“踩到啦”
    this.swing = this.swingV = this.pull = this.speed = 0;
  }

  // 被拎着：不是循环播一个动作，是一阵一阵的——闹两下，停住看看你，再伸手，最后认命。
  // 先按这会儿的精力和疲劳抽一种脾气，再一段一段往下演；抽到的和上次一样时机会减半。
  private async heldShow(g: number) {
    const now = performance.now();
    this.lifts = this.lifts.filter((t) => now - t < 30_000);
    this.lifts.push(now);
    this.fatigue = Math.min(1, this.fatigue + (this.lifts.length > 1 ? 0.14 : 0.06));
    this.touched();
    if (this.calm) {
      // 减少动态效果：只乖乖悬着
      this.play("held_good", 0.2);
      return this.until(g);
    }
    const w: Record<string, number> =
      this.fatigue > 0.7 ? { fuss: 5, good: 30, scare: 65 }
      : this.lifts.length >= 3 ? { fuss: 18, good: 25, scare: 57 }
      : this.energy > 0.75 ? { fuss: 52, good: 33, scare: 15 }
      : { fuss: 38, good: 42, scare: 20 };
    if (this.lastShow) w[this.lastShow] *= 0.45;
    const show = pick(w);
    this.lastShow = show;
    const stay = async (p: HeldPose, ms: number, face: Face = "neutral", fade = 0.3) => {
      this.face = face;
      this.play(p, fade);
      return this.sleep(ms, g);
    };
    const burst = async (p: HeldPose, face: Face, fade = 0.13) => {
      this.face = face;
      this.play(p, fade);
      const a = this.acts[p];
      do await this.nextFrame();
      while (g === this.gen && a?.isRunning());
      return g === this.gen;
    };
    const rand = (a: number, b: number) => a + Math.random() * (b - a);
    this.chat.held(show);
    if (show !== "good") {
      if (!(await burst("held_stiff", "open", 0.12))) return;
    }
    if (show === "scare") {
      if (!(await stay("held_good", rand(500, 900), "blink", 0.14))) return;
      if (Math.random() < 0.45 && !(await burst("held_kick", "open"))) return;
      this.fatigue = Math.min(1, this.fatigue + 0.1);
      if (!(await stay("held_limp", rand(5000, 8000), "drowsy", 0.42))) return;
    } else if (show === "fuss") {
      if (!(await burst("held_kick", "open"))) return;
      if (!(await stay("held_good", rand(600, 1000), "neutral", 0.18))) return; // 停住，看看你
      if (!(await burst("held_plead", "sad", 0.2))) return;
      if (!(await stay("held_good", rand(900, 1500), "neutral", 0.2))) return;
      if (Math.random() < 0.7 && !(await burst("held_kick", "sad"))) return;
      this.fatigue = Math.min(1, this.fatigue + 0.2);
      if (!(await stay("held_good", rand(1200, 2000), "half", 0.2))) return;
    } else if (!(await stay("held_good", rand(4500, 8000), "neutral", 0.2))) return;
    // 还没放手：接着一段一段来，越久越安静
    let last: HeldPose = "held_good";
    for (;;) {
      const long = (performance.now() - now) / 1000;
      const fast = this.speed > 5;
      const w: Record<string, number> = { held_good: 42, held_kick: long > 15 ? 3 : 14 * (1 - this.fatigue), held_plead: long > 15 ? 5 : 16, held_limp: long > 15 ? 60 : 22 + 20 * this.fatigue };
      if (last in w) w[last] = 6;
      const next: HeldPose = fast && (last as string) !== "held_stiff" ? "held_stiff" : (pick(w) as HeldPose);
      last = next;
      const ok =
        next === "held_kick" ? await burst(next, Math.random() < 0.5 ? "open" : "sad")
        : next === "held_plead" ? await burst(next, "sad", 0.2)
        : next === "held_stiff" ? await burst(next, "open", 0.1)
        : next === "held_limp" ? await stay(next, rand(2600, 6000), Math.random() < 0.35 ? "blink_calm" : "drowsy", 0.42)
        : await stay(next, rand(900, 3400), "neutral", 0.3);
      if (!ok) return;
      if (next === "held_kick") this.fatigue = Math.min(1, this.fatigue + 0.15);
    }
  }

  // ---------- 每帧 ----------

  private onVisible = () => {
    this.visible = document.visibilityState === "visible";
    if (this.visible) this.touched(); // 切出去一会儿再回来，不要马上打哈欠
    this.wake();
  };
  // 手机键盘弹起来、横着拿，屏幕上只剩一小块时先让开（淡出、不画），键盘收起、转回来再出来
  private onViewport = () => {
    const vv = window.visualViewport;
    if (!this.composer) return;
    const typing = document.activeElement?.tagName === "TEXTAREA" && this.composer.contains(document.activeElement);
    const away = !!vv && vv.height < SHORT && (typing || window.innerHeight < SHORT);
    if (away === this.away) return;
    this.away = away;
    if (away) this.chat.cancel();
    this.host.classList.toggle("sunny-away", away);
    this.wake();
  };
  // 开始打字：坐着的话站起来，别让小腿挡着字
  private onInput = () => {
    this.touched();
    if (this.curName === "sit" && this.mood === "idle") this.perform(async () => this.play("idle", 0.35));
  };
  private onHide = () => {
    const box = this.composer;
    if (!box) return;
    const doc = document.documentElement;
    const up = doc.scrollHeight - (window.innerHeight + window.scrollY);
    const reading = up > 240; // 往上翻看历史：她会压在正文上
    // 往上翻一点、正文到她身后了：那块能拎的不接收点击，链接和按钮照样点得到
    const talk = box.parentElement?.querySelector(".thread");
    const end = talk ? talk.getBoundingClientRect().bottom - parseFloat(getComputedStyle(talk).paddingBottom) : -Infinity;
    this.host.classList.toggle("sunny-over", end > box.getBoundingClientRect().top - this.CH);
    const menu = !!box?.querySelector(".mpick-menu");
    const hidden = reading || menu;
    if (hidden === this.hidden) return;
    this.hidden = hidden;
    if (hidden) this.chat.cancel();
    this.host.classList.toggle("sunny-hide", hidden);
    this.wake();
  };
  // 页面在后台、或者画布滚出屏幕时不画；回来时重新开始
  private running() {
    return !this.dead && !this.lost && !this.away && !this.hidden && !this.blocked && this.visible && this.onScreen;
  }
  private wake() {
    if (this.raf || !this.running()) return;
    this.last = performance.now();
    this.raf = requestAnimationFrame(this.frame);
  }

  private frame = (now: number) => {
    this.raf = 0;
    if (!this.running()) return;
    // 动作是按 30 帧做的：最多画 60 帧；站着不动（待机、没在走）超过 1 秒降到 30 帧，系统要求减少动态效果时一直 30 帧
    // 在别的页面平时 30 帧（多半同时放着视频），探着头 20 帧就够，拎着的时候才放开到 60 帧
    // 减少动态效果时，姿势换完就停着不动，一秒画 10 帧，只够眨眼
    const frozen = this.calm && this.sinceSwitch > 1.5 && !this.chat.voice.line;
    const cap = this.form === "held" ? 1000 / 60 : frozen ? 1000 / 10 : !this.composer && this.peeking && !this.chat.voice.line ? 1000 / 20 : this.calm || this.still > 1 || !this.composer ? 1000 / 30 : 1000 / 60;
    if (now - this.last < cap - 2) {
      this.raf = requestAnimationFrame(this.frame);
      return;
    }
    const dt = Math.min(0.05, Math.max(0.001, (now - this.last) / 1000));
    this.last = now;
    this.lastDt = dt;
    const w = this.waiters;
    this.waiters = [];
    for (const r of w) r();
    this.onStep?.(dt);
    if (this.body && this.mixer) this.step(now, dt);
    this.still = this.curName === "idle" && Math.abs(this.yaw) < 0.01 ? this.still + dt : 0;
    this.renderer.render(this.scene, this.camera);
    if (this.running()) this.raf = requestAnimationFrame(this.frame);
  };

  private step(now: number, dt: number) {
    const body = this.body as THREE.Group;
    const bones = this.bones;
    const CH = this.CH;
    if (this.tipQ && bones.head) bones.head.quaternion.multiply(this.tipQ.invert()); // 先撤掉上一帧加的抬头和回看
    this.tipQ = null;
    if (this.lookQ && bones.head) bones.head.quaternion.premultiply(this.lookQ.invert());
    for (let i = this.hairUndo.length - 1; i >= 0; i--) this.hairUndo[i][0].quaternion.premultiply(this.hairUndo[i][1].invert());
    this.hairUndo.length = 0;
    this.sinceSwitch += dt;
    // 减少动态效果：循环的动作淡入完就停在那个姿势上，只有换状态时才动
    const freeze = this.calm && this.cur?.loop !== THREE.LoopOnce && this.sinceSwitch > 0.6;
    (this.mixer as THREE.AnimationMixer).update(freeze ? 0 : dt);
    // 转身用临界阻尼（起转和收住都是缓的），避免一下子甩到头发
    this.yawV += (-(7 ** 2) * (this.yaw - this.yawT) - 2 * 7 * this.yawV) * dt;
    this.yaw += this.yawV * dt;
    this.drop = lerp(this.drop, this.dropT, 1 - Math.exp(-dt * 6));
    for (const [m, i] of this.sitMorph) if (m.morphTargetInfluences) m.morphTargetInfluences[i] = Math.min(1, this.drop / SIT_DROP);
    this.showProps(dt);
    if (this.form === "held") this.pendulum(dt);
    else {
      const out = this.peeking && !this.calm && this.chat.voice.line ? 1 : 0;
      this.talkOut = lerp(this.talkOut, out, 1 - Math.exp(-dt * 7));
      this.roll = lerp(this.roll, this.rollT + Math.sign(this.rollT) * this.talkOut * TALK_OUT.roll * RAD, 1 - Math.exp(-dt * 9));
      this.fatigue *= Math.exp(-dt / 50); // 歇着的时候慢慢缓过来
    }
    const h = HANG * CH;
    body.position.set(this.X + Math.sin(this.roll) * h - Math.sign(this.rollT) * this.talkOut * TALK_OUT.into * CH, this.ground - this.drop * CH + (1 - Math.cos(this.roll)) * h, 0);
    body.rotation.set(TILT, this.yaw, this.roll, "ZXY"); // 先转身，再俯视，最后在屏幕里歪（被拎着时绕后领摆）
    this.lookQ = null;
    this.faceYaw.value = this.yaw;
    if (bones.head && !this.peeking && Math.abs(this.yaw) > 1e-3) {
      // 绕她自己的竖轴回看镜头
      body.updateMatrixWorld(true);
      const up = new THREE.Vector3(0, 1, 0).applyQuaternion(body.getWorldQuaternion(new THREE.Quaternion()));
      const qp = (bones.head.parent as THREE.Object3D).getWorldQuaternion(new THREE.Quaternion()).invert();
      const k = Math.min(1, Math.max(0, (Math.abs(this.yaw) - YAW.walk) / (YAW.run - YAW.walk)));
      // 陪你看画面时脸跟着身体转过去，不回看镜头
      // 转过 60° 以后慢慢收回来，到 110° 头就跟身体一个方向：背对镜头还硬要回看，脖子会拧过去
      const y = Math.atan2(Math.sin(this.yaw), Math.cos(this.yaw));
      const off = Math.min(1, Math.max(0, (Math.abs(y) - YAW.run) / (Math.PI * 0.61 - YAW.run)));
      const ang = this.form === "watch" ? 0 : -(LOOK_BACK.walk + (LOOK_BACK.run - LOOK_BACK.walk) * k) * y * (1 - off * off * (3 - 2 * off));
      this.faceYaw.value = y + ang;
      this.lookQ = new THREE.Quaternion().setFromAxisAngle(up.clone().applyQuaternion(qp).normalize(), ang);
      bones.head.quaternion.premultiply(this.lookQ);
      const [chains, frac] = HAIR_UNLOOK;
      for (const c of chains) {
        for (let i = 2; i <= 4; i++) {
          const b = bones[`${c}_${i}`];
          if (!b) continue;
          const parent = b.parent as THREE.Object3D;
          parent.updateMatrixWorld(true);
          const qb = parent.getWorldQuaternion(new THREE.Quaternion()).invert();
          const q = new THREE.Quaternion().setFromAxisAngle(up.clone().applyQuaternion(qb).normalize(), -(frac[i - 1] - frac[i - 2]) * ang);
          b.quaternion.premultiply(q);
          this.hairUndo.push([b, q]);
        }
      }
    }
    if (this.peeking) {
      // 头歪着，后发照样往下垂：一节一节往回转
      body.updateMatrixWorld(true);
      for (const c of HAIR_UNLOOK[0]) {
        for (let i = 2; i <= 4; i++) {
          const b = bones[`${c}_${i}`];
          if (!b) continue;
          const parent = b.parent as THREE.Object3D;
          parent.updateMatrixWorld(true);
          const qb = parent.getWorldQuaternion(new THREE.Quaternion()).invert();
          const q = new THREE.Quaternion().setFromAxisAngle(new THREE.Vector3(0, 0, 1).applyQuaternion(qb).normalize(), -HAIR_FALL[i - 1] * this.roll);
          b.quaternion.premultiply(q);
          this.hairUndo.push([b, q]);
        }
      }
    }
    // 陪你看的时候微微抬头
    this.tip = lerp(this.tip, this.form === "watch" && this.curName === "idle" ? this.watchUp : 0, 1 - Math.exp(-dt * 4));
    if (bones.head && this.tip > 1e-3) {
      const q = new THREE.Quaternion().setFromAxisAngle(new THREE.Vector3(1, 0, 0), -this.tip);
      bones.head.quaternion.multiply(q);
      this.tipQ = q;
    }
    this.shadow.position.set(this.X, this.ground - this.drop * CH + 1, -200);
    this.shadow.scale.set(CH * 0.5, CH * 0.12, 1);
    // 坐在沿上、被拎着、探着头时脚下没有地面，不画影子
    this.shadow.material.opacity = this.form === "held" || this.peeking ? 0 : 1 - Math.min(1, this.drop / SIT_DROP);
    this.chat.tick(now);
    this.cast?.step(this.mixer!.time, this.curName, this.cur?.time ?? 0);
    this.faceFrame(now);
    if (this.flair && this.cast) {
      const duration = this.cur?.getClip().duration ?? 0;
      this.flair.step(this.curName, this.cur && duration > 0 ? this.cur.time / duration : 0, this.calm, this.cast.id);
    }
    this.idleTick(now);
  }

  // 翻包时把包换成能打开的那个，盖子慢慢翻起来；做别的动作时盖回去再换回平时的包。小本子只在记笔记时拿在手里
  private showProps(dt: number) {
    const { sunny_bagflap: flap, sunny_bagin: inner, sunny_note: note } = this.props;
    const on = (n: Pose) => (this.acts[n]?.isRunning() ? (this.acts[n] as THREE.AnimationAction).getEffectiveWeight() : 0);
    // 手臂就位后才摆出键盘，切走立即收起，避免过渡时穿过手腕。
    const typing = this.curName === "peek" && on("peek") >= .99;
    if (typing && !this.keyboard && this.body) this.keyboard = buildKeyboard(this.body);
    if (this.keyboard) {
      this.keyboard.mesh.visible = typing;
      if (typing && this.cur && this.cast) this.keyboard.step(this.cur.time, this.cast.id, this.calm ? 1 : this.sinceSwitch);
    }
    if (note) note.visible = on("work_palm") > 0.6;
    if (!flap || !inner) return;
    const want = this.cast?.hasBag && on("work_bag") > 0.7 ? 1 : 0;
    this.bagOpen = Math.max(0, Math.min(1, this.bagOpen + (want ? dt / 0.4 : -dt / 0.3)));
    const k = this.bagOpen * this.bagOpen * (3 - 2 * this.bagOpen);
    inner.visible = k > 0;
    // 形态键 Shut 是合着，Half 是掀到一半，两个都是 0 就是全开：盖子绕着后沿翻，不会半路缩短
    for (const m of [flap, inner]) {
      const d = m.morphTargetDictionary;
      const v = m.morphTargetInfluences;
      if (!d || !v) continue;
      v[d.Shut] = Math.max(0, 1 - 2 * k);
      v[d.Half] = 1 - Math.abs(1 - 2 * k);
    }
  }

  private talkOut = 0; // 探着头说话时又探出来多少（0 到 1）
  private get peeking() {
    return this.form === "edge-left" || this.form === "edge-right";
  }
  private tip = 0;
  private tipQ: THREE.Quaternion | null = null;

  // 钟摆：手指往右走，身体先留在左边；停下来往前荡一下再收住。换姿势时参数跟着换，角度接着走。
  private pendulum(dt: number) {
    const [w, z, k] = SWINGS[this.curName as HeldPose] ?? SWINGS.held_good;
    // 自己扭两下：蹬腿、撒娇的时候身体也在晃
    const wiggle = this.calm ? 0 : this.curName === "held_kick" ? 7 : this.curName === "held_plead" ? 4 : 0;
    const t = performance.now() / 1000;
    for (let left = dt; left > 0; left -= 1 / 120) {
      const h = Math.min(left, 1 / 120);
      const a = -w * w * this.swing - 2 * z * w * this.swingV + (this.calm ? 0 : (-k * this.pull) / this.CH) + wiggle * Math.sin(t * 13);
      this.swingV += a * h;
      this.swing += this.swingV * h;
      if (Math.abs(this.swing) > SWING_MAX) {
        this.swing = Math.sign(this.swing) * SWING_MAX;
        this.swingV = 0;
      }
    }
    this.pull *= Math.exp(-dt * 14);
    this.speed *= Math.exp(-dt * 6);
    this.roll = this.swing;
  }

  // 循环动作的表情：每转一圈抽一套新的，切换点前后晃几帧
  private loopName = "";
  private loopAt = 0;
  private loopSet = 0;
  private loopShift = 0;
  private loopFace(): Face | null {
    const sets = FACE_LOOPS[this.curName];
    const a = sets && this.acts[this.curName as Pose];
    if (!a || a.getEffectiveWeight() < 0.5) return null;
    const fr = a.time * 30;
    if (this.loopName !== this.curName || fr < this.loopAt) {
      const n = Math.floor(Math.random() * (sets.length - 1));
      this.loopSet = this.loopName === this.curName && n >= this.loopSet ? (n + 1) % sets.length : n;
      this.loopName = this.curName;
      this.loopShift = Math.random() * 6 - 3;
    }
    this.loopAt = fr;
    const tl = sets[this.loopSet];
    return (tl.find(([end]) => fr < end + (end === tl[tl.length - 1][0] ? 0 : this.loopShift)) ?? tl[tl.length - 1])[1];
  }

  // 表情：平时隔几秒眨一下眼（偶尔连眨两下），一次性动作按时间表换
  private faceFrame(now: number) {
    if (!this.faceMat) return;
    // 谁说了算：一次性动作自带的时间表 > 她自己台词的嘴型 > Agent 出字时的嘴型和持续表情（this.face）> 平常脸加眨眼
    let f = this.face;
    const say = this.chat.voice.mouth(now, f === "talk" || f === "open" || f === "blink" ? "neutral" : f);
    if (say) f = say;
    const tl = Object.entries(FACE_TIMELINE).find(([n]) => {
      const a = this.acts[n as Pose];
      return a && a.isRunning() && a.getEffectiveWeight() > 0.5;
    });
    if (tl) {
      const fr = (this.acts[tl[0] as Pose] as THREE.AnimationAction).time * 30;
      f = (tl[1].find(([end]) => fr < end) ?? tl[1][tl[1].length - 1])[1];
      this.blinkStart = -1;
      this.blinkTwice = false;
      this.blinkAt = now + 2000 + Math.random() * 1500;
    } else {
      const lp = say ? null : this.loopFace();
      if (lp) f = lp;
    }
    if (!tl && (f === "neutral" || f === "work")) {
      if (this.blinkStart < 0 && now > this.blinkAt) this.blinkStart = now;
      if (this.blinkStart >= 0) {
        const t = (now - this.blinkStart) / 1000;
        const work = f === "work";
        f = work ? (t < BLINK.shut ? "blink" : f) : t < BLINK.down ? "half" : t < BLINK.shut ? "blink" : t < BLINK.end ? "half" : f;
        if (t >= (work ? BLINK.shut : BLINK.end)) {
          const first = !this.blinkTwice;
          this.blinkStart = -1;
          this.blinkTwice = false;
          if (work) this.blinkAt = now + 4000 + Math.random() * 3000;
          else if (first && Math.random() < 0.12) {
            this.blinkTwice = true;
            this.blinkAt = now + 150 + Math.random() * 70;
          } else this.blinkAt = now + 2400 + Math.random() * 3600;
        }
      }
    }
    this.eyes?.(this.curName, this.faceTex[f] ? f : "neutral", this.calm);
    const t = this.faceTex[f] ?? this.faceTex.neutral;
    if (t && this.faceMat.map !== t) this.faceMat.map = t;
  }
}
