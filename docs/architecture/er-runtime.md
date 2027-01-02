# ER / データモデル：tokens.toml・実行時のペイン状態・順番待ち

[ER / データモデル](er.md) の続き。§3 tokens.toml、§4 実行時のペイン状態（メモリ）、§10 順番待ち（queue.json）を定める。

改訂履歴は [ER / データモデル（本書）](er.md#改訂履歴) にまとめてある。

## 3. tokens.toml

```mermaid
erDiagram
    TOKEN {
        string name PK "^[a-z0-9][a-z0-9_-]{0,31}$ 一意"
        string scope "report | ops"
        string hash "sha256:<hex 64>"
        string created_at "RFC 3339"
        array allowed_sessions "任意。触れる tmux セッション。省略は config の sessions 全部"
        string revoked_at "RFC 3339、無効のときだけ"
        string notify_id "任意。依頼の通知先（通知先のマスターの ID）。省略は未設定"
    }
```

```toml
[[token]]
name = "ops-client"
scope = "ops"
hash = "sha256:9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08"
created_at = "2026-10-31T22:00:00+09:00"
allowed_sessions = ["0"]
notify_id = "nd_0123456789abcdef"

[[token]]
name = "agent-b"
scope = "ops"
hash = "sha256:..."
created_at = "2026-11-02T18:00:00+09:00"
allowed_sessions = ["1"]

[[token]]
name = "routine-report"
scope = "report"
hash = "sha256:..."
created_at = "2026-10-31T22:05:00+09:00"
# allowed_sessions を書かない = config.toml の sessions 全部
revoked_at = "2026-11-02T09:00:00+09:00"
```

| 制約 | 内容 |
|------|------|
| 一意性 | `name` は一意。無効にした名前も再利用しない（ログの追跡性） |
| 平文 | 保存しない。`token add`（と `pair`）が `sc_` ＋ base64url(32 バイト) を生成し、標準出力に 1 度だけ出す（`pair` は接続文字列の中に入れる）。`token list` はハッシュも平文も出さない |
| 失効 | `token revoke <名前>` が `revoked_at` を付け、`notify_id` はキーごと消す（失効済みは `set-notify` で外せないため。残ると版を戻せない）。失効済みは一致しても 401 |
| 照合 | 受け取ったトークンの SHA-256 を、全エントリの `hash` と定数時間比較（早期終了なし）。失効済みは一致扱いにしない |
| 書き込み | CLI だけが書く。一時ファイル → rename、権限 600。`token add`・`token set-notify`・`token revoke`・`pair`・`setup` は、同じフォルダのロックファイル `tokens.toml.lock`（権限 600。NFR-SEC-14 の置き場の中）に `flock(LOCK_EX)` を取ってから「読む → 変更 → 書く」を行う（プロセス内の `sync.Mutex` と併用）。別プロセスが同時に走っても互いの変更（追記・`revoked_at`）を失わせない。ロックを取れなければ書かずにエラー（Issue #127。要件は NFR-AVL-11）。読むだけの `token list` はロックファイルを開かず作らない（書き込みは rename なので読み手は常に旧内容か新内容の全体を読む。書けない置き場・別ユーザーでも読める。Issue #138） |
| 許可セッション | `allowed_sessions`（string 配列、任意）。キーが無ければ `config.toml` の `sessions` 全部。あるときは 1 要素以上（空配列は読み込みで拒否）・各要素は非空で `.`・`:`・制御文字を含まない・重複なし（`CheckSessions` と同じ文字規則）。実効の許可セッションは `allowed_sessions` と `sessions` の共通部分で、ツールの呼び出しごとに求める（`auth.Client.AllowedSessions`：`nil` は「`sessions` 全部」、値があれば明示のリスト）。`token add --sessions 0,1` が書く（省略ならキーを書かない）。変えるには `token revoke` してから `token add --sessions` で発行し直す（FR-SESS-1〜3・P-76〜P-78） |
| 通知先 | `notify_id`（string、任意）。キー無し・空は未設定。あるときは通知先 ID の形（`nd_` ＋ 16 桁の小文字 hex）で、違えば読み込みで拒否。マスターに実在するかは読み込みでは見ない。`token add --notify-id`（発行と同じ 1 回の書き込み）・`token set-notify <名前> <ID>` がマスターにある ID だけを書き、`--clear` でキーごと消す。失効済み・無い名前はエラー。`auth.Client.NotifyID` に載り、`dispatch_task` に `notify_id` が無いときに使う（Issue #198・P-158） |
| 起動検証 | 権限が 600 でない・TOML が壊れている・未知の `scope`・不正な `allowed_sessions`（空配列・重複・不正な文字）は起動拒否。`serve` の起動時は、さらに `allowed_sessions` に `config.toml` の `sessions` にない名前があれば起動拒否（エラーにトークン名とセッション名を出し、ハッシュは出さない）。起動後の再読み込みで食い違ったときは警告ログだけを出し、実効の許可セッションは共通部分にする（P-76） |

## 4. 実行時のペイン状態（メモリ）

```mermaid
erDiagram
    SNAPSHOT ||--o{ PANE_STATE : "panes"
    SNAPSHOT ||--|| HOST_STATE : "host"
    SNAPSHOT ||--o{ WARNING : "warnings"
    PANE_STATE ||--o| CARD : "asking のとき"
    PANE_STATE ||--o| PANE_NOTE : "note_summary"

    SNAPSHOT {
        string at "取得時刻（report の時刻）"
        object layout "段数・列数"
        object usage "最後の使用状況の結果（収集器から。status・アカウント。アカウントごとに name・reason（without_usage | no_email | 空）・枠）"
        object omp "omp の更新確認の結果（収集器から）"
        object update "Nefos Hub の更新確認の結果（host_status.update と同じ）"
        object auth "エージェントのログイン期限（スナップショットを作るときに読む）"
    }
    PANE_STATE {
        string id PK "tmux ID %12"
        string pos "位置 T1 / work:B2 / w1.T2"
        string session
        int window
        int pane_index
        int top
        int left
        string agent "omp | claude | codex | null"
        string state "working | asking | idle | shell | stalled | unknown"
        string title
        string cwd
        string elapsed "例 42m（取れなければ null）"
        string activity "いま何をしているかの 1 行"
        string changed_ago "最後に画面が変わってから"
        string screen_hash "揮発部分を除いた本文のハッシュ"
        string changed_at "ハッシュが変わった時刻"
        bool report_exists "最終報告ファイルあり"
    }
    CARD {
        string question
        array options "n・label・recommended"
        int cursor "現在のカーソル番号"
        bool allows_custom "「その他」を許すか"
    }
    HOST_STATE {
        array load "1・5・15 分"
        int cpus
        float mem_total_gb "MemTotal"
        float mem_free_gb "MemAvailable"
        object mem "total_gb・used_gb・used_percent（保持はせず、描画のとき mem_total_gb と mem_free_gb から作る。MemTotal が 0 以下・MemAvailable が MemTotal より大きいときは取得できず。/proc/meminfo を読めないときは mem_total_gb・mem_free_gb が 0 のまま取得できずで、ほかの値は残る。P-93・P-95）"
        array disk "mount・free_gb・available・total_gb・used_percent"
        object cpu "used_percent（前のサンプラーとの差。最初は取得できず）"
        object swap "total_gb・used_gb・used_percent"
    }
    WARNING {
        string code "layout_changed | tmux_unavailable | session_missing | pane_unreadable"
        string message
    }
```

| 項目 | 規則 |
|------|------|
| 不変性 | スナップショットは作ったあと変更しない。次のスナップショットが作られるまで読み取り専用 |
| `state` の決定 | 質問カード → 作業中 → エージェントあり＝`idle`（omp で `running` のサブエージェントがあれば `working`。`updated_at` が 45 分より古い `running` は数えない。Issue #222） → エージェントなし＋シェル＝`shell` → それ以外 `unknown`。`working` で `now - changed_at ≥ stalled_after` なら `stalled`（画面の最後の行が完了待ち＝アダプタの `WaitProbe` のときを除く。Issue #218）。`running` のサブエージェントで working にしたペインも `stalled` にしない（Issue #222） |
| `changed_at` | 前回と `screen_hash` が違えば更新。起動直後は起動時刻 |
| `pos` | FR-POS のとおり。固定名があればそれ。スナップショットの `pos` は全体の位置（既定セッションは `T1`、それ以外は `1:T1`）で、最終報告ファイル名と複数セッション許可の resources の名前はこれから付く。1 つのセッションに絞った応答は、そのセッションのペインから接頭辞なしのセッション内の位置を付け直して返す（FR-SESS-7） |
| セッションでの絞り込み | スナップショットは全セッション分を持つ。`session` を取るツールは、決まったセッションのペインだけを取り出し、`layout`・`warnings` もそのセッションの分に絞って返す（FR-SESS-7・8）。並びの変化（`layout_changed`）の検知もセッションごと |
| `elapsed` | アダプタが画面の経過時間表示を読めたらそれ。読めなければ、サーバーが `working` を観測し始めた時刻からの経過。それも不明なら `null` |
| 持たないもの | 画面の全文は保持しない（`pane_tail`・`ask_card` は呼ばれたとき取り直す）。ハッシュだけ残す |

## 10. 順番待ち（queue.json）

`dispatch_task`（Issue #177。FR-DIS-11〜15）の順番待ちと、受理した依頼の重複判定用の記録。`~/.local/share/swarm-console/queue.json`（権限 600、ディレクトリ 700）。`serve` は起動時に開く（無ければ空で始める）。変更のたびに `store.WriteFileAtomic`（一時ファイル → `fsync` → `rename`）で書く。

```mermaid
erDiagram
    QUEUE_FILE ||--o{ QUEUE_ENTRY : "entries（作った順）"
    QUEUE_FILE ||--o{ ACTIVE_REQUEST : "active"
    QUEUE_FILE ||--o{ CLOSABLE_REQUEST : "closable"
    QUEUE_FILE ||--o{ PENDING_REPORT : "pending_reports"
    QUEUE_FILE ||--o{ PLUGIN_PANE : "plugin_panes"
    QUEUE_FILE ||--o{ DEDICATED_PANE : "dedicated_panes"
    CLOSABLE_REQUEST ||--o| HELD_REPORT : "held"
    QUEUE_ENTRY {
        string queue_id PK "q_ + 32 桁の小文字 hex（16 バイトの crypto/rand）"
        string queued_at "RFC 3339"
        string state "waiting | starting | failed"
        string session "依頼したセッション"
        string repo "owner/name"
        string base "任意"
        string skill "issue-sweep など"
        array issues "merge-closeout 以外。bug-fix-wt は comment があれば省略できる。impl・resolve-conflicts は持たない"
        int pr "merge-closeout・pr-flow・resolve-conflicts のとき"
        array prs "pr-batch・merge-sweep のとき。PR 番号（1〜20 個）。重複の鍵に入る（順序なし）"
        string head "40 桁の小文字 hex。merge-closeout のとき"
        string title
        string comment "全文（queue_get だけが出す）"
        string agent "omp | claude | codex"
        string cwd "検証済みの実パス"
        string model "任意"
        string thinking "任意"
        string profile "sweep | fix | investigate | merge | pr-batch | merge-sweep | pr-flow | pr-flow-merge"
        string command "組み立て済みの 1 行目"
        string task "組み立て済みの本文"
        array extra_rules "comment の各行"
        object note "repo・items と dispatch_task の note を重ねた項目（Issue #253）"
        bool note_given "空でない note を渡した依頼。省略は false"
        string pane "starting のとき予約中のペイン ID。failed は送ろうとしたペイン"
        string pane_pos "同じペインの位置（接頭辞つき）"
        string pane_local "同じペインのセッション内の位置（webhook の pane）"
        string server_start "予約したときの tmux サーバーの起動時刻。再起動の整理がメモを書く前に照合する（Issue #253）"
        string sending_at "送り始める直前に書く。予約しただけなら無い（再起動の starting の整理に使う）"
        int resends "accepted: false のあとの再送の回数（0〜1）。再起動で戻らない"
        string failed_at "failed のとき"
        string reason "failed のとき。not_accepted・close_failed・interrupted かエラーコード"
        string notify_id "dispatch_task の notify_id、無ければ呼び出しのトークンの通知先（通知先のマスターの ID。Issue #195・#198）。省略は無し（デフォルトの [webhook]）"
        string plugin_dir "dispatch_task の plugin_dir（検証済みの実パス。Issue #203）。省略は無し。重複の鍵には入れない"
        bool front "front: true または queue_move_front で先頭へ入れた依頼（Issue #201）。省略は false"
    }
    ACTIVE_REQUEST {
        string key "repo + skill + (pr、prs、comment のハッシュ、issues のどれか。下の表の重複の鍵)"
        string queue_id
        string session
        string pane "受理したペイン ID"
        string pane_pos
        string accepted_at "RFC 3339"
        string notify_id "受理した依頼の通知先 ID（依頼の notify_id、無ければトークンの通知先。自動クローズの pane.idle_report の送り先）。省略は無し"
        string repo "自動クローズの pane.idle_report に載せる依頼の識別。省略可（comment・task は持たない）"
        string skill
        int[] issues
        bool no_autoclose "dispatch_task に autoclose: false を付けて受理した。省略は false（自動クローズの対象にする）。dispatch の受理は active に入れない（P-132）"
        int pr
        string title
        string cwd "受理した依頼の作業フォルダ（sweep_status が .sweep/ を探す。Issue #200）。古い記録には無い"
        string plugin_dir "受理した依頼の plugin_dir（Issue #203）。省略は無し"
        object noted "note を渡した依頼だけ：queued_at・prs・head・note（queue_get・queue_list の accepted に使う。closable には写さない。Issue #253）"
    }
    PLUGIN_PANE {
        string pane "ペイン ID"
        string dir "plugin_dir で起動した plugin のフォルダ（実パス）"
        string server_start "idle に戻った時点の tmux サーバーの起動時刻"
        int agent_pid "idle に戻った時点のエージェントの pid"
    }
    DEDICATED_PANE {
        string session "セッション名"
        string pos "セッション内の位置（固定名ならその名前。大文字小文字を区別しない）。tmux のペイン ID は持たない（tmux の再起動で使い回されるため）"
    }
    CLOSABLE_REQUEST {
        string key "ACTIVE_REQUEST と同じ項目（key・queue_id・session・pane・pane_pos・accepted_at・notify_id・repo・skill・issues・pr・title・cwd・plugin_dir）"
        string server_start "idle に戻った時点の tmux サーバーの起動時刻"
        int agent_pid "idle に戻った時点のエージェントの pid"
        object held "webhook が出さずに置いた pane.idle_report の中身（HELD_REPORT）。置いていなければ無い。wait_timeout の通知を出したあとは外す"
        bool resumed "held を置いたあとペインが動き出した（working・asking・stalled）間 true。省略は false"
        bool timed_out "wait_timeout の通知を出した。省略は false。続きの通知（閉じた・閉じない）は event_id を変える"
    }
    HELD_REPORT {
        string idle_since "入力待ちを見始めた時刻（state_changed_at）"
        string report_path "最終報告のパス"
        object summary "置いたときに読んだ要点（pane.idle_report の summary と同じ形）"
        string held_at "置いたスナップショットの時刻（`[ops] autoclose_hold_limit`（既定 5 分）の上限の起点。動き出して idle に戻ったら、戻った時刻に数え直す）"
        string pane_local "セッション内の位置（webhook の pane）"
        object note "メモの要約。無ければ無い"
    }
    PENDING_REPORT {
        string key "CLOSABLE_REQUEST と同じ項目（held を含む）"
        string reason "superseded | wait_timeout"
        string dropped_at "対象から外れた時刻（通知の at）"
    }
```

```json
{
  "version": 1,
  "entries": [
    {"queue_id": "q_0123456789abcdef0123456789abcdef", "queued_at": "2026-11-29T10:00:00Z", "state": "waiting",
     "session": "0", "repo": "ousiassllc/swarm-console", "skill": "issue-sweep", "issues": [172], "title": "swarm-console issue-sweep #172",
     "agent": "omp", "cwd": "/mnt/nvme/ousiassllc/swarm-console",
     "profile": "sweep", "command": "/issue-sweep #172 --base main", "task": "ousiassllc/swarm-console の #172 を issue-sweep で扱う（ベース main）。",
     "note": {"repo": "ousiassllc/swarm-console", "items": ["#172"]}}
  ],
  "active": [
    {"key": "ousiassllc/swarm-console\u0000bug-fix-wt\u0000issues:5", "queue_id": "q_fedcba9876543210fedcba9876543210",
     "session": "0", "pane": "%2", "pane_pos": "T2", "accepted_at": "2026-11-29T09:50:00Z",
     "repo": "ousiassllc/swarm-console", "skill": "bug-fix-wt", "issues": [5], "title": "swarm-console bug-fix-wt #5"}
  ],
  "closable": [
    {"key": "ousiassllc/swarm-console\u0000issue-sweep\u0000issues:172", "queue_id": "q_0123456789abcdef0123456789abcdef",
     "session": "0", "pane": "%1", "pane_pos": "T1", "accepted_at": "2026-11-29T09:00:00Z",
     "repo": "ousiassllc/swarm-console", "skill": "issue-sweep", "issues": [172], "title": "swarm-console issue-sweep #172",
     "server_start": "1780000000", "agent_pid": 4242}
  ]
}
```

| 項目 | 規則 |
|------|------|
| 状態 | `entries[].state` は `waiting`（空きを待つ）・`starting`（ペインを予約してから受理まで）・`failed`（受理されなかった・送れなかった。7 日残る）だけ。作業中は `entries` に持たず、受理したら `entries` から外して `active` に鍵を移す。作業中はペインの `state: working` で表す |
| `active` の外し方 | 受理した時刻より新しいスナップショットで、そのペインが `idle`・`shell` になった、またはペインが消えたら外す。受理より前のスナップショットと、ペインの一覧が空のスナップショット（tmux に繋がらない・一覧を取れない）では外さない。`unknown` など判定できない状態でも外さない。`idle` に戻って外れるものは、`closable` に移す（`shell` に戻った・消えたものは移さない） |
| `closable`（自動クローズの対象。FR-DIS-20） | 受理したペインが `idle` に戻ったときに `active` から移る（`no_autoclose` の受理と、`config.toml` の `[autoclose]` で外したペインは移さない。Issue #180）。閉じるかどうかを決めたら外す（閉じない・失敗と決めたときも外し、次に受理されるまで戻らない）。`dispatch`（ペイン指定）の受理は `active` にも `closable` にも入れない（そのペインの前の `closable` があれば外すだけ。`queue_id` 空の記録は作らない。Issue #180 の追加。P-132）。`dispatch`（ペイン指定）は `active` にあるペインを `invalid_state`（`state: working`）で断る。ペインごとに 1 件で、同じペインへの新しい受理（`active` に入るとき）で置き換わる。`server_start`・`agent_pid` は移した時点のスナップショットのもの。エージェントの pid・tmux サーバーの起動時刻が分からないペインは移さない。外れるのは、ペインが `working`・`asking`・`stalled` になった（新しい作業を始めたペイン。次に `dispatch_task` が受理するまで対象に戻らない。ただし `held` を置いた対象は外さない。下の `held`）・ペインが `shell` になった・エージェントが無くなった・ペインが消えた（ペインの一覧が空のスナップショットは「消えた」と見ない）・tmux サーバーの起動時刻やエージェントの pid が違う（別のペイン）・閉じ終えたとき。idle の経過（5 分）の起点はメモリだけに持ち、`queue.json` には書かない（再起動で数え直す）。重複判定には使わない（重複の鍵は `active` から外れた時点で外れる） |
| `held`・`resumed`・`timed_out`・`pending_reports`（Issue #180 の追加） | webhook が `closable` のペインの `pane.idle_report` を出さずに置いたら、その中身を `held` に書く（`resumed` は false に戻す）。`held` のある対象が、決める前に外れた（次の依頼の予約・手の `dispatch` が貼る直前・`shell`・消えた・別のペイン。前の 2 つは指示文を送る前に出し、`timed_out` の対象も外す）ときは、`pending_reports` に移し、自動クローズが `closed: false`・`close_reason: "superseded"` の `pane.idle_report` を出してから消す（`summary` は状態 `superseded` の要点にして、置いたときの要点は `held_summary` に分ける）。ペインが動き出した（`working`・`asking`・`stalled`。omp の再開など）だけでは外さず `resumed` を true にして通知は出さない。`idle` に戻ったら `resumed` を false に戻し、`held_at` を戻った時刻にして、次の入力待ちで出す通知をその依頼の 1 件にする（再起動をまたいでも残る）。`held_at`（動いている間は数えない）から `[ops] autoclose_hold_limit`（既定 5 分）たっても決まらないとき（閉じている最中は触らない）は、`held` を `pending_reports` に移して `wait_timeout` で出し、`held` を外して `timed_out` を true にする。対象には残るので、閉じてよくなれば閉じて、その通知（`closed: true` など）を別の `event_id` で出す。`timed_out` の対象には通知を置かない。無ければ `pending_reports` は書かない |
| `plugin_panes`（Issue #203 の追加。省略可。無い `queue.json` はそのまま読める）・`active`・`closable` の `cwd`（Issue #200） | `cwd`：`sweep_status` が `.sweep/` を探す作業フォルダ（受理した依頼の `cwd`。古い記録には無い）。`sweep_status` は `entries`（`waiting`・`starting`・`failed`）・`active`・`closable`（自動クローズを決める前）の依頼を引け、ペインを閉じた・`queue.json` から外れたあとは `not_found`（FR-DIS-27）。`plugin_panes`：`plugin_dir` つきの依頼を受理したペインが `idle` に戻った時点で、そのペインの plugin の置き場・エージェントの pid・tmux サーバーの起動時刻を覚える（同じペインの前の記録は置き換える）。ペインが `shell` に戻る・消える、エージェントの pid か tmux サーバーが違う（別のペイン扱い）ときは外す。`idle` のペインは、依頼の `plugin_dir` と一致するときだけ空きとみなす（`plugin_dir` の無い依頼は、記録の無いペインだけ） |
| `dedicated_panes`（Issue #234 の追加。省略可。無い `queue.json` はそのまま読める） | 専用のペイン（`pane_reserve`。利用者が手で使うペイン）。`session`・`pos` の組を、変えた順に持つ。専用のペインは空きペインに選ばず、自動クローズの対象にもしない（対象だったものは次の観測で外す）。`dispatch`・`send_text` など位置を指定する操作には効かない |
| `front`・並び | `entries` の並びが流れる順。`front: true` の依頼は、`waiting` のうち先頭へ入れた依頼（`front: true`）の後ろ・それ以外の `waiting` の前に入る（先頭へ入れた順）。`queue_move_front` は `waiting` の先頭（先頭へ入れた依頼よりも前）へ移し、`front` を立てる。`position` は `starting` を先に、そのあとに `waiting` を `entries` の順に数える（FR-DIS-24） |
| `failed` の保持 | `failed_at` から 7 日（`clock` の時刻）。過ぎたものは一覧・重複判定・取得のたびに消し、そのあと書き出す |
| 重複の鍵 | `repo`（大文字小文字を区別しない）＋`skill`＋（`pr` があれば `pr`（`merge-closeout`・`pr-flow`・`resolve-conflicts`）、なければ `prs`（`pr-batch`・`merge-sweep`）を昇順に並べたもの、`issues` の無い `bug-fix-wt` と `impl` は `comment:<sha256 hex>`（`comment` の各行の前後の空白を落として空行を捨て、改行でつないだものの SHA-256。Issue #240）、なければ `issues` を昇順に並べたもの）。`title`・`base`・`head`・`plugin_dir`・`front` は見ない。`comment` は `issues` の無い `bug-fix-wt` と `impl` のほかは見ない |
| 予約の持ち方 | 予約中のペイン ID の集合はメモリに持ち、`starting` の件の `pane` から起動時に作り直す。`dispatch`（ペイン指定）が使う間の予約も同じ集合に入るが、ファイルには書かない。受理を確かめきれず画面も読めない依頼（Issue #258）も `starting` のまま予約を持ち、確かめ直す印はメモリだけに持つ。`starting` のまま残った件は、起動時に 1 度だけ整理する（次の行。FR-DIS-18） |
| 再起動時の `starting` | `sending_at` が無い（予約しただけ）→ `waiting` に戻す。あって、そのペインが `working`・`asking`・`stalled` → 受理済み（`entries` から外し `active` に鍵を持つ）。それ以外（`idle`・`shell`・`unknown`・ペインなし。貼ったか確かめられない）→ `failed`（`reason: interrupted`）。再送はしない（二重送信を避ける） |
| 再送 | `accepted: false` のとき `resends` を 1 にして書いてからペインを閉じ、`shell` から再送する。`resends` が 1 のときは閉じも再送もせず `failed`（`not_accepted`）。`sending_at` は送り始めるたびに書き直す（書けなければ送らず `waiting` に戻す） |
| 書き込み方式 | `notes.json` と同じ（一時ファイル → `fsync` → `rename`。権限 600）。ロックの中で書く。空き・予約・受理の反映と同じロックの下で行い、tmux の送信はロックの外 |
| 壊れたファイル | 読み込めない・`version` が違う・`queue_id` が空か重複・未知の `state`・`starting` に `pane` が無い・`failed` に `failed_at` が無いときは、`queue.json.corrupt-<時刻>` に退避し、空で開始して警告ログ（NFR-AVL-3） |
| 秘密 | 保存するのは検証済みの値だけ（`comment` と `note`（`dispatch_task` の `note` を含む）は `dispatch` と同じ秘密の検査を通ったもの）。トークン・`url`・`secret` は入らない |

## 11. 通知先のマスター（swarm-console.db。Issue #195）

完了通知（webhook）の送り先。SQLite の 1 ファイル `~/.local/share/swarm-console/swarm-console.db`（権限 600、ディレクトリ 700。`PRAGMA user_version` が版（現在 3。版 1・2 のファイルは、足りない `secret`・`token` の列を 1 つのトランザクションで足して開く）で、新しい版のファイルは開かない）。サーバーと CLI（`notify add|list|remove|secret`）が別のプロセスで同じファイルを開き、サーバーは送るたびに引く（キャッシュしない）。

```mermaid
erDiagram
    NOTIFY_DESTINATIONS {
        string id PK "nd_ + 16 桁の小文字 hex（8 バイトの crypto/rand）"
        string name UK "1〜64 字。前後の空白・制御文字なし"
        string url "https（http はループバックと localhost だけ）。パス・クエリにトークンが入りうるので、応答・ログ・台帳に出さない"
        string secret "署名の鍵（Issue #197）。空なら署名を付けない。書き込み専用で、応答・ログ・台帳に出さない（一覧は has_secret の真偽だけ）"
        string token "Authorization: Bearer のトークン（Issue #262）。空ならヘッダーを付けない。書き込み専用で、応答・ログ・台帳に出さない（一覧は has_token の真偽だけ）"
        string created_at "RFC 3339（UTC）"
    }
```

`id` は `dispatch_task` の `notify_id`・ペインのメモの `notify_to`（§2.2。指示文を送ったときに入れ替える）・outbox の件の `dest`（er-config.md §9）が指す。消した `id` を指す件は、送らずに諦める。

署名は、送り先に `secret` があるときだけ `[webhook] secret` と同じ形（`X-Swarm-Console-Signature: sha256=<本文の HMAC-SHA256>`）で付ける。鍵が無ければ署名なし。送り先に `token` があるときだけ `[webhook] token` と同じ形の `Authorization: Bearer <token>` を付ける。`[webhook]` の鍵・トークンは付けない。

