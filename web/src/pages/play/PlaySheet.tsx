import { useEffect, useState } from "react";
import { ChevronRight, Undo2, X } from "lucide-react";
import { Sheet, toast } from "../../components/Sheet";
import { useMedia } from "../../components/ui";
import { wholeDuration } from "../../compatibility";
import { clock } from "../../gestures";
import { k, t } from "../../i18n";
import { MAX_INTRO, MAX_OUTRO, MAX_SHIFT } from "../../playback";
import { usePlayer } from "../../player";
import type { Tweak } from "../../api";
import { Label } from "../settings/parts";
import { SleepRow, StepRow, Stepper } from "./parts";

// useClock 跟着视频报告放到哪了（整秒）。
function useClock(video: HTMLVideoElement, start: number): number {
  const [at, setAt] = useState(() => Math.floor(video.currentTime + start));
  useEffect(() => {
    const on = () => setAt(Math.floor(video.currentTime + start));
    on();
    video.addEventListener("timeupdate", on);
    return () => video.removeEventListener("timeupdate", on);
  }, [video, start]);
  return at;
}

// SkipRow 是片头或片尾的一行：现在设的是多少，一个按钮用正在放的位置，设过的可以清掉。
function SkipRow({ name, value, at, ok, onSet }: { name: string; value: string; at: number; ok: boolean; onSet: (on: boolean) => void }) {
  return (
    <div className="set-row skip-row">
      <span className="row-text">
        <strong>{name}</strong>
        <span>{value || t("没有设")}</span>
      </span>
      <span className="stepper skip-acts">
        {value && (
          <button type="button" className="icon-btn" onClick={() => onSet(false)} aria-label={t("清掉")} title={t("清掉")}>
            <X size={17} strokeWidth={2} aria-hidden />
          </button>
        )}
        <button type="button" className="btn btn-soft" disabled={!ok} onClick={() => onSet(true)}>
          {t("用现在的位置 {at}", { at: clock(at) })}
        </button>
      </span>
    </div>
  );
}

// PlaySheet 是播放页的“播放设置”：定时停止、片头片尾、字幕大小和时间。倍速和选字幕在播放条上，这里不再放一份。
export function PlaySheet({ multi, onKeys, onClose }: { multi: boolean; onKeys: () => void; onClose: () => void }) {
  const { video, now, sleep, setSleep, sub, cue, setCue, tweak, setTweak, remux } = usePlayer();
  const start = remux?.start ?? 0;
  const current = useClock(video, start);
  const at = remux && !remux.live && remux.state !== "done" ? 0 : current;
  const mouse = useMedia("(hover: hover) and (pointer: fine)");
  const dur = wholeDuration(video.duration, remux);
  const save = (p: Partial<Tweak>) => setTweak({ ...tweak, ...p }).catch((e: Error) => toast.error(e.message));
  const shift = (d: number) => save({ sub: Math.min(MAX_SHIFT, Math.max(-MAX_SHIFT, Math.round((tweak.sub + d) * 10) / 10)) });
  return (
    <Sheet title={t("播放设置")} onClose={onClose}>
      <div className="sheet-set">
        <div className="set-group">
          <SleepRow value={sleep} end={multi} hint={t("停之前声音会慢慢变小")} onPick={setSleep} />
          {/* 只有接着鼠标键盘的才显示 */}
          {mouse && (
            <button type="button" className="set-row set-row-btn" onClick={onKeys}>
              <span className="row-text">
                <strong>{t("键盘快捷键")}</strong>
              </span>
              <kbd className="key">?</kbd>
              <ChevronRight size={18} className="set-chev" aria-hidden />
            </button>
          )}
        </div>
        {multi && (
          <>
            <Label>{t("跳过片头片尾")}</Label>
            <div className="set-group">
              <SkipRow name={t("片头")} value={tweak.intro ? t("跳过开头 {n}", { n: clock(tweak.intro) }) : ""} at={at} ok={at >= 1 && at <= MAX_INTRO} onSet={(on) => save({ intro: on ? at : 0 })} />
              <SkipRow
                name={t("片尾")}
                value={tweak.outro ? t("跳过最后 {n}", { n: clock(tweak.outro) }) : ""}
                at={at}
                ok={dur > 0 && dur - at >= 1 && dur - at <= MAX_OUTRO && at > dur / 2}
                onSet={(on) => save({ outro: on ? Math.round(dur - at) : 0 })}
              />
            </div>
            <p className="set-foot">{t("一部剧设一次就行：放到片头刚结束、片尾刚开始的地方，点“用现在的位置”。以后每一集开头自动跳过，到了片尾就放下一集。")}</p>
          </>
        )}
        {sub && (
          <>
            <Label>{t("字幕")}</Label>
            <div className="set-group">
              <Stepper title={t("大小")} values={[t("小"), t("标准"), t("大"), t("特大")]} at={cue} onStep={setCue} />
              <StepRow
                title={t("时间")}
                less={t("字幕早半秒")}
                more={t("字幕晚半秒")}
                now={tweak.sub === 0 ? t("不挪") : tweak.sub > 0 ? t("晚 {n} 秒", { n: tweak.sub }) : t("早 {n} 秒", { n: -tweak.sub })}
                canLess={tweak.sub > -MAX_SHIFT}
                canMore={tweak.sub < MAX_SHIFT}
                onStep={(d) => shift(d / 2)}
              >
                <button type="button" className={tweak.sub ? "icon-btn" : "icon-btn step-none"} onClick={() => save({ sub: 0 })} aria-label={t("复原")} title={t("复原")}>
                  <Undo2 size={17} strokeWidth={2} aria-hidden />
                </button>
              </StepRow>
            </div>
            <p className="set-foot">{now?.kind === "file" ? t("字幕时间只调整本次播放。") : t("字幕比声音早出来就往晚挪，晚出来就往早挪。这部剧的每一集都用。")}</p>
          </>
        )}
      </div>
    </Sheet>
  );
}

const KEYS: [string[], string][] = [
  [["空格", "K"], k("播放或暂停")],
  [["J", "L"], k("快退、快进 10 秒")],
  [["←", "→"], k("快退、快进 5 秒")],
  [["0", "9"], k("跳到总长的 0% 到 90%")],
  [["<", ">"], k("放慢、加快")],
  [["Shift", "N"], k("下一集")],
  [["Shift", "P"], k("上一集")],
  [["F"], k("全屏")],
  [["I"], k("画中画")],
  [["C"], k("打开或关上字幕")],
  [["M"], k("静音")],
  [["?"], k("看这张表")],
];

// KeysSheet 列出播放页的快捷键，按 ? 打开。
export function KeysSheet({ onClose }: { onClose: () => void }) {
  return (
    <Sheet title={t("键盘快捷键")} onClose={onClose}>
      <dl className="keys">
        {KEYS.map(([keys, what]) => (
          <div key={what}>
            <dt>{t(what)}</dt>
            <dd>
              {keys.map((x) => (
                <kbd key={x}>{x === "空格" ? t("空格") : x}</kbd>
              ))}
            </dd>
          </div>
        ))}
      </dl>
    </Sheet>
  );
}
