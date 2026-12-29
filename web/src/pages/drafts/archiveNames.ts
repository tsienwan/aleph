// 文件夹名在不同设备间通用，按 UTF-8 字节裁剪，不在多字节字符中间截断。
// 外部文件名绝不能带入路径分隔符、控制符或隐藏前缀。
export function safePart(value: string, budget = 128) {
  const text = value
    .normalize("NFC")
    .replace(/[\p{Cc}\p{Cf}<>:"/\\|?*]+/gu, " ")
    .replace(/\s+/gu, " ")
    .replace(/^[. ]+/u, "");
  let out = "";
  const enc = new TextEncoder();
  for (const ch of text) {
    budget -= enc.encode(ch).byteLength;
    if (budget < 0) break;
    out += ch;
  }
  out = out.replace(/[. ]+$/u, "");
  return /^(?:con|aux|prn|nul|com\d|lpt\d)(?:\.|$)/i.test(out) ? "_" + out : out;
}

// 只有清理后名称会变的账号才补短编号，防止“旅行 / 拍摄”和“旅行 拍摄”写到同一处。
export function accountFolder(alias: string, id: string) {
  const name = safePart(alias, 108);
  if (name && name === alias.normalize("NFC")) return name;
  return name ? name + " (" + id.slice(-8) + ")" : id.slice(-8);
}

export const nameKey = (s: string) => s.normalize("NFC").toLowerCase();

// 不同存储对大小写、组合音标的处理不同。只有唯一匹配时才沿用网盘的实际拼法。
export function existingName(part: string, names: Iterable<string>) {
  const key = nameKey(part);
  let match: string | undefined;
  for (const name of names) {
    if (nameKey(name) !== key) continue;
    if (match !== undefined) return null;
    match = name;
  }
  return match;
}

export function nextName(original: string, names: Set<string>) {
  const clean = original.trim();
  const ext = /\.[a-z0-9]{1,12}$/i.exec(clean)?.[0] || "";
  const stem = safePart(clean.slice(0, clean.length - ext.length), 182) || "file";
  let name = stem + ext;
  let n = 1;
  while (names.has(nameKey(name))) name = stem + " (" + ++n + ")" + ext;
  names.add(nameKey(name));
  return name;
}

export function resourceKind(type: string, name: string) {
  if (type.startsWith("image/") || /\.(?:png|jpe?g|webp|gif|avif|heic|bmp|tiff?|svg)$/i.test(name)) return "image";
  if (type.startsWith("video/") || /\.(?:mp4|mov|m4v|webm|mkv|avi|ts)$/i.test(name)) return "video";
  if (type.startsWith("audio/") || /\.(?:mp3|m4a|flac|ogg|opus|wav|aac)$/i.test(name)) return "audio";
  if (type.startsWith("text/") || /\.(?:txt|md|pdf|docx?|xlsx?|pptx?|json|csv|srt|vtt|ass)$/i.test(name)) return "document";
  return "other";
}
