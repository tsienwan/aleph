// 刚好在末尾才跟随。用户上翻时，即使键盘仍在移动也不抢阅读位置。
export function atChatEnd() {
  const root = document.documentElement;
  return root.scrollHeight - root.clientHeight - window.scrollY <= 3;
}

// 只在末尾继续输入时跟到最后一行。WebKit 自动增高后可能还停在第一行。
export function showLastLine(box: HTMLTextAreaElement) {
  if (box.selectionStart === box.value.length && box.scrollHeight > box.clientHeight) {
    box.scrollTop = box.scrollHeight;
  }
}

// 手机键盘会先缩小可视区域，再把页面往上推。只抬高被遮住的部分，
// 让输入框和页面留白一起移动，不重新聚焦或写选区，避免打断中文输入。
export function watchKeyboard(box: HTMLTextAreaElement | null) {
  const vv = window.visualViewport;
  const main = box?.closest<HTMLElement>(".main");
  const bar = main?.parentElement?.querySelector<HTMLElement>(".tabbar");
  if (!box || !vv || !main || !bar) return;
  let frame = 0;
  let inset = 0;
  let room = 0;
  const fit = () => {
    frame = 0;
    let next = 0;
    let height = 0;
    if (document.activeElement === box && vv.scale <= 1.01 && window.innerWidth < 900) {
      // 从主屏幕打开时 innerHeight 可能少一段状态栏，用固定底栏量布局的实际底边。
      const end = bar.getBoundingClientRect().bottom + parseFloat(getComputedStyle(bar).bottom);
      // iOS 可能已经把输入框整体推到键盘上方。高度决定能放几行，剩余遮挡只决定要抬高多少。
      if (end - vv.height > 100) {
        height = Math.round(vv.height);
        next = Math.max(0, Math.round(end - vv.offsetTop - vv.height));
      }
    }
    if (next === inset && height === room) return;
    const pinned = atChatEnd();
    const compact = height > 0 && height < 440;
    // 标题切成单行时，保持正在读的消息在屏幕上的位置。
    const thread = !pinned && compact !== main.hasAttribute("data-chat-compact") ? main.querySelector(".thread") : null;
    const before = thread?.getBoundingClientRect().top;
    inset = next;
    room = height;
    main.toggleAttribute("data-chat-compact", compact);
    if (room) {
      main.style.setProperty("--chat-keyboard", `${inset}px`);
      // 只显示完整行，给最后一条消息留出空间。每行 24px，输入框上下共 10px。
      const lines = Math.max(1, Math.floor((room / 4 - 10) / 24));
      main.style.setProperty("--chat-limit", `${lines * 24 + 10}px`);
      showLastLine(box);
    } else {
      main.style.removeProperty("--chat-keyboard");
      main.style.removeProperty("--chat-limit");
    }
    if (pinned) window.scrollTo({ top: document.documentElement.scrollHeight });
    else if (thread && before !== undefined) {
      const shift = thread.getBoundingClientRect().top - before;
      if (shift) window.scrollBy(0, shift);
    }
  };
  const schedule = () => {
    if (!frame) frame = requestAnimationFrame(fit);
  };
  box.addEventListener("focus", schedule);
  box.addEventListener("blur", schedule);
  vv.addEventListener("resize", schedule);
  vv.addEventListener("scroll", schedule);
  window.addEventListener("resize", schedule);
  if (document.activeElement === box) schedule();
  return () => {
    cancelAnimationFrame(frame);
    box.removeEventListener("focus", schedule);
    box.removeEventListener("blur", schedule);
    vv.removeEventListener("resize", schedule);
    vv.removeEventListener("scroll", schedule);
    window.removeEventListener("resize", schedule);
    main.style.removeProperty("--chat-keyboard");
    main.style.removeProperty("--chat-limit");
    main.removeAttribute("data-chat-compact");
  };
}
