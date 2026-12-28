# Aleph

**简体中文** | [繁體中文](README.zh-TW.md) | [English](README.md) | [日本語](README.ja.md) | [한국어](README.ko.md) | [Français](README.fr.md) | [Deutsch](README.de.md)

**影视、漫画、小说、文件、AI Agent 和服务器，都在一个应用里。** 自己部署，一个人用，先为手机设计。

![首页：接着看，小葵在角落里](docs/images/zh-CN/home.png)

Aleph 是你自己那些服务的入口。内容和文件来自 [Lumibox](https://github.com/tsienwan/lumibox)，主机状态来自 [Hostower](https://github.com/tsienwan/hostower)，聊天接 Hermes、OpenClaw 或 Codex，也能经 Hostower 和各台主机上的助手聊，有哪个就接哪个。可以从四位 3D 小伙伴里选一位，陪你看片、读书。

名字取自希伯来字母表的第一个字母，也取自那篇同名小说：从一个点看到一切。

当前版本：**v0.26.1**（见 [CHANGELOG.zh-CN.md](CHANGELOG.zh-CN.md)）。还没有做过外部安全评审。

**搭配其他服务使用**

Aleph 可以直接搜索 Prowlarr 并保存到 Lumibox，无需运行 Hermes。使用 Lumibox v0.7.0 或更高版本时，连接中断后可以查询原请求是否已被接收，Aleph 不会自动重发。

## 功能

| 方面 | 能做什么 |
| --- | --- |
| 视频 | 播放媒体库里的视频：拖动、连播、记进度，支持外挂和内嵌字幕。可以倍速、画中画、跳过片头片尾、定时停止。浏览器放不了的格式用 ffmpeg 转换。 |
| 漫画、小说、PDF | 连续滚动、单页、双页并排，从左往右或从右往左。小说支持 txt、md、epub，有目录、书签、书内搜索和朗读，可以调字号和背景。 |
| 文件 | 浏览、预览、上传、改名、删除 Lumibox 里的文件。 |
| 搜索和下载 | 按 Ctrl+K 直接打开作品、会话、主机或某项设置。搜自己的文件，或者搜你自己的 Prowlarr、Jackett、Torznab 索引，由 Lumibox 去下载。也可以让 Hermes 这样的 Agent 帮你找，挑好了就存进你允许的目录。安卓上可以把链接分享给 Aleph。Aleph 不自带任何资源站。 |
| 作品资料 | 从 TMDB、Bangumi、Open Library 查封面、简介、演职人员和评分，封面和标准的资料文件（`movie.nfo` 这类）可以存进作品的文件夹。 |
| 整理媒体库 | 下载前预览文件名和保存位置，没存完的可以重试。给作品改名时，分集和字幕可以一起改。点开演职人员，还能看到库里有哪些相关作品。 |
| 离线 | 把作品存到这台设备上，没网也能打开。 |
| Agent | 和 Hermes、OpenClaw、Codex 聊天，能发图片和文件，看得到它们用了什么工具，Hermes 做的图片、PDF、PPT、Word、表格和网页直接在会话里看，它有事会问你，危险的步骤由你批准。要发布的内容先成草稿，你确认了再发。会话可以搜索，也能存成 Markdown。填上 Hostower 的会话令牌，那边和助手的会话也出现在这里，能接着聊；会话仍然只存在 Hostower。 |
| Apple 快捷指令 | 在 iPhone、iPad 和支持快捷指令的 Mac 上，可选 12 项任务，包括听写消息、整理日程和把发票归档到 Lumibox。 |
| 我的账本 | 在任意设备上记录人民币收支，分别选择支付或收款方式和对应账户。可按日期、周或月查看结余、收入来源和支出分类。 |
| 主机 | 看服务器的处理器、内存、磁盘和流量，连不上或快满了会提醒。要在主机上做什么，跟 Agent 说就行，批准只在 Hostower 里做。默认不显示，在**设置 → 通用**里打开。 |
| 3D 小伙伴 | 能聊你正在看的片段，记住你说过的事，也知道天气。聊天模型由你选，支持兼容 OpenAI 的接口，有每日费用上限。角色没有工具权限，无法操作你的文件。 |
| 足迹 | 每天看了多久、看过和看完了哪些，只记在你自己的 Aleph 里。不知道看什么时随便挑一部。 |
| 提醒 | 铃铛和推送通知：要你处理的事、作品更新、下载完成、新设备登录。 |
| 备份和账号 | 导出加密备份，或者每天自动传一份到 Lumibox；验证器丢了可以用恢复码登录。 |
| 界面 | 七种语言，浅色和深色外观，五种主题色，可以装到手机和电脑桌面。切换页面时顶栏重新出现，退出登录和删除密钥等操作使用独立按钮。 |

## 截图

截图里的作品、主机和对话都是虚构的。

**手机上**

![手机上](docs/images/zh-CN/phone.png)

| **和 Agent 聊天，看得到它做了什么** | **一眼看完各台主机** |
| --- | --- |
| ![和 Agent 聊天，看得到它做了什么](docs/images/zh-CN/agent.png) | ![一眼看完各台主机](docs/images/zh-CN/hosts.png) |

**视频库**

![视频库](docs/images/zh-CN/media.png)

**文件操作**

在电脑上右键点击文件或文件夹，触屏上长按，键盘按 Shift+F10。网格和列表使用同一套菜单。只有在可写目录里才会显示改名和删除。 [查看手机长按菜单](docs/images/zh-CN/files-phone.png)

![在网格里右键打开文件菜单](docs/images/zh-CN/files.png)

**选择角色**

在 **设置 → 角色** 点头像切换。小葵（Claude）、澜澜（DeepSeek）、霜翎（ChatGPT）和星铃（Gemini）各有自己的造型和动作。括号里是设计灵感。选择只保存在当前浏览器，切换时聊天模型、对话和记忆都保持不变。

[在手机上选择角色](docs/images/zh-CN/character-phone.png)

**快捷指令和账本**

在支持的 Apple 设备上打开 **设置 → 快捷指令库**。Aleph 提供手动创建步骤，没有预装模板。如果已有可信的 iCloud 共享链接，可在 **添加与设置** 里保存链接，点 **获取快捷指令**，再到系统里确认添加。给智能体发消息前，可通过头像和实例名核对接收人。

[桌面设置](docs/images/zh-CN/shortcut-setup.png) · [手机选择接收人](docs/images/zh-CN/shortcut-recipient-phone.png) · [手机版指令库](docs/images/zh-CN/shortcuts-phone.png)

会发送消息的指令可以分别指定接收人。Hostower 允许你创建智能体时，主智能体可以建议把任务交给专门的助手。你可以先查看建议、修改设定，再提交审批。新助手上线后，由你决定是否把这项任务交给它。

**轻点两下背面记账**。用 HTTPS 打开自己的 Aleph，在指令库里选 **随手记账 → 添加与设置 → 自动入账**。按页面步骤在苹果的“快捷指令”里手动创建指令并配对设备，再把指令绑定到 iPhone 的“轻点背面 → 轻点两下”。Mac 可以设置键盘快捷键。请勿分享含配对密钥的指令。

只在单笔交易详情页运行。设备自动截屏并在本机识别，将整屏文字发给你的 Aleph，截图不会上传，也无需存入相册。信息明确的人民币收支直接入账，无需打开网页或调用智能体。信息不明确或疑似重复时，在快捷指令里核对即可。想每笔都先检查，可选 **网页核对**。

在**设置 → 我的账本**里输入一笔收支，或粘贴从截图中提取的文字。核对金额和收支方向后再入账。可按日期范围导出明文 JSON 明细。只有你主动发送时，智能体才会收到汇总。

| **快捷指令库** | **收入、支出和结余** |
| --- | --- |
| ![快捷指令库](docs/images/zh-CN/shortcuts.png) | ![收入、支出和结余](docs/images/zh-CN/ledger.png) |

**让 Hermes 主动联系你**

在 Hermes 单聊里点右上角的 **更多 → 主动沟通**。每位智能体默认关闭。开启后，可以分别选择话题跟进、分享推荐或日常闲聊，设置检查间隔、每天最多发几条和免打扰时间。

Aleph 在后台检查，即使关掉网页也能运行。每次检查可能消耗模型用量。智能体只在有合适话题时发消息，没收到回复就不会追问。

直连时请把 `aleph-link` 更新到 1.2.0 或更高版本。通过 Hostower v0.51.0 或更高版本接入时，需要受管的 Hermes 容器。主机不能设为高敏感度，会话令牌在该主机上的权限须允许自动执行。

[手机端设置](docs/images/zh-CN/proactive-phone.png) · [桌面端主动消息](docs/images/zh-CN/proactive.png)

**Hermes 技能**

打开 **设置 → 技能库 → 资源搜索与保存**，选中 Hermes 实例和助手，即可安装、更新或移除技能。每个实例都需要直连支持技能管理的 `aleph-link` 插件，可安装版本由各自的插件提供。更新前也能管理助手权限。安装和移除技能都不会改变授权。

搜到多条资源时，Aleph 默认请助手按序号、名称、做种数、大小和来源整理成对比表，汇总其他助手的结果时也一样。手机上来源显示在名称下方。旧回复中格式匹配的列表也会显示为表格，一次列出全部结果。复制回答时会保留原文中的候选编号。

**从表格下载**。点行末下载图标，核对本轮检索结果。再点同一条会回到会话里的待确认请求。拒绝后，仍有效的结果可以重新点选，生成新的请求。结果过期时请让助手重新检索。没有检索记录的旧消息仍可按名称搜索，核对来源和大小。Aleph 不会直接使用聊天文字中的链接。

**核对下载预览**。先查看库里已有的版本。影视作品可以修改片名、年份、季集，也可以重新选作品，核对封面和简介。最外层目录可选“自动”“仅片名”或“片名（年份）”，资料年份会保留。在当前网盘连接中，可记住修正的片名和目录格式，也能撤销。

[本轮检索 · 桌面](docs/images/zh-CN/resource-candidates.png) · [本轮检索 · 手机](docs/images/zh-CN/resource-candidates-phone.png) · [下载预览 · 桌面](docs/images/zh-CN/save-preview.png) · [下载预览 · 手机](docs/images/zh-CN/save-preview-phone.png)

**资源订阅**。在搜索结果或预览里点“订阅”，到 **下载任务** 管理。默认有更新时提醒你。指定季和有自动保存权限的助手后，可自动保存明确匹配的单集。影视订阅可以带入预览里改好的保存片名、资料年份和目录格式，已有订阅也能修改。检索名和年份筛选保持独立。

**在会话里追更**。给有保存权限的助手发“追更《星川漫游》年番”，在卡片里核对起始集和目录。连续编号可以匹配没写季数的 `EP288` 等单集。免确认新建需要单独授权，并由你直接发出明确的自动下载指令，目录和起始集都能唯一确定。在会话里修改已有订阅仍需确认。

[资源订阅 · 桌面](docs/images/zh-CN/follows.png) · [资源订阅 · 手机](docs/images/zh-CN/follows-phone.png) · [会话追更 · 桌面](docs/images/zh-CN/chat-follow.png) · [会话追更 · 手机](docs/images/zh-CN/chat-follow-phone.png)

[桌面版资源对比表](docs/images/zh-CN/resource-table.png)

[桌面技能库](docs/images/zh-CN/skills.png) · [手机技能库](docs/images/zh-CN/skills-phone.png) · [按助手管理](docs/images/zh-CN/skill-details.png) · [手机详情](docs/images/zh-CN/skill-details-phone.png)

**助手授权**

点 **添加授权**，在已连接的 Hermes 地址下选择助手，设置权限后点 **授权并接入**，全程留在 Aleph。等一两分钟，再开新会话试搜。

直连 Hermes 时，默认助手显示 Hermes 标志。接入 Hostower v0.49.0 或更高版本的会话令牌后，Aleph 会核对双向绑定、实例和助手身份。匹配时显示你在 Hostower 里设置的头像，其余情况使用固定的备用头像。每份授权仍然独立。

- 使用 Hostower v0.48.0 或更高版本 和 Hermes 容器模板 1.1.1-3 时，在“已安装”里从任一端发起绑定。Hostower 通过同机 Docker 专网、已核对的跨主机隧道或 HTTPS 配置聊天连接和回连。资源权限仍需按助手单独授予。原有手动 HTTPS 连接可继续使用。
- **独立部署**。点 **连接 Hermes → 控制台**，填写控制台地址、专用的 `HERMES_DASHBOARD_SESSION_TOKEN` 和 Hermes 能访问的 Aleph 地址。控制台令牌有管理权限，只连接可信实例。也可以选择已启用 `aleph-link` 的网关。

<p align="center"><img src="docs/images/zh-CN/assistants.png" alt="在手机上选择直连的 Hermes 助手" width="310" /> <img src="docs/images/zh-CN/create-assistant.png" alt="在指定实例新建智能体" width="310" /></p>

仍可手动配置。接好 Hostower v0.46.0 或更高版本的会话令牌后，还能按主机和实例选择助手、创建智能体，或点 **在 Hostower 配对**，由所有者在新窗口确认和审批。原有授权和额度保持不变。每份授权最多选 20 个目录，每小时保存上限可设为 1 到 20 次，默认 10 次。所有助手合计每小时最多保存 20 次。

修改智能体时，如果没有看到模型清单，可点 **重新读取模型**。Aleph 会保留当前选择，按智能体及其实例分别核对模型和思考强度。

删除直连 Hermes 的话题时，默认同时删除对应的远端会话和分支。取消勾选 **同时删除 Hermes 会话** 可保留远端记录。对于旧话题，Aleph 会先核对会话编号。远端未确认删除时，本地记录保留，可以重试。

在 **资源搜索** 里给每位助手单独发一把密钥，默认只搜索，无需连接 Lumibox。允许下载时，选 **逐次确认** 或 **自动保存**，再指定目录和每小时上限。每把密钥都能单独更换或撤销。v0.13.0 的原有密钥仍可直接保存，直到你更改授权。在 **下载任务 → 保存请求** 里可以确认或拒绝，若 Aleph 检测到同一目录有相似下载（包括其他助手的请求），即使是自动保存也要你确认。结果不明时先核对下载任务，以免重复提交。

可以为电影、剧集、动漫、漫画和小说分别指定首选目录。逐次确认时，Aleph 会把推荐项排在最上方。点目录展开所有授权选项，每条资源可以单独改选。多目录且没有推荐或指定位置时，先选目录才能确认。

**在会话里确认下载**

选择 **逐次确认** 后，可以在回复下方的卡片里选目录，确认或拒绝下载。委派给其他助手时，使用实际接单助手的权限、目录和额度。卡片与 **下载任务 → 保存请求** 同步。若 Aleph 无法核实请求来自哪条会话，请在下载任务里处理。

影视作品还可修改片名、年份和封面，或在授权目录下指定一层子目录。请核对更新后的预览再确认。

[桌面卡片](docs/images/zh-CN/download-card.png) · [手机卡片](docs/images/zh-CN/download-card-phone.png) · [手机查看相似下载](docs/images/zh-CN/requests-phone.png)

![确认是否另存相似下载](docs/images/zh-CN/requests.png)

只想提供搜索服务时，可以用独立密钥运行 `aleph -search-only`，无需启动 Aleph 网页。详见[使用指南](docs/guide.md)。

## 快速开始

需要 Docker 和 Compose v2。

```sh
git clone https://github.com/tsienwan/aleph.git
cd aleph
docker compose up -d
docker compose logs aleph
```

打开 <http://127.0.0.1:8660>，填日志里的设置码，设好密码，把密钥录进验证器应用。然后在**设置**里接上你的服务。

想先看看界面，可以用演示数据运行（需要 Go 1.26+ 和 Node 24+）：

```sh
cd web && npm ci && npm run build && cd ..
go run ./cmd/aleph -demo
```

## 在别的设备上用

没给公开地址之前，Aleph 只能在 `127.0.0.1` 打开。把它放到启用 HTTPS 的反向代理后面，并在 `docker-compose.yml` 里写上地址：

```yaml
    command: ["-public-url", "https://aleph.example.com"]
```

用 Caddy 的话，整个站点配置就是：

```
aleph.example.com {
    reverse_proxy 127.0.0.1:8660
}
```

Passkey、装到主屏幕、离线内容、推送通知和快捷指令自动入账都需要 HTTPS。

## 启动选项

| 选项 | 作用 |
| --- | --- |
| `-public-url` | 对外访问的地址，例如 `https://aleph.example.com` |
| `-alt-urls` | 备用地址：也能打开 Aleph 的其他地址，空格或逗号分隔，最多 10 个。比如经另一台更快的机器中转的 `https://cn.aleph.example.com`。必须是 https，并且是对外地址的子域名。Passkey 在每个地址上都能用，登录要各登一次。 |
| `-remux-cache-gb` | 转换好的视频最多占多少空间（默认 20 GB，0 表示不转换） |
| `-no-hosts` | 彻底禁用主机：没有主机的开关、页签和设置，也不能连接 Hostower。适合给不管服务器的人单独装一个。 |
| `-reset-login` | 清掉密码、动态码、Passkey 和收通知的设备，重新做首次设置 |
| `ALEPH_KEY` | 环境变量：加密令牌用的口令。正式使用时请设置，否则密钥就放在数据目录里。 |
| `ALEPH_MANAGED_BY` | 环境变量：由谁安装并负责更新，例如 `hostower`。设了以后 Aleph 只看有没有新版本，不自己升级。 |

备份整个数据卷就行，设置、进度、聊天记录和角色记忆都在里面。

## 更新

Aleph 每 6 小时去 GitHub 看一次有没有新版本。在**设置 → 更新**里点一下就升级，也可以打开自动升级。每个版本都会校验签名。新程序启动失败时，Aleph 会尝试换回旧程序。用 Hostower 安装的，在 Hostower 里更新。

**从 v0.18.0 升级前**，请停服备份整个数据目录，并保留原来的 `ALEPH_KEY`（如有）。账本和快捷指令设置加密保存在 `ledger.json`，普通设置备份不包含这个文件。已有格式 1 的账本会迁移到格式 2，原记录全部保留为支出。回退时请恢复升级前的完整备份和原密钥。

## 安全

- 用密码加动态码登录，或者用 Passkey。改敏感设置要当场再输一次动态码。
- 外部服务的令牌只留在服务器上，用 AES-256-GCM 加密，不会发给浏览器。改了服务地址就要重新填令牌。
- 记账设备的配对密钥只能新增账目，180 天后失效。设备丢失时，请在 **记账设备** 中撤销。
- 来自文件、Agent 和其他服务的内容按纯文本或在沙箱里显示。不从第三方 CDN 加载任何东西。
- 你同意后，角色才能看到你正在看的内容，看不到后面的情节。

发现漏洞请私下报告：[SECURITY.zh-CN.md](SECURITY.zh-CN.md)。

## 文档

| 文档 | 内容 |
| --- | --- |
| [docs/guide.md](docs/guide.md) | 每一项功能的详细说明 |
| [AGENTS.md](AGENTS.md) | 改代码的规则，给人也给 AI 助手 |
| [CHANGELOG.zh-CN.md](CHANGELOG.zh-CN.md) | 每个版本的变化 |

## 开发

后端是 Go，只用标准库；前端是 React 和 TypeScript，构建后嵌进程序里。

```sh
cd web && npm ci && npm run build && cd ..
go run ./cmd/aleph
go run ./tools/check
```

`cmd/aleph-node` 是一个小节点，用来接入别的机器上的 Codex CLI。

## 致谢

- 作品资料和图片可以来自 [TMDB](https://www.themoviedb.org/)、[Bangumi](https://bgm.tv/) 和 [Open Library](https://openlibrary.org/)。本产品使用 TMDB 和 TMDB API，但未获 TMDB 认可、认证或以其他方式批准。
- 天气数据来自 [Open-Meteo](https://open-meteo.com/)（CC BY 4.0）。
- 字体：Inter、思源黑体（Noto Sans SC）和 Geist Mono（SIL Open Font License）。
- 用到了 React、three.js、pdf.js、Lucide 和 Vite。

## 许可证

[AGPL-3.0](LICENSE)
