import { useContext, useEffect, useRef, useState } from "react";
import { BookOpen, Search } from "lucide-react";
import { requestedTerms, searchRequest, searchTerms, shelfOnly, type BookIntent } from "../../bookIntent";
import type { ChatMessage } from "../../api";
import { t } from "../../i18n";
import { BookBrowser } from "../settings/BookAccountSheet";
import { BookTurns } from "./bookTurns";
import { MadeSlot } from "./Made";

// 历史消息只能手动重查。自动搜索须核对本次发送的消息编号和用户给出的检索词。
export function BookProposal({ book, question }: { book: BookIntent; question?: Pick<ChatMessage, "id" | "text"> }) {
  const turns = useContext(BookTurns);
  const turn = question?.id ? turns.get(question.id) : undefined;
  const [query, setQuery] = useState("");
  const mount = useRef<HTMLDivElement>(null);
  const slot = useContext(MadeSlot);
  useEffect(() => {
    if (!turn || turn.used || query) return;
    turn.used = true;
    const terms = requestedTerms(turn.request, book);
    if (terms) setQuery(terms);
  }, [turn, query, book]);
  useEffect(() => {
    const el = mount.current;
    if (!el || !slot || !query) return;
    const resize = new ResizeObserver(slot.grow);
    resize.observe(el);
    return () => resize.disconnect();
  }, [slot, query]);

  if (query) return <div className="bub book-chat" ref={mount}>
    <BookBrowser inline query={query} shelfOnly={shelfOnly(turn?.request ?? question?.text ?? "")}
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

export function bookRequest(text: string) {
  const prefix = bookPrompt();
  const template = text.startsWith(prefix);
  const body = template ? text.slice(prefix.length).trim() : text;
  return searchRequest(body, template) ? body : "";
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
