# ER / データモデル

本システムに RDB はない。永続データは次の表のファイルだけで、実行時の状態はメモリ上に持つ。このドキュメントはそれらのデータモデル（ファイルのスキーマ・関係・制約）を定める。実装時の構造体・バリデーションの根拠になる。

| 区分 | 実体 | 置き場 | 権限 |
|------|------|--------|------|
| 永続（書き込み） | メモと履歴 `notes.json` | `~/.local/share/swarm-console/notes.json` | 600 |
| 永続（書き込み） | `dispatch_task` の順番待ち `queue.json`（待ち中・予約中・失敗した依頼と、作業中の重複判定の記録・plugin つきで起動したペインの記録） | `~/.local/share/swarm-console/queue.json` | 600 |
| 永続（書き込み: CLI のみ） | トークン `tokens.toml` | `~/.config/swarm-console/tokens.toml` | 600（違えば起動拒否） |
| 永続（書き込み: CLI のみ。ロック専用で中身なし） | `tokens.toml` のロックファイル `tokens.toml.lock`（`token add`・`token set-notify`・`token revoke`・`pair`・`setup` が書く前に `flock` する。`token list` は作らない・開かない） | `~/.config/swarm-console/tokens.toml.lock` | 600 |
| 永続（人が編集。`setup` も書く） | 設定 `config.toml` | `~/.config/swarm-console/config.toml` | 644 以下（`setup` が新規に作るときは 600） |
| 永続（人が編集） | 条件のひな形 `profiles.toml` | `~/.config/swarm-console/profiles.toml` | 644 以下 |
| 永続（人が編集、任意） | レポートのテンプレート | `~/.config/swarm-console/templates/report.{ja,en}.md` | — |
| 永続（書き込み。`[webhook] url` か `[webhook.sessions."<名>"] url` を書いたときだけ） | webhook の台帳 `webhook-state.json` | `~/.local/share/swarm-console/webhook-state.json` | 600 |
| 外部が書く | 最終報告 `<位置>.md` | `/tmp/swarm-console/reports/` | エージェントが書く（置き場は自分の uid 所有の 0700・親フォルダも安全であることを起動時に検査） |
| 永続（書き込み: 自己更新のみ） | 旧バイナリの退避・試運転のマーカー・戻した版の記録 | `~/bin/swarm-console/swarm-console.{old,update-pending,update-failed}`（と一時の `swarm-console.new`） | 600（`.old`・`.new` は 755） |
| 実行時（メモリ） | スナップショット・ペイン状態 | プロセス内 | — |

この文書は 1 ファイル 300 行の上限（Linterly）のため、次のファイルに分けている。節番号は分割前の通し番号のまま、どのファイルでも同じ番号で引く。

- [ER / データモデル（本書）](er.md)：ファイル一覧、§1 全体 ER 図、§2 notes.json
- [ER：tokens.toml・実行時のペイン状態・順番待ち](er-runtime.md)：§3 tokens.toml、§4 実行時のペイン状態（メモリ）、§10 順番待ち（queue.json）、§11 通知先のマスター（swarm-console.db）
- [ER：config.toml ほか](er-config.md)：§5 config.toml、§7 最終報告ファイル、§8 自己更新のファイル、§9 webhook の台帳
- [ER：profiles.toml](er-profiles.md)：§6 profiles.toml
- [ER / データモデル 改訂履歴](er-history.md)

## 1. 全体ER図

```mermaid
erDiagram
    CONFIG ||--o{ SESSION : "sessions"
    CONFIG ||--o{ PANE_NAME : "pane_names"
    CONFIG ||--o{ AGENT_CONFIG : "agents"
    CONFIG ||--o{ TOKEN_REF : "tokens.toml を指す"
    TOKEN ||--o{ AUDIT_LOG : "client 名で記録"
    TOKEN }o--o{ SESSION : "allowed_sessions（省略は全部）"

    SESSION ||--o{ PANE : "tmux が持つ"
    PANE ||--o| PANE_STATE : "スナップショットが計算"
    PANE ||--o| PANE_NOTE : "tmux ID で結ぶ"
    PANE ||--o| REPORT_FILE : "位置で結ぶ"
    AGENT_CONFIG ||--o{ PANE_STATE : "アダプタが判定"

    PANE_NOTE ||--o{ NOTE_LOG : "log 直近 50"
    PANE_NOTE ||--o| REPORT_TO : "report_to"
    PANE_NOTE ||--o| APPROVAL : "approval"
    PANE_NOTE ||--o| HISTORY_ENTRY : "pane_close で移る"
    HISTORY_ENTRY ||--o{ NOTE_LOG : "log を持ち越す"

    PROFILE ||--o{ RULE : "rules（inherit_common = false なら共通を付けずこれだけ）"
    DISPATCH ||--|| PROFILE : "profile を選ぶ（merge は組み込み）"
    DISPATCH ||--o| PANE_NOTE : "note を保存"
```

- `CONFIG`・`PROFILE`・`AGENT_CONFIG` は人が編集する設定、`TOKEN` は CLI だけが書く、`PANE_NOTE`・`HISTORY_ENTRY`・`NOTE_LOG` は `notes.json`、`PANE`・`SESSION`・`PANE_STATE` は tmux とスナップショット由来の揮発データ。
- メモ（`PANE_NOTE`）のキーは tmux ペイン ID（`%12`）。位置の名前（`B4`）はレイアウトから導く別名なので、キーにしない。

## 2. notes.json

### 2.1 ファイル構造

```mermaid
erDiagram
    NOTES_FILE ||--o{ PANE_NOTE : "panes（キー: tmux ID）"
    NOTES_FILE ||--o{ HISTORY_ENTRY : "history（新しい順に 500）"
    PANE_NOTE ||--o{ NOTE_LOG : "log"
    PANE_NOTE ||--o| REPORT_TO : "report_to"
    PANE_NOTE ||--o| APPROVAL : "approval"
    HISTORY_ENTRY ||--o{ NOTE_LOG : "log"
    HISTORY_ENTRY ||--o| REPORT_TO : "report_to"
    HISTORY_ENTRY ||--o| APPROVAL : "approval"

    NOTES_FILE {
        int version "1"
        string tmux_server_start "tmux サーバーの起動時刻（#{start_time}）"
        object panes "tmux ID → PANE_NOTE"
        array history "HISTORY_ENTRY（新しい順）"
    }
```

```json
{
  "version": 1,
  "tmux_server_start": "1761896400",
  "panes": {
    "%12": {
      "from": "agent-b",
      "origin": "agent",
      "started_by": "かな",
      "report_to": {"kind": "agent", "name": "agent-b", "priority": true},
      "repo": "ousiassllc/funid",
      "items": ["#982"],
      "worktree": "/mnt/nvme/ousiassllc/funid-sweep-982",
      "branch": "sweep/issue-sweep-20261031-193532",
      "instruction": "/tmp/b4-funid-982.txt",
      "approval": {"text": "残りの1周のスイープをどんどんしていきたい", "via": "agent-b", "at": "2026-10-31T19:35:00+09:00"},
      "rules": ["マージしない", "dependabot PR に触らない"],
      "status": "CI 待ち",
      "next": "完了したら #983 を入れる",
      "resume_id": null,
      "memo": null,
      "updated_at": "2026-10-31T21:50:12+09:00",
      "log": [
        {"at": "2026-10-31T19:36:00+09:00", "text": "dispatch した"}
      ]
    }
  },
  "history": [
    {
      "pane_id": "%4",
      "pos": "B1",
      "agent": "omp",
      "title": "agent: funid #981",
      "closed_at": "2026-10-31T18:40:00+09:00",
      "closed_by": "pane_close",
      "from": "agent-a",
      "repo": "ousiassllc/funid",
      "items": ["#981"],
      "status": "PR 作成済み",
      "log": []
    }
  ]
}
```

### 2.2 PANE_NOTE（`panes[<tmux ID>]`）

```mermaid
erDiagram
    PANE_NOTE {
        string from "依頼元"
        string origin "始まったきっかけ（user | agent）"
        string started_by "始めた人・エージェントの名前"
        object report_to "報告先（REPORT_TO）"
        string repo "owner/name"
        array items "Issue・PR（#982 など）"
        string worktree "作業フォルダ"
        string branch "ブランチ"
        string model "起動時に指定したモデル"
        string thinking "起動時に指定した思考の強さ"
        string instruction "指示ファイルのパス"
        object approval "OK の原文（APPROVAL）"
        array rules "守ること"
        string status "いまの状況"
        string next "次にやること"
        string resume_id "エージェントのセッション ID"
        string memo "自由メモ"
        string accepted_via "受理の経路（task | manual。サーバーが書く）"
        string updated_at "RFC 3339（サーバーが付ける）"
        array log "NOTE_LOG（直近 50）"
    }
```

| キー | 型 | 必須 | 上限 | 説明 |
|------|-----|------|------|------|
| `from` | string | 任意 | 2000 字 | 依頼元（例：`agent-b`、`agent-a`、`オーナー`） |
| `origin` | string | 任意 | `user`・`agent` | 始まったきっかけ。`user`＝オーナーの指示、`agent`＝エージェントが自分の判断で始めた。どちらでもなければ空のまま（`null` と空文字は消す）。ほかの値は `invalid_args`。`from`（依頼元）とは別の項目で、`from` には混ぜない |
| `started_by` | string | 任意 | 2000 字 | 始めた人・エージェントの名前（例：`かな`）。自由な文字列 |
| `report_to` | object | 任意 | — | 報告先（§2.3） |
| `repo` | string | 任意 | 2000 字 | リポジトリ（`ousiassllc/funid`） |
| `items` | string[] | 任意 | 50 件・各 2000 字 | Issue・PR（`["#982"]`） |
| `worktree` | string | 任意 | 2000 字 | 作業フォルダ |
| `branch` | string | 任意 | 2000 字 | ブランチ名 |
| `model` | string | 任意 | 100 字・`^[A-Za-z0-9._:/@-]+$` | 起動時に指定したモデル（`pane_start`・`dispatch` が起動に成功したとき、指定があれば書く。`note_set` でも同じ検査で書ける。`null` と空文字は消す。ほかは `invalid_args`） |
| `thinking` | string | 任意 | 許可リスト | 起動時に指定した思考の強さ（`off`・`minimal`・`low`・`medium`・`high`・`xhigh`・`max`・`auto` のどれか。`null` と空文字は消す。ほかは `invalid_args`）。`claude` に渡した値は `--effort` の値 |
| `instruction` | string | 任意 | 2000 字 | 指示ファイルのパス |
| `approval` | object | 任意 | — | OK の原文（§2.3） |
| `rules` | string[] | 任意 | 50 件・各 2000 字 | 守ること |
| `status` | string | 任意 | 2000 字 | いまの状況（`CI 待ち`） |
| `next` | string | 任意 | 2000 字 | 次にやること |
| `resume_id` | string | 任意 | 2000 字 | 再開 ID（エージェントのセッション ID） |
| `memo` | string | 任意 | 4000 字 | 自由メモ |
| `accepted_via` | string | サーバー | `task`・`manual` | 受理の経路（Issue #180。P-132）。`dispatch_task` が受理したら `task`、`dispatch` が受理したら `manual`。受理したとき（`accepted: true`）にサーバーが書き（メモが無ければ作る。メモの保存に失敗しても送信は済んでいるのでエラーにせず WARN ログだけ）、同じペインで次に受理されたら上書きする。`note_set` では書けず・消せない（`invalid_args`・`details.reason: "read_only"`） |
| `notify_to` | string | サーバー | 通知先の ID（`nd_…`） | 最後に送った指示の通知先（Issue #195）。`dispatch_task` が指示文を送ったとき、その依頼の通知先 ID（依頼の `notify_id`、無ければ呼び出しのトークンの通知先。Issue #198）を入れる（どちらも無ければ消す）。`dispatch` が指示文を送ったときも消す（受理されなかった送信でも、送ったなら入れ替わる）。ペインを使い回しても前の依頼の通知先が残らないようにするためで、webhook の `pane.idle_report`（自動クローズの対象にならない依頼のもの）はこの ID の送り先だけに送る。`note_set` では書けない（`invalid_args`）。履歴へ移るときもそのまま移る |
| `updated_at` | string | サーバー | — | RFC 3339。`note_set`・`note_log` の書き込みで更新。クライアントは書けない |
| `log` | NOTE_LOG[] | サーバー | 50 行 | `note_log` と `send_escape` の自動記録 |

`dispatch_task` は `repo`・`items`（と起動時の `model`・`thinking`）のほか、`note` 引数で渡されたキーを受理したペインのメモに書く（`repo` はサーバーの値が勝つ。Issue #253）。

- キーの値が `null`／未設定は「空」。`note_set` で `null` を渡すと、その項目を消す（JSON から落とす）。
- `from`・`origin`・`started_by`・`repo`・`items`・`next`・`model`・`thinking`・`accepted_via`（値があるときだけ）が `panes_status`・`report` に要約として出る（`model`・`thinking` は `panes[]` のトップレベルにも同じ値で出る）。

### 2.3 REPORT_TO・APPROVAL・NOTE_LOG

```mermaid
erDiagram
    REPORT_TO {
        string kind "agent | email"
        string name "kind=agent のとき必須"
        bool priority "kind=agent、省略時 false"
        string to "kind=email のとき必須"
        string subject "kind=email"
        string reply_to_id "kind=email"
    }
    APPROVAL {
        string text "OK の原文（必須）"
        string via "誰経由か"
        string at "RFC 3339"
    }
    NOTE_LOG {
        string at "RFC 3339（サーバーが付ける）"
        string text "1 行（500 字まで、改行不可）"
    }
```

| 実体 | 検証 |
|------|------|
| `REPORT_TO` | `kind` は `agent` か `email`。`agent` は `name` 必須。`email` は `to` 必須（`@` を含む）。それ以外のキーは拒否 |
| `APPROVAL` | `text` 必須（2000 字まで）。`at` は RFC 3339 として解釈できること |
| `NOTE_LOG` | `text` は改行を含まない 1 行、500 字まで。50 行を超えたら古いものから落とす |

### 2.4 HISTORY_ENTRY（`history[]`）と制約・上限

```mermaid
erDiagram
    HISTORY_ENTRY {
        string pane_id "閉じたときの tmux ID"
        string pos "閉じたときの位置"
        string agent "omp | claude | codex | null"
        string title "閉じたときのタイトル"
        string closed_at "RFC 3339"
        string closed_by "pane_close | vanished | tmux_restart"
        string from "PANE_NOTE の項目を持ち越す"
        string origin "同上"
        string started_by "同上"
        string repo "同上"
        array items "同上"
        string accepted_via "同上"
        array log "NOTE_LOG（持ち越し）"
    }
```

`HISTORY_ENTRY` は `PANE_NOTE` の全項目（`updated_at` を含む）に、上表の閉じたときの情報を足したもの。

| 制約 | 内容 |
|------|------|
| 履歴の上限 | 500 件。超えたら古いものから落とす（新しい順に並べて末尾を切る） |
| 現行メモのキー | tmux ペイン ID（`%` ＋ 数字）。`panes` に存在するのは、スナップショットに現存するペインのメモだけ |
| 書き込み方式 | 同一ディレクトリの一時ファイルに書く → `fsync` → `rename`。ファイル権限 600、ディレクトリ 700。プロセス内の排他ロックで直列化 |
| 壊れたファイル | 読み込めなければ `notes.json.corrupt-<時刻>` に退避し、空で開始して警告ログ |
| 秘密の拒否 | 文字列項目（キー名を除く全ての値、`log.text` も）が P-14 のパターンに当たれば書き込み全体を拒否（`secret_detected`、値は出さない）。部分的に書かない |
| 型の検証 | 未知のキー・型違いは `invalid_args`。`updated_at`・`log`・`accepted_via` はクライアントから書けない（`accepted_via` は `details.reason: "read_only"`） |
| ペインの消滅 | スナップショットで 2 回連続で存在しないペインのメモは `closed_by: "vanished"` で履歴へ移す。`tmux_server_start` が変わっていたら、現行メモを全部 `closed_by: "tmux_restart"` で履歴へ移す（ID の再利用による取り違え防止） |
| 履歴の検索 | `note_history` は線形検索（500 件）。`repo` は完全一致、`from` は完全一致、`origin` は完全一致、`started_by` は完全一致、`items` は指定要素をすべて含むもの。指定したものは AND で絞る。インデックスは持たない |

## 改訂履歴

1 ファイル 300 行の上限のため、[ER / データモデル 改訂履歴](er-history.md) に分けている。
