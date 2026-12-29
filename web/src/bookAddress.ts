// 和后端 NormalizeOrigin 一起限定服务地址，尤其不能让浏览器把数字缩写解释为另一个 IP。
function originOf(raw: string, service: boolean) {
  const value = raw.trim();
  const match = /^https:\/\/([a-z0-9.-]+|\[[a-f0-9:]+\])(?::[0-9]+)?(\/[a-z0-9._~\/-]*)?$/i.exec(value);
  if (!match || value.length > 2048) return "";
  try {
    const url = new URL(value);
    const host = url.hostname;
    if (url.port === "0" || (!service && url.pathname !== "/") || url.pathname.includes("//") ||
      url.pathname !== (match[2] || "/")) return "";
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

// 网页来源允许直达登录页，既不推测路径，也不往地址附加查询词或账户信息。
export const bookWebsiteLink = (raw: string) => originOf(raw, true) ? new URL(raw.trim()).href : "";

// 只有登录凭据相关的错误才建议换 Cookie，网站拦截、跳转和连接失败不能靠反复填写解决。
export function canRenewBookCookie(code?: string) {
  return code === "book_form_login" || code === "book_form_required" || code === "book_form_signin" || code === "book_form_cookie";
}

// 避免将来源站首页误当作阅读器目录，向其发送凭据。
export function bookSourceOrigin(raw: string) {
  const origin = originOf(raw, true);
  return origin && /(^|\.)z-?lib(?:rary)?\.[a-z]{2,}$/.test(new URL(origin).hostname) ? origin : "";
}

export function settingsLink(raw: string) {
  const origin = originOf(raw, true);
  if (!origin || bookSourceOrigin(origin)) return "";
  const path = new URL(raw.trim()).pathname;
  return path === "/" || path === "/opds" || path === "/opds/" ? origin : origin + path;
}

export function canImportBookInstead(code?: string) {
  return canRenewBookCookie(code) || !!code && [
    "book_form", "book_form_identity", "book_form_challenge", "book_form_forbidden", "book_form_loop",
    "book_form_redirect", "book_form_download", "book_form_response", "book_form_missing", "book_form_connect",
  ].includes(code);
}
