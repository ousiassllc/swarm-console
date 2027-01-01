<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/assets/lockup-dark.svg">
  <source media="(prefers-color-scheme: light)" srcset="docs/assets/lockup-light.svg">
  <img alt="Nefos Hub" src="docs/assets/lockup-light.svg" width="480">
</picture>

# Nefos Hub

Nefos Hub（ネフォス ハブ）は、tmux の中で動く AI コーディングエージェント（omp・Claude Code・Codex）を、MCP 経由で見る・操作する常駐サーバーです。リポジトリ名・バイナリ名・コマンド名・設定フォルダ名は、これまでどおり `swarm-console` のままです（表示名だけが変わりました）。

- ペインの状態・質問カード・最終報告（先頭の「## 要点」の `summary` つき）を、画面をまるごと読まずに短い JSON で取れます
- 質問カードへの回答・貼り付け・ペインの起動と終了などを、1 回の呼び出しで行えます
- ペインごとの引き継ぎメモと、閉じたペインの履歴を残せます
- 窓口は 2 つです。`/report`（見るだけ）と `/ops`（見る＋操作）。ポートは 48120 で、tailnet（Tailscale のネットワーク）の中だけで待ち受けます。インターネットには出しません

目的・スコープは [プロジェクト概要](docs/overview.md)、全体の作りは [アーキテクチャ設計](docs/architecture/overview.md) を参照してください。

## 対応環境

- Linux（linux/amd64）だけが対象です。**Windows と macOS は対象外**です
- tmux 3.x（`load-buffer -` と `paste-buffer -p` が使えること）
- systemd のユーザーサービス（常駐のために使います）
- tailnet に入っていること（`listen_addr` に tailnet の IP を書きます）

## インストール

リポジトリを取得して、`make install` を 1 回打ちます（`sudo` は要りません。`curl`・`sha256sum`・`systemctl`・`loginctl` が使えること）。

```sh
git clone https://github.com/ousiassllc/swarm-console.git
cd swarm-console
make install
```

`make install` は次を順に行います。手元ビルドは使わず、入れるのは常に [GitHub Releases](https://github.com/ousiassllc/swarm-console/releases) の最新リリースです。

1. 最新リリースの `swarm-console_vX.Y.Z_linux_amd64` と `SHA256SUMS` を取得し、ハッシュを照合します。**一致しなければ、何も置かずに失敗します。**
2. `~/bin/swarm-console/swarm-console` に通常ファイルとして置きます（シンボリックリンクにしません。自己更新の条件です。配置先がシンボリックリンクのときは、置き換えずに失敗します）。
3. `deploy/swarm-console.service` を `~/.config/systemd/user/` にコピーし、`systemctl --user daemon-reload` と `enable` をします。
4. `~/.config/swarm-console/config.toml` があれば `enable --now` で起動し、`active` になるまで確かめます。**無いときは、設定を作らず、起動せずに止まって次の手順を表示します**（終了コードは 0）。「設定」の節で `config.toml` とトークンを用意して、もう一度 `make install` を打ちます。
5. `loginctl enable-linger` で、ログインしていなくても動くようにします（ユーザーサービスはこれが無いと、ログアウトで止まります。すでに有効なら何もしません）。

何回打っても同じ結果になります。

- すでに最新のバイナリが入っていれば、バイナリにも unit にも触れません（`unchanged`）。
- 入っている版が最新リリース以上なら、置き換えません（`kept`。ダウングレードしません）。古いときだけ上書きします（`updated`）。
- 動いているサービスは再起動しません。新しい版にするには `systemctl --user restart swarm-console` です（`serve` の自己更新でも入れ替わります）。

実際のホームを使わずに動作を確かめるテストは `make install-test` です（偽の `curl`・`systemctl`・`loginctl` と一時ディレクトリの `HOME` を使います）。

状態は `systemctl --user status swarm-console` と `journalctl --user -u swarm-console`（ログは JSON Lines）で見ます。デプロイ構成の全体は [アーキテクチャ：デプロイ構成](docs/architecture/deployment.md#7-デプロイ構成) を参照してください。

## 設定

設定は `~/.config/swarm-console/` に置きます（`config.toml`・`profiles.toml`・`tokens.toml`）。`config.toml` は次のどちらで作ってもよく、`serve` が読む内容は同じです。

### 対話型（`setup`）

端末（TTY）が要ります。ファイルが無ければ新規作成し、あれば現在値を初期値に開いて編集できます。手で書いた値・コメントは、画面で変えたキー以外は 1 バイトも変わりません。最後に任意でトークンも発行できます。

```sh
~/bin/swarm-console/swarm-console setup                      # 既定は ~/.config/swarm-console/config.toml
~/bin/swarm-console/swarm-console setup --config ./my.toml   # 別の場所
```

端末でない環境（SSH の `-t` なし・CI・パイプ）では何もせず終了コード 1 で終わります。その場合は手書きにします。聞かれる項目は [機能要件 §11](docs/requirements/functional-note.md#11-対話型の設定fr-set) を参照してください。

### 手書き

`listen_addr` だけが必須です。tailnet の IP（`tailscale ip -4` の値）とポート 48120 を書きます。tailnet の IP で 48120 以外のポートを書くと起動を拒否されます。`0.0.0.0`・`::`・ホスト名も拒否されます（テスト用にループバックは、どのポートでも許可）。

```toml
listen_addr = "100.x.y.z:48120"   # tailscale ip -4 の値
sessions = ["0"]                  # 対象の tmux セッション（分けて運用するなら ["0", "1"]）
```

`dispatch_task` の `plugin_dir` を置いてよいフォルダは `plugin_dir_roots`（既定 `["~/.nefos-base/skills/"]`。書くと入れ替わります）で決めます。キーの一覧と既定値は [アーキテクチャ：設定ファイルの全体像](docs/architecture/deployment.md#8-設定ファイルの全体像)、型と検証は [ER：config.toml](docs/architecture/er-config.md#5-configtoml) にあります。`denied_paths` は書くと既定（`~/dotfiles`）と入れ替わる点に注意してください。

保存したら `systemctl --user restart swarm-console` で反映します（`setup` は再起動しません）。

### トークン

クライアントごとに別のトークンを発行します。窓口の範囲を `--scope` で指定します（`ops` か `report`）。平文は標準出力に 1 度しか表示されません。

```sh
~/bin/swarm-console/swarm-console token add my-pc --scope ops
~/bin/swarm-console/swarm-console token add agent-a --scope ops --sessions 0   # セッション 0 だけに触れるトークン
~/bin/swarm-console/swarm-console token revoke my-pc        # 再起動なしで次のリクエストから効く
```

`--sessions`（カンマ区切り。例 `0,1`）で、そのトークンが触れる tmux セッションを決めます。省略すると `config.toml` の `sessions` 全部です。名前は `config.toml` の `sessions` にあるものだけ（なければ発行しません）。触れるセッションを変えるときは、`token revoke` してから `--sessions` 付きで発行し直します。tmux セッションを分けた運用では、ツールの引数 `session` で対象を選びます（触れるセッションが 1 つなら省略できます。2 つ以上なら必須で、省略すると `session_required`）。許可外のセッションのペインは読めも操作もできません（`session_forbidden`）。`sessions_list` で、触れるセッションとレイアウトを取れます（[API 仕様 §4.1](docs/api/endpoints.md#41-session-引数と許可セッション)）。

`token list` で、発行済みのトークンを 1 件 1 行で見られます（名前・scope・許可セッション〔`all` は `config.toml` の `sessions` 全部〕・発行日時・`active` か `revoked <日時>`）。ハッシュも平文も出しません。

```sh
~/bin/swarm-console/swarm-console token list
```

### swarm-viewer の接続文字列（pair）

swarm-viewer につなぐための接続文字列を、1 行で出します。トークンを 1 つ発行して、`listen_addr` の tailnet の IP（ポート 48120）と組み合わせます。既定は `report` スコープ（`/report`。見るだけ）で、`--scope ops` なら `ops` スコープ（`/ops`。ペインへの送信・中断・起動・終了もできる）です。

```sh
~/bin/swarm-console/swarm-console pair [--scope report|ops] [--sessions 0,1] [--name devbox] [--qr]
# swarm-viewer://pair?v=1&url=http%3A%2F%2F100.64.0.5%3A48120%2Freport&token=<TOKEN>&name=devbox&sessions=0%2C1
```

- `--scope` は `report`（既定）か `ops` です。`ops` は `url` の path が `/ops` になり、トークンの名前は `viewer-ops-<ホスト名>-<yyyymmdd>` です。**`ops` のトークンはペインを操作できるので、標準エラーに警告を出します。スマホをなくしたらすぐ `token revoke <名前>` で失効させ、`--sessions` で許可セッションを絞ってください。** `report`・`ops` 以外の値はエラーです（トークンは発行しません）。
- `--sessions` は `token add` と同じです（省略すると `config.toml` の `sessions` 全部）。接続文字列の `sessions` は表示のヒントで、権限は発行したトークンが決めます。
- `--qr` を付けると、同じ接続文字列の QR を標準エラーに出します（標準出力は 1 行のまま）。swarm-viewer（Android）の「QR を読み取る」で読む想定です（実機での読み取りは未確認）。QR にもトークンが入っているので、画面の撮影・共有をしないでください。`--name`・`--sessions` が長すぎて QR に入りきらないときは、トークンを発行せずにエラーで終わります。
- `--name` は接続文字列の `name`（1〜100 文字）に入ります。省略すると付けません。
- トークンの名前は自動で `viewer-<ホスト名>-<yyyymmdd>`（`ops` は `viewer-ops-<ホスト名>-<yyyymmdd>`）になります。同じ名前があれば（失効済みも含む）、末尾に `-2`・`-3`… を付けます。名前は `token list` で分かります。
- `listen_addr` が tailnet の IP:48120 でないとき（ループバック・ホスト名など）は、トークンを発行せずにエラーで終わります。
- 標準出力は接続文字列の 1 行だけで、案内は標準エラーに出ます。`--scope` を省略したときの出力は従来と同じです。

**注意**: 標準出力にトークンの平文が入ります。コマンド履歴・端末ログ・チャットに貼らないでください。平文は今回しか表示されず、使い回さないでください。なくしたときは `token revoke <名前>` で失効させ、`pair` をやり直します。

## レポートの使用状況・omp の版

`report` は、Claude・Cursor・Codex の使用状況、メモリ・CPU・スワップ・ディスクの使用率、omp の新しい版の有無、ログイン期限を返します。`host_status` は、ログイン期限を除く値（使用状況・メモリ・CPU・スワップ・ディスク・omp の版）と、swarm-console 自身の更新の状況（`update`）を返します。ログイン期限は `agent_auth_status`（と `report`）で取ります（[機能要件 FR-REP-10〜18](docs/requirements/functional-report.md)）。値はスナップショットを作るときにまとめて入れるので、同じスナップショットなら出力は同じです。

- `usage_check`（既定 `true`）・`usage_interval`（既定 `5m`、`1m` 以上）：`serve` が `omp usage --json` を実行して使用状況を取ります。`false` なら実行せず、レポートは「無効」と出します
- omp の更新確認（`omp update --check`）は、下の `update_check`・`update_check_interval` に従います
- `serve` が実行する外部コマンドは、この引数固定の 2 つだけです（`[agents.omp] command` の先頭の語の実行ファイル。標準入力は `/dev/null`、シェルなし、打ち切り付き。`omp update` は実行しません）
- メール・`accountId` は出力に出ません。アカウントは名前（メールの `@` 以降の最初のラベル）だけで示します。取れない値は消さずに「取得できず」と出します

## idle になったとき・質問で止まったときの webhook

ペインが `working` から `idle` になり、そのペインの最終報告ファイル（`report_dir` の `<位置>.md`）が書かれた（更新された）回ごとに、`serve` が設定した URL へ JSON を 1 件 POST します（送り終えた件は二度と送りません。止まったときだけ、下のとおり同じ件を送り直します）（Issue #93。受け手は Grok Bot のルーティンの webhook トリガーなどを想定しています）。**既定はオフ**です。`[webhook] url`（または下の `[webhook.sessions."<名>"] url`）を書かなければ何も送らず、今までどおり動きます。

```toml
[webhook]
url = "https://hooks.example.com/<受け手が決めた経路>"   # 書いたときだけ有効。https のみ（http は ループバックのアドレス（127.0.0.0/8・::1）と localhost だけ）
secret = "<署名の鍵>"                                    # 省略可。本文の HMAC-SHA256 を X-Swarm-Console-Signature: sha256=<hex> に付ける
token = "<受け手のトークン>"                              # 省略可。Authorization: Bearer <token> を付ける
max_attempts = 5          # 最初の 1 回を含む送信の上限回数（1〜10）
retry_interval = "30s"    # 最初の再送までの間隔（1s〜1h）。以後は倍々で、1h を超えない
timeout = "10s"           # 1 回の送信の上限（1s〜1m）
```

- **セッションごとに送り先を分けられます**（Issue #95）。`[webhook.sessions."<セッション名>"]` に、`[webhook]` と同じキー（`url`・`secret`・`token`・`max_attempts`・`retry_interval`・`timeout`）を書きます。セッションに表があればその送り先、無ければ `[webhook]`、どちらも無ければ送りません。表の `url` を空にすると、そのセッションだけ送りません。`max_attempts`・`retry_interval`・`timeout` は書かなければ `[webhook]` の値を受け継ぎますが、**`url`・`secret`・`token` は受け継ぎません**（別の受け手へ鍵・トークンを送らないため）。表の名前は `sessions` にあるものだけで、無い名前は起動時にエラーになります。`[webhook]` だけの書き方は、そのまま今までどおり全セッションの件を 1 つの URL に送ります。

  ```toml
  sessions = ["0", "1"]

  [webhook.sessions."0"]            # セッション 0 → かな
  url = "https://hooks.example.com/<セッション 0 の経路>"
  secret = "<セッション 0 の署名の鍵>"
  token = "<セッション 0 の受け手のトークン>"

  [webhook.sessions."1"]            # セッション 1 → 別の受け手（再送の設定はセッションごとに変えられる）
  url = "https://hooks.example.com/<セッション 1 の経路>"
  secret = "<セッション 1 の署名の鍵>"
  token = "<セッション 1 の受け手のトークン>"
  max_attempts = 3
  ```

  `[webhook]`（どのセッションにも表が無いときの既定の送り先）と併せて書くこともできます。
- **質問で止まったときにも送ります**（Issue #111）。ペインが選択肢の質問（`asking`）になった回ごとに 1 件、`pane.asking` を同じ送り先へ送ります。`event`（`pane.asking`）・`event_id`・`session`・`pane`・`pane_id`・`title`（ペインのタイトル）・`question`（質問の要約。`panes_status` の `activity` と同じ 1 行、120 字まで）・`state_changed_at`（RFC3339・UTC）。例：`{"event":"pane.asking","event_id":"evt_…","session":"0","pane":"B1","pane_id":"%1","title":"FUNID: Implement five P2 features","question":"受け入れ条件「SDK を配布できる」の扱い","state_changed_at":"2026-11-19T12:30:05Z"}`。`asking` を見始めてから `asking` でない状態（`working`・`idle` など）を見るまでが 1 つの回で、同じ質問のまま何度も送りません（次に `asking` になれば、また 1 件）。署名・再送・台帳・秘密の値は下の `pane.idle_report` と同じです。選択肢・レポートの中身は送りません
- **順番待ちの流れ始め・失敗も送ります**（Issue #177）。`dispatch_task` の依頼が流れ始めたとき（`queue.started`）と `failed` になったとき（`queue.failed`）に、依頼ごと・イベントごとに 1 件、同じ送り先（依頼のセッションの送り先）へ、同じ台帳・署名・再送で送ります。`event`・`event_id`・`session`・`pane`・`pane_id`・`queue_id`・`repo`・`skill`・`issues`（`merge-closeout` は `[]`）・`pr`（`merge-closeout`・`pr-flow`・`resolve-conflicts` は PR 番号。それ以外は `0`）・`title`・`reason`（`queue.failed` の固定の理由コード。`not_accepted`・`close_failed`・`interrupted`・送信のエラーコード。`queue.started` は `""`）・`at`（RFC3339・UTC）だけで、`comment`・`task`・最終報告・`head`・`cwd` は載せません。webhook を設定していなくても、順番待ちは動きます（ログには出ます）。
- **依頼した子（ボット）に直接返せます**（Issue #195）。送り先を SQLite のマスターに登録し（`swarm-console notify add <名前> --url <URL>`・`notify list`・`notify remove <ID>`・`notify secret <ID>`、または MCP の `notify_add`・`notify_list`・`notify_remove`・`notify_set_secret`）、`dispatch_task` の `notify_id` にその ID を渡すと、その依頼の通知（`queue.started`・`queue.failed`・`pane.idle_report`）は登録した送り先**だけ**に届きます。`notify_id` なしの依頼・手で流した作業・`pane.asking` は、これまでどおり `[webhook]` に届きます。ペインを使い回しても、前の依頼の送り先は残りません。送り先ごとに署名の鍵（secret。Issue #197）を持てます。鍵があれば、`[webhook] secret` と同じ形（`X-Swarm-Console-Signature: sha256=<本文の HMAC-SHA256>`）で署名し、無ければ署名を付けません。鍵は `notify add --secret-file <ファイル>`・`notify secret <ID> --secret-file <ファイル>`（`--clear` で消す。値は引数に書かず 1 行のファイルで渡します）、または `/ops` の MCP の `notify_add`（`secret`）・`notify_set_secret` で登録・更新します。鍵は書き込み専用で、一覧・応答には設定済みかどうか（`has_secret`・「署名あり」）だけが出ます。トークン（Issue #262）も持てます。あれば `[webhook] token` と同じ形（`Authorization: Bearer <token>`）のヘッダーを付けます。登録・更新・消去は MCP の `notify_add`・`notify_set_secret` の `token` だけで、値は書き込み専用です（応答は `has_token` の真偽だけ）。詳しくは [API 仕様 §5.10・§5.11](docs/api/endpoints-notify.md)。
- **終わったペインは自動で閉じます**（Issue #180）。`dispatch_task` が受理したペインは、最終報告の「## 要点」の状態行が `- 状態: 完了` で、入力待ちを 15 秒あけて 2 回見て、画面にバックグラウンドのジョブの行が無いときに、最終報告とメモを `archive/` に控えてから `pane_close` と同じ経路で閉じます。`判断待ち`・`失敗`・状態行が無いときは開けたままです。手で流した `dispatch` が受理したペインは閉じません（同じペインへ手で `dispatch` が受理されたら、前の `dispatch_task` の対象も外れます）。同じペインで続きを流すときは `dispatch_task` に `autoclose: false` を付けます。利用者が自分で使うペインは `config.toml` の `[autoclose]`（`exclude_sessions = ["1"]`・`exclude_panes = ["0:B3"]` など）で外します。そのペインの `pane.idle_report` は、閉じるかどうかを決めたあとに 1 件だけ送り、`closed`（true/false）・`close_reason`・`status`・`queue_id`・控えのパス（`report_archive`・`note_archive`）・`note_archived`（閉じたときの `pane_close` がメモを履歴へ移せたか。閉じなかった・メモが無い・移せなかったときは `false`）が付きます。自動クローズで閉じたとき、最終報告の `archive/` のファイルは 1 つだけで、`report_archive` のパスがそのファイルです（権限 0600）（自動クローズの対象でないペインは `closed: false`・`close_reason: "not_target"`。決める前に次の依頼・手の `dispatch`・ペインが閉じられたなどで対象から外れたら、`superseded`（`status`・`summary.status` も `superseded`。置いたときの要点は `held_summary`）で 1 件送ります。ペインがまた動き出しただけ（omp の再開）では送らず、次の入力待ちの 1 件にします。5 分（`config.toml` の `[ops]` `autoclose_hold_limit` で変えられます）たっても決まらなければ `wait_timeout` で送りますが、対象からは外さず、閉じてよくなれば閉じて、その通知を続けて送ります）。閉じたペインは空きになり、順番待ちが流れます。`dispatch` を呼べるクライアントは `config.toml` の `[ops] manual_dispatch_clients`（`name` の配列。書かないと全員に許し、起動時に警告を出す。ないクライアントは `manual_dispatch_forbidden`）で限れます。受理したペインのメモには、経路の印 `accepted_via`（`task`・`manual`）がサーバーから付きます。詳しくは [API 仕様 §5.8・§5.9](docs/api/endpoints-autoclose.md)
- 送る JSON（`pane.idle_report`）：`event`（`pane.idle_report`）・`event_id`（同じ回で同じ値。受け手が重複を捨てるのに使います）・`session`・`pane`（`T1` など）・`pane_id`（`%12`）・`note`（`from`・`repo`・`items`・`next`・`accepted_via`）・`report_path`・`state_changed_at`（RFC3339・UTC）。`summary`（最終報告の先頭の `## 要点` ブロックだけを読んだ要点。`ok`・`status`（状態行）・`what_done`・`result`・`ask`・`next`・`truncated`。読めなければ `{"ok":false,"error":"missing_block"}` などの固定の語だけ。通知は送ります）も付きます。**レポートの全文は送りません。許可した要点オブジェクト（各値 1,000 字まで）だけ送ります**。画面も送りません。要点は件を作るときに 1 回だけ読み、台帳に固定します（再送・再起動後も同じバイト列。GitHub には問い合わせません）。`X-Swarm-Console-Event-Id` ヘッダーにも `event_id` が入ります
- 同じペイン・同じ回（1 回の `idle`）につき 1 件です。最終報告が書かれたとき、本文を決めて台帳（`~/.local/share/swarm-console/webhook-state.json`、600）に書いてから、送り始めます。成功（2xx）するか諦めたら件を消し、二度と送りません（`working` に戻って次の `idle` になれば、新しい回で別の `event_id`）。`idle` になったあとにレポートが書かれる順でも、書かれたときに送ります。前の回の残りのレポートだけでは送りません（レポートがシンボリックリンクなど通常のファイルでないときは「無し」として扱います）。ペインが消えた（続けて 2 回見えない。tmux に接続できない・一覧が空のスナップショットは数えません）・`shell` に戻った・tmux が再起動した回は捨てますが、すでに送ると決めた件は残って届きます
- **配信は at-least-once です**。送信の途中や再送の待ちの間に `serve` が止まった・落ちたときは、再起動後に**同じ件（同じ `event_id`・1 バイトも同じ本文・同じ署名）をもう一度送ります**（成功の応答の直後に落ちた場合も同じです）。受け手は **`event_id` で重複を捨ててください**。署名は本文だけにかかり（時刻は含みません）、リプレイの対策も `event_id` の重複排除で行います。送った回数は再起動をまたいで数えるので、`max_attempts` を超えては送りません（終了で中断した通信は数えません）。**台帳を書けないとき**（読み取り専用・ディスクいっぱい）は、警告のログを出して送りますが、その間の再起動では同じ回に別の `event_id` が付くことがあります（重複排除の保証は、台帳が書けている間だけです）
- 失敗（通信の失敗（応答なしで切れた場合を含む）・タイムアウト・408・425・429・5xx）は `max_attempts` 回まで、`retry_interval` から倍々の間隔で再送します。それでも送れなければ `error` のログ（`webhook を送れませんでした`。`event_id`・回数・理由・応答コード）を残し、件を捨てます（その回は送り直しません。手動の再送はありません）。404 など設定の誤りに見える応答は再送しません。リダイレクトは追いません
- `url`（トークンが入る受け手があります）・`secret`・`token` の値は（セッションごとの値も）、ログ・`report`・エラー文に出ません。`config.toml` の権限は 600 を勧めます。ただし TOML の構文エラーは、行・桁と go-toml が示す 1 文字までを出すことがあります（値の全体は出しません）。**tailnet の外へ送ることになる**ので、送り先は自分で決めたものだけを書いてください。`https` の URL はどのホストでも受け付けるので、ループバック・リンクローカル・プライベートのアドレスを指す URL を書かないのは利用者の責任です
- 設定は `serve` の再起動で反映します。`setup` は `[webhook]` に触れません

## dispatch の profile（条件のひな形）と最終報告の「## 要点」

`dispatch`（と `send_text` の `task`）は、指示文の「## 条件」を `profiles.toml` の `profile` から組み立てます。`profiles.toml` が無ければ組み込みの初期値（`internal/config/profiles.default.toml`）を使います。

| profile | 付く条件 | 用途 |
|---------|---------|------|
| `sweep` | 共通の条件 16 行 → `sweep` の条件 → `extra_rules` | Issue を実装して PR を出す（PR は 1 本まで。CI が緑になったら止まる） |
| `fix` | 共通の条件 16 行 → `fix` の条件 → `extra_rules` | バグを直して PR を出す（再現確認と回帰テストを含める） |
| `investigate` | 共通の条件 16 行 → `investigate` の条件 → `extra_rules` | 調査だけ（ファイルの変更・コミット・push・PR 作成はしない） |
| `merge` | 共通の条件 14 行（4 行目の「マージしない」と 7 行目の「CI が緑になったら止める」が外れる）→ `merge` の条件 7 行 → `extra_rules` | 指定した 1 本の PR を `/merge-closeout` で通常マージする。マージを頼めるのはこの profile だけ |

- 共通の条件の 4 行目は「マージ・Issue の close・デプロイはしない」、7 行目は「CI が緑になったら止める」です。マージを頼むときは、profile の `omit_common` でこの 2 行だけが外れる `merge`（7 行目はマージ後に main の CI を待って報告する条件とぶつかるため） を使います（`merge` にはそのほかの共通の条件も付き、代わりに「head 不一致・競合・必須の CI が pass でなければ止まる」「`--close` に無い Issue は close しない」が付きます）。自由文の `dispatch` で `merge` 以外の profile に `command` の先頭が `/merge-closeout` を書くと、何も送らず `merge_profile_required`（「マージは profile=merge で頼んでね」）になります。`send_text` の `task` は `profile: merge` を受け付けません。
- `dispatch_task`（`/ops`）は、`repo`・`skill`（`issue-sweep`・`refine-sweep`→`sweep`、`bug-fix-wt`→`fix`（`issues` を省略して `comment` に直す内容を書いてもよい）、`impl`→`fix`（`issues`・`pr`・`base` は取らず、`comment` に実装内容の文が必須）、`resolve-conflicts`→`fix`（`pr` 必須）、`merge-closeout`→`merge`、`pr-batch`→`pr-batch`（複数の PR 向けの条件）、`merge-sweep`→`merge-sweep`（複数の PR を 1 本の統合 PR にまとめる。ベースへのマージは許さない条件）、`pr-flow`→`pr-flow`（PR 1 本。`pr` 必須。`comment` の 1 行目が旗だけでできていて `--merge` があるときだけ `pr-flow-merge`＝通常マージを許す。そのとき 40 桁の `head` も必須で、`--head <sha>` で渡す）、調査系 16 個→`investigate`。それ以外はエラー。受け付ける 25 個の名前は `tools/list` の `inputSchema` の `skill` の `enum` に全部載る）・`issues`（`merge-closeout` は `pr` と 40 桁の `head`、`pr-batch`・`merge-sweep` は `prs`（PR 番号 1〜20 個）。`refine-sweep` は省略できる。`impl`・`resolve-conflicts` は取らない）・`comment` から `command`・`task`・`note` を組み、T1→B4 の順でいちばん若い空きペイン（`shell`・`idle` を区別しない）へ `dispatch` と同じ形で送ります。空きが無ければ順番待ち（`wait` 既定 `true`。`queue.json` に保存）で、`queue_list`・`queue_get` で見て `queue_cancel` で取り消せます（取り消せるのは待ち中（`waiting`）と `failed` だけ。`failed` を消すと、その重複の鍵もすぐ外れます。流れ始めた `starting` と作業中のものは消さず、何も送りません）。ペインが空いたら待ちは自動で流れ（サンプラーの観測と待ちの変化で。起動時にも 1 回）、受理されなかった（`accepted: false`）依頼はそのペインを `pane_close` と同じ経路で閉じて 1 回だけ再送します（それも失敗したら `failed`）。再起動のとき `starting` だった依頼は、送り始めていなければ `waiting` に戻し、作業中なら受理済み、それ以外は再送せず `failed`（`interrupted`）にします。流れ始め（`queue.started`）と `failed`（`queue.failed`）はログに出て、webhook を設定していれば同じ送り先へも届きます（`queue_id`・`pane`・`repo`・`skill`・`issues` か `pr`・`title`・理由コードだけ。`comment` は載りません）。同じ `repo`＋`skill`＋（`pr`・`prs`・`issues` のどれか。`issues` の無い `bug-fix-wt` と `impl` は `comment` の内容＝各行の前後の空白と空行を除いた SHA-256）は `duplicate_request` です。`front: true` で順番待ちの先頭（先頭へ入れた依頼の後ろ）に入れられ、`queue_move_front`（`/ops` だけ）で待ち中の依頼を先頭（`front` の依頼よりも前）へ回せます（走っている依頼・`starting` は追い越しません）。`issue-sweep`・`refine-sweep` は作業フォルダの `.sweep/lock` で多重起動できないので、同じ `repo` のスイープは 1 本ずつ流し、止められた依頼は `queue_list`・`queue_get` の `held_by`（前の依頼の `queue_id`）つきで順番待ちに残して、後ろのほかの依頼を先に流します。`sweep_status`（`/report`・`/ops`）は、スイープの `.sweep/` を読むだけで、残りのバッチ（`queue`）と終わったバッチ（`done`）を返します。`plugin_dir`（`claude` のときだけ）に Claude Code の plugin のフォルダを渡すと、`shell` から起動するとき `--plugin-dir` を付け、`command` の 1 行目を `/<plugin の name>:<skill>` にします（置き場は `plugin_dir_roots`。既定 `~/.nefos-base/skills/`。同じ `plugin_dir` で起動した `idle` のペインだけ使い回します）。`note`（`note_set` と同じ項目。`from`・`started_by`・`items`・`next` など）を渡すと受理したペインのメモに載り、`queue_get`・`queue_list` にも出ます。仕様は [API 仕様 §5.7](docs/api/endpoints-report.md#57-dispatch_task-と順番待ちissue-177) にあります。
- **専用のペイン**（Issue #234）。`pane_reserve`（`/ops`。`pane`・`reserved`）で、自分が手で使うペインを「専用」にできます。専用のペインには `dispatch_task` の依頼を流さず（`shell` でも `idle` でも）、空きが専用のペインだけなら `wait: true` は順番待ち、`wait: false` は `no_free_pane` になります。動いている依頼は止めず、専用を外すと待っていた依頼が流れます。専用のペインは自動クローズもしません。`panes_status` の `reserved: true` で分かり、再起動なしで効いて、再起動しても残ります（`queue.json`）。`dispatch`・`send_text`・`pane_tail` など位置を指定する操作は、専用のペインにもこれまでどおりできます。`autoclose.exclude_panes`（自動クローズだけを外す設定）の意味は変わりません。
- 各 profile が付ける条件の全文は [機能要件 §7.1](docs/requirements/functional-report.md#71-条件の初期値)、設定の形と検証は [ER §6](docs/architecture/er-config.md#6-profilestoml) にあります。
- `profiles.toml` の `[profile.<name>]` に `omit_common`（共通の条件と文面が完全一致する行を、その profile では付けない。`inherit_common = false` とは併用できない）と `inherit_common`（bool、既定 `true`）を書けます。`false` にした profile（`merge` を含む）は共通の条件を付けず、その `rules` だけが条件になります。`false` の profile は、`rules` に「秘密を書かない」条件と、最終報告の条件（`{report_path}` と「## 要点」ブロックの指定。キー「やったこと」「結果」「悠太さんに聞きたいこと」「次の一手」）が無いと、`serve` は起動しません。`inherit_common` が bool でない・未知のキーがあるときも起動しません。`merge` は必須ではなく、`profiles.toml` に無ければ組み込みを使います。
- 最終報告（`{report_path}`）の先頭には「## 要点」ブロックを書かせます（最初の項目は状態行 `- 状態: 完了`・`- 状態: 判断待ち`・`- 状態: 失敗` のどれか。続くキーは「やったこと」「結果」「悠太さんに聞きたいこと」「次の一手」。無いときは「なし」。「結果」には PR・head・CI、マージしたならマージ SHA と親）。共通の条件の 16 行目は「状態: 完了と書く前にバックグラウンドのジョブを終わらせる」です。`report_read` はこれを読んだ `summary`（`ok`・`status`・`what_done`・`result`・`ask`・`next`・`truncated`）を `text` に加えて返します。ブロックが無い・キーが壊れている・読み取りの窓（先頭 20,000 字）の外にあるときは `{"ok":false,"error":"missing_block"}` のように固定の語だけを返します（値は作りません）。

```markdown
# 完了報告: swarm-console #172

## 要点
- 状態: 完了
- やったこと: #172 の修正を入れ、PR #174 を出した
- 結果: PR #174、head 4eda7cda6d65b8032c3951b2a6c9505108f0a711、CI pass
- 悠太さんに聞きたいこと: なし
- 次の一手: レビュー待ち
```

## 更新

既定では、`serve` が自分で更新します（自己更新）。

- `update_check`（既定 `true`）：`serve` が 6 時間ごとに GitHub Releases の最新版を確認します（間隔は `update_check_interval`。既定 `6h`、1 時間以上）
- `update_auto`（既定 `true`）：新しい版を見つけたら、ダウンロード → `SHA256SUMS` で検証 → 入れ替え → 正常終了し、systemd が新しいバイナリを起動します。新しいバイナリが起動に失敗し続けても、3 回目の起動で自動的に `.old` に戻して終了します
- 確認だけを手で行うときは `swarm-console version --check`（終了コード：最新 0、新しい版あり 10、確認できない 1）。状況は `host_status` の `update` でも見られます
- 検証は `SHA256SUMS` のハッシュだけです（署名なし）。限界は [機能要件 §12.5](docs/requirements/functional-update.md#125-リスクと限界) を参照してください

自己更新を止めるには、`config.toml` に `update_auto = false` を書いて再起動します。そのときの更新は、新しいバイナリを `~/bin/swarm-console/swarm-console` に置き、`systemctl --user restart swarm-console` します。

### `.old` から手で戻す

入れ替えのとき、旧バイナリは同じフォルダの `swarm-console.old` に 1 世代だけ残ります。手で前の版に戻すには、次のようにします。

```sh
mv ~/bin/swarm-console/swarm-console.old ~/bin/swarm-console/swarm-console
systemctl --user restart swarm-console
```

- `update_auto = false` にしておかないと、次の確認で再び最新版へ入れ替わります
- 再起動を繰り返して systemd が起動を諦めたときは、先に `systemctl --user reset-failed swarm-console` を実行します
- 自動で戻された版を再び試すときは、`~/bin/swarm-console/swarm-console.update-failed` を消します

詳細は [機能要件 §12](docs/requirements/functional-update.md#12-新しい版の確認と自己更新fr-upd) と [§12.6 運用者の操作](docs/requirements/functional-update.md#126-運用者の操作) を参照してください。

## MCP クライアントからのつなぎ方

MCP（Streamable HTTP）の URL とトークンをクライアントに設定します。トークンは `Authorization: Bearer <トークン>` で送ります。

| 窓口 | URL | できること | 使えるトークン |
|------|-----|-----------|---------------|
| `/report` | `http://<tailnet-ip>:48120/report` | 見るだけ（15 ツール：`report`・`sessions_list`・`panes_status`・`pane_tail`・`ask_card`・`report_read`・`host_status`・`agent_auth_status`・`note_get`・`note_history`・`queue_list`・`queue_get`・`sweep_status`・`pane_tool_calls`・`pane_tool_output`） | `report` と `ops` のどちらでも |
| `/ops` | `http://<tailnet-ip>:48120/ops` | 見る＋操作（上の 15 に、`ask_pick`・`send_text`・`send_escape`・`pane_start`・`pane_close`・`pane_reserve`・`dispatch`・`dispatch_task`・`queue_cancel`・`queue_move_front`・`notify_add`・`notify_list`・`notify_remove`・`notify_set_secret`・`note_set`・`note_log`・`file_get`・`dir_list` の 18 を足した 33 ツール） | `ops` だけ |

- 定期レポートのように見るだけでよいクライアントは、`report` のトークンで `/report` につなぎます。`report` のトークンで `/ops` を呼ぶと 403（`forbidden_scope`）です
- `POST` のみ受け付けます（ステートレス運用）。トークンなし・不一致は 401 です
- tailnet の外からはつながりません。ユーザースペースの tailscale を使うクライアントは、SOCKS5 経由で呼びます（curl の場合。Claude Code・Codex は下の「プロキシ越しにつなぐ」を参照）
- `file_get`（`/ops` だけ）は、ompが撮ったスクショ・動画をサーバーから取るためのツールです。`path` を 1 つ渡すと、png・jpg・jpeg・webp・gif・mp4 の中身を base64 で返します（`mime`・`size`・`sha256` つき）。取れるのは、触れるセッションのペインの cwd の下・レポート置き場・`config.toml` の `file_get_roots` の下だけ（ペインの cwd が `/` やホームそのものなら、その cwd は許可に入れません。取りたい場所は `file_get_roots` に書きます）で、`..`・シンボリックリンクでの外し抜け・秘密のファイル（`.env`・`*.pem`・`*.key`・`id_*`・設定ファイル）・中身が画像／動画でないもの・上限（`file_get_max_bytes`、既定 20 MiB）超えは断ります（[API 仕様 §5.2](docs/api/endpoints-pane.md#file_getops-のみ)）

curl での呼び出し例（トークンは環境変数 `SWARM_CONSOLE_TOKEN` から読み、ログに出さない）：

```sh
curl --socks5-hostname localhost:<port> -sS "http://<tailnet-ip>:48120/ops" \
  -H "Authorization: Bearer $SWARM_CONSOLE_TOKEN" \
  -H "Content-Type: application/json" \
  -H "Accept: application/json, text/event-stream" \
  -d '{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"panes_status","arguments":{}}}'
```

（tailscale に直接つながる環境では `--socks5-hostname localhost:<port>` は要りません。）窓口・認証・エラー・全ツールの入出力は [API 仕様](docs/api/endpoints.md) を参照してください。

### Claude Code

`claude mcp add --transport http` に、`--header` でトークンを渡します。**`--header` が要ります**（付けないと Claude Code は OAuth の登録を探しに行き、Nefos Hub には無いので `Dynamic Client Registration rejected (HTTP 404)` で接続に失敗します）。トークンは環境変数から読ませ、設定ファイルにもコマンド履歴にも平文を残しません。

```sh
read -rs SWARM_CONSOLE_TOKEN && export SWARM_CONSOLE_TOKEN    # bash・zsh。入力は画面にも履歴にも出ない。claude を起動するシェルで設定しておく
claude mcp add --transport http swarm-console http://<tailnet-ip>:48120/ops \
  --header 'Authorization: Bearer ${SWARM_CONSOLE_TOKEN}'     # 単引用符のまま。${…} は Claude Code が接続のときに展開する
claude mcp list                                               # swarm-console … ✔ Connected
```

- `${SWARM_CONSOLE_TOKEN}` は展開されないまま `~/.claude.json` に保存されます（`claude mcp get swarm-console` でも `Bearer ${SWARM_CONSOLE_TOKEN}` と出ます）。トークンの実値を `--header` に直接書かないでください
- 見るだけなら URL を `/report` にし、`report` か `ops` のトークンを使います。`ops` の窓口（`/ops`）には `ops` のトークンが要ります。`report` のトークンで `/ops` につなぐと `Failed to connect — Server rejected the configured Authorization header (HTTP 403) … forbidden_scope` になります
- つながると、`/report` は 15 ツール、`/ops` は 33 ツールが見えます。`--header` を付けたときは、Claude Code は `GET`・`DELETE`・`/.well-known/*` を送らず（サーバーのログに 405・404 が出ない）、警告も出ません
- 確かめた版：Claude Code 2.1.330・2.1.332（`claude mcp add`・`claude mcp list`・`claude -p` からの `report`・`panes_status` の呼び出し）

### Codex

`~/.codex/config.toml` に `[mcp_servers.<名前>]` を書きます。トークンは `bearer_token_env_var` で環境変数の名前だけを書きます（値は書きません）。名前は英数字と `_` にします。

```toml
[mcp_servers.swarm_console]
url = "http://<tailnet-ip>:48120/ops"          # 見るだけなら /report
bearer_token_env_var = "SWARM_CONSOLE_TOKEN"   # codex を起動するシェルで export しておく
```

- つながると、`/report` は 15 ツール、`/ops` は 33 ツールが見えます。`report` のトークンで `/ops` につなぐと 403 になり、ツールは 0 件のままです。Codex も `GET`・`DELETE` を送りません（405 がログに出ない）
- **`codex exec`（承認ポリシーが `never`）からツールを呼ぶと、そのままでは `MCP tool call requires approval, but approval policy is never` で失敗します。** 呼ぶサーバーの表に `default_tools_approval_mode = "approve"` を足すと通ります。**承認なしでそのサーバーの全ツールを呼べる**ので、`/ops`（ペインへの送信・起動・終了ができる）に付けるのは、そうしてよい自動実行のときだけにしてください。対話の `codex` での承認の出方は確かめていません
- 固定のヘッダーでも通ります（`http_headers = { Authorization = "Bearer <トークン>" }`）が、トークンの平文が設定ファイルに残るので勧めません。環境変数から渡すなら `env_http_headers = { Authorization = "<環境変数名>" }`（その環境変数の値を `Bearer <トークン>` の形にする）で通ります
- 確かめた版：codex-cli 0.172.0（`codex exec` からの `report`・`panes_status` の呼び出し、`codex app-server` の `mcpServerStatus/list` でのツール数）

### プロキシ越しにつなぐ（ユーザースペースの tailscale など）

Claude Code と Codex は、MCP の接続で **SOCKS5 の `ALL_PROXY` を使えません**。Claude Code は `ALL_PROXY=socks5h://…` を黙って無視して直接つなぎ、Codex は同じ値を HTTP プロキシとして扱って（SOCKS5 の握手ではなく `CONNECT` を送って）失敗します。**HTTP プロキシ**を `HTTP_PROXY`（Claude Code は `HTTPS_PROXY` でも可）で渡すと、どちらも `http://<tailnet-ip>:48120/…` への `POST` がそのプロキシ経由で通りました（確かめたのは手元の簡易な HTTP 転送プロキシ。実際の tailscale のプロキシ越しは未確認です）。注意：

- このとき、ほかの通信（Claude Code の `api.anthropic.com`、Codex の `chatgpt.com`）も同じプロキシを通ります
- ユーザースペースの tailscale が HTTP プロキシを出せるか（`tailscaled --outbound-http-proxy-listen`）は未確認です。curl は SOCKS5 のままで通ります（上の例）

実接続の確かめ方（検証用の別サーバーを立てる手順）は [環境構築](docs/environment/setup.md#mcp-クライアントの実接続を確かめる) を参照してください。

## 開発者向け

- 必要なツールと初回セットアップ（Go 1.26.10 以上・tmux・golangci-lint・Lefthook・Linterly・make）は [環境構築](docs/environment/setup.md) を参照してください
- ビルドとチェックは `make` で行います。`make check` は CI（`.github/workflows/ci.yml`）と同じ順序・同じコマンドで、`go build ./...`（全パッケージのコンパイル確認。`make build` は呼びません）・`vet`・`lint`・`linterly`・`plan-test`・`install-test`・`test`（`go test -race ./...`）を順に実行します。`install-test` は `scripts/install_test.sh` で、偽の `curl`・`systemctl`・`loginctl` と一時 `HOME` を使うので、実際の GitHub・systemd・`HOME` には触れません。lint のキャッシュは worktree ごと（`.cache/golangci-lint`）に分かれ、隣の worktree のファイルは混ざりません。`golangci-lint` を直接打つときは `GOLANGCI_LINT_CACHE="$PWD/.cache/golangci-lint"` を付けてください。詳細は [環境構築：Lint・Format・Linterly・Git Hooks・Makefile](docs/environment/setup-quality.md#タスクランナーmakefile) を参照してください
- Git Hooks は `lefthook install` で有効にします（pre-commit と pre-push。`--no-verify` は使いません）
- テストは実際の tmux を使います。専用ソケットで動かすので、動いている tmux には触れません
- CI は GitHub Actions です。`main` の CI が成功すると、`release.yml` が次の版（パッチ +1）のタグを付け、`swarm-console_<タグ>_linux_amd64` と `SHA256SUMS` を GitHub Releases に載せます。マイナー・メジャーを上げるときは手で `vX.Y.Z` のタグを打ちます。詳細は [環境構築：CI/CD](docs/environment/setup-ci.md#cicd) を参照してください
- ソースの構成は [コンポーネント設計](docs/components/overview.md)、仕様書の一覧は [プロジェクト概要のドキュメントマップ](docs/overview.md#ドキュメントマップ) にあります

```sh
make build        # bin/swarm-console を作る
make test         # go test -race ./...
make check        # CI と同じ順序で全部
```
