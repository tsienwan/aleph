import { ArrowUpRight, ChevronRight, PencilLine, Plus, UserRound } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { CreatorLogo } from "../../components/CreatorLogo";
import { useGet } from "../../api";
import { Sheet, ask, toast } from "../../components/Sheet";
import { creatorPlatforms, creatorSites, type CreatorAccount, type CreatorPlatform } from "../../creatorSites";
import { platformName } from "../../draft";
import { t } from "../../i18n";
import { CreatorBrowser } from "../drafts/CreatorBrowser";
import { autoPlatform, updateCreatorAccount, type Capabilities, type Transport } from "../../publication";
import { Label } from "./parts";

function AccountEditor({
  platform,
  account,
  done,
  close,
}: {
  platform: CreatorPlatform;
  account?: CreatorAccount;
  done: (a?: CreatorAccount) => void;
  close: () => void;
}) {
  const [alias, setAlias] = useState(account?.alias ?? "");
  const [focus, setFocus] = useState(account?.focus ?? "");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const saving = useRef<AbortController | null>(null);
  useEffect(() => () => saving.current?.abort(), []);
  const name = platformName(platform);
  const save = async (remove = false) => {
    if (saving.current) return;
    const ctl = new AbortController();
    saving.current = ctl;
    try {
      if (remove && !(await ask(t("移除「{name}」并清除它在远程浏览器中的登录？不会删除平台账号和作品。", { name: alias }), t("移除"), { danger: true }))) return;
      if (ctl.signal.aborted) return;
      setBusy(true);
      const r = await updateCreatorAccount({ action: remove ? "remove" : "save", id: account?.id, ver: account?.ver, platform, alias, focus }, ctl.signal);
      if (!ctl.signal.aborted) done(r.accounts.find((x) => x.id === r.id));
    } catch (e) {
      if (!ctl.signal.aborted) setError((e as Error).message);
    } finally {
      saving.current = null;
      if (!ctl.signal.aborted) setBusy(false);
    }
  };
  return (
    <Sheet
      title={account ? t("编辑发布账号") : t("添加{platform}账号", { platform: name })}
      icon={<CreatorLogo platform={platform} size={44} />}
      narrow
      keep
      quiet
      onClose={() => {
        if (!busy) close();
      }}
    >
      <form
        className="set-form"
        onSubmit={(e) => {
          e.preventDefault();
          void save();
        }}
      >
        <label className="field">
          <span>{t("账号名称")}</span>
          <input maxLength={32} required value={alias} placeholder={t("例如 周末旅行号")} onChange={(e) => setAlias(e.target.value)} />
        </label>
        <label className="field">
          <span>{t("内容方向（可选）")}</span>
          <input maxLength={120} value={focus} placeholder={t("例如 城市漫步、周末短途攻略")} onChange={(e) => setFocus(e.target.value)} />
        </label>
        {error && (
          <p className="form-error" role="alert">
            {error}
          </p>
        )}
        <div className="set-actions">
          {account && (
            <button type="button" className="link alert-text creator-remove" disabled={busy} onClick={() => void save(true)}>
              {t("移除账号")}
            </button>
          )}
          <button type="button" className="btn btn-soft" disabled={busy} onClick={close}>
            {t("取消")}
          </button>
          <button type="submit" className="btn btn-primary" disabled={!alias.trim() || busy}>
            {t("保存")}
          </button>
        </div>
      </form>
    </Sheet>
  );
}

function LoginLink({ platform }: { platform: CreatorPlatform }) {
  return (
    <a
      href={creatorSites[platform].home}
      target="_blank"
      rel="noopener noreferrer"
      className="btn btn-soft btn-sm"
      aria-label={t("前往{platform}登录", { platform: platformName(platform) })}
    >
      {t("前往登录")}
      <ArrowUpRight size={16} aria-hidden />
    </a>
  );
}

function AccountGroup({ platform, accounts, refresh }: { platform: CreatorPlatform; accounts: CreatorAccount[]; refresh: () => void }) {
  const name = platformName(platform);
  const [editing, setEditing] = useState<CreatorAccount | null | undefined>();
  const [connecting, setConnecting] = useState<CreatorAccount | null | undefined>();
  const [provider, setProvider] = useState<Transport>("vps");
  const automatic = autoPlatform(platform);
  const connect = (a: CreatorAccount | null) => {
    setProvider("vps");
    setConnecting(a);
  };
  const save = (a?: CreatorAccount) => {
    setEditing(undefined);
    refresh();
    if (!editing && a && automatic) connect(a);
    else toast.ok(a ? t("已保存") : t("已移除"));
  };
  return (
    <>
      <div className="set-row creator-row">
        <button
          type="button"
          className="creator-note"
          aria-haspopup="dialog"
          aria-label={t("添加{platform}账号", { platform: name })}
          onClick={() => setEditing(null)}
        >
          <CreatorLogo platform={platform} />
          <span className="row-text">
            <strong>{name}</strong>
            <span className="creator-new">
              <Plus size={14} />
              {t("添加账号")}
            </span>
          </span>
        </button>
        {automatic ? (
          !accounts.length && (
            <button type="button" className="btn btn-soft btn-sm" aria-label={t("连接{platform}", { platform: name })} onClick={() => connect(null)}>
              {t("连接账号")}
            </button>
          )
        ) : (
          <LoginLink platform={platform} />
        )}
      </div>
      {accounts.map((a) => (
        <div className="set-row creator-row creator-member" key={a.id}>
          <button type="button" className="creator-note" aria-haspopup="dialog" onClick={() => (automatic ? connect(a) : setEditing(a))}>
            <UserRound size={17} aria-hidden />
            <span className="row-text">
              <strong dir="auto">{a.alias}</strong>
              {automatic && <span dir="auto">{a.identity || t("尚未关联登录账号")}</span>}
              {a.focus && <span dir="auto">{a.focus}</span>}
            </span>
            {automatic && <ChevronRight size={16} aria-hidden />}
          </button>
          <button type="button" className="icon-btn" aria-label={t("编辑{name}", { name: a.alias })} onClick={() => setEditing(a)}>
            <PencilLine size={16} />
          </button>
        </div>
      ))}
      {editing !== undefined && <AccountEditor platform={platform} account={editing ?? undefined} close={() => setEditing(undefined)} done={save} />}
      {connecting !== undefined && (
        <Sheet
          title={connecting?.alias || t("连接{platform}", { platform: name })}
          sub={connecting ? [name, connecting.focus].filter(Boolean).join(" · ") : undefined}
          narrow
          keep
          quiet
          icon={<CreatorLogo platform={platform} size={44} />}
          onClose={() => setConnecting(undefined)}
        >
          <div className="publish-sheet">
            <CreatorBrowser
              key={platform + "-" + provider + "-" + (connecting?.id ?? "")}
              managing
              provider={provider}
              platform={platform}
              target={connecting ?? undefined}
              change={setProvider}
              onBound={(a) => {
                setConnecting(a);
                refresh();
                toast.ok(t("已关联登录账号"));
              }}
            />
            {provider === "chrome" && <LoginLink platform={platform} />}
          </div>
        </Sheet>
      )}
    </>
  );
}
export function CreatorAccounts({ focus }: { focus: boolean }) {
  const section = useRef<HTMLDivElement>(null);
  const [rev, setRev] = useState(0);
  const { data, error } = useGet<Capabilities>("/publisher", rev);
  useEffect(() => {
    if (focus) section.current?.scrollIntoView({ block: "center" });
  }, [focus]);
  return (
    <>
      <Label>{t("发布账号")}</Label>
      <div className="set-group" ref={section}>
        {creatorPlatforms.map((platform) => (
          <AccountGroup
            platform={platform}
            accounts={(data?.accounts ?? []).filter((a) => a.platform === platform)}
            key={platform}
            refresh={() => setRev((v) => v + 1)}
          />
        ))}
      </div>
      {error && <p className="form-error">{error}</p>}
      <p className="set-foot">{t("小红书和抖音可在核对账号、文案与素材后自动投稿。其他平台请在创作页发布。")}</p>
    </>
  );
}
