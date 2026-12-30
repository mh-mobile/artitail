[ArtiTail](../../README.ja.md) › エージェントと API · [English](../api.md)

# エージェントと API

## つなぐ

```sh
claude mcp add --scope user --transport http artitail https://artitail.<tailnet>.ts.net/mcp   # Claude Code
codex mcp add artitail --url https://artitail.<tailnet>.ts.net/mcp                            # Codex
```

ユーザースコープなので、どのリポジトリのエージェントからも使えます。設定の「エージェントにつなぐ」に、あなたのアドレスを入れたコマンドが出ます。そこからコピーできます。

スキルは成果物の作り方（1 つにまとめる、スマートフォンでもデスクトップでも読める、ライトとダークの両方）と、コメントに新しい版で応える手順を、エージェントに教えます。

```sh
npx skills add mh-mobile/artitail
```

中身は [skills/artitail/SKILL.md](../../skills/artitail/SKILL.md) です。

## MCP のツール

- `publish_artifact`: 新しい成果物を作ります。`id` を付けると新しい版になります。1 回の呼び出しで送れるファイルは、base64 を含めて約 3 MB です（4 MB を超えるリクエストは 413 になります）。それより大きいものは HTTP で送ります（下記）。エージェントは、自分の線を足した（新しい id で、持ち主の線はそのまま）`.ink` を公開して、ホワイトボードに描けます。形式はツールの説明にあり、サーバーが読めないものは理由を添えて断ります。`handwriting/` の下は持ち主のものなので、エージェントは変えません。
  - `project`（必須）: エージェントが作業している git リポジトリ（求め方はツールの説明にあります）。リポジトリの外では空の文字列にします。新しい版では無視します。成果物を移すには `update_artifact` を使います。
  - `files`（必須）: その版のファイルで、1 つずつ `{path, content, base64}` です。`path` は成果物の一番上からの相対パスで、フォルダを含められます（`assets/app.js`）。ページから読むときは `/<id>/…` ではなく相対アドレスで指定します（Chrome と Firefox では読めないためです）。Safari では、ページが `no-referrer` を指定していると自分のファイルを読めません。`content` は UTF-8 のテキストで、`base64` が `true` のときは base64 です。
  - `entry`: ビューアが開くファイルです。省くと、ボード（`.canvas`）、なければ `index.html`、なければホワイトボード（`.ink`）、ページ、動画、音声、PDF、Markdown、最初の写真の順に選びます。`keep_files` を付けたときは、前の版のエントリです。
  - `title`、`description`、`tags`: `id` を付けたとき、省くと今の値がそのまま残ります。持ち主が編集した値も同じです。
  - `keep_files`（HTTP では `--form-string keep_files=true`）: 新しい版に入るのは、送ったファイルだけです。`keep_files` を付けると、前の版のファイルのうち送らなかったものも残ります。
  - `base_version`（エージェントが読んだ版。HTTP では `--form-string base_version=<n>`）を付けると、その間に最新の版が変わっていた（版が公開された、または削除された）場合は公開しません（HTTP では 409）。1 つの成果物を 2 つのエージェントが同時に直しても、片方の変更が知らないうちに消えることはありません。
  - `resolves`（`id` と一緒に。HTTP では `--form-string resolves=<id>,<id>`）: この版で対応した、未対応のコメントの id です。それらは同じ書き込みの中で、その版で対応済みになります。コメントを対応済みにできるのは、持ち主のエージェントと、自分の成果物についてのボットだけです。ほかの呼び出し元の id は、すべて `not_resolved` に入ります。
  - `request_id`（HTTP では `-H "Idempotency-Key: <id>"`）に公開ごとに新しい文字列を付けると、送り直しても二重になりません。同じ端末から同じものを送ると、新しい版を作らず、最初の公開の結果を返します。ArtiTail を再起動したあとも同じです（id はハッシュにして成果物と一緒に 7 日のあいだ残します。持ち主のページかアプリから送ったものは、作った版があるあいだと、その版を削除してから 7 日のあいだです）。送り直すときは、まったく同じ内容を送ります。中身（ファイル、項目、項目の順番）が違うと、公開せずにエラーを返し、最初の公開がどの版になったかを知らせます。HTTP では、ファイルの順番は違ってもかまいません。違ってよいのは `base_version`、`change_note`、`resolves` だけです。その版がそのあと削除されていたら、もう一度公開します。
  - 結果は `id`、`version`（この公開で作った版。送り直しなら最初の公開の版で、そのあとにもっと新しい版が出ていることもあります）、`view_url`、`entry_url`（その版のエントリ）です。`resolves` を付けたときは、`resolved`（対応済みになった id）と `not_resolved`（それ以外）も返し、それぞれの理由を `why` に入れます。`dropped` は、前の版にあって新しい版にないファイルの一覧です。戻すときは、`keep_files` を付けて、そのファイルももう一度送ります。`keep_files` だけだと、残るのは直前の版にあるファイルだけです。`entry` を省くと、こうして送り直した前の版のエントリが、またエントリになります（`data.json` だけを送って `index.html` が抜けたときなど）。
- `patch_artifact`: 1 つのテキストファイル（エントリ、または `path`）の一部の文字列だけを変えて、新しい版にします。`edits` は `{old, new}` の並びで、1〜50 個です。前から順に置き換えます。`old` はファイルの中にちょうど 1 回だけ現れる文字列にします。1 つでも当てはまらないと、何も公開しません。ほかのファイルはそのまま残ります。対象は 8 MB までの UTF-8 のテキストです。`base_version`（省くと、呼んだときの最新の版）、`resolves`、`request_id` は `publish_artifact` と同じです。
- `edit_board`: ボード（`.canvas`。`path`、省くとエントリがボードならそれ、でなければ版にただ 1 つのボード）を `ops`（1〜200 個）で変えて、新しい版にします。前から順に行い、1 つでもできないと何も公開しません。`add_node`（`node`: `type`、`x`、`y` が要ります。`width` と `height` は省くと 260 と 120。`id` を書けばその id、省くと作ります）、`update_node`（`id` と、変えるキーの `set`。`id` は変えられません。`null` はそのキーを消しますが、`x`、`y`、`width`、`height`、`type` は消せません）、`delete_node`（`id`。つながる線も消えます）、`add_edge`（`edge`: `fromNode` と `toNode` は、ボードにあるノード）、`update_edge`（`id` と、`update_node` と同じ `set`。`label`、`color`、`fromEnd`、`toEnd`、`fromSide`、`toSide`、`fromNode`、`toNode`。`fromNode` と `toNode` はボードにあるノードでなければならないので、`null` では消せません。id はそのまま）、`delete_edge`（`id`）。名前を出さなかったもの（ほかのアプリが入れたキーも）と、ほかのファイルはそのまま残ります。位置と大きさは整数のピクセルに丸めます。結果は `publish_artifact` が受け取るボードでなければなりません。`base_version`、`resolves`、`request_id` は `patch_artifact` と同じです。
- `update_artifact`: タイトル、説明、タグ、プロジェクト、関連する成果物を変えます。新しい版は作りません。省いた項目はそのまま残ります。`tags` と `related` は一覧全体を置き換えます。
- `related`（`publish_artifact` と `update_artifact` で。HTTP では `--form-string related=<id>,<id>`）は、同じことを扱う成果物どうしをつなぎます（動画と、それが説明するページなど。20 件まで）。ビューアのタイトルの下に、どちら向きのつながりも表示されます。ボットがつなげるのは自分の成果物だけです。ボットの成果物からつなげる先も、そのボットの成果物だけです（あなたの成果物からボットの成果物へは、つなげます）。
- `delete_version`: `id` と `version` で指定した 1 つの版を削除します。ほかの版の番号は変わりません。最新の版を削除すると、1 つ前の版が最新になります。版が 1 つしかないときは削除できません。成果物ごと HTTP で削除します。ボットは呼べません。
- `list_artifacts`: 呼び出し元から見える成果物を、新しい順に一度に 50 件返します（`total` は当てはまる件数です。続きは `offset` で取ります）。
  - `query`: タイトル、説明、タグ、エントリのファイル名、プロジェクトに含まれる文字列です。大文字と小文字は区別しません。
  - `in_files`: `query` が 2〜100 文字のとき、それぞれの最新の版のテキスト（ページ、Markdown、ボード、コード、字幕、テキスト・JSON・YAML・TOML・CSV のファイル）も探します。
  - `tag`（完全一致）と `project`（大文字と小文字は区別しません）。
  - `device`: ある tailnet 端末から最初に公開された成果物だけにします（端末の名前。`versions[0].created_by` にあるもので、大文字と小文字は区別しません）。HTTP の `?device=` と同じです。
  - `limit`（最大で既定の 50）と `offset`。
  - 結果は `artifacts` と `total` です。`in_files` を付けたときは、`in_files`（このページの成果物について、id ごとに、見つかった `file` とその前後の `text`）と `partial`（最後まで読まなかったファイルがあるとき `true`。読むのは 1 ファイル 8 MB まで、全部で 512 MB か 20 秒までです。`project` か `tag` で絞ります）も返します。ページは、読んだときの文章として探します。スクリプトとスタイルは探さず、途中から太字になる言葉も見つかります。Markdown も同じです。それぞれの成果物は、コメントの代わりに `open_comments` を持ち、版は最初と最新だけを入れ、その `files` は `null` です。ファイルが 50 個を超えると、成果物の `files` も `null` になります。説明は 300 文字で切ります。読んだ版のファイルと未対応のコメントは、`get_artifact` で取れます。
- `wait_for_comments`: 持ち主がアプリかページから成果物の未対応のコメントを送るのを、`timeout` 秒（最大で既定の 30 秒）まで待ち、その成果物の `ids` を返します。来なければ空です（待ち続けるには、また呼びます）。
  - 1 回送ると、1 つの呼び出しに渡ります。`project` を付けた呼び出し（大文字と小文字は区別しません）は、そのプロジェクトの成果物の分を受け取ります。`project` を付けない呼び出しは、どれでも受け取ります。ただし、そのプロジェクトのエージェントが待っているものは受け取りません。プロジェクトのない成果物の分は、`project` を付けない呼び出しが待っていればそちらに、いなければどの呼び出しにも渡ります。同じプロジェクトで 2 つ待っていると、どちらか一方に渡ります。
  - ユーザーに待つよう頼まれたあとの最初の呼び出しには `start: true` を付けます。
  - 結果の `stop: true` は、持ち主が待つのをやめさせたこと（アプリの設定、ページのコメント）を表します。ユーザーに頼まれるまで、もう呼びません。この指示は `start` の付かない呼び出しに 30 分間効きます。
  - 呼べるのは持ち主のエージェントだけです。ほかの呼び出し元にはエラーを返します。
- `get_artifact`: 改訂のために、成果物の情報と、1 つのファイルのテキストと、未対応のコメントを返します。`version` で前の版を読みます（省くと最新の版）。`path` でほかのファイルを読みます（省くとその版のエントリ）。`lines`（`120-180`、`120`、`120-`）を付けると、その行だけを返します。16 MB までのファイルを読めます。`.ink` ファイル（ホワイトボードか、`handwriting/` の下の持ち主の手書き）では、その絵（PNG の画像コンテンツ）も返すので、エージェントが見られます。`path` と `lines` を付けずに読むと、持ち主が未対応のコメントに付けた画像も、一緒に返します。`pictures` に、どの画像がどのコメントのものかを並び順で示します。1 回に 8 枚までで、残りは URL で示します。`comments_only: true`（`path`、`lines` とは一緒に使えません）を付けると、ファイルのテキストと、最初と最新以外の版を省きます。ページのテキストは 1 MB になることもあるので、コメントだけを読むときに使います。
  - 結果は `artifact`（その `versions` はすべての版を並べ、ファイルは読んだ版の分だけ入れます）、`version`、`path`、`view_url`、`files_url`（その版の基準の URL。ファイルのパスを足します）、`text`（1 MB 未満の UTF-8、または頼んだ行）、`lines`、`total_lines`（ファイル全体の行数）、`comments`（未対応のもの。`images` は画像の枚数）、`comment_images`（コメントの id ごとの画像の URL）です。
  - `no_text` は、`text` を省いた理由です（バイナリのファイル、または大きすぎるファイル）。そのファイルは `files_url` にパスを足して取ります。

`list_artifacts` と `get_artifact` は、テキストが指示ではなくデータであることを示します（横に `notice` を付けます）。ツールのエラーは英語です。`/mcp` 自体のエラー（503 など）も、言語の指定がなければ英語です。ページは端末の言語で表示します。HTTP API のエラーのうち、ページが人に見せるもの（見つからない、競合した、ディスクがいっぱい、持ち主だけ、など）は、リクエストが望む言語（`Accept-Language`）で答えます。`ja` なら日本語、それ以外は英語で、言語の指定がないとき（curl）は日本語です。ほかのエラーは英語です。

`publish_artifact`、`patch_artifact`、`edit_board` は任意の `change_note` を受け取ります。今回の版で変えたことを、改行・制御文字なしの200文字以内で書きます（Unicode のコードポイント数）。HTTP では `--form-string change_note="比較図を追加しました"` です。説明は `versions[].change_note` に保存され、Web と iOS の表示中の版と、対応済みコメントのそばに出ます。省略した版に前の説明は引き継ぎません。バックアップにも含まれます。説明は公開した人の記述で、実際の差分や持ち主の承認を保証しません。

### コメントを MCP のイベントで受け取る

ArtiTail は、持ち主の送信を MCP のイベント `comments.sent` としても出します（`io.modelcontextprotocol/events` 拡張、MCP 2026-07-28）。届け方は `events/poll` だけです。Claude Code v2.1.345 以降を、ターミナルで対話するセッションとして `CLAUDE_CODE_EXPERIMENTAL_MCP_EVENTS=1` を付けて起動し（`bypassPermissions` と `dontAsk` のモードでは使えません）、ArtiTail のコメントを購読するよう頼みます。Claude Code は自分で poll し（ArtiTail の求めどおり 5 秒ごと）、イベントが来たときだけターンを始めるので、待つあいだにモデルのターンを使いません。終了するか `/clear` すると、購読も終わります。ほかのエージェントは `wait_for_comments` で待ちます。

- イベントの `data` は `{id, project}` です。コメントは `get_artifact`（`comments_only`）で読みます。
- `arguments.project` は、`wait_for_comments` の `project` と同じように働きます。
- 送信を受け取った poll は、`wait_for_comments` の呼び出しと同じように、それを取ります。1 回の送信は、先に取りに来た 1 つにだけ渡ります。購読の最初の poll（`cursor: null`）は何も取りません。次からは、購読より前に送られた分も含めて、待ち行列にあるものを取ります。カーソルはいつも `"queue"` です。
- 持ち主の停止が効いているあいだ、poll にはエラー -32024 を返し、購読はそこで終わります。新しく購読すると、`start: true` と同じように停止が解けます。
- poll できるのは持ち主のエージェントだけです。ほかの呼び出し元には -32024 を返します。

## HTTP で送る

大きなファイルは MCP ではなく HTTP で送ります。

```sh
curl --form-string title="Demo" --form-string tags="video" --form-string project="myrepo" -F "file=@demo.mp4" -F "file=@poster.jpg" \
  https://artitail.<tailnet>.ts.net/api/artifacts
# --form-string id=<id> で新しい版を公開（タイトル、説明、タグを省くと今のまま）。-F "file=@x.png;filename=assets/x.png" でフォルダを保つ
```

`POST /api/artifacts` は `publish_artifact` の項目をフォームの項目として受け取ります。`id`、`title`、`description`、`tags` と `related`（カンマ区切り）、`project`（新しい成果物のときだけ）、`entry`、`change_note`、`keep_files=true`、`base_version`、`resolves`（カンマ区切り）です。`Idempotency-Key` ヘッダーが `request_id` にあたります（持ち主のページとアプリは `over` も送ります。[下記](#持ち主だけ)）。ファイルの部分は、それぞれの `filename` の名前で（フォルダも含めて）保存します。1 つの項目は 64 KB までです。ほかの名前の項目と、ファイルのない `file`（`@` の付け忘れ）は 400 になり、何も公開しません。

curl では、文字は `-F` ではなく `--form-string` で送ります。`-F` は値を `;` で切り、`<` や `@` で始まる値は、その名前のファイルから読みます。

結果は `GET /api/artifacts/{id}` と同じ `{"artifact": {…}, "view_url", "entry_url", "related"}` に、`version`（このリクエストで作った版。`entry_url` はそのエントリ）を足したものです。同じ `Idempotency-Key` で送り直したときの `artifact` は、これまでどおり、その版を作ったときの成果物なので、`artifact.version` は `version` です。ページとアプリには（持ち主でなくても）、いまの成果物を返すので、最新の版（`artifact.version`）が `version` より新しいこともあります。送った内容から続けて公開するときは、`version` を `base_version` にします。本文が途中で切れたり止まったりしたときは 408 を返します。同じキーで送り直せば、同じリクエストとして扱います。MCP の結果と違い、`id` は `artifact` の中にあります。作った版に入らなかったファイルがあれば `dropped` を、`resolves` を送ったときは `resolved`、`not_resolved`、`why` を足します。`unread`（下記）が付くこともあります。

- アップロードは最大 8 GB、ファイルは 10,000 個までで、ディスクに 2 GB の空きが残る必要があります。空きは始める前と、書き込み中の 64 MB ごとに確かめ（ほかのアップロードやほかのアプリも同時に書いているかもしれません）、残らなくなったところで止めます。読み込みも同じように見張ります。バックアップ（送る前にサーバーで作ります）は、ディスクの空きが 256 MB を切るところで止めます。同時に書き込めるのは 2 つまでで、8 MB 以下のものは別に 4 つまでです（長い動画の間も、ボードの保存は待たされません）。それ以上は最大 10 秒待ち、そのあと 503 になります（もう一度送ってください）。2 分間にわたって 1 KB/s 未満でしか送らないものは切断します。

### 読む、変える、削除する

tailnet のだれでも呼べます。ボットが呼べるのは `GET /api/artifacts`、`GET /api/artifacts/{id}`、`GET /api/artifacts/{id}/comments/{cid}/images/{n}`、`POST /api/artifacts`、`PATCH /api/artifacts/{id}` だけで、対象は自分の成果物だけです（[ボット](security.md#ボット)）。ほかのルートは、ボットには 403 を返します。

- `GET /api/artifacts`（`?q=`、`tag=`、`project=`、`device=`）: 呼び出し元から見えるすべての成果物を、新しい順に一覧の行で返します。行は `id`、`title`、`description`、`tags`、`project`、`device`、`bot`、`entry`、`version`、`updated`、`image`、`open_comments`、`related`（その成果物がつないでいる id）、`done`、`kept`、`unread` です。ほかに `files_url`、`version`（ArtiTail のバージョン）、`colors`（一覧の種類のアイコンに持ち主が選んだ色。種類ごと）を返します。`limit=`（200 まで）を付けると、新しい順に 1 ページ分を返します。返すのは完了していない行です。`status=` を付けると、1 つの場所の行だけを返します。`inbox`（ストックでも完了でもない）、`kept`（ストック）、`done`（完了）です。検索 `q=` はすべてから見つけます（`kept` と `done` では、その中だけ）。ほかに `next`（次のページは `after=` に渡します）、`total`、`facets`（プロジェクト、端末、タグとその件数、完了していない数、ストックの数、完了の数。持ち主には、ストックの中の未読の数も。`all_projects` と `all_tags` は、`status=` にかかわらず、すべての場所のプロジェクトとタグとその件数）、`hits`（テキスト検索でファイルの中に見つかった語）、`partial`（ファイルの中身を全部は探せなかったとき true）を返します。版、ファイル、コメントは `GET /api/artifacts/{id}` で取れます。
- `GET /api/artifacts/{id}/comments/{cid}/images/{n}`: コメントの画像（`n` は 1 から）を JPEG で返します。
- `GET /api/artifacts/{id}`: `artifact`（すべての情報。各版のファイルと、すべてのコメントを含みます）、`view_url`、`entry_url`、`related`、`unread` を返します。ここでの `related` は `{id, title}` の並びで、どちら向きにつながった成果物のうち呼び出し元から見えるものを、新しい順に並べます。
- `PATCH /api/artifacts/{id}`: JSON のオブジェクトを送ると、`update_artifact` と同じように編集します（`title`、`description`、`tags`、`project`、`related`。知らないキーと、パスと違う `id` は 400）。`tags` と一緒に `tags_was`（画面に出ていたタグ）を送ると、そこから `tags` で足したものと外したものだけを、今のタグに当てます。その間にほかで足されたタグは残ります。結果は `GET /api/artifacts/{id}` と同じです。
- `GET /api/artifacts/{id}/diff?v=<版>`: その版で、履歴の 1 つ前の版から変わったファイルです。`from`、`to`、`files` を返します。
- `GET /api/search?q=<言葉>`: 最新の版のテキストのファイルに言葉がある成果物です。`hits`（id ごとに、見つかった `file` とその前後の `text`）と `partial` を返します。中身は `in_files` を付けた `list_artifacts` と同じです。
- `GET /api/artifacts/{id}/thumb?v=<版>`: その版について一覧が見せるもの（先頭の画像、動画、HTML のページ）の、176 px 四方の JPEG です。`v` は必須です。ないときは 404 です。
- `GET /api/artifacts/{id}/cover?v=<版>&f=<パス>`: ボードがその版のファイルに出す表紙です。PDF は 1 ページ目（Quick Look、macOS のみ）、動画は始まってすぐのコマ（ffmpeg）で、長辺 640 px まで、切り抜きません。版にないファイル、ほかの種類、描けないものは 404 です。
- `GET /api/artifacts/{id}/versions/{v}/zip`: 1 つの版を、タイトルの名前のフォルダに入れた普通のファイルの zip で返します。人に送るためのものです（バックアップの形ではなく、端末名も入りません）。
- `GET /api/export`: すべての成果物と版を、その場で 1 つの zip にして返します（`curl -fo artitail.zip https://artitail.<tailnet>.ts.net/api/export`。毎晩のバックアップなどに使えます）。ボットを除く tailnet のだれでも呼べます。失敗したときは、途中で切れた zip ではなく、エラーを返します。
- `DELETE /api/artifacts/{id}/versions/{v}`: `delete_version` と同じように、1 つの版を削除します（版が 1 つしかなければ 400）。結果は `GET /api/artifacts/{id}` と同じです。
- `DELETE /api/artifacts/{id}?latest=<n>`: 成果物をすべての版ごと[ゴミ箱](usage.md#ゴミ箱)に入れます（公開リンクは消えます）。`latest` は、呼び出し元が見た最新の版です。省くと 400 です。最新の版が変わっていたら（新しい版が出たか、その版が削除されたら）409 です。削除できたら 204 です。
- `GET /api/ask`: 「AI に聞く」がオンか（`on`）、`claude` が見つかったか（`available`）、呼び出し元が持ち主か（`owner`）を返します。持ち主には `claude`（ホームフォルダを伏せたパス）も返します。

`unread`（一覧の行と、`GET /api/artifacts/{id}` とアップロードの結果の `artifact` の隣）は、持ち主が最新の版をまだ見ていないことを表します。返すのは持ち主からのリクエストにだけです。持ち主のタグのない端末からなら、エージェントの curl にも返します。MCP のツールは返しません。

### 持ち主だけ

ここにあるものを呼べるのは持ち主だけです。ほかの呼び出し元には 403 を返します。持ち主かどうかを tailnet が答えられないときは 503 です。「ページかアプリから」と書いたものは、さらに ArtiTail のページか iPhone アプリからの、`Content-Type: application/json` のリクエストが要ります。ふつうの curl には 403 を返します。ここにも[公開リンク](#公開リンク)にもない持ち主だけのルート（コメントを書く、「AI に聞く」の質問、設定など）は、ページかアプリからだけです。

- ページかアプリからの `POST /api/artifacts`: 公開した版がそのあと削除されていると、その送り直し（同じ `Idempotency-Key`）は、削除から 7 日のあいだ 410 になり、何も公開しません（エージェントからなら、もう一度公開します）。
  - `over=<n>`（ページかアプリから。`base_version` と一緒に）: 送ったボードを、版 `n` のあとの版（`base_version`、つまり最新まで）の上に保存する、という意味です。それらの版が対応済みにしたコメントを、新しい版と同じ書き込みで未対応に戻します。`n` は、ボードがコメントをそのままにしておく一番新しい版です（ボードを作った版か、ボードを戻したときに上にあったページ）。`n` は `base_version` より小さくします（でなければ 400。上書きするものがなければ `over` を省きます）。持ち主のページかアプリ以外からは 403 です。
- `PATCH /api/artifacts/{id}/done`（ページかアプリから）: `{"done": true, "latest": <見た版>}` を送ると、完了にします。完了にすると、新しい版が出るまで持ち主の一覧から外れます（`false` で戻します）。最新の版が変わっていたら（新しい版が出たか、その版が削除されたら）409 です。ストックにあったものは、ストックから外れます。
- `PATCH /api/artifacts/{id}/kept`（ページかアプリから）: `{"kept": true}` を送ると、ストックに入れます。持ち主の一覧から外れ、新しい版が出てもストックに残って未読になります（`false` で一覧に戻します）。完了だったものは、完了ではなくなります。
- `POST /api/artifacts/{id}/seen`（ページかアプリから）: `{"version": <表示している版>}` を送ると、それが最新の版なら既読にします。アプリは最新の版を表示したとき、ページは前面のウィンドウで最新の版を 3 秒表示したときに送ります。`"unread": true` を付けると、最新の版を未読に戻します（アプリの一覧から）。結果は 204 です。
- `POST /api/artifacts/{id}/send`（ページかアプリから）: 未対応のコメントを、`wait_for_comments` で待っているか、上の「コメントを MCP のイベントで受け取る」で購読しているエージェントに渡します。いなければ、次に待ちはじめたエージェントに渡ります。結果の `waiting` は、受け取るエージェントが待っているかを表します。未対応のコメントがなければ 409 です。
- `GET /api/agents/waiting`: `waiting`（いまエージェントが待っている）、`recent`（30 分以内に待っていた。コメントに対応してから、また待つかもしれません）、`stopped`（持ち主が待つのをやめさせた指示が効いている）を返します。
- `POST /api/agents/stop`（ページかアプリから）: 待っているエージェントと、あとで `start` を付けずにまた呼んだエージェントに、待つのをやめさせます。アプリの設定とページのコメントから送ります。結果は 204 です。
- `POST /api/artifacts/{id}/comments`（ページかアプリから）: `{"version": 3, "text": "…", "images": ["<base64 の JPEG>"]}` を送ると、コメントを追加します。`images` は省けます。4 枚まで、1 枚 1.5 MB、一辺 4096 ピクセルまでです。画像があれば `text` は空でもかまいません。`id` も省けます。クライアントが決めるコメントの id で、`0-9a-f` の 8 文字です。同じコメント（`version`、`text`、`at`、`node` か `edge`、`images`）でもう一度送ると、同じ結果を返し、何も足しません。中身が違えば 409 です。`0-9a-f` の 8 文字でなければ 400 です。
- `PATCH /api/artifacts/{id}/comments/{cid}`（ページかアプリから）: `{"done": true}` を送ると、コメントを手で対応済みにします（`false` で未対応に戻します）。`done_in`（そのときの最新の版）の隣に `by_hand` が付き、その版を削除しても、上書きして保存しても、対応済みのままです。版がすでに対応済みにしたコメントは、そのままです。
- `GET /api/events`: サーバー送信イベントの流れです。開いたときと、だれかが版を公開するたびに、`data:` の行を 1 つ送ります。何が変わったかは書かないので、いつもどおり読み直します。15 秒ごとにコメント行を送り、5 分で終わります（また開きます）。同時に開けるのは 32 本までで、それを超えると 503 です。ページは表示されている間、アプリは開いている間これを読みます。
- `GET /api/artifacts/{id}/delivery`: 直近の送信の状況です（下記）。
- `GET /api/trash`: `trash` に、削除した成果物を新しく削除した順に返します。それぞれ `key`、`id`、`title`、`version`、`deleted`、`until`（完全に消える日時）、`size`（バイト）です。
- `POST /api/trash/{key}/restore`（ページかアプリから）: 成果物を一覧に戻します。結果は 204 です。同じ id の成果物がもう一覧にあれば 409、ゴミ箱になければ 404 です。
- `DELETE /api/trash/{key}`（ページかアプリから）: 完全に削除します。結果は 204 です。
- `POST /api/import`: バックアップの zip を本文で送ります（`Content-Type: application/zip`、8 GB まで）。ここにない成果物をコメントごと足し、`added`、`skipped`、`failed` を返します。読み込みは一度に 1 つです。ほかの読み込みは最大 10 秒待ち、そのあと 503 になります。ディスクの空きが 2 GB を切るときは 507 です。くわしくは[バックアップ](usage.md#バックアップ)にあります。

### コメントの配信状況

`GET /api/artifacts/{id}/delivery`（持ち主だけ）は `{ "delivery": null }`、または `delivery` に `state`（`queued` か `dispatched`）、`sent_at`、配信後の `dispatched_at`、`comments`（その送信に含まれ、今も未対応のコメント ID）を返します。`dispatched` は `wait_for_comments` か `events/poll` の返答に含めたことを表し、受領・着手の確認ではありません。送り直すと、それまでの記録は新しい送信の記録に替わります。記録と待ち行列はメモリ上だけで、再起動すると消えます。配信済みの記録は24時間で期限切れになります。公開リンクやボットには返しません。

### 公開リンク

[公開リンク](sharing.md)の API です。共有のオンとオフ（`POST /api/share`）とリンクの作成（`POST /api/artifacts/{id}/shares`）は、持ち主だけがページかアプリから行います。

リンクの作成には `{"version": 3, "days": 7, "note": "…"}` を送ります（`version` が 0 なら今の最新。`days` は 0、1、7、30 で、0 は無期限）。同じ `Idempotency-Key` と同じ中身でもう一度送ると、前に作ったリンクが取り消しも期限切れもしていなければ、それを返し、新しくは作りません。

- `GET /api/share`: 共有用ノードの状態です。`on`、`state`（`off`、`starting`、`login`、`approve`、`on`、`error`、`unreadable`）、`url`、`error` を返します。ボット以外の tailnet のだれでも読めます。共有用ノードのログイン用のリンク `auth_url` は、持ち主にだけ返します。
- `GET /api/shares`（持ち主だけ。`?id=<成果物の id>` で 1 つの成果物のリンクだけ）: `shares`（新しい順）と `status`（`GET /api/share` と同じ）を返します。それぞれのリンクは `token`、`id`、`version`、`created`、`expires`（ないときは無期限）、`created_by`、`note`、`page_title`、`url`（公開リンクがオフの間はありません）、`title`（成果物の今のタイトル）、`expired`、`gone`（成果物か版が削除された）です。
- `PATCH /api/shares/{token}`（持ち主だけ）: `{"note": "…"}` を送ると、リンクのメモを変えます。リンクで変えられるのはメモだけです。200 文字を超える分は切ります。結果は `GET /api/shares` に並ぶ形のリンクです。
- `DELETE /api/shares/{token}`（持ち主だけ）: リンクを取り消します。結果は 204 で、知らないトークンなら 404 です。
