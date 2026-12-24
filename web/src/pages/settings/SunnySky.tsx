import { ChevronRight, CloudSun, MapPin } from "lucide-react";
import { useState } from "react";
import { get, send, useGet } from "../../api";
import { skyLine, weatherChanged } from "../../companion/weather";
import type { WeatherData } from "../../companion/weather";
import { Sheet, toast } from "../../components/Sheet";
import { t } from "../../i18n";
import { ErrorLine, FormActions, Label, Tile } from "./parts";

interface Place {
  name: string;
  area: string;
  lat: number;
  lon: number;
}

// SunnySky 选她看哪里的天气：搜地名，从结果里挑一个。不用浏览器的定位，你说哪里就是哪里。
// show 为假是上面那一段还没读到：先读着，等它一起画。
export function SunnySky({ show }: { show: boolean }) {
  const loaded = useGet<WeatherData>("/weather", 0, true);
  const [saved, setSaved] = useState<WeatherData | null>(null);
  const now = saved ?? loaded.data;
  const [open, setOpen] = useState(false);
  const [q, setQ] = useState("");
  const [found, setFound] = useState<Place[] | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const run = async (f: () => Promise<void>, fail: (msg: string) => void = setError) => {
    setBusy(true);
    setError(null);
    try {
      await f();
    } catch (e) {
      fail((e as Error).message);
    } finally {
      setBusy(false);
    }
  };
  const put = (p: { place: string; lat?: number; lon?: number }, fail?: (msg: string) => void) =>
    run(async () => {
      setSaved(await send<WeatherData>("PUT", "/settings/weather", p));
      setOpen(false);
      setFound(null);
      setQ("");
      window.dispatchEvent(new Event(weatherChanged));
    }, fail);
  if (!now || !show) return null;
  const on = now.state !== "off";
  return (
    <>
      <Label>{t("天气")}</Label>
          <div className="set-group">
            <button type="button" className="set-row set-row-btn" onClick={() => (setError(null), setFound(null), setOpen(true))}>
              <Tile icon={CloudSun} />
              <span className="row-text">
                <strong>{on ? now.place : t("选一个地方看天气")}</strong>
                <span>{now.sky ? skyLine(now.sky) : on ? t("暂时查不到天气") : t("下雨、降温的时候，角色会提一句")}</span>
              </span>
              <ChevronRight size={18} aria-hidden className="set-chev" />
            </button>
            {on && (
              <button type="button" className="set-row set-row-btn set-danger" disabled={busy || (!saved && !loaded.read)} onClick={() => put({ place: "" }, toast.error)}>
                <span className="row-text">
                  <strong>{t("不看天气了")}</strong>
                </span>
              </button>
            )}
          </div>
      <ErrorLine error={saved ? null : loaded.error} />
      {open && (
        <Sheet title={t("看哪里的天气")} keep onClose={() => setOpen(false)}>
        <form
          className="set-form"
          onSubmit={(e) => {
            e.preventDefault();
            run(async () => setFound((await get<{ places: Place[] }>(`/weather/places?q=${encodeURIComponent(q.trim())}&lang=${encodeURIComponent(document.documentElement.lang)}`)).places));
          }}
        >
          <label className="field">
            <span>{t("城市或地区的名字")}</span>
            <input required autoFocus autoComplete="off" maxLength={100} value={q} onChange={(e) => setQ(e.target.value)} />
          </label>
          <p className="set-note">{t("地名和大概的位置（精确到一公里左右）会发给 Open-Meteo 查天气，不用注册。角色只知道天气怎么样，不知道你在哪。")}</p>
          <ErrorLine error={error} />
          <FormActions busy={busy} busyLabel={t("正在找…")} label={t("找一找")} onCancel={() => setOpen(false)} />
          {found && found.length === 0 && <p className="set-note">{t("没有找到这个地方，换个写法试试。")}</p>}
          {found && found.length > 0 && (
            <div className="set-group">
              {found.map((p) => (
                <button key={`${p.lat},${p.lon}`} type="button" className="set-row set-row-btn" disabled={busy} onClick={() => put({ place: p.name, lat: p.lat, lon: p.lon })}>
                  <Tile icon={MapPin} />
                  <span className="row-text">
                    <strong>{p.name}</strong>
                    <span>{p.area}</span>
                  </span>
                  <ChevronRight size={18} aria-hidden className="set-chev" />
                </button>
              ))}
            </div>
          )}
        </form>
        </Sheet>
      )}
    </>
  );
}
