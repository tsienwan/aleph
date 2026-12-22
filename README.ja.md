# Aleph

[简体中文](README.zh-CN.md) | [繁體中文](README.zh-TW.md) | [English](README.md) | **日本語** | [한국어](README.ko.md) | [Français](README.fr.md) | [Deutsch](README.de.md)

**映画、漫画、小説、ファイル、AI エージェント、サーバーを 1 つのアプリに。** 自分でホストする、1 人用の、スマートフォン優先のアプリです。

![ホーム：続きを見る。隅にサニーがいます](docs/images/en/home.png)

Aleph は、自分で動かしているサービスへの入り口です。作品とファイルは [Lumibox](https://github.com/tsienwan/lumibox)、ホストの状態とタスクは [Hostower](https://github.com/tsienwan/hostower)、チャットは Hermes、OpenClaw、Codex から。持っているものだけつなげば使えます。3D の小さな相棒サニーが、見るときも読むときもそばにいます。

名前はヘブライ文字の最初の文字で、同名の短編小説に出てくる「すべてが見える一点」にもちなんでいます。

現在のバージョン：**v0.4.0**（[CHANGELOG.md](CHANGELOG.md) を参照）。外部のセキュリティ評価はまだ受けていません。

## 機能

| 分野 | できること |
| --- | --- |
| 動画 | ライブラリの動画を再生。シーク、連続再生、進み具合の記録、外部字幕と埋め込み字幕に対応。再生速度、ピクチャーインピクチャー、オープニングとエンディングのスキップ、スリープタイマーも使えます。ブラウザで再生できない形式は ffmpeg で変換します。 |
| 漫画・小説・PDF | 連続スクロール、1 ページ、見開き。左開きにも右開きにも対応。小説は txt、md、epub で、目次、しおり、本の中の検索、読み上げ、文字サイズと背景の変更ができます。 |
| ファイル | Lumibox のファイルの閲覧、プレビュー、アップロード、名前の変更、削除。 |
| 検索とダウンロード | 自分のファイルや、自分の Prowlarr、Jackett、Torznab を検索し、ダウンロードは Lumibox が行います。Android ではリンクを Aleph に共有できます。ダウンロードサイトは同梱していません。 |
| 作品情報 | TMDB、Bangumi、Open Library から表紙、あらすじ、出演者、評価を取得。表紙は元のファイルの隣に保存できます。 |
| オフライン | 作品を端末に保存し、通信がなくても開けます。 |
| Agent | Hermes、OpenClaw、Codex とチャット。画像とファイルも送れます。使ったツールが見え、質問には選択肢から答えられ、危険な操作は自分で承認します。公開する内容は、下書きを確認してから送られます。 |
| ホスト | サーバーの CPU、メモリ、ディスク、通信量と、Hostower 経由のタスク。承認は Hostower でのみ行います。 |
| サニー | いま見ている場面やページの話をし、教えたことを覚え、天気も知っています。モデルは OpenAI 互換なら何でも選べ、1 日の費用に上限があります。ツールを持たないので、あなたのものには触れません。 |
| お知らせ | 対応が必要なこと、新しい話、ダウンロード完了をベルとプッシュ通知で知らせます。 |
| 画面 | 7 つの言語、ライトとダークの外観。スマートフォンにもパソコンにもインストールできます。 |

## スクリーンショット

スクリーンショットの作品、ホスト、会話はすべて架空のものです。

**スマートフォンで**

![スマートフォンで](docs/images/en/phone.png)

| **Agent とチャットし、何をしたかを確認** | **ホストと依頼したタスク** |
| --- | --- |
| ![Agent とチャットし、何をしたかを確認](docs/images/en/agent.png) | ![ホストと依頼したタスク](docs/images/en/hosts.png) |

**動画ライブラリ**

![動画ライブラリ](docs/images/en/media.png)

## はじめかた

Docker と Compose v2 が必要です。

```sh
git clone https://github.com/tsienwan/aleph.git
cd aleph
docker compose up -d
docker compose logs aleph
```

<http://127.0.0.1:8660> を開き、ログにあるセットアップコードを入力してパスワードを決め、キーを認証アプリに登録します。そのあと**設定**でサービスをつなぎます。

何もつながずに画面を試すには、デモデータで起動します（Go 1.26+ と Node 24+ が必要）：

```sh
cd web && npm ci && npm run build && cd ..
go run ./cmd/aleph -demo
```

## ほかの端末から使う

公開アドレスを指定するまで、Aleph は `127.0.0.1` でしか開けません。HTTPS のリバースプロキシの後ろに置き、`docker-compose.yml` にアドレスを書きます：

```yaml
    command: ["-public-url", "https://aleph.example.com"]
```

Caddy なら、サイトの設定はこれだけです：

```
aleph.example.com {
    reverse_proxy 127.0.0.1:8660
}
```

パスキー、ホーム画面への追加、オフライン保存、プッシュ通知には HTTPS が必要です。

## 起動オプション

| オプション | 意味 |
| --- | --- |
| `-public-url` | 公開アドレス。例：`https://aleph.example.com` |
| `-alt-urls` | Aleph を開けるほかのアドレス。空白またはカンマ区切りで最大 10 個。例：より速いマシンを経由する `https://cn.aleph.example.com`。https で、公開アドレスのサブドメインである必要があります。パスキーはどのアドレスでも使えますが、ログインはアドレスごとに必要です。 |
| `-remux-cache-gb` | 変換した動画に使う容量（既定は 20 GB、0 で変換しない） |
| `-reset-login` | パスワード、認証アプリ、パスキーを消して、初期設定からやり直す |
| `ALEPH_KEY` | 環境変数：トークンを暗号化するための合言葉。本番では必ず設定してください。設定しないと鍵はデータディレクトリに置かれます。 |
| `ALEPH_MANAGED_BY` | 環境変数：Aleph をインストールし、アップデートを担当するツール（例：`hostower`）。設定すると、Aleph は新しいバージョンの有無だけを確認します。 |

データボリュームを丸ごとバックアップしてください。設定、進み具合、チャット、サニーの記憶がすべて入っています。

## アップデート

Aleph は 6 時間ごとに GitHub で新しいバージョンを確認します。**設定 → アップデート**からインストールするか、自動アップデートをオンにしてください。どのバージョンも署名を検証し、起動できないときは元のバージョンに戻ります。Hostower でインストールした場合は、Hostower でアップデートします。

## セキュリティ

- パスワードと認証コード、またはパスキーでログインします。重要な設定の変更時には、その場で認証コードを求めます。
- トークンはサーバー側だけに AES-256-GCM で暗号化して保存し、ブラウザには送りません。サービスのアドレスを変えたら、トークンも入れ直します。
- ファイル、エージェント、ほかのサービスから来た内容は、プレーンテキストかサンドボックス内で表示します。第三者の CDN は使いません。
- サニーは、同意したあとにだけ見ている内容を知り、その先の展開は渡されません。

脆弱性は非公開で報告してください：[SECURITY.md](SECURITY.md)。

## ドキュメント

| 文書 | 内容 |
| --- | --- |
| [docs/guide.md](docs/guide.md) | 各機能の詳しい説明（中国語） |
| [AGENTS.md](AGENTS.md) | コードを変更する人と AI アシスタント向けの規則（中国語） |
| [CHANGELOG.md](CHANGELOG.md) | リリースノート |

## 開発

バックエンドは標準ライブラリだけの Go、フロントエンドは React と TypeScript で、バイナリに埋め込みます。

```sh
cd web && npm ci && npm run build && cd ..
go run ./cmd/aleph
go run ./tools/check
```

`cmd/aleph-node` は、別のマシンの Codex CLI をつなぐ小さなノードです。

## クレジット

- 作品の情報と画像は [TMDB](https://www.themoviedb.org/)、[Bangumi](https://bgm.tv/)、[Open Library](https://openlibrary.org/) から取得できます。本製品は TMDB API を使用していますが、TMDB の承認や認定を受けたものではありません。
- 天気データ：[Open-Meteo](https://open-meteo.com/)（CC BY 4.0）。
- フォント：Inter、Noto Sans SC、Geist Mono（SIL Open Font License）。
- React、three.js、pdf.js、Lucide、Vite を使用しています。

## ライセンス

[AGPL-3.0](LICENSE)
