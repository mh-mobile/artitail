<p align="center"><img src="docs/logo.png" width="128" height="128" alt="ArtiTail"></p>

# ArtiTail

[English](README.md)

**AI エージェントが作ったものをすべて置いておける、自分だけの場所です。**

- tailnet の中だけにあります。HTML ページ、動画、音声、PDF、スライド、Markdown、ボードは自分の Mac に置かれ、公開リンクを作らないかぎり外には出ません。
- エージェントは MCP（または普通の HTTP）で公開や改訂をして、ビューアの URL を受け取ります。あなたはデスクトップや iPhone で見ます。
- 版はすべて残ります。見ているもの（動画のある場面でも）について Claude に聞いたり、次の版へのコメントを残したり、1 つの版をリンクで共有したりできます。

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/hero-dark.png">
  <img src="docs/hero-light.png" alt="成果物の一覧と、ビューアに表示した HTML のレポート">
</picture>

<p>
  <img src="docs/ask.png" width="300" alt="0:05 で一時停止した動画の場面について Claude に聞いているところ">
  <img src="docs/comments.png" width="300" alt="次の版へのコメント。1 つは v2 で対応済み">
</p>

UI は日本語に設定した端末では日本語、それ以外では英語で表示されます（スクリーンショットは日本語の UI で、成果物は架空のものです）。

## はじめかた

1. Tailscale の管理画面で **MagicDNS** と **HTTPS Certificates** をオンにします。
2. Mac に ArtiTail を入れて起動します。
   ```sh
   brew install mh-mobile/tap/artitail
   brew services start artitail   # ログイン時に起動。ログ: $(brew --prefix)/var/log/artitail.log
   ```
   ログにログイン用の URL が出ます。それを開くと、ファイル用ノードの URL がもう 1 つ出ます。再利用できる auth key を使うときは、`brew services start` の前に `launchctl setenv TS_AUTHKEY <key>` を実行します（サービスはシェルの変数を読みません）。参加できたら `launchctl unsetenv TS_AUTHKEY` で消します。ノードの状態は `~/Library/Application Support/artitail` に置かれます。秘密鍵が入っているので、コミットしないでください。
3. エージェントをつなぎます（ユーザースコープなので、どのリポジトリのエージェントからも使えます。設定の「エージェントにつなぐ」に、あなたのアドレスを入れたコマンドが出ます）。
   ```sh
   claude mcp add --scope user --transport http artitail https://artitail.<tailnet>.ts.net/mcp   # Claude Code
   codex mcp add artitail --url https://artitail.<tailnet>.ts.net/mcp                            # Codex
   npx skills add mh-mobile/artitail   # 任意: 成果物の作り方とコメントへの対応のしかた
   ```
4. Mac や iPhone で `https://artitail.<tailnet>.ts.net` を開きます。tailnet の中の端末なら、アドレス欄に `artitail/` と打ってもそこへ移ります（MagicDNS の短い名前。Safari では `/` が要ります）。
5. （任意・おすすめ）設定の「ほかの端末を守る」で、ArtiTail の鍵が漏れてもほかの端末に届かないようにできます。ボットを使うなら、ボットが届く先も絞ります（[アクセス、ボット、セキュリティ](docs/ja/security.md)）。

更新するときは、`brew upgrade artitail` のあと `brew services restart artitail` を実行します。

Linux では[開発の「Linux」](docs/ja/development.md#linux)のとおりソースからビルドします。

## できること

- 成果物を日ごとの一覧で見られます。プロジェクト、端末、タグで絞り込み、タイトルやファイルの本文で検索できます。版はすべて残り、版どうしの差分も見られます。見終わったものは「完了」に、また見るものは「ストック」に分けられます。[アプリの使い方](docs/ja/usage.md)
- エージェントは MCP か HTTP で公開します。`base_version` を付けると、その間に出た版を上書きしません。[エージェントと API](docs/ja/api.md)
- ボード（メモ、画像、リンクを矢印でつなぐ。JSON Canvas）を、Web と iPhone アプリで編集できます。エージェントは `edit_board` で変えます。[ボード](docs/ja/usage.md#ボード)
- ホワイトボードでは、手書きで描き、消し、あとから直せます。ほかと同じように版で残ります。ボードの手書きも同じエディターで書きます。エージェントは絵として見られます。[ホワイトボード](docs/ja/usage.md#ホワイトボード)
- iPhone アプリでは一覧とビューアのほか、手書きもできるボード、未読を 1 枚ずつ見るカード、オフライン用に保存した動画、共有シート、ホーム画面のウィジェット、通知が使えます。[iPhone アプリ](docs/ja/ios.md)
- 見ているものについて AI に聞けます。次の版へのコメントも残せます。コメントは待っているエージェントに送れます。[AI に聞く・コメント](docs/ja/ask-ai.md)
- 公開リンク：Tailscale を使っていない人に、1 つの版を見せます。[公開リンク](docs/ja/sharing.md)
- バックアップ：zip に書き出し、また読み込めます。[バックアップ](docs/ja/usage.md#バックアップ)
- アクセス制御は tailnet そのものです。タグの付いた端末はボットになり、自分のものしか見えません。[アクセス、ボット、セキュリティ](docs/ja/security.md)

ソースからのビルド、コードの地図、リリースの手順は[開発](docs/ja/development.md)にあります。

## サードパーティ

`internal/server/ui/vendor/mermaid-12.3.0.min.js.gz` は [Mermaid](https://github.com/mermaid-js/mermaid) 12.3.0 です（MIT。`internal/server/ui/vendor/mermaid-LICENSE` を参照。同梱ライブラリの表示は、ファイルの中に残してあります）。```` ```mermaid ```` のブロックを含む、レンダリングした Markdown のページだけが読み込みます。
