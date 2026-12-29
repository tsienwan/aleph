import { ChevronRight, HardDrive, LoaderCircle } from "lucide-react";
import { useState } from "react";
import { send, useGet } from "../../api";
import { Sheet, toast } from "../../components/Sheet";
import { t, tError } from "../../i18n";
import { Label } from "./parts";

interface Limits {
  enabled: boolean;
  default_gib: number;
  override_gib: number;
  max_gib: number;
  free_bytes?: number;
}

const path = "/settings/video-cache";
export function VideoCache() {
  const [rev, setRev] = useState(0);
  const [input, setInput] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const { data, error } = useGet<Limits>(path, rev);
  const current = data?.override_gib || data?.default_gib;
  const amount = Number(input);
  const valid = data && Number.isInteger(amount) && amount >= 1 && (amount <= data.max_gib || amount === data.default_gib);
  const save = async (gib: number) => {
    if (!data?.enabled || busy) return;
    setBusy(true);
    try {
      await send("PUT", path, { override_gib: gib });
      setInput(null);
      setRev((n) => n + 1);
      toast.ok(t("已保存"));
    } catch (e) {
      toast.error((e as Error).message);
    } finally {
      setBusy(false);
    }
  };
  return (
    <>
      <Label>{t("服务器缓存")}</Label>
      <div className="set-group">
        <button
          type="button"
          className="set-row set-row-btn"
          aria-haspopup="dialog"
          disabled={!data?.enabled && !error}
          onClick={() => (error ? setRev((n) => n + 1) : setInput(String(current)))}
        >
          <span className="row-text">
            <strong>{t("视频转换缓存")}</strong>
            {error ? (
              <span>{error}</span>
            ) : data && !data.enabled ? (
              <span>{t("已关闭（启动参数 -remux-cache-gb 0）")}</span>
            ) : (
              data?.free_bytes !== undefined && (
                <span>
                  {t("磁盘剩余")} · {(data.free_bytes / 2 ** 30).toFixed(1)} GiB
                </span>
              )
            )}
          </span>
          {error
            ? t("重试")
            : data?.enabled && (
                <>
                  <span>{current} GiB</span>
                  <ChevronRight className="set-chev" size={18} aria-hidden />
                </>
              )}
        </button>
      </div>
      {data?.enabled && input !== null && (
        <Sheet
          title={t("视频转换缓存")}
          narrow
          icon={<HardDrive />}
          onClose={() => {
            if (!busy) setInput(null);
          }}
        >
          <form
            className="set-form"
            onSubmit={(e) => {
              e.preventDefault();
              if (valid) void save(amount === data.default_gib ? 0 : amount);
            }}
          >
            <label className="field">
              <span>{t("闲置缓存上限")} · GiB</span>
              <input
                type="number"
                min={1}
                max={Math.max(data.max_gib, data.default_gib)}
                step={1}
                inputMode="numeric"
                value={input}
                disabled={busy}
                onChange={(e) => setInput(e.target.value)}
              />
            </label>
            <div className="cache-choices">
              {[3, 5, 10, 20].map((n) => (
                <button className="btn btn-soft" key={n} type="button" disabled={busy} aria-pressed={amount === n} onClick={() => setInput(String(n))}>
                  {n} GiB
                </button>
              ))}
            </div>
            {!valid && (
              <p className="set-note alert-text" role="alert">
                {tError("bad_cache_limit", "请输入 1 到 1024 之间的整数。")}
              </p>
            )}
            <p className="set-note">{t("调小后会清理闲置的转换文件。播放和转换中的视频可临时超出上限，原文件不受影响。")}</p>
            <button type="button" className="link cache-default" disabled={busy} onClick={() => setInput(String(data.default_gib))}>
              {t("恢复默认值 · {n} GiB", { n: data.default_gib })}
            </button>
            <div className="sheet-actions">
              <button className="btn btn-soft" type="button" onClick={() => setInput(null)} disabled={busy}>
                {t("取消")}
              </button>
              <button
                className="btn btn-primary"
                type="submit"
                disabled={busy || !valid || (amount === current && !(data.override_gib && amount === data.default_gib))}
              >
                {busy && <LoaderCircle size={16} className="spin" aria-hidden />}
                {t("保存")}
              </button>
            </div>
          </form>
        </Sheet>
      )}
    </>
  );
}
