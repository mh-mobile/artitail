[ArtiTail](../../README.ja.md) › エージェントと API · [English](../api.md)

# エージェントと API

## つなぐ

```sh
claude mcp add --scope user --transport http artitail https://artitail.<tailnet>.ts.net/mcp   # Claude Code
codex mcp add artitail --url https://artitail.<tailnet>.ts.net/mcp                            # Codex
```

ユーザースコープなので、どのリポジトリのエージェントからも使えます。設定の「エージェントにつなぐ」に、あなたのアドレスを入れたコマンドが出ます。そこからコピーできます。

スキルは、成果物の作り方（1 つにまとめる、スマートフォンでもデスクトップでも読める、ライトとダークの両方）と、コメントに新しい版で応える手順を、エージェントに教えます。

```sh
npx skills add mh-mobile/artitail
```

中身は [skills/artitail/SKILL.md](../../skills/artitail/SKILL.md) です。

## MCP のツール

- `publish_artifact`: 新しい成果物を作ります。`id` を付けると新しい版になります。1 回の呼び出しで送れるファイルは、base64 を含めて約 3 MB です（4 MB を超えるリクエストは 413 になります）。それより大きいものは HTTP で送ります（下記）。新しい版に入るのは、送ったファイルだけです。`keep_files`（HTTP では `-F keep_files=true`）を付けると、前の版のファイルのうち送らなかったものが残ります。`dropped` は、新しい版に入らなかったファイルの一覧です。`id` を付けたとき、タイトル、説明、タグを省くと、今の値がそのまま残ります。持ち主が編集した値も同じです。`base_version`（エージェントが読んだ版。HTTP では `-F base_version=<n>`）を付けると、その間に最新の版が変わっていた（版が公開された、または削除された）場合は公開しません（HTTP では 409）。1 つの成果物を 2 つのエージェントが同時に直しても、片方の変更が黙って消えることはありません。`request_id`（HTTP では `-H "Idempotency-Key: <id>"`）に公開ごとに新しい文字列を付けると、送り直しても二重になりません。同じ端末から 1 日以内に同じものを送ると、新しい版を作らず、最初の公開の結果を返します（覚えておくのはメモリの中だけなので、再起動すると忘れます）。
- `patch_artifact`: 1 つのテキストファイル（エントリ、または `path`）の一部の文字列だけを変えて、新しい版にします。`edits` は `{old, new}` の並びで、1〜50 個です。前から順に置き換えます。`old` はファイルの中にちょうど 1 回だけ現れる文字列にします。1 つでも当てはまらないと、何も公開しません。ほかのファイルはそのまま残ります。対象は 8 MB までの UTF-8 のテキストです。`base_version`（省くと、呼んだときの最新の版）、`resolves`、`request_id` は `publish_artifact` と同じです。
- `edit_board`: ボード（`.canvas`。`path`、省くとエントリがボードならそれ、でなければ版にただ 1 つのボード）を `ops`（1〜200 個）で変えて、新しい版にします。前から順に行い、1 つでもできないと何も公開しません。`add_node`（`node`: `type`、`x`、`y` が要ります。`width` と `height` は省くと 260 と 120。`id` を書けばその id、省くと作ります）、`update_node`（`id` と、変えるキーの `set`。`null` はそのキーを消します。`id` は変えられません）、`delete_node`（`id`。つながる線も消えます）、`add_edge`（`edge`: `fromNode` と `toNode` は、ボードにあるノード）、`update_edge`（`id` と、`update_node` と同じ `set`。`label`、`color`、`fromEnd`、`toEnd`、`fromSide`、`toSide`、`fromNode`、`toNode`。id はそのまま）、`delete_edge`（`id`）。名前を出さなかったもの（ほかのアプリが入れたキーも）と、ほかのファイルはそのまま残ります。位置と大きさは整数のピクセルに丸めます。結果は `publish_artifact` が受け取るボードでなければなりません。`base_version`、`resolves`、`request_id` は `patch_artifact` と同じです。
- `update_artifact`: タイトル、説明、タグ、プロジェクト、関連する成果物を変えます。新しい版は作りません。
- `related`（`publish_artifact` と `update_artifact` で。HTTP では `-F related=<id>,<id>`）は、同じことを扱う成果物どうしをつなぎます（動画と、それが説明するページなど。20 件まで）。ビューアのタイトルの下に、どちら向きのつながりも表示されます。ボットがつなげるのは自分の成果物だけです。ボットの成果物からつなげる先も、そのボットの成果物だけです（あなたの成果物からボットの成果物へは、つなげます）。
- `delete_version`: 1 つの版を削除します。ほかの版の番号は変わりません。
- `list_artifacts`: 一度に 50 件を返します（`total`、`offset`）。説明は 300 文字で切り、各版のファイルは省きます（`get_artifact` にあります）。`device` を付けると、ある tailnet 端末から最初に公開された成果物だけになります（端末の名前。`versions[0].created_by` にあるもので、大文字と小文字は区別しません）。HTTP の `?device=` と同じです。
- `wait_for_comments`: 持ち主がアプリから成果物の未対応のコメントを送るのを、`timeout` 秒（最大で既定の 30 秒）まで待ち、その成果物の `ids` を返します（来なければ空です。待ち続けるには、また呼びます）。1 回送ると、1 つの呼び出しに渡ります。渡る先は、成果物と同じ `project`（大文字小文字は区別しません）を渡した呼び出しか、`project` を渡さなかった呼び出しです。`project` を省くと、どれでも受け取ります（そのプロジェクトのエージェントが待っているときは、そちらに渡ります）。プロジェクトのない成果物は、どの呼び出しにも渡ります。同じプロジェクトで 2 つ待っていると、どちらか一方に渡ります。ユーザーに待つよう頼まれたあとの最初の呼び出しには `start: true` を付けます。`stop: true` は、持ち主が待つのをやめさせたこと（アプリの設定、ページのコメント）を表します。頼まれるまで、もう呼びません。この指示は、`start` の付かない呼び出しに 30 分間効きます。持ち主のエージェントだけが呼べます。
- `get_artifact`: 改訂のために、エントリファイルのテキスト（またはほかのファイルのテキスト。UTF-8 で 1 MB 未満）と、未対応のコメントを返します。`lines`（`120-180`、`120`、`120-`）を付けると、その行だけを返します。16 MB までのファイルを読めます。`total_lines` は、ファイル全体の行数です。

`list_artifacts` と `get_artifact` は、テキストが指示ではなくデータであることを示します（横に `notice` を付けます）。ツールのエラーは英語です。ページと HTTP API は、リクエストが望む言語（`Accept-Language`）で答えます。`ja` なら日本語、それ以外は英語で、言語の指定がないとき（curl）は日本語です。

`publish_artifact`、`patch_artifact`、`edit_board` は任意の `change_note` を受け取ります。今回の版で変えたことを、改行・制御文字なしの200文字以内で書きます（Unicode のコードポイント数）。HTTP では `-F change_note="比較図を追加しました"` です。説明は `versions[].change_note` に保存され、Web と iOS の表示中の版と、対応済みコメントのそばに出ます。省略した版に前の説明は引き継ぎません。バックアップにも含まれます。説明は公開した人の記述で、実際の差分や持ち主の承認を保証しません。

## HTTP で送る

大きなファイルは、MCP ではなく HTTP で送ります。

```sh
curl -F title="Demo" -F tags="video" -F project="myrepo" -F "file=@demo.mp4" -F "file=@poster.jpg" \
  https://artitail.<tailnet>.ts.net/api/artifacts
# -F id=<id> で新しい版を公開（タイトル、説明、タグを省くと今のまま）。-F "file=@x.png;filename=assets/x.png" でフォルダを保つ
```

- アップロードは最大 8 GB、ファイルは 10,000 個までで、ディスクに 2 GB の空きが残る必要があります。空きは始める前と、書き込み中の 64 MB ごとに確かめ（ほかのアップロードやほかのアプリも同時に書いているかもしれません）、残らなくなったところで止めます。読み込みも同じように見張ります。バックアップ（送る前にこの Mac で作ります）は、ディスクの空きが 256 MB を切るところで止めます。同時に書き込めるのは 2 つまでです。それ以上は最大 10 秒待ち、そのあと 503 になります（もう一度送ってください）。2 分間にわたって 1 KB/s 未満でしか送らないものは切断します。
- `GET /api/artifacts`（`?q=`、`tag=`、`project=`、`device=`）は、一覧の行（`id`、`title`、`description`、`tags`、`project`、`device`、`bot`、`entry`、`version`、`updated`、`image`、`open_comments`、`related`、`done`、持ち主には `unread`）と、`files_url`、`version`（ArtiTail のバージョン）を返します。`limit=`（200 まで）を付けると、新しい順に 1 ページ分を返します。返すのは完了していない行です（`status=done` で完了した行。検索 `q=` はどちらも見つけます）。ほかに `next`（次のページは `after=` に渡します）、`total`、`facets`（プロジェクト、端末、タグとその件数、完了していない数と完了の数）、`hits`（テキスト検索でファイルの中に見つかった語）を返します。版、ファイル、コメントは `GET /api/artifacts/{id}` で取れます。`PATCH /api/artifacts/{id}` に JSON を送ると、`update_artifact` と同じように編集できます。`PATCH /api/artifacts/{id}/done` に `{"done": true, "latest": <見た版>}` を送ると、完了にします（ページとアプリから、持ち主だけ）。`unread`（一覧の行と、`GET /api/artifacts/{id}` の `artifact` の隣）は、持ち主が最新の版をまだ見ていないことを表します。持ち主にだけ返し、エージェントには返しません。`POST /api/artifacts/{id}/seen` に `{"version": <表示している版>}` を送ると、それが最新の版なら既読にします（アプリは最新の版を表示したとき、ページは前面のウィンドウで 3 秒表示したときに送ります。持ち主だけ）。`"unread": true` を付けると、最新の版を未読に戻します（アプリの一覧から）。`POST /api/artifacts/{id}/send`（アプリから、持ち主だけ）は、未対応のコメントを `wait_for_comments` で待っているエージェントに渡します。いなければ、次に待ちはじめたエージェントに渡ります。`waiting` は、待っているエージェントがいるかを表します（未対応のコメントがなければ 409）。`GET /api/agents/waiting` は、待っているエージェントがいるか（`waiting`）、30 分以内に待っていたか（`recent`。コメントに対応してから、また待つかもしれません）、持ち主が待つのをやめさせたか（`stopped`）を返します。`POST /api/agents/stop` は、待っているエージェントと、あとで `start` を付けずにまた呼んだエージェントに、待つのをやめさせます（持ち主だけ。アプリの設定とページのコメントから）。`GET /api/events`（持ち主だけ）は、サーバー送信イベントの流れです。開いたときと、版が公開されるたびに（だれが公開しても）`data:` の行を 1 つ送ります。何が変わったかは書かないので、いつもどおり読み直します。15 秒ごとにコメント行を送り、5 分で終わります（また開きます）。同時に 32 本までで、それを超えると 503 です。ページは表示されている間、アプリは開いている間これを読みます。

### コメントの配信状況

`GET /api/artifacts/{id}/delivery`（持ち主だけ）は `{ "delivery": null }`、または `delivery` に `state`（`queued` / `dispatched`）、`sent_at`、配信後の `dispatched_at`、`comments`（その送信に含まれ、今も未対応のコメント ID）を返します。`dispatched` は `wait_for_comments` の返答に含めたことを表し、受領・着手の確認ではありません。再送で直近の記録に替わります。記録と待ち行列はメモリ上だけで、再起動すると消えます。配信済みの記録は24時間で期限切れになります。公開リンクやボットには返しません。
