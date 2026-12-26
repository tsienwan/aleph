import { Trash2 } from "lucide-react";
import { useState } from "react";
import { send, useGet } from "../../api";
import { Sheet, ask, toast } from "../../components/Sheet";
import { t } from "../../i18n";
import { Danger, ErrorLine, FormActions, Status } from "./parts";

// MetaPane 是“联网查封面和简介”的设置：TMDB 要所有者自己的 API 密钥，Bangumi 和 Open Library 不用。
export function MetaPane({ onSaved }: { onSaved: () => void }) {
  const loaded = useGet<{ tmdb: boolean }>("/settings/meta");
  const [saved, setSaved] = useState<boolean | null>(null);
  const has = saved ?? loaded.data?.tmdb ?? null;
  const [editing, setEditing] = useState(false);
  const [key, setKey] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const put = async (value: string, fail: (msg: string) => void = setError) => {
    setBusy(true);
    setError(null);
    try {
      setSaved(
        (await send<{ tmdb: boolean }>("PUT", "/settings/meta", { tmdb_key: value }))
          .tmdb,
      );
      setEditing(false);
      setKey("");
      onSaved();
    } catch (err) {
      fail((err as Error).message);
    } finally {
      setBusy(false);
    }
  };
  if (has === null) return null;
  return (
    <>
      <div className="set-group">
        <div className="set-row">
          <span className="row-text">
            <strong>TMDB</strong>
            <span>{t("电影和剧集")}</span>
          </span>
          <Status ok={has}>{has ? t("已填密钥") : t("没填密钥")}</Status>
          <button type="button" className="btn btn-soft btn-sm" onClick={() => (setKey(""), setError(null), setEditing(true))}>
            {has ? t("换密钥") : t("填密钥")}
          </button>
        </div>
        <div className="set-row">
          <span className="row-text">
            <strong>Bangumi</strong>
            <span>{t("动画、漫画和书")}</span>
          </span>
          <Status ok>{t("不用密钥")}</Status>
        </div>
        <div className="set-row">
          <span className="row-text">
            <strong>Open Library</strong>
            <span>{t("外文书")}</span>
          </span>
          <Status ok>{t("不用密钥")}</Status>
        </div>
      </div>
      <p className="set-foot">
        {t(
          "选定的封面和简介存在 Aleph 这边；令牌能写时，封面还会存一份到 Lumibox 里作品旁边（视频文件旁边叫“文件名-poster.jpg”，剧集文件夹里叫“poster.jpg”），以后不用再联网下载，别的播放器也认。已有的图不会被覆盖。",
        )}
      </p>
      {has && (
        <Danger
          title={t("TMDB 密钥")}
          hint={t("删除密钥后，已获取的封面和简介会保留。")}
          icon={Trash2}
          action={t("删除")}
          disabled={busy}
          onClick={async () => (await ask(t("删掉 TMDB 密钥？已经查好的封面和简介还在。"), t("删除"), { danger: true })) && put("", toast.error)}
        />
      )}
      {editing && (
        <Sheet title={t("TMDB 密钥")} keep onClose={() => setEditing(false)}>
        <form
          className="set-form"
          onSubmit={(e) => {
            e.preventDefault();
            put(key);
          }}
        >
          <label className="field">
            <span>{t("TMDB 的 API 密钥或读取令牌")}</span>
            <input
              type="password"
              required
              autoFocus
              autoComplete="off"
              spellCheck={false}
              value={key}
              onChange={(e) => setKey(e.target.value)}
            />
          </label>
          <p className="set-note">
            {t(
              "在 TMDB 网站上登录后，到账户设置的 API 页面申请。保存前会先用它访问一次 TMDB；密钥加密保存在 Aleph 的后端，浏览器之后拿不到它。",
            )}
          </p>
          <ErrorLine error={error} />
          <FormActions
            busy={busy}
            busyLabel={t("正在检查…")}
            label={t("保存")}
            onCancel={() => setEditing(false)}
          />
        </form>
        </Sheet>
      )}
    </>
  );
}

// ---------- Hostower ----------
