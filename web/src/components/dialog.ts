// openDialog 以模态打开一个 dialog。浏览器会把焦点放在里面第一个按钮（多半是“关闭”）上，iPhone 还会给它画一圈框；
// 这里改放在弹窗本身：读屏软件照样会念标题，按 Tab 从第一个按钮开始。type 为真时，有输入框就放到输入框里（手机上会弹出键盘）。
export function openDialog(el: HTMLDialogElement | null, type = false) {
  if (!el) return;
  el.showModal();
  el.tabIndex = -1;
  ((type && el.querySelector<HTMLElement>("input, textarea")) || el).focus();
}

// aboveKeys 让弹窗待在手机键盘上面。键盘只是盖住画面，不会让页面变矮：不管它的话，贴着屏幕底边的弹窗会被盖住下半截，
// 正好是“连接”“保存”那一排按钮。返回的函数用来停下。
export function aboveKeys(el: HTMLDialogElement | null): () => void {
  const vv = window.visualViewport;
  if (!el || !vv) return () => {};
  let was = 0;
  const fit = () => {
    const css = getComputedStyle(el);
    // 从 iPhone 主屏幕打开时 innerHeight 会少一截状态栏，从弹窗自己往下量到底才准
    const end = el.getBoundingClientRect().bottom + parseFloat(css.marginBottom) + parseFloat(css.bottom);
    const covered = Math.round(end - vv.offsetTop - vv.height);
    const kb = vv.scale > 1.01 || !(covered > 100) ? 0 : covered; // 双指放大时看得见的也变少，那不是键盘；浏览器自己的工具条也不算
    if (kb === was && !kb) return;
    was = kb;
    el.style.setProperty("--kb", `${kb}px`);
    el.style.setProperty("--room", kb ? `${Math.round(vv.height) - 12}px` : "100dvh");
    // 弹窗变矮了：正在填的那一格要还看得见，不能躲在标题或按钮后面
    const body = el.querySelector(".sheet-body");
    const at = document.activeElement;
    if (!kb || !body || !at || at === body || !body.contains(at)) return;
    const box = body.getBoundingClientRect();
    const r = at.getBoundingClientRect();
    // 需要点按钮确认的短输入卡尽量整体留在键盘上方。空间不足时仍优先照顾输入框。
    const group = at.closest("[data-keyboard-group]")?.getBoundingClientRect();
    if (group) {
      const head = body.querySelector(":scope > .dispatch-head")?.getBoundingClientRect();
      const top = Math.max(box.top, head?.bottom ?? box.top);
      if (group.height <= box.bottom - top) {
        if (group.bottom > box.bottom) body.scrollTop += group.bottom - box.bottom;
        else if (group.top < top) body.scrollTop += group.top - top;
        return;
      }
    }
    const low = r.bottom - (box.bottom - 84);
    const high = r.top - (box.top + 92);
    if (low > 0) body.scrollTop += low;
    else if (high < 0) body.scrollTop += high;
  };
  vv.addEventListener("resize", fit);
  vv.addEventListener("scroll", fit);
  el.addEventListener("animationend", fit); // 升起来的途中量的位置偏一点
  if (!el.getAnimations().length) fit(); // 换弹窗时键盘可能一直开着，等不到它的事件
  return () => {
    vv.removeEventListener("resize", fit);
    vv.removeEventListener("scroll", fit);
    el.removeEventListener("animationend", fit);
  };
}
