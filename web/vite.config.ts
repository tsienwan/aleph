import { cpSync, mkdirSync, readdirSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { defineConfig } from "vite";
import type { Plugin } from "vite";
import react from "@vitejs/plugin-react";

// pdfAssets 把 pdf.js 画页面时要的资料复制到 dist/pdfjs/：CMap（中日韩 PDF 没嵌字体时要用）、14 种标准字体、
// 颜色配置，以及 JPEG 2000、JBIG2 图片的纯 JS 解码器（不用 wasm，内容安全策略不用放开）。都从 Aleph 自己取，不走 CDN。
function pdfAssets(): Plugin {
  const from = fileURLToPath(new URL("./node_modules/pdfjs-dist/", import.meta.url));
  return {
    name: "aleph-pdf-assets",
    apply: "build",
    writeBundle(opts) {
      const to = `${opts.dir}/pdfjs`;
      for (const d of ["cmaps", "standard_fonts", "iccs"]) cpSync(`${from}${d}`, `${to}/${d}`, { recursive: true });
      mkdirSync(`${to}/wasm`, { recursive: true });
      for (const f of readdirSync(`${from}wasm`)) if (f.endsWith("_nowasm_fallback.js") || f.startsWith("LICENSE")) cpSync(`${from}wasm/${f}`, `${to}/wasm/${f}`);
      cpSync(`${from}LICENSE`, `${to}/LICENSE`);
    },
  };
}

// 构建产物嵌入 Go 二进制。开发时把接口代理到本地后端（go run ./cmd/aleph）。
export default defineConfig({
  plugins: [react(), pdfAssets()],
  // 每次构建先清空 dist；dist/.gitkeep 从 public 复制回来，没构建时 go:embed 也有文件可嵌。
  // 页面按路由分开打包（见 src/App.tsx）。几个页面共用的图标会拆成几百字节的小文件，它们在空闲时预先取，
  // 不影响首屏；把图标强行并成一个文件反而会把 React 也拆出去，首屏要下载的更多，所以不并。
  build: { outDir: "dist", emptyOutDir: true, sourcemap: false, assetsInlineLimit: 0,
    // three.js 单独一个文件：它不常变，Aleph 升级后不用重新下载
    rolldownOptions: { output: { codeSplitting: { groups: [{ name: "three", test: /node_modules[\\/]three[\\/]/ }] } } } },
  server: {
    port: 5174,
    proxy: { "/api": { target: "http://127.0.0.1:8660", changeOrigin: false } },
  },
});
