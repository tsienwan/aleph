// 用于展示入口，不作为身份或权限判断。桌面模式的 iPad 通常和 Mac 报告相同的平台。
// macOS 的 UA 可能固定在 10.15.7；有准确系统版本时再排除 Monterey 以前的设备。
export function applePlatform(n: Pick<Navigator, "userAgent" | "platform" | "maxTouchPoints">, version?: string) {
  const ua = n.userAgent;
  if (version && !parseInt(version, 10)) version = undefined;
  if (/Android|Windows|CrOS|Linux|visionOS/i.test(ua)) return null;
  const macOS = /Mac OS X (\d+(?:[_.]\d+)*)/.exec(ua)?.[1]?.replaceAll("_", ".");
  const mobile = /iPhone|iPad|iPod/i.test(ua);
  if (mobile || (n.platform === "MacIntel" && n.maxTouchPoints > 1 && !version && (!macOS || /^10\.15(?:\.7)?$/.test(macOS)))) {
    const major = /OS (\d+)[_.]/.exec(ua);
    return major && Number(major[1]) < 13 ? null : "ios";
  }
  if (!/Macintosh|Mac OS X/.test(ua) || (n.platform && !/^Mac/.test(n.platform))) return null;
  const v = version || macOS;
  if (!version && v && /^10\.15(?:\.7)?$/.test(v)) {
    const safari = /Version\/(\d+).*Safari\//.exec(ua);
    if (safari && Number(safari[1]) < 15) return null;
  } else if (v && Number(v.split(".")[0]) < 12) return null;
  return "mac";
}

type DeviceInfo = { userAgentData?: { getHighEntropyValues(keys: string[]): Promise<{ platformVersion?: string }> } };
export const shortcutDevice = () => applePlatform(navigator, platformVersion);
let platformVersion: string | undefined;
export async function checkMacVersion() {
  const hints = (navigator as DeviceInfo).userAgentData;
  if (!hints || shortcutDevice() !== "mac") return;
  try {
    const info = await Promise.race([
      hints.getHighEntropyValues(["platformVersion"]),
      new Promise<undefined>((done) => setTimeout(done, 300)),
    ]);
    platformVersion = info?.platformVersion;
  } catch {
    // 隐私模式下系统版本可能不可用。
  }
}

export const actions = ["bill", "chat", "today", "agenda", "notes", "bookmark", "files", "download", "idea", "diary", "parcel", "invoice"] as const;
export type Action = (typeof actions)[number];
export function actionOf(value: string | null): Action | undefined {
  return actions.find((x) => x === value);
}

// 配方仅传动作名，私密正文从系统剪贴板经用户确认后粘贴，避免出现在历史或请求日志。
export function shortcutLink(id: Action, origin: string) {
  return origin + "/settings/shortcuts?run=" + id;
}

export function iCloudLink(input: string) {
  const m = /^https:\/\/www\.icloud\.com\/shortcuts\/([a-f0-9]{32})$/i.exec(input.trim());
  return m ? "https://www.icloud.com/shortcuts/" + m[1] : "";
}
