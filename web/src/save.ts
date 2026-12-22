// saveFile 把一份内容存成文件：手机上打开系统的分享面板（可以存到“文件”，也可以发出去），电脑上直接下载。
// 返回有没有存成；用户自己关掉分享面板算没存。
export async function saveFile(name: string, data: Blob): Promise<boolean> {
  const file = new File([data], name, { type: data.type || "application/octet-stream" });
  if (matchMedia("(pointer: coarse)").matches && navigator.canShare?.({ files: [file] })) {
    try {
      await navigator.share({ files: [file] });
      return true;
    } catch (e) {
      if ((e as Error).name === "AbortError") return false;
      // 浏览器不让分享这种文件，就照普通的下载来
    }
  }
  const url = URL.createObjectURL(file);
  const a = document.createElement("a");
  a.href = url;
  a.download = name;
  document.body.appendChild(a);
  a.click();
  a.remove();
  window.setTimeout(() => URL.revokeObjectURL(url), 30_000);
  return true;
}

// fileName 把一个标题变成能当文件名的样子。
export const fileName = (title: string) =>
  title
    .replace(/[\\/:*?"<>|\u0000-\u001f]+/g, " ")
    .replace(/\s+/g, " ")
    .trim()
    .slice(0, 80);
