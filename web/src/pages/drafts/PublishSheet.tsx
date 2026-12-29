import { ArrowUpRight, Bot, ChevronRight, CircleCheck, Download, ImageIcon, LoaderCircle, Send } from "lucide-react";
import { useState } from "react";
import { Link } from "react-router-dom";
import { useGet, type Made } from "../../api";
import { copyText, CopyButton } from "../../components/Markdown";
import { Sheet } from "../../components/Sheet";
import { CreatorLogo } from "../../components/CreatorLogo";
import { creatorSites, hasCreatorPage, type CreatorAccount } from "../../creatorSites";
import { platformClass, platformName, plainText, videoPlatform, type Draft } from "../../draft";
import { humanSize } from "../../files";
import { t } from "../../i18n";

import { valid } from "./creatorMedia";
import { CreatorArchive } from "./CreatorArchive";
import { Assets, AutoPublish } from "./AutoPublish";
import { CreatorTarget } from "./CreatorTarget";
import { autoPlatform, type Capabilities, type AvailableMedia, type PublishAsset, type Transport } from "../../publication";
import { Segments } from "../../components/ui";

// 只提供本次成稿的配图链接和原对话中已取回的素材。用户选择文件时才下载，
// 不把附件地址、会话标识或文案拼在平台网址中。
function useDraftMedia(chat: string): AvailableMedia {
  const { data, error } = useGet<{ messages: { made: Made[] }[] }>(chat ? "/chats/made?chat=" + encodeURIComponent(chat) : null);
  const items = new Map<string, PublishAsset>();
  for (const message of data?.messages ?? []) {
    for (const { file, name, url } of message.made) {
      if (file && !url) items.set(file.id, { ...file, name: name || file.name });
    }
  }
  const resources = Array.from(items.values()).reverse();
  return { files: resources.filter((f) => /^(image|video)\//.test(f.type)), resources, error };
}
function Materials({ draft, media: { files, error }, selected }: { draft: Draft; media: AvailableMedia; selected: PublishAsset[] }) {
  const otherFiles = files.filter((f) => !valid([f]));
  const pictures = (draft.images ?? []).flatMap((s) => {
    try {
      const u = new URL(s);
      if (u.username || u.password || !["https:", "http:"].includes(u.protocol)) return [];
      return [u];
    } catch {
      return [];
    }
  });
  return (
    <div className="publish-materials">
      <div className="publish-line">
        <strong>{t("手动发布")}</strong>
        {!error && (
          <Link className="link" target="_blank" rel="noopener noreferrer" to={"/agent?c=" + encodeURIComponent(draft.chat)}>
            {t("去看对话")} <ArrowUpRight size={14} aria-hidden />
          </Link>
        )}
      </div>
      {pictures.map((url, i) => (
        <a className="publish-file" key={i} href={url.href} target="_blank" rel="noopener noreferrer">
          <ImageIcon size={16} aria-hidden />
          <span className="ellipsis">
            {t("图 {n}", { n: i + 1 })} · {url.host}
          </span>
          <ArrowUpRight size={15} aria-hidden />
        </a>
      ))}
      {otherFiles.length > 0 && (
        <details>
          <summary>
            {t("原对话的图片和视频")} · {otherFiles.length}
          </summary>
          {otherFiles.map(({ id, name, size }) => (
            <a className="publish-file" key={id} href={"/api/v1/chats/files/" + encodeURIComponent(id)} download={name}>
              <Download size={16} aria-hidden />
              <span className="ellipsis" dir="auto">
                {name}
              </span>
              <small>{humanSize(size)}</small>
            </a>
          ))}
        </details>
      )}
      <p className="set-note">
        {videoPlatform(draft.platform) && ![...files, ...selected].some((item) => item.type.startsWith("video/"))
          ? t("这份成稿是视频脚本。请准备好成片，在平台核对账号后上传发布。")
          : t("在平台核对账号、上传图片或成片，最后点发布。")}
      </p>
    </div>
  );
}

export function PublishSheet({
  draft,
  busy,
  onClose,
  onMark,
  onAgent,
  onUpdate,
}: {
  draft: Draft;
  busy: boolean;
  onClose: () => void;
  onMark: (link: string) => void;
  onAgent: () => void;
  onUpdate: (draft: Draft) => void;
}) {
  const [marking, setMarking] = useState(draft.status === "submitting");
  const automatic = draft.status === "draft" && autoPlatform(draft.platform);
  const [mode, setMode] = useState<Transport | "manual">(automatic ? "vps" : "manual");
  const manual = mode === "manual";
  const media = useDraftMedia(draft.status === "submitting" ? "" : draft.chat);
  const [assets, setAssets] = useState<PublishAsset[]>([]);
  const [edited, setEdited] = useState<string | null>(null);
  const [working, setWorking] = useState(false);
  const [link, setLink] = useState("");
  const [opened, setOpened] = useState(false);
  const [copyFailed, setCopyFailed] = useState(false);
  const site = hasCreatorPage(draft.platform) ? creatorSites[draft.platform] : null;
  const { data: capabilities, error: profilesError } = useGet<Capabilities>(!marking ? "/publisher" : null);
  const [selection, setSelection] = useState(draft.delivery?.profile);
  const [bound, setBound] = useState<Record<string, CreatorAccount>>({});
  const accounts = (capabilities?.accounts ?? []).filter((a) => a.platform === draft.platform).map((a) => bound[a.id] ?? a);
  const target = accounts.find((a) => a.id === selection) ?? (accounts.length === 1 ? accounts[0] : undefined);
  const pick = <CreatorTarget accounts={accounts} target={target} choose={setSelection} />;
  const hasAccountPicker = accounts.length > 0 && !marking;
  const needsChoice = accounts.length > 0 && !target;
  const platform = platformName(draft.platform);
  const video = videoPlatform(draft.platform);
  const tags = draft.tags.map((s) => "#" + s).join(" ");
  const caption = edited === null ? plainText(draft, "caption") : [draft.title, edited.trim()].filter(Boolean).join("\n\n");
  const body = edited ?? [video ? "" : draft.body, tags].filter(Boolean).join("\n\n");
  const archive = capabilities?.drive && !capabilities.drive.read_only && (
    <CreatorArchive
      key={target?.id ?? ""}
      drive={capabilities.drive}
      draft={draft}
      target={target}
      needsChoice={needsChoice}
      caption={body}
      assets={assets}
      resources={media.resources}
    />
  );
  const copyAndOpen = () => {
    setOpened(true);
    if (caption)
      void copyText(caption)
        .catch(() => false)
        .then((ok) => setCopyFailed(!ok));
  };
  return (
    <Sheet
      title={marking ? t("标记为已发布") : t("准备发布")}
      icon={marking ? <CircleCheck /> : <Send />}
      quiet
      narrow
      onClose={() => {
        if (!working) onClose();
      }}
    >
      <div className={"publish-sheet" + (marking ? "" : manual ? " creator-auto creator-manual" : " creator-auto")}>
        {automatic && !marking && !opened && (
          <fieldset className="creator-routes" disabled={working}>
            <Segments<Transport | "manual">
              value={mode}
              onChange={setMode}
              options={[
                { key: "vps", label: t("VPS 浏览器") },
                { key: "chrome", label: t("本机 Chrome") },
                { key: "manual", label: t("手动发布") },
              ]}
            />
          </fieldset>
        )}
        {(manual || marking) && (
          <div className="publish-line">
            {hasAccountPicker ? (
              <strong>{t("发布账号")}</strong>
            ) : hasCreatorPage(draft.platform) ? (
              <strong className="creator-brand">
                <CreatorLogo platform={draft.platform} size={28} />
                <span className="ellipsis">{platform}</span>
              </strong>
            ) : (
              <strong className={"draft-plat draft-" + platformClass(draft.platform)}>{platform}</strong>
            )}
            {site && !marking && (
              <Link className="publish-account" to="/settings/credentials?open=publish" target="_blank" rel="noopener noreferrer">
                <span className="ellipsis">{hasAccountPicker ? t("管理") : t("发布账号")}</span> <ArrowUpRight size={14} aria-hidden />
              </Link>
            )}
          </div>
        )}
        {!manual && !marking ? (
          <AutoPublish
            key={mode + "-" + (target?.id ?? "")}
            target={target}
            onBound={(a) => setBound((prev) => ({ ...prev, [a.id]: a }))}
            pick={pick}
            archive={archive}
            capabilities={capabilities}
            profilesError={profilesError}
            needsChoice={needsChoice}
            draft={draft}
            working={setWorking}
            done={onUpdate}
            media={media}
            provider={mode}
            assets={assets}
            setAssets={setAssets}
            caption={body}
            setCaption={setEdited}
          />
        ) : marking ? (
          <>
            <strong className="publish-name" dir="auto">
              {draft.title || draft.body}
            </strong>
            <p className="set-note">{t("请在平台发布成功后再标记。标记后作品将锁定，不会再次投稿。")}</p>
            <label className="field">
              <span>{t("发好之后的链接（可以不填）")}</span>
              <input type="url" value={link} onChange={(e) => setLink(e.target.value)} placeholder="https://" maxLength={2000} />
            </label>
            <div className="sheet-actions">
              <button
                type="button"
                className="btn btn-soft"
                disabled={busy}
                onClick={() => (draft.status === "submitting" ? onClose() : setMarking(false))}
              >
                {t("返回")}
              </button>
              <button type="button" className="btn btn-primary" disabled={busy} onClick={() => onMark(link.trim())}>
                {busy ? <LoaderCircle size={16} className="spin" aria-hidden /> : <CircleCheck size={16} aria-hidden />}
                {t("标记为已发布")}
              </button>
            </div>
          </>
        ) : (
          <>
            <div className="creator-review">
              {pick}
              {draft.status === "confirmed" && <p className="sheet-warn">{t("这份作品已经交给智能体一次了。请先到平台上检查，以免重复发布。")}</p>}
              <div className="card publish-copy">
                {draft.title && (
                  <div>
                    <strong dir="auto">{draft.title}</strong>
                    <CopyButton bare text={draft.title} label={t("复制标题")} />
                  </div>
                )}
                {(edited ?? draft.body) && (
                  <div>
                    <p dir="auto">{edited ?? draft.body}</p>
                    <CopyButton bare text={edited ?? draft.body} label={t("复制正文")} />
                  </div>
                )}
                {tags && edited === null && (
                  <div>
                    <span dir="auto">{tags}</span>
                    <CopyButton bare text={tags} label={t("复制话题")} />
                  </div>
                )}
              </div>
              {site && video && edited === null && caption && draft.body && (
                <p className="set-note">{t("打开创作页时只复制标题和话题，避免把脚本当作简介。")}</p>
              )}
              <Assets manual drive={capabilities?.drive} media={media} items={assets} change={setAssets} />
              {archive}
              <Materials draft={draft} media={media} selected={assets} />
            </div>
            <div className="creator-confirm">
              {site ? (
                <a
                  className="btn btn-primary publish-open"
                  aria-disabled={needsChoice}
                  href={needsChoice ? undefined : site.compose}
                  target="_blank"
                  rel="noopener noreferrer"
                  onClick={needsChoice ? undefined : copyAndOpen}
                >
                  {caption ? t("复制并打开创作页") : t("打开创作页")} <ArrowUpRight size={17} aria-hidden />
                </a>
              ) : (
                <CopyButton text={plainText(draft)} label={t("复制文案")} className="btn btn-primary publish-open" />
              )}
              {copyFailed && (
                <p className="set-note alert-text" role="alert">
                  {t("复制失败，请允许访问剪贴板后重试。")}
                </p>
              )}
              <div className="publish-alt">
                {!opened && (
                  <button type="button" onClick={onAgent}>
                    <Bot size={17} aria-hidden />
                    {t("交给 Agent 发布")}
                  </button>
                )}
                <button type="button" onClick={() => setMarking(true)}>
                  {t("我已在平台发布")}
                  <ChevronRight size={15} aria-hidden />
                </button>
              </div>
            </div>
          </>
        )}
      </div>
    </Sheet>
  );
}
