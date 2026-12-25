// 几种菜单（Drop、PickMenu、会话里选模型的 Menu）共用的：什么时候贴着按钮弹、弹在哪、方向键怎么走。

// 贴着按钮弹出来的条件：电脑，和横着拿的手机（那么矮，从底部升起来的弹窗放不下几行）。lang-pop 的样式里也写着这一条
export const POPS = "(min-width: 900px), (min-width: 600px) and (max-height: 480px)";

export const EDGE = 12; // 离屏幕边上至少留这么多
const GAP = 6; // 离按钮这么远

/** 菜单（宽 w、高 h）贴着按钮 b 放在哪：下面放不下、上面又更宽敞才往上开；room 是最高能有多高，再多就在里面滚。
 *  屏幕很矮、上下都只剩几行时，就压着按钮摆，尽量多露几项。 */
export function popAt(b: DOMRect, w: number, h: number, side: "left" | "right", max = 460) {
  const { clientWidth: W, clientHeight: H } = document.documentElement;
  const below = H - b.bottom - GAP - EDGE;
  const above = b.top - GAP - EDGE;
  const up = h > below && above > below;
  const most = up ? above : below;
  const room = Math.min(max, h > most && most < 280 ? H - 2 * EDGE : most);
  const tall = Math.min(h, room);
  return {
    up,
    room,
    left: Math.max(EDGE, Math.min(side === "right" ? b.right - w : b.left, W - w - EDGE)),
    top: Math.max(EDGE, Math.min(up ? b.top - GAP - tall : b.bottom + GAP, H - EDGE - tall)),
  };
}

/** 上下键、Home、End 在菜单的各项之间走；横着排的一组（data-row）里用左右键走，上下键整组跨过去。是这几个键就返回 true。 */
export function walk(e: { key: string; preventDefault(): void }, root: HTMLElement): boolean {
  const all = [...root.querySelectorAll<HTMLElement>("[role^=menuitem]:not(:disabled)")];
  const now = document.activeElement as HTMLElement;
  const at = all.indexOf(now);
  const row = at < 0 ? null : now.closest("[data-row]");
  const mates = row ? all.filter((x) => row.contains(x)) : [];
  const n = all.length;
  let to: HTMLElement | undefined;
  if (e.key === "ArrowDown") to = all[(row ? all.indexOf(mates[mates.length - 1]) + 1 : at + 1) % n];
  else if (e.key === "ArrowUp") to = all[((row ? all.indexOf(mates[0]) : at < 0 ? n : at) - 1 + n) % n];
  else if (e.key === "Home") to = all[0];
  else if (e.key === "End") to = all[n - 1];
  else if (row && (e.key === "ArrowLeft" || e.key === "ArrowRight")) to = mates[(mates.indexOf(now) + (e.key === "ArrowLeft" ? -1 : 1) + mates.length) % mates.length];
  else return false;
  e.preventDefault();
  // 上下键走进横排的一组时，落在现在选的那个上
  const into = to?.closest("[data-row]");
  if (into && into !== row) to = into.querySelector<HTMLElement>("[aria-checked=true]") ?? to;
  to?.focus();
  return true;
}

/** 菜单关掉后把焦点还给打开它的按钮。一直用的是鼠标（keys 是假的）就不画那圈框，免得按钮上留一圈蓝的；焦点走了再恢复。 */
export function giveBack(btn: HTMLElement, keys: boolean) {
  if (!keys) {
    btn.dataset.quiet = "";
    btn.addEventListener("blur", () => delete btn.dataset.quiet, { once: true });
  }
  if (document.activeElement !== btn) btn.focus({ preventScroll: true });
}
