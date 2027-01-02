# 非機能要件

元仕様 v1.1 の §3・§7・§8・§9 を非機能要件として整理する。数値目標のうち元仕様にないものは「提案」（`P-xx`、[アーキテクチャ設計 §9](../architecture/decisions.md#9-提案した既定値と実装時確認事項)）で、実装後の計測で見直してよい。

## 1. 性能

| ID | 項目 | 目標 | 備考 |
|----|------|------|------|
| NFR-PERF-1 | `panes_status` の応答時間 | 8 ペインで p95 500 ms 以内（スナップショットが新しい場合は 50 ms 以内） | tmux 呼び出しはペイン並列。P-05 |
| NFR-PERF-2 | `report` の応答時間 | `panes_status` と同等 + 描画 20 ms 以内 | 同じスナップショットを使う |
| NFR-PERF-3 | 応答サイズ（文字量削減） | **よくある入力での目標**。単位は **バイト**（UTF-8。日本語 1 字は 3 バイト。KB は 1,024 バイト）。`panes_status` 8 ペインで 8 KB 以内、`report`（markdown）で 6 KB 以内、`ask_card` で 2 KB 以内。前提：`panes_status` と `report` は 8 ペインで、メモの `next` は数十字・`items` は数件・`activity` は 1 行（120 字以内）。`ask_card` は `question` が 1〜2 文・選択肢が数個（`label` は数十字）。API 仕様 §7 の上限いっぱいの入力（メモの文字列 2,000 字、選択肢 20 個×300 字など）までは保証しない | 元仕様の目的 1。画面全文は返さない。テスト（`rendertest/size_test.go`・`tooltests/size_test.go`）は上の前提の入力を表す |
| NFR-PERF-4 | 操作ツールの応答時間 | 仕様で定めた待ち（`send_text` の 1 秒。omp の貼り付け確認メニューを閉じる待ちは受理確認の待ちと 1 つの期限を分け合う（P-100）、`pane_close` の 1 秒×2×手順数など）＋ 受理確認の待ちで、`accept_timeout`（10 秒）以内に決着（`dispatch` が omp を起動した直後と、ホストが高負荷（load average が CPU 数を超える）のときは、受理確認の待ちの上限は `start_timeout`（30 秒）。P-102・P-155。待ちの終わりに画面が読めないときだけ、さらに 3 秒まで読み直す。前の指示が残っているかもしれない・`pane_close` のときは、貼り付けの確認メニューが無いと確かめる待ち（`accept_timeout` まで）と C-c のあとの 1 秒を足す）。ただし `pane_close` は待ちが 2 つあるので、上限は 仕様で定めた待ち ＋ `shell` に戻るまでの待ち（`accept_timeout` と `start_timeout` の長いほう。P-135）＋ 画面確認の待ち（同じ） | 超えたら `ok: false` と現在の `state`。例外：`pane_close` で最初の待ち（終了コマンドのあと `shell` に戻るまで）を超えたときは `ok: false` ではなく `exit_timeout` のエラーを返す（機能要件 FR-O5・FR-O-C2） |
| NFR-PERF-4a | 作業中のペインへの `send_text` の反応待ち | 受理確認のあと、`reaction` が決まるまでの待ち（`acted`・`ignored` が決まれば待たずに返す。決まらなければ `accept_timeout`・`start_timeout` の長いほう、既定 30 秒で打ち切る）を足した時間以内に決着。`idle` のペインへの送信と `dispatch` には足さない | 超えたら最後の読み取りの `reaction`（決まらなければ `unverified`）を返す。`ok` は変えない（`acted` のときだけ `true`）。FR-O2・P-109 |
| NFR-PERF-5 | 常駐時の負荷 | ホスト負荷が高い状態（load average が CPU 数を大きく上回る状態）でも劣化しない。サンプラーの CPU は 1 コア未満の数 % | 負荷が高い開発機で確認する |
| NFR-PERF-6 | メモリ | 常駐 100 MB 以内 | ペインのハッシュ・直近画面のみ保持 |
| NFR-PERF-7 | 取得量の上限 | `pane_tail` は最大 200 行・20,000 字。`report_read` は 20,000 字 | 上限を超えたら `truncated: true` |

高負荷ホストで動かすため、tmux コマンドにはそれぞれ 3 秒のタイムアウトを付け、ペインごとの呼び出しを並列にしすぎない（同時 8 まで）。ペインの一覧（`list-panes`）だけは、一時的な失敗を合わせて 3 回まで呼ぶ（`panes_status` が一時的な不調で `tmux_unavailable` にならないように。P-153）。

## 2. セキュリティ

| ID | 要件 |
|----|------|
| NFR-SEC-1 | 待ち受けは example-host の tailnet IP のポート 48120 だけ。`0.0.0.0`・`::`・ワイルドカード・設定未指定は起動拒否。tailnet の範囲（`100.64.0.0/10` または `fd7a:115c:a1e0::/48`）の IP は **ポート 48120 以外も起動拒否**。テスト用のループバックだけはどのポートでも許可（P-01・P-73） |
| NFR-SEC-2 | インターネットに出さない（Funnel・Tunnel・silent 経由は使わない）。経路は クライアントのユーザースペース tailscale から直接 |
| NFR-SEC-3 | 認証は Bearer トークン。クライアントごとに別のトークンを発行し、名前と窓口（`report`/`ops`）、触れる tmux セッション（任意。省略は全部。FR-SESS-1）を付ける。なし・不一致は 401、窓口違いは 403。比較は定数時間（全登録トークンを必ず走査し、早期終了しない）。許可外のセッションは、ツールの呼び出しで `session_forbidden`（FR-SESS-10） |
| NFR-SEC-4 | トークンはサーバーにハッシュ（SHA-256）だけ保存する。`~/.config/swarm-console/tokens.toml` は権限 600。権限が 600 でなければ起動拒否。発行時に 1 度だけ平文を表示する（P-04） |
| NFR-SEC-5 | トークンの平文・ハッシュ・`Authorization` ヘッダーをログ・応答・エラー・メモに出さない。クライアント側は環境変数 `SWARM_CONSOLE_TOKEN` から読む |
| NFR-SEC-6 | トークンを 1 つだけ無効にできる（`token revoke <名前>`）。再起動なしで次のリクエストから効く（P-04） |
| NFR-SEC-7 | 任意のシェルコマンドは実行しない。許可するのは決まった tmux サブコマンド（`capture-pane`・`send-keys`・`load-buffer`・`paste-buffer`・`delete-buffer`（`Paste` が自分で作った一意名のバッファを、貼り付けの失敗時・中断時に消すときだけ。`-b <その名前>` を必ず付け、ほかのバッファは消さない）・`select-pane -T`・`display -p`・`list-panes`）と、決まったファイル・`/proc` の読み取りだけ。例外は、レポートの値のための **引数固定の 2 コマンド** `omp usage --json` と `omp update --check` だけ（FR-REP-12・15。`[agents.omp] command` の先頭の語の実行ファイルを、ほかの引数なしで、標準入力 `/dev/null`・打ち切り付きで実行する。`omp update` など、ほかの `omp` のサブコマンド・引数は実行しない）。引数は `exec` の引数配列で渡し、シェルを経由しない。`omp` のコマンドが行う通信は `omp` の仕様で、`swarm-console` 自身は通信しない（NFR-SEC-15 は変えない）。`sweep_status`（FR-DIS-27）は、`git -C <cwd> rev-parse --path-format=absolute --git-common-dir`（読み取りだけの 1 コマンド。`cwd` は `dispatch_task` が検証済みの作業フォルダ。5 秒の打ち切り・`GIT_OPTIONAL_LOCKS=0`。NFR-SEC-21）だけを実行する（これ以外の `git` は実行しない） |
| NFR-SEC-8 | `pane_start` の `cwd` は `/mnt/nvme/` の下と `~/projects/` の下だけ許可。`denied_paths` に書いたパスは拒否（既定は `~/dotfiles` だけ。オーナーの checkout も拒否したいなら `denied_paths` に書く。P-29）。シンボリックリンクは解決後のパスで判定する |
| NFR-SEC-9 | クライアントが送れる文字は通常の文字と Enter だけ。ESC を含む制御文字（bracketed paste の終端を偽装できるもの）を拒否する。クライアントが Esc を送れるのは `send_escape`（`confirm: true` 必須・`/ops` のみ） |
| NFR-SEC-10 | `/report` に操作のツールを出さない（`tools/list` にも載らない）。`/report` からは書き込み（メモを含む）ができない |
| NFR-SEC-11 | メモに秘密に見える文字列（`ghp_`・`sk-`・`eyJ`・PEM など）が入る書き込みは拒否し、拒否した値をログ・応答に出さない |
| NFR-SEC-12 | ログには「誰が（トークン名）・いつ・どのツールを・どのペインに使ったか・どの `session` 引数で（任意。40 字まで。FR-SESS-13）・結果コード」だけを記録する。`file_get` は取得先のパス（実パス。入力のままのこともある）とサイズ、`dir_list` は対象のパス（同じ。省略したときは空。サイズは持たない）も記録する。送った本文・トークン・メモの内容・`file_get` で返したファイルの中身（base64 を含む）は記録しない |
| NFR-SEC-13 | 受け付けるリクエスト本文は 256 KiB まで。超えたら 413 |
| NFR-SEC-14 | 設定・メモ・トークン・バイナリの置き場以外へ書き込まない。書き込み先は `~/.config/swarm-console`・`~/.local/share/swarm-console`・`/tmp/swarm-console` と、自己更新のための `~/bin/swarm-console/` の決まった 5 ファイルだけ（`swarm-console`・`swarm-console.new`・`swarm-console.old`・`swarm-console.update-pending`・`swarm-console.update-failed`。NFR-SEC-16）。`~/dotfiles` には触らない。最終報告の置き場 `report_dir`（`serve` が起動時に作り、`dispatch`・`pane_close` が `archive/` へ移し、自動クローズが閉じる前に `archive/` へ最終報告のコピーとメモの書き出しを置く。FR-DIS-21）も、`/tmp/swarm-console` の下のフォルダだけ。`/tmp/swarm-console` 自身・外のパス・`..` やシンボリックリンクで外へ出るパスは、`config.toml` の読み込みで拒否して起動しない（Issue #136。NFR-SEC-20） |
| NFR-SEC-15 | 新しい版の確認と自己更新（FR-UPD）のための外向き通信は、確認の `https://api.github.com/repos/ousiassllc/swarm-console/releases/latest` への認証なしの GET 1 本と、更新のダウンロード（`https://github.com/ousiassllc/swarm-console/releases/download/<tag>/…` の 2 ファイルと、そのリダイレクト先の `objects.githubusercontent.com`・`release-assets.githubusercontent.com`）だけ。どちらも認証なしで、トークン・設定の値・ペインの内容を送らない（送るのは `User-Agent: swarm-console/<版>` まで）。リダイレクトは許可リスト内の `https` だけ。待ち受け（NFR-SEC-1・2）の方針は変えない。GitHub が返した文字列は、`vX.Y.Z` の形に合うときだけ応答・表示・URL の組み立てに使う |
| NFR-SEC-16 | 自己更新は新しいバイナリを入れ替える前に実行せず、`systemctl` などのコマンドも実行しない（NFR-SEC-7 のまま）。再起動は自分で正常終了して systemd に任せる。入れ替えるのは、`SHA256SUMS` のハッシュが一致した、linux/amd64 の、現在より新しい版だけ。`os.Executable()` が `$HOME/bin/swarm-console/swarm-console` でない（シンボリックリンク・別の場所）なら入れ替えない。検証がハッシュだけである限界は機能要件 §12.5 に明記する |
| NFR-SEC-17 | `file_get` は取れるパスを許可リスト（触れるセッションのペインの `cwd`・`report_dir`・`file_get_roots`）の実パスの下だけにし（ペインの `cwd` が `/` かホームそのものなら、その `cwd` は許可に入れない。実パスで判定し、シンボリックリンク経由も同じ。明示した `file_get_roots`・`report_dir` はそのまま許可）、`..`・シンボリックリンクでの外し抜け（宛先が存在しないリンク・循環でも、外のパスの存在の有無を判別させない）・秘密のファイル名（`.env`・`*.pem`・`*.key`・`id_*`・設定ファイル）・画像／動画でない中身（先頭 12 バイトで見分け、違えば残りを読まない）・上限超えを断る（P-91）。開いた fd の実パスを `/proc/self/fd` で確かめるため、**Linux の `/proc/self/fd` が必須**（読めなければ `internal`。確認を飛ばして読まない）。同時実行は制限しない。`/ops` のみで、`/report` には出さない（NFR-SEC-10） |
| NFR-SEC-18 | webhook（`pane.idle_report`・`pane.asking`・`queue.started`・`queue.failed`。FR-STATE-1〜16）は、`[webhook] url`（またはセッションごとの `[webhook.sessions."<名>"] url`）を利用者が書いたときだけ、ペインのセッションの送り先 1 つへ POST する（利用者が宛先を決める唯一の外向き通信。tailnet の外へ出る。NFR-SEC-15 の確認・更新の通信とは別）。既定はオフ。`url` は `https://`（`http://` はループバックのアドレス（127.0.0.0/8・::1）と `localhost` だけ）で、ユーザー名・パスワードを含まない。`https` はどのホストでも受け付けるので、ループバック・リンクローカル・プライベートのアドレスを指す URL を書かないのは利用者の責任。リダイレクトは追わない。`url`・`secret`・`token` の値は、ログ・`report`・エラー文・台帳・MCP の応答のどこにも出さない（設定の型が `fmt`・`slog`・JSON に出すときは伏せ字にし、`Notifier` 自体も `fmt`・`slog` には固定の文だけを出す）。ただし TOML の構文エラーは、行・桁と、go-toml が示す 1 文字までを出すことがある（値の全体は出さない）。ログに出す失敗の理由は、URL やホスト名を含まない固定の語（`http_status`・`timeout`・`connect` など）だけ。本文はメモの要約・位置・レポートのパス・許可した要点オブジェクト（`summary`。最終報告の先頭の `## 要点` ブロックの 4 項目だけ。各 1,000 字まで。FR-R4）で、レポートの全文・画面・トークンは含めない（`## 要点` の外の本文は送らない）。`queue.started`・`queue.failed` の本文は `queue_id`・位置・`repo`・`skill`・`issues` か `pr`・`title`・固定の理由コード・時刻だけで、`comment`・`task`・`note`・最終報告・`head`・`cwd` は含めない（FR-STATE-15）。自動クローズの判定（FR-STATE-16）の `pane.idle_report` は、通常の `pane.idle_report` の項目に `queue_id`・`status`・`closed`・`close_reason`（固定の理由コード）と、閉じる前に置いた控えのパス 2 つ（`report_archive`・`note_archive`。サーバーが組み立てた `<report_dir>/archive/…` のパスだけ）を足したもので、**最終報告・メモの中身（全文）は送らない**。要点は件を作るとき（enqueue）に 1 回だけ、`O_NOFOLLOW` で開いたファイルから読み、台帳に本文として固定する（再送・再起動後も 1 バイトも変わらない）。GitHub には問い合わせない。書き込むのは `~/.local/share/swarm-console/webhook-state.json`（600。NFR-SEC-14 の範囲）だけ セッションごとの表の値（`url`・`secret`・`token`）も同じで、`[webhook]` の `secret`・`token` を別の受け手の表へ受け継がない |
| NFR-SEC-19 | `pane_start`・`dispatch` の `model`・`thinking` は、起動コマンドの末尾に足す前に検査する。`model` は全体が `^[A-Za-z0-9._:/@-]+$`・100 字まで（空白・引用符・改行・制御文字・`;`・`&`・`\|`・`$`・バッククォート・`<`・`>`・`(`・`)` などは通らない）、`thinking` は許可リストとの完全一致。足すのは ` --model=<値>`・` --thinking=<値>`・` --effort=<値>` だけで、引用符・ほかの旗・シェルの補間は使わない。通らなければペインに何も送らない。起動行（`start_command`）と値は監査ログに残さない（NFR-SEC-12）。テストは単体（`agent/startoptstest`）と実 tmux（`test/integration/start_options_test.go`）で、注入の形が `invalid_model`・`invalid_thinking` になり何も実行されないことを確かめる |
| NFR-SEC-20 | `report_dir`（最終報告の置き場。NFR-SEC-14 のとおり `/tmp/swarm-console` の下）は、起動時に作ったあと、次を検査し、違えば起動を拒否する（エラーに原因のフォルダのパスと直し方を出す）。権限が 0700 でなければ 0700 に直す。（1）`report_dir` 自身が、自分の uid 所有のフォルダで、シンボリックリンクでないこと。（2）親フォルダを他人が差し替えられないこと：実パスから root 所有のフォルダ（`/`・`/home`・`/tmp` など）に届くまでの各親が、自分か root の所有で、グループ／その他が書ける権限を持たないこと。例外は、sticky ビット付きの親（`/tmp` 相当）と、グループが自分の uid と同じ自分専用グループ（gid == uid）の親のグループ書き込み（0775 など）だけ。gid が uid と違う（共有グループかもしれない）0775 と、その他書き込みの親（sticky 無し）は拒否する。検査は起動時の 1 回だけ（P-122。Issue #128・#137・#143。[ER §5](../architecture/er-config.md#5-configtoml)） |
| NFR-SEC-21 | `dispatch_task` の `plugin_dir`（FR-DIS-28。Issue #203）は、`config.toml` の `plugin_dir_roots`（既定 `~/.nefos-base/skills/`）の下の実パスで、`denied_paths` の外、`.claude-plugin/plugin.json`（一般ファイル。64 KiB まで）の `name` が `^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$` に合うものだけ受ける。絶対パスで、制御文字と `'` を含まない。どれが外れても `invalid_args`（`field: plugin_dir`）で、理由は出し分けない（フォルダの有無を漏らさない）。起動コマンドには検査済みの実パスを `'…'` で 1 語にして渡し、`sweep_status`（FR-DIS-27）が読むのは `.sweep/` の `state.json`・`queue.txt`・`metrics.jsonl` の 3 つだけ（`.sweep/` と 3 つはリンクでない。ルートの外へ出ない読み方。`metrics.jsonl` は末尾 1,000 行・1 MiB まで）で、何も書かない |

## 3. 可用性・信頼性

| ID | 要件 |
|----|------|
| NFR-AVL-1 | systemd のユーザーサービス `swarm-console.service` で常駐し、落ちたら自動で立ち上げ直す（`Restart=always`、`RestartSec=2`）。ログイン外でも動くよう `loginctl enable-linger` が要る |
| NFR-AVL-2 | 状態を持つのはメモ（`notes.json`）・トークン・webhook の台帳（`[webhook] url` を書いたときだけ。FR-STATE-2）だけ。画面ハッシュ・スナップショットは再起動で失ってよい（再起動直後は `changed_ago` が「起動以降」になる） |
| NFR-AVL-3 | メモと順番待ち（`queue.json`。FR-DIS-14。Issue #177）の書き込みは一時ファイル → fsync → rename で行い、途中で落ちても壊れない。起動時に壊れたファイルを見つけたら `.corrupt-<時刻>` に退避し、空で始めて警告をログに残す |
| NFR-AVL-4 | tmux が落ちている・セッションがないときも落ちない。`panes` を空にして `host_status.tmux_session: false` と警告を返す |
| NFR-AVL-5 | 1 ペインの tmux 呼び出しの失敗・タイムアウトが他のペインの結果を止めない（そのペインを `unknown` にして警告） |
| NFR-AVL-6 | 同じペインへの操作は直列化し、デッドロックしない（`lock_timeout` で `busy_timeout`）。異なるペインは並行に処理できる |
| NFR-AVL-7 | 終了シグナル（SIGTERM）で進行中の操作を完了待ち（最大 10 秒）してから止まる。操作の途中で止まって、ペインに半端な入力を残さない |
| NFR-AVL-8 | 配布は GitHub Releases のバイナリ（main の CI が成功するたびに自動でリリースされる。NFR-TEST-11）。`serve` は新しい版を見つけたら自分で入れ替える（自己更新。`update_auto` が既定 `true`。FR-UPD-11）。`update_auto = false` のときは、手で入れ替えて `systemctl --user restart swarm-console` する |
| NFR-AVL-9 | 新しい版の確認・ダウンロード・入れ替えが失敗・遅延・拒否されても `serve` は動き続ける。確認と更新は起動・ツールの応答・終了（NFR-AVL-7）を待たせない（FR-UPD-8） |
| NFR-AVL-10 | 自己更新の途中で失敗・停止しても、元のバイナリが残る（入れ替えは一時ファイル → 検証 → `rename`。旧バイナリは `.old` に 1 世代残す）。新しいバイナリが起動に失敗し続けたら（3 回目の起動）、`.old` から自動で戻し、その版は再び入れ替えない（FR-UPD-15・17）。入れ替えの終了は NFR-AVL-7 と同じ正常終了で、`working` のペインがあっても待たない（ペインは tmux に残る。MCP クライアントは再接続が要る） |
| NFR-AVL-11 | `tokens.toml` を書く CLI（`token add`・`token set-notify`・`token revoke`・`pair`・`setup`）は、「読む → 変更 → 書く」を、同じフォルダのロックファイル `tokens.toml.lock`（権限 600）への排他ロック（`flock`）でプロセス間も直列化し、別プロセスが同時に走っても互いの変更（追記・`revoked_at`）を失わせない。ロックを取れなければ書かずにエラーにする。読むだけの `token list` はロックを取らず、ロックファイルを作らない（書き込みは NFR-AVL-3 の rename なので、読み手は常に旧内容か新内容の全体を読む）。`tokens.toml` の権限 600（NFR-SEC-4）・保存内容は変えない（Issue #127・#138。[ER §3](../architecture/er-runtime.md#3-tokenstoml)） |

## 4. スケーラビリティ・容量

| ID | 要件 |
|----|------|
| NFR-SCL-1 | ペインの数・並びは決め打ちしない。対象セッション複数・合計 32 ペインまで目標性能を満たす（P-17） |
| NFR-SCL-2 | 同時接続クライアントは 10 まで（トークン数の目安）。同じペインへの操作は直列化される |
| NFR-SCL-3 | メモの履歴は 500 件、ペインごとの `log` は 50 行、`items` は 50 件、文字列は項目ごとの上限（ER §2.4）まで |
| NFR-SCL-4 | `notes.json` は最大でも約 2 MB を想定（500 件 × 数 KB）。全体を読み書きしてよい |

## 5. 運用性・保守性

| ID | 要件 |
|----|------|
| NFR-OPS-1 | 置き場所：バイナリ `~/bin/swarm-console/`（自己更新の対象はここに固定。FR-UPD-12）、設定 `~/.config/swarm-console/`、データ `~/.local/share/swarm-console/`。`~/dotfiles` には触らない |
| NFR-OPS-2 | CLI：`swarm-console serve`（常駐）、`swarm-console setup`（対話型の設定。FR-SET）、`swarm-console token add <名前> --scope ops` または `--scope report`、`swarm-console token revoke <名前>`、`swarm-console token list`、`swarm-console token set-notify <名前> <ID>\|--clear`（FR-STATE-20）、`swarm-console pair`（swarm-viewer の接続文字列を 1 行出す。FR-PAIR）、`swarm-console version`（`--check` で新しい版を確認。FR-UPD-6） |
| NFR-OPS-3 | エージェントの画面が変わったら、設定ファイルの正規表現の上書きだけで直せる（再ビルド不要）。設定は `serve` の再起動で反映 |
| NFR-OPS-4 | レポートのテンプレート（`templates/report.ja.md`・`report.en.md`）と条件のひな形（`profiles.toml`）は設定フォルダに置け、再ビルド不要。テンプレートの構文エラーは起動時に検出して拒否する |
| NFR-OPS-5 | ログは構造化（JSON Lines）で標準エラーへ出し、systemd の journal で見る |
| NFR-OPS-6 | 新しいエージェントを足すには、アダプタを 1 つ実装して登録するだけで済む構造にする |
| NFR-OPS-7 | 認証の期限情報（`agent_auth_status`）はファイルの場所を設定で変えられる。取れなければ「不明」を返し、エラーにしない |
| NFR-OPS-8 | `config.toml` は手書きと `setup` のどちらでも作れ、`setup` は手で書いた内容（コメント・並び・書式・`setup` が聞かないキー）を壊さない（FR-SET-3）。`setup` が書くのは設定の置き場（`~/.config/swarm-console`）の `config.toml` と、発行したときの `tokens.toml`（と、そのロックファイル `tokens.toml.lock`）だけ（NFR-SEC-14）。`config.toml` がシンボリックリンクのときは書かず中止する（リンク先が置き場の外のため。P-35） |
| NFR-OPS-9 | `setup` は `tmux`・`tailscale` などの外部コマンドを実行せず、ネットワークにも出ない。tailnet の候補はインターフェースの列挙だけで出す（NFR-SEC-7 と同じ方針。P-33） |
| NFR-OPS-10 | 新しい版の確認と自己更新は `config.toml` の `update_check`（既定 `true`）・`update_check_interval`（既定 `6h`、`1h` 以上）・`update_auto`（既定 `true`）で切り替える。`version --check` は設定に依らず手動で動く（確認だけで入れ替えない。FR-UPD-10・19） |
| NFR-OPS-11 | リリースの権限：`release.yml` の既定は `contents: read`。書き込み（`contents: write`）を持つのはリリースを作るジョブだけで、ビルドのジョブは書き込みトークンを持たない。PR（フォーク含む）のコードではリリースのワークフローを動かさない。リリースは同時に 1 本だけ（`concurrency`）。タグの版は `vX.Y.Z` だけで、Issue #7 の版の確認が読む形と同じ |
| NFR-OPS-12 | レポートの値の収集（`omp usage --json`・`omp update --check`）は `config.toml` の `usage_check`（既定 `true`）・`usage_interval`（既定 `5m`、`1m` 以上）と、`update_check`・`update_check_interval`（omp の確認。FR-REP-15）で切り替える。止めた値は `disabled`、起動直後は `pending` を返す |
| NFR-OPS-13 | `make install` は `$HOME` 配下（`~/bin/swarm-console`・`~/.config/systemd/user`）だけを書き、`sudo` を使わず、`config.toml`・`tokens.toml` を作らない。動いているサービスを再起動しない。ネットワークに出るのは GitHub（`github.com` と、リリースの実体の転送先）だけで、最新版の確認とバイナリ・`SHA256SUMS` の取得に使う（FR-INS） |

## 6. 互換性・前提環境

| ID | 要件 |
|----|------|
| NFR-ENV-1 | OS は Linux（example-host）。`/proc` が読めること |
| NFR-ENV-2 | tmux 3.x。`load-buffer -`（標準入力）と `paste-buffer -p`（bracketed paste）が使えること。起動時に `tmux -V` を読み、足りなければ警告（P-24） |
| NFR-ENV-3 | Go 1 バイナリ。MCP は公式 Go SDK（`github.com/modelcontextprotocol/go-sdk`）。プロトコルは Streamable HTTP（JSON-RPC: `initialize`・`tools/list`・`tools/call` ほか prompts・resources） |
| NFR-ENV-4 | リクエストヘッダーは `Content-Type: application/json`、`Accept: application/json, text/event-stream` |
| NFR-ENV-5 | クライアントを決め打ちしない。標準的な MCP クライアントが同じ見た目・同じ指示になること（見た目と指示文はサーバー側で組み立てる） |

## 7. テスト・CI 要件

| ID | 要件 |
|----|------|
| NFR-TEST-1 | 本物の tmux を一時セッション（専用ソケット `-L`）で立てて、各ツールを通す |
| NFR-TEST-2 | omp・Claude Code・Codex の画面は、実際の画面を写したサンプル出力を、テスト用の小さなプログラム（擬似エージェント）で再現する。本物のエージェントは起動しない |
| NFR-TEST-3 | 拒否が効くことを確かめる：認証なし・違うトークン・窓口違い（403）・許可していないフォルダ・作業中のペインを閉じる・Esc の `confirm` なし・制御文字・秘密文字列 |
| NFR-TEST-4 | メモの書き込みが途中で落ちても壊れないことを確かめる（書き込み途中の停止を注入して、読み直せること） |
| NFR-TEST-5 | 同一スナップショットに対して `report`（`ja`・`en`）と `dispatch` の組み立てが決定的であることを確かめる（ゴールデンファイル） |
| NFR-TEST-6 | 各アダプタについて、状態判定・質問カード読み取り・選択キーの列をサンプル画面の表で確かめる |
| NFR-TEST-7 | 非同期の待ちは固定時間の `sleep` に頼らず、準備完了の通知・上限付きの条件待ち（ポーリング）を使う。不安定なテストはタイムアウトを延ばさずコード側（待ち方・準備完了の通知）を直す |
| NFR-TEST-8 | CI は `go build`・`go vet`・`golangci-lint`・`linterly check`・release plan test（`plan-release_test.sh`。NFR-TEST-15）・install script test（`install_test.sh`。NFR-TEST-18）・`go test -race` をこの順に別ステップで動かす（骨子は [環境構築：CI/CD](../environment/setup-ci.md#cicd)）。tmux が要るテストは CI でも実 tmux で動かす。CI は GitHub ホストのランナー（`ubuntu-latest`）で動き、tmux はジョブの中で `apt-get install` して入れ、`tmux -V` で確かめる。Go・golangci-lint は `actions/setup-go`・golangci-lint の公式 action で入れる |
| NFR-TEST-9 | バグ修正には回帰テストを付ける |
| NFR-TEST-10 | 受け入れ確認（機能要件 §8）は、自動テストで担保できる範囲を CI で、実クライアント接続（Claude Code・Codex・Cursor・curl）が要る範囲を実機で行い、未確認の部分は報告に明記する |
| NFR-TEST-11 | 次の条件で、GitHub Releases に linux/amd64 のバイナリ（`swarm-console_vX.Y.Z_linux_amd64`）と `SHA256SUMS` を載せるワークフローを用意する（P-20・P-48。名前と書式は Issue #7 の自己更新が読む。環境構築 CI/CD）：main への push の CI が成功したら次の版のタグを自動で付けてリリースする（毎回パッチを上げる）。CI が失敗・PR・main の先頭でないコミットではタグを付けない。手でタグ `vX.Y.Z` を打てばマイナー・メジャーを上げられる |
| NFR-TEST-12 | `setup` の書き戻し（`config` の編集部品）は表駆動の単体テストで確かめる：コメント・空行・並び・CRLF・複数行配列・dotted key・表の有無・未知のキー（`serve` では拒否されるが編集部品は壊さない）。変更した値の範囲の外のバイト列が入力と同一であること、読み直した値が期待どおりであること、`serve` と同じ読み込みで落ちる結果は書かないことを確かめる |
| NFR-TEST-13 | `setup` の画面は、実 tmux の専用ソケットのペインで `swarm-console setup` を起動し、`send-keys` で入力して確かめる（NFR-TEST-1 と同じ方式。待ちは NFR-TEST-7）。新規作成 → そのまま `serve` が起動できる、手書きの `config.toml` を開いて 1 項目だけ変えても他が 1 バイトも変わらない、TTY でない起動が終了コード 1 で終わる、中止で何も書かれない、を通す |
| NFR-TEST-14 | 新しい版の確認は、実際の GitHub に出ずに `httptest` で確かめる：新しい版・同じ版・古い版（手元が先）・プレリリース形の現在の版・非 semver の最新タグ・`dev` ビルド・404・429・403（上限／拒否）・5xx・接続失敗・タイムアウト・不正 JSON・巨大な本文。`serve` の定期確認は `clock` を進めて確かめ（NFR-TEST-7）、確認が失敗しても `serve` が応答し続けること、`host_status.update` の各状態（`pending`・`disabled`・結果）を通す |
| NFR-TEST-15 | 次の版を決める処理（`.github/scripts/plan-release.sh`）は表駆動の `bash` テストで確かめる：タグなし → `v0.1.0`、最新 `v0.1.9` → `v0.1.10`（数として比較する）、手で打った `v1.0.0` の次は `v1.0.1`、プレリリース形・`v` 無し・`vX.Y` の拒否、main の先頭でないコミット、既に `v*` タグがあるコミット、手で打ったタグが既存の最大以下、を通す。ワークフロー全体は main に入れてからの最初の CI 成功で確かめる（PR 上では `workflow_run` が動かないため、結果は報告に明記する） |
| NFR-TEST-16 | 自己更新は、実際の GitHub にも実際の `~/bin` にも触れずに確かめる（`httptest` の偽の配信元、`HOME` を一時ディレクトリに差し替え。パスは `$HOME` から決める）：成功（入れ替え・`.old`・マーカー・終了の要求）、`SHA256SUMS` の不一致・行なし・行が複数・形式不正・空のバイナリ、404（`asset_missing`）、サイズ超過、許可されないホストへのリダイレクト、`os.Executable()` が置き場と違う・シンボリックリンク、ダウングレード・同じ版、`update_auto = false`・`update_check = false`、`blocked`（`update-failed` の版以下）、各ステップ（書き込み・リンク・マーカー・rename）の失敗で本体が元のまま残ること、`SIGTERM` での中断と一時ファイルの掃除。試運転は `boots` の 1・2・3 回目、60 秒（`clock`）での確定、`to` が自分の版でないマーカーの掃除、`.old` が無いときの戻し失敗を通す。`working` のペインがあっても待たずに入れ替えることを確かめる。実際の systemd による再起動と戻し（新バイナリの起動失敗）は CI で再現できないので、実機で確認し、未確認なら報告に明記する（NFR-TEST-10 と同じ扱い） |
| NFR-TEST-17 | レポートに足した値（FR-REP-10〜18）は、実際の `omp` にも実際の `/proc` にも依らずに確かめる：録った `omp usage --json`・`omp update --check` の出力（メール・`accountId` を除いた形）と偽の実行ファイルを使い、5 アカウント・5 時間枠が無いアカウント・`unit: usd`・`exhausted`・`accountsWithoutUsage`・壊れた JSON・打ち切り・`not_found`・`disabled`・`pending`・`stale`、CPU の 1 回目（取得できず）と 2 回目、スワップ無し、`statfs` 失敗、`expired`・`expiring_soon`・`unknown` の要対応への入り方を通す。呼び出す引数が固定の 2 つだけであること、出力にメール・`accountId` が出ないことも確かめる。同じスナップショットを固定して `ja`・`en`・`json` を描画し、収集器の結果が途中で変わっても出力が 1 文字も変わらないこと（FR-REP-7・10）をゴールデンファイルで確かめる。実際の `omp` に対する確認（新しい版があるときの出力の文言を含む）は実機で行い、未確認なら報告に明記する |
| NFR-TEST-18 | `make install`（`scripts/install.sh`）は、実際の GitHub にも systemd にも実際の `HOME` にも触れずに、`bash` のテスト（`scripts/install_test.sh`）で確かめる（`curl`・`systemctl`・`loginctl`・`uname` を PATH の先頭の偽物に、`HOME` をケースごとの一時ディレクトリに差し替える）：新規（設定なし → 有効にするだけ・案内して終了コード 0 ／ 設定あり → `enable --now`）、もう一度流しても同じ（バイナリの inode・unit・`daemon-reload`・`enable-linger` が変わらない）、新しい版への入れ替え（再起動しない）、入っている版が最新以上なら置き換えない、ハッシュ不一致・`SHA256SUMS` の行なし／複数行・版の不一致・アセット無し・最新の版の形が違う（どれも何も置かない。CRLF・`*` 付きは通る）、配置先がシンボリックリンク、unit がリンクや別内容のとき実ファイルで書き直す、非対応の arch、`active` にならないとき失敗、リンガリングがすでに `yes`。CI の `ci.yml` と `make check` で動かす。実際の systemd での `enable --now`・linger は CI で再現できないので、実機で確認し、未確認なら報告に明記する（NFR-TEST-10 と同じ扱い） |
| NFR-TEST-19 | webhook（FR-STATE）は、実際の受け手にも実際の外部通信にも出ずに確かめる（`httptest` の受け手、`HOME` を一時ディレクトリに差し替え）：ペインが `asking` になると `pane.asking` が 1 件だけ届き同じ回では重ならず次の `asking` では別の `event_id` で届く（再起動・tmux の再起動・ペインの消失をまたいでも、送り先の無いセッションは作らない。本文・ログ・台帳に `url`・`secret`・`token` が出ない）・working → idle とレポート作成で POST が 1 回だけ届き同じ回で重ならない・次の回は別の `event_id`・1 件送ったあとに最終報告が書き直されたら（`working` を見る前に書き直し済みでも）次の回で 2 件目が 1 回だけ届き、書き直していなければ `working` と `idle` を行き来しても届かない（再起動をまたいでも。`report_sent` が無い台帳・パスが違う台帳・`shell` で回を捨てたあとは、次の `working` を見たときの最終報告が基準。FR-STATE-1。Issue #115）・`idle` のあとにレポートが書かれる順・前の回の残りのレポートでは送らない・`asking`／`unknown` をはさむ回・`shell` やペインの消失で回を捨てる・再起動（台帳の読み直し）で送り終えた件・諦めた件・`done` の回を送り直さない・待ち中の再起動の引き継ぎ・再送中の件が `working` に戻ったあとの再起動でも同じ `event_id`・同じ本文で届き、新しい回は別の `event_id` で届く（outbox）・ペインのメモが変わっても本文は同じ・tmux の起動時刻が変わったらペインの回だけ捨てて件は残す・ペインが 1 回の欠けでは回を捨てず 2 回続けて無ければ捨てる・最終報告のパスが回の途中で変わったら基準を取り直す・受理を確かめられず、モデルの呼び出しの行が 10 分以上（数時間）出ない長いコマンドのあとに最終報告が書かれて番が終わったら `pane.idle_report` が 1 回だけ届く（その間は `working` と読み、見張りの途中で `serve` を 1 度・2 度再起動しても 1 回だけ届く。見張りは台帳の `watch` から引き継ぐ。`watch` を持たない古い台帳（版 2）も読める。tmux の再起動・ペインの消失・別のプロセスになったときは見張りを捨てる。受理を確かめられず実際にも作業していない（会話の記録が無い・番が終わっている・Enter より前の記録だけ）ペインは `working` にせず送らない。最終報告が書かれていなければ送らない。omp のセッションの記録は、ツールの実行中・結果待ち・指示の直後を番の途中、最終の応答・中断・失敗を番の終わりと読み、助言役・サブエージェントの記録・巨大な 1 行をまたぐ場合も正しく読む。FR-STATE-12）・画面もログも 10 分より長く止まったあとに作業が戻り最終報告が書き直されたら 2 件目が 1 回だけ届く（書き直しが無ければ届かない。ログを読む間隔・見張るペイン数の上限、見張りをやめる条件（画面の working・asking／shell／ペインの消失／pid の変更／次の指示の受理）も確かめる。FR-STATE-12・Issue #115）・送った回数を再起動をまたいで共有する・版 1 や壊れた台帳は空から始める・署名と `Authorization` のヘッダー・設定しないときはヘッダーを付けない。失敗は 503・404・リダイレクト・接続不能を通し、再送の回数と倍々の間隔（上限つき）・成功でそこで止まる・上限のあとに送り直さない・終了での中断を失敗にしない・ログに残ることを確かめる（待ちは `Sleep` の差し替えで、固定時間の `sleep` を使わない。NFR-TEST-7）。`url` 未設定では受け手に何も届かず、台帳もログも作られないこと、`url`・`secret`・`token` の値がログ・台帳・エラー文・`fmt`／`slog`／JSON の出力に出ないことを、成功・失敗・接続不能の経路ごとに確かめる。設定の検証（スキーム・ユーザー情報・回数・間隔・未知のキー）は表駆動。実 tmux の専用ソケットと擬似エージェントで `App` を動かす通しのテストも行う。実際の Grok Bot の webhook への送信は CI で再現できないので、実機で確認し、未確認なら報告に明記する（NFR-TEST-10 と同じ扱い） `done` のあと `idle` のまま最終報告が書き直されたとき：15 秒変わらなければ新しい `event_id` で 1 回・更新なし・書き込み中・`idle` が途切れた間は送らない（FR-STATE-2。Issue #191）、回の遷移のログが最終報告の更新時刻・サイズだけで出る（送り先の無いセッションは出ない）、セッションごとの送り先（FR-STATE-8）：実 tmux の 2 セッションが別々の受け手へ 1 回ずつ届き重ならない・表の無いセッションは `[webhook]` へ・どちらも無いセッションは送らない・`[webhook]` だけの設定がそのまま動く（後方互換）・`sessions` にない名前は起動拒否・セッションごとの値がログ・台帳・エラー文に出ない |
| NFR-TEST-20 | `tokens.toml` のロック（NFR-AVL-11）と `report_dir` の検査（NFR-SEC-14・20）は、実際のホームにも実際の `/tmp/swarm-console` の他のフォルダにも触れずに確かめる（`HOME`・`tokens.toml` は一時ディレクトリ、`report_dir` は `/tmp/swarm-console` の下のテスト専用フォルダでテストの終了時に消す）：（ロック）別プロセスから同時に `token add`・`token revoke` を流しても全員の追記と `revoked_at` が残る・ロックを他の fd が持つ間は待つ・ロックを取れなければ書かない・ロックファイルが 600・`token list` がロックファイルを作らない。（`report_dir`）`/tmp/swarm-console` の外（`/etc/x`・`~`・`/`・`..` で外へ出るもの・`/tmp/swarm-console` 自身・リンクで外へ出るもの）を `config.Load` が拒否し、既定と `/tmp/swarm-console` の下は通る・他人所有・リンク・親が他人に書ける（0777）は起動拒否・0750 は 0700 に直る・親が 0775 で gid == uid なら通り gid != uid なら拒否する（uid と gid は引数で差し替えて、テストを動かす環境の gid に依らず確かめる） |
| NFR-TEST-21 | 順番待ちの自動消化・再送・再起動（FR-DIS-16〜19）は、実際の tmux にも外部通信にも出ずに確かめる（`internal/queue/queuetest` の偽の `Registry`・`SendFunc`・`CloseFunc` と、偽の時計）：ペインが空いたら待ちが先頭から 1 ペイン 1 件ずつ自動で流れ、空きが増えたら次が流れる・起動時に永続化された待ちを流す・待ちの変化（予約が解けた）でも流れる・停止で goroutine が残らず停止後は流さない・同時の `ClaimNext` でも 1 ペインに 1 件・`accepted: false` で閉じて 1 回だけ再送し受理されれば作業中（`queue.started` は増えない）・再送も失敗なら `failed` でペインが空きに戻り次の待ちが流れる（並べ直さない）・閉じられなければ再送せず `failed`（`close_failed`）・閉じようとして作業中なら受理として扱う・再送の回数が再起動をまたいで戻らない（閉じる最中に保存済みであること）・送り始めた印を保存できなければ送らず `waiting` に戻す・再起動時の `starting`（送り始めていなければ `waiting`、作業中（`working`・`asking`・`stalled`）なら受理済みで重複の鍵が残る、`idle`・`shell`・`unknown`・ペインなしなら `failed: interrupted` で次の待ちが流れ、二度目の整理は何もしない）。webhook は `httptest` の受け手で、`queue.started`・`queue.failed` が `pane.idle_report` と同じ署名・`Authorization` で届き、本文が決まった項目だけ（`comment`・トークン・鍵が出ない）・再送と再起動のあとも 1 バイトも同じ本文と署名・同じイベントで項目が増えない・送り先の無いセッションは何も作らない。実 tmux の専用ソケットと擬似エージェントで `App` を動かす通しのテストでは、前回から残った待ちが起動時に空きペインへ流れる（webhook なしでも。ログに `queue.started`）・webhook ありなら `queue.started` が 1 件届き、ログ・台帳に秘密が出ない。固定時間の `sleep` を使わず、チャネル・上限つきの条件待ちで待つ（NFR-TEST-7） |
| NFR-TEST-22 | 完了したペインの自動クローズ（FR-DIS-20〜22。Issue #180）は、実 tmux にも外部通信にも出ずに確かめる（`internal/queue/closetest` の偽の `Registry`・偽の `ProbeAdapter`（ジョブ）・偽の時計・偽の `CloseFunc`。最終報告と `archive/` は一時ディレクトリの実ファイル、更新時刻は `os.Chtimes` で偽の時計に合わせる。待つ必要のある確認はチャネル・`testutil.Eventually`（固定の `sleep` は使わない））：状態: 完了・受理後の最終報告・入力待ち 2 回（15 秒ちょうどの境界）・ジョブ行無しで、控え → メモ → `pane_close` の順で閉じ、`pane.idle_report` が 1 件（`closed: true`・控えのパス）。待つ条件（最終報告が無い・受理以前・リンク・ディレクトリ・ジョブ行・`asking`・`stalled`・`unknown`・`working`・15 秒に 1 秒足りない）では閉じず通知もせず、直すと閉じる。判断待ち・失敗・状態行無し・ほかの値・要点無しは閉じず、`closed: false` の通知が 1 件だけ。控え・メモの控え・close の失敗は閉じず試し直さず、`closed: false` と理由。`dispatch_task` の `autoclose: false`・`[autoclose]` の除外・受理していないペイン・別のペインは閉じない。手で流した `dispatch` の受理は対象にならず、閉じない（`TestAutoCloseIgnoresManualDispatch`。Issue #180 の追加。P-132）。webhook は対象のペインの件を作らない（`internal/webhook/webhooktests`）。`pane_close` の呼び直し・同時の 2 本は、どちらも `note_archived: true`（`internal/pane/closenotetest`）。`dispatch` の制限と受理の経路の印（FR-DIS-23）：`autoclose` を渡すと `invalid_args` で何も送らない（`TestDispatchRejectsAutoclose`）、`[ops] manual_dispatch_clients` にないクライアントは引数の検証より前に `manual_dispatch_forbidden` で断り何も送らない・メモも書かない、`[]` はだれにも許さず `dispatch_task` は呼べる（`TestManualDispatchClients`）、`dispatch_task` の受理でメモに `accepted_via: task`・`dispatch` では `manual` で `note_set` では書けない（`TestAutoCloseArgument`・`internal/notes` の `TestMarkAccepted`）、`[ops]` の形の検査（`internal/config/dispatchtests`）、キーが無いときの起動時 WARN（`internal/app` の `TestNewWarnsWhenManualDispatchIsOpen`）、webhook の `pane.idle_report` の `note.accepted_via`（`internal/webhook/webhooktests`） |
| NFR-TEST-23 | 同じ repo のスイープを 1 本ずつ流す待ち・追い越しの例外・`front`・`queue_move_front`・`pr-batch`・`merge-sweep`・`pr-flow`（`--merge` なしではマージ禁止のまま。FR-DIS-30）・`refine-sweep`・`plugin_dir`・`sweep_status`（FR-DIS-24〜30。Issue #199〜#203・#216・#224）は、実 tmux にも外部通信にも出ずに確かめる（`internal/queue/queuetest` の偽の `Registry`・偽の時計、`internal/sweepstatus` の一時フォルダの `.sweep/` と一時リポジトリ、`internal/safety` の一時フォルダの plugin）。固定時間の待ちは使わない |

## 改訂履歴

| 版 | 日付 | 変更内容 | 変更理由 |
|----|------|---------|---------|
| 1.0 | 2026-10-31 | 新規作成 | 初版 |
| 1.1 | 2026-11-01 | NFR-OPS-2 に `setup` を追加、NFR-OPS-8・9、NFR-TEST-12・13 を追加 | Issue #5 |
| 1.2 | 2026-11-01 | NFR-SEC-15・NFR-AVL-9・NFR-OPS-10・NFR-TEST-14 を追加、NFR-OPS-2 に `version --check` を追加 | Issue #7 |
| 1.3 | 2026-11-01 | 更新の方式を自己更新で確定：NFR-SEC-14・15 を改訂し NFR-SEC-16・NFR-AVL-10・NFR-TEST-16 を追加、NFR-AVL-8・9、NFR-OPS-1・10 を自己更新に合わせて改訂 | Issue #7（自己更新で確定） |
| 1.4 | 2026-11-01 | NFR-TEST-11 を自動タグ付きリリースに更新、NFR-TEST-15・NFR-OPS-11 を追加、NFR-AVL-8 を更新 | Issue #8 |
| 1.5 | 2026-11-01 | NFR-TEST-11 の成果物をアセット名 `swarm-console_vX.Y.Z_linux_amd64`・`SHA256SUMS` に、NFR-AVL-8 を自己更新（Issue #7）に合わせて更新 | Issue #8（Issue #7 の自己更新で確定） |
| 1.6 | 2026-11-01 | NFR-SEC-7 に引数固定の 2 コマンド（`omp usage --json`・`omp update --check`）の例外を追加、NFR-OPS-12・NFR-TEST-17 を追加 | Issue #21・#24（レポートの値） |
| 1.7 | 2026-11-01 | NFR-OPS-13・NFR-TEST-18（`make install`）を追加 | Issue #18 |
| 1.8 | 2026-11-02 | NFR-PERF-4：`pane_close` の応答時間の上限を、`shell` に戻るまでの待ちと画面確認の待ちの 2 つの `accept_timeout` を含む形にし、最初の待ちを超えたときは `exit_timeout`（`ok: false` ではない）と明記 | Issue #30 |
| 1.9 | 2026-11-02 | NFR-SEC-8：拒否するパスの設定を `denied_paths`（既定は `~/dotfiles` だけ。P-29）と明記し、存在しない「オーナーの checkout の一覧」設定を示す書き方をやめた。実装・設定の挙動は変えない | Issue #46 |
| 1.10 | 2026-11-02 | NFR-TEST-8 の CI のステップ一覧に linterly・release plan test・install script test を追加（`ci.yml` に合わせた） | Issue #41 |
| 1.11 | 2026-11-02 | NFR-SEC-1：tailnet の IP は 48120 以外のポートを起動拒否にし、ループバックだけどのポートでもよいと明記（P-73）。NFR-SEC-7：許可サブコマンドに `delete-buffer`（自分が作った一意名のバッファの後始末だけ）を追加（P-71）。NFR-PERF-3：「よくある入力での目標」と明記し、前提と単位（バイト）を書いた（P-74。実装は変えない） | Issue #72・#57・#71 |
| 1.12 | 2026-11-02 | NFR-SEC-3：トークンに触れる tmux セッション（許可セッション）を付けられ、許可外は `session_forbidden`。NFR-SEC-12：監査ログに任意の `session` を足した（FR-SESS） | セッション分割運用（許可セッションの分離） |
| 1.13 | 2026-11-03 | NFR-SEC-12：`file_get` のパスとサイズを監査ログに足し、ファイルの中身は残さないと明記。NFR-SEC-17（`file_get` の許可リスト・秘密・上限）を追加 | Issue #82 |
| 1.14 | 2026-11-04 | NFR-SEC-17：ペインの `cwd` が `/` やホームそのものなら、その `cwd` は `file_get` の許可に入れないと追記（P-91） | Issue #82 |
| 1.15 | 2026-11-04 | NFR-SEC-17：宛先が存在しないリンク・循環でも外のパスの存在を判別させない、先頭 12 バイトで種類を見分けて違えば残りを読まない、Linux の `/proc/self/fd` が必須（読めなければ `internal`）、同時実行は制限しないと追記 | Issue #82（PR #84 の独立レビューの指摘） |
| 1.16 | 2026-11-04 | NFR-OPS-2：CLI に `token list`・`pair`（FR-PAIR）を追加。`pair` は平文のトークンを標準出力に出すので、履歴・ログ・チャットに貼らないことを `--help` と README に明記（NFR-SEC-5 のまま。トークンは標準エラーにもログにも出さない） | Issue #83 |
| 1.17 | 2026-11-08 | NFR-SEC-12：`dir_list` の対象パスを監査ログに残すと追記（サイズは持たない） | Issue #90 |
| 1.18 | 2026-11-16 | NFR-SEC-18（webhook の送信先・秘密の値・本文）と NFR-TEST-19 を追加。NFR-SEC-14・15 の範囲・内容は変えない | Issue #93 |
| 1.19 | 2026-11-16 | NFR-SEC-18・NFR-TEST-19：セッションごとの送り先（FR-STATE-8）に広げる。セッションごとの `url`・`secret`・`token` も値を出さない。2 つのセッションが別々の `httptest` の受け手に 1 回ずつ届くこと、`[webhook]` だけの設定が今までどおり動くことを確かめる | Issue #95 |
| 1.20 | 2026-11-16 | NFR-PERF-4：メニューを閉じる待ちと受理確認の待ちは 1 つの期限を分け合う。NFR-SEC-9：クライアントが送れる Esc は `send_escape` だけ（サーバーが内部で送る Esc は別。P-100） | Issue #99 |
| 1.21 | 2026-11-17 | NFR-PERF-4：Enter の送り直し（Enter から 2 秒たっても `idle` なら、期限の中で 2 秒おき。P-101）は 1 秒 + `accept_timeout` の上限を変えない | Issue #101 |
| 1.22 | 2026-11-17 | NFR-PERF-4：`dispatch` が omp を起動した直後の受理確認の待ちは `start_timeout`（既定 30 秒）まで（起動の待ちとは別。P-102） | Issue #103 |
| 1.23 | 2026-11-19 | NFR-SEC-18・NFR-TEST-19：webhook に `pane.asking`（FR-STATE-9〜11）を加える。`pane.asking` の本文・ログ・台帳にも `url`・`secret`・`token` が出ない。NFR-SEC-14・15 の範囲・内容は変えない | Issue #111 |
| 1.24 | 2026-11-20 | NFR-TEST-19：webhook の確かめる項目に、1 件送ったあとに最終報告が書き直された次の回で 2 件目が 1 回届くこと・書き直していなければ届かないこと（FR-STATE-1。Issue #115）を加える。ほかの項目は変えない | Issue #115 |
| 1.25 | 2026-11-20 | NFR-TEST-19：webhook の確かめる項目に、画面もログも 10 分より長く止まったあとの作業で最終報告が書き直されたら 2 件目が 1 回届くこと・書き直していなければ届かないこと・見張りの間隔と上限・やめる条件（FR-STATE-12。Issue #115）を加える。ほかの項目は変えない | Issue #115 |
| 1.26 | 2026-11-20 | NFR-TEST-19：webhook の確かめる項目に、受理を確かめられず、モデルの呼び出しの行が 10 分以上出ない長いコマンドのあとで最終報告が書かれたら 1 回届くこと・見張りの途中でサーバーを再起動しても 1 回届くこと・実際に作業していないペインを `working` にしないこと・`watch` を持たない古い台帳を読めること（FR-STATE-12。Issue #118）を加える。ほかの項目は変えない | Issue #118 |
| 1.27 | 2026-11-20 | NFR-PERF-4a：作業中（`working`・`stalled`）のペインへの `send_text` の応答時間に、反応を待つ分（既定で最大 30 秒）を足す。`idle` のペインへの送信と `dispatch` は変えない（FR-O2。Issue #120） | Issue #120 |
| 1.28 | 2026-11-21 | NFR-SEC-19：起動時の `model`・`thinking` の検査と、起動行をログに残さないことを追加 | Issue #124 |
| 1.29 | 2026-11-22 | NFR-OPS-8：`setup` が書くファイルに、`tokens.toml` のロックファイル `tokens.toml.lock`（発行時に作る。権限 600・中身なし）を加える。ほかは変えない | Issue #141 |
| 1.30 | 2026-11-22 | NFR-SEC-14：`report_dir` も `/tmp/swarm-console` の下だけと明記（Issue #136）。NFR-SEC-20（`report_dir` の起動時検査。親フォルダのグループ書き込みは gid == uid のときだけ許す。Issue #128・#137・#143）、NFR-AVL-11（`tokens.toml` のプロセス間ロック。Issue #127・#138）、NFR-TEST-20（両方の確かめ方）を追加（Issue #144） | Issue #136・#143・#144 |
| 1.31 | 2026-11-28 | NFR-OPS-10：`update_check_interval` の既定を `24h` から `6h` にした変更（1f45e3a）を改訂履歴に補う（`1h` 以上は同じ）。本文は変えない | Issue #79（記録の補完は Issue #163） |
| 1.32 | 2026-11-29 | NFR-SEC-18：「レポートの中身は含めない」を「全文は送らない。許可した要点オブジェクト（`summary`。`## 要点` ブロックの 4 項目だけ・各 1,000 字まで）だけ送る」に改訂（要点は件を作るとき 1 回だけ `O_NOFOLLOW` で読み、台帳に固定する。GitHub には問い合わせない） | Issue #176 |
| 1.33 | 2026-11-29 | NFR-AVL-3：順番待ち `queue.json` もメモと同じ書き込み方式・退避にする。NFR-SEC-7（サーバーは `git` を実行しない。`dispatch_task` も worktree・ディレクトリを作らない）と NFR-SEC-14（書き込み先は `~/.local/share/swarm-console` の下）の範囲・内容は変えない | Issue #177 |
| 1.34 | 2026-11-29 | NFR-SEC-18：webhook に `queue.started`・`queue.failed`（FR-STATE-14・15）を加え、本文は `queue_id`・位置・`repo`・`skill`・`issues` か `pr`・`title`・理由コード・時刻だけで `comment`・`task`・`note`・最終報告・`head`・`cwd` は載せないと明記（「レポートの全文は送らない」の原則は変えない）。NFR-TEST-21（順番待ちの自動消化・再送・再起動・イベントの確かめ方）を追加 | Issue #177 |
| 1.35 | 2026-11-29 | NFR-SEC-18：webhook に `queue.closed`（FR-STATE-16）を加え、本文は `queue.started` の項目から `reason` を除き、控えの**パスだけ**（`report_archive`・`note_archive`）を足したもので、最終報告・メモの全文・中身は送らないと明記（原則は変えない）。NFR-SEC-14：自動クローズが書くのは `report_dir/archive/` の下だけ（範囲は変えない）。NFR-TEST-22（自動クローズの 4 条件・境界・控え・失敗・対象外の確かめ方）を追加 | Issue #177 |
| 1.36 | 2026-12-03 | NFR-SEC-18：`queue.closed` をやめ、自動クローズの判定は `pane.idle_report`（FR-STATE-16）に載せる（最終報告の本文は載せない）。NFR-TEST-22：Issue #180 の閉じる条件・通知・`autoclose`・除外・`note_archived` の呼び直しに合わせた |
| 1.37 | 2026-12-04 | NFR-TEST-22：手で流した `dispatch` は自動クローズしない・`dispatch` の `autoclose` 拒否・`[ops] manual_dispatch_clients`・`accepted_via` のテストを足す（FR-DIS-23。Issue #180 の追加） | Issue #180 |
| 1.38 | 2026-12-07 | NFR-PERF-4：`pane_close` の 2 つの待ちの上限を `accept_timeout` と `start_timeout` の長いほうにする（P-135） | Issue #187 |
| 1.39 | 2026-12-07 | NFR-TEST-19：`done` のあと `idle` のまま書き直された最終報告の再送（15 秒の確認）と、回の遷移のログの確かめを足す |
| 1.40 | 2026-12-12 | NFR-SEC-7：`sweep_status` が実行する `git rev-parse --git-common-dir`（読み取りだけの 1 コマンド）を例外に足す。NFR-SEC-21（`plugin_dir` の検査と `.sweep/` の読み取りの範囲）・NFR-TEST-23（スイープの待ち・`front`・`plugin_dir`・`sweep_status` の確かめ）を追加 | Issue #199〜#203 |
| 1.41 | 2026-12-15 | NFR-TEST-23：`merge-sweep` を確かめの対象に足す（FR-DIS-29。Issue #216） | Issue #216 |
| 1.42 | 2026-12-17 | NFR-TEST-23：`pr-flow` を確かめの対象に足す（FR-DIS-30。Issue #224） | Issue #224 |
| 1.43 | 2027-01-01 | §1：`list-panes` の一時的な失敗は 3 回まで呼ぶ（P-153） | Issue #260 |
| 1.44 | 2027-01-01 | NFR-PERF-4：画面が読めないときの 3 秒の読み直しと、入力欄を片付ける待ちを追加 | Issue #258・#259 の独立レビューの指摘 |
| 1.45 | 2027-01-02 | NFR-OPS-2・NFR-AVL-11 に `token set-notify` を追加 | Issue #198 |
