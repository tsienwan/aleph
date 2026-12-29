import { Check, ChevronRight, Cloud, Download, FileVideo, ImageIcon, LoaderCircle, Plus, Send, X } from "lucide-react";
import { useEffect, useRef, useState, type ReactNode } from "react";
import type { CreatorAccount } from "../../creatorSites";
import { platformName, type Draft, videoPlatform } from "../../draft";
import { humanSize } from "../../files";
import { t } from "../../i18n";
import {
  assetURL,
  startJob,
  viewJob,
  type CreatorDrive,
  type Capabilities,
  type AvailableMedia,
  type PublishAsset,
  type Transport,
} from "../../publication";
import { MediaPreview } from "./MediaPreview";
import { CreatorBrowser } from "./CreatorBrowser";

import { CreatorPicker } from "./CreatorPicker";
import { fromDevice, supported, valid, video } from "./creatorMedia";

function AssetPreview({ item }: { item: PublishAsset }) {
  const canvas = useRef<HTMLCanvasElement>(null);
  const [failed, setFailed] = useState(() => new Set<string>());
  useEffect(() => {
    if (!item.file || video(item)) return;
    let live = true;
    void createImageBitmap(item.file, { resizeWidth: 180, resizeQuality: "medium" })
      .then((img) => {
        const c = canvas.current;
        if (live && c) {
          const k = Math.min(c.width / img.width, c.height / img.height),
            w = k * img.width,
            h = k * img.height;
          c.getContext("2d")?.drawImage(img, (c.width - w) / 2, (c.height - h) / 2, w, h);
        }
        img.close();
      })
      .catch(() => {});
    return () => {
      live = false;
    };
  }, [item]);
  if (video(item)) return <FileVideo size={26} aria-hidden />;
  if (item.file) return <canvas width={180} height={180} ref={canvas} aria-label={item.name} />;
  // 网盘选图先读缩略图。大图缺少缩略图时，等用户点开才取原文件。
  const thumb = item.cloud && item.thumb;
  const src = thumb && !failed.has(thumb) ? thumb : item.cloud && item.size > 512 * 1024 ? "" : assetURL(item);
  return src && !failed.has(src) ? (
    <img alt={item.name} src={src} onError={() => setFailed((urls) => new Set(urls).add(src))} />
  ) : (
    <ImageIcon size={26} aria-hidden />
  );
}

export function Assets({
  drive,
  media: { files, error },
  manual = false,
  items,
  change,
}: {
  drive?: CreatorDrive | null;
  media: AvailableMedia;
  manual?: boolean;
  items: PublishAsset[];
  change: (v: PublishAsset[]) => void;
}) {
  const input = useRef<HTMLInputElement>(null);
  const [invalid, setInvalid] = useState(false);
  const [browse, setBrowse] = useState(false);
  const [view, setView] = useState<number | null>(null);
  const candidates = files.filter((f) => valid([f]));
  const full = items.length === 9 || items.some(video);
  const apply = (next: PublishAsset[]) => {
    setInvalid(!valid(next));
    if (valid(next)) change(next);
  };
  return (
    <div className="creator-assets">
      <div className="publish-line">
        <strong>
          {t("发布素材")}
          {!!items.length && <span className="creator-count">{items.length}</span>}
        </strong>
        <div className="creator-import">
          <button type="button" className="link" onClick={() => input.current?.click()} aria-label={t("从本机选择")} disabled={full}>
            <Plus size={16} />
            {drive ? t("本机") : t("从本机选择")}
          </button>
          {drive && (
            <button type="button" className="link" aria-label={t("从 Lumibox 选择")} disabled={full} onClick={() => setBrowse(true)}>
              <Cloud size={16} />
              Lumibox
            </button>
          )}
        </div>
        {drive && browse && (
          <CreatorPicker
            drive={drive}
            pick={{
              kind: "publish",
              existing: items,
              choose: (files) => {
                apply([...items, ...files]);
                setBrowse(false);
              },
            }}
            onClose={() => setBrowse(false)}
          />
        )}
        <input
          hidden
          type="file"
          ref={input}
          multiple
          accept={supported.join(",")}
          onChange={(ev) => {
            const files = Array.from(ev.currentTarget.files ?? [], fromDevice);
            ev.currentTarget.value = "";
            if (files.length) apply([...items, ...files]);
          }}
        />
      </div>
      {items.length > 0 && (
        <div className="creator-selection">
          {items.map((item, i) => (
            <div className="selected-media" key={i + "-" + item.name}>
              <button
                type="button"
                className="creator-preview"
                aria-label={t("预览{file}", { file: item.name })}
                aria-haspopup="dialog"
                onClick={() => setView(i)}
              >
                <AssetPreview item={item} />
                <span>
                  <strong className="ellipsis" dir="auto">
                    {item.name}
                  </strong>
                  <small>
                    {items.length > 1 && i + 1 + " / " + items.length + " · "}
                    {humanSize(item.size)}
                  </small>
                </span>
              </button>
              {manual && !item.file && (
                <a className="icon-btn" href={assetURL(item)} download={item.name} aria-label={t("下载") + " · " + item.name}>
                  <Download size={16} aria-hidden />
                </a>
              )}
              <button
                type="button"
                className="icon-btn"
                aria-label={t("移除{file}", { file: item.name })}
                onClick={() => apply(items.filter((_, n) => n !== i))}
              >
                <X size={15} />
              </button>
            </div>
          ))}
        </div>
      )}
      {!!candidates.length && (
        <details className="creator-existing">
          <summary>
            <ChevronRight size={15} aria-hidden />
            <span>{t("原对话的图片和视频")}</span>
            <small>{candidates.length}</small>
          </summary>
          <div>
            {candidates.map((m) => {
              const selected = items.some((a) => a.id === m.id);
              return (
                <button
                  type="button"
                  aria-pressed={selected}
                  disabled={!selected && !valid([...items, m])}
                  className="publish-file"
                  key={m.id}
                  onClick={() => apply(selected ? items.filter((a) => a.id !== m.id) : [...items, m])}
                >
                  {selected ? <Check size={16} /> : video(m) ? <FileVideo size={16} /> : <ImageIcon size={16} />}
                  <span dir="auto" className="ellipsis">
                    {m.name}
                  </span>
                  <small>{humanSize(m.size)}</small>
                </button>
              );
            })}
          </div>
        </details>
      )}
      {view !== null && <MediaPreview items={items} index={view} move={setView} close={() => setView(null)} />}
      {error && <p className="set-note">{t("无法读取原对话的素材。")}</p>}
      {(!items.length || invalid) && (
        <p className={"set-note" + (invalid ? " alert-text" : "")} role={invalid ? "alert" : undefined}>
          {t("按选择顺序上传，最多 9 张图片（每张 20 MiB）或 1 段视频（512 MiB）。")}
        </p>
      )}
    </div>
  );
}

export function AutoPublish({
  archive,
  pick,
  target,
  needsChoice,
  onBound,
  capabilities,
  profilesError,
  draft,
  done,
  provider,
  media,
  assets,
  setAssets,
  caption,
  setCaption,
  working,
}: {
  pick: ReactNode;
  archive: ReactNode;
  target?: CreatorAccount;
  needsChoice: boolean;
  onBound: (a: CreatorAccount) => void;
  capabilities: Capabilities | null;
  profilesError: string | null;
  draft: Draft;
  done: (d: Draft) => void;
  provider: Transport;
  media: AvailableMedia;
  assets: PublishAsset[];
  setAssets: (next: PublishAsset[]) => void;
  caption: string;
  setCaption: (v: string) => void;
  working: (v: boolean) => void;
}) {
  const [account, setAccount] = useState("");
  const [progress, setProgress] = useState<number | null>(null);
  const [error, setError] = useState("");
  const lock = useRef(false);
  const allowed = !!account && !!capabilities && !needsChoice && (!target || target.identity === account);
  const submit = async () => {
    if (lock.current || !allowed || !assets.length) return;
    lock.current = true;
    working(true);
    setError("");
    setProgress(0);
    try {
      done(await startJob(draft, provider, account, caption, assets, setProgress, target));
    } catch (e) {
      const latest = await viewJob(draft.id).catch(() => null);
      if (latest && latest.draft.ver !== draft.ver) done(latest.draft);
      else setError((e as Error).message);
    } finally {
      setProgress(null);
      working(false);
      lock.current = false;
    }
  };
  const sending = progress !== null;
  return (
    <>
      <fieldset className="creator-review" disabled={sending}>
        {pick}
        {profilesError ? (
          <p role="alert" className="form-error">
            {profilesError}
          </p>
        ) : (
          !needsChoice &&
          capabilities && (
            <CreatorBrowser
              capabilities={capabilities}
              target={target}
              onBound={onBound}
              platform={draft.platform}
              provider={provider}
              onAccount={setAccount}
              disabled={sending}
            />
          )
        )}
        <div className="creator-composer">
          {draft.title && (
            <strong className="publish-name" dir="auto">
              {draft.title}
            </strong>
          )}
          <textarea
            aria-label={t("实际发布内容")}
            value={caption}
            onChange={(e) => setCaption(e.target.value)}
            rows={3}
            maxLength={4000}
            placeholder={videoPlatform(draft.platform) ? t("填写视频简介，不会自动带入脚本") : t("正文")}
          />
        </div>
        <Assets drive={capabilities?.drive} media={media} items={assets} change={setAssets} />
        {archive}
        {error && (
          <p className="form-error" role="alert">
            {error}
          </p>
        )}
      </fieldset>
      <div className="creator-confirm">
        <p className="set-note">{provider === "vps" ? t("确认后自动提交，遇到平台验证时会暂停。") : t("提交期间请保持 Aleph 和创作页打开。")}</p>
        <button
          type="button"
          className="btn btn-primary publish-open"
          disabled={!allowed || !assets.length || sending || !(draft.title.trim() || caption.trim())}
          onClick={() => void submit()}
        >
          {sending ? (
            <>
              <LoaderCircle size={18} className="spin" />
              {progress ? t("上传中 {n}%", { n: progress }) : t("正在准备…")}
            </>
          ) : (
            <>
              <Send size={17} />
              {t("确认发布到{platform}", { platform: platformName(draft.platform) })}
            </>
          )}
        </button>
      </div>
    </>
  );
}
