# Aleph

[简体中文](README.zh-CN.md) | **繁體中文** | [English](README.md) | [日本語](README.ja.md) | [한국어](README.ko.md) | [Français](README.fr.md) | [Deutsch](README.de.md)

**影視、漫畫、小說、檔案、AI Agent 和伺服器，都在一個應用程式裡。** 自行部署，一個人使用，優先為手機設計。

![首頁：繼續看，小葵在角落裡](docs/images/zh-CN/home.png)

Aleph 是你自己那些服務的入口。內容和檔案來自 [Lumibox](https://github.com/tsienwan/lumibox)，主機狀態來自 [Hostower](https://github.com/tsienwan/hostower)，聊天可接 Hermes、OpenClaw 或 Codex，也能經 Hostower 和各台主機上的助手聊，有哪個就接哪個。你可以從四位 3D 小夥伴中選一位，陪你看片、讀書。

名字取自希伯來字母表的第一個字母，也取自那篇同名小說：從一個點看到一切。

目前版本：**v0.28.0**（見 [CHANGELOG.zh-CN.md](CHANGELOG.zh-CN.md)）。尚未做過外部安全評審。

**搭配其他服務使用**

Aleph 可直接搜尋 Prowlarr 並儲存至 Lumibox，無須執行 Hermes。使用 Lumibox v0.7.0 以上版本，連線中斷後可查詢原請求是否已被接受，Aleph 不會自動重送。

## 功能

| 方面 | 能做什麼 |
| --- | --- |
| 影片 | 播放媒體庫裡的影片：拖曳、連播、記錄進度，支援外掛和內嵌字幕。可以倍速、子母畫面、跳過片頭片尾、定時停止。瀏覽器無法播放的格式用 ffmpeg 轉換。 |
| 漫畫、小說、PDF | 連續捲動、單頁、雙頁並排，由左往右或由右往左。小說支援 txt、md、epub，有目錄、書籤、書內搜尋和朗讀，可以調整字級和背景。 |
| 檔案 | 瀏覽、預覽、上傳、重新命名、刪除 Lumibox 裡的檔案。 |
| 搜尋和下載 | 按 Ctrl+K 直接開啟作品、對話、主機或某項設定。搜尋自己的檔案，或搜尋你自己的 Prowlarr、Jackett、Torznab 索引，由 Lumibox 去下載。也可以讓 Hermes 這樣的 Agent 幫你找，挑好了就存進你允許的目錄。Android 上可以把連結分享給 Aleph。Aleph 不自帶任何資源站。 |
| 作品資料 | 從 TMDB、Bangumi、Open Library 查封面、簡介、演職人員和評分，封面和標準的資料檔（`movie.nfo` 這類）可以存進作品的資料夾。 |
| 整理媒體庫 | 下載前預覽檔名和儲存位置，未存完的檔案可以重試。重新命名作品時，可一併更改各集和字幕的檔名。點選演職人員，還能查看媒體庫裡的其他相關作品。 |
| 離線 | 把作品儲存到這台裝置上，沒有網路也能開啟。 |
| Agent | 和 Hermes、OpenClaw、Codex 聊天，可以傳圖片和檔案，看得到它們用了什麼工具，Hermes 做的圖片、PDF、PPT、Word、試算表和網頁直接在對話裡看，它有事會問你，危險的步驟由你批准。要發布的內容先成草稿，你確認後才發。對話可以搜尋，也能存成 Markdown。填上 Hostower 的對話權杖，那邊和助手的對話也會出現在這裡，能接著聊；對話仍然只存在 Hostower。 |
| Apple 捷徑 | 在 iPhone、iPad 和支援捷徑的 Mac 上，可選用 12 項任務，包括聽寫訊息、整理行程和將發票歸檔到 Lumibox。 |
| 我的帳本 | 在任何裝置上記錄人民幣收支，分別選擇付款或收款方式和對應帳戶。可依日期、週或月查看結餘、收入來源和支出分類。 |
| 主機 | 查看伺服器的處理器、記憶體、磁碟和流量，連不上或快滿了會提醒。要在主機上做什麼，跟 Agent 說就行，批准只在 Hostower 裡進行。預設不顯示，在**設定 → 一般**裡打開。 |
| 3D 小夥伴 | 能聊你正在看的片段，記得你說過的事，也知道天氣。你可以選用相容於 OpenAI API 的聊天模型，每天的費用有上限。角色沒有使用工具的權限，無法操作你的檔案。 |
| 足跡 | 每天看了多久、看過和看完了哪些，只記在你自己的 Aleph 裡。不知道看什麼時隨便挑一部。 |
| 提醒 | 鈴鐺和推播通知：需要你處理的事、作品更新、下載完成、新裝置登入。 |
| 備份和帳號 | 匯出加密備份，或者每天自動傳一份到 Lumibox；驗證器遺失時可以用恢復碼登入。 |
| 介面 | 七種語言，淺色和深色外觀，五種主題色，可以安裝到手機和電腦桌面。切換頁面時頂端列會重新顯示，登出和刪除金鑰等操作都有獨立按鈕。 |

## 截圖

截圖裡的作品、主機和對話都是虛構的。

**手機上**

![手機上](docs/images/zh-CN/phone.png)

| **和 Agent 聊天，看得到它做了什麼** | **一眼看完各台主機** |
| --- | --- |
| ![和 Agent 聊天，看得到它做了什麼](docs/images/zh-CN/agent.png) | ![一眼看完各台主機](docs/images/zh-CN/hosts.png) |

**影片庫**

![影片庫](docs/images/zh-CN/media.png)

**檔案操作**

在電腦上以滑鼠右鍵點選檔案或資料夾，在觸控螢幕上長按，或使用鍵盤按 Shift+F10。格狀和清單檢視使用相同的選單。只有可寫入的資料夾才會顯示重新命名和刪除。 [查看手機長按選單](docs/images/zh-CN/files-phone.png)

![在格狀檢視中以滑鼠右鍵開啟檔案選單](docs/images/zh-CN/files.png)

**選擇角色**

在 **設定 → 角色** 點選頭像即可切換。小葵（Claude）、瀾瀾（DeepSeek）、霜翎（ChatGPT）和星鈴（Gemini）各有不同的造型與動作。括號內的名稱是設計靈感。選擇只會儲存在目前的瀏覽器，切換時會保留原有的聊天模型、對話與記憶。

[在手機上選擇角色](docs/images/zh-CN/character-phone.png)

**捷徑與帳本**

在支援的 Apple 裝置上開啟 **設定 → 捷徑資料庫**。Aleph 提供手動建立步驟，沒有內建範本。如果已有可信任的 iCloud 分享連結，可在 **加入與設定** 儲存連結，點選 **取得捷徑**，再到系統中確認加入。傳送訊息前，可透過頭像與執行個體名稱確認接收的智慧體。

[桌面版設定](docs/images/zh-CN/shortcut-setup.png) · [手機選擇接收者](docs/images/zh-CN/shortcut-recipient-phone.png) · [手機版捷徑資料庫](docs/images/zh-CN/shortcuts-phone.png)

會傳送訊息的捷徑可分別指定接收者。若 Hostower 允許你建立智慧體，主要智慧體可以建議將任務交給專屬助手。你可以先查看建議、修改設定，再送出審核。新助手上線後，由你決定是否將這項任務交給它。

**輕點背面兩下就能記帳**。透過 HTTPS 開啟自己的 Aleph，在捷徑資料庫中選取 **隨手記帳 → 加入與設定 → 自動入帳**。依照畫面上的步驟在 Apple 的「捷徑」App 中手動建立捷徑並配對裝置，再將捷徑指定給 iPhone 的「背面輕點 → 點兩下」。Mac 可以設定鍵盤快速鍵。請勿分享含有配對金鑰的捷徑。

請只在單筆交易的明細頁面執行。裝置會自動擷取螢幕畫面，在本機辨識後，將整個畫面的文字傳送到你的 Aleph。截圖不會上傳，也不必存進照片圖庫。資料明確的人民幣收支會直接入帳，無須開啟網頁或呼叫智慧體。資料不明確或疑似重複時，在捷徑裡核對即可。想逐筆確認，可選 **網頁核對**。

在**設定 → 我的帳本**輸入一筆收支，或貼上從螢幕截圖擷取的文字。核對金額和收支方向後再入帳。可依日期範圍匯出未加密的 JSON 明細。只有你主動傳送時，智慧體才會收到摘要。

| **捷徑資料庫** | **收入、支出和結餘** |
| --- | --- |
| ![捷徑資料庫](docs/images/zh-CN/shortcuts.png) | ![收入、支出和結餘](docs/images/zh-CN/ledger.png) |

**讓 Hermes 主動聯絡你**

在 Hermes 一對一對話中，點右上角的 **更多 → 主動聯絡**。每位智慧體預設關閉。開啟後，可以分別選擇追蹤話題、分享推薦或日常閒聊，並設定檢查間隔、每日訊息上限和勿擾時段。

Aleph 會在背景檢查，關閉網頁後也能運作。每次檢查都可能消耗模型用量。智慧體只在有合適話題時傳送訊息，沒收到回覆就不會追問。

直接連線時請將 `aleph-link` 更新至 1.2.0 或更新版本。透過 Hostower v0.51.0 或更新版本連線時，需要受管理的 Hermes 容器。主機不能設為高敏感度，對話權杖在該主機上的權限須允許自動執行。

[手機版設定](docs/images/zh-CN/proactive-phone.png) · [電腦版主動訊息](docs/images/zh-CN/proactive.png)

**Hermes 技能**

開啟 **設定 → 技能庫 → 資源搜尋與儲存**，選擇 Hermes 執行個體與助手，即可安裝、更新或移除技能。每個執行個體都需要直接連線至支援技能管理的 `aleph-link` 外掛，可安裝版本由各自的外掛提供。更新前也能管理助手權限。安裝與移除技能都不會改變授權。

搜尋到多筆資源時，Aleph 預設請助手用表格比較序號、名稱、做種數、大小和來源，彙整其他助手的結果時也一樣。手機上會將來源顯示在名稱下方。舊回覆中格式相符的清單也會顯示為表格，一次列出全部結果。複製回覆時會保留原文中的候選編號。

**從表格下載**。點選每列最後的下載圖示，核對本輪搜尋結果。再次點選同一筆會回到對話中待確認的請求。拒絕後，仍有效的結果可重新點選，建立新的請求。結果過期時，請讓助手重新搜尋。沒有搜尋紀錄的舊訊息仍可按名稱搜尋，比對來源和大小。Aleph 不會直接使用對話中的連結。

**核對下載預覽**。先查看媒體庫裡已有的版本。影視作品可以修改片名、年份、季數和集數，也可以重新選擇作品，核對封面與簡介。最外層目錄可選「自動」「僅片名」或「片名（年份）」，作品資料會保留年份。目前的網路硬碟連線可記住修正的片名與目錄格式，也能撤銷。

[本輪搜尋 · 桌面](docs/images/zh-CN/resource-candidates.png) · [本輪搜尋 · 手機](docs/images/zh-CN/resource-candidates-phone.png) · [下載預覽 · 桌面](docs/images/zh-CN/save-preview.png) · [下載預覽 · 手機](docs/images/zh-CN/save-preview-phone.png)

**資源訂閱**。在搜尋結果或預覽中點選「訂閱」，到 **下載任務** 管理。預設有更新時通知你。指定季數和有自動儲存權限的助手後，可自動儲存明確相符的單集。影視訂閱可以帶入預覽裡修正的儲存片名、資料年份與目錄格式，已有的訂閱也能修改。搜尋名稱和年份篩選保持獨立。

**在對話中追蹤新集數**。傳送 `Follow 《星川漫遊》` 給有儲存權限的助手，在卡片中核對起始集數與目錄。連續編號可比對未標示季數的 `EP288` 等單集。免確認建立訂閱需要另外授權，並由你直接用簡體中文發出明確的自動下載指令，目錄與起始集數都能唯一確定。在對話中修改已有的訂閱仍需確認。

[資源訂閱 · 桌面](docs/images/zh-CN/follows.png) · [資源訂閱 · 手機](docs/images/zh-CN/follows-phone.png) · [對話追蹤 · 桌面](docs/images/zh-CN/chat-follow.png) · [對話追蹤 · 手機](docs/images/zh-CN/chat-follow-phone.png)

[電腦版資源比較表](docs/images/zh-CN/resource-table.png)

[桌面版技能庫](docs/images/zh-CN/skills.png) · [手機版技能庫](docs/images/zh-CN/skills-phone.png) · [依助手管理](docs/images/zh-CN/skill-details.png) · [手機版詳細資料](docs/images/zh-CN/skill-details-phone.png)

**助手授權**

點選 **新增授權**，在已連線的 Hermes 位址下選擇助手，設定權限後按 **授權並接入**，全程留在 Aleph。等一兩分鐘，再開新對話試搜。

直接連線到 Hermes 時，預設助手顯示 Hermes 標誌。接入 Hostower v0.49.0 或更新版本的對話權杖後，Aleph 會核對雙向綁定、執行個體和助手身分。相符時顯示你在 Hostower 裡設定的頭像，其餘情況使用固定的備用頭像。每份授權仍然獨立。

- 使用 Hostower v0.48.0 或更新版本 和 Hermes 容器範本 1.1.1-3 時，從「已安裝」中任一端發起綁定。Hostower 透過同機 Docker 專用網路、經驗證的跨主機通道或 HTTPS 設定聊天連線與回連。資源權限仍須為每位助手分別授予。原有手動 HTTPS 連線可繼續使用。
- **獨立部署**。點選 **連接 Hermes → 控制台**，填入控制台位址、專用的 `HERMES_DASHBOARD_SESSION_TOKEN` 和 Hermes 能存取的 Aleph 位址。控制台權杖有管理權限，請只連接可信任的執行個體。也可以選擇已啟用 `aleph-link` 的閘道。

<p align="center"><img src="docs/images/zh-CN/assistants.png" alt="在手機上選擇直接連線的 Hermes 助手" width="310" /> <img src="docs/images/zh-CN/create-assistant.png" alt="在指定執行個體建立智慧體" width="310" /></p>

仍可手動設定。連接 Hostower v0.46.0 或更新版本的對話權杖後，還能依主機和執行個體選擇助手、建立智慧體，或點選 **在 Hostower 配對**，由擁有者在新視窗確認和核准。原有授權和額度保持不變。每份授權最多選 20 個目錄，每小時儲存上限可設為 1 到 20 次，預設 10 次。所有助手合計每小時最多儲存 20 次。

修改智慧體時，若沒有看到模型清單，可點選 **重新讀取模型**。Aleph 會保留目前的選擇，依智慧體與執行個體分別核對模型與思考強度。

刪除直連 Hermes 的話題時，預設會一併刪除對應的遠端工作階段和分支。取消勾選 **同時刪除 Hermes 工作階段** 可保留遠端紀錄。對於舊話題，Aleph 會先核對工作階段編號。遠端未確認刪除時，本機紀錄會保留，可稍後重試。

在 **資源搜尋** 裡為每個助手各發一把金鑰，預設僅搜尋，不必連接 Lumibox。允許下載時，選擇 **逐次確認** 或 **自動儲存**，再指定資料夾和每小時上限。每把金鑰都能單獨更換或撤銷。v0.13.0 的原有金鑰仍可直接儲存，直到你變更授權。在 **下載任務 → 儲存請求** 裡可以確認或拒絕，若 Aleph 偵測到同一資料夾有相似下載（包括其他助手的請求），即使是自動儲存也要你確認。結果不明時請先核對下載任務，以免重複提交。

可為電影、影集、動漫、漫畫和小說分別指定偏好目錄。逐次確認時，Aleph 會把推薦項目排在最上方。按一下目錄展開所有授權選項，每筆資源都能單獨改選。若有多個目錄，卻沒有推薦或指定位置，請先選目錄再確認。

**在對話中確認下載**

選擇 **逐次確認** 後，可以在回覆下方的卡片選擇目錄，確認或拒絕下載。委派給其他助手時，會使用實際執行任務的助手的權限、目錄與額度。卡片與 **下載任務 → 儲存請求** 同步。若 Aleph 無法確認請求來自哪個對話，請在下載任務中處理。

影視作品還可以修改片名、年份與封面，或在授權目錄下指定一層子目錄。請核對更新後的預覽再確認。

[桌面版卡片](docs/images/zh-CN/download-card.png) · [手機版卡片](docs/images/zh-CN/download-card-phone.png) · [在手機上檢查相似下載](docs/images/zh-CN/requests-phone.png)

![確認是否另存相似下載](docs/images/zh-CN/requests.png)

若只需要搜尋服務，可使用獨立金鑰執行 `aleph -search-only`，無須啟動 Aleph 網頁。詳見[使用指南（簡體中文）](docs/guide.md)。

## 快速開始

需要 Docker 和 Compose v2。

```sh
git clone https://github.com/tsienwan/aleph.git
cd aleph
docker compose up -d
docker compose logs aleph
```

開啟 <http://127.0.0.1:8660>，填入日誌裡的設定碼，設好密碼，把金鑰加進驗證器應用程式。然後在**設定**裡接上你的服務。

想先看看介面，可以用示範資料執行（需要 Go 1.26+ 和 Node 24+）：

```sh
cd web && npm ci && npm run build && cd ..
go run ./cmd/aleph -demo
```

## 在其他裝置上使用

還沒給公開網址之前，Aleph 只能在 `127.0.0.1` 開啟。把它放到啟用 HTTPS 的反向代理後面，並在 `docker-compose.yml` 裡寫上網址：

```yaml
    command: ["-public-url", "https://aleph.example.com"]
```

用 Caddy 的話，整個站點設定就是：

```
aleph.example.com {
    reverse_proxy 127.0.0.1:8660
}
```

Passkey、安裝到主畫面、離線內容、推播通知和捷徑自動入帳都需要 HTTPS。

## 啟動選項

| 選項 | 作用 |
| --- | --- |
| `-public-url` | 對外存取的網址，例如 `https://aleph.example.com` |
| `-alt-urls` | 備用位址：也能開啟 Aleph 的其他位址，以空格或逗號分隔，最多 10 個。例如經另一台更快的機器中轉的 `https://cn.aleph.example.com`。必須是 https，而且是對外位址的子網域。Passkey 在每個位址上都能用，登入要各登一次。 |
| `-remux-cache-gb` | 轉換好的影片最多占多少空間（預設 20 GB，0 表示不轉換） |
| `-no-hosts` | 徹底停用主機：沒有主機的開關、分頁和設定，也不能連線 Hostower。適合給不管伺服器的人單獨裝一個。 |
| `-reset-login` | 清除密碼、動態碼、Passkey 和接收通知的裝置，重新進行首次設定 |
| `ALEPH_KEY` | 環境變數：加密權杖用的口令。正式使用時請設定，否則金鑰就放在資料目錄裡。 |
| `ALEPH_MANAGED_BY` | 環境變數：由誰安裝並負責更新，例如 `hostower`。設了以後 Aleph 只看有沒有新版本，不自己升級。 |

備份整個資料卷即可，設定、進度、聊天記錄和角色記憶都在裡面。

## 更新

Aleph 每 6 小時去 GitHub 看一次有沒有新版本。在**設定 → 更新**裡點一下就升級，也可以打開自動升級。每個版本都會驗證簽章。新程式啟動失敗時，Aleph 會嘗試切回舊程式。用 Hostower 安裝的，在 Hostower 裡更新。

**從 v0.18.0 升級前**，請停止服務並備份整個資料目錄，保留原本的 `ALEPH_KEY`（如有）。帳本和捷徑設定加密儲存在 `ledger.json`，一般設定備份不包含這個檔案。若已有格式 1 的帳本，升級至格式 2 時會將所有舊紀錄保留為支出。降版時請還原升級前的完整備份和原金鑰。

## 安全

- 用密碼加動態碼登入，或者用 Passkey。修改敏感設定要當場再輸入一次動態碼。
- 外部服務的權杖只留在伺服器上，用 AES-256-GCM 加密，不會傳給瀏覽器。改了服務網址就要重新填寫權杖。
- 記帳裝置的配對金鑰只能新增帳目，180 天後失效。裝置遺失時，請在 **記帳裝置** 中撤銷。
- 來自檔案、Agent 和其他服務的內容按純文字或在沙箱裡顯示。不從第三方 CDN 載入任何東西。
- 經你同意後，角色才能看到你正在看的內容，看不到後面的情節。

發現漏洞請私下回報：[SECURITY.zh-CN.md](SECURITY.zh-CN.md)。

## 文件

| 文件 | 內容 |
| --- | --- |
| [docs/guide.md](docs/guide.md) | 每一項功能的詳細說明（簡體中文） |
| [AGENTS.md](AGENTS.md) | 修改程式碼的規則，給人也給 AI 助手（簡體中文） |
| [CHANGELOG.zh-CN.md](CHANGELOG.zh-CN.md) | 每個版本的變化 |

## 開發

後端是 Go，只用標準函式庫；前端是 React 和 TypeScript，建置後嵌進程式裡。

```sh
cd web && npm ci && npm run build && cd ..
go run ./cmd/aleph
go run ./tools/check
```

`cmd/aleph-node` 是一個小節點，用來接入其他機器上的 Codex CLI。

## 致謝

- 作品資料和圖片可以來自 [TMDB](https://www.themoviedb.org/)、[Bangumi](https://bgm.tv/) 和 [Open Library](https://openlibrary.org/)。本產品使用 TMDB 和 TMDB API，但未獲 TMDB 認可、認證或以其他方式核准。
- 天氣資料來自 [Open-Meteo](https://open-meteo.com/)（CC BY 4.0）。
- 字型：Inter、思源黑體（Noto Sans SC）和 Geist Mono（SIL Open Font License）。
- 用到了 React、three.js、pdf.js、Lucide 和 Vite。

## 授權條款

[AGPL-3.0](LICENSE)
