import { ArrowUp, Brain, Clapperboard, FilePenLine, FileText, Gauge, HardDrive, ListChecks, LoaderCircle, Paperclip, Sparkles, Square, TriangleAlert, X } from "lucide-react";
import { useEffect, useLayoutEffect, useRef, useState } from "react";
import type { ReactNode } from "react";
import type { AgentKind, Attachment, ModelOptions, ModelPick } from "../../api";
import { BotFace } from "../../components/BotFace";
import { BrandMark } from "../../components/BrandMark";
import { PLATFORMS, platformName } from "../../draft";
import type { Platform } from "../../draft";
import { haptic } from "../../haptics";
import { takeHandoff } from "../../companion/talk";
import { FilePick } from "../../components/FilePick";
import { toast } from "../../components/Sheet";
import { k, t, tError } from "../../i18n";
import { MAX_TEXT, length } from "./hochat";
import { Group, Menu, Option } from "./Menu";
import { EFFORTS, MAX_FILE, MAX_FILES, fileURL, isImage, size } from "./Messages";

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
    xhr.send(file);
  });
}

function shortModel(m: string): string {
  return m.includes("/") ? m.slice(m.lastIndexOf("/") + 1) : m;
}

// 按现在几点打招呼。
function greeting(): string {
  const h = new Date().getHours();
  if (h >= 5 && h < 11) return t("早上好");
  if (h >= 11 && h < 13) return t("中午好");
  if (h >= 13 && h < 18) return t("下午好");
  if (h >= 18 && h < 23) return t("晚上好");
  return t("夜深了");
}

// 空对话里的几条建议：点了只是放进输入框，可以改完再发。
const STARTERS = [
  { icon: Gauge, label: k("看看服务器状态"), text: k("看看我的服务器现在怎么样：CPU、内存、磁盘和流量。") },
  { icon: Clapperboard, label: k("找一部片子"), text: k("帮我找一下这部片子的下载资源："), own: true },
  { icon: HardDrive, label: k("看看磁盘空间"), text: k("看看哪些目录最占磁盘空间，给我清理的建议，先别删。") },
  { icon: ListChecks, label: k("整理成要点"), text: k("把下面这段文字整理成几条要点：") },
];

// Welcome 是空对话的开场：标志、问候、几条建议，像 Claude、ChatGPT 那样不用一个大图标占地方。
// remote 是经 Hostower 聊的助手：没有找片子的本事，也不能发文件。
// bot 是智能体：放它的头像、名字和它负责什么；那几条找片子、写草稿的建议不一定归它管，就不放了。
export function Welcome({ agent, bot, remote, onPick }: { agent: string; bot?: { face?: string; duty?: string }; remote: boolean; onPick: (text: string) => void }) {
  if (bot)
    return (
      <div className="thread-empty bot-hello">
        <BotFace face={bot.face} size={88} live follow />
        <h3>{agent}</h3>
        <p className="hello-sub">{bot.duty || t("想聊点什么，还是有件事要交给 {agent}？", { agent })}</p>
        <p className="hello-note">{remote ? t("会话存在 Hostower，两边都能接着聊；要批准的事到 Hostower 里批准。") : t("可以发图片和文件；Agent 要做危险的事时会先停下来问你。")}</p>
      </div>
    );
  return (
    <div className="thread-empty">
      <h3 className="hello">
        <BrandMark size={34} />
        <span>{greeting()}</span>
      </h3>
      <p className="hello-sub">{t("想聊点什么，还是有件事要交给 {agent}？", { agent })}</p>
      <div className="starters">
        {STARTERS.filter((s) => !remote || !s.own).map((s) => (
          <button key={s.label} type="button" className="starter" onClick={() => onPick(t(s.text))}>
            <s.icon size={16} strokeWidth={1.8} aria-hidden />
            <span>{t(s.label)}</span>
          </button>
        ))}
      </div>
      <p className="hello-note">{remote ? t("会话存在 Hostower，两边都能接着聊；要批准的事到 Hostower 里批准。") : t("可以发图片和文件；Agent 要做危险的事时会先停下来问你。")}</p>
    </div>
  );
}

export function Composer({
  running,
  stopping,
  agent,
  who,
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
  running: boolean;
  stopping: boolean;
  agent: AgentKind;
  who?: ReactNode; // 选 Agent 的菜单；只有新对话能换
  remote?: ReactNode; // 经 Hostower 聊时换成这几个菜单；那边不收附件，也没有草稿
  pick: ModelPick;
  options: ModelOptions | null;
  onPick: (p: ModelPick) => void;
  onSend: (text: string, files: Attachment[]) => Promise<boolean>;
  onStop?: () => void; // 没有就是这一条不能在这里停
  seed?: { text: string; n: number } | null; // 点了空对话里的建议：把这句话放进输入框
  draft: Platform | ""; // 要 Agent 写成哪个平台的发布草稿
  onDraft: (p: Platform | "") => void;
  stage?: ReactNode; // 站在输入框上沿的小葵（关掉时没有）
}) {
  const [text, setText] = useState(takeHandoff);
  const [busy, setBusy] = useState(false);
  const [uploads, setUploads] = useState<Upload[]>([]);
  const [drag, setDrag] = useState(false);
  const box = useRef<HTMLTextAreaElement>(null);
  useLayoutEffect(() => {
    const el = box.current;
    if (!el) return;
    el.style.height = "auto";
    el.style.height = `${Math.min(el.scrollHeight, 200)}px`;
  }, [text]);
  useEffect(() => {
    if (!seed) return;
    setText(seed.text);
    const el = box.current;
    if (el) {
      el.focus();
      requestAnimationFrame(() => el.setSelectionRange(seed.text.length, seed.text.length));
    }
  }, [seed]);

  const away = !!remote;
  const kept = away && uploads.length > 0;
  useEffect(() => {
    if (kept) toast.error(t("经 Hostower 聊时不能带附件。加好的文件先留着，换回来还在。"));
  }, [kept]);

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
  const canSend = (!!text.trim() || ready.length > 0) && !loading && !busy && !running && !over;

  const submit = async () => {
    if (!canSend) return;
    haptic("tap");
    setBusy(true);
    if (await onSend(text.trim(), ready)) {
      setText((now) => (now === text ? "" : now)); // 等着的时候又写了别的，就留着
      if (!away) setUploads([]);
    }
    setBusy(false);
  };

  const all = options?.providers ?? [];
  const providers = all.filter((p) => !p.hidden);
  const claw = agent === "openclaw";
  const cx = agent === "codex";
  const modelName = pick.model ? shortModel(pick.model) : claw ? t("默认助手") : t("默认模型");
  const efforts = options ? options.efforts : ["none", "low", "medium", "high", "xhigh", "max"];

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
      <textarea
        ref={box}
        rows={1}
        value={text}
        placeholder={t("给 Agent 发消息")}
        aria-label={t("给 Agent 发消息")}
        enterKeyHint="send"
        onChange={(e) => setText(e.target.value)}
        onPaste={(e) => {
          if (e.clipboardData.files.length) {
            e.preventDefault();
            add(e.clipboardData.files);
          }
        }}
        onKeyDown={(e) => {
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
        {who}
        {remote ?? (
          <>
            <Menu label={claw ? t("选择助手") : t("选择模型")} icon={<Sparkles size={14} aria-hidden />} value={modelName}>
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
                  {providers.length < all.length && <p className="mpick-hint">{t("别的服务商没有列出来，要用可以在“设置 → Hermes”里打开。")}</p>}
                </>
              )}
            </Menu>
            {efforts.length > 0 && (
              <Menu label={t("思考强度")} icon={<Brain size={14} aria-hidden />} value={t(EFFORTS[pick.effort ?? ""] ?? EFFORTS[""])}>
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
        {running && onStop ? (
          <button type="button" className="composer-btn composer-stop" disabled={stopping} aria-label={t("停下")} title={t("停下")} onClick={onStop}>
            <Square size={13} fill="currentColor" aria-hidden />
          </button>
        ) : (
          <button type="submit" className="composer-btn" disabled={!canSend} aria-label={t("发送")} title={t("发送")}>
            <ArrowUp size={18} aria-hidden />
          </button>
        )}
      </div>
    </form>
  );
}
