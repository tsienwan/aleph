// 文件入口的断点只留在本机。键由服务端按连接、完整路径、大小和修改时间生成，
// 存储里不放路径或文件名。无标识的历史链接仍能播放，但不读写断点。
export const filePositionsKey = "aleph.file-positions.v1";
const valid = (key: string) => /^[a-f0-9]{32}$/.test(key);

function positions(): [string, number][] {
  try {
    const list = JSON.parse(localStorage.getItem(filePositionsKey) ?? "[]");
    return Array.isArray(list) ? list.filter((v) => Array.isArray(v) && valid(v[0]) && Number.isFinite(v[1]) && v[1] >= 0) : [];
  } catch {
    return [];
  }
}

export function filePosition(key?: string): number {
  return key && valid(key) ? positions().find(([id]) => id === key)?.[1] ?? 0 : 0;
}

export function saveFilePosition(key: string | undefined, time: number, duration: number) {
  if (!key || !valid(key) || !Number.isFinite(time) || !Number.isFinite(duration) || duration <= 0) return;
  const rest = positions().filter(([id]) => id !== key);
  if (time > 5 && time < duration - 10) rest.unshift([key, time]);
  try {
    localStorage.setItem(filePositionsKey, JSON.stringify(rest.slice(0, 100)));
  } catch {
    // 本机禁止存储或空间不足时，仍然允许播放。
  }
}
