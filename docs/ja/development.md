[ArtiTail](../../README.ja.md) › 開発 · [English](../development.md)

# 開発

## ソースから動かす

Go 1.27.4 以降が必要です（`go.mod`）。

```sh
go build -o artitail .
./artitail                 # artitail と artitail-files として tailnet に参加
./artitail -dev            # ローカルで試す: アプリは localhost:8080、ファイルは localhost:8081、公開リンクは localhost:8082
```

フラグ: `-data`（既定は `~/Library/Application Support/artitail/data`。`-dev` では `…/artitail/dev-data` なので、テスト実行がサービスの成果物に触れることはありません。2 つの artitail が 1 つのデータフォルダを使うことはできません）、`-state`（既定は `~/Library/Application Support/artitail`）、`-hostname`（既定は `artitail`。ほかのノードは `<hostname>-files` と `<hostname>-share`）、`-claude`（[AI に聞く](ask-ai.md)）、`-export` と `-import`（[バックアップ](usage.md#バックアップ)）、`-dev`、`-version`。

### Linux

Linux でもビルドして動かせます（Homebrew と `scripts/release.sh` は Mac 用です）。フォルダは Go の既定に従い、`~/Library/Application Support/artitail` の代わりに `~/.config/artitail`（上の `data/` とノードの鍵）を、「AI に聞く」の作業フォルダには `~/.cache/artitail` を使います。Mac で Linux 用にビルドするには `GOOS=linux GOARCH=arm64 go build -o artitail .` を実行します（x86 なら `amd64`）。動かし続けるには、バイナリを `~/bin/artitail` にコピーし、systemd のユーザーサービスにします。

```ini
# ~/.config/systemd/user/artitail.service
[Unit]
Description=ArtiTail

[Service]
ExecStart=%h/bin/artitail
Restart=on-failure

[Install]
WantedBy=default.target
```

```sh
systemctl --user enable --now artitail
loginctl enable-linger "$USER"     # ログアウトしている間も動かす
journalctl --user -u artitail -f   # 最初の起動で、ログインの URL がここに出る
```

すでに ArtiTail が動いているマシンや、ArtiTail のある tailnet では、`-hostname` で別の名前を付けます（同じマシンなら `-data` も別にします）。

## 保存場所

`data/<id>/meta.json` と `data/<id>/v<N>/<files>` です。公開するたびに新しい版ができます。古い版はもとの URL に残ります。ビューアには版のメニューがあります（`#<id>/v<N>` は 1 つの版へのリンクです）。`get_artifact` は `version` を受け取り、前の版を読めます。

## コードの地図

Go のパッケージは 3 つです。`main`（ルート）がサービスを起動し、`internal/store` が成果物をディスクに保存し、`internal/server` が HTTP と MCP に答えます。server は、store が公開している API を通して成果物を読み書きします。ファイル 1 つが 1 つの部分です。テストはコードと並ぶ `*_test.go` にあります。HTTP を通すテストは、store の部分のものでも `internal/server` にあります。

| | ファイル |
|---|---|
| 起動 | `main.go`: フラグ、tsnet のノードと、リクエストがだれから来たか（WhoIs）、データフォルダのロック、`-export` と `-import` |
| アプリのオリジン | `internal/server/`: `http.go`: `App`、ルートの表（`Handler`）、ガード（ホスト、CSRF、ボット、持ち主）、ページのエラー文の日本語と英語（`words`、`japanese`）、JSON のヘルパー · `ui.go`: ページ、その CSP、マニフェスト、アイコン · `api.go`: 一覧、取得、編集、削除、アップロード · `list.go`: 一覧の 1 ページ（絞り込み、検索、選択肢の件数） · `backup.go`: 書き出し、読み込み、1 つの版の zip · `mcp.go`: MCP のツール · `ask.go`: 「AI に聞く」（ルート、`claude` の実行） · `ask_input.go`: `claude` に渡すもの · `comments.go`: コメントのルート · `board.go`: スクリプトなしのページとして描くボード（`?render`、公開リンク）と、`edit_board` の操作 · `search.go`: 全文検索 · `events.go`: `GET /api/events`（持ち主に新しい版を知らせるストリーム） |
| ファイルのオリジン | `internal/server/`: `files.go`: 保存したファイルの配信 · `markdown.go`: レンダリングした Markdown と Mermaid |
| 公開リンク | `internal/server/`: `share.go`: リンクと、アプリの共有 API · `share_public.go`: 公開サーバーと、その Funnel ノード |
| ほかの端末 | `internal/server/isolation.go`: ノードのタグ（残しておき、ログインし直すときにまた求めます）と、設定に出すポリシー（[ほかの端末を守る](security.md#ほかの端末を守る)）。タグを付けたノードの持ち主は、`main.go` の `isOwnerOf` が決めます |
| ディスク | `internal/store/`: `store.go`: 成果物、版、名前、上限、ボットが触れてよいもの、人が起こせるエラー（日本語つき、`Words`） · `comments.go`: 次の版へのコメント · `backup.go`: バックアップの zip（`-export`、`-import` も） · `trash.go`: ゴミ箱 · `settings.go`: 設定のスイッチ · `thumb.go`: 動画、写真、ページのサムネイル、「AI に聞く」用の動画の 1 コマ · `board.go`: 公開できるボードの条件 · `diff.go`: 前の版から変わったファイル |
| UI | `internal/server/ui/`: `index.html`、`app.css`、`en.js`、`js/*.js`: 別々に編集し、1 つのページとして配信します（スクリプトはインラインのままで、ハッシュで固定します）。`js/` のファイル（一覧、ビューア、差分、アップロード、共有、AI に聞く、コメント…）は、名前の順につないで上から下へ実行されるので、順序を保ってください。テキストは日本語で、`t()` を通します。`en.js` にそれぞれの英語があり、`i18n_test.go` が確認します。 |
| iOS アプリ | `ios/`：`project.yml`（XcodeGen）、`ArtiTail/Domain`（サーバーの JSON を値で。`Board.swift`：ボード、その下書き、変更の確認）、`Network/`（`API.swift`：リクエスト、`SharedAddress.swift`：共有の拡張機能が読むアドレス、`Recent.swift`：ウィジェットの行）、`State/`（`Library`：画面が読むもの、`Server`：アドレス、`Saved`：オフライン用に保存した動画）、`UI/`（一覧、成果物、プレーヤー、コメント、追加と編集、AI に聞く、差分、設定。`BoardView.swift` と `BoardInk.swift`：ボードと手書き、`DigestView.swift`：未読のカード、`SavedView.swift`：保存した動画）。`ArtiTailShare/`：共有の拡張機能、`ArtiTailWidget/`：ウィジェット、`ArtiTailNotify/`：通知のタイトル（どれも `Domain` と `Network` も一緒にビルドします）。通知のサーバー側は `internal/server/push.go` です。テストは `ArtiTailTests` で、`cd ios && xcodebuild test -scheme ArtiTail -destination 'platform=iOS Simulator,name=<シミュレータ>'` で流します。GitHub Actions でも、XcodeGen で作ったプロジェクトを ad-hoc 署名（チームなし）でビルドして流します。 |
| リリース | `scripts/release.sh <version>`: `main` で、コミットしていない変更がなく、まだタグのない版（失敗した実行がこのコミットにタグを付けたものは可）で実行します。ゲートには `ffmpeg`、`node`、Playwright の Chromium（`npx playwright install chromium`）、`govulncheck` が、その先には `python3`、`tailscale` の CLI（か `ARTITAIL_URL`）、push できる tap のチェックアウト、`gh`（CI の確認と GitHub のリリースに使います）が必要です。リリースのゲート（HEAD のきれいな書き出しに対する gofmt、vet、テスト、govulncheck）を実行します。テストは `ARTITAIL_STRICT=1` 付きで動かすので、入っていないプログラムが要るテストは飛ばされずに失敗します（自分で同じように動かすときも、これを付けます）。続いて `main` を push し、その CI（`.github/workflows/test.yml`。iOS アプリの Xcode 26 でのビルドとテストもします）が通るのを待ちます。失敗したら止まります。そのあと、サービスのデータフォルダ（`ARTITAIL_DATA`、既定は `~/Library/Application Support/artitail/data`）を `ARTITAIL_BACKUPS`（既定は `~/Library/Application Support/artitail-backups`）に複製し（`scripts/copy-data.sh`。APFS のクローンなのですぐ終わります。新しい 5 つを残します）、複製できなければ止まります。次に、タグを push し、`mh-mobile/tap` の formula を更新し（`brew upgrade` と `brew test` も）、サービスを再起動し、動いていることを確かめ、GitHub のリリースを作ります。タグのあとで失敗したら、同じコミットでもう一度実行します。タグの続きから進みます（新しい版がまだ動いていなければ、データフォルダーはもう一度コピーします）。`GATE_ONLY=1` はゲートだけを実行します。 |

**リリース前の複製に戻す。** 複製（`data-v<前のバージョン>-<日時>`）は、ゴミ箱、公開リンク、設定も含むデータフォルダ全体です。そのあとに公開したものやコメントは入っていません。サービスを止めてから戻します。置き換えるフォルダは、確かめ終わるまで残しておきます。

```sh
brew services stop artitail
cd ~/Library/Application\ Support/artitail
mv data data-before
cp -cR ../artitail-backups/data-v0.107.0-20261223-065432 data   # 戻したい複製
brew services start artitail
```

完全に削除したものや取り消した公開リンクは、それより前に作った複製には、あと 5 回リリースして入れ替わるまで残ります。その分のディスクも空きません。すぐに消したいときは、その複製を削除します。データフォルダを Time Machine から外してあれば、スクリプトは複製も外します。戻したフォルダは、もう一度外します（`tmutil addexclusion data`）。

新しいルートはその部分の `*Routes` 関数に入れます。すべてのリクエストに対するチェックは `internal/server/http.go` に入れます。ボットが使ってよいルートは、`botRoutes`（`http.go`）にも入れます。
