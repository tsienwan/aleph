import { useEffect, useState } from "react";
import { Keyboard, Minus, Plus } from "lucide-react";
import { Sheet, toast } from "../../components/Sheet";
import { Segments, useMedia } from "../../components/ui";
import { clock } from "../../gestures";
import { k, t } from "../../i18n";
import { MAX_INTRO, MAX_OUTRO, MAX_SHIFT, SLEEPS } from "../../playback";
import { usePlayer } from "../../player";
import type { Tweak } from "../../api";

// useClock 跟着视频报告放到哪了（整秒）。
function useClock(video: HTMLVideoElement): number {
  const [at, setAt] = useState(() => Math.floor(video.currentTime));
  useEffect(() => {
    const on = () => setAt(Math.floor(video.currentTime));
    video.addEventListener("timeupdate", on);
    return () => video.removeEventListener("timeupdate", on);
  }, [video]);
  return at;
}

// SkipRow 是片头或片尾的一行：现在设的是多少，一个按钮用正在放的位置，设过的可以清掉。
function SkipRow({ name, value, at, ok, onSet }: { name: string; value: string; at: number; ok: boolean; onSet: (on: boolean) => void }) {
  return (
    <div className="skip-row">
      <span className="skip-name">
        <strong>{name}</strong>
        <small>{value || t("没有设")}</small>
      </span>
      {value && (
        <button type="button" className="btn btn-soft" onClick={() => onSet(false)}>
          {t("清掉")}
        </button>
      )}
      <button type="button" className="btn btn-soft" disabled={!ok} onClick={() => onSet(true)}>
        {t("用现在的位置 {at}", { at: clock(at) })}
      </button>
    </div>
  );
}

// PlaySheet 是播放页的“播放设置”：定时停止、片头片尾、字幕大小和时间。
export function PlaySheet({ multi, onKeys, onClose }: { multi: boolean; onKeys: () => void; onClose: () => void }) {
  const { video, sleep, setSleep, sub, cue, setCue, tweak, setTweak } = usePlayer();
  const at = useClock(video);
  const mouse = useMedia("(hover: hover) and (pointer: fine)");
  const dur = video.duration || 0;
  const save = (p: Partial<Tweak>) => setTweak({ ...tweak, ...p }).catch((e: Error) => toast.error(e.message));
  const shift = (d: number) => save({ sub: Math.min(MAX_SHIFT, Math.max(-MAX_SHIFT, Math.round((tweak.sub + d) * 10) / 10)) });
  const [picked, setPicked] = useState(() => (sleep === "end" ? "end" : sleep ? "" : "off")); // 定时停止刚选了哪个；倒计时走着的时候不高亮哪一个
  const left = sleep && sleep !== "end" ? Math.max(1, Math.ceil((sleep.at - Date.now()) / 60000)) : 0;
  return (
    <Sheet title={t("播放设置")} onClose={onClose}>
      <div className="reader-field">
        <h4>{t("定时停止")}</h4>
        <Segments<string>
          value={sleep === "end" ? "end" : sleep ? picked : "off"}
          options={[
            { key: "off", label: t("不停") },
            ...(multi ? [{ key: "end", label: t("放完这一集") }] : []),
            ...SLEEPS.map((n) => ({ key: String(n), label: t("{n} 分钟", { n }) })),
          ]}
          onChange={(v) => {
            setPicked(v);
            setSleep(v === "off" ? null : v === "end" ? "end" : { at: Date.now() + Number(v) * 60000 });
          }}
        />
        {left > 0 && <p className="form-hint">{t("还有 {n} 分钟停下，停之前声音会慢慢变小。", { n: left })}</p>}
      </div>
      {multi && (
        <div className="reader-field">
          <h4>{t("跳过片头片尾")}</h4>
          <SkipRow name={t("片头")} value={tweak.intro ? t("跳过开头 {n}", { n: clock(tweak.intro) }) : ""} at={at} ok={at >= 1 && at <= MAX_INTRO} onSet={(on) => save({ intro: on ? at : 0 })} />
          <SkipRow
            name={t("片尾")}
            value={tweak.outro ? t("跳过最后 {n}", { n: clock(tweak.outro) }) : ""}
            at={at}
            ok={dur > 0 && dur - at >= 1 && dur - at <= MAX_OUTRO && at > dur / 2}
            onSet={(on) => save({ outro: on ? Math.round(dur - at) : 0 })}
          />
          <p className="form-hint">{t("一部剧设一次就行：放到片头刚结束、片尾刚开始的地方，点“用现在的位置”。以后每一集开头自动跳过，到了片尾就放下一集。")}</p>
        </div>
      )}
      {sub && (
        <>
          <div className="reader-field">
            <h4>{t("字幕大小")}</h4>
            <Segments<string> value={String(cue)} options={[t("小"), t("标准"), t("大"), t("特大")].map((label, i) => ({ key: String(i), label }))} onChange={(v) => setCue(Number(v))} />
          </div>
          <div className="reader-field">
            <h4>{t("字幕时间")}</h4>
            <div className="stepper">
              <button type="button" className="icon-btn" onClick={() => shift(-0.5)} aria-label={t("字幕早半秒")} title={t("字幕早半秒")}>
                <Minus size={20} strokeWidth={2} aria-hidden />
              </button>
              <output>{tweak.sub === 0 ? t("不挪") : tweak.sub > 0 ? t("晚 {n} 秒", { n: tweak.sub }) : t("早 {n} 秒", { n: -tweak.sub })}</output>
              <button type="button" className="icon-btn" onClick={() => shift(0.5)} aria-label={t("字幕晚半秒")} title={t("字幕晚半秒")}>
                <Plus size={20} strokeWidth={2} aria-hidden />
              </button>
              {tweak.sub !== 0 && (
                <button type="button" className="btn btn-soft" onClick={() => save({ sub: 0 })}>
                  {t("复原")}
                </button>
              )}
            </div>
            <p className="form-hint">{t("字幕比声音早出来就往晚挪，晚出来就往早挪。这部剧的每一集都用。")}</p>
          </div>
        </>
      )}
      {mouse && (
        <div className="reader-field">
          <button type="button" className="btn btn-soft" onClick={onKeys}>
            <Keyboard size={17} strokeWidth={1.8} aria-hidden /> {t("键盘快捷键")}
          </button>
        </div>
      )}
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
