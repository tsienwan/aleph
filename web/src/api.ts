import { useEffect, useState } from "react";
import { t, tError } from "./i18n";
import { itemData } from "./itemData";
import { comicTitle } from "./comicTitle";
import { forget, keep, last } from "./keep";
import { suspect, useNetRev } from "./net";

export type ServiceKey = "lumibox" | "hostower" | "hostower_chats" | "hermes" | "openclaw" | "codex" | "sunny" | "sunny_eye";
export type MediaKind = "video" | "comic" | "novel";

// 启动信息。没登录时只有前三项。
export interface Boot {
  needs_setup: boolean;
  authed: boolean;
  passkey: boolean;
  version?: string;
  demo?: boolean;
  remux?: boolean; // 服务器上有 ffmpeg，浏览器放不了的视频可以转换
  hosts?: boolean; // 要不要显示主机，见 hosts.ts
  no_hosts?: boolean; // 部署时禁用了主机
  services?: Record<ServiceKey, boolean>;
}

// RemuxJob 是把一集视频转成 mp4 的进度。
export interface RemuxJob {
  id: string;
  state: "waiting" | "running" | "done" | "failed";
  progress: number;
  mode?: "copy" | "encode";
  start?: number; // 输出文件的零点在原片中的位置（秒）
  duration?: number; // 片源总时长（秒），未知时为 0
  ready?: number; // 服务端已写完的连续分片秒数，相对于 start
  error_code?: string;
  error?: string;
}

// authChanged 是“登录状态变了”的事件名：会话过期或退出时发出，App 收到后回到登录页。
export const authChanged = "aleph:auth-changed";

// 媒体库里的一项。cover 为空（或图片加载失败）时界面按标题生成占位封面。
export interface Item {
  custom_title?: boolean;
  book_title?: string;
  book_volumes?: string[];
  book_author?: string;
  shelfCount?: number; // 书卡归并后才有，不参与接口请求和文件操作
  finished?: boolean;
  id: string;
  dir: string; // 在哪个库目录里
  kind: MediaKind;
  title: string;
  subtitle: string;
  cover: string;
  backdrop?: string; // 视频横卡和首页横幅使用的剧照，独立于竖版封面
  progress: number;
  added?: number; // Lumibox 给的修改时间，只用来排序
  folder?: boolean; // 在网盘中是文件夹
  multiple?: boolean; // 已确认有多集或多部视频
  favorite?: boolean;
  next?: boolean; // 上一集看完了，subtitle 是接着要看的那一集
}

// Tweak 是一部剧的播放微调，单位都是秒：片头多长、片尾从结束前多久开始、字幕晚多久出来（早就是负的）。
export interface Tweak {
  intro: number;
  outro: number;
  sub: number;
}

// InboxItem 是铃铛里的一条。title、detail 是来源给的原文（请求的意图、会话标题、文件名、失败原因），按纯文本显示；
// 这是什么事由界面按 kind 写。
export interface InboxItem {
  id: string;
  // Hostower 上待批准 | Agent 等你确认 | 下载失败 | 主机告警 | 传备份失败 | 追的有更新 | 下载完成 | 登录提醒
  kind: "approval" | "agent" | "download" | "host" | "backup" | "update" | "download_done" | "login" | "resource_request";
  title: string;
  detail?: string;
  level?: string;
  at?: number;
  link?: string; // 站内路径；external 时是 Hostower 网页上这个请求的地址
  external?: boolean;
  count?: number; // 更新了几集；登录提醒里是输错了几次
  what?: "offline" | "disk" | "mem" | "traffic" | "failed"; // 主机出了什么事；登录提醒里 failed 是有人连着输错
  value?: number; // 主机告警：用到百分之几
}

export interface HomeData {
  continue: Item[]; // 按最近看的排
  added: Item[]; // 按修改时间从新到旧
  favorites?: Item[]; // 按收藏的先后，新的在前
}

// 一项的详情：标题、各集（各话、各章）、上次看到哪里、封面和简介。
export interface ItemData {
  protected?: boolean;
  custom_title?: boolean;
  book_title?: string;
  book_volumes?: string[];
  title_revision?: string;
  kind: MediaKind;
  dir: string;
  name: string;
  title: string;
  parts: Part[];
  progress: { part: string; pos: number; total: number } | null;
  finished: boolean; // 整部看完了
  tweak: Tweak;
  cover: string;
  description: string;
  description_source: MetaSource | "";
  info: {
    source: MetaSource;
    title: string;
    original: string; // 原名，和标题一样时是空的
    author: string; // 漫画、小说的作者
    year: string;
    genres: string[];
    rating: number; // 满分 10，0 表示没有
    tagline: string;
    minutes: number; // 片长，0 表示不知道
    countries: string[]; // 两个字母的国家代码
    overview_lang: string; // 简介是哪种语言，空的是不知道
    people: Person[];
    episodes: Record<string, { title: string; date: string; minutes: number }>; // 键是 parts 里的 id
    fill?: boolean; // 还有缺的：画出来以后让后台去补，下次打开就有
  } | null;
  favorite: boolean;
  file_title: string;
  added: number;
  size: number;
  is_dir: boolean;
  alts?: string[]; // 同名、格式不同的文件（媒体库里合成了一项）
}

export interface Part {
  id: string;
  title: string;
  same?: boolean; // 和前面那一项是同一集（同一卷），只是版本或格式不同
}

export interface InboxData {
  inbox: InboxItem[];
  unreachable?: ("hostower" | "lumibox")[]; // 这次没取到的来源
}

// 离线下载任务。
export interface Task {
  id: number;
  ref: string;
  can_pause?: boolean;
  state: "waiting" | "running" | "paused" | "succeeded" | "failed" | "canceled";
  title: string;
  done_items: number; // 存好了几个文件
  total_items: number;
  done_bytes: number;
  total_bytes: number;
  speed: number;
  error: string;
  kept?: number; // 没存成的，还占着 Lumibox 那边多少字节
  agent?: boolean; // 是 Agent 加的
  saved?: {
    kind: string;
    dst: string;
    folder: string; // 在 dst 里的哪个文件夹，原样存的是空的
    work?: { kind: MediaKind; dir: string; name: string }; // 下完了、在媒体库里打得开时，是哪一部
  };
}

export interface DownloadsData {
  state: "ok" | "disconnected";
  tasks: Task[];
}

export interface MediaData {
  state: "ok" | "disconnected" | "no_library";
  continue: Item[];
  items: Item[];
  failed: string[]; // 这一次没读到的库目录
}

export type Libraries = Record<MediaKind, string[]>;

// 连接设置。令牌本身不会从后端返回。
export interface SettingsData {
  lumibox: {
    connected: boolean;
    folder_scope?: string;
    url: string;
    user: string;
    scopes: string[];
    read_only: boolean;
    libraries: Libraries;
  };
}

export interface DirsData {
  path: string;
  dirs: string[];
}

type VerificationPrompt = (passkey: boolean, signal?: AbortSignal | null) => Promise<boolean>;
let askVerification: VerificationPrompt | null = null;

export function setVerificationPrompt(fn: VerificationPrompt | null) {
  askVerification = fn;
}

const wait = (ms: number) => new Promise((resolve) => window.setTimeout(resolve, ms));

// 只读请求断网时重试一次。需要验证的操作在确认成功后只重发一次。
// 每次发出请求时单独计时，等用户操作 Passkey 或验证器的时间不占用网络超时。
async function call(path: string, init: RequestInit, retried = false, timeoutMs?: number): Promise<Response> {
  const go = () => {
    let signal = init.signal;
    if (timeoutMs) {
      const timeout = AbortSignal.timeout(timeoutMs);
      signal = signal ? AbortSignal.any([signal, timeout]) : timeout;
    }
    return fetch(`/api/v1${path}`, { credentials: "same-origin", ...init, signal });
  };
  let res: Response;
  try {
    res = await go().catch(async (e: Error) => {
      if (e.name === "AbortError" || init.method !== "GET") throw e;
      await wait(700);
      return go();
    });
  } catch (e) {
    if ((e as Error).name === "AbortError") throw e;
    suspect();
    throw Object.assign(new Error(t("连不上 Aleph，看看网络。")), { code: "network" });
  }
  if (res.ok) return res;
  if (res.status === 401) {
    forget();
    window.dispatchEvent(new Event(authChanged));
  }
  if (res.status >= 502 && res.status <= 504) suspect(); // 前面的反代还在，Aleph 没在跑（比如正在更新）
  const data = (await res.json().catch(() => null)) as { error?: { code?: string; message?: string }; match?: unknown } | null;
  if (data?.error?.code === "need_verify" && !retried && askVerification) {
    init.signal?.throwIfAborted();
    const verified = await askVerification(res.headers.get("X-Aleph-Passkey") === "1", init.signal);
    init.signal?.throwIfAborted();
    if (verified) return call(path, init, true, timeoutMs);
  }
  const message = data?.error?.message ?? t("请求失败（{status}）", { status: res.status });
  // code 给需要按原因分别处理的地方用；match 是下载时文件夹刚刚变了，后端顺便给的新样子
  throw Object.assign(new Error(tError(data?.error?.code ?? "", message)), { code: data?.error?.code ?? "", match: data?.match });
}

async function request<T>(method: string, path: string, body?: unknown, signal?: AbortSignal, timeoutMs?: number): Promise<T> {
  const res = await call(path, {
    method,
    signal,
    headers: body === undefined ? undefined : { "Content-Type": "application/json" },
    body: body === undefined ? undefined : JSON.stringify(body),
  }, false, timeoutMs);
  if (res.status === 204) return undefined as T;
  if (method === "GET" && path.startsWith("/item?")) {
    const data = itemData(await res.json(), res.headers.get("X-Aleph-Offline") === "1");
    if (data.kind === "comic" && !data.custom_title && !data.info?.title) data.title = comicTitle(data.title);
    return data as T;
  }
  // 在媒体数据进入界面时统一整理。文件页、路径、进度键和手动确认的标题都保留原样。
  if (/^\/(?:media|home|jump|history|random)(?:\?|$)/.test(path)) {
    const data = await res.json();
    for (const list of [data.items, data.continue, data.added, data.favorites, data.works, data.item && [data.item]]) {
      if (!Array.isArray(list)) continue;
      for (const it of list as Item[]) {
        if (it.kind === "comic" && !it.custom_title && it.id && it.title && (it.id === it.title || it.id.startsWith(it.title + "."))) {
          it.title = comicTitle(it.title);
        }
      }
    }
    return data as T;
  }
  return res.json() as Promise<T>;
}

// 登录输入、点击和拖动只发送一次。等待身份验证期间，远程页面上的内容可能已经变化。
export async function sendCreatorLogin(body: unknown, signal: AbortSignal): Promise<{ state: string }> {
  const res = await call("/publisher/browser", {
    method: "POST", signal, cache: "no-store", redirect: "error",
    headers: { "Content-Type": "application/json" }, body: JSON.stringify(body),
  }, true);
  return res.json();
}

// 投稿附件分片直接发送原始字节，沿用通用请求的登录与错误处理。
export async function putPublicationChunk(path: string, data: Blob) {
  await call(path, { method: "PUT", body: data });
}

// fetchFile 用 POST 取一份文件（导出备份）。
export async function fetchFile(path: string, body: unknown): Promise<{ name: string; data: Blob }> {
  const res = await call(path, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) });
  const name = /filename="?([^";]+)"?/.exec(res.headers.get("Content-Disposition") ?? "")?.[1] ?? "";
  return { name, data: await res.blob() };
}

// sendForm 用表单传文件。
export async function sendForm<T>(path: string, form: FormData): Promise<T> {
  return (await call(path, { method: "POST", body: form })).json() as Promise<T>;
}

// get 读一次接口；需要自己控制刷新（比如定时刷新时不想先清空旧数据）时用它。
export function get<T>(path: string, signal?: AbortSignal): Promise<T> {
  return request<T>("GET", path, undefined, signal);
}

export interface HostowerSettings {
  hostower: { connected: boolean; url: string; metrics: boolean; chats: boolean };
}

export interface HostDisk {
  mount: string;
  used: number;
  size: number;
}

export interface Host {
  name: string; // 真名，认主机用它；给人看的见 hosts.ts 的 hostLabel
  alias?: string; // 在 Hostower 里起的别名
  up: boolean;
  known: boolean;
  cpu: number;
  mem: number;
  swap: number;
  load1: number;
  load5: number;
  load15: number;
  rx: number;
  tx: number;
  temp?: number;
  uptime: number;
  procs: number;
  ncpu: number;
  mem_total: number;
  traffic_used?: number;
  traffic_limit?: number;
  disks: HostDisk[];
  containers: number;
  os?: string;
}

export interface HostsData {
  hosts: Host[];
  at: number;
  url?: string;
  demo?: boolean;
  no_metrics?: boolean;
}

// ---------- 联网查封面和简介 ----------

// Person 是演职人员里的一位：演员有 role（角色名），主创有 job（职务代号）；photo 为空表示没有照片。
export interface Person {
  ref: string; // 在资料网站上的编号；角色和以前存的没有
  name: string;
  role: string;
  job: string;
  photo: string;
  about: string; // 角色的介绍
  works: Item[]; // 库里有他的别的作品
}

export type MetaSource = "tmdb" | "bangumi" | "openlibrary";

export interface MetaResult {
  source: MetaSource;
  id: string;
  title: string;
  original: string;
  author: string; // 漫画、小说的作者；影视是空的
  year: string;
  overview: string;
  poster: string;
}

// ---------- 和 Agent 聊天 ----------

export interface HermesSettings {
  hermes: { connected: boolean; url: string };
}

export interface ToolUse {
  id: string;
  tool: string;
  preview?: string;
  result?: string;
  done: boolean;
  error?: boolean;
  duration?: number;
}

// Attachment 是随消息发的一个图片或文件。
export interface Attachment {
  id: string;
  name: string;
  type: string;
  size: number;
}

// ModelPick 是发消息时选的模型和思考强度；都为空时用 Agent 自己的默认。
export interface ModelPick {
  provider?: string;
  model?: string;
  effort?: string;
}

export interface ModelOptions {
  providers: { id: string; name: string; models: string[]; current?: boolean; hidden?: boolean }[]; // hidden：选模型时不列
  efforts: string[];
}

// ---------- Hostower 的会话 ----------
// 会话只存在 Hostower，Aleph 每次现取（internal/server/hostchats.go），字段名和 Hostower 的一样。

export interface Peer {
  host: string; // 主机的真名，认主机、发请求用它；给人看的见 hochat.ts 的 hostName
  alias?: string; // 主机的别名；只有助手名单和会话列表里的带着
  kind: string; // claude、codex、agy、openclaw、hermes
  profile?: string; // Hermes 里的一个智能体
  name?: string;
  face?: string;
}

// Bot 是 Hermes 里的一个智能体，在 Hostower 里建的。
export interface Bot {
  profile: string;
  name: string;
  face?: string;
}

export interface HoAgent extends Peer {
  title: string;
  name: string; // 在 Hostower 登记的名字，可能没有
  duty: string;
  container: boolean;
  online: boolean;
  lead: boolean; // 主 Agent
  canWrite: boolean; // 能不能放开改文件
  own: boolean; // 和直接连在 Aleph 上的是同一个；智能体是它就在直接连着的那个 Hermes 里
  url?: string; // 智能体在 Hostower 里的设定页：删在那里，旧一点的 Hostower 改也在那里
  lead_url?: string; // 到 Hostower 里把这个智能体设为主 Agent；已经是的没有
}

export interface HoModel {
  id: string;
  name: string;
  efforts: string[] | null; // null 是不知道，空的是调不了
}

export interface HoModels {
  caps: {
    model: string;
    providers: { id: string; name: string; expired: boolean; auth: string; models: HoModel[] }[];
    follow: string[]; // 不指定模型时能选的思考强度
  } | null; // null：Hostower 还没读过这个助手有哪些模型
  efforts: string[];
}

export interface HoBrief {
  id: string;
  title: string;
  lead: boolean;
  peers: Peer[];
  at: string;
  open: string[]; // 还没答完的请求
  waiting: boolean; // 里面有在等批准的
  bad: boolean; // 最后一条没成功
  last: string; // 最后一句
  url?: string;
}

// HoHit 是在 Hostower 的会话里找到的一处：turn 是第几条，-1 是只有标题里有；who 是哪个助手说的，空的是自己说的。
export interface HoHit extends HoBrief {
  turn: number;
  who: string;
  text: string;
  n: number;
}

// HoFile 是一个助手在某个会话的第几条里交出来的文件。
export interface HoFile extends Peer {
  chat: string;
  title: string;
  turn: number;
  at: string;
  path: string;
}

// ApproveWait 是在等批准的那个请求；tier_url 是 Hostower 里设档位的地方。
export interface ApproveWait {
  wait?: { id: string; level: string; expiresAt?: string; approve_url?: string };
  tier_url?: string;
}

// BotJob 是智能体建得怎么样了：pending 等批准，running 正在建，ready 建好了，denied 没有批准，failed 没建成。建好了、Hostower 又让改的带着 edit。
export interface BotJob extends ApproveWait {
  host: string;
  kind: string;
  profile: string;
  name: string;
  face: string;
  state: "pending" | "running" | "ready" | "denied" | "failed";
  error?: string;
  edit?: BotEdit;
}

export interface ModelRef {
  provider: string;
  model: string;
}

// BotTune 是单独给智能体选的默认模型和思考强度，空的是跟着 Hermes。
export interface BotTune extends ModelRef {
  effort: string;
}

// BotFallback 是默认模型用不了时换哪几个：follow 跟着 Hermes，own 按 list 的顺序，off 不用备用。
export interface BotFallback {
  mode: "follow" | "own" | "off";
  list: ModelRef[];
}

// BotEdit 是智能体现在的内容，拿来修改；hermes 是它所在的那个 Hermes 自己用的，没读到是 null。
// odd、fallbackOdd 是另外有几个名字特殊的备用模型，只能用命令改：显示有几个，不交回去，Hostower 原样留着。
// job 是最近一次没做完、没批准或者没做成的修改，做成了就没有；不是从 Aleph 改的只有 state。
export interface BotEdit extends BotTune {
  duty: string;
  persona: string;
  fallback: BotFallback & { odd?: number };
  hermes: (ModelRef & { fallback: ModelRef[]; fallbackOdd?: number }) | null;
  maxFallback: number;
  job?: ApproveWait & { state: "pending" | "running" | "denied" | "failed"; error?: string };
}

// BotChange 是要改的几项，没带的不动。
export interface BotChange {
  name?: string;
  duty?: string;
  persona?: string;
  face?: string;
  tune?: BotTune;
  fallback?: BotFallback;
}

export interface HoReply extends Peer {
  request: string;
  state: string;
  text: string;
  elapsed?: number; // 用了多少毫秒，还在答的是到读的那一刻为止；不知道就没有
  since?: number; // 还在答的，按这台设备的钟是从什么时候开始的；收到时算出来的
  files: string[];
  asked?: string[]; // 答的时候找过哪些队友（智能体的编号）
  switch?: HoSwitch; // 不是选定的模型答的，换了备用模型
}

// HoSwitch：from 是选定的模型，model 是最后答的那个备用模型；why 是 from 为什么没用上：limit、busy、login、missing、net，不知道就没有。
export interface HoSwitch {
  from: string;
  model: string;
  why?: string;
}

export interface HoTurn {
  at: string;
  text: string;
  write: boolean;
  provider: string;
  model: string;
  effort: string;
  summary: boolean; // 让一个助手汇总上一条的几份回复
  auto?: boolean; // 定时工作到点自动发的
  proactive?: boolean; // 智能体主动发来的，没有用户提问
  replies: HoReply[];
}

export interface HoChat {
  id: string;
  message_ids?: Record<string, string>; // 单聊的回复请求编号对应本机确认发出的消息编号
  title: string;
  lead: boolean;
  peers: Peer[];
  at: string;
  turns: HoTurn[];
  waiting: { id: string; level: string; expiresAt?: string; approve_url?: string }[];
  mine: boolean; // 没答完的那条是从 Aleph 发的，可以停
  url?: string;
  queue?: Queued[]; // Aleph 替它排着的几条
  held?: string; // 排着的为什么停着：Held 里的，或者一个错误代码
  held_text?: string;
}

// Made 是 Agent 在回答里交给你的一个文件；file 有值时已经取来了。
export interface Made {
  path: string;
  name: string;
  file?: Attachment;
  url?: string; // 取内容的地址；没有时按 file.id 从 Aleph 的附件里取
  state?: string; // loading 正在取；没取来的原因：gone 不在了、big 太大、failed 没取成；空的是还没取
}

export interface SkillRef { id: string; revision?: string }

export interface ChatMessage {
  run?: string;
  proactive?: boolean;
  id?: string; // 自己发的这一条的编号，发的时候起的
  role: "user" | "assistant";
  text: string;
  think?: string;
  tools?: ToolUse[];
  files?: Attachment[];
  made?: Made[];
  error?: string;
  state?: string;
  skill?: SkillRef;
  draft?: import("./draftPlatforms").Platform; // 这一条要 Agent 写成哪个平台的发布草稿
  took?: number; // 这条回答用了多少毫秒，等你的时间不算；以前的没有
  thought?: number; // 其中想了多少毫秒
  at: number;
}

// Queued 是排着队的一条：它还在回答时发的，答完接着发。told 是已经用“现在就说”告诉它了。
export interface Queued {
  id: string;
  text: string;
  files?: Attachment[];
  draft?: ChatMessage["draft"];
  skill?: SkillRef;
  told?: boolean;
  write?: boolean; // 经 Hostower 的：发的时候放开了改文件
}

// Held 是队伍为什么停着：上一条没做成、Aleph 重启过、那个 Agent 没连着、同时在回答的太多（有空位会自己接着发）。
export type Held = "failed" | "restart" | "off" | "busy";

// AgentKind 是能聊天的 Agent。
export type AgentKind = "hermes" | "openclaw" | "codex";

export interface OpenClawSettings {
  openclaw: { connected: boolean; url: string };
}

// CodexNode 是 Aleph 节点报的样子：Codex 的版本、沙箱、工作目录的名字、默认模型。
export interface CodexNode {
  version: string;
  sandbox: string;
  workdir: string;
  model?: string;
}

export interface CodexSettings {
  codex: { connected: boolean; url: string; node?: CodexNode; error?: string };
}

export interface ChatSummary {
  id: string;
  agent?: AgentKind;
  bot?: Bot; // 和 Hermes 里的哪个智能体聊的；没有就是 Hermes 自己
  title: string;
  title_by?: "auto" | "user"; // 标题是谁起的：没有是第一条消息，auto 是 Agent 起的，user 是你改的
  updated: number;
  running: boolean;
  last?: string; // 最后一句
  bad?: boolean; // 最后一条没成功
}

// ChatFile 是 Agent 在自己的某个会话里交出来的文件。
export interface ChatFile {
  chat: string;
  title: string;
  at: number;
  made: Made;
}

// ChatHit 是在聊过的内容里搜到的一个会话：snippet 是最近命中的那一段，n 是一共命中几条（只有标题对上时是 0）。
export interface ChatHit extends ChatSummary {
  snippet?: string;
  role?: "user" | "assistant";
  at?: number;
  n: number;
}

// Footprints 是足迹：每天看了多少秒，看过哪些。
export interface Footprints {
  days: Record<string, Partial<Record<MediaKind, number>>>;
  works: (Item & { first: number; last: number; secs: number; done?: number })[];
  total: number;
  done: number;
  paused: boolean;
}

export interface Chat {
  id: string;
  agent?: AgentKind;
  hermes_target?: string; // 同步删除时带回，核对实例、智能体和原会话
  bot?: Bot;
  title: string;
  title_by?: "auto" | "user";
  created: number;
  updated: number;
  model?: ModelPick;
  messages: ChatMessage[];
  queue?: Queued[];
  held?: Held; // 读回来时放在外面，页面收进来一起用
}

// ChatView 是读一个会话的回应：run 是正在回答的那一轮；rev 越大越新，先问的后回来时靠它认。
export interface ChatView {
  chat: Chat;
  run: string;
  held?: Held;
  rev: number;
}

// RunView 是一轮正在进行的回答，事件流每次推来整个的样子。
export interface RunView {
  id: string;
  chat: string;
  state: "running" | "completed" | "failed" | "cancelled";
  text: string;
  think?: string;
  tools: ToolUse[];
  approval?: { id?: string; command?: string; description?: string; detail?: string; session?: boolean; hidden?: number }; // session：能选“这次对话都允许”；hidden：太长、没给出来的有多少字，有的话只能拒绝
  question?: { id: string; text: string; choices: string[]; multi?: boolean };
  error?: string;
  stopping?: boolean;
  elapsed?: number; // 到推这一条时用了多少毫秒，等你的时间不算
  thought?: number; // 其中想了多少毫秒，结束时才有
  since: number; // 按这台设备的钟，是从什么时候开始算的；收到时算出来的
}

// send 发一个写请求；失败时抛出的错误带着后端给的说明。
export function send<T>(method: "PUT" | "POST" | "DELETE", path: string, body?: unknown, signal?: AbortSignal, timeoutMs?: number): Promise<T> {
  // 改了设置可能就换了一个 Hostower、Hermes，退出登录也一样：上次读到的不能再先画出来
  const pending = request<T>(method, path, body, signal, timeoutMs);
  return /^\/(settings|auth)\//.test(path) ? pending.finally(forget) : pending;
}

// useGet 读取一个接口；路径变化时取消上一次请求，避免旧结果盖掉新结果。
// rev 变化时重新读取：新结果到之前、或者这一次没读到时，先留着同一个路径的旧内容，页面不会闪空。断网以后又连上也会重新读。
// held 是一进来先用别处最后读到的那一份，同时照常重新读。path 是 null 时什么都不读（还不知道要不要读）。
// read 是这次进来以后读到了没有：先画的可能是上次的，保存、删除这类会留下结果的事要等它。
export function useGet<T>(path: string | null, rev: number | string = 0, held = false): { data: T | null; error: string | null; errorCode?: string; read: boolean } {
  const key = `${path}#${rev}#${useNetRev()}`;
  const before = held && path !== null ? last<T>(path) : null;
  const [state, setState] = useState<{ path: string | null; key: string; data: T | null; error: string | null; errorCode?: string; read: boolean }>(() => ({ path, key, data: before, error: null, read: false }));
  useEffect(() => {
    if (path === null) return setState((old) => (old.path === null ? old : { path, key, data: null, error: null, read: false })); // 断开以后再连，上一个的不能当成这一个的
    const ctl = new AbortController();
    request<T>("GET", path, undefined, ctl.signal).then(
      (data) => {
        if (ctl.signal.aborted) return;
        if (held) keep(path, data);
        setState({ path, key, data, error: null, read: true });
      },
      (e: Error & { code?: string }) => {
        if (!ctl.signal.aborted && e.name !== "AbortError") setState((old) => ({ path, key, data: old.path === path && !path.startsWith("/files") ? old.data : held ? last<T>(path) : null, error: e.message, errorCode: e.code, read: old.path === path && old.read }));
      },
    );
    return () => ctl.abort();
  }, [path, key, held]);
  // 文件页的重读可能来自其他窗口刚执行的锁定，不能先画出上一份私密目录。
  const same = state.path === path && (!path?.startsWith("/files") || state.key === key);
  return { data: same ? state.data : before, error: state.key === key ? state.error : null, errorCode: state.key === key ? state.errorCode : undefined, read: same && state.read };
}

// useBoot 读启动信息。App 打开时就读过一次，各页一进来就能用，不用先画一套、知道连没连以后再换一套。
export const useBoot = (rev = 0) => {
  const { data, error } = useGet<Boot>("/boot", rev, true);
  return { boot: data, error };
};

// noBox 是已经知道还没有连 Lumibox（演示数据不用连）。还不知道时不算。
export const noBox = (boot: Boot | null) => !!boot && !boot.demo && !boot.services?.lumibox;
