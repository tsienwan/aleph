import { Archive, ChevronRight, CloudUpload, Download, Ellipsis, FolderOpen, History, LoaderCircle, RotateCcw, Send, Trash2, Upload } from "lucide-react";
import { useRef, useState } from "react";
import type { FormEvent } from "react";
import { fetchFile, send, sendForm, useGet } from "../../api";
import { DropMenu } from "../../components/Drop";
import { DirPicker } from "../../components/DirPicker";
import { Sheet, ask, toast } from "../../components/Sheet";
import { humanSize } from "../../files";
import { haptic } from "../../haptics";
import { ago, t } from "../../i18n";
import { saveFile } from "../../save";
import { ErrorLine, FormActions, Label, Tile } from "./parts";

export interface BackupState {
  snapshots: { id: string; kind: "auto" | "undo"; at: number; size: number }[];
  cloud: { dir: string; hidden?: boolean; password: boolean; last?: number; error?: string };
  lumibox: boolean; // 连着 Lumibox，而且能写
}

type Snapshot = BackupState["snapshots"][number];

// 一份备份里有什么：恢复之前先给你看
interface Inside {
  id: string;
  contents: { at: number; app: string; chats: number; drafts: number; progress: number; favorites: number; bookmarks: number; works: number; memories: boolean; services: number };
}

const when = (sec: number) => new Date(sec * 1000).toLocaleString(document.documentElement.lang || undefined, { dateStyle: "medium", timeStyle: "short" });

// PasswordPair 是设备份密码的两个输入框：忘了就打不开，所以要输两遍。
function PasswordPair({ value, again, onValue, onAgain, hint }: { value: string; again: string; onValue: (v: string) => void; onAgain: (v: string) => void; hint?: string }) {
  return (
    <div className="set-fields">
      <label className="field">
        <span>{t("备份密码（至少 10 个字符）")}</span>
        <input type="password" required={!hint} minLength={10} autoComplete="new-password" placeholder={hint} value={value} onChange={(e) => onValue(e.target.value)} />
      </label>
      <label className="field">
        <span>{t("再输入一次密码")}</span>
        <input type="password" required={!hint || !!value} minLength={10} autoComplete="new-password" value={again} onChange={(e) => onAgain(e.target.value)} />
      </label>
    </div>
  );
}

// BackupPane 管备份：导出一份带走、从文件或自动留的快照恢复、每天传一份到 Lumibox。
export function BackupPane({ onSaved }: { onSaved: () => void }) {
  const loaded = useGet<BackupState>("/backup");
  const [saved, setSaved] = useState<BackupState | null>(null);
  const st = saved ?? loaded.data;
  const [open, setOpen] = useState<"export" | "cloud" | null>(null);
  const [snap, setSnap] = useState<(Snapshot & { anchor: HTMLElement }) | null>(null); // 开着哪一份的菜单
  const [from, setFrom] = useState<File | Snapshot | null>(null);
  const [busy, setBusy] = useState<"snap" | "cloud" | null>(null);
  const file = useRef<HTMLInputElement>(null);
  const put = (s: BackupState) => {
    setSaved(s);
    onSaved();
  };
  const run = async (what: "snap" | "cloud", p: () => Promise<BackupState>, note: string) => {
    setBusy(what);
    try {
      put(await p());
      haptic("done");
      toast.ok(note);
    } catch (e) {
      toast.error((e as Error).message);
    } finally {
      setBusy(null);
    }
  };

  if (!st) return <ErrorLine error={loaded.error} />;
  const cloud = st.cloud;
  const chev = <ChevronRight size={18} aria-hidden className="set-chev" />;
  return (
    <>
      <Label>{t("自己存一份")}</Label>
      <div className="set-group">
        <button type="button" className="set-row set-row-btn" onClick={() => setOpen("export")}>
          <Tile icon={Download} />
          <span className="row-text">
            <strong>{t("导出备份")}</strong>
            <span>{t("一份加密的文件，用你设的密码才能打开")}</span>
          </span>
          {chev}
        </button>
        <button type="button" className="set-row set-row-btn" onClick={() => file.current?.click()}>
          <Tile icon={Upload} />
          <span className="row-text">
            <strong>{t("从文件恢复")}</strong>
            <span>{t("先看看里面有什么，再决定要不要恢复")}</span>
          </span>
          {chev}
        </button>
        <input
          ref={file}
          type="file"
          className="sr-only"
          tabIndex={-1}
          aria-hidden
          onChange={(e) => {
            const f = e.target.files?.[0];
            e.target.value = "";
            if (f) setFrom(f);
          }}
        />
      </div>

      <Label>{t("自动传到 Lumibox")}</Label>
      <div className="set-group">
        <button type="button" className="set-row set-row-btn" onClick={() => setOpen("cloud")} disabled={!st.lumibox && !cloud.dir && !cloud.hidden}>
          <Tile icon={CloudUpload} />
          <span className="row-text">
            <strong>{cloud.hidden ? t("已暂停") : cloud.dir ? t("每天传一份") : t("没开")}</strong>
            <span className={cloud.dir ? "ellipsis" : undefined}>{cloud.hidden ? t("备份目录已隐藏。恢复显示或另选目录后继续。") : cloud.dir ? cloud.dir : st.lumibox ? t("每天存一份到 Lumibox 的一个目录里，留最近 7 份") : t("要先连上 Lumibox，令牌还要能写")}</span>
          </span>
          {chev}
        </button>
        {cloud.dir && (
          <button type="button" className="set-row set-row-btn" disabled={busy !== null} onClick={() => run("cloud", () => send<BackupState>("POST", "/backup/cloud/run"), t("传好了"))}>
            <Tile icon={Send} />
            <span className="row-text">
              <strong>{t("现在传一份")}</strong>
              <span className={cloud.error ? "alert-text" : undefined}>{cloud.error ? t("上次没传成：{why}", { why: cloud.error }) : cloud.last ? t("上次：{when}", { when: ago(cloud.last) }) : t("还没传过")}</span>
            </span>
            {busy === "cloud" && <LoaderCircle size={18} className="spin set-chev" aria-hidden />}
          </button>
        )}
      </div>

      <Label>{t("自动留的")}</Label>
      <div className="set-group">
        <button type="button" className="set-row set-row-btn" disabled={busy !== null} onClick={() => run("snap", () => send<BackupState>("POST", "/backup/snapshots"), t("留了一份"))}>
          <Tile icon={Archive} />
          <span className="row-text">
            <strong>{t("现在留一份")}</strong>
            <span>{t("每天也会自动留一份，存在 Aleph 自己这里，留最近 7 份")}</span>
          </span>
          {busy === "snap" && <LoaderCircle size={18} className="spin set-chev" aria-hidden />}
        </button>
        {st.snapshots.map((s) => (
          <button key={s.id} type="button" className="set-row set-row-btn" onClick={(e) => setSnap(snap ? null : { ...s, anchor: e.currentTarget })} aria-haspopup="menu" aria-expanded={snap?.id === s.id}>
            <Tile icon={s.kind === "undo" ? RotateCcw : History} />
            <span className="row-text">
              <strong>{when(s.at)}</strong>
              <span>{[s.kind === "undo" ? t("恢复之前留的") : ago(s.at), humanSize(s.size)].filter(Boolean).join(" · ")}</span>
            </span>
            <Ellipsis size={18} aria-hidden className="set-chev" />
          </button>
        ))}
      </div>
      <p className="set-foot">{t("备份里有设置（包括各个服务的令牌）、看到哪里、收藏、书签、会话、保存的作品、足迹和记忆。聊天里发的附件、转换好的视频和封面不在里面。恢复不会改动密码、验证器和 Passkey。")}</p>

      {open === "export" && <ExportSheet onClose={() => setOpen(null)} />}
      {open === "cloud" && <CloudSheet cloud={cloud} onSaved={put} onClose={() => setOpen(null)} />}
      {from && <RestoreSheet from={from} onClose={() => setFrom(null)} />}
      {snap && (
        <DropMenu
          anchor={snap.anchor}
          label={when(snap.at)}
          title={when(snap.at)}
          sub={snap.kind === "undo" ? t("恢复之前留的") : t("自动留的")}
          items={[
            { icon: RotateCcw, label: t("恢复成这一份"), act: () => setFrom(snap) },
            {
              icon: Trash2,
              label: t("删除"),
              danger: true,
              line: true,
              act: async () => {
                if (await ask(t("删掉这一份备份？"), t("删除"), { danger: true })) await run("snap", () => send<BackupState>("DELETE", `/backup/snapshots/${encodeURIComponent(snap.id)}`), t("删掉了"));
              },
            },
          ]}
          onClose={() => setSnap(null)}
        />
      )}
    </>
  );
}

// ExportSheet 分两步：先设密码让后端打包，做好了再点一下保存（手机上打开分享面板必须是刚点过屏幕）。
function ExportSheet({ onClose }: { onClose: () => void }) {
  const [password, setPassword] = useState("");
  const [again, setAgain] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [made, setMade] = useState<{ name: string; data: Blob } | null>(null);
  const submit = async (e: FormEvent) => {
    e.preventDefault();
    if (password !== again) return setError(t("两次输入的密码不一样。"));
    setBusy(true);
    setError(null);
    try {
      setMade(await fetchFile("/backup/export", { password }));
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setBusy(false);
    }
  };
  const keep = async () => {
    if (made && (await saveFile(made.name || "aleph-backup.aleph", made.data))) {
      haptic("done");
      onClose();
    }
  };
  if (made)
    return (
      <Sheet title={t("备份做好了")} onClose={onClose}>
        <div className="set-svc bk-made">
          <Tile icon={Archive} big />
          <div className="set-svc-text">
            <strong className="bk-name">{made.name}</strong>
            <span className="set-note">{humanSize(made.data.size)}</span>
          </div>
        </div>
        <p className="set-note">{t("放到一个 Aleph 以外的地方，比如网盘或电脑里。忘了密码就打不开，谁也帮不上忙。")}</p>
        <div className="sheet-actions">
          <button type="button" className="btn btn-primary" onClick={keep}>
            <Download size={18} strokeWidth={1.8} aria-hidden />
            {t("保存文件")}
          </button>
        </div>
      </Sheet>
    );
  return (
    <Sheet title={t("导出备份")} keep onClose={onClose}>
      <form className="set-form" onSubmit={submit}>
        <PasswordPair value={password} again={again} onValue={setPassword} onAgain={setAgain} />
        <p className="set-note">{t("里面有各个服务的令牌，所以一定要加密。这个密码只用来打开备份，不用和登录密码一样。")}</p>
        <ErrorLine error={error} />
        <FormActions busy={busy} busyLabel={t("正在打包…")} label={t("导出")} onCancel={onClose} />
      </form>
    </Sheet>
  );
}

function CloudSheet({ cloud, onSaved, onClose }: { cloud: BackupState["cloud"]; onSaved: (s: BackupState) => void; onClose: () => void }) {
  const [dir, setDir] = useState(cloud.dir);
  const [password, setPassword] = useState("");
  const [again, setAgain] = useState("");
  const [picking, setPicking] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const put = async (body: { dir: string; password: string }) => {
    setBusy(true);
    setError(null);
    try {
      onSaved(await send<BackupState>("PUT", "/backup/cloud", body));
      haptic("done");
      onClose();
    } catch (e) {
      setError((e as Error).message);
      setBusy(false);
    }
  };
  return (
    <Sheet title={t("自动传到 Lumibox")} keep onClose={onClose}>
      <form
        className="set-form"
        onSubmit={(e) => {
          e.preventDefault();
          if (!dir) return setError(t("先选一个目录。"));
          if (password !== again) return setError(t("两次输入的密码不一样。"));
          void put({ dir, password });
        }}
      >
        <div className="set-group">
          <button type="button" className="set-row set-row-btn" onClick={() => setPicking(true)}>
            <Tile icon={FolderOpen} />
            <span className="row-text">
              <strong>{t("放在哪个目录")}</strong>
              <span className="ellipsis">{dir || t("还没有选")}</span>
            </span>
            <ChevronRight size={18} aria-hidden className="set-chev" />
          </button>
        </div>
        <PasswordPair value={password} again={again} onValue={setPassword} onAgain={setAgain} hint={cloud.password ? t("不填就沿用已保存的") : undefined} />
        <p className="set-note">{t("传上去的也是加密的，恢复时要这个密码。密码加密存在 Aleph 里，服务器没了就只能靠你记着。")}</p>
        <ErrorLine error={error} />
        <FormActions
          busy={busy}
          busyLabel={t("正在保存…")}
          label={t("保存")}
          onCancel={onClose}
          extra={
            (cloud.dir || cloud.hidden) && (
              <button type="button" className="set-text-btn" disabled={busy} onClick={() => put({ dir: "", password: "" })}>
                {t("不传了")}
              </button>
            )
          }
        />
      </form>
      {picking && (
        <DirPicker
          title={t("放在哪个目录")}
          initial={dir}
          onPick={(p) => {
            setDir(p);
            setPicking(false);
          }}
          onClose={() => setPicking(false)}
        />
      )}
    </Sheet>
  );
}

// RestoreSheet 先打开备份看里面有什么（文件要密码，快照不用），确认了才真的恢复。恢复完整个应用重新打开。
function RestoreSheet({ from, onClose }: { from: File | Snapshot; onClose: () => void }) {
  const isFile = from instanceof File;
  const [password, setPassword] = useState("");
  const [inside, setInside] = useState<Inside | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const started = useRef(false);

  const run = async (f: () => Promise<void>) => {
    setBusy(true);
    setError(null);
    try {
      await f();
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setBusy(false);
    }
  };
  const look = () =>
    run(async () => {
      const form = new FormData();
      if (isFile) {
        form.set("password", password);
        form.set("file", from);
      } else form.set("snapshot", from.id);
      setInside(await sendForm<Inside>("/backup/inspect", form));
    });
  // 快照不用密码，直接看
  if (!isFile && !started.current) {
    started.current = true;
    queueMicrotask(look);
  }
  const restore = () =>
    run(async () => {
      await send("POST", "/backup/restore", { id: inside!.id });
      haptic("done");
      location.assign("/settings/backup");
    });

  const c = inside?.contents;
  const rows: [string, number | string | undefined][] = [
    [t("看到哪里"), c?.progress],
    [t("收藏"), c?.favorites],
    [t("书签"), c?.bookmarks],
    [t("足迹"), c?.works],
    [t("会话"), c?.chats],
    [t("创作中心"), c?.drafts],
    [t("记忆"), c && (c.memories ? t("有") : t("没有"))],
    [t("连着的服务"), c?.services],
  ];
  return (
    <Sheet title={t("恢复备份")} sub={isFile ? from.name : undefined} keep onClose={() => !(busy && c) && onClose()}>
      {c || (!isFile && !error) ? (
        <>
          {/* 快照一打开就在读：先按读到以后的样子画，数字出来时弹窗不跳 */}
          {c ? <p className="set-note">{t("{when} 做的，Aleph {v}。里面有：", { when: when(c.at), v: c.app })}</p> : <p className="set-note">{t("正在打开…")}</p>}
          <dl className="bk-inside" aria-busy={!c}>
            {rows.map(([name, n]) => (
              <div key={name}>
                <dt>{name}</dt>
                <dd>{n ?? <span className="skel skel-line bk-wait" />}</dd>
              </div>
            ))}
          </dl>
          <p className="set-note set-note-strong">{t("现在的内容会整个换成这一份。换之前先自动留一份现在的，后悔了还能换回来。")}</p>
          <ErrorLine error={error} />
          <div className="sheet-actions">
            <button type="button" className="btn btn-soft" disabled={busy && !!c} onClick={onClose}>
              {t("取消")}
            </button>
            <button type="button" className="btn btn-primary" disabled={busy || !c} onClick={restore}>
              {busy && c ? t("正在恢复…") : t("恢复")}
            </button>
          </div>
        </>
      ) : isFile ? (
        <form
          className="set-form"
          onSubmit={(e) => {
            e.preventDefault();
            void look();
          }}
        >
          <label className="field">
            <span>{t("导出时设的备份密码")}</span>
            <input type="password" required autoComplete="off" value={password} onChange={(e) => setPassword(e.target.value)} />
          </label>
          <ErrorLine error={error} />
          <FormActions busy={busy} busyLabel={t("正在打开…")} label={t("打开")} onCancel={onClose} />
        </form>
      ) : (
        <>
          <ErrorLine error={error} />
          <div className="sheet-actions">
            <button type="button" className="btn btn-soft" onClick={onClose}>
              {t("关闭")}
            </button>
            <button type="button" className="btn btn-primary" onClick={look}>
              {t("再试一次")}
            </button>
          </div>
        </>
      )}
    </Sheet>
  );
}
