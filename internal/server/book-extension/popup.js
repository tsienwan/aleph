// 仅在用户主动打开扩展时运行。仅读取书目标准字段，不读取表单、Cookie、原页地址或下载链接。
function collect() {
  if (location.protocol !== "https:") return {};
  const text = (x, max) => typeof x === "string" && x.length <= max &&
    !/[\p{C}<>@=\\]|:\/\/|(?:data|javascript|cookie|authorization):/iu.test(x) ? x.trim() : "";
  const meta = (selector) => document.querySelector(selector)?.getAttribute("content");
  const props = {};
  for (const tag of Array.from(document.querySelectorAll('script[type="application/ld+json"]')).slice(0, 12)) {
    if (tag.textContent.length > 128000) continue;
    try {
      const data = JSON.parse(tag.textContent);
      const rows = Array.isArray(data) ? data : Array.isArray(data?.["@graph"]) ? data["@graph"] : [data];
      const book = rows.find(b => b?.["@type"] === "Book");
      if (!book) continue;
      props.title = book.name;
      const author = Array.isArray(book.author) ? book.author[0] : book.author;
      props.author = author?.name ?? author;
      props.isbn = book.isbn;
      break;
    } catch { /* 忽略格式异常的网页字段。 */ }
  }
  const isbn = text(props.isbn || meta('meta[property="book:isbn"],meta[itemprop="isbn"]'), 24).replace(/[ -]/g, "");
  return {
    title: text(props.title || meta('meta[property="og:title"],meta[name="DC.title"]') ||
      document.querySelector('[itemtype$="/Book"] [itemprop="name"]')?.innerText, 160),
    author: text(props.author || meta('meta[name="DC.creator"],meta[property="book:author"]'), 80),
    isbn: /^(?:\d{9}[\dXx]|\d{13})$/.test(isbn) ? isbn : "",
  };
}

// 扩展不请求站点权限。只记住用户上次确认的 Aleph 源，每次发送前仍可核对。
const locale = chrome.i18n.getUILanguage();
document.documentElement.lang = locale;
["hint","forTitle","forAuthor","submit"].forEach(id => { document.getElementById(id).textContent = chrome.i18n.getMessage(id); });
const form = document.getElementById("book");
const box = form.elements;
box.origin.value = localStorage.getItem("alephOrigin") || "";
async function load() {
  try {
    const [tab] = await chrome.tabs.query({ active: true, currentWindow: true });
    const [frame] = await chrome.scripting.executeScript({target: { tabId: tab.id }, func: collect});
    for (const key of ["title","author","isbn"]) box[key].value = frame.result?.[key] || "";
  } catch { /* 浏览器保留页仍可手填。 */ }
  document.getElementById("submit").disabled = false;
}
for (const key of ["title","author","isbn","origin"]) box[key].oninput = () => box[key].setCustomValidity("");
form.onsubmit = (e) => {
  e.preventDefault();
  let dest;
  try {
    dest = new URL(box.origin.value);
    if (dest.protocol !== "https:" || dest.pathname !== "/" || dest.username || dest.password || dest.search || dest.hash) throw Error();
  } catch {
    box.origin.setCustomValidity(chrome.i18n.getMessage("address"));
    return box.origin.reportValidity();
  }
  const data = { title: box.title.value.trim(), author: box.author.value.trim(), isbn: box.isbn.value.trim() };
  for (const [key,value] of Object.entries(data)) {
    if ((key === "title" && !value) || /[\p{C}\u2028\u2029<>\\@=]|:\/\/|(?:data|javascript|magnet|cookie|authorization)\s*:|www\./iu.test(value)) {
      box[key].setCustomValidity(chrome.i18n.getMessage("invalidFields"));
      return box[key].reportValidity();
    }
  }
  if (data.isbn && !/^(?:\d{9}[\dXx]|\d{13})$/.test(data.isbn.replace(/[ -]/g, ""))) {
    box.isbn.setCustomValidity(chrome.i18n.getMessage("invalidISBN"));
    return box.isbn.reportValidity();
  }
  localStorage.setItem("alephOrigin", dest.origin);
  dest.hash = "aleph-book=" + encodeURIComponent(JSON.stringify(data));
  chrome.tabs.create({url: dest.href});
};
void load();
