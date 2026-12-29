import { t, tError } from "../../i18n";
import { trackUpload } from "../../shellUpdate";

// uploadOne 上传一个文件。用 XMLHttpRequest 是因为它能报告进度。
export function uploadOne(dir: string, file: File, onProgress: (f: number) => void, drive?: string, signal?: AbortSignal): Promise<void> {
  return new Promise((resolve, reject) => {
    const xhr = new XMLHttpRequest();
    if (signal?.aborted) return reject(signal.reason);
    const params = new URLSearchParams({dir,name:file.name});
    if (drive) params.set("drive",drive);
    xhr.open("PUT", "/api/v1/files/upload?" + params);
    const cancel = () => xhr.abort();
    xhr.onabort = () => reject(signal?.reason ?? new DOMException("AbortError", "AbortError"));
    signal?.addEventListener("abort", cancel, { once:true });
    xhr.addEventListener("loadend", () => signal?.removeEventListener("abort",cancel));
    xhr.setRequestHeader("Content-Type", "application/octet-stream");
    xhr.upload.onprogress = (e) => e.lengthComputable && onProgress(e.loaded / e.total);
    xhr.onload = () => {
      if (xhr.status >= 200 && xhr.status < 300) return resolve();
      let err: { code?: string; message?: string } | undefined;
      try {
        err = JSON.parse(xhr.responseText).error;
      } catch {
        // 不是 JSON 就用下面的通用说明
      }
      reject(new Error(tError(err?.code ?? "", err?.message ?? t("请求失败（{status}）", { status: xhr.status }))));
    };
    xhr.onerror = () => reject(new Error(t("上传中断了，检查一下网络。")));
    trackUpload(xhr);
    xhr.send(file);
  });
}
