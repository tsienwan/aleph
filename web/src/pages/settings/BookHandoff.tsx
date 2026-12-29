import { useEffect, useRef, useState } from "react";
import { searchTerms, takeBookIntent } from "../../bookIntent";
import { BookBrowser } from "./BookAccountSheet";
import { BookImport } from "./BookImport";

function receive(key: string): Promise<File | undefined> {
  const sw = navigator.serviceWorker?.controller;
  if (!sw || !/^[a-f0-9-]{36}$/.test(key)) return Promise.resolve(undefined);
  return new Promise(resolve => {
    const channel = new MessageChannel();
    const finish = (file?: File) => {
      channel.port1.close();
      window.clearTimeout(timer);
      resolve(file);
    };
    const timer = window.setTimeout(() => finish(), 3000);
    channel.port1.onmessage = e => finish(e.data instanceof File ? e.data : undefined);
    try { sw.postMessage({type: "take-book", key}, [channel.port2]); } catch { finish(); }
  });
}

// 登录后只取一次，凭随机编号接收文件。保留 StrictMode 双挂载期间的同一项请求。
export default function BookHandoff({ hash, onClose }: { hash: string; onClose: () => void }) {
  const [pending, setPending] = useState<{ file?: File }>();
  const request = useRef<Promise<File | undefined> | undefined>(undefined);
  const book = takeBookIntent(hash);
  useEffect(() => {
    if (!hash.startsWith("#aleph-file=")) return;
    let active = true;
    request.current ??= receive(hash.slice(12));
    void request.current.then(file => { if (active) setPending({ file }); });
    return () => { active = false; };
  }, [hash]);
  if (book) return <BookBrowser query={searchTerms(book)} volume={book.volume} format={book.format} language={book.language} kind={book.kind} onClose={onClose}/>;
  if (!pending) return null;
  return <BookImport file={pending.file} onClose={onClose}/>;
}
