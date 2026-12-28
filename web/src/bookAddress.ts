// 和后端 NormalizeOrigin 一起限定服务地址，尤其不能让浏览器把数字缩写解释为另一个 IP。
function originOf(raw: string, service: boolean) {
  const value = raw.trim();
  const match = /^https:\/\/([a-z0-9.-]+|\[[a-f0-9:]+\])(?::[0-9]+)?(?:\/opds)?\/?$/i.exec(value);
  if (!match) return "";
  try {
    const url = new URL(value);
    const host = url.hostname;
    if (url.port === "0" || (url.pathname !== "/" && (!service || !["/opds", "/opds/"].includes(url.pathname)))) return "";
    if (host.startsWith("[")) {
      if (/^\[(?:::\]|::ffff:|ff[0-9a-f]{2}:|fe[89ab][0-9a-f]:)/.test(host)) return "";
    } else {
      if (host !== match[1].toLowerCase() || host.length > 253 ||
        host.split(".").some(label => !/^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$/.test(label))) return "";
      if (/^\d+\.\d+\.\d+\.\d+$/.test(host) &&
        (host === "0.0.0.0" || host.startsWith("169.254.") || /^2(?:2[4-9]|3\d)\./.test(host))) return "";
    }
    return url.origin;
  } catch {
    return "";
  }
}

export const websiteOrigin = (raw: string) => originOf(raw, false);

// 来源站不提供自建 zlib Web 的设置页或 OPDS 阅读器接口。
export function bookSourceOrigin(raw: string) {
  const origin = originOf(raw, true);
  return origin && /(^|\.)z-?lib(?:rary)?\.[a-z]{2,}$/.test(new URL(origin).hostname) ? origin : "";
}

export function settingsLink(raw: string) {
  const origin = originOf(raw, true);
  return origin && !bookSourceOrigin(origin) ? origin + "/config" : "";
}
