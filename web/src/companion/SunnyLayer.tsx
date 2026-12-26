import { character, useCharacter, nameOf } from "./characters";
import { useEffect, useLayoutEffect, useRef, useSyncExternalStore } from "react";
import { useLocation } from "react-router-dom";
import { get } from "../api";
import { t } from "../i18n";
import { usePlayer } from "../player";
import { SunnyChat } from "./SunnyChat";
import { ctl } from "./ctl";
import { pref } from "./prefs";
import { drawn, quietAt, sceneNow } from "./scene";
import type { Cat } from "./spot";
import { sinceAsk, wonder } from "./talk";
import { weatherChanged } from "./weather";
import type { WeatherData } from "./weather";

// 小葵的浮动层：盖满屏幕但不接收点击，只有她身上那块透明按钮（收起时是边上的小把手）和聊天框能点。
// 放在路由外面，换页面时她还是她。chat 是有没有给她接上聊天用的模型，eye 是有没有接上看图的。
export function SunnyLayer({ chat, eye }: { chat: boolean; eye: boolean }) {
  const castName = nameOf(useCharacter());
  const layer = useRef<HTMLDivElement>(null);
  const hit = useRef<HTMLButtonElement>(null);
  const { pathname } = useLocation();
  const player = usePlayer();
  const view = useSyncExternalStore(ctl.subscribe, ctl.snapshot);

  useLayoutEffect(() => (layer.current && hit.current ? ctl.mount(layer.current, hit.current) : undefined), []);

  const kind = /^\/play\/(video|comic|novel)\//.exec(pathname)?.[1] as Cat | undefined;
  useEffect(() => {
    ctl.page(kind ?? "page");
  }, [kind]);

  // 外面的天气：进来时看一次，之后每小时看一次；没选地方就什么也没有
  useEffect(() => {
    let on = true;
    const look = () => void get<WeatherData>("/weather").then((w) => on && ctl.weather(w.sky ?? null), () => null);
    look();
    const id = window.setInterval(() => document.visibilityState === "visible" && look(), 3600_000);
    window.addEventListener(weatherChanged, look);
    return () => {
      on = false;
      window.clearInterval(id);
      window.removeEventListener(weatherChanged, look);
    };
  }, []);

  // 她自己找话说：看片时放到台词的空档、看书时停在一页上，偶尔就刚才的内容说一句；平时隔很久自言自语一句。
  // 只有你接了模型、开着“让她自己找话说”才会问，一天最多花掉额度的两成（后端管着）。
  useEffect(() => {
    if (!chat) return;
    const video = player.video;
    let watched = 0; // 看了、读了多少秒
    let last = performance.now() - (kind ? 150_000 : 420_000);
    let active = performance.now();
    const touch = () => {
      active = performance.now();
    };
    window.addEventListener("pointerdown", touch);
    window.addEventListener("keydown", touch);
    window.addEventListener("scroll", touch, { capture: true, passive: true });
    const id = window.setInterval(() => {
      const now = performance.now();
      const playing = kind === "video" && !video.paused && !video.seeking;
      const reading = (kind === "novel" || kind === "comic") && now - active < 120_000 && document.visibilityState === "visible";
      if (playing || reading) watched += 1;
      if (!pref("react") || !ctl.canSpeak || sinceAsk() < 90_000) return;
      if (kind === "video") {
        if (!pref("context") || !playing || watched < 90 || now - last < 240_000 || !quietAt(video.currentTime)) return;
      } else if (kind) {
        // 刚翻过页、刚滑过就先不说；停下来读了几秒才插一句
        if (!reading || watched < 90 || now - last < 240_000 || now - active < 5_000) return;
        if (kind === "comic" ? !eye || !pref("pages") || !drawn(sceneNow(false)) : !pref("context")) return;
      } else if (now - last < 600_000 || now - active > 300_000 || now - active < 20_000) return;
      last = now;
      const speaker = character();
      wonder().then((s) => {
        if (!s) return;
        // 等她想好，空档可能已经过了：再等几秒的空档，等不到就算了
        let tries = 0;
        const say = () => {
          if (character() !== speaker) return;
          if (kind === "video" && !quietAt(video.currentTime, 1.6) && tries++ < 16) return void window.setTimeout(say, 500);
          if (tries <= 16) ctl.say(s);
        };
        say();
      });
    }, 1000);
    return () => {
      window.clearInterval(id);
      window.removeEventListener("pointerdown", touch);
      window.removeEventListener("keydown", touch);
      window.removeEventListener("scroll", touch, { capture: true });
    };
  }, [chat, eye, kind, player.video]);

  const label = view.mode === "tucked" ? t("叫{name}出来", { name: castName }) : t("和{name}说话", { name: castName });
  return (
    <div className="sunny-layer" ref={layer} onKeyDown={(e) => e.stopPropagation()}>
      {/* 按键停在这里：在她身上按空格、方向键，不要让视频暂停、漫画翻页 */}
      <button type="button" ref={hit} className="sunny-hit" aria-label={label} aria-expanded={view.chat} title={view.mode === "tucked" ? label : undefined}>
        <i aria-hidden />
      </button>
      {view.chat && <SunnyChat ready={chat} eye={eye} mode={view.mode} side={view.side} kind={kind ?? "page"} />}
    </div>
  );
}
