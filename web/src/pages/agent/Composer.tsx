import { bookPrompt } from "./BookProposal";
import { ArrowUp, AtSign, Brain, ChevronRight, Clapperboard, Crown, FilePenLine, FileText, Gauge, HardDrive, ListChecks, LoaderCircle, Paperclip, Sparkles, Square, TriangleAlert, X } from "lucide-react";
import { useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import type { ReactNode } from "react";
import { createPortal } from "react-dom";
import { Link, useLocation } from "react-router-dom";
import type { AgentKind, Attachment, ModelOptions, ModelPick } from "../../api";
import { PLATFORMS, platformName } from "../../draft";
import type { Platform } from "../../draft";
import { haptic } from "../../haptics";
import { trackUpload } from "../../shellUpdate";
import { takeHandoff } from "../../companion/talk";
import { FilePick } from "../../components/FilePick";
import { toast } from "../../components/Sheet";
import { k, t, tError } from "../../i18n";
import { MAX_TEXT, length } from "./hochat";
import type { Member } from "./hochat";
import { atChatEnd, showLastLine, watchKeyboard } from "./keyboard";
import { Group, Menu, Option } from "./Menu";
import { EFFORTS, MAX_FILE, MAX_FILES, fileURL, isImage, size } from "./Messages";
import { PersonFace } from "./PersonFace";
import { skillCommand } from "../../skillCredentials";
import { SkillCreator } from "./SkillCreator";
import type { Person } from "./people";

// 正在传或者传好了的附件。
interface Upload {
  key: string;
  name: string;
  size: number;
  progress: number;
  file?: Attachment;
  error?: string;
}

function uploadOne(file: File, onProgress: (f: number) => void): Promise<Attachment> {
  return new Promise((resolve, reject) => {
    const xhr = new XMLHttpRequest();
    xhr.open("PUT", `/api/v1/chats/files?name=${encodeURIComponent(file.name || "image.png")}`);
    xhr.setRequestHeader("Content-Type", file.type || "application/octet-stream");
    xhr.upload.onprogress = (e) => e.lengthComputable && onProgress(e.loaded / e.total);
    xhr.onload = () => {
      let body: { file?: Attachment; error?: { code?: string; message?: string } } = {};
      try {
        body = JSON.parse(xhr.responseText);
      } catch {
        // 不是 JSON 就用下面的通用说明
      }
      if (xhr.status >= 200 && xhr.status < 300 && body.file) return resolve(body.file);
      reject(new Error(tError(body.error?.code ?? "", body.error?.message ?? t("请求失败（{status}）", { status: xhr.status }))));
    };
    xhr.onerror = () => reject(new Error(t("上传中断了，检查一下网络。")));
    trackUpload(xhr);
    xhr.send(file);
  });
}

function shortModel(m: string): string {
  return m.includes("/") ? m.slice(m.lastIndexOf("/") + 1) : m;
}

// 空对话里的几条建议：点了只是放进输入框，可以改完再发。
const STARTERS = [
  { icon: Gauge, label: k("看看服务器状态"), text: k("看看我的服务器现在怎么样：CPU、内存、磁盘和流量。") },
  { icon: Clapperboard, label: k("找一部片子"), text: k("帮我找一下这部片子的下载资源："), own: true },
  { icon: HardDrive, label: k("看看磁盘空间"), text: k("看看哪些目录最占磁盘空间，给我清理的建议，先别删。") },
  { icon: ListChecks, label: k("整理成要点"), text: k("把下面这段文字整理成几条要点：") },
];

// Welcome 是新话题的开场：是谁、它负责什么。手机上顶上已经有大头像和名字，就不再放一遍（样式里管）。
// 几条建议只给直接连着的和主机上的助手：智能体各有各的事，那几条不一定归它管。
// lone 是 Hostower 里还没指定主 Agent：刚建好第一个智能体的，在这里就能去设。
export function Welcome({ p, lone, onPick }: { p: Person; lone: boolean; onPick: (text: string) => void }) {
  const far = !p.agent;
  const bot = !!p.bot || !!p.peers[0]?.profile;
  const group = p.peers.length > 1;
  return (
    <div className="hello">
      <PersonFace p={p} size={92} mood={p.online ? "idle" : "sleep"} follow />
      <h3>{p.name}</h3>
      <p className="hello-sub">{group ? t("你说一句大家都回答；输入 @ 选一个，就只有它回答。") : p.duty || t("想聊点什么，还是有件事要交给 {agent}？", { agent: p.name })}</p>
      {!bot && !group && (
        <div className="starters">
          {STARTERS.filter((s) => !far || !s.own).map((s) => (
            <button key={s.label} type="button" className="starter" onClick={() => onPick(t(s.text))}>
              <s.icon size={16} strokeWidth={1.8} aria-hidden />
              <span>{t(s.label)}</span>
            </button>
          ))}
        </div>
      )}
      {lone && !group && p.cards[0]?.lead_url && (
        <div className="starters">
          <a className="starter" href={p.cards[0].lead_url} target="_blank" rel="noopener noreferrer" title={t("有事先找它：它自己做，或者分给合适的助手再汇总。")}>
            <Crown size={16} strokeWidth={1.8} aria-hidden />
            <span>{t("设为主 Agent")}</span>
          </a>
        </div>
      )}
      <p className="hello-note">{far ? t("会话存在 Hostower，两边都能接着聊；要批准的事到 Hostower 里批准。") : t("可以发图片和文件；Agent 要做危险的事时会先停下来问你。")}</p>
    </div>
  );
}

// ---------- 写了一半的话 ----------

// 按话题记在这台设备上，切走再回来还在；只留最近写的，退出登录时一起清掉（offline.ts）。
const DRAFTS = "aleph.chat.draft";
const KEEP = 40;
function drafts(): Record<string, string> {
  try {
    return (JSON.parse(localStorage.getItem(DRAFTS) ?? "{}") as Record<string, string>) ?? {};
  } catch {
    return {};
  }
}
function keepDraft(id: string, text: string) {
  const all = drafts();
  if ((all[id] ?? "") === text) return;
  delete all[id];
  if (text.trim()) all[id] = text;
  localStorage.setItem(DRAFTS, JSON.stringify(Object.fromEntries(Object.entries(all).slice(-KEEP))));
}

// 没发出去的那条怎么放回现在开着的输入框：等的时候可能离开过这一页，再回来已经是另一个框了
let takeBack: ((id: string, text: string, files: Upload[]) => boolean) | null = null;

// 放回输入框，里面已经写着的接在后面；没开着那个话题就存成它的草稿（附件要重新加）
function giveBack(id: string, text: string, files: Upload[]) {
  if (!takeBack?.(id, text, files)) keepDraft(id, [text, drafts()[id] ?? ""].filter((x) => x.trim()).join("\n\n"));
}

// putBack 把撤回的那条放回输入框。
export const putBack = (id: string, text: string, files: Attachment[] = []) => giveBack(id, text, files.map((f) => ({ key: `${f.id}-${Date.now()}`, name: f.name, size: f.size, progress: 1, file: f })));

export function Composer({
  id,
  born,
  hint,
  running,
  stopping,
  wait,
  agent,
  members,
  remote,
  pick,
  options,
  onPick,
  onSend,
  onStop,
  seed,
  draft,
  onDraft,
  stage,
}: {
  id: string; // 写了一半的话记在谁名下：话题的编号，新话题是“new:和谁”
  born: string; // 刚从这里发出去的新话题：id 换成它时，框里正写着的留着
  hint: string; // 框里的提示
  running: boolean;
  stopping: boolean;
  wait: boolean; // 这个话题还没读到，不知道它用的是哪个模型：先不画那几个菜单，也先不能发，免得按别的模型发出去
  agent: AgentKind;
  members?: Member[]; // 群聊里能点名的人
  remote?: ReactNode; // 经 Hostower 聊时换成这几个菜单；那边不收附件，也没有草稿
  pick: ModelPick;
  options: ModelOptions | null;
  onPick: (p: ModelPick) => void;
  onSend: (text: string, files: Attachment[]) => Promise<string>; // 空的是发出去了，不然是该放回哪个话题的输入框
  onStop?: () => void; // 没有就是这一条不能在这里停
  seed?: { text: string; n: number } | null; // 点了空对话里的建议：把这句话放进输入框
  draft: Platform | ""; // 要 Agent 写成哪个平台的发布草稿
  onDraft: (p: Platform | "") => void;
  stage?: ReactNode; // 站在输入框上沿的小葵（关掉时没有）
}) {
  const [text, setText] = useState(() => drafts()[id] ?? "");
  const [uploads, setUploads] = useState<Upload[]>([]);
  const [drag, setDrag] = useState(false);
  const box = useRef<HTMLTextAreaElement>(null);
  useLayoutEffect(() => watchKeyboard(box.current), []);
  useLayoutEffect(() => {
    const el = box.current;
    if (!el) return;
    const follow = document.activeElement === el && window.innerWidth < 900 && atChatEnd();
    el.style.height = "auto";
    el.style.height = `${Math.min(el.scrollHeight, 200)}px`;
    if (document.activeElement === el) showLastLine(el);
    // 量内容时的临时高度也可能把页面滚动位置推上去，即使最终行数没变。
    if (follow && !atChatEnd()) window.scrollTo({ top: document.documentElement.scrollHeight });
  }, [text]);
  // 换了话题：写着的记在原来那个名下，换上这个的。输入框一直是同一个，手机键盘不会收起来
  const at = useRef(id);
  const latest = useRef(text);
  latest.current = text;
  useLayoutEffect(() => {
    const was = at.current;
    if (was === id) return;
    at.current = id;
    if (id === born) return keepDraft(was, "");
    keepDraft(was, latest.current);
    setText(drafts()[id] ?? "");
    setUploads([]);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [id]);
  // 搜索页或小葵带来的问题只在输入框真正挂载、助手确定后取，不能在可能被丢弃的渲染里提前消费。
  const { key: visit } = useLocation();
  useLayoutEffect(() => {
    if (id === "new:") return;
    const said = takeHandoff();
    if (said) setText((s) => [said, s].filter(Boolean).join("\n\n"));
  }, [id, visit]);
  useEffect(() => {
    const timer = window.setTimeout(() => keepDraft(at.current, text), 300);
    return () => window.clearTimeout(timer);
  }, [text, id]);
  useEffect(() => () => keepDraft(at.current, latest.current), []);
  useEffect(() => {
    takeBack = (id, was, files) => {
      if (at.current !== id) return false;
      setText((now) => [was, now].filter((x) => x.trim()).join("\n\n"));
      setUploads((now) => [...files, ...now]);
      return true;
    };
    return () => {
      takeBack = null;
    };
  }, []);
  const seen = useRef(seed?.n); // 重新打开时不再填一次以前点过的，会盖掉存着的草稿
  useEffect(() => {
    if (!seed || seen.current === seed.n) return;
    seen.current = seed.n;
    setText(seed.text);
    const el = box.current;
    if (el) {
      el.focus();
      requestAnimationFrame(() => el.setSelectionRange(seed.text.length, seed.text.length));
    }
  }, [seed]);

  const away = !!remote;
  const add = (list: FileList | File[]) => {
    if (away) return toast.error(t("经 Hostower 聊时不能带附件。"));
    const files = Array.from(list);
    const room = MAX_FILES - uploads.length;
    if (files.length > room) toast.error(t("一条消息最多带 10 个文件。"));
    for (const f of files.slice(0, Math.max(room, 0))) {
      const key = `${Date.now()}-${Math.random()}`;
      if (f.size > MAX_FILE) {
        setUploads((u) => [...u, { key, name: f.name, size: f.size, progress: 0, error: t("一个文件最大 20 MB。") }]);
        continue;
      }
      setUploads((u) => [...u, { key, name: f.name || t("图片"), size: f.size, progress: 0 }]);
      const set = (patch: Partial<Upload>) => setUploads((u) => u.map((x) => (x.key === key ? { ...x, ...patch } : x)));
      uploadOne(f, (p) => set({ progress: p })).then(
        (file) => set({ file, progress: 1 }),
        (e: Error) => set({ error: e.message }),
      );
    }
  };

  const loading = !away && uploads.some((u) => !u.file && !u.error);
  const ready = away ? [] : uploads.filter((u) => u.file).map((u) => u.file as Attachment);
  const chars = away ? length(text.trim()) : 0;
  const over = chars > MAX_TEXT;
  const canSend = (!!text.trim() || ready.length > 0) && !loading && !over && !wait;
  const [creating, setCreating] = useState(false);
  const request = !members && !draft && !uploads.length ? skillCommand(text) : null;
  useEffect(() => setCreating(false), [id]);

  // 发出去就清空，接着写下一句：它还在回答、上一条还没交到，都照样能发。没发出去再放回来，等的时候又写了的接在后面
  const submit = async () => {
    if (!canSend) return;
    if (request !== null) return setCreating(true);
    haptic("tap");
    setText("");
    setUploads([]);
    const back = await onSend(text.trim(), ready);
    if (back) giveBack(back, text, uploads);
  };

  // 点名：光标前面是“@几个字”时列出成员
  const [call, setCall] = useState<{ from: number; word: string } | null>(null);
  const [pickAt, setPickAt] = useState(0);
  const look = () => {
    const el = box.current;
    if (!members || !el) return;
    const m = /(?:^|[^A-Za-z0-9._-])@([^\s@]*)$/.exec(el.value.slice(0, el.selectionStart));
    const next = m ? { from: el.selectionStart - m[1].length - 1, word: m[1].toLowerCase() } : null;
    setCall((o) => (o?.from === next?.from && o?.word === next?.word ? o : next));
  };
  const names = useMemo(() => {
    if (!call || !members) return [];
    // 名字已经打全的排在最前面，回车选的就是这个人，不会变成名字更长的那一个；只剩这个人时不用再选
    const whole = (m: Member) => Number(m.label.toLowerCase() === call.word);
    const list = members.filter((m) => m.label.toLowerCase().includes(call.word)).sort((a, b) => whole(b) - whole(a));
    return list.length === 1 && whole(list[0]) ? [] : list;
  }, [call, members]);
  useEffect(() => setPickAt(0), [call?.word]);
  const caret = (i: number) =>
    requestAnimationFrame(() => {
      box.current?.focus();
      box.current?.setSelectionRange(i, i);
      look();
    });
  const put = (m: Member) => {
    const end = box.current!.selectionStart;
    const head = `${text.slice(0, call!.from)}@${m.label} `;
    setText(head + text.slice(end).replace(/^ /, ""));
    setCall(null);
    caret(head.length);
  };
  const atSign = () => {
    const el = box.current!;
    const i = el.selectionStart;
    const add = i > 0 && !/\s$/.test(text.slice(0, i)) ? " @" : "@";
    setText(text.slice(0, i) + add + text.slice(el.selectionEnd));
    caret(i + add.length);
  };
  const place = () => {
    const r = box.current!.closest(".composer")!.getBoundingClientRect();
    return { left: r.left, bottom: window.innerHeight - r.top + 8, maxWidth: r.width, maxHeight: Math.min(300, r.top - 20) };
  };

  const all = options?.providers ?? [];
  const providers = all.filter((p) => !p.hidden);
  const claw = agent === "openclaw";
  const cx = agent === "codex";
  const modelName = pick.model ? shortModel(pick.model) : claw ? t("默认助手") : t("默认模型");
  const efforts = options ? options.efforts : agent === "hermes" ? ["none", "low", "medium", "high", "xhigh", "max"] : []; // 另外两个不能调，没读到时别先画一个

  return (
    <form
      className={`composer ${drag ? "composer-drag" : ""}`}
      onSubmit={(e) => {
        e.preventDefault();
        submit();
      }}
      onDragOver={(e) => {
        if (e.dataTransfer.types.includes("Files")) {
          e.preventDefault();
          setDrag(true);
        }
      }}
      onDragLeave={() => setDrag(false)}
      onDrop={(e) => {
        if (!e.dataTransfer.files.length) return;
        e.preventDefault();
        setDrag(false);
        add(e.dataTransfer.files);
      }}
    >
      {stage}
      {creating && request !== null && createPortal(<SkillCreator request={request} onClose={() => setCreating(false)}
        onFill={prompt => { setCreating(false); setText(prompt); caret(prompt.length); }} />, document.body)}
      {!away && uploads.length > 0 && (
        <ul className="tray" aria-label={t("附件")}>
          {uploads.map((u) => (
            <li key={u.key} className={`tray-item ${u.error ? "tray-bad" : ""}`} title={u.error || u.name}>
              {u.file && isImage(u.file.type) ? (
                <img src={fileURL(u.file.id)} alt="" />
              ) : (
                <span className="tray-icon">{!u.file && !u.error ? <LoaderCircle size={18} className="spin" aria-hidden /> : u.error ? <TriangleAlert size={18} aria-hidden /> : <FileText size={18} aria-hidden />}</span>
              )}
              <span className="tray-text">
                <span className="ellipsis">{u.name}</span>
                <small className="ellipsis">{u.error ? u.error : u.file ? size(u.size) : t("正在上传 {p}%", { p: Math.round(u.progress * 100) })}</small>
              </span>
              <button type="button" className="tray-x" aria-label={t("去掉 {name}", { name: u.name })} onClick={() => setUploads((x) => x.filter((y) => y.key !== u.key))}>
                <X size={13} aria-hidden />
              </button>
            </li>
          ))}
        </ul>
      )}
      {names.length > 0 &&
        createPortal(
          <div className="at-pop" role="listbox" aria-label={t("点名")} style={place()}>
            {names.map((m, i) => (
              <button key={m.key} type="button" role="option" aria-selected={i === pickAt} className={i === pickAt ? "on" : ""} onPointerDown={(e) => e.preventDefault()} onPointerEnter={() => setPickAt(i)} onClick={() => put(m)}>
                {m.face}
                <span>{m.label}</span>
              </button>
            ))}
          </div>,
          document.body,
        )}
      <textarea
        ref={box}
        rows={1}
        value={text}
        placeholder={hint}
        aria-label={hint}
        enterKeyHint="send"
        onChange={(e) => {
          setText(e.target.value);
          look();
        }}
        onSelect={look}
        onBlur={() => setCall(null)}
        onPaste={(e) => {
          if (e.clipboardData.files.length) {
            e.preventDefault();
            add(e.clipboardData.files);
          }
        }}
        onKeyDown={(e) => {
          if (names.length && !e.nativeEvent.isComposing) {
            const step = e.key === "ArrowDown" ? 1 : e.key === "ArrowUp" ? names.length - 1 : 0;
            const yes = e.key === "Enter" || e.key === "Tab";
            if (step || yes || e.key === "Escape") e.preventDefault();
            if (step) return setPickAt((pickAt + step) % names.length);
            if (yes) return put(names[pickAt]);
            if (e.key === "Escape") return setCall(null);
          }
          // 电脑上 Enter 发送、Shift+Enter 换行；手机上回车就是换行，用按钮发送。
          if (e.key === "Enter" && !e.shiftKey && !e.nativeEvent.isComposing && window.matchMedia("(hover: hover)").matches) {
            e.preventDefault();
            submit();
          }
        }}
      />
      <div className="composer-bar">
        {!away && (
          <FilePick
            className="composer-tool"
            label={t("添加图片或文件")}
            onPick={(e) => {
              if (e.target.files) add(e.target.files);
              e.target.value = "";
            }}
          >
            <Paperclip size={18} aria-hidden />
          </FilePick>
        )}
        {members && (
          <button type="button" className="composer-tool" onClick={atSign} title={t("点名：@ 谁就只有谁回答")} aria-label={t("点名：@ 谁就只有谁回答")}>
            <AtSign size={18} aria-hidden />
          </button>
        )}
        {wait ? null : remote ?? (
          <>
            <Menu label={claw ? t("选择助手") : t("选择模型")} icon={<Sparkles size={14} aria-hidden />} value={modelName} className={pick.model ? "mpick-model" : "mpick-model mpick-def"}>
              {(close) => (
                <>
                  <Option
                    on={!pick.model}
                    title={claw ? t("默认助手") : t("默认模型")}
                    hint={claw ? t("用 OpenClaw 的默认助手") : cx ? t("用节点上设定的模型") : t("用 Hermes 里设好的模型")}
                    onPick={() => {
                      onPick({ ...pick, provider: "", model: "" });
                      close();
                    }}
                  />
                  {providers.map((p) => (
                    <Group key={p.id} label={p.name}>
                      {p.models.map((m) => (
                        <Option
                          key={m}
                          on={pick.provider === p.id && pick.model === m}
                          title={shortModel(m)}
                          hint={m !== shortModel(m) ? m : undefined}
                          onPick={() => {
                            onPick({ ...pick, provider: p.id, model: m });
                            close();
                          }}
                        />
                      ))}
                    </Group>
                  ))}
                  {options && providers.length === 0 && <p className="mpick-hint">{claw ? t("OpenClaw 只有默认助手。") : cx ? t("Codex 的模型在节点上设定（启动节点时的 -model）。") : t("Hermes 没有给出别的模型可选。")}</p>}
                  {providers.length < all.length && (
                    <Link role="menuitem" className="mpick-opt mpick-more" to="/settings/hermes">
                      <span className="mpick-opt-text">
                        <span className="mpick-name">{t("别的服务商")}</span>
                        <small>{t("还有 {n} 家没列出来，可以去设置里打开", { n: all.length - providers.length })}</small>
                      </span>
                      <ChevronRight size={17} aria-hidden />
                    </Link>
                  )}
                </>
              )}
            </Menu>
            {efforts.length > 0 && (
              <Menu label={t("思考强度")} icon={<Brain size={14} aria-hidden />} value={t(EFFORTS[pick.effort ?? ""] ?? EFFORTS[""])} className={pick.effort ? "mpick-effort" : "mpick-effort mpick-def"}>
                {(close) =>
                  ["", ...efforts].map((v) => (
                    <Option
                      key={v}
                      on={(pick.effort ?? "") === v}
                      title={t(EFFORTS[v] ?? v)}
                      hint={v === "" ? t("用模型自己的默认") : undefined}
                      onPick={() => {
                        onPick({ ...pick, effort: v });
                        close();
                      }}
                    />
                  ))
                }
              </Menu>
            )}
            <Menu label={t("写成发布草稿")} icon={<FilePenLine size={14} aria-hidden />} value={draft ? platformName(draft) : t("草稿")} className={draft ? "mpick-lit" : "mpick-quiet"}>
              {(close) => (
                <>
                  {!members && !uploads.length && <button type="button" role="menuitem" className="mpick-opt mpick-more" onClick={() => {
                    const next = text.startsWith(bookPrompt()) ? text : bookPrompt() + text;
                    onDraft("");
                    close();
                    setText(next);
                    caret(next.length);
                  }}>
                    <span className="mpick-opt-text"><span className="mpick-name">{t("搜索图书")}</span></span>
                    <ChevronRight size={17} aria-hidden/>
                  </button>}
                  <Link role="menuitem" className="mpick-opt mpick-more" to="/drafts/make">
                    <span className="mpick-opt-text"><span className="mpick-name">{t("分工制作")}</span></span>
                    <ChevronRight size={17} aria-hidden />
                  </Link>
                  <Option
                    on={!draft}
                    title={t("不写草稿")}
                    hint={t("普通对话")}
                    onPick={() => {
                      onDraft("");
                      close();
                    }}
                  />
                  {PLATFORMS.map((p) => (
                    <Option
                      key={p}
                      on={draft === p}
                      title={platformName(p)}
                      hint={t("先写成草稿卡片，你确认之后才发布")}
                      onPick={() => {
                        onDraft(p);
                        close();
                      }}
                    />
                  ))}
                </>
              )}
            </Menu>
          </>
        )}
        <span className="composer-gap" />
        {chars > MAX_TEXT * 0.9 && (
          <span className={over ? "composer-count composer-over" : "composer-count"} role={over ? "alert" : undefined} title={t("一条消息最多 {n} 字", { n: MAX_TEXT })}>
            {chars} / {MAX_TEXT}
          </span>
        )}
        {running && onStop && (
          <button type="button" className="composer-btn composer-stop" disabled={stopping} aria-label={t("停下")} title={t("停下")} onClick={onStop}>
            <Square size={13} fill="currentColor" aria-hidden />
          </button>
        )}
        <button type="submit" className="composer-btn" disabled={!canSend} aria-label={request !== null ? t("制作技能") : t("发送")} title={request !== null ? t("制作技能") : t("发送")}>
          {request !== null ? <Sparkles size={18} aria-hidden /> : <ArrowUp size={18} aria-hidden />}
        </button>
      </div>
    </form>
  );
}
