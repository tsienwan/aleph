import { useContext, useEffect, useRef, useState } from "react";
import { BookOpen, Search } from "lucide-react";
import { bookTarget, directBook, searchTerms, type BookIntent, type BookLookup } from "../../bookIntent";
import type { ChatMessage } from "../../api";
import { t } from "../../i18n";
import { BookBrowser } from "../settings/BookAccountSheet";
import { MadeSlot } from "./Made";

// 只有本页刚发出的明确找书命令可直接检索。历史记录或智能体给出的书目都须手动点选。
export function BookProposal({ book, question, lookup }: {
  book: BookIntent; question?: Pick<ChatMessage, "id" | "text">; lookup?: BookLookup;
}) {
  const [query, setQuery] = useState(() => lookup ? searchTerms(book) : "");
  const mount = useRef<HTMLDivElement>(null);
  const slot = useContext(MadeSlot);
  useEffect(() => {
    const el = mount.current;
    if (!el || !slot || !query) return;
    const resize = new ResizeObserver(slot.grow);
    resize.observe(el);
    return () => resize.disconnect();
  }, [slot, query]);

  const target = lookup ?? bookTarget(requestBody(question?.text ?? ""));
  if (query) return <div className="bub book-chat" ref={mount}>
    <BookBrowser inline query={query} shelfOnly={target.shelfOnly} sourceName={target.sourceName}
      volume={book.volume} language={book.language} kind={book.kind} onClose={() => setQuery("")} />
  </div>;
  return <div className="bub book-draft skill-form">
    <div className="book-summary">
      <small><BookOpen size={15} aria-hidden/> {t("图书和漫画")}</small>
      <strong>{book.title}</strong>
      <small>{[book.author, book.isbn, book.language, book.volume].filter(Boolean).join(" · ")}</small>
    </div>
    <button type="button" className="btn btn-primary" onClick={() => setQuery(searchTerms(book))}>
      <Search size={16} aria-hidden/>{t("搜索图书")}
    </button>
  </div>;
}

function requestBody(text: string) {
  const prefix = bookPrompt();
  return text.startsWith(prefix) ? text.slice(prefix.length).trim() : text;
}

export function bookRequest(text: string, name?: string) {
  const body = requestBody(text);
  return directBook(body, name, body !== text);
}

export function bookPrompt() {
  return [
    t("请把我的找书需求整理成一个 aleph-book JSON 代码块。只返回书目，不访问网站，不填凭据、链接或路径。选填项不确定时请省略。"),
    '```aleph-book',
    '{"title":"…","author":"…","isbn":"…","volume":"41-48","language":"zh","kind":"comic"}',
    '```',
    t("我的需求"), "",
  ].join("\n");
}
