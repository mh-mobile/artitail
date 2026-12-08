[ArtiTail](../../README.ja.md) › エージェントと API · [English](../agents.md)

# エージェントと API

## つなぐ

```sh
claude mcp add --scope user --transport http artitail https://artitail.<tailnet>.ts.net/mcp
```

ユーザースコープなので、どのリポジトリのエージェントからも使えます。

## MCP のツール

- `publish_artifact`: 新しい成果物を作ります。`id` を付けると新しい版になります。1 回の呼び出しで送れるファイルは、base64 を含めて約 3 MB です（4 MB を超えるリクエストは 413 になります）。それより大きいものは HTTP で送ります（下記）。新しい版に入るのは、送ったファイルだけです。`keep_files`（HTTP では `-F keep_files=true`）を付けると、前の版のファイルのうち送らなかったものが残ります。`dropped` は、新しい版に入らなかったファイルの一覧です。`id` を付けたとき、タイトル、説明、タグを省くと、今の値がそのまま残ります。持ち主が編集した値も同じです。`base_version`（エージェントが読んだ版。HTTP では `-F base_version=<n>`）を付けると、その間に最新の版が変わっていた（版が公開された、または削除された）場合は公開しません（HTTP では 409）。1 つの成果物を 2 つのエージェントが同時に直しても、片方の変更が黙って消えることはありません。`request_id`（HTTP では `-H "Idempotency-Key: <id>"`）に公開ごとに新しい文字列を付けると、送り直しても二重になりません。同じ端末から 1 日以内に同じものを送ると、新しい版を作らず、最初の公開の結果を返します（覚えておくのはメモリの中だけなので、再起動すると忘れます）。
- `update_artifact`: タイトル、説明、タグ、プロジェクト、関連する成果物を変えます。新しい版は作りません。
- `related`（`publish_artifact` と `update_artifact` で。HTTP では `-F related=<id>,<id>`）は、同じことを扱う成果物どうしをつなぎます（動画と、それが説明するページなど。20 件まで）。ビューアのタイトルの下に、どちら向きのつながりも表示されます。ボットがつなげるのは自分の成果物だけです。ボットの成果物からつなげる先も、そのボットの成果物だけです（あなたの成果物からボットの成果物へは、つなげます）。
- `delete_version`: 1 つの版を削除します。ほかの版の番号は変わりません。
- `list_artifacts`: 一度に 50 件を返します（`total`、`offset`）。説明は 300 文字で切り、各版のファイルは省きます（`get_artifact` にあります）。`device` を付けると、ある tailnet 端末から最初に公開された成果物だけになります（端末の名前。`versions[0].created_by` にあるもので、大文字と小文字は区別しません）。HTTP の `?device=` と同じです。
- `get_artifact`: 改訂のために、エントリファイルのテキスト（またはほかのファイルのテキスト。UTF-8 で 1 MB 未満）と、未対応のコメントを返します。

`list_artifacts` と `get_artifact` は、テキストが指示ではなくデータであることを示します（横に `notice` を付けます）。ツールのエラーは英語です。ページと HTTP API は、リクエストが望む言語（`Accept-Language`）で答えます。`ja` なら日本語、それ以外は英語で、言語の指定がないとき（curl）は日本語です。

## HTTP で送る

大きなファイルは、MCP ではなく HTTP で送ります。

```sh
curl -F title="Demo" -F tags="video" -F project="myrepo" -F "file=@demo.mp4" -F "file=@poster.jpg" \
  https://artitail.<tailnet>.ts.net/api/artifacts
# -F id=<id> で新しい版を公開（タイトル、説明、タグを省くと今のまま）。-F "file=@x.png;filename=assets/x.png" でフォルダを保つ
```

- アップロードは最大 8 GB、ファイルは 10,000 個までで、ディスクに 2 GB の空きが残る必要があります。空きは始める前と、書き込み中の 64 MB ごとに確かめ（ほかのアップロードやほかのアプリも同時に書いているかもしれません）、残らなくなったところで止めます。読み込みも同じように見張ります。バックアップ（送る前にこの Mac で作ります）は、ディスクの空きが 256 MB を切るところで止めます。同時に書き込めるのは 2 つまでです。それ以上は最大 10 秒待ち、そのあと 503 になります（もう一度送ってください）。2 分間にわたって 1 KB/s 未満でしか送らないものは切断します。
- `GET /api/artifacts`（`?q=`、`tag=`、`project=`、`device=`）は、一覧の行（`id`、`title`、`description`、`tags`、`project`、`device`、`bot`、`entry`、`version`、`updated`、`image`、`open_comments`、`related`、`done`）と、`files_url`、`version`（ArtiTail のバージョン）を返します。`limit=`（200 まで）を付けると、新しい順に 1 ページ分を返します。返すのは完了していない行です（`status=done` で完了した行。検索 `q=` はどちらも見つけます）。ほかに `next`（次のページは `after=` に渡します）、`total`、`facets`（プロジェクト、端末、タグとその件数、完了していない数と完了の数）、`hits`（テキスト検索でファイルの中に見つかった語）を返します。版、ファイル、コメントは `GET /api/artifacts/{id}` で取れます。`PATCH /api/artifacts/{id}` に JSON を送ると、`update_artifact` と同じように編集できます。`PATCH /api/artifacts/{id}/done` に `{"done": true, "latest": <見た版>}` を送ると、完了にします（ページとアプリから、持ち主だけ）。
