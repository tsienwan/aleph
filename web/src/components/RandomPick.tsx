import { useEffect, useRef, useState } from "react";
import { useNavigate } from "react-router-dom";
import { Dices, Info, Play } from "lucide-react";
import { get } from "../api";
import type { Item, MediaKind } from "../api";
import { haptic } from "../haptics";
import { k, t } from "../i18n";
import { Cover, WideCover, detailPath, playPath } from "./Cover";
import { Sheet } from "./Sheet";

// 随便挑一部：不知道看什么的时候，从媒体库里抽一部没看过的。首页、媒体页和快速打开都能叫它出来，弹窗只挂一个。
const event = "aleph:random";
export const openRandom = (kind?: MediaKind) => window.dispatchEvent(new CustomEvent(event, { detail: kind }));

const startAction = { video: k("播放"), comic: k("开始看"), novel: k("开始读") } as const;
const kindName = { video: k("视频"), comic: k("漫画"), novel: k("小说") } as const;

interface Picked {
  item: Item | null;
  fresh: boolean; // 还没看过的
}

export function RandomPick() {
  const [ask, setAsk] = useState<{ kind?: MediaKind } | null>(null);
  useEffect(() => {
    const open = (e: Event) => setAsk({ kind: (e as CustomEvent<MediaKind | undefined>).detail });
    window.addEventListener(event, open);
    return () => window.removeEventListener(event, open);
  }, []);
  return ask && <PickSheet kind={ask.kind} onClose={() => setAsk(null)} />;
}

function PickSheet({ kind, onClose }: { kind?: MediaKind; onClose: () => void }) {
  const [got, setGot] = useState<Picked | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const seen = useRef<string[]>([]); // 这一次抽到过的，不重复
  const navigate = useNavigate();

  const pick = async () => {
    setBusy(true);
    setError(null);
    const q = new URLSearchParams(kind ? { kind } : {});
    seen.current.forEach((x) => q.append("not", x));
    try {
      let r = await get<Picked>(`/random?${q}`);
      if (!r.item && seen.current.length > 0) {
        // 抽完一轮了，从头再来；只要不是只有一部，就不会紧接着又是它
        const last = seen.current.at(-1)!;
        seen.current = [];
        const base = kind ? `/random?kind=${kind}` : "/random";
        r = await get<Picked>(`${base}${kind ? "&" : "?"}not=${encodeURIComponent(last)}`);
        if (!r.item) r = await get<Picked>(base);
      }
      if (r.item) seen.current = [...seen.current, `${r.item.kind}/${r.item.id}`].slice(-40);
      setGot(r);
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setBusy(false);
    }
  };
  useEffect(() => {
    void pick();
    // 打开时抽一次
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const it = got?.item;
  const go = (to: string) => {
    onClose();
    navigate(to);
  };
  return (
    <Sheet title={t("随便挑一部")} onClose={onClose}>
      <div className={busy ? "luck luck-busy" : "luck"} aria-live="polite">
        {it ? (
          <div className="luck-card" key={`${it.kind}/${it.dir}/${it.id}`}>
            {it.kind === "video" ? <WideCover item={{ ...it, progress: 0 }} eager /> : <Cover item={{ ...it, progress: 0 }} />}
            <strong className="luck-title">{it.title}</strong>
            <span className="luck-sub">{[t(kindName[it.kind]), got.fresh ? t("还没看过") : t("看过了，可以再看一遍")].join(" · ")}</span>
          </div>
        ) : (
          <div className="luck-card">
            <div className="wide luck-none" aria-hidden>
              <Dices size={34} strokeWidth={1.4} />
            </div>
            <strong className="luck-title">{error ? t("没抽到") : got ? t("媒体库里还没有东西") : t("正在抽…")}</strong>
            <span className="luck-sub">{error ?? (got ? t("先在设置里选好视频、漫画或小说的目录。") : "\u00a0")}</span>
          </div>
        )}
      </div>
      <div className="luck-acts">
        <button
          type="button"
          className="btn btn-soft"
          disabled={busy || (!!got && !it)}
          onClick={() => {
            haptic("tap");
            void pick();
          }}
        >
          <Dices size={18} strokeWidth={1.8} aria-hidden />
          {t("换一个")}
        </button>
        <button type="button" className="btn btn-soft" disabled={!it} onClick={() => it && go(detailPath(it))}>
          <Info size={18} strokeWidth={1.8} aria-hidden />
          {t("详情")}
        </button>
        <button type="button" className="btn btn-primary" disabled={!it} onClick={() => it && go(playPath(it))}>
          <Play size={16} fill="currentColor" strokeWidth={0} aria-hidden />
          {t(startAction[it?.kind ?? kind ?? "video"])}
        </button>
      </div>
    </Sheet>
  );
}
