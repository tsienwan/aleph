# Aleph

[简体中文](README.zh-CN.md) | [繁體中文](README.zh-TW.md) | **English** | [日本語](README.ja.md) | [한국어](README.ko.md) | [Français](README.fr.md) | [Deutsch](README.de.md)

**One app for your films, comics, novels, files, AI agents and servers.** Self-hosted, for one person, and made for the phone first.

![Home page: continue watching, with Sunny in the corner](docs/images/en/home.png)

Aleph is the front door to services you run yourself. Media and files come from [Lumibox](https://github.com/tsienwan/lumibox), host status from [Hostower](https://github.com/tsienwan/hostower), and chat from Hermes, OpenClaw or Codex, or from the agents on your hosts through Hostower. Connect only the ones you have. Sunny, a small 3D companion, keeps you company while you watch and read.

The name is the first letter of the Hebrew alphabet, and the Aleph of the short story: a point from which you can see everything.

Current version: **v0.20.2** (see [CHANGELOG.md](CHANGELOG.md)). It has not had an external security review.

**Using Aleph with other services**

Aleph can search Prowlarr and save to Lumibox without Hermes. With Lumibox v0.7.0 or later, Aleph can check whether a download was accepted after a connection drops. It never resends the request automatically.

## Features

| Area | What you get |
| --- | --- |
| Videos | Plays your library with seeking, episodes in a row, progress, external and embedded subtitles. Playback speed, picture-in-picture, intro and credits skipping, sleep timer. Formats a browser can't play are converted with ffmpeg. |
| Comics, novels, PDFs | Scroll, single page or two-page spread, left-to-right or right-to-left. Novels in txt, md and epub with chapters, bookmarks, in-book search, reading aloud, font size and background. |
| Files | Browse, preview, upload, rename and delete files in Lumibox. |
| Search and downloads | Press Ctrl+K to open a title, chat, host or setting. Search your own files, or your own Prowlarr, Jackett or Torznab indexer. Lumibox does the downloading. An Agent such as Hermes can also search for you and save what you pick, only in folders you allow. On Android you can share links to Aleph. Aleph ships with no download sites. |
| Title details | Look up covers, summaries, cast and ratings from TMDB, Bangumi or Open Library, and save the cover and a standard info file (such as `movie.nfo`) in the title's folder. |
| Library management | Preview names and destinations before downloading, retry incomplete transfers and rename a title along with its episodes and subtitles. Select a cast member to see their other work in your library. |
| Offline | Save a title to the device and open it without a connection. |
| Agents | Chat with Hermes, OpenClaw or Codex, with images and files. See the tools they use, answer their questions, and approve risky steps yourself. Open the images, PDFs, slides, documents, spreadsheets and web pages Hermes makes right in the chat. Review drafts before an agent publishes them. Search past chats and save them as Markdown. With a Hostower chat token, your Hostower chats with agents show up here too and you can continue them; they stay in Hostower. |
| Apple Shortcuts | On iPhone, iPad and supported Macs, choose from 12 tasks, including dictating a message, planning your day and filing invoices in Lumibox. |
| Personal ledger | Record income and expenses in CNY on any device. Choose how you paid or received money separately from the account. Review the balance, income sources and expense categories by date, week or month. |
| Hosts | CPU, memory, disk and traffic of your servers, with alerts when one goes offline or fills up. To get something done on a host, ask an agent; approval always happens in Hostower. Off until you turn it on in **Settings → General**. |
| Sunny | Talks about the scene or page you are on, remembers what you tell her and knows the weather. She uses any OpenAI-compatible model you choose, has a daily spending limit and has no tools, so she can't touch your things. |
| History | How long you watched and read each day, and what you finished, kept only in your own Aleph. When you can't decide, it picks something for you. |
| Notices | A bell and push notifications for things that need you, new episodes, finished downloads and new sign-ins. |
| Backup and account | Export an encrypted backup, or send one to Lumibox every day. Recovery codes get you in if you lose your authenticator. |
| Interface | Seven languages, light and dark themes, five accent colors, installable on phones and computers. The top bar returns when you change pages. Signing out and removing a key have dedicated buttons. |

## Screenshots

All titles, hosts and conversations in the screenshots are made up.

**On the phone**

![On the phone](docs/images/en/phone.png)

| **Chat with an agent and see what it did** | **Host status at a glance** |
| --- | --- |
| ![Chat with an agent and see what it did](docs/images/en/agent.png) | ![Host status at a glance](docs/images/en/hosts.png) |

**Video library**

![Video library](docs/images/en/media.png)

**File actions**

Right-click a file or folder, or press and hold on a touchscreen. The same menu works in list and grid views. With a keyboard, press Shift+F10. Rename and delete are available only in writable folders. [View the touch menu on a phone](docs/images/en/files-phone.png)

![File actions in grid view](docs/images/en/files.png)

**Shortcuts and the ledger**

Open **Settings → Shortcut library** on a supported Apple device. In **Setup**, save a trusted iCloud share link, then choose **Get Shortcut** and confirm in Shortcuts. Aleph includes instructions for creating each shortcut manually. It ships without installable templates. Use the avatar and instance name to check the recipient.

[Setup on desktop](docs/images/en/shortcut-setup.png) · [Recipient on phone](docs/images/en/shortcut-recipient-phone.png) · [Phone library](docs/images/en/shortcuts-phone.png)

Choose a recipient for each task that sends messages. If Hostower allows you to create agents, your main agent can suggest a specialist. Review the proposal, edit the settings and request approval. Once the new agent is online, you decide whether to assign it the task.

In **Settings → My ledger**, type an entry or paste text extracted from a screenshot. Check the amount and direction before saving. You can export the selected dates as unencrypted JSON. Aleph shares a summary with an agent only when you send it.

| **Shortcut library** | **Income, expenses and balance** |
| --- | --- |
| ![Shortcut library](docs/images/en/shortcuts.png) | ![Income, expenses and balance](docs/images/en/ledger.png) |

**Hermes skills**

Open **Settings → Skill library → Find and save resources**. Choose the Hermes instance and assistant to install, update or remove the skill. Each instance needs a direct connection with a compatible `aleph-link` plugin and offers its own version. You can manage access before updating. Installing or removing the skill leaves permissions unchanged.

When a search returns several matches, Aleph asks the assistant to compare them in a table with the row number, name, seeders, size and source. This also applies when the assistant summarizes a teammate’s results. On narrow screens, swipe across the table. The row number stays visible. Aleph can also display matching lists from earlier chats as tables. All results appear at once. Copy the original reply to see any candidate IDs it contains.

[Desktop library](docs/images/en/skills.png) · [Phone library](docs/images/en/skills-phone.png) · [Assistant settings](docs/images/en/skill-details.png) · [Phone settings](docs/images/en/skill-details-phone.png)

**Assistant access**

In **Add access**, choose the assistant under the address of the connected Hermes instance, set its permissions and choose **Grant & connect**. You can stay in Aleph throughout. Wait a minute or two, then try a search in a new conversation.

Direct Hermes connections show the Hermes logo for the default assistant. With a chat connection to Hostower v0.49.0 or later, Aleph uses the avatar you chose there after verifying the two-way binding, instance and assistant. Otherwise each agent gets a consistent fallback avatar. Permissions stay separate.

- With Hostower v0.48.0 or later and Hermes Docker template 1.1.1-3, open **Installed** and link the two containers from either app. Hostower sets up the chat connection and callback on a dedicated Docker network, a verified tunnel or HTTPS. Grant resource access separately for each assistant. Existing manual HTTPS connections still work.
- **Standalone Hermes**. Choose **Connect Hermes → Dashboard** and enter the Dashboard address, its dedicated `HERMES_DASHBOARD_SESSION_TOKEN` and the Aleph address reachable from Hermes. This token has administrative privileges. You can also use a gateway with `aleph-link` enabled.

<p align="center"><img src="docs/images/en/assistants.png" alt="Select a directly connected Hermes assistant on a phone" width="310" /> <img src="docs/images/en/create-assistant.png" alt="Create an assistant on a specific instance" width="310" /></p>

Manual setup remains available. A Hostower chat token (v0.46.0 or later) also lets you choose a host and instance, create a bot, or use **Pair in Hostower** with owner approval in a separate window. Existing grants keep their permissions and limits. Each grant allows up to 20 folders and 1–20 saves per hour (default 10). All assistants together can save up to 20 times per hour.

Deleting a direct Hermes chat also deletes its session and branches by default. Clear **Also delete the Hermes session** to keep them. For older chats, Aleph checks the exact session ID first. If Hermes does not confirm deletion, the local chat stays available for retry.

Under **Download search**, give each assistant its own key. New keys default to search only, even without Lumibox. To allow downloads, choose **Ask each time** or **Automatic saving**, then set folders and an hourly limit. You can rotate or revoke each key separately. Existing v0.13.0 keys keep direct access until you change it. Open **Downloads → Save requests** to approve or reject a request. If Aleph flags a similar download in the same folder, even from another assistant, you must approve it. If the outcome is unclear, check Downloads before trying again.

Set a preferred folder for movies, series, anime, comics and novels. When reviewing a request, open the folder menu to see all allowed folders, with the recommendation first. Each resource can go to a different folder. If several folders are available and none is suggested or selected, pick one before confirming.

**Review downloads in chat**

With **Ask each time**, choose a folder and approve or decline the download in the reply. Delegated requests use the permissions, folders and limits of the assistant that handles them. The card and **Downloads → Save requests** stay in sync. If Aleph cannot verify the originating chat, review the request in Downloads.

[Desktop card](docs/images/en/download-card.png) · [Phone card](docs/images/en/download-card-phone.png) · [Similar download on phone](docs/images/en/requests-phone.png)

![Reviewing a similar download](docs/images/en/requests.png)

For a search-only service without the Aleph web interface, run `aleph -search-only` with a separate key. See the [setup guide in Chinese](docs/guide.md).

## Quick start

You need Docker with Compose v2.

```sh
git clone https://github.com/tsienwan/aleph.git
cd aleph
docker compose up -d
docker compose logs aleph
```

Open <http://127.0.0.1:8660>, enter the setup code from the log, choose a password and add the key to an authenticator app. Then connect your services in **Settings**.

To look around without connecting anything, run it with demo data (needs Go 1.26+ and Node 24+):

```sh
cd web && npm ci && npm run build && cd ..
go run ./cmd/aleph -demo
```

## Use it from other devices

Aleph answers only on `127.0.0.1` until you give it a public address. Put it behind a reverse proxy with HTTPS and set the address in `docker-compose.yml`:

```yaml
    command: ["-public-url", "https://aleph.example.com"]
```

With Caddy, the whole site is:

```
aleph.example.com {
    reverse_proxy 127.0.0.1:8660
}
```

Passkeys, installing to the home screen, offline copies and push notifications all need HTTPS.

## Settings at start

| Option | Meaning |
| --- | --- |
| `-public-url` | Public address, for example `https://aleph.example.com` |
| `-alt-urls` | Other addresses that also open Aleph, separated by spaces or commas, up to 10. For example `https://cn.aleph.example.com`, relayed through a faster machine. Each must use https and be a subdomain of the public address. Passkeys work on all of them; you sign in on each one separately. |
| `-remux-cache-gb` | Disk space for converted videos (default 20 GB, 0 turns conversion off) |
| `-no-hosts` | Rules out hosts entirely: no switch, tab or settings for them, and Aleph refuses to connect to Hostower. For an Aleph you set up for someone who doesn't manage servers. |
| `-reset-login` | Clears the password, authenticator, passkeys and the devices that get notifications, then starts setup again |
| `ALEPH_KEY` | Environment variable: the passphrase that encrypts tokens on disk. Set it for real use; otherwise the key sits in the data directory. |
| `ALEPH_MANAGED_BY` | Environment variable: the tool that installed Aleph and handles its updates, for example `hostower`. Aleph then only checks for new versions. |

Back up the whole data volume. It holds your settings, progress, chats and Sunny's memory.

## Updates

Aleph checks GitHub for a new version every 6 hours. Install it from **Settings → Updates**, or turn on automatic updates there. Aleph verifies each release signature and tries the previous program if the new one fails to start. If Hostower installed Aleph, update it in Hostower instead.

**Before upgrading from v0.18.0**, stop Aleph and back up the full data directory. Keep the original `ALEPH_KEY` if set. The encrypted `ledger.json` holds both entries and shortcut settings and is excluded from regular settings backups. If you have a format 1 ledger, Aleph migrates its entries as expenses to format 2. To roll back, restore the full backup and original key.

## Security

- Sign in with a password plus an authenticator code, or with a passkey. Changing sensitive settings asks for a fresh code.
- Tokens stay on the server, encrypted with AES-256-GCM, and are never sent to the browser. Changing a service's address means entering its token again.
- Content from files, agents and other services is shown as plain text or in a sandbox. Nothing is loaded from third-party CDNs.
- Sunny sees what you are watching or reading only after you agree, and never what comes later in the story.

Please report vulnerabilities privately: [SECURITY.md](SECURITY.md).

## Documentation

| Document | Content |
| --- | --- |
| [docs/guide.md](docs/guide.md) | How everything works in detail (Chinese) |
| [AGENTS.md](AGENTS.md) | Rules for people and AI assistants who change the code (Chinese) |
| [CHANGELOG.md](CHANGELOG.md) | Release notes |

## Development

The backend is Go using only the standard library. The frontend is React and TypeScript, embedded into the binary.

```sh
cd web && npm ci && npm run build && cd ..
go run ./cmd/aleph
go run ./tools/check
```

`cmd/aleph-node` is the small node that connects Codex CLI on another machine.

## Credits

- Title data and images can come from [TMDB](https://www.themoviedb.org/), [Bangumi](https://bgm.tv/) and [Open Library](https://openlibrary.org/). This product uses TMDB and the TMDB APIs but is not endorsed, certified, or otherwise approved by TMDB.
- Weather data by [Open-Meteo](https://open-meteo.com/) (CC BY 4.0).
- Fonts: Inter, Noto Sans SC and Geist Mono (SIL Open Font License).
- Built with React, three.js, pdf.js, Lucide and Vite.

## License

[AGPL-3.0](LICENSE)
