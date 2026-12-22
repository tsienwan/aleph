// openDialog 以模态打开一个 dialog。浏览器会把焦点放在里面第一个按钮（多半是“关闭”）上，iPhone 还会给它画一圈框；
// 这里改放在弹窗本身：读屏软件照样会念标题，按 Tab 从第一个按钮开始。type 为真时，有输入框就放到输入框里（手机上会弹出键盘）。
export function openDialog(el: HTMLDialogElement | null, type = false) {
  if (!el) return;
  el.showModal();
  el.tabIndex = -1;
  ((type && el.querySelector<HTMLElement>("input, textarea")) || el).focus();
}
