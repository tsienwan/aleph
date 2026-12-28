import { ChevronDown, KeyRound, Trash2 } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { send } from "../../api";
import { settingsLink } from "../../bookAddress";
import { PickMenu } from "../../components/PickMenu";
import { ask, Sheet, toast } from "../../components/Sheet";
import { t } from "../../i18n";
import { credentialPath, type CredentialList, type CredentialRecord } from "../../skillCredentials";
import { ErrorLine, FormActions } from "./parts";

interface Props {
  initial?: CredentialRecord;
  onSaved: (saved: CredentialRecord | null, list: CredentialRecord[]) => void;
  onClose: () => void;
}

export function credentialKind(kind: CredentialRecord["kind"]) {
  return kind === "password" ? t("账号和密码") : kind === "api_key" ? t("API 密钥") : t("Bearer 令牌");
}

// 服务地址只作标识。沿用图书地址的主机校验，但不接受目录路径，也不根据地址发请求。
function validOrigin(value: string) {
  return !value || (/^https:\/\/[^/]+\/?$/i.test(value) && !!settingsLink(value));
}

export function CredentialEditor({ initial, onSaved, onClose }: Props) {
  // 固定打开时的版本。后台刷新列表时，不能用新版本号提交旧表单。
  const [saved] = useState(initial);
  const [name, setName] = useState(saved?.name ?? "");
  const [kind, setKind] = useState<CredentialRecord["kind"]>(saved?.kind ?? "bearer");
  const [origin, setOrigin] = useState(saved?.origin ?? "");
  const [user, setUser] = useState("");
  const [secret, setSecret] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const pending = useRef<AbortController | null>(null);
  useEffect(() => () => pending.current?.abort(), []);
  const password = kind === "password";
  const valid = validOrigin(origin.trim());

  function clearFields() {
    setUser("");
    setSecret("");
    setError("");
  }

  async function change(remove: boolean) {
    if (pending.current || (!remove && !valid)) return;
    const ctl = new AbortController();
    pending.current = ctl;
    setBusy(true);
    setError("");
    try {
      if (remove && (!saved || !await ask(t("移除凭据“{name}”？", { name: saved.name }), t("移除"), { danger: true }))) return;
      if (ctl.signal.aborted) return;
      const path = saved ? credentialPath + "/" + saved.id : credentialPath;
      const value = { name: name.trim(), kind, origin: origin.trim(), user: password ? user : "", secret };
      const revision = saved?.revision;
      const { credentials } = await send<CredentialList>(remove ? "DELETE" : saved ? "PUT" : "POST", path,
        remove ? { revision } : saved ? { ...value, revision } : value, ctl.signal);
      if (ctl.signal.aborted) return;
      const record = remove ? null : credentials.find(x => saved ? x.id === saved.id : x.name === value.name);
      if (record === undefined) return setError(t("凭据不存在或已移除。"));
      onSaved(record, credentials);
      onClose();
      toast.ok(remove ? t("凭据已移除") : t("凭据已保存"));
    } catch (err) {
      if (!ctl.signal.aborted) {
        setSecret("");
        setError((err as Error).message);
      }
    } finally {
      pending.current = null;
      setBusy(false);
    }
  }

  return <Sheet title={saved ? t("编辑凭据") : t("添加凭据")} icon={<KeyRound aria-hidden />}
    quiet keep cover={!saved} onClose={() => { if (!busy) onClose(); }}>
    <form className="set-form credential-editor" autoComplete="off" onSubmit={e => {
      e.preventDefault();
      e.stopPropagation();
      void change(false);
    }}>
      <label className="field">
        <span>{t("名称")}</span>
        <input required maxLength={48} value={name} disabled={busy} onChange={e => setName(e.target.value)} />
      </label>
      <div className="field">
        <span>{t("类型")}</span>
        <PickMenu className="credential-kind" title={t("类型")} label={t("类型") + " · " + credentialKind(kind)} value={kind} disabled={busy || !!saved}
          options={(["bearer", "api_key", "password"] as const).map(key => ({ key, label: credentialKind(key) }))}
          onPick={next => {
            if (kind !== next) { setKind(next); clearFields(); }
          }}>
          {credentialKind(kind)}
          {!saved && <ChevronDown size={16} aria-hidden />}
        </PickMenu>
      </div>
      <label className="field">
        <span>{t("服务地址（可选）")}</span>
        <input type="url" inputMode="url" autoComplete="off" spellCheck={false} placeholder={saved ? "—" : "https://example.com"}
          value={origin} disabled={busy || !!saved} aria-invalid={!valid} onChange={e => { setOrigin(e.target.value); clearFields(); }} />
        {!valid && <small role="alert">{t("只填 HTTPS 地址，不含路径、账号或参数。")}</small>}
      </label>
      {saved && <p className="set-note">{t("请重新填写凭据。更换类型或地址时，请添加新凭据。")}</p>}
      <div className="credential-fields">
        {password && <label className="field">
          <span>{t("账号")}</span>
          <input required maxLength={256} disabled={busy || !valid} value={user} autoComplete="off" autoCapitalize="none" spellCheck={false}
            onChange={e => setUser(e.target.value)} />
        </label>}
        <label className="field">
          <span>{password ? t("密码") : credentialKind(kind)}</span>
          <input required maxLength={4096} type="password" disabled={busy || !valid} value={secret} autoComplete="new-password"
            onChange={e => setSecret(e.target.value)} />
        </label>
      </div>
      <p className="set-note">{t("自定义凭据仅用于关联技能。Aleph 不会向外部服务发送凭据，助手也无法读取。")}</p>
      <ErrorLine error={error} />
      <FormActions label={t("保存")} busy={busy} busyLabel={t("正在保存…")} onCancel={busy ? undefined : onClose}
        extra={saved && <button type="button" className="icon-btn" disabled={busy} aria-label={t("移除")} title={t("移除")}
          onClick={() => void change(true)}><Trash2 size={18} aria-hidden /></button>} />
    </form>
  </Sheet>;
}
