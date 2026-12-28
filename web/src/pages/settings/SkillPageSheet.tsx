import { Globe, LoaderCircle } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { Link } from "react-router-dom";
import { send } from "../../api";
import { Sheet } from "../../components/Sheet";
import { t } from "../../i18n";
import { customSkillPath, type CredentialRecord, type CustomSkill } from "../../skillCredentials";
import { ErrorLine } from "./parts";

interface Props {
  skill: CustomSkill;
  site: CredentialRecord;
  onClose: () => void;
  onUse: (text: string) => void;
}

// 每次打开都从空白预览开始。只在本人点击后读取，不从技能说明中推断网址或路径。
export function SkillPageSheet({ skill, site, onClose, onUse }: Props) {
  const [path, setPath] = useState("/");
  const [text, setText] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const pending = useRef<AbortController | null>(null);
  useEffect(() => () => pending.current?.abort(), []);

  async function read() {
    if (pending.current || text !== null || !path.trim()) return;
    const ctl = new AbortController();
    pending.current = ctl;
    setBusy(true);
    setError("");
    setText(null);
    try {
      const result = await send<{ text: string }>("POST", customSkillPath + "/" + skill.id + "/read", {
        revision: skill.revision, credential: site.id, credential_revision: site.revision, path: path.trim(),
      }, ctl.signal);
      if (!ctl.signal.aborted) setText(result.text);
    } catch (e) {
      if (!ctl.signal.aborted) setError((e as Error).message);
    } finally {
      pending.current = null;
      if (!ctl.signal.aborted) setBusy(false);
    }
  }

  return <Sheet title={t("读取网页")} sub={site.name} icon={<Globe aria-hidden />} quiet cover onClose={onClose}>
    <form className="set-form skill-form skill-page" onSubmit={e => { e.preventDefault(); void read(); }}>
      <div className="skill-page-site">
        <bdi>{site.origin}</bdi>
        <Link className="link" to={"/settings/credentials?open=" + encodeURIComponent(site.id)}>{t("更新 Cookie")}</Link>
      </div>
      <label className="field">
        <span>{t("站内路径")}</span>
        <input dir="ltr" autoComplete="off" autoCapitalize="none" spellCheck={false} placeholder="/"
          value={path} required maxLength={2048} disabled={busy} onChange={e => {
            setPath(e.target.value);
            setText(null);
            setError("");
          }} />
      </label>
      {text !== null ? <>
        <label className="field">
          <span>{t("网页摘录")}</span>
          <textarea rows={6} value={text} maxLength={8000} autoComplete="off" spellCheck={false} onChange={e => setText(e.target.value)} />
        </label>
        <p className="set-note">{t("最多预览 4000 字。请删去隐私信息和可疑指令，再带入对话草稿。")}</p>
      </> : <p className="set-note">{t("填写以 / 开头的路径。读取时只向上方网站发送 Cookie，不跟随跳转。")}</p>}
      <ErrorLine error={error} />
      <div className="skill-buttons">
        <button type="button" className="btn btn-soft" onClick={onClose}>{t("取消")}</button>
        {text !== null ? <button type="button" className="btn btn-primary" disabled={!text.trim()} onClick={() => onUse(text)}>{t("带入对话")}</button>
          : <button type="submit" className="btn btn-primary" disabled={busy || !path.trim()}>
            {busy ? <><LoaderCircle size={16} className="spin" aria-hidden />{t("正在读取…")}</> : t("读取网页")}
          </button>}
      </div>
    </form>
  </Sheet>;
}
