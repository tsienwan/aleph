import { useEffect, useRef } from "react";
import { useNavigate } from "react-router-dom";
import { get } from "./api";
import { mediaFile, filesLink } from "./files";
import { folderChange } from "./net";
import { findSaved } from "./offline";
import type { Now } from "./player";

// 播放器和小窗不在文件页内。主动上锁和其他标签页的变化都要检查，
// 本地已经缓冲的画面不能在锁定后继续播放。只有私密路径需按剩余时间复查。
export function usePlaybackPrivacy(now: Now | null, video: HTMLVideoElement, close: () => void) {
  const navigate = useNavigate();
  const stop = useRef(() => {});
  useEffect(() => {
    stop.current = () => {
      close();
      if (now && location.pathname.startsWith("/play/" + now.kind + "/")) navigate(filesLink(now.dir), { replace: true });
    };
  }, [close, navigate, now]);
  useEffect(() => {
    if (!now) return;
    const full = mediaFile(now.dir, now.name, now.part);
    const dir = full.slice(0, full.lastIndexOf("/")) || "/";
    let timer = 0,
      deadline = 0,
      failures = 0;
    let request: AbortController | undefined;
    const check = () => {
      window.clearTimeout(timer);
      request?.abort();
      const ctl = new AbortController();
      request = ctl;
      const start = Date.now();
      const signal = AbortSignal.any([ctl.signal, AbortSignal.timeout(10000)]);
      void get<{ remaining_ms: number }>("/files/privacy/status?path=" + encodeURIComponent(dir), signal).then(
        (state) => {
          if (ctl.signal.aborted) return;
          // 已知的受保护路径不能因为换盘或挂载信息消失而自动转成无限期。
          if (deadline && !state.remaining_ms) return stop.current();
          failures = 0;
          deadline = state.remaining_ms > 0 ? start + state.remaining_ms : 0;
          if (deadline) timer = window.setTimeout(check, Math.max(0, Math.min(2147483647, deadline - Date.now())));
        },
        (e: { code?: string }) => {
          if (ctl.signal.aborted) return;
          if (deadline || e.code === "hidden_folder" || e.code === "vault_locked") return stop.current();
          // 已离线保存的公开影片应能断网看。在线文件首次核验遇到短暂故障可再试一次。
          if (now.kind === "video" && findSaved(now.kind, now.dir, now.name)?.state === "done") return;
          if (++failures > 1) return stop.current();
          timer = window.setTimeout(check, 1000);
        },
      );
    };
    const resume = () => {
      if (deadline && deadline <= Date.now()) check();
    };
    // 首次加载时服务端刚校验过播放路径，避免在播放请求之前抢占网盘连接。
    if (video.readyState >= 1) check();
    video.addEventListener("loadedmetadata", check);
    document.addEventListener("visibilitychange", resume);
    window.addEventListener("pageshow", resume);
    window.addEventListener(folderChange, check);
    return () => {
      request?.abort();
      window.clearTimeout(timer);
      video.removeEventListener("loadedmetadata", check);
      document.removeEventListener("visibilitychange", resume);
      window.removeEventListener("pageshow", resume);
      window.removeEventListener(folderChange, check);
    };
  }, [now, video]);
}
