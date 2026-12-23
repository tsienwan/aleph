import { FolderOpen, Plus, X } from "lucide-react";
import { useState } from "react";
import type { FormEvent } from "react";
import { send } from "../../api";
import type { MediaKind, SettingsData } from "../../api";
import { DirPicker } from "../../components/DirPicker";
import { LumiboxLogo } from "../../components/Logos";
import { Sheet, ask, toast } from "../../components/Sheet";
import { t } from "../../i18n";
import { Danger, ErrorLine, Fact, FormActions, Label, ServiceHead, Status, Tile, dirCount, libraries } from "./parts";

export type Lumibox = SettingsData["lumibox"];

// ConnectForm 填 Lumibox 的地址和令牌。令牌提交后只留在后端，这里不会再显示。
function ConnectForm({
  current,
  onDone,
  onCancel,
}: {
  current: Lumibox;
  onDone: (s: SettingsData) => void;
  onCancel?: () => void;
}) {
  const [url, setUrl] = useState(current.url);
  const [token, setToken] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setError(null);
    try {
      onDone(
        await send<SettingsData>("PUT", "/settings/lumibox", { url, token }),
      );
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setBusy(false);
    }
  };
  return (
    <form className="set-form" onSubmit={submit}>
      <div className="set-fields">
        <label className="field">
          <span>{t("地址")}</span>
          <input
            type="url"
            inputMode="url"
            required
            autoComplete="off"
            spellCheck={false}
            placeholder="https://files.example.com"
            value={url}
            onChange={(e) => setUrl(e.target.value)}
          />
        </label>
        <label className="field">
          <span>{t("API 令牌")}</span>
          <input
            type="password"
            required={!current.connected}
            autoComplete="off"
            spellCheck={false}
            placeholder={current.connected ? t("不填就沿用已保存的") : "lbx_…"}
            value={token}
            onChange={(e) => setToken(e.target.value)}
          />
        </label>
      </div>
      <p className="set-note">
        {t(
          "在 Lumibox 的“设置 → API 令牌”里新建一个，建议限定到放媒体的目录并设成只读。令牌加密保存在 Aleph 的后端，浏览器之后拿不到它。",
        )}
      </p>
      <ErrorLine error={error} />
      <FormActions
        busy={busy}
        busyLabel={t("正在连接…")}
        label={t("连接")}
        onCancel={onCancel}
      />
    </form>
  );
}

export function LumiboxPane({
  lb,
  onChange,
}: {
  lb: Lumibox;
  onChange: (s: SettingsData) => void;
}) {
  const [editing, setEditing] = useState(false);
  const [picking, setPicking] = useState<MediaKind | null>(null);
  const run = async (p: Promise<SettingsData>) => {
    try {
      onChange(await p);
    } catch (err) {
      toast.error((err as Error).message);
    }
  };

  if (!lb.connected) return <ConnectForm current={lb} onDone={onChange} />;
  // 每一类可以选好几个目录（比如分散在几个网盘里），合在一起算一个库。
  const saveDirs = (kind: MediaKind, dirs: string[]) =>
    run(
      send<SettingsData>("PUT", "/settings/libraries", {
        ...lb.libraries,
        [kind]: dirs,
      }),
    );
  const picked = libraries.find((l) => l.key === picking);
  return (
    <>
      <ServiceHead
        icon={LumiboxLogo}
        title={lb.url}
        onEdit={() => setEditing(true)}
        facts={
          <>
            <Status ok>{t("已连接")}</Status>
            <Fact>{t("{user} 的令牌", { user: lb.user })}</Fact>
            <Fact>{lb.read_only ? t("只读") : t("可读写")}</Fact>
            <Fact>{t("范围 {scope}", { scope: lb.scopes.join(t("、")) })}</Fact>
          </>
        }
      />
      <Label>{t("媒体库")}</Label>
      <div className="set-group">
        {libraries.map((l) => {
          const dirs = lb.libraries[l.key];
          return (
            <div key={l.key} className="set-block">
              <div className="set-block-head">
                <Tile icon={l.icon} />
                <span className="row-text">
                  <strong>{t(l.label)}</strong>
                  <span>{dirCount(dirs.length)}</span>
                </span>
              </div>
              {/* 一行一个目录：文件夹名加粗，上一级路径小字写在下面，长了从中间省略 */}
              <ul className="set-dirs">
                {dirs.map((d) => {
                  const cut = d.lastIndexOf("/");
                  const leaf = d.slice(cut + 1) || "/";
                  const parent = cut > 0 ? d.slice(0, cut) : "/";
                  return (
                    <li key={d} className="set-dir" title={d}>
                      <FolderOpen size={18} strokeWidth={1.8} className="set-dir-icon" aria-hidden />
                      <span className="set-dir-text">
                        <strong className="ellipsis">{leaf}</strong>
                        <span className="ellipsis">{parent}</span>
                      </span>
                      <button
                        type="button"
                        className="set-dir-x"
                        aria-label={t("移除 {dir}", { dir: d })}
                        title={t("移除 {dir}", { dir: d })}
                        onClick={() =>
                          saveDirs(
                            l.key,
                            dirs.filter((x) => x !== d),
                          )
                        }
                      >
                        <X size={16} strokeWidth={2} aria-hidden />
                      </button>
                    </li>
                  );
                })}
                <li>
                  <button type="button" className="set-add" onClick={() => setPicking(l.key)} aria-label={t(l.pick)}>
                    <Plus size={18} strokeWidth={2} aria-hidden />
                    {t("添加目录")}
                  </button>
                </li>
              </ul>
            </div>
          );
        })}
      </div>
      <p className="set-foot">{t("一类可以选好几个目录，比如分散在几个网盘里，合在一起显示。")}</p>
      <Danger
        title={t("断开连接")}
        hint={t("删掉 Aleph 里保存的令牌和选好的目录")}
        onClick={async () =>
          (await ask(t("断开后，Aleph 会删掉保存的令牌和选好的目录。Lumibox 里的令牌要你自己去吊销。"), t("断开"), { danger: true })) &&
          run(send<SettingsData>("DELETE", "/settings/lumibox"))
        }
      />
      {editing && (
        <Sheet title={t("连接 Lumibox")} keep onClose={() => setEditing(false)}>
          <ConnectForm
            current={lb}
            onCancel={() => setEditing(false)}
            onDone={(s) => {
              setEditing(false);
              onChange(s);
            }}
          />
        </Sheet>
      )}
      {picked && (
        <DirPicker
          title={t(picked.pick)}
          initial="/"
          onClose={() => setPicking(null)}
          onPick={(path) => {
            setPicking(null);
            saveDirs(picked.key, [
              ...lb.libraries[picked.key].filter((x) => x !== path),
              path,
            ]);
          }}
        />
      )}
    </>
  );
}

// ---------- 联网查资料 ----------
