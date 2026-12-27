import { Bell, CheckCircle2, CircleAlert, LoaderCircle } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { Link } from "react-router-dom";
import { send } from "../../api";
import { breakable } from "../../components/SaveSheet";
import { ask, toast } from "../../components/Sheet";
import { k, t } from "../../i18n";
import { FollowEditor } from "./FollowButton";
import { followApi, followFilters, followsApi, followsPath, namingSummary, needsReview, reviewHint, type FollowInput, type FollowProposal } from "./followData";
import { followNaming } from "./followNaming";
import { announceReview } from "./reviewFeed";

const actions = {
  create: k("确认订阅"), edit: k("确认修改"), pause: k("暂停追更"), resume: k("继续追更"), delete: k("取消订阅"),
};

function completed(p: FollowProposal) {
  if (p.action === "delete") return t("已取消");
  if (p.paused || p.action === "pause") return t("已暂停");
  return t("已订阅");
}

// 草稿只属于原来的助手和轮次。确认前仍按打开时看到的版本和授权发回，服务器再核对一次。
export function ChatFollow({ item, feedError }: { item: FollowProposal; feedError: string }) {
  const [shown, setShown] = useState(item);
  const [editing, setEditing] = useState(false);
  const [busy, setBusy] = useState(false);
  const [sent, setSent] = useState<FollowInput | null>(null);
  const [expired, setExpired] = useState(false);
  const lock = useRef(false);
  const done = item.saved || item.action === "status";
  const p = done ? item : shown;
  const rule = done ? item.rule : sent ?? shown.rule;
  const changed = !done && JSON.stringify(shown) !== JSON.stringify(item);
  const editable = p.action === "edit" || p.action === "create";
  const incomplete = editable && (p.needs_episode || !rule.folder || rule.folder === "/");
  const stale = !done && (expired || changed || !Object.hasOwn(actions, p.action) || !p.scope || !rule.grant || (p.action !== "create" && (!p.id || !p.rev)));
  const blocked = stale || busy || !!feedError || !!sent || done;
  useEffect(() => {
    if (done) return;
    const remaining = p.expires * 1000 - Date.now();
    if (remaining <= 0) {
      setExpired(true);
      return;
    }
    const timer = window.setTimeout(() => setExpired(true), remaining);
    return () => window.clearTimeout(timer);
  }, [done, p.expires]);
  const saved = (input: FollowInput) => {
    setEditing(false);
    setSent(input);
    announceReview();
    toast.ok(p.action === "delete" ? t("已取消") : p.action === "create" ? t("已订阅") : t("已保存"),
      { label: t("资源订阅"), to: followsPath });
  };
  const confirm = async () => {
    if (blocked || incomplete || lock.current || p.action === "status") return;
    if (p.action === "delete" && !await ask(t("删除“{name}”的订阅？已提交的下载不会取消。", { name: rule.title }), t("取消订阅"), { danger: true })) return;
    if (Date.now() >= p.expires * 1000) return setExpired(true);
    lock.current = true;
    setBusy(true);
    try {
      const base = p.action === "create" ? followsApi : followApi({ id: p.id! });
      await send("POST", editable ? base : base + "/" + p.action, {
        ...(editable ? { ...rule, ...followNaming(rule) } : {}), proposal: p.card, scope: p.scope, rev: p.rev,
      });
      saved(rule);
    } catch (e) {
      toast.error((e as Error).message);
      lock.current = false;
      announceReview();
    } finally {
      setBusy(false);
    }
  };
  const Badge = busy ? LoaderCircle : done || sent ? CheckCircle2 : stale ? CircleAlert : Bell;
  const label = done ? completed(p) : sent ? t("已保存") : stale ? t("已失效") : t("资源订阅");
  return <section className="save-card chat-follow" data-state={done || sent ? "succeeded" : stale ? "stale" : "pending"} aria-label={t("资源订阅")}>
    <div className="save-card-head">
      <span className="save-card-status" role="status"><Badge size={16} className={busy ? "spin" : undefined} aria-hidden />{label}</span>
      <bdi>{p.name}</bdi>
      <Link to={followsPath}>{t("查看进度")}</Link>
    </div>
    <div className="review-summary">
      <strong><bdi>{breakable(rule.title)}</bdi></strong>
      <span><bdi>{followFilters(rule)}</bdi></span>
      <span>{t("每 {n} 小时", { n: rule.interval })} · {rule.auto ? t("自动保存") : t("提醒我确认")}</span>
      {!!p.latest && <span>{t("最新匹配到第 {n} 集", { n: p.latest })}</span>}
    </div>
    {rule.folder && <p className="save-card-place"><span>{t("保存到")}</span><bdi>{breakable(rule.folder)}</bdi></p>}
    {rule.save_title && <p className="save-card-place"><span>{t("保存命名")}</span><bdi>{namingSummary(rule)}</bdi></p>}
    {!stale && !sent && needsReview(p) && <p className="save-card-error">{reviewHint()}</p>}
    {!done && !sent && <>
      {stale ? <p className="save-card-error">{t("订阅或授权已变，请让助手重新确认。")}</p>
        : incomplete && <p className="save-card-error">{[p.needs_episode && t("请填写起始集。"), (!rule.folder || rule.folder === "/") && t("选择保存目录")].filter(Boolean).join(" ")}</p>}
      <div className="sheet-actions">
        {changed && <button type="button" disabled={!!feedError || busy} className="btn btn-soft" onClick={() => {
          setShown(item); setExpired(false); setEditing(false);
        }}>{t("刷新")}</button>}
        {!stale && editable && <button type="button" className="btn btn-soft" aria-haspopup="dialog" disabled={blocked} onClick={() => setEditing(true)}>{t("调整")}</button>}
        {!stale && !incomplete && p.action !== "status" && <button type="button" className={p.action === "delete" ? "btn btn-danger" : "btn btn-primary"} disabled={blocked} onClick={confirm}>
          {busy ? t("正在提交…") : t(actions[p.action])}
        </button>}
      </div>
      {editing && !stale && createPortal(<FollowEditor proposal={p} feedError={feedError} onClose={() => setEditing(false)} onSaved={saved} />, document.body)}
    </>}
  </section>;
}
