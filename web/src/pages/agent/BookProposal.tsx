import { useState } from "react";
import { BookOpen, Search } from "lucide-react";
import { searchTerms, type BookIntent } from "../../bookIntent";
import { t } from "../../i18n";
import { BookBrowser } from "../settings/BookAccountSheet";

// 只有使用者按下按钮才挂载图书来源页面。消息回放、流式片段和群聊不能启动检索。
export function BookProposal({ book }: { book: BookIntent }) {
  const [open, setOpen] = useState(false);
  return <div className="bub book-draft skill-form">
    <div className="book-summary">
      <small><BookOpen size={15} aria-hidden/> {t("图书和漫画")}</small>
      <strong>{book.title}</strong>
      <small>{[book.author, book.isbn, book.language, book.volume].filter(Boolean).join(" · ")}</small>
    </div>
    <button type="button" className="btn btn-primary" aria-haspopup="dialog" onClick={() => setOpen(true)}>
      <Search size={16} aria-hidden/>{t("选择来源并搜索")}
    </button>
    {open && <BookBrowser query={searchTerms(book)} volume={book.volume} language={book.language} kind={book.kind} onClose={() => setOpen(false)}/>}
  </div>;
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
