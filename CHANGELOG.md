# Changelog

**English** | [简体中文](CHANGELOG.zh-CN.md)

## v0.35.13

- **Douyin SMS verification after scanning a QR code.** Fixed code entry when the verification dialog is inside the two-column sign-in page. If the prompt disappears on focus, you can still fill the field when Aleph can confirm the recipient and verification controls. Choose **Verify** on Douyin yourself.
- **Clearer feedback.** Aleph explains when it cannot identify the sign-in area, the field is covered or the verification page does not support code entry. The next refresh retains the reason a tap failed.
- **Upgrade both components.** Update Aleph and the remote browser together. If Hostower manages your instance, update Hostower first, then update Aleph under **Apps → Installed**. Keep your remote sign-in.

## v0.35.12

- **Douyin SMS verification.** Fixed cases where tapping the code field showed a cursor but Aleph could not identify the field. The remote browser now checks the heading, recipient notice and input together, even when they appear in separate components. The input area leaves the resend button accessible. Tap the field or **Enter code**, enter the digits and choose **Fill**, then choose **Verify** on Douyin.
- **Clearer feedback.** Aleph explains when the field loses focus or it cannot identify one recipient or code field. Switching forms or recipients invalidates the previous fill request.
- **Upgrade both components.** If Hostower manages Aleph, update Hostower first, then update Aleph under **Apps → Installed**. You can keep your remote browser profile.

## v0.35.11

- **Douyin password sign-in.** Tap the phone or password field on the remote sign-in page and type on your device. Choose **Fill** to stay on the password tab. You can still switch to SMS or scan the QR code. You decide when to sign in and complete any platform checks.
- **Protecting your password.** Your device encrypts the password for the verified Douyin form in the remote browser. Changing numbers, switching to SMS or waiting two minutes clears the password field. Aleph never retries a failed fill automatically. Open Aleph over HTTPS and use only a server you trust.
- **Upgrade both components.** If Hostower manages Aleph, upgrade Hostower first, then update Aleph under **Apps → Installed**. You can keep your remote browser profile.

## v0.35.10

- **Douyin phone entry.** Fixed a problem where tapping the phone field on the password tab only moved the remote cursor. Enter your number on your device and choose **Switch and fill**. Aleph switches to SMS sign-in and checks the form before filling in your number. Canceling leaves the tab unchanged. The remote browser does not accept passwords, request codes or sign you in automatically.
- **Small screens and landscape mode.** The Douyin and Xiaohongshu input forms now keep their width when the remote preview shrinks. Longer button labels wrap within the buttons.
- **Upgrade both components.** With Hostower, upgrade Hostower first, then update Aleph under **Apps → Installed**. You can keep your remote browser profile.

## v0.35.9

- **Douyin SMS codes.** Fixed a case where tapping a verification field after scanning a QR code left the keyboard unresponsive. Aleph now checks the field you tap, including forms with separate labels and verification panels inside a frame. Enter the code locally, choose **Fill**, then tap **Verify** on the platform.
- **Keeping your place.** A slight mouse movement no longer turns a tap into a drag. Refreshing the preview leaves your input intact while the field and masked recipient stay the same. Aleph stops filling if either changes or another window covers the field.
- **Upgrade both components.** With Hostower, upgrade Hostower first, then update Aleph under **Apps → Installed**. You can keep your remote browser profile.

## v0.35.8

- **Douyin SMS verification.** Fixed a problem where tapping the code field after scanning a QR code only showed a refresh screen. Aleph can now recognize the SMS field in full-screen and nested verification panels. Tap the field or **Enter code**, fill it in, then tap **Verify** on the platform.
- **Remote preview.** The current view stays visible while a tap is processed. The remote browser checks the page origin, field and masked recipient again before filling in a code. If any check fails, the code stays out of the page.
- **Upgrading.** Update Aleph and its remote browser together. If Hostower manages your installation, upgrade Hostower first, then update Aleph under Apps → Installed. You can keep your remote sign-in.

## v0.35.7

- **Douyin sign-in.** When Douyin requests another check after scanning, you can zoom in and drag the view to see the entire QR code. If Aleph recognizes the platform's SMS verification field, select **Enter code**, fill it in, then confirm on the platform. Unrecognized forms remain read-only for text input.
- **Linking a creator account.** Aleph checks the creator homepage for the account name and Douyin ID together. A nickname in the verification window or an avatar on the upload page cannot establish the account. Reconnecting within five minutes keeps the current verification step. If verification expires, reconnect after five minutes to reopen the creator homepage.
- **Updating.** Update Aleph and the remote browser together. If Hostower manages your installation, upgrade Hostower first, then update Aleph under Apps → Installed. For local Chrome, download and reload the creator extension.

## v0.35.6

- **Douyin verification after scanning a QR code.** The remote browser now shows Douyin’s verification window instead of cropping it to the QR code underneath. When the window bounds are unclear, you see the full page. Complete the platform’s checks and Aleph will automatically look for the signed-in creator account for you to review and link.
- **Updating.** Update Aleph and the remote browser together. For Hostower installations, upgrade Hostower first and then update Aleph under Apps → Installed. If you use local Chrome, download and reload the creator extension.

## v0.35.5

- **Verify with a passkey.** When connecting a publishing account or changing sensitive settings, use a passkey registered in Aleph. You can still enter an authenticator code or a recovery code, even after dismissing the device prompt. Verification lasts five minutes in the current session. Folder unlocks and platform sign-in remain separate.
- **Resume the connection after verification.** Time spent confirming your identity no longer counts toward the remote browser connection timeout. If verification expires during a tap, drag or text entry, Aleph refreshes the view without repeating the action. Leaving the account screen cancels requests still waiting for verification.

## v0.35.4

- **Xiaohongshu calling codes.** Tap the code next to your phone number, scroll or search by digits, then choose a region. Closing the list restores the phone number and SMS code fields.
- **Douyin sign-in.** Switch between enlarged views of the QR code and phone form. Choose a calling code and use your device keyboard to enter your phone number and SMS code. You control sending the code and signing in. The remote browser blocks requests to open external apps so hidden system prompts no longer block taps.
- **Remote browser.** The former VPS browser has a new name. Existing settings still work. Safari and mobile users can choose the remote browser without installing a Chrome extension.
- **Upgrade both services.** Update Aleph and its remote browser together. On Hostower, update Hostower first, then update Aleph under **Apps → Installed**.

## v0.35.3

- **Xiaohongshu SMS sign-in.** Tap the phone number or SMS code field in the VPS browser to use your device keyboard. Tap **Fill in** to enter the digits on the page. You still control sending the code and signing in. The screen stays visible while you type, and Aleph never resends an entry after a disconnect.
- **Sharper sign-in panel.** The enlarged form and QR code use a lossless image at twice the resolution when available. You can still switch to the full page.
- **Upgrade both services.** Update Aleph and the VPS browser together. On Hostower, update Hostower first, then update Aleph under **Apps → Installed**.

## v0.35.2

- **Xiaohongshu QR sign-in.** The VPS browser uses a private graphical display to fix a redirect to an error page when switching from SMS to QR sign-in. Aleph enlarges the sign-in panel on phones and lets you switch back to the full view.
- **Sign-in errors.** When the platform returns a sign-in error, Aleph stops polling and offers to reopen the sign-in page without clearing the saved profile.
- **Upgrading.** Update both Aleph and its VPS browser. For Hostower installations, upgrade Hostower first, then update the Aleph instance under Apps → Installed.

## v0.35.1

- **Xiaohongshu QR sign-in.** The VPS browser dialog stays open when you switch from phone sign-in to a QR code. You can refresh an expired code in place and wait for confirmation on your phone. After a brief connection loss, Aleph checks the current screen without repeating your click.
- **Upgrading.** If you use the VPS browser, update both Aleph and the browser service. Keep the existing browser data volume to preserve saved profiles.

## v0.35.0

- **Publishing accounts.** Add several accounts per platform with distinct names and editorial directions. Apply a direction to a shared brief or a single platform, then choose the destination account at publication time. Platform icons ship with Aleph.
- **Creator pages.** Review the signed-in account, caption and media once to submit to Xiaohongshu or Douyin through an optional VPS browser or a local Chrome extension. Additional verification pauses the process. Check the creator page before retrying a post that has no receipt. Bilibili and TikTok support manual posting. Automated flows were tested against simulated creator pages and may need adjustments when sites change.
- **Media previews and archives.** Choose local files, chat attachments or Lumibox files. Enlarge images and preview videos. Separately confirm archiving to a folder in Lumibox, with shared assets and platform versions grouped by project. Existing files are preserved.
- **Hidden folders.** Verify your identity in Settings → General to show hidden folders on the current device. Turn the switch off to hide them again. They also disappear after five minutes of inactivity. Encrypted vaults still require a separate unlock.
- **Video cache.** Adjust the idle conversion cache in Settings → General or restore the startup limit. The default is 5 GiB. Active playback and conversion files use additional space.
- **Upgrading.** Back up the whole data directory and keep the original key. Settings move to format 44 and saved posts to format 3. To roll back, restore the full pre-upgrade backup with the same key.

## v0.34.0

- **One brief, several platforms.** Plan the topic and visual direction once, then adapt, review and finalize each of 2–8 versions separately. Choose earlier messages or pictures, assign agents and set requirements for each version, and resume submitted steps in Creator studio. A conflict warning helps prevent overwriting newer changes made in another tab. Review and confirm each publication separately. Publishing still requires an agent with the right tools and permissions.
- **Skills in chat.** A one-on-one request can select book search, writing for a platform, a team workflow or skill creation. Dismiss the suggestion to send a regular message. Direct chats also accept saved skills by name. Book searches need no confirmation. Downloads still do. Unsupported search forms offer a website and file import option.
- **Folder privacy.** Use a one-time code or passkey to hide, view or restore folders in Aleph. Lumibox vaults that report an idle timeout unlock per session and vault. Hiding a folder does not encrypt the original or recall previously saved copies.
- **Playback.** Mobile playback has a softer header gradient, clearer buffering status and recovery when a stream stalls. Up to three conversions can run at once, with a separate CPU-based limit on re-encoding. The default budget for idle, finished videos is 5 GiB per instance. Active conversions and playback can use more disk space.
- **Library and offline copies.** Download the original from the title toolbar or choose offline access under More. Separate browser copies can open without a connection and are removed at sign-out. Confirmed deletions of videos, comics and novels clear associated media records. Missing files are rechecked before cleanup.
- **Upgrade.** Back up the complete data directory and keep its key before upgrading. Settings move to format 42, chats to 4 and saved posts to 2. To roll back, restore the pre-upgrade backup with its original key.

## v0.33.1

- **Comics on phones.** In page-turning mode, portrait pages now sit midway between the title and the bottom controls so the toolbar stays clear of the page. In wide landscape views, the page counter and controls move to opposite sides to leave more height for reading.

## v0.33.0

- **Bookshelf.** Comics and novels with matching titles and recognized volume or chapter numbers now share one card per work in the same folder. The details page shows what each file contains, its progress, and possible gaps or overlaps. Original files stay in place.
- **Reading across files.** Switch volumes in the reader and keep separate bookmarks and reading positions. The reader offers the next file only when the sequence is clear and continuous. Fixed lost positions when switching novels quickly.
- **Mini player.** Click to seek or drag to preview a time and release to jump. Skip back or forward in 10-second steps, including repeated taps.
- **Book sources.** Improved detection of search forms, sign-in indicators and results on compatible websites. You can paste a single Cookie request header when adding or renewing a session. Errors distinguish missing sign-in, unverified sessions, redirects and denied access. Sites requiring browser verification still need a visit to the original site.

## v0.32.0

- **Book searches in chat.** Aleph handles explicit text-only requests directly in the current one-on-one conversation. It searches selected sources and keeps shelf-only requests local. Downloads still require confirmation. Refreshing the page does not repeat a search.
- **Comic reader.** Chapter jumps load the requested page first and prefetch nearby pages one at a time. Aleph retries transient drive errors and keeps your last reading position if the new page fails to load.
- **Titles and covers.** Shorter comic titles retain part and volume numbers. Edit the display title or restore automatic naming without renaming the file. Comics and novels now use portrait covers throughout. Fixed a stray title tooltip in the top left corner after navigation.
- **Large book imports.** Uploads and downloads use the Aleph data volume for temporary storage to avoid small container temp limits. Leave enough free space on that volume for transfers.
- **Upgrade.** The configuration format changes from 40 to 41. Back up the complete data volume and original key before updating. See the [guide](docs/guide.md) for rollback instructions.

## v0.31.1

- **Book searches in chat.** Ask for a book or comic in a one-on-one chat. Once Aleph matches the assistant’s title or ISBN to your message, it searches the sources selected in this browser and displays results in the conversation. Reopening a chat does not repeat the search. Downloads still require confirmation.
- **Book sources.** Choose which sources to include when setting up a connection or adjusting a search. Requests limited to your shelf stay on your shelf. Changing a connection can require selecting it again.
- **File import.** Switch between search, import and source management in the same window. Aleph keeps your results page, selected file and edits as you switch tabs.

## v0.31.0

- **Books and comics.** Search your shelves and selected OPDS 1.x and 2.0 catalogs together. Compare editions, languages and volume ranges on one card. Each source has its own pages and retry controls. Open Library and Google Books provide bibliographic information and links.
- **Website connections.** Use compatible same-origin search forms with public access, a password or a Cookie. Renew an expired session through the original website and the credentials screen. A browser-only option is available for sites requiring interaction. The assistant can prepare an editable search card without receiving your credentials.
- **Saving and reading.** Queue confirmed saves to Lumibox, import local or cloud files and check a dedicated inbox. Review the title, volume, name and destination before saving. Duplicate files can be reused without overwriting existing files. Share a file on supported devices or bring book details into Aleph with the optional browser extension.
- **Upgrade.** Configuration format 40 preserves existing OPDS connections. Back up the data directory and key before upgrading. See the [upgrade guide](docs/guide.md).

## v0.30.1

- **Playback after switching apps.** If playback stalls when you return, Aleph reconnects at your last position and reuses the current conversion. Paused videos stay paused. For native HLS playback, Aleph waits for the saved position to become seekable.
- **Player layout.** Subtle gradients soften the video edges and fade the cover color into the page background. The center stays clear for the picture and subtitles. The details arrow stays alongside long titles. On narrow screens or with reduced motion enabled, the player uses a static background to avoid sampling video frames.

## v0.30.0

- **OPDS catalogs.** Connect an authorized OPDS 1.x catalog by its HTTPS URL. Leave both reader fields empty for a public catalog. Browse categories and pages even without search. If the catalog advertises a search template or OpenSearch description, you can also search by title, author or ISBN.
- **Book downloads.** Confirm an authorized edition and save it to your device or a writable Lumibox folder. Aleph checks files up to 512 MiB, accepts only direct HTTPS links from the catalog’s own origin and does not follow redirects. Existing files are preserved. The ebook skill guides you without giving agents access to your account.
- **Kindle reading.** Save unencrypted AZW3 and MOBI comics to the comics library for on-demand page loading, single or double pages and saved reading progress. When a cover is missing, Aleph tries the first image. Save text editions to the novels library. The reader supports UTF-8 text stored uncompressed or compressed with PalmDOC or HUFF/CDIC. Books may fail to open if the decompressed text exceeds 16 MiB, excluding images, or if the compression dictionary is invalid. Hybrid MOBI/KF8 editions are unsupported.
- **Comic chapters and reading progress.** Aleph reads embedded tables of contents in AZW3 and MOBI files and recognizes volumes and chapters from folders and image names in CBZ and ZIP archives. Select a chapter in Contents to jump to its first page. Progress reflects the actual page number. Aleph resumes in the next volume only after you reach the last page of the current one.
- **Navigation.** Turn a page of text by tapping the sides of the screen, swiping or using the keyboard. On phones, media filters now have their own row. Skill cards, details and credential links use matching icons.
- **Embedded subtitles.** In Files and the media library, the player loads text subtitles around your current position and fetches the next section as you watch. Seeking keeps subtitles on the original timeline. Aleph prefers a cached full track and falls back to full extraction if the track cannot be read in sections.
- **Seeking during conversion.** When you seek within the part of a video already converted, the server can stream from a nearby keyframe even if your device has yet to buffer that part. Playback and subtitles stay on the original timeline. Seeking outside the available range starts conversion near the requested position.
- **Website cookies.** Bind a cookie to a public HTTPS site and link it to a custom skill. Choose a page to preview its text before adding it to a chat draft. You can replace the cookie without changing the skill. Agents do not receive the cookie or inherit access to the website.
- **Upgrade.** Back up the full data volume and keep your original encryption key. `config.json` moves from format 37 to 39. Existing OPDS accounts are preserved. The migration from 38 to 39 removes book website sessions saved locally by prerelease builds.

## v0.29.0

- **Chat downloads.** A row in a linked results table opens the original candidate for confirmation, even after a teammate reorders the list. The download URL stays on the server. Aleph checks for late results before searching again, recognizes bilingual titles inside brackets and reuses a unique match when you reopen an older row on the same page.
- **Navigation and forms.** Back buttons have more space above them and respect landscape safe areas. Credential dialogs align their icons, headings, dropdowns and close buttons.
- **Create with agents.** Prepare illustrated posts for Xiaohongshu or video scripts for Bilibili, Douyin and TikTok. Douyin and TikTok have separate options. For a custom platform, enter a short name and choose an illustrated post or video script. Aleph saves the choice with the draft without creating a global template.
- **Review and publish.** Directly connected agents plan, write, describe visuals, review and assemble a text draft. This process does not generate images or videos. Review each step or enable automatic handoff, which pauses when you leave the page. Click anywhere on a completed row to see the result. The final draft appears at the top. Publishing requires separate confirmation and depends on the final agent’s tools and permissions.
- **Credentials.** Check which skills need a service and which services a skill needs. Add Bearer tokens, API keys or username and password pairs. Rotate them without changing the type or service address. The list endpoint `GET /api/v1/settings/credentials` omits usernames and secrets. Linking a custom credential grants no access and sends no credential details to agents.
- **Book catalog.** Aleph uses a separate OPDS reader account to check the catalog without downloading books. The `ebook-library` package for Hermes requires separate installation and authorization in the intended profile.
- **Custom skills.** Write instructions yourself or describe a skill and review the chat draft before sending it. Edit a valid `aleph-skill` reply before saving. Reusing a skill fills a new chat draft for you to send. Aleph hides skills that require Hostower when hosts are disabled.
- **Storage.** The `config.json` format moves from 34 to 37. The last step (36 → 37) adds custom credentials. Aleph encrypts up to 50 custom credentials, 32 custom text skills and OPDS reader credentials locally. Settings backups exclude all three. Restoring a backup preserves local copies. Restored production chats retain their messages but cannot resume work or confirm publication with an unverified agent. Back up the entire data volume and keep the original key before upgrading.

## v0.28.0

- **MKV playback.** Aleph checks the video and audio tracks before opening an MKV. On devices that support HEVC Main 10, it can preserve the picture and convert incompatible audio to AAC.
- **Resume and seek.** The player can start converting near your saved position or a new point on the timeline. Subtitles, progress and the mini player use the original timeline. Compatible completed segments can be reused.
- **Playback controls.** Use the menu below the title to play the original or force transcoding. Click the title to open library details. Settings and download share a compact toolbar, and the player shows how far you can watch while conversion continues.
- **Responsiveness.** Interactive conversions limit read-ahead and worker threads. Linux runs FFmpeg at a lower scheduling priority to leave more time for other requests.

## v0.27.1

- **Drive playback.** When a download redirects, Aleph retries through the same Lumibox instance with the original permissions and byte range. If reading video metadata times out, is interrupted or fails to parse, Aleph tries decoding once. An interrupted transfer no longer leaves a partial video in the completed cache.
- **Playback status.** The player shows when it is reading video details and displays a conversion percentage once the duration is known. Failure messages distinguish permission issues, missing files, timeouts and unrecognized formats.
- **Player layout.** Cancel conversion and Play original now appear inside the video area. Loading messages no longer overlap the play button. Main actions share equal widths on mobile, and long titles can be expanded.
- **Video cards.** Landscape covers in Continue Watching and the library keep their rounded corners on hover.

## v0.27.0

- **One player for Files and the library.** Aleph checks device support, plays originals when possible and converts incompatible tracks. You can force transcoding or switch back to the original. Files keeps resume positions on this device, separately for each drive connection and file version.
- **Playback during conversion.** Supported browsers can start with the first segments and seek freely once conversion finishes. If the browser cannot read the stream or resume at the saved position, it waits for the complete file. Aleph limits encoder threads, converts one video at a time and stops unfinished streaming jobs when the last viewer leaves.
- **Landscape artwork on your drive.** With write access, Aleph saves stills for new titles and fills gaps for existing TMDB matches in the background. It leaves existing posters, metadata and stills intact. A series or separately stored season shares one image. Continue Watching and Favorites can use artwork from the drive.
- **Cards and mini player.** Only confirmed multi-episode or multi-title cards show stacked artwork. The mini player now has a neutral control bar that follows the light or dark theme.

## v0.26.1

- **Landscape artwork.** Wide cards in Continue Watching and the video library prefer landscape stills and fall back to posters. Aleph looks up missing artwork for older TMDB matches as they approach the viewport. Seasons can share a still. Switching drives keeps titles and posters tied to their original connection.
- **Mini player.** The video fills the frame without a strip along the right edge. The progress bar sits directly below the picture, and closing or swiping away the player saves the latest playback position.
- **Tablet playback.** On iPad, the video stays the same size as the browser toolbar hides or reappears while scrolling.

## v0.26.0

- **Wide artwork on Home.** Matched videos show a landscape image when available, with the poster as a fallback. On the details page the poster color fades into the page background.
- **Pause and resume downloads.** With Lumibox v0.8.0 you can control supported downloads from either app and remove finished entries while keeping the files saved to your drive. Solid icons distinguish pause and resume.
- **Smoother navigation during playback.** Folder listings and searches keep capacity even when previews are slow. Conversion and prefetching use fewer resources, and switching episodes or closing the player releases old requests.
- **Select a resource in place.** Review the selected row or choose between matches in a dialog without expanding the full results or losing your place in chat.
- **Shared artwork and descriptions.** A series or a separately listed season shares one set of metadata. New episodes reuse existing details, and loose episodes no longer get individual posters.
- **Page updates.** Aleph checks the interface version when you return, keeps saved offline content and avoids interrupting playback, uploads or editing.

## v0.25.1

- **Clearer folder labels on phones and desktops.** Top-level folders now show just the name, centered vertically. Nested folders still show the parent path on a second line. Selecting the root itself shows a single `/`. Save paths are unchanged.

## v0.25.0

- **Follow a series in chat.** Send `Follow 《Star River》` and review the folder and starting episode. Aleph starts after the latest episode when known. Continuous numbering supports episodes like `EP288` without a season tag. Simplified Chinese commands also let you check progress, edit, pause, resume or cancel subscriptions.
- **Allow subscriptions without confirmation.** This separate permission for auto-save assistants applies only to direct, explicit requests in Simplified Chinese with a clear folder and starting episode. Delegated or queued requests and changes still need confirmation. Existing subscriptions continue when you turn this permission off.
- **Separate search and save names.** Copy a corrected title, metadata year and folder format from a movie or series preview or a pending assistant save request. Existing subscriptions can also be edited. Searches keep the original title and year filter. Duplicate checks and downloads use the corrected details. Automatic subscriptions check for conflicting destinations.
- **Adjust names before downloading.** Edit the title, year, season, episode or cover in a preview or save request. Previews can remember corrections and the top-level folder format (**Auto**, **Title only** or **Title (year)**) while keeping the metadata year. Save requests allow one custom subfolder. On phones, expand long titles and scroll to see the full path.
- **Reuse covers and descriptions.** Aleph prefers a unique match in the current Lumibox library and can read a poster and NFO file alongside a video. When a movie folder omits the year, duplicate checks look for it in the standard filename.
- **Reopen a download in chat.** Select a pending result to return to its card. After declining, select a still-valid result to create a new request. Ask the assistant to refresh expired results. Older messages without a search record still allow manual search by name.
- **Reload models when editing a bot.** Aleph keeps the current selection if the list is unavailable. When Hostower has no list, Aleph can check the bot’s models and thinking effort levels directly with the same Hermes instance after verifying the binding and bot identity.

Back up the data directory and any separately configured key before upgrading. Handle pending download, subscription and ledger confirmations first. They expire on restart.

## v0.24.0

- **Choose a release in chat.** A verified result can go straight to confirmation with its original source and the assistant's allowed folders, including delegated searches. Older replies and expired results still support searching by name. For the new flow, update the Hermes template to 1.1.1-6 or aleph-link to 1.2.1, and update the resource skill to 1.0.1.
- **Check your library before downloading.** Search and preview can show favorites, existing episodes, pending downloads and other video qualities when known. You can remember a corrected title for the current Lumibox connection and undo it later.
- **Follow new releases.** Subscribe from search, a preview or Downloads. Filter by year, season, starting episode, minimum resolution and text in the release name. Notifications are the default. With a separate auto-save grant and an explicit season, Aleph can submit one unambiguous episode per check. Recheck your settings after changing a connection or grant.

Back up the data directory and any separately configured key before upgrading. Handle pending download and ledger confirmations first. They expire on restart.

## v0.23.3

- **Movie and series titles.** Aleph now recognizes more release names that start with a group tag and a video quality tag. When a release lists several titles side by side, Aleph prefers the Chinese title and keeps the others for metadata searches. If no match is found, the download preview and folder name use the extracted title.
- **Input zoom on iPhone.** Search fields in the title and cover picker and text fields in the draft editor now use larger text on touchscreens to prevent the page from zooming in when you tap them. You can still zoom manually.

Back up the data directory and any separately configured key before upgrading. Handle pending download and ledger confirmations first. They expire on restart.

## v0.23.2

- **Downloads from chat.** The dialog shows the title, source and size of the row you chose. For long or multilingual titles, Aleph can search with a shorter name. It checks the full title, source and size before opening the confirmation screen. If there is no unique match, you choose from the results.
- **Keyboards for all four companions.** Each companion now types on a matching keyboard with keys that move under her fingers. A brief look around with both feet on the ground replaces the repeated tiptoe animation.

Back up the data directory and any separately configured key before upgrading. Handle pending download and ledger confirmations first. They expire on restart.

## v0.23.1

- **Quiet hours on phones.** The start and end times in Proactive messages now fit side by side without overlapping. On narrower screens, the fields stack so both times stay readable.
- **Step-by-step shortcut setup.** All 11 shortcuts beyond Quick entry now have individual setup guides for iPhone, iPad and Mac. Each guide explains how to add actions, select variables, test the shortcut and review its output in Aleph.

Back up the data directory and any separately configured key before upgrading. Handle pending download and ledger confirmations first. They expire on restart.

## v0.23.0

- **Four new reactions.** Sunny, Lana, Frost and Stella may sneeze or see stars while idle. At work they look around for clues or raise a finger when an idea strikes. Each has a signature flourish, from a sunflower to a bubble, a gem or a sparkle. The system’s reduced motion setting turns these reactions off.
- **Updated character details.** The picker no longer repeats the character introduction. The four companions have refined collars and a more relaxed thinking pose. The whale, dragon and cat tails now move differently as each character walks, runs, stops or sits.
- **Proactive messages in direct Hermes chats.** Aleph checks older conversations against the connected instance. If a conversation cannot be verified, you can start a new topic or turn off existing check-ins. Checks only use consecutive exchanges that match on both ends. Changing agents or restoring a backup prevents automatic quotes of old proactive messages.
- **More precise downloads from chat.** Agents are prompted to keep the full release name. When older results give only season and release details, Aleph asks for the missing title before searching. A unique match on title, source and size opens the download preview for your confirmation.

Back up the data directory and any separately configured key before upgrading. Handle pending download and ledger confirmations first. They expire on restart.

## v0.22.0

- **Let Hermes start a conversation.** Open **More → Proactive messages** in a one-on-one chat. Choose which agents may follow up, suggest something or make small talk. Messages carry a label so you can spot them and reply in the same thread. The agent waits for your answer before reaching out again.
- **Set your own schedule.** This feature is off by default for every agent. Once enabled, the defaults are a check every six hours, at most one message a day and quiet hours from 10 pm to 8 am. Checks may use your model quota. They run even when the browser is closed and pause during quiet hours.
- **Keep hosts and instances separate.** Direct connections require `aleph-link` 1.2.0 or later. Hostower connections require v0.51.0 or later, a managed Hermes container and permission for unattended runs. Checks do not use tools. Named agents need their own model credentials. Enable proactive messages again after changing connections or restoring a backup.

Back up the data directory and any separately configured key before upgrading. Handle pending download and ledger confirmations first. They expire on restart.

## v0.21.1

- The companion picker in Settings now shows the selected companion’s name and description above the four portraits. A checkmark highlights your choice.

Handle pending download and ledger confirmations before restarting Aleph. They expire on restart.

## v0.21.0

- **Log a payment without opening the website.** Pair a device over HTTPS and follow the setup guide to create an Apple shortcut. Run it from a transaction screen, for example with a double tap on the back of an iPhone. The device extracts text locally and sends the full text to your Aleph. Clear CNY payments and income go straight into the ledger. The shortcut asks you to check uncertain entries. You can still review entries on the web. Each device has revocable, append-only access.
- **Choose downloads in chat.** Tap a row’s download icon to search again and check the name, source and size. Pick a match if needed, then confirm the folder and file name before sending the download to Lumibox. On phones the source sits under the name, leaving room for the download button.
- **Switch between four companions.** Choose Sunny, Lana, Frost or Stella in Settings. Each has distinctive clothing, hair and movements. The choice stays on this device and preserves your chat model, conversations and memories.

Handle pending save requests and back up the data directory and any separately configured key before upgrading. Restarting expires pending download and ledger confirmations. Existing ledger entries, assistant grants and download settings carry over.

## v0.20.2

- **Keep the chat field in view when the phone keyboard opens.** The composer follows the visible area on first focus without resetting the selection. Wrapping to a new line keeps the last message in view when you’re at the end of the conversation.
- **See all resource matches at once.** Chat tables now show every result without a control for expanding internal IDs. Row numbers and notes remain visible on phones and desktops. Copying the reply preserves any IDs in the original text.

Handle pending save requests before restarting Aleph. Restarting expires them. Existing grants and download settings carry over.

## v0.20.1

- **Compare search results in chat.** Aleph now asks assistants to show multiple matches in a table, including results from delegated searches. The five columns show the row number, name, seeders, size and source. You can ask for another format.
- **Review older replies.** Aleph also recognizes lists with a seeder count, name, size, source and candidate ID. Expand the IDs when needed. Notes stay with each result. Lists with incomplete entries keep their original layout.
- **Follow each row on phones and desktops.** Chat tables use a neutral gray header and alternating row shades. Resource comparisons keep all five columns. On narrow screens, swipe within the table while the row number stays visible. Escaped vertical bars in file names no longer split table cells.

Before restarting, handle any pending save requests. The restart expires them. This patch leaves grants and download confirmation rules unchanged. If you are upgrading from v0.19.0, also follow the backup and migration instructions under v0.20.0.

## v0.20.0

**Before upgrading from v0.19.0**, finish reviewing pending save requests. They expire when Aleph restarts. Stop Aleph, back up the entire data directory or volume and keep the original `ALEPH_KEY` if set. Aleph upgrades `news.json` from format 7 to 8. Existing tasks stay in Downloads without being attached to past chats. To roll back, restore the full backup with the original key.

- **Review downloads in chat.** With **Ask each time**, you can request a download before choosing a folder. Pick an allowed folder, check the proposed name and any similar downloads, then approve or decline in the reply. The card and Downloads share the request and show progress after submission.
- **Delegate to another assistant.** The assistant that handles the request uses its own grant, folders and limits. Delegated saves with a routing code require owner confirmation even when the receiving assistant can normally save automatically. Older clients without a code keep their existing permissions. Aleph checks the chat, instance and grant before showing a card. Update Hostower for chats routed through its panel. If Aleph cannot verify the originating turn, use **Downloads → Save requests**.
- **Manage Hermes skills.** Open **Settings → Skill library → Find and save resources**. A compatible direct `aleph-link` connection lets you install, update or remove the skill per assistant. You can edit access even when an update is available. Skill changes leave permissions intact. Version checks protect against acting on an outdated selection.
- **Check the search source.** Successful `find_resources` calls identify Prowlarr or Torznab separately from the indexer name. The search-only relay remains compatible with older clients. Folder suggestions respect the connected Lumibox account’s access.
- **Choose a shortcut recipient.** Check the avatar and instance name in Setup and before sending. The back button returns to the shortcut. Once you save a trusted iCloud link, **Get Shortcut** opens the template for confirmation on your device.

## v0.19.0

**Before upgrading from v0.18.0**, stop Aleph and back up the full data directory. Keep the original `ALEPH_KEY` if set. The encrypted `ledger.json` holds both entries and shortcut settings and is excluded from regular settings backups. If you have a format 1 ledger, Aleph migrates its entries as expenses to format 2. To roll back, restore the full backup and original key.

- In **Assistant access**, the default Hermes assistant now has the Hermes logo. With a Hostower v0.49.0 chat token and an existing two-way binding, Aleph can show the avatar you chose in Hostower. It checks the binding, instance and assistant before using it. Standalone or unverified connections get stable fallback avatars. Grants stay separate.
- Open **Settings → Shortcut library** on iPhone, iPad or a supported Mac for 12 tasks. Dictate a message, plan your day, save files to Lumibox or archive invoices by month. Aleph includes setup instructions and no installable templates. Supply a trusted iCloud link or create the system shortcut once by hand.
- **Settings → My ledger** works on all devices. Enter CNY income or expenses, or paste text extracted from a screenshot. Check the amount, direction, category, payment or receipt method, and account before saving. An ambiguous transfer leaves the amount blank until you choose a direction or enter it yourself.
- Filter entries by date, export unencrypted JSON and review income sources, expense categories and the balance. Weekly and monthly reports are optional. An agent receives a summary only when you send it. For up to 50 entries you can also include the dates and counterparties.
- Choose a recipient per shortcut. Aleph checks the recipient again before sending. With permission to create agents in Hostower, you can let the main agent suggest a specialist. Review and edit the proposal, request approval, then decide whether to assign the task once the new agent is online.
- Returning to a page restores the top bar. Sign-out, TMDB key removal, clearing Sunny’s memory and turning off weather now have separate labeled buttons. Login details wrap more cleanly on small screens.

## v0.18.0

**Before upgrading from v0.17.0**, stop Aleph and back up the entire data directory. Keep the original `ALEPH_KEY` if set. Aleph updates `config.json` from format 29 to 30. To roll back, restore the pre-upgrade backup with the original key.

- Link Aleph and Hermes from either container in Hostower v0.48.0 with the Hermes Docker template 1.1.1-3. Containers on the same host can use a private network without a domain. Separate hosts can use a verified tunnel or HTTPS.
- Pairing checks the Hermes instance and callback before saving the connection. Existing manual connections are preserved. Resource permissions remain separate for each assistant.
- Revoke related assistant grants before unlinking. If Hermes is offline, Aleph retries cleanup when the same gateway returns. Managed HTTP connections to Hermes bypass environment proxies.

## v0.17.0

**Before upgrading from v0.16.0, stop Aleph, back up the entire data directory and keep the original `ALEPH_KEY` if set.** Aleph upgrades `config.json` from format 28 to 29 and `chats.json` from 1 to 2. Existing grants keep their permissions and limits. To roll back, restore the full pre-upgrade backup and original key.

- Choose a directly connected Hermes assistant and select **Grant & connect** on desktop or mobile. In Hostower v0.47.0, set `aleph_url` to the trusted HTTPS origin of Aleph in Hermes Docker 1.1.1-2 to enable the bundled `aleph-link` plugin. Pairing then stays in Aleph.
- Standalone Hermes installations can use a trusted Dashboard with its own administrative token or a gateway with the plugin enabled. Aleph checks the instance, assistant and available tools. Manual setup and the Hostower pairing window remain available.
- Allow up to 20 folders per grant and set an hourly limit of 1–20 saves. The default stays at 10. All assistants together can save up to 20 times per hour.
- Deleting a direct Hermes chat now deletes the corresponding remote session and its branches by default. You can keep them by clearing **Also delete the Hermes session**. Aleph verifies the exact session ID for older chats and keeps the local copy if Hermes cannot confirm deletion.

## v0.16.0

**Before upgrading from v0.15.0, stop Aleph, back up the entire data directory and keep the original `ALEPH_KEY` if set.** Aleph upgrades `config.json` from format 27 to 28. Existing keys, permissions and folders are preserved. To roll back to v0.15.0, restore the complete pre-upgrade backup and original key.

- Select library folders or browse for other folders when granting access. Each assistant can have a preferred folder for movies, series, anime, comics and novels. Suggestions stay within the folders you allowed.
- Review each save request in Aleph. The folder menu shows the recommendation first. Changing the folder refreshes the name preview and duplicate warning before you confirm. With several folders and no clear choice, the request waits for a selection. Automatic saving still requires an explicit destination when several folders are available.
- Choose a different folder for a direct download from search, including a folder outside your libraries. Manual choices take priority.
- Adding access now generates a key in Aleph by default. Select **Also pair in Hostower** to open the pairing window. Connecting Hermes this way still requires the Hostower owner’s approval.
- An outdated editor can no longer overwrite changes made on another device when using the updated interface. Improved folder and download notification layouts on narrow screens.

## v0.15.0

**Before upgrading from v0.14.0, stop Aleph, back up the entire data directory and keep the original `ALEPH_KEY` if set.** Aleph upgrades `config.json` from format 26 to 27 on first open and keeps existing connections and grants. Version 0.14.0 cannot read format 27. To roll back, restore the full pre-upgrade backup and the original key. Changes made after that backup will be missing.

- Under **Settings → Download search → Assistant access**, find a Hermes assistant by host, container or name, or create a bot in the selected instance. This requires Hostower v0.46.0 or later. Aleph distinguishes assistants with the same name by Hostower address, host, instance and profile.
- Allow pop-ups so the Hostower owner can check the Aleph address, destination and permissions. Aleph issues the key only after confirmation. The owner must then approve the connection request in Hostower. Existing grants still work, and manual setup remains available with older versions or without Hostower.
- Changing the access mode of a paired assistant requires pairing again. The new key invalidates the old key and unused results while keeping submitted download records. If the window closes partway through, check the request in Hostower first.
- Settings now has a separate **Disconnect** button with a confirmation step. On phones, the explanation sits below the button. Tapping the text has no effect.

## v0.14.0

**Upgrading from v0.13.0** keeps the existing resource key and its automatic saving permission. To review downloads first, switch the old grant to **Ask each time**. If several assistants share that key, give each one a separate key before revoking the old one.

- Search Prowlarr directly in Aleph and save to Lumibox, with or without Hermes. New assistant keys start with search only. For each assistant, choose whether to approve every download or allow automatic saving, set destination folders and an hourly limit, and rotate or revoke the key independently.
- Review save requests in Downloads. Check the source, size, folder and proposed file name before approving. Similar downloads in the same folder require confirmation, even across assistants. Pending requests expire with their search results and are cleared on restart.
- With Lumibox v0.7.0 or later, Aleph can recover a task and its naming plan after losing a response, including after a restart. Aleph checks the original receipt without resubmitting. If the outcome is still unclear, check Downloads before trying again.
- Pair Hermes assistants through Hostower v0.43.0 or later, or configure them manually. Run `aleph -search-only` with Prowlarr to provide search without the web interface or download access.
- Right-click a file or folder, press and hold on a touchscreen, or use Shift+F10 to open the same menu in both list and grid views. The menu shows only the actions available for that item. Press Esc to return to it.

## v0.13.0

**Before upgrading from a development build**, finish any pending downloads, library imports and renames. Older builds did not record which Lumibox connection owned each task. Aleph keeps those download records but cannot safely resume automatic imports or unfinished renames. For automatic naming and bulk renames, update Lumibox to v0.6.0 first.

- Preview the destination and file name when you pick a search result or paste a single link. Check the suggested title against TMDB, Bangumi or Open Library, choose another match or enter the details yourself. Aleph can reuse an existing series folder and keep subtitles with their episodes.
- For manual downloads, if the naming rules and catalogs find no candidates, Aleph can ask Sunny’s viewing and reading model, or her chat model if you use just one. It sends up to 300 characters of the resource name without the destination path. Requests count against Sunny’s daily limit and are capped at one per hour for each name and type. Agent downloads skip this step.
- You can let an agent such as Hermes search your Prowlarr, Jackett or Torznab indexer, save a result to a folder you allow and check its own downloads. This is off by default, uses a separate key and allows up to ten downloads per hour. The agent never gets the indexer key or download links.
- Once a matched title finishes downloading, Aleph can add a poster, a standard metadata file and episode titles. It preserves files you edited. See where a download went, open the title, retry an incomplete transfer or clear leftover temporary files without removing library copies.
- Preview a rename from the title page, including the folder, episodes, subtitles and related files. Progress, bookmarks, favorites and Sunny’s memories follow the new name. Changing the Lumibox address or token keeps the previous connection’s tasks separate, even after a restart.
- Season folders now work in the library. Multiple versions of an episode count once. Comics and novels sort by volume and chapter, including fractional chapters, and cover art no longer appears as a comic page.
- Title pages show original titles, running times, countries and episode names when available. Select a cast or crew member to read a biography and find their other work in your library.
- Sunny’s model settings include OpenAI and DeepSeek presets. The model picker groups providers more clearly. Download details and dialogs are easier to read on small screens.
- Titles saved to your device with an older version still open after the upgrade, even when their cached details lack the new episode or cast information.

## v0.12.0

- You can keep sending messages while an agent is still answering. They wait in line and go out one after another, even if you close the page. "Take back" returns a waiting message so you can edit it, and with a Hermes that Aleph connects to directly, "Say it now" lets it hear you while it works. "Stop" ends only the current answer. If one fails, the rest wait until you choose "Keep sending".
- While an agent is working you can see how long it has been, and afterwards how long the whole answer took. If the agent shares its thinking, you also see how long it thought. Time spent waiting for your approval isn't counted.
- Edit your bots right in Aleph: name, look, description, instructions, default model and backup models, separately for each bot. Go to "More → View profile" and choose "Edit". Whether a change needs your approval in Hostower depends on the mode you set there for Aleph, or the host's mode if you set none. Requires Hostower v0.41.0.
- When the default model can't be used and a backup answers instead, a line below the answer says which model you had chosen, why it was replaced and which one answered. Requires Hostower v0.41.0.
- If you give a host an alias in Hostower, Aleph shows the alias on the Hosts page, in alerts and in chats. Searching finds both the alias and the original name. Requires Hostower v0.41.0.
- The player has the same glass controls as the rest of the app. Playback speed is a simple list with one speed per line, and external subtitles are listed by language name. The settings for playing, reading and reading aloud, and the bookmarks, have a new layout too, and the screen no longer goes black between episodes.
- The Files page has been redesigned. "More" menus, the model menu and Sunny's menu now share one look, open next to their button and work from the keyboard. On a phone, "More" slides up from the bottom.
- The dialogs for choosing a folder, confirming it's you, recovery codes, publishing a draft, restoring a backup and more have been redone. Titles and buttons no longer scroll away with the content, and dialogs make room for the phone keyboard. When you confirm it's you, the code is checked as soon as you've typed all 6 digits.
- When you create a bot, Sunny stands clear of the form instead of covering the model and thinking effort. With the phone held sideways, she also keeps clear of the notch.
- When the Lumibox token is read-only, the Files page now says so. If you change the token's permissions or folders in Lumibox, you no longer have to reconnect.
- Fixed: an answer in progress reconnects by itself when the connection drops without the browser noticing; you can keep chatting in the same topic after Hermes restarts; notices no longer cover the input box; clicking Sunny no longer clicks what's behind her; long host names, and long titles on the phone's home page, wrap instead of being cut off; a long episode name no longer makes the details page slide sideways; on a computer, the search page no longer shows two search boxes.

## v0.11.0 (2026-12-24)

- The main agent now follows Hostower: whoever you chose there wears the crown in Aleph, comes first in the list and opens by default, including agents you created yourself. Without Hostower, or if you haven't chosen one, it is still the Hermes that Aleph connects to directly. Requires Hostower v0.40.0.
- "Make it the main agent" is under "More" for each agent, and on the page you see right after creating your first one. It opens Hostower with that agent selected, and the switch happens once you verify there. Aleph itself can't choose the main agent.
- Providers you gave an API key in Hermes, such as OpenAI, now appear in the model menu on their own, so you no longer have to turn them on in Settings. Providers Hermes merely found sign-in details for are still left out, and the last row of the menu takes you to the page where you can turn them on.
- Once you have created agents, a Hermes you've never chatted with no longer takes up a row of its own. You can find it by searching for its name.
- Sunny stays where she is when you click her instead of jumping to the corner, and the chat box opens on whichever side of her has room. On a phone it still sits right above the keyboard when you type.
- Sunny's "More" menu, replies and cards no longer run off the screen. When she stands high up, the window is short or the phone is held sideways, they open the other way; anything that doesn't fit scrolls, and the buttons always stay within reach.
- When the main agent doesn't see the tools for assigning tasks right away, it looks for them first instead of saying it can't.
- If the host the main agent runs on is offline, a new topic opens with an agent that is online.

## v0.10.2 (2026-12-24)

- On a computer, the message box stays at the bottom of the window when you start a new topic, in the same place as in a chat with messages. It used to sit in the middle of the page and jump down after the first message. In short windows, the opening screen leaves out the large avatar so the character doesn't cover the suggestions.

## v0.10.1 (2026-12-24)

- Host data updates every 5 seconds instead of every 15, and immediately when you come back to the page or your connection returns. Together with the server-side wait, what you saw could be up to about 30 seconds old; now it is about 15 at most.
- Pages no longer draw one thing and then change it once the data arrives. The "+" next to the search box on the Agent page is there from the start; the Files page no longer shows its view buttons for a moment before saying that Lumibox isn't connected; settings, the chat's model button and the "Last 7 days" card appear complete. Going back to a tab shows what you last saw while it refreshes.
- Chats no longer say where an agent comes from ("Connected directly", or the name of the host). It is shown only when two have the same name, and under "More → View details".

## v0.10.0 (2026-12-24)

- Chats are now listed by who you talk to: one row per agent, with the last message, the time and a blue dot for new replies. Open one to continue its latest topic, or start a new topic for something else. Messages you haven't sent are kept, and you can retry one that failed.
- Create an agent right in Aleph: give it a name and a look, and describe its personality and what it takes care of. It lives in a Hermes managed by Hostower and has its own instructions, memory and topics. Agents in the same Hermes ask each other when something belongs to a teammate. Requires Hostower v0.39.0.
- On the page for creating an agent, "Create" stays at the top right, so you don't have to scroll down to find it. What you've typed is kept if you leave halfway or if creating the agent fails.
- Group chats: put several Hostower assistants in one group. Everyone answers what you say; mention someone with `@` and only they answer. You can rename groups and topics.
- Search inside a chat, or search the text of all chats from the top of the list. "Library" collects the files each agent has given you, with the date and time.
- "Assign task" is gone from the Hosts page: just tell an agent what you want done. The Hostower MCP token you entered is deleted when you upgrade, and you can revoke it in Hostower. "Waiting for your approval" under the bell now comes from the chats, so Aleph no longer asks Hostower every minute.
- You can pick Sunny up in chats too, and set her at the edge of the screen or put her away.
- A new look: the phone's bottom bar, the input box, buttons and dialogs are clear glass; grays are neutral; on a computer, the button that collapses the sidebar is the last row of the sidebar; tooltips share one style.
- When you open a file or a book, its name is centered at the top, next to the button for switching episodes or volumes. The back button is always at the top left on phones and above the content on a computer.
- Fixed: when you switched chats quickly, the earlier one could load late and replace the one you were reading. A message that fails to send after you leave the chat is now put back in the input box instead of being lost.
- If the run that publishes a draft is cut short, you can now confirm the draft again. Aleph first reminds you to check whether it already went out.
- Signing in is more robust: someone guessing passwords can no longer lock you out (failed attempts are counted per address), and other people repeatedly starting a passkey sign-in can no longer make yours fail.
- When you sign out a device, sign out all other devices or change your password, those devices stop getting notifications too. Backups no longer include the devices that get notifications; after restoring on a new server, turn notifications on again on each device.
- Commands an agent asks you to approve are now shown in full, with the total length noted for long ones. If one is too long to show in full, you can only deny it.
- Signing out now clears attachments and covers from the browser cache. If you're offline and sign-out can't go through, Aleph tells you instead of appearing signed out.
- When a draft contains code blocks, confirming it no longer lets the rest of the draft be read as your own message to the agent.
- Uses far less data: while an answer is being written, only the new text is sent instead of the whole answer again and again. A 6,000-character answer with 12 tool calls went from about 12 MB to about 0.3 MB. Chats, media libraries and file listings are now compressed too.
- Very long chats open faster: on a simulated phone, a 200-message chat shows its content in about 2.5 seconds instead of about 4. Safari most likely sees no change.
- Fixed: if Aleph restarts while an agent is answering, the page no longer stays stuck on "Answering…" and recovers within a few seconds of reconnecting. The unfinished answer can't be recovered, so send your message again.
- Fixed: right after an answer finished, it could occasionally show up twice while the list kept saying "Answering…".

## v0.9.0 (2026-12-23)

- Screenshots Hermes takes now show up in the chat. They were saved in a hidden folder that Aleph refused to read. Folders with keys and logins are still never read.
- More kinds of files open right in the chat: web pages, e-books, audio, video, ZIP archives, JSON and code, along with images, PDF, PowerPoint, Word and spreadsheets.
- Web pages Hermes makes run in the viewer, and you can open them in a new tab. HTML and SVG code in replies has a "Preview" button. Pages run in isolation: they can't read anything from Aleph, and content from other websites is loaded only after you allow it.
- PowerPoint files open one slide at a time, with small slides beside it (below it on phones) to jump around. Arrow keys and swiping work too, and you can read the notes or go full screen.
- When the Hermes you connected directly is the same one Hostower manages, you can merge the two and see just one. This works for OpenClaw and Codex as well, and you can split them again in Settings.
- The "Choose agent" menu has a new layout with each agent's icon and where it runs.
- When Hermes asks for permission, you can choose "Allow in this chat". It won't ask again about the same kind of action in that chat.
- On phones, the top bar always shows just notifications and search. Settings is on the home page, and the download icon appears only while something is downloading.
- The Codex icon is now light in light mode.

## v0.8.0 (2026-12-23)

- Your Hostower chats with the assistants on your hosts now appear in Aleph. They sit next to Aleph's own chats, marked with a lighthouse, and you can carry on from either side. You can also start a new chat with one of those assistants here and choose the model, the thinking effort and whether it may edit files. Images in replies show at once; other files open with a click. The chats are stored only in Hostower. Requires Hostower v0.38.0: issue a token there under "Settings → Security → Chat access" and enter it in Aleph under "Settings → Hostower".
- When a message you send from Aleph needs approval, a card appears in the chat. "Review" opens Hostower, and the chat continues here by itself afterwards. Aleph can't approve anything on its own.
- Hermes, OpenClaw, Codex, Hostower and Lumibox now use their original full-color icons.
- The model menu has a new layout, and thinking effort has its own menu.
- Connection diagnostics now also check the Hostower chat token.

## v0.7.0 (2026-12-23)

- Files Hermes makes for you now appear in the chat. Images show at once; PDF, PowerPoint, Word, spreadsheet, CSV, Markdown and text files open in a viewer and can be downloaded. Aleph keeps its own copy, so they stay available after Hermes cleans up. Up to 10 files per reply, 20 MB in total. Fetching them takes one or two short extra model calls; it works with Hermes only.
- On wide screens, chats and settings now line up with the search box instead of sitting to the left.
- Accent colors are now small preview cards, each drawn in its own color.
- Hermes, OpenClaw, Codex, Hostower and Lumibox use their official logos.
- Fixed numbered lists in replies restarting at 1 after a blank line, and nested bullets shown as plain dashes.
- Fixed the bottom of large images being cut off in the viewer.

## v0.6.0 (2026-12-23)

- New **Hosts** switch in **Settings → General**. While it's off, the Hosts tab, the Hostower settings, alerts and approval reminders are hidden, and Aleph stops contacting Hostower. New installs start with it off; if you're already connected to Hostower, nothing changes after the update.
- Setting up a separate Aleph for someone who doesn't manage servers? Start it with `-no-hosts`: the switch itself is gone and Aleph can't connect to Hostower.
- Turning on Hermes or OpenClaw through Hostower no longer requires connecting Hostower first. Enter its address and approve there; no host data comes back.

## v0.5.0 (2026-12-23)

- Backups: export an encrypted file, or have one sent to Lumibox every day. Aleph also keeps a daily copy of its own. Before restoring, it shows what the backup contains and saves a copy of what you have now.
- You can change your password and switch authenticator apps in Settings. New recovery codes let you sign in with your password if you lose the authenticator.
- A sign-in log. The bell, and push if you like, tells you about sign-ins from new devices and repeated wrong passwords.
- Alerts when a host goes offline or its disk, memory or traffic is nearly used up. You choose the limits.
- History: how long you watched and read each day, your streak, and what you have seen and finished. It stays in your own Aleph, and you can pause or clear it.
- Can't decide what to watch? "Pick something for me" chooses from what you haven't seen.
- Press Ctrl+K (⌘K on a Mac), or tap the magnifier on a phone, to open a title, chat, host, page or setting.
- Search what was said in your chats, and save a chat as Markdown.
- When the connection drops, Aleph says so, keeps retrying and refreshes the page once it is back. Your place in a video or book is saved and sent later.
- Five accent colors.
- Clear converted videos and shrunken covers in Diagnostics to free up space.
- Fixed dates of files and signed-in devices not following the interface language.

## v0.4.0 (2026-12-23)

- Videos now have playback speed (remembered) and picture-in-picture, and holding a finger on the picture plays at 2×. On a computer, press `?` for all shortcuts. Lock screen and headset buttons can change episodes and seek.
- Set the intro and credits once per show: every episode then skips the intro, and the next one starts when the credits do.
- Videos can stop after a set time or at the end of the episode.
- Subtitles can be made larger or smaller, and shifted earlier or later when they don't match the sound. The shift is remembered for the whole show.
- Continue watching moves on to the next episode when you finish one. The "…" on each card marks a title as finished or removes it from the row; you can also mark it as finished on its page.
- Novels can be read aloud with the voices on your device. The current sentence is highlighted, and you can change the speed and voice or set a timer.
- You can search inside a novel and jump to a match.
- Covers are shrunk and kept in Aleph after the first load, so the library opens faster and uses less of your cloud drive's traffic.
- When Hermes stops to ask you something, you can now pick an answer or write your own in the chat, instead of the question waiting until it times out.
- The installed app shows how many things need you on its icon. Long-press the icon to start a chat, search, continue watching or open Hosts.

## v0.3.5 (2026-12-22)

- The sign-in and first-time setup pages have a new design. They show one way to sign in at a time, with the others below, and you can change the language and appearance before signing in.
- The model menu now lists only the provider Hermes is using and the ones you added to Hermes yourself. Other providers that Hermes happens to report are no longer listed; turn them on in Settings → Hermes if you need them.
- Fixed a blue ring around the close button when a dialog opens on iPhone.
- Fixed approvals with newer Hermes versions: tapping Allow once or Deny failed with `invalid_params` and left the chat stuck. When the agent asks about several things at once, they are now shown one at a time.
- On phones, the settings icon is now in the top bar of every page, so you no longer have to go back to Home first.
- On phones, dialogs now fill the width and sit flush with the bottom of the screen, with only the top corners rounded, matching the sign-in page.
- The message box in a chat now stays in one place and no longer jumps up when you scroll to the bottom. On phones it sits above the mini player when something is playing.

## v0.3.4 (2026-12-22)

- Sunny appears sooner: the first visit downloads half as much data, the model and its script load at the same time, and a still image holds her place until she is ready.
- Traffic on the Hosts page is shown the way the quota was entered in Hostower (2000 GB stays 2000 GB). Disk usage shows the system disk, or the fullest one once any disk passes 75%.
- Removed the back button from the main Settings page on phones, and the "Settings" back link on subpages now uses the normal text color.
- The title bar of an agent chat stays at the top while you scroll. Both the title bar and each row in the chat list have a "More" button to rename or delete the chat, and the selected row no longer runs into its neighbours.
- On phones, choosing a model, thinking effort or draft now opens the same sheet as elsewhere. All sheets now float above the bottom edge as cards with four rounded corners, and the selected row follows the curve of the card. The “More” menu for files and chats has a new design. On desktop, scrollbars in menus and dialogs are thinner and no longer square off the rounded corners on the right.
- The model menu no longer lists models that Hermes marks as signed out or unavailable to your account, and puts the provider in use first.

## v0.3.3 (2026-12-22)

- Redesigned the Hosts page: one card per host, rings for CPU, memory and disk, and aligned network and traffic figures. Cards sit side by side on desktop.
- Tapping a tab or a conversation responds right away. While a page is still downloading, a loading indicator shows instead of the old page, with a notice and a refresh button if it takes long.
- The conversation list on the Agent page no longer scrolls by itself, and it says why when conversations can't be loaded.
- Chat connections no longer go through the offline cache, and slow cache writes no longer hold up the page.
- Fixed the tab bar sitting right against the bottom edge of the screen, and Sunny's chat box covering it, when opened from the iPhone Home Screen.

## v0.3.2 (2026-12-22)

- Tapping a button no longer inserts a box above and pushes the page down. Forms, choices and confirmations open in a dialog, results and errors float at the bottom, and upload progress sits below the file list.
- Redesigned Settings → Updates: the version and the check result share one card. When Hostower manages Aleph, a button takes you to its Apps page.
- Desktop sidebar: only the most specific item is highlighted, and items are spaced apart so highlights no longer merge.
- The phone tab bar sits lower. Fixed extra empty space below it on short pages when opened from the iPhone Home Screen.
- Fixed menus in the Agent message box running off the phone screen. The attach and upload buttons now open the system file picker directly, without a second tap.
- Tapping Sunny no longer shows an unusable message box when no model is connected.
- In Settings, "Sunny" is now "Character" and "What she remembers" is now "Memories". Sunny is the current character.
- On iPad in landscape, opened from the Home Screen, the sidebar and content are no longer hidden behind the status bar.

## v0.3.1 (2026-12-22)

- Fixed the Agent page failing to open when no agent is connected. It now shows how to connect one.

## v0.3.0 (2026-12-22)

- **Alternate addresses**: Aleph can be opened from more than one address, for example a direct one and one relayed through a faster machine. List the others with `-alt-urls`; each must be a subdomain of the public address. A passkey added on one works on all of them.

## v0.2.0 (2026-12-22)

- **Updates**: Settings → Updates shows new versions and installs them with one click, or automatically when nobody is using Aleph. Every version is signature-checked, and Aleph goes back to the previous one if the new one doesn't start.
- When Hostower installed Aleph (`ALEPH_MANAGED_BY=hostower`), it only checks for new versions and leaves updating to Hostower.
- Ready-made images at `ghcr.io/tsienwan/aleph` for amd64 and arm64, and signed programs on the releases page. `docker compose up -d` no longer has to build from source.
- Sunny at the edge of the screen now just tilts half her head in, instead of showing half her body.

## v0.1.0 (2026-12-22)

First public version.

- **Media**: videos, comics, novels and PDFs from your Lumibox library, with progress, bookmarks, favorites, subtitles, on-the-fly conversion of formats browsers can't play, and offline copies.
- **Files**: browse, preview, upload, rename and delete files in Lumibox.
- **Search and downloads**: search your own files or your own Prowlarr, Jackett or Torznab indexer, and let Lumibox do the downloading. Share links to Aleph on Android.
- **Agents**: chat with Hermes, OpenClaw or Codex, see the tools they run, and approve risky steps.
- **Hosts**: status and dispatched tasks from Hostower.
- **Sunny**: a small 3D companion who can chat about what you are watching or reading, remembers what you tell her, and knows the weather.
- **Notices**: a bell and push notifications for things that need you, new episodes and finished downloads.
- Password plus authenticator code, passkeys, seven interface languages, light and dark themes, installable on phones.
