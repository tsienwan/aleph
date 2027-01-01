# Aleph

[简体中文](README.zh-CN.md) | [繁體中文](README.zh-TW.md) | **English** | [日本語](README.ja.md) | [한국어](README.ko.md) | [Français](README.fr.md) | [Deutsch](README.de.md)

**One app for your films, comics, novels, files, AI agents and servers.** Self-hosted, for one person, and made for the phone first.

![Home page: continue watching, with Sunny in the corner](docs/images/en/home.png)

Aleph is the front door to services you run yourself. Media and files come from [Lumibox](https://github.com/tsienwan/lumibox), host status from [Hostower](https://github.com/tsienwan/hostower), and chat from Hermes, OpenClaw or Codex, or from the agents on your hosts through Hostower. Connect only the ones you have. Choose one of four 3D companions to keep you company while you watch or read.

The name is the first letter of the Hebrew alphabet, and the Aleph of the short story: a point from which you can see everything.

Current version: **v0.35.13** (see [CHANGELOG.md](CHANGELOG.md)). It has not had an external security review.

**Using Aleph with other services**

Aleph can search Prowlarr and save to Lumibox without Hermes. With Lumibox v0.7.0 or later, Aleph can check whether a download was accepted after a connection drops. It never resends the request automatically.

## Features

| Area | What you get |
| --- | --- |
| Videos | Plays your library with seeking, episodes in a row, progress, external and embedded subtitles. Playback speed, picture-in-picture, intro and credits skipping, sleep timer. Formats a browser can't play are converted with ffmpeg. |
| Comics, novels, PDFs | Scroll, single page or two-page spread, left-to-right or right-to-left. Novels in txt, md and epub with chapters, bookmarks, in-book search, reading aloud, font size and background. |
| Files | Browse, preview, upload, rename and delete files in Lumibox. Hidden folders require a one-time code or passkey to view or unhide in Aleph. Vaults that report an idle timeout unlock separately per device and vault. Confirmed video, comic and novel deletions clear the associated progress, favorites and bookmarks. |
| Search and downloads | Press Ctrl+K to open a title, chat, host or setting. Search your own files, or your own Prowlarr, Jackett or Torznab indexer. Lumibox does the downloading. An Agent such as Hermes can also search for you and save what you pick, only in folders you allow. On Android you can share links to Aleph. Aleph ships with no download sites. |
| Title details | Look up covers, summaries, cast and ratings from TMDB, Bangumi or Open Library, and save the cover and a standard info file (such as `movie.nfo`) in the title's folder. |
| Library management | Preview names and destinations before downloading, retry incomplete transfers and rename a title along with its episodes and subtitles. Select a cast member to see their other work in your library. |
| Offline | Download original uses the browser’s download manager. Choose Watch offline or Read offline under More to store a copy in this browser until you sign out. |
| Agents | Chat with Hermes, OpenClaw or Codex, with images and files. See the tools they use, answer their questions, and approve risky steps yourself. Open the images, PDFs, slides, documents, spreadsheets and web pages Hermes makes right in the chat. One-on-one chats suggest skills automatically. Confirm publication for each platform. Search past chats and save them as Markdown. With a Hostower chat token, your Hostower chats with agents show up here too and you can continue them; they stay in Hostower. |
| Apple Shortcuts | On iPhone, iPad and supported Macs, choose from 12 tasks, including dictating a message, planning your day and filing invoices in Lumibox. |
| Personal ledger | Record income and expenses in CNY on any device. Choose how you paid or received money separately from the account. Review the balance, income sources and expense categories by date, week or month. |
| Hosts | CPU, memory, disk and traffic of your servers, with alerts when one goes offline or fills up. To get something done on a host, ask an agent; approval always happens in Hostower. Off until you turn it on in **Settings → General**. |
| 3D companions | Discuss the scene or page you’re on, remember what you tell them and know the weather. You choose an OpenAI-compatible chat model with a daily spending cap. Companions have no tools and cannot manage your files. |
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

Click or drag the progress bar in the mini player to seek. The buttons beside Play skip back or forward 10 seconds.

[Mini player · Desktop](docs/images/en/mini-player.png) · [Mini player · Phone](docs/images/en/mini-player-phone.png)

**File actions**

Right-click a file or folder, or press and hold on a touchscreen. The same menu works in list and grid views. With a keyboard, press Shift+F10. Rename and delete are available only in writable folders. [View the touch menu on a phone](docs/images/en/files-phone.png)

Verify your identity under **Settings → General → Show hidden folders** to see hidden folders in place. They disappear again when you switch it off or after five minutes of inactivity. Unlock each vault separately.

Hidden folders · [Mobile](docs/images/en/hidden-phone.png) · [Desktop](docs/images/en/hidden.png)

![File actions in grid view](docs/images/en/files.png)

**Choose a companion**

Select a portrait in **Settings → Character**. Sunny (Claude), Lana (DeepSeek), Frost (ChatGPT) and Stella (Gemini) each have their own look and movements. The names in parentheses are design inspirations. Your choice is local to this browser. Switching characters keeps your chat model, conversations and memories intact.

[Choose a character on your phone](docs/images/en/character-phone.png)

**Shortcuts and the ledger**

Open **Settings → Shortcut library** on a supported Apple device. Aleph provides instructions for creating shortcuts manually and ships without installable templates. If you have a trusted iCloud share link, save it in **Setup**, choose **Get Shortcut** and confirm in Shortcuts. Use the avatar and instance name to check the recipient before sending a message.

[Setup on desktop](docs/images/en/shortcut-setup.png) · [Recipient on phone](docs/images/en/shortcut-recipient-phone.png) · [Phone library](docs/images/en/shortcuts-phone.png)

Choose a recipient for each task that sends messages. If Hostower allows you to create agents, your main agent can suggest a specialist. Review the proposal, edit the settings and request approval. Once the new agent is online, you decide whether to assign it the task.

**Record a transaction with a double tap.** Open your Aleph site over HTTPS and select **Quick entry → Setup → Auto-save** in the shortcut library. Follow the steps to create the shortcut manually in Apple Shortcuts and pair your device. Assign it to **Back Tap → Double Tap** on your iPhone or to a keyboard shortcut on your Mac. Keep any shortcut containing your pairing key private.

Run it only when viewing the details of a single transaction. Your device takes a screenshot, reads it locally and sends the full text on the screen to your Aleph. The image stays on your device and doesn’t need to be saved to Photos. Clear CNY transactions go straight into the ledger without opening a web page or calling an agent. Shortcuts prompts you to check unclear entries and possible duplicates. Choose **Review on web** if you prefer to check every entry.

In **Settings → My ledger**, type an entry or paste text extracted from a screenshot. Check the amount and direction before saving. You can export the selected dates as unencrypted JSON. Aleph shares a summary with an agent only when you send it.

| **Shortcut library** | **Income, expenses and balance** |
| --- | --- |
| ![Shortcut library](docs/images/en/shortcuts.png) | ![Income, expenses and balance](docs/images/en/ledger.png) |

**Let Hermes start a conversation**

In a one-on-one Hermes chat, open **More → Proactive messages**. This is off by default for every agent. Choose follow-ups, suggestions or small talk, then set the time between checks, a daily message limit and quiet hours for that agent.

Aleph checks in the background even when the browser is closed. Each check may use your model quota. The agent writes only when it has something relevant to say and waits for a reply before reaching out again.

For direct connections, update `aleph-link` to 1.2.0 or later. Hostower v0.51.0 or later supports this feature for managed Hermes containers. The chat token must allow unattended runs on that host. High-sensitivity hosts are excluded.

[Phone settings](docs/images/en/proactive-phone.png) · [Proactive message on desktop](docs/images/en/proactive.png)

**Draft posts and video scripts with agents**

In a one-on-one chat, ask for a Xiaohongshu post and a Douyin script using the same photos. The composer shows the skill and lets you switch to regular chat. Open **Creator studio → Create with agents** to assign connected agents manually. Choose Xiaohongshu, Douyin, Bilibili, TikTok or a custom platform for posts or video scripts.

A single platform has five steps from planning to review and final copy. For 2–8 platforms, plan the topic and visual direction once, then adapt, review and finish each version separately. **Use previous messages** lets you pick text and pictures. Only the first agent gets the images. Set aspect ratio, length and style in **Version notes**. Each step opens a new chat and produces text. Assign different agents to the last three steps on each platform.

Leaving pauses automatic handoff. Resume submitted steps of a multi-platform project in Creator studio. Unsubmitted edits are lost. Use **Save work** and **View work** to edit each version. Confirm each publication separately.

In **Settings → Credentials → Publishing accounts**, add multiple accounts per platform and label their topics. For Xiaohongshu and Douyin, use the optional [remote browser](docker-compose.browser.yml) or the local Chrome extension. Choose **Prepare to publish**, check the signed-in account, text and media, then confirm once. Complete platform verification if prompted. Check the creator page before retrying an uncertain submission. Bilibili and TikTok use manual publishing.

Preview selected media and archive shared assets, references and account-specific versions in a writable Lumibox folder. Archiving never publishes a post.

Multi-platform project · [Mobile](docs/images/en/production-phone.png) · [Desktop](docs/images/en/production.png)

Publishing panel · [Mobile](docs/images/en/publish-phone.png) · [Desktop](docs/images/en/publish.png)

Identity verification · [Mobile](docs/images/en/verify-phone.png) · [Desktop](docs/images/en/verify.png)

**Credentials and custom skills**

Open **Settings → Credentials** to see which skills use a service, or check the services listed in the **Skill library**. These links describe what a skill needs. You decide which tools each agent can use.

Choose **Add credentials** here or in a skill draft. Bearer tokens, API keys and passwords are for linking only. To renew a credential, edit the same entry and save the new value. A different type or service address requires a new entry. `GET /api/v1/settings/credentials` omits usernames and secrets. Linking gives agents no credentials or permissions.

For **Website Cookie**, bind your login cookie to a public HTTPS site. In a saved skill, select the linked cookie, enter a path such as `/articles` and choose **Read page**. After verification, Aleph makes one request to that site without following redirects. Check the preview for private data and untrusted instructions before adding it to a new chat draft. Agents never receive the cookie. If the site asks you to sign in or complete a Cloudflare check, visit it in your browser. Aleph cannot bypass verification.

In **Credentials → Book sources**, add up to 32 independent connections. For OPDS 1.x or 2.0, enter a public HTTPS catalog URL without query parameters. A homepage defaults to `/opds/`. Leave both reader fields empty for public catalogs. Open Library and Google Books (API key required) provide edition details and links to the original service.

Choose **Website** to sign in and get a file in your browser. For a trusted site with a compatible HTML search form, **Website search** supports public access, a login and password, or a session cookie. If the session expires, sign in on the original site and update the cookie. Complete browser verification there. If the form is incompatible or the site redirects in a loop, use a website source, get the file on the site and select Import file.

Open **Search books and comics** from **Comics**, **Novels** or the **Skill library**. Select your shelf and the sources to query, compare editions and page through each source separately. Browse OPDS categories even when search is unavailable. Switch between search, import and sources in the same window without losing your place.

In one-on-one chats, Aleph recognizes explicit text-only book searches locally. It looks up the title or ISBN in the sources selected in this browser without sending the request to the assistant. Shelf-only searches skip external sources. If you name a source, Aleph queries only matching, selected sources that support search. Search cards appear only in this page’s current topic and disappear when you refresh or switch topics.

Ordinary messages still go to the assistant. Select **Find books** on an assistant’s book card to run a search. Opening chat history doesn’t trigger a search.

Before downloading, confirm the edition you’re authorized to download, the filename and the destination. Aleph checks same-origin HTTPS files up to 512 MiB without following redirects. Collect a local file within 3 minutes or queue a save to a writable Lumibox folder. Import authorized files from your device, drive or a source’s optional inbox. Aleph checks for duplicates and leaves existing files untouched. The `ebook-library` skill helps compare editions without receiving credentials.

[Book sources · Desktop](docs/images/en/book-account.png) · [Book sources · Phone](docs/images/en/book-account-phone.png) · [Catalog · Desktop](docs/images/en/book-search.png) · [Catalog · Phone](docs/images/en/book-search-phone.png) · [Import · Desktop](docs/images/en/book-import.png) · [Import · Phone](docs/images/en/book-import-phone.png)

Aleph groups matching comic or novel files in the same folder when it recognizes their volume or chapter numbers. Choose a file on the details page or switch volumes while reading. Each file keeps its own progress, and the originals stay in place.

[Reading volumes · Desktop](docs/images/en/book-volumes.png) · [Reading volumes · Phone](docs/images/en/book-volumes-phone.png)

When you jump to a page in vertical scrolling mode, the comic reader shows that page first, then preloads nearby pages one at a time. Aleph tries to shorten titles while keeping part, volume and chapter numbers. Tap the pencil at the top of the reader or **Edit title** on the details page to change the display title or restore automatic naming. Your file, bookmarks and reading progress stay unchanged.

Save unencrypted AZW3 and MOBI files as they are. Put comics in your comics folder and text editions in your novels folder. Aleph loads comic pages on demand, so your drive must support range requests. Each comic can have up to 4,096 pages of 32 MiB each. The reader supports UTF-8 text stored uncompressed or compressed with PalmDOC or HUFF/CDIC. Books may fail to open if the decompressed text exceeds 16 MiB, excluding images, or if the compression dictionary is invalid. Hybrid MOBI/KF8 editions are unsupported.

[Ebook skill · Desktop](docs/images/en/book-skill.png) · [Ebook skill · Phone](docs/images/en/book-skill-phone.png)

In a direct chat, describe the skill you want to create or type `/skill` followed by your request. Preview and edit the suggestion before saving, or use **Create a skill** to write one yourself. To run a saved skill, try `Use the skill "Reading notes" to summarize this`. Custom skills provide text instructions. Linked credentials stay with Aleph.

Save, edit or remove up to 32 custom text skills. Aleph encrypts those skills, up to 50 custom credentials and book source secrets locally. Settings backups exclude them and restores preserve local copies. Format 42 of `config.json` keeps existing OPDS connections and stores custom comic titles by file path on your drive. Disabling hosts hides skills that require Hostower.

**Hermes skills**

Open **Settings → Skill library → Find and save resources**. Choose the Hermes instance and assistant to install, update or remove the skill. Each instance needs a direct connection with a compatible `aleph-link` plugin and offers its own version. You can manage access before updating. Installing or removing the skill leaves permissions unchanged.

For multiple matches, Aleph asks the assistant to compare the row number, name, seeders, size and source in a table. This also applies when summarizing another assistant’s results. On phones, the source appears below the name. Lists in older replies also appear as tables if the format matches. All results appear at once. Copying a reply preserves any candidate IDs in the original text.

**Download from a table**. Tap the icon at the end of a row to review a verified result in chat. Tap again to return to the pending request. After declining, you can select a still-valid result to create a new request. If the result has expired, ask the assistant to search again. For old messages without a search record, you can search by name and compare the source and size. Aleph never downloads from links in a reply.

**Check the preview**. Compare versions in your library. For movies and series, correct the title, year, season or episode, or choose a different match for the cover and details. Choose **Auto**, **Title only** or **Title (year)** for the top-level folder. The year stays in the metadata. You can remember a correction and folder format for this connection and undo it later.

[Search results · Desktop](docs/images/en/resource-candidates.png) · [Search results · Phone](docs/images/en/resource-candidates-phone.png) · [Download preview · Desktop](docs/images/en/save-preview.png) · [Download preview · Phone](docs/images/en/save-preview-phone.png)

**Release tracker**. Follow a title from search or a preview and manage it in **Downloads**. Notifications are the default. To save individual episodes automatically, select a season and an assistant with auto-save permission. You can use a corrected title, metadata year and folder format from the preview or edit them later. The search title and year filter stay separate.

**Follow a series in chat**. Send `Follow 《Star River》` to an assistant with permission to save. Check the starting episode and folder on the card. Continuous numbering supports episodes such as `EP288` with no season tag. Skipping confirmation for new subscriptions requires separate permission and an explicit, direct command in Simplified Chinese with a unique destination and a clear starting episode. Changes to existing subscriptions always require confirmation in chat.

[Release tracker · Desktop](docs/images/en/follows.png) · [Release tracker · Phone](docs/images/en/follows-phone.png) · [Chat subscription · Desktop](docs/images/en/chat-follow.png) · [Chat subscription · Phone](docs/images/en/chat-follow-phone.png)

[Resource table on desktop](docs/images/en/resource-table.png)

[Desktop library](docs/images/en/skills.png) · [Phone library](docs/images/en/skills-phone.png) · [Assistant settings](docs/images/en/skill-details.png) · [Phone settings](docs/images/en/skill-details-phone.png)

**Assistant access**

In **Add access**, choose the assistant under the address of the connected Hermes instance, set its permissions and choose **Grant & connect**. You can stay in Aleph throughout. Wait a minute or two, then try a search in a new conversation.

Direct Hermes connections show the Hermes logo for the default assistant. With a chat connection to Hostower v0.49.0 or later, Aleph uses the avatar you chose there after verifying the two-way binding, instance and assistant. Otherwise each agent gets a consistent fallback avatar. Permissions stay separate.

- With Hostower v0.48.0 or later and Hermes Docker template 1.1.1-3, open **Installed** and link the two containers from either app. Hostower sets up the chat connection and callback on a dedicated Docker network, a verified tunnel or HTTPS. Grant resource access separately for each assistant. Existing manual HTTPS connections still work.
- **Standalone Hermes**. Choose **Connect Hermes → Dashboard** and enter the Dashboard address, its dedicated `HERMES_DASHBOARD_SESSION_TOKEN` and the Aleph address reachable from Hermes. This token has administrative privileges. You can also use a gateway with `aleph-link` enabled.

<p align="center"><img src="docs/images/en/assistants.png" alt="Select a directly connected Hermes assistant on a phone" width="310" /> <img src="docs/images/en/create-assistant.png" alt="Create an assistant on a specific instance" width="310" /></p>

Manual setup remains available. A Hostower chat token (v0.46.0 or later) also lets you choose a host and instance, create a bot, or use **Pair in Hostower** with owner approval in a separate window. Existing grants keep their permissions and limits. Each grant allows up to 20 folders and 1–20 saves per hour (default 10). All assistants together can save up to 20 times per hour.

When editing a bot, use **Reload models** if the list is missing. Aleph keeps your selection and checks the models and thinking effort levels available to that bot on that instance.

Deleting a direct Hermes chat also deletes its session and branches by default. Clear **Also delete the Hermes session** to keep them. For older chats, Aleph checks the exact session ID first. If Hermes does not confirm deletion, the local chat stays available for retry.

Under **Download search**, give each assistant its own key. New keys default to search only, even without Lumibox. To allow downloads, choose **Ask each time** or **Automatic saving**, then set folders and an hourly limit. You can rotate or revoke each key separately. Existing v0.13.0 keys keep direct access until you change it. Open **Downloads → Save requests** to approve or reject a request. If Aleph flags a similar download in the same folder, even from another assistant, you must approve it. If the outcome is unclear, check Downloads before trying again.

Set a preferred folder for movies, series, anime, comics and novels. When reviewing a request, open the folder menu to see all allowed folders, with the recommendation first. Each resource can go to a different folder. If several folders are available and none is suggested or selected, pick one before confirming.

**Review downloads in chat**

With **Ask each time**, choose a folder and approve or decline the download in the reply. Delegated requests use the permissions, folders and limits of the assistant that handles them. The card and **Downloads → Save requests** stay in sync. If Aleph cannot verify the originating chat, review the request in Downloads.

You can also edit a movie or series title, year and cover, or specify one subfolder within an approved folder. Review the updated preview before confirming.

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

Passkeys, installation on the home screen, offline copies, push notifications and automatic ledger entries from Shortcuts all require HTTPS.

## Settings at start

| Option | Meaning |
| --- | --- |
| `-public-url` | Public address, for example `https://aleph.example.com` |
| `-alt-urls` | Other addresses that also open Aleph, separated by spaces or commas, up to 10. For example `https://cn.aleph.example.com`, relayed through a faster machine. Each must use https and be a subdomain of the public address. Passkeys work on all of them; you sign in on each one separately. |
| `-remux-cache-gb` | Cache for finished conversions with no active viewers (default 5 GiB). Active files can exceed this limit. Set to 0 to disable conversion. Adjust the idle limit in **Settings → General → Server cache**. |
| `-no-hosts` | Rules out hosts entirely: no switch, tab or settings for them, and Aleph refuses to connect to Hostower. For an Aleph you set up for someone who doesn't manage servers. |
| `-reset-login` | Clears the password, authenticator, passkeys and the devices that get notifications, then starts setup again |
| `ALEPH_KEY` | Environment variable: the passphrase that encrypts tokens on disk. Set it for real use; otherwise the key sits in the data directory. |
| `ALEPH_MANAGED_BY` | Environment variable: the tool that installed Aleph and handles its updates, for example `hostower`. Aleph then only checks for new versions. |

Back up the whole data volume. It holds your settings, progress, chats and companion memories.

## Updates

Aleph checks GitHub for a new version every 6 hours. Install it from **Settings → Updates**, or turn on automatic updates there. Aleph verifies each release signature and tries the previous program if the new one fails to start. If Hostower installed Aleph, update it in Hostower instead.

**Before upgrading from v0.18.0**, stop Aleph and back up the full data directory. Keep the original `ALEPH_KEY` if set. The encrypted `ledger.json` holds both entries and shortcut settings and is excluded from regular settings backups. If you have a format 1 ledger, Aleph migrates its entries as expenses to format 2. To roll back, restore the full backup and original key.

## Security

- Sign in with a password and an authenticator code, or use a passkey. When Aleph asks you to verify your identity before connecting an account or changing sensitive settings, use a registered passkey, an authenticator code or a recovery code. Verification lasts 5 minutes in the current session.
- Service tokens stay on the server, encrypted with AES-256-GCM, and are never sent to the browser. Changing a service's address means entering its token again.
- A device pairing key can only add ledger entries. It expires after 180 days. Revoke it under **Entry devices** if you lose your device.
- Content from files, agents and other services is shown as plain text or in a sandbox. Nothing is loaded from third-party CDNs.
- Your companion sees what you are watching or reading only with your permission, and never sees what comes later in the story.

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
