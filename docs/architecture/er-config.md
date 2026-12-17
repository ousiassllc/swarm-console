# ER / データモデル：config.toml・profiles.toml・最終報告・自己更新のファイル

[ER / データモデル](er.md) の続き。§5 config.toml、§6 profiles.toml、§7 最終報告ファイル、§8 自己更新のファイル、§9 webhook の台帳を定める。

改訂履歴は [ER / データモデル（本書）](er.md#改訂履歴) にまとめてある。

## 5. config.toml

```mermaid
erDiagram
    CONFIG ||--o{ SESSION : "sessions"
    CONFIG ||--o{ PANE_NAME : "pane_names"
    CONFIG ||--o{ AGENT_CONFIG : "agents"

    CONFIG {
        string listen_addr PK "tailnet IP:48120 かループバック（必須）"
        string tmux_socket "tmux -L のソケット名"
        array sessions "既定 [0]"
        string default_session
        string default_lang "ja | en"
        duration poll_interval "5s"
        duration snapshot_ttl "2s"
        duration stalled_after "15m"
        duration layout_warning_ttl "10m"
        duration accept_timeout "10s"
        duration start_timeout "30s"
        duration lock_timeout "60s"
        string title_prefix "agent: "
        array allowed_roots
        array denied_paths
        array file_roots
        array file_get_roots "file_get が読んでよい根の追加分（既定は空）"
        int file_get_max_bytes "20971520（20 MiB。1〜104857600）"
        array plugin_dir_roots "dispatch_task の plugin_dir を置いてよい根（既定 [~/.nefos-base/skills/]）"
        array disk_mounts "host_status が見るマウント"
        string report_dir
        bool update_check "true"
        duration update_check_interval "6h（1h 以上）"
        bool usage_check "true"
        duration usage_interval "5m（1m 以上）"
        bool update_auto "true"
        table webhook "[webhook] と [webhook.sessions.名前]（FR-STATE-4・8）。送り先が無ければオフ（既定）"
        table autoclose "[autoclose] exclude_sessions・exclude_panes（Issue #180）。自動クローズの対象から外す。既定は空"
        table ops "[ops] manual_dispatch_clients（Issue #180）。dispatch（手動の投入）を呼べるクライアントの name の配列。キーが無ければ全員に許す。autoclose_hold_limit：置いた通知を決めるまで待つ上限（既定 5m）"
    }
    SESSION {
        string name
    }
    PANE_NAME {
        string target PK "session:window.pane_index"
        string name "^[A-Za-z][A-Za-z0-9_-]*$"
    }
    AGENT_CONFIG {
        string name PK "omp | claude | codex"
        string command "起動コマンド"
        string exit_command "終了コマンド"
        array process_match "プロセス名・引数の正規表現"
        string working_re "作業中の目印"
        string ask_re "質問カードの判定"
        string idle_re "入力待ちの目印"
        string spinner_chars
        string status_line_re "ステータス行の目印"
        string border_re "枠線の目印"
        string auth_file "認証ファイルのパス"
    }
```

| 検証 | 内容 |
|------|------|
| `listen_addr` | 必須。`0.0.0.0`・`::`・ホスト名ワイルドカードは拒否。tailnet の範囲（**ポートは 48120 だけ**。`100.64.0.1:8080`・`[fd7a:115c:a1e0::1]:1` などは拒否）またはループバック（どのポートでも可。ポート 0 も可）のみ（P-01・P-73）。ゾーン付き IPv6（`fe80::1%eth0` など）は拒否 |
| `tmux_socket` | 省略（既定のソケット）か `^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$`（英数字で始まり 64 字まで） |
| `sessions` | 1 つ以上。重複なし。名前は空（空白だけを含む）・`.`・`:`・制御文字を含まない（tmux が `.`・`:` を `_` に置き換えて一致しなくなるため）。`default_session` は `sessions` のどれか。トークンの `allowed_sessions`（ER §3）は `sessions` の部分集合で、ツールが触れるセッションは両方の共通部分。`default_session` は位置の接頭辞を省略するセッションを決めるだけで、ツールの許可・`session` の既定には使わない（FR-SESS-12・P-87） |
| `default_lang` | 省略（`ja`）か `"ja"`・`"en"`。それ以外は起動拒否 |
| `pane_names` | キーは `<セッション>:<ウィンドウ>.<ペイン番号>`（`^(.+):([0-9]+)\.([0-9]+)$`）の形で、セッションは `sessions` のどれか（FR-POS-5）。名前は `^[A-Za-z][A-Za-z0-9_-]*$`（英字始まりなので tmux のペイン ID の `%` 始まりとは重ならない）で、自動名（`T1`・`B2`・`R12` など）と衝突せず、名前どうしも大文字小文字を区別せず重ならない。どれかに反したら起動拒否 |
| `allowed_roots` | 1 つ以上（空配列は起動拒否）。書かなければ既定を使う。`pane_start`・`dispatch` の `cwd` を許す根で、`dir_list`（`/ops` のみ。`cwd` に選べるディレクトリの一覧）が一覧する範囲と、`path` を省略したときに返す一覧そのものにも使う（`denied_paths` と合わせて `cwd` の判定と共通） |
| `allowed_roots`・`file_roots`・`file_get_roots`・`plugin_dir_roots`・`denied_paths`・`disk_mounts`・`report_dir` | 絶対パス（空文字・制御文字を含むもの・相対パスは不可）。`~` は `~` 単体（ホームそのもの）か `~/…` の形だけで、`~user` のような他ユーザー形式は不可。`~` は展開。`report_dir` は 1 つの文字列で、省略か空文字なら既定（`/tmp/swarm-console/reports`）。`report_dir` は `/tmp/swarm-console` の**下**のフォルダだけ（NFR-SEC-14。`/tmp/swarm-console` 自身・外のパス・`..` やシンボリックリンクで外へ出るパスは `config.Load` が拒否。P-123）。`allowed_roots`・`file_roots`・`file_get_roots`・`denied_paths` の比較は `filepath.Clean` ＋ シンボリックリンク解決後。`denied_paths` は一致または配下を拒否（`cwd`・`file`・`file_get` と `dir_list` の `path`） |
| `report_dir` の検査 | 起動時に `report_dir` を作ったあと、次を検査する（NFR-SEC-20）。違えば起動拒否（エラーに原因のフォルダのパスを出す）。権限だけが 0700 でなければ 0700 に直す（エージェントが `mkdir -p` しただけの 0755 などで起動不能にしないため）。<br>・`report_dir` 自身：フォルダであること・シンボリックリンクでないこと・持ち主が自分の uid であること。<br>・親フォルダ（`report_dir` の実パスから根へ向かって、root 所有のフォルダ（`/`・`/home`・`/tmp` など）に届くまで。それより上は見ない）：持ち主が自分の uid か root であること。グループ／その他が書ける権限があるときは、sticky ビット付き（`/tmp` 相当）のときだけ許す。ただしグループが自分の uid と同じ自分専用グループ（gid == uid。UPG）の親は、グループ書き込み（0775 など）を許す（その他書き込みは従来どおり拒否）。gid が uid と違う 0775 の親（共有グループかもしれない）は拒否し、エラーに直し方（`chmod g-w <フォルダ>`）を出す（P-122）。祖先にシンボリックリンクがあるのは拒否しない（macOS の `/tmp` → `/private/tmp` など）が、先に解決した実パスの祖先を検査する。<br>既定が `/tmp` 下の予測できるパスなので、他人が先に作った・リンクにした・あとから差し替えられるフォルダは使わない（P-122）。検査は起動時の 1 回だけ |
| `denied_paths` の既定 | 既定は `["~/dotfiles"]`。`config.toml` に書いたら既定と**入れ替わる**（足されない。書き方の例は [環境構築](../environment/setup.md#ローカルで動かす)）。P-29 |
| 期間 | `time.ParseDuration` 形式。`poll_interval` ≥ 1s、`snapshot_ttl` ≥ 100ms、`update_check_interval` ≥ 1h、`usage_interval` ≥ 1m。`stalled_after`・`layout_warning_ttl`・`accept_timeout`・`start_timeout`・`lock_timeout` は 0 より大きい期間（下限は決めていない） |
| `title_prefix` | 改行・制御文字を含まない 1 行 |
| `update_check` | bool。省略は `true`。`false` なら `serve` は GitHub へ確認しに行かない（`version --check` の手動確認は動く。FR-UPD） |
| `update_auto` | bool。省略は `true`。`false` なら自己更新だけ止まる（確認と `host_status` は続く）。`update_check = false` のときは無視される（確認も更新もしない。FR-UPD-19） |
| `usage_check` | bool。省略は `true`。`false` なら `serve` は `omp usage --json` を実行せず、使用状況は `disabled`（FR-REP-12） |
| `usage_interval` | 期間。省略は `5m`、`1m` 以上。使用状況の取得の間隔。前の実行が終わるまで次を始めない |
| `file_get_roots` | 絶対パスの配列。省略は空（追加の根なし）。`file_get` の許可リストは、触れるセッションのペインの `cwd`・`report_dir` と、このキーの根の和（P-91）。ペインの `cwd` が `/` やホームそのもの（実パスで一致）のときは、その `cwd` だけを和から除く。このキーと `report_dir` に書いたものは `/` やホームでもそのまま許可する。`file_roots` とは別（`send_text` の `file` には効かない） |
| `plugin_dir_roots` | 絶対パスの配列（`~/…` は展開し、シンボリックリンクを解決する。重複は 1 つにする）。省略は `["~/.nefos-base/skills/"]`（書いたら入れ替え）。`dispatch_task` の `plugin_dir`（Claude Code の plugin のフォルダ。Issue #203）は、このキーの根の下にあり、`denied_paths` の外で、`.claude-plugin/plugin.json` の `name` が `^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$` に合うものだけ受ける（それ以外は `invalid_args`、`field: plugin_dir`）。空の配列にすると `plugin_dir` はすべて断る |
| `file_get_max_bytes` | 整数（バイト）。省略は `20971520`（20 MiB）。1 以上 `104857600`（100 MiB）以下。範囲外・整数でない値は起動拒否。`file_get` が返す 1 ファイルの上限（超えたら `too_large`） |
| `agents.<name>` | `<name>` は `omp`・`claude`・`codex` だけ。書かれたキーだけ組み込みの既定を上書きする。正規表現（`working_re`・`ask_re`・`idle_re`・`status_line_re`・`border_re`・`process_match` の各要素）は起動時にコンパイルできること。`command`・`exit_command` は空文字不可で、改行・制御文字を含まない 1 行。`auth_file` は空文字不可（設定エラー）で、絶対パス（`~` 展開） |
| `webhook` | 表 `[webhook]`（FR-STATE-1〜8。既定オフ）。`url`：文字列、省略か空文字ならオフ（何も作らず何も送らない）。`https://` だけ（`http://` はループバックのアドレス（127.0.0.0/8・::1）と `localhost` だけ）で、ユーザー名・パスワードを含まない。`https` はどのホストでも受け付ける（ループバック・リンクローカル・プライベートのアドレスを指す URL は利用者の責任。NFR-SEC-18）。`secret`・`token`：文字列、省略か空ならそのヘッダー（`X-Swarm-Console-Signature`・`Authorization: Bearer`）を付けない。改行・制御文字を含まない 1 行。`max_attempts`：整数、既定 `5`、1〜10（最初の 1 回を含む）。`retry_interval`：期間、既定 `30s`、1s〜1h（最初の再送までの間隔。以後は倍々で 1h まで）。`timeout`：期間、既定 `10s`、1s〜1m（1 回の送信の上限）。違反は起動拒否で、エラー文に `url`・`secret`・`token` の値は入れない（NFR-SEC-18）。台帳は `~/.local/share/swarm-console/webhook-state.json`（600。形は §9。秘密の値は入らない） **セッションごとの送り先**（FR-STATE-8）：`[webhook.sessions."<セッション名>"]`（表の表。キーは `url`・`secret`・`token`・`max_attempts`・`retry_interval`・`timeout` で、検証も `[webhook]` と同じ）。名前は `sessions` にあるものだけ（無ければ起動拒否。エラー文は名前だけで値を出さない）。件を作る・送るときに、ペインのセッションの表があればそれ（`url` が空ならそのセッションは送らない）、無ければ `[webhook]`（`url` が空なら送らない）を使う。`max_attempts`・`retry_interval`・`timeout` は書かなければ `[webhook]` の値を受け継ぎ、`url`・`secret`・`token` は受け継がない。台帳は 1 つで、形は変わらない（`event_id` にセッション名が入るのでセッションをまたいで衝突しない） |
| `autoclose` | 表 `[autoclose]`（Issue #180 仕様 6）。`exclude_sessions`：文字列の配列（`sessions` にある名前だけ。無い名前は起動拒否）。そのセッションのペインは自動クローズしない。`exclude_panes`：`"<セッション名>:<セッション内の位置>"`（例 `"0:B3"`。固定名ならその名前。大文字小文字を区別しない）の配列。形が違う・`sessions` に無いセッション・位置に空白や制御文字があれば起動拒否。どちらも省略は空（外さない）。ペインの名前はコードに書かず、ここで外す |
| `ops` | 表 `[ops]`（Issue #180。P-132）。`manual_dispatch_clients`：文字列の配列。各要素は `tokens.toml` の `name` と同じ形（`^[a-z0-9][a-z0-9_-]{0,31}$`）で、形が違えば起動拒否（`tokens.toml` にあるかは見ない）。ここにないクライアントの `dispatch` は `manual_dispatch_forbidden` で断る。キーを書かない（既定）と全員に許し、`serve` の起動時に WARN を 1 回出す。`[]` はだれにも許さない。`dispatch_task` は設定によらず呼べる。`autoclose_hold_limit`：文字列の期間（`5m`・`90s` の形）。省略は `5m`。下限は `30s`（`30s` ちょうどは通す）で、`30s` より短い値（`0`・負の値を含む）・書式の間違いは起動拒否（エラーにキー名と値を入れる）。webhook が置いた `pane.idle_report` を自動クローズが決めるのを待つ上限で、過ぎたら置いた通知を `wait_timeout` で出す（対象には残し、閉じてよくなれば閉じる） |
| 未知のキー | 起動拒否（打ち間違いを検知する） |

### 5.1 `setup` による書き戻し

`swarm-console setup`（FR-SET）が `config.toml` に書く規則。目的は「手で書いた内容を壊さない」ことで、ファイル全体を作り直さない。設定の読み込み（`config.Load`）は変えない。

| 項目 | 規則 |
|------|------|
| 読み方 | `go-toml/v2` の `unstable.Parser` で、キー（表を含む完全なキー）ごとの値のバイト範囲と、各表のヘッダー・最後のキーの位置を取る（`Unmarshal` では位置が取れない）。値の解釈は通常の読み込み（`DisallowUnknownFields`）と別に行い、`setup` が聞かないキー（FR-SET-4）も含めて何も変えない |
| 何を書くか | 運用者が画面で値を変えたキーだけ。比較は検証・`~` 展開・Clean 後の実効値で行い、ファイルに無く既定のままのキー（例：触らなかった `denied_paths`）は書かない |
| 既にあるキーを変える | 値のバイト範囲だけを置き換える。キー・`=`・前後の空白・行末コメント・前後の行は 1 バイトも変えない |
| 複数行の配列 | 変えるなら配列全体（`[` から `]`）を 1 行の配列に置き換える。配列の中にコメントがあるときは「このキーの中のコメントは消える」と確認画面に出し、了承がなければそのキーは元のままにする |
| 無いキーを足す（最上位） | 最初の表ヘッダーの直前（その直前の空行は保つ）に `key = value` を 1 行足す。表が 1 つも無ければファイルの末尾 |
| 無いキーを足す（表の中。`[agents.omp]` など） | その表の最後のキーの次の行。表が無ければ、末尾に空行 1 つと表ヘッダー、キーを足す |
| 挿入先を決められない形 | インラインテーブルへの追加、同じ表が離れて 2 回出てくる、dotted key で別の表に分かれている、などは、何も書かずに中止し、該当キーを手で直すよう案内する（一部だけ書くことはしない） |
| 値の書き方 | 文字列は `"..."`（基本文字列）、配列は 1 行。足した行にコメントは付けない |
| 改行・末尾 | 既存ファイルの改行（LF・CRLF）と末尾の改行の有無に合わせる |
| 新規作成 | 全キーの説明と既定値をコメントで並べたひな形（`config.toml` の見本。`go:embed`）から始め、同じ規則で値を足す。ひな形は `setup` を通さなくても手で使える |
| 保存前の検査（どれか 1 つでも落ちたら何も書かない） | ① 結果を `serve` と同じ読み込み経路（`config.ParseBytes`）で読み直して通る ② 値を変えていないキーの実効値が読み込み時と同じ ③ 置き換えた範囲・足した行の外のバイト列が元と同一 |
| 競合 | 読み込み時の内容のハッシュを持ち、書く直前にファイルを読み直して違えば中止する（`serve` や手書きとの競合。上書きしない） |
| 書き込み | `store.WriteFileAtomic`（一時ファイル → fsync → rename）。既存ファイルの権限は変えない。新規は 600（「644 以下」を満たす） |
| シンボリックリンク | `config.toml` がシンボリックリンクなら書かずに中止する（rename でリンクが普通のファイルに変わる、リンク先が設定の置き場の外・`~/dotfiles` のことがあるため。NFR-SEC-14）。手で編集してもらう |
| 手書き専用のキー | 下記が手で書かれていても、`setup` は何も変えずに残す：`tmux_socket`・`default_lang`・期間のキー全部（`poll_interval`・`snapshot_ttl`・`stalled_after`・`layout_warning_ttl`・`accept_timeout`・`start_timeout`・`lock_timeout`・`update_check_interval`・`usage_interval`）・`update_check`・`update_auto`・`usage_check`・`title_prefix`・`file_roots`・`file_get_roots`・`file_get_max_bytes`・`plugin_dir_roots`・`disk_mounts`・`report_dir`・`[webhook]`・`[autoclose]`・`[ops]`・`[pane_names]`・`[agents.<name>]` の `command`・`exit_command`・`auth_file` 以外のキー |

## 6. profiles.toml

```mermaid
erDiagram
    PROFILES_FILE ||--|| COMMON : "common"
    PROFILES_FILE ||--o{ PROFILE : "profile.<name>"
    COMMON ||--o{ RULE : "rules"
    PROFILE ||--o{ RULE : "rules"

    PROFILE {
        string name PK "sweep | fix | investigate | merge | pr-batch | merge-sweep | pr-flow | pr-flow-merge（追加可）"
        bool inherit_common "既定 true。false なら共通の条件を付けない"
        array omit_common "共通の条件のうち、この profile では付けない行（文面が完全一致するもの）"
        array rules "共通の条件に足す条件（inherit_common = false ならこれだけ）"
    }
    RULE {
        string text "1 行。{report_path} が使える"
    }
```

初期値（正本 `internal/config/profiles.default.toml` と同じ。共通の条件の 8〜14 番目は Issue #208 の決まり、最後の 2 つは Issue #180 の状態行とジョブの条件）：

```toml
[common]
rules = [
  "コミットは必ず `git commit -s` で行う（cherry-pick も `-s`）。マージは `git merge --signoff`。",
  "force push・rebase・amend・squash・reset・`--no-verify` はしない。フックが落ちたら止めて報告する。",
  "リモートブランチは作業用でも消さない（削除はローカルだけ）。",
  "マージ・Issue の close・デプロイはしない。",
  "トークン・パスワードなどの秘密をコード・ログ・PR・Issue に書かない。",
  "オーナーの checkout と `~/dotfiles` には触らず、worktree で作業する。",
  "CI が緑になったら止める。",
  "pkill・killall などパターンでプロセスを止めない。止めるのは自分で起動したものだけで、PID を指定して止める。",
  "push は `git push origin HEAD:refs/heads/<ブランチ>` で行う。",
  "`core.hooksPath` を上書きしない。",
  "CI・ジョブの再実行をしない。落ちたら直すか、止めて報告する。",
  "テストを消す・skip する・期待値を緩めるだけで進めない。",
  "テスト用の HOME やプロセスを立てたら、止める前に `/proc/<pid>/environ` の HOME を確かめ、PID を指定して止める。",
  "調べるための workflow を push しない・動かさない。",
  "最終報告を {report_path} にも書く。先頭に「## 要点」ブロック（最初の項目は状態行で、`- 状態: 完了`・`- 状態: 判断待ち`・`- 状態: 失敗` のどれか 1 つをそのまま書く。続くキーは「やったこと」「結果」「悠太さんに聞きたいこと」「次の一手」。無いときは「なし」）を置き、「結果」には PR・head・CI を書く。マージしたなら、同じ「結果」にマージ SHA と親も書く。",
  "「状態: 完了」と書く前に、自分で始めたバックグラウンドのジョブ・サービスをすべて終わらせる（終わらせられないなら「状態: 判断待ち」にする）。",
]

[profile.sweep]
rules = ["PR は 1 本まで（`--single-pr`）。PR を出して CI が緑になったら止まる。"]

[profile.fix]
rules = ["PR は 1 本まで。バグの再現確認と回帰テストを含める。PR を出して CI が緑になったら止まる。"]

[profile.investigate]
rules = [
  "調査だけを行い、ファイルの変更・コミット・push・PR 作成はしない。",
  "分かったこと・根拠・残りの判断を報告する。",
]

# マージだけを頼む profile（Issue #175・#208）。共通の条件を付け、共通の「マージ・Issue の close・デプロイはしない。」と「CI が緑になったら止める。」だけ omit_common で外す。
# omit_common は共通の条件と文面が完全に一致する行を外す（一致しない行は何もしない。組み込みの文面の一致はテストで固定）。
# 必須ではない: profiles.toml に [profile.merge] が無ければ、この定義を使う。
[profile.merge]
omit_common = ["マージ・Issue の close・デプロイはしない。", "CI が緑になったら止める。"]
rules = [
  "このペインの仕事は、指定された 1 本の PR を `/merge-closeout` で通常マージすること。squash・rebase・fast-forward・`--admin`・`--auto` は使わない。",
  "`pr` と `head`（40 桁の完全 SHA）は必須。短い SHA は受け付けない。",
  "PR の head が指定された SHA と一致しない・競合がある（CLEAN でない）・必須の CI が pass でないときは、マージせず理由を報告して止まる。",
  "`--delete-branch` は付けない。リモートブランチは消さない。",
  "`--close` に無い Issue は close しない。引数が無ければ 1 件も close しない。それ以外を閉じようとしたら、何も続けず止まって報告する。PR 本文の Fixes による自動 close は GitHub の動作なので止めなくてよい。",
  "リリース・タグ・デプロイを手で起こさない。",
  "マージの後は、マージコミットの SHA・親・main の CI の結果・close した Issue を調べて報告する。それを理由に、頼まれていない操作（追加の close・修正・追加の PR など）はしない。",
]

# 複数の PR をまとめてマージする `pr-batch` の profile（Issue #211）。merge と同じ omit_common で、rules は渡された複数の PR 向け。
# 必須ではない: profiles.toml に [profile.pr-batch] が無ければ、この定義を使う。
[profile.pr-batch]
omit_common = ["マージ・Issue の close・デプロイはしない。", "CI が緑になったら止める。"]
rules = [
  "このペインの仕事は、command に並べた複数の PR（`#<pr>…`）を `/pr-batch` で通常マージすること。squash・rebase・fast-forward・`--admin`・`--auto` は使わない。",
  "対象は command に並べた PR だけ。並べていない PR には触らない。",
  "競合がある（CLEAN でない）・必須の CI が pass でない PR は、マージせず理由を報告する。そのあと残りの PR をどう進めるかは `/pr-batch` の手順に従う。",
  "`--delete-branch` は付けない。リモートブランチは消さない。リリース・タグ・デプロイを手で起こさない。",
  "Issue は close しない。PR 本文の Fixes による自動 close は GitHub の動作なので止めなくてよい。",
  "マージの後は、PR ごとにマージコミットの SHA・親・main の CI の結果を調べて報告する。それを理由に、頼まれていない操作（追加の close・修正・追加の PR など）はしない。",
]

# 複数の PR を、まとめのブランチ 1 本に取り込んで統合 PR を 1 本作る `merge-sweep` の profile（Issue #216）。omit_common は付けず、共通の「マージ・Issue の close・デプロイはしない。」「CI が緑になったら止める。」を残す（ベースへのマージは許さない）。
# 必須ではない: profiles.toml に [profile.merge-sweep] が無ければ、この定義を使う。
[profile.merge-sweep]
rules = [
  "このペインの仕事は、command に並べた複数の PR（`#<pr>…`）を `/merge-sweep` で、最新の `origin/<base>` から切ったまとめのブランチ 1 本に取り込み、ベースへの PR（統合 PR）を 1 本だけ作ること。統合 PR を作って CI の全ジョブが終わったら止まる。",
  "統合 PR も元の PR も、ベースへマージしない（`gh pr merge`・`--auto`・`--admin`・ベースへの push をしない）。取り込みはまとめのブランチでの `git merge --signoff --no-ff` だけ。",
  "対象は command に並べた PR だけ。並べていない PR には触らない。",
  "元の PR のブランチには push しない・書き換えない。元の PR へのコメント・レビュー返信・resolve・close はしない。組から外した PR にも何もしない。",
  "Issue は close しない。統合 PR の本文は `Refs #N` で書き、`Fixes`・`Closes` は書かない。",
  "`--delete-branch` は付けない。リモートブランチは消さない。リリース・タグ・デプロイを手で起こさない。",
  "全部の PR が組から外れたときは、PR を作らずに止まって報告する。",
  "CI の全ジョブが終わるまで待ち、落ちたら直して追加コミットで push する（上限は `/merge-sweep` の `--max-fix`。既定 3。超えたら `状態: 判断待ち` で止まる）。テストを消す・skip する・無効化する・期待値を消すことで通さない。",
  "最終報告に、取り込んだ元の PR の番号（マージ後に閉じる候補。close はこのペインではしない）・外した PR と理由・確かめていないところを並べる。",
]
```

組み込みの初期値の正本は `internal/config/profiles.default.toml` の 1 つだけ（`[profile.merge]`・`[profile.pr-batch]`・`[profile.merge-sweep]`・`[profile.pr-flow]`・`[profile.pr-flow-merge]` もここ。コード側に文面を重複して持たない）。

| 検証 | 内容 |
|------|------|
| 必須 | `common` と、`sweep`・`fix`・`investigate` の 3 プロファイルが存在する（追加は可）。`merge`・`pr-batch`・`merge-sweep`・`pr-flow`・`pr-flow-merge` は必須にしない（Issue #175・#211・#216・#224） |
| `pr-flow`・`pr-flow-merge` | 組み込みで、`profiles.toml` に無ければ初期値を使う（書いてあればそれ。互いに効かない）。`pr-flow` は共通の条件を 1 行も外さず、マージを許さない。`pr-flow-merge` は共通の「マージ・Issue の close・デプロイはしない。」だけ `omit_common` で外し、通常マージ（`gh pr merge --merge`）だけを許す。`dispatch_task` が `skill=pr-flow` で `comment` の 1 行目が旗だけでできていて `--merge` があるときだけ `pr-flow-merge` を選ぶ（`send_text` の `profile` には指定できない）（Issue #224） |
| `merge`・`pr-batch`・`merge-sweep` | `profiles.toml` に `[profile.merge]`（`[profile.pr-batch]`・`[profile.merge-sweep]`）が無ければ、組み込みの `merge`（`pr-batch`・`merge-sweep`）（上記の初期値）を使う。書いてあればそれを使う（組み込みで上書きしない。`merge` を書き換えても `pr-batch`・`merge-sweep` には効かない） |
| 規則 | 各 `rules` は空でない 1 行の文字列（改行不可）。プレースホルダーは `{report_path}` だけ。他の `{...}` は起動時エラー |
| `inherit_common` | 任意の bool（既定 `true`）。`true` を省略した今までの `profiles.toml` はそのまま動く。bool 以外（文字列・数値）・綴り違いなどの未知のキーは起動時エラー。`common` には書けない（未知のキー） |
| `omit_common` | 任意の文字列の配列。共通の条件と文面が完全に一致する行を、その profile では付けない（順は変えない）。一致する行が無ければ何もしない（共通を書き換えた `profiles.toml` でも組み込みの `merge` が起動できる）。各行は `rules` と同じ規則（空でない 1 行）。`inherit_common = false` の profile では意味が無いので起動時エラー。組み込みの `merge` の文面が組み込みの共通と一致することは `profiles_test.go` で固定する（Issue #208） |
| 必須条件 | `inherit_common = false` の profile は、`rules` に次の 2 つの条件が無ければ起動時エラー（警告ではない。FR-DIS-3） |
| 不在 | ファイルが無ければ、上記の初期値を組み込みで使う |

`inherit_common = false` の必須条件の判定基準（固定の部分一致。組み込みの文面と同じ語を使う。`internal/config/profiles.go`）：

| 条件 | 判定（`rules` のうち 1 つの rule が、次の語をすべて含む） |
|------|------------------------------------------------------|
| 秘密を書かない | 「秘密」と「書かない」 |
| 最終報告（`## 要点` ブロックの指定） | `{report_path}`・「## 要点」・要点の 4 つのキー（「やったこと」「結果」「悠太さんに聞きたいこと」「次の一手」）の全部 |

根拠：言い回しの違いを解釈する判定（自然言語の理解）はサーバーに持たせず、組み込み文面の語を固定の基準にして、テストで固定する（`profiles_test.go`）。語は 1 つの rule の中でそろえるので、別々の rule に散らした語の寄せ集めでは通らず、関係の無い rule に偶然現れた語で通ることもない。共通の条件を付ける profile（既定）には適用しないので、通常のカスタム profile は誤検出で壊れない。

## 7. 最終報告ファイル

| 項目 | 内容 |
|------|------|
| パス | `<report_dir>/<位置>.md`（`<位置>` はセッション内の位置ではなく全体の位置。既定セッションは `T1`、それ以外は `1:T1`。位置の `:`・`/`・`\` はすべて `_`。`/`・`\` はパスの外へ出さないため。例 `work:B2` → `work_B2.md`、`1:T1` → `1_T1.md`、`a/b:T1` → `a_b_T1.md`）。別のセッションの `T1` と衝突しない（FR-SESS-7・P-82） |
| 書き手 | エージェント（指示文の最後の条件で、先頭に `## 要点` ブロックを置いて書かせる。Issue #176）。サーバーは読むだけ（`report_read`、と `pane.idle_report` の件を作るときの要点のパース。どちらも `O_NOFOLLOW`）。置き場は起動時に検査する（`report_dir` が自分の uid 所有の 0700 のフォルダ（リンクでない）で、親フォルダも他人が差し替えられないこと。違えば起動拒否。§5・P-122） |
| 移動 | `dispatch`・`pane_close` が古いファイルを `<report_dir>/archive/<位置>-<unix 秒>.md` へ移す（サーバーが書く唯一の操作）。アーカイブ名の `<位置>` も上のパスと同じ規則（`:`・`/`・`\` → `_`。例 `a_b_T1-1730000000.md`） |
| 自動クローズの控え | 完了とみなした `dispatch_task` のペインを自動で閉じる前に（FR-DIS-20〜22。P-129・P-131・P-132）、サーバーが `<report_dir>/archive/<位置>-<unix 秒>.md`（最終報告の**コピー**。元は残る）と、同じ名前の `.note.json`（そのペインの現行メモ。`pane_id`・`pos`・`queue_id`・`archived_at`・`note`。メモが無ければ作らない）を書く。名前の規則は上の「移動」と同じ（`pane.ArchiveStem`）。`archive/` は 0700、ファイルは 0600。コピー元は `O_NOFOLLOW` で開いた通常ファイルだけ、コピー先は `O_EXCL` で新しく作り、同名があれば上書きせず `-1`・`-2`… の別名。`archive/` がリンク・通常ファイルなら使わない。最終報告は 16 MiB まで。閉じたあと `pane_close` が元のファイルを同じ `archive/` へ移すので、控えと移動先（別名）の 2 つができる（中身は同じ）。どちらも NFR-SEC-14 の範囲（`report_dir` の下） |
| 読み取り上限 | 20,000 字。超えたら先頭から切って `truncated: true` |
| 要点（`## 要点`） | 先頭の 20,000 字の窓の中にあるブロックだけをパースする（FR-R4）。`report_read` は読むたびに、`pane.idle_report` は件を作るとき（enqueue）に 1 回だけパースして `summary` を作る（本文は台帳にバイト列で固定。FR-STATE-2）。全文は返さない・送らない。GitHub には問い合わせない |
| 存在判定 | 通常ファイルがあれば `report_exists: true`。空ファイルは存在扱い。シンボリックリンクは辿らず「無し」（P-30） |

## 8. 自己更新のファイル

置き場は `~/bin/swarm-console/` に固定（FR-UPD-12・15。NFR-SEC-14・16）。サーバーが書くのは次の 5 つだけ。

| ファイル | 中身 | 書き手・消す人 |
|---------|------|--------------|
| `swarm-console` | 動いているバイナリ（権限 755） | 入れ替え（`rename`）と戻し（`rename`） |
| `swarm-console.new` | ダウンロード中・検証待ちの一時ファイル | 入れ替えが作り、`rename` するか失敗時に消す |
| `swarm-console.old` | 入れ替え前のバイナリ（ハードリンク。1 世代だけ） | 入れ替えのたびに作り直す。戻しで `swarm-console` に `rename` される |
| `swarm-console.update-pending` | 試運転中のマーカー | 入れ替えが作る。試運転が済む・戻す・`to` が自分の版でないときに消す |
| `swarm-console.update-failed` | 起動に失敗して戻した版の記録 | 戻しが書く。運用者が消すと同じ版を再び試す |

```json
// swarm-console.update-pending（権限 600）
{"from": "v0.1.3", "to": "v0.1.5", "boots": 0}
// swarm-console.update-failed（権限 600）
{"version": "v0.1.5", "at": "2026-11-01T12:30:00+09:00"}
```

| 項目 | 検証・意味 |
|------|-----------|
| `from`・`to`・`version` | `vX.Y.Z`（FR-UPD-3 の形）。読めない・形が違うファイルは無いものとして扱い、消す |
| `boots` | 0 以上の整数。`serve` が起動の最初に 1 増やして書き戻し、3 以上になる起動で戻す。試運転が済んだらマーカーごと消える |
| 書き込み | 一時ファイル → `rename`（NFR-AVL-3 と同じ作り）。権限 600 |

## 9. webhook の台帳

`[webhook] url`（または `[webhook.sessions."<名>"] url`）を書いたとき、または通知先のマスター（er-runtime.md §11）に送り先が 1 つでもあるときだけ、`~/.local/share/swarm-console/webhook-state.json`（権限 600。`store.WriteFileAtomic`）を作る（FR-STATE-2。どちらも無ければ作らない）。ペインごとの「回」と、`asking` の回（`asked`。FR-STATE-9）と、受理を確かめられなかった指示の見張り（`watch`。FR-STATE-12）と、送る約束をした「件」（outbox）を持つ。件は回と独立で、ペインが `working` に戻る・消える・tmux が再起動しても影響を受けない。

```json
{
  "version": 2,
  "server_start": "1731744000",
  "panes": {
    "%3": {
      "phase": "done",
      "event_id": "evt_0123456789abcdef0123456789abcdef",
      "state_changed_at": "2026-11-16T09:00:05Z",
      "report_base": {"exists": true, "mtime_ns": 1731744000000000000, "size": 1100},
      "report_path": "/tmp/swarm-console/reports/T2.md",
      "report_sent": {"exists": true, "mtime_ns": 1731744100000000000, "size": 1300}
    }
  },
  "asked": {
    "%1": "evt_fedcba9876543210fedcba9876543210"
  },
  "watch": {
    "%3": {"enter": "2026-11-20T07:08:00Z", "retained": 2, "pid": 321}
  },
  "outbox": {
    "evt_0123456789abcdef0123456789abcdef": {
      "event_id": "evt_0123456789abcdef0123456789abcdef",
      "payload": {"event": "pane.idle_report", "event_id": "evt_0123456789abcdef0123456789abcdef", "…": "FR-STATE-3 の本文そのもの（summary を含む）"},
      "attempts": 1
    },
    "evt_fedcba9876543210fedcba9876543210": {
      "event_id": "evt_fedcba9876543210fedcba9876543210",
      "payload": {"event": "pane.asking", "event_id": "evt_fedcba9876543210fedcba9876543210", "…": "FR-STATE-10 の本文そのもの"},
      "attempts": 0
    }
  }
}
```

| 項目 | 検証・意味 |
|------|-----------|
| `version` | `2`（`asked`・`panes` の `report_sent`・`watch` は省略できる任意のキーなので、それらを持たない古い台帳（Issue #111・#115・#118 より前の版 2）もそのまま読め、版は上げない。古いサーバーが新しい台帳を読むと、知らないキー（`watch`）は無視して、書き直すときに落とす＝見張りが消えるだけで、回・outbox は壊れない）。違う（版 1 を含む）・JSON として読めないファイルは、警告のログ（台帳のパスと理由）を出して空から始める（送信は止めない） |
| `server_start` | tmux サーバーの起動時刻（`#{start_time}`）。スナップショットの値が空でなく、台帳の値（空でない）と違えば、`panes` をすべて捨てて新しい値を書く（ペイン ID `%N` は再起動で使い回される）。`outbox` は残す。台帳の値が空なら書くだけ |
| `panes`（キーは tmux のペイン ID） | `phase`：`working`（`working` を見た）・`waiting`（`idle` になり、最終報告が書かれるのを待つ）・`done`（件を作った。次の `working` まで、この回は二度と始めない）。`event_id`：`waiting` に移るときに決める（セッション・ペイン ID・移った時刻から）。`state_changed_at`：`waiting` に移った（`working` から `idle` を見た）時刻。`report_base`・`report_path`：基準にした最終報告ファイル（有無・更新時刻（ns）・サイズ）と、そのパス。現在のパスが `report_path` と違うとき（ペインの位置がずれたとき）は、違うファイル同士を比べず、新しいパスで基準を取り直す。ペインが 1 つも無いスナップショット（tmux に接続できない・一覧が空）は、消えた判定に数えない。続けて 2 回のスナップショットに無いペインの行と `shell` を見たペインの行は消す。最終報告が通常のファイルでない（シンボリックリンクなど）ときは「無し」（`exists: false`）で、「書けた」にならない。`working` の行は `event_id` を持たず（空で書かない）、`state_changed_at` はゼロ時刻（`0001-01-01T00:00:00Z`）のまま |
| `panes` の `report_sent`（省略可） | `done` にした（件を作った）ときの最終報告ファイルの様子（`report_base` と同じ形）。次に `working` を見て回を始めるとき、同じパス（`report_path` が現在のパスと同じ）なら、新しい回の `report_base` にする。件を送ったあとに最終報告が書き直され、`working` を最初に見る前にもう書き直し済みでも、その回の `idle` で「書けた」と読むため（FR-STATE-1。Issue #115）。無い（Issue #115 より前の台帳の `done` の行）・パスが違うときは、次の `working` を見たときの最終報告を基準にする（今までどおり）。`done` のまま `idle` が続くときは、`report_sent` と今の最終報告を比べ、変わっていて `idle` が 15 秒変わらず続いたら、新しい `event_id` で 1 件足して `report_sent` を今の様子にする（FR-STATE-2。Issue #191）。変わった様子を最初に見た時刻は保存しない（再起動したら数え直す）。版は上げない。`working`・`waiting` の行には持たない |
| `asked`（キーは tmux のペイン ID。省略可） | いまの `asking` の回で `pane.asking` の件を作った（送り先が無くて作らなかった回も含む）印。値はその回の `event_id`（セッション・ペイン ID・`asking` を見た時刻から。`pane.idle_report` の `event_id` とは重ならない）。`asking`・`unknown` 以外（`working`・`idle`・`stalled`・`shell`）を見たら消し、次の `asking` は新しい回になる（FR-STATE-9）。`server_start` が変わったとき・ペインが続けて 2 回のスナップショットに無いときも消す。再起動しても同じ質問のまま二度目を作らない |
| `watch`（キーは tmux のペイン ID。省略可） | 受理を確かめられなかった指示（`send_text`・`dispatch`。FR-STATE-12）の見張り。`pane.Unaccepted`（メモリ）の写しで、サーバーの再起動のあとも見張りを続けるために持つ。`enter`：受理を確かめられなかった Enter の時刻（RFC3339。必須。無い行は読むときに捨てる）。`retained`：0 より大きければ、`pane.idle_report` の件を作ったあとも見続ける対象（印を付けた順。大きいほど新しい。省略は 0）。`pid`：見張った omp の pid（省略か 0 は未確認。今のペインの omp の pid と違えば、別のプロセスなので捨てる）。ログ・会話の記録を読んだ結果は持たない（起動後の最初のスナップショットで読み直す）。`serve` の起動で台帳を読むとき `pane.Unaccepted` に引き継ぐ（すでに記録のあるペインは上書きしない）。スナップショットごと（5 秒おき）に `pane.Unaccepted` の今の内容と比べ、変わっていれば台帳を書く（受理を確かめられた・shell に戻った・ペインが消えた・上限を超えたものは消える）。`server_start` が変わったとき・ペインが続けて 2 回のスナップショットに無いときも消す（`pane.Unaccepted` のうち、台帳と同じ `enter` の記録だけを消し、そのあとに受けた新しい指示の記録は残す） |
| `outbox`（キーは `event_id`） | `dest`：通知先のマスターの ID（Issue #195。省略は `[webhook]`・セッションの表。あればその送り先だけに送り、マスターに無ければ諦める）。`payload`：送る本文そのもの（件を作るときに 1 度だけ作る。再送・再起動後も 1 バイトも変えない）。`pane.idle_report`・`pane.asking` に加えて `queue.started`・`queue.failed`（FR-STATE-14・15）と、自動クローズの判定の `pane.idle_report`（FR-STATE-16。回は持たず、`event_id` は `event` と `queue_id` から決まる。その `payload` は `closed`・`close_reason`・`status`・控えのパス 2 つ（`report_archive`・`note_archive`）を含み、最終報告の全文・メモの全文は含まない）の件も同じ outbox に入る。`attempts`：送った回数（POST の前に 1 増やして書く。再起動をまたいで `max_attempts` を共有する）。成功（2xx）か諦めた（`error` のログを出した）ら件を消す。終了による中断では残し、中断した通信の分は `attempts` に数えない（戻して書く）。引き継いだ件は、`attempts` に応じた再送の間隔をあけてから続ける |
| 書き込みの順 | 回が「書けた」になったとき（`pane.idle_report`）、または `asking` の回を始めたとき（`pane.asking`）、`panes`（`done`）・`asked`・`watch`・`outbox`・`server_start` を 1 度に書いてから、最初の POST を始める |
| 書けないとき | 台帳を書けない（読み取り専用・ディスクいっぱい）ときは、警告のログ（パスと OS のエラー文）を出して送る。その間の再起動では、同じ回に別の `event_id` が付くことがある（重複排除の保証は、台帳が書けている間だけ） |
