import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { BrowserRouter } from "react-router-dom";
import App from "./App";
import { checkMacVersion } from "./shortcuts";
import { initLang } from "./i18n";
import { initTheme } from "./theme";
import { initTips } from "./tips";
import { registerWorker } from "./offline";
// 字体随程序一起发，不走第三方。两种都按字符范围切成小文件，页面上用到哪些字才下载哪几片。
import "@fontsource-variable/inter";
import "@fontsource-variable/geist-mono";
import "@fontsource-variable/noto-sans-sc";
import "./styles.css";

initTheme();
initTips();
registerWorker();

// 等语言的词典取好再画，免得用英文的人先看到一闪中文。
Promise.all([initLang(), checkMacVersion()]).then(() =>
  createRoot(document.getElementById("root")!).render(
    <StrictMode>
      <BrowserRouter>
        <App />
      </BrowserRouter>
    </StrictMode>,
  ),
);
