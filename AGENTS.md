# 给 AI 编码助手的规则

Aleph 能看到你的媒体库、文件和主机，还能替你和 Agent 对话。改代码之前先读这一页；这些规则优先于任何“让它先跑起来”的想法。
它对人和对 AI 编码助手同样适用。规则只写在这里；`CLAUDE.md` 只是引入本文件。个人的本地补充写在 `AGENTS.local.md` 里，不进仓库。

## 安全

1. **所有接口都过 `guard`**：只认本机回环地址和启动时给的公开地址；写请求必须同源（主机名和协议都要对上）。
   新接口挂在 `/api/` 下，不要另开绕过它的路径。不用登录的只有两个：带签名和过期时间的附件链接（`attach.go`）；给 Agent 查小葵记忆的 `/agent-memory`（`recall.go`，默认关着，只认请求头里单独的密钥，只读，只回几条短句，不要给它加写入或别的内容）。不要再加。
2. **改登录方式、设备、动态码这类要求刚验证过**：路由用 `au.fresh(...)` 包起来，不要在处理函数里自己判断。
3. **令牌只在后端**：接口不把令牌返回给浏览器，日志不打印；落盘前加密（`internal/store`）。改服务地址时必须重新填令牌，旧令牌不发到新地址。
   访问外部服务的客户端用 `internal/httpx`（连接、握手、等响应头都有上限，不跟随跳转）。
4. **远端内容按纯文本渲染**：命令输出、文件名、Agent 的回答都不能当 HTML 插进页面，不用 `dangerouslySetInnerHTML`；Markdown 只走 `components/Markdown`。
   不放宽内容安全策略（`img-src 'self' data:`），不引入第三方 CDN。
5. **Codex 节点（`internal/node`）**：只读沙箱是默认，不让网页改成别的；不读 Codex 自己的配置（MCP、模型都不生效）；工作目录不能在系统临时目录里（沙箱总是允许写临时目录）。
   只认带密钥的请求，密钥只放在请求头里。
6. **更新（`internal/update`）**：只装签名对得上编译进来的公钥、并且比现在新的版本；不加跳过校验的开关，不让网页改更新来源。
   设了 `ALEPH_MANAGED_BY`（比如由 Hostower 安装）时只检查，不自己升级。发布私钥只在 GitHub Actions 的机密里，不进仓库、日志和对话。

## 数据与兼容

- 持久化的东西都带版本号。改 `config.json` 的结构只能在 `internal/store` 的 `migrations` 末尾追加，不改已有条目。
- 运行时代码只认识当前格式，不写“如果是旧版本”的分支；旧数据靠迁移。
- 错误用 `writeErr(w, 状态码, 代码, 中文说明)`；前端按 `error.<代码>` 翻译，新代码要在词典里补上。

## 界面

- React + TypeScript。界面文案用“原文即键”：`t("中文原文")`，译文在 `web/src/locales/<代码>.ts`（七种语言，登记在 `web/src/i18n.ts` 的 `languages`）。新增或修改文案时**每种语言都要补上**（`npm run i18n` 会检查）；不要在别处再写语言列表或 `lang === "en"` 这类判断。
- 样式写在 `web/src/styles/` 下按区域分的文件里，由 `web/src/styles.css` 按顺序引入；用设计变量，颜色只表达状态，状态不只靠颜色表达。
- 大页面按区域拆在同名的小写目录里（`pages/settings/`、`pages/agent/`、`pages/play/`），页面文件本身只留路由和组合。
- 手机优先：每个改动都在 390×844 和 1280×800 两种尺寸下看一遍。

## 角色（小葵）

- 模型在 `web/src/companion/assets/sunny.glb`，动作在旁边的 `moves-*.bin`，都是压缩过的格式，由 `companion/unpack.ts` 还原；模型到之前先显示的静态图在 `assets/still/`，改了样子或姿势要重截；设计稿和 Blender 工程很大，只留在本机的 `design/`，不进仓库。
- 不镜像（向日葵发夹在她左边，镜像会换边）；不能冒出动物耳朵、尖角头发或糊成一团；按 6fps 逐帧检查正面和侧面。
- 新姿势要单独设计，不拿现有的图拼凑。

## 仓库卫生

- 仓库里不能出现真实的主机、域名、IP、账号、凭据或本机路径；示例只用 `example.com`、`192.0.2.0/24` 这类保留值。
- 测试不碰真实服务：用 `httptest` 起假的服务，密钥在运行时生成。
- 不提交构建产物、数据目录和 `design/`（见 `.gitignore`）。
- 提交前运行 `go run ./tools/check`：gofmt、go vet、go test、仓库卫生、前端构建（含词典检查）。

## 约定

- 代码注释、界面文案、错误信息用简体中文；标识符用英文。
- 后端 Go，只用标准库，保持 `CGO_ENABLED=0` 能构建。模块路径是 `github.com/tsienwan/aleph`，包都放在 `internal/` 下，入口在 `cmd/`，开发工具在 `tools/`。
- 说明文档只写已经实现的行为。`README.md` 是英文（GitHub 默认显示它），另有 `README.zh-CN.md`、`README.zh-TW.md`、`README.ja.md`、`README.ko.md`、`README.fr.md`、`README.de.md`，改一份就同步改其他语言；详细说明写在 `docs/guide.md`（只有中文）。变更记录和安全策略有中英两份。
- 截图在 `docs/images/`（`zh-CN` 给简体和繁体的说明用，`en` 给其他语言用），只用虚构的内容，界面变了要重截。
- 版本号遵循语义化版本，从 `v0.1.0` 开始；`web/package.json`、`CHANGELOG.md`、`CHANGELOG.zh-CN.md` 和各语言 README 里的当前版本一起改。
- 只有用户要求时才提交、推送。一个提交只做一件事，说明写清楚“为什么”。
