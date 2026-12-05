# API 仕様：レポート・指示・prompts・resources・上限

[API 仕様](endpoints.md) の続き。§5 ツールのうち、§5.5 `report`・§5.6 `dispatch`・§5.7 `dispatch_task` と順番待ちのツール、さらに §6 prompts と resources、§7 上限一覧を定める。

改訂履歴は [API 仕様（本書）](endpoints.md#改訂履歴) にまとめてある。

## 5. ツール（続き）

### 5.5 `report`

| 引数 | 型 | 必須 | 説明 |
|------|-----|------|------|
| `format` | string | 任意 | `markdown`（既定）・`json` |
| `pane` | string | 任意 | 指定すると 1 ペインの詳しい版 |
| `session` | string | 任意 | [API 仕様 §4.1](endpoints.md#41-session-引数と許可セッション)。ペインに関する項目をそのセッションだけに絞る |
| `lang` | string | 任意 | `ja`（既定、`default_lang` で変更）・`en` |

- `markdown`：`content[0].text` に機能要件 §5.3 の markdown 本文を入れる（他のキーは足さない）。ツールの説明に「返った markdown に手を加えずそのまま表示する」と書く。ペインの表は、どれかのペインに起動時の `model`・`thinking`（メモの値）があるときだけ、エージェントの右に列「モデル」「思考」（`en` は `Model`・`Thinking`）を足す。指定のないペインのセルは空文字（`—` にしない）。どのペインにも無ければ列は出さない（表の形は今までのまま。FR-REP-20）。
- `json`：`panes_status` と同じ構造に、要対応の一覧と、足した値（使用状況・メモリ・CPU・スワップ・ディスク・更新確認・ログイン期限）を入れる。言語に依存しない。値は全部スナップショットに入った値（FR-REP-10）。
- `session`：`panes`・`layout`・`attention` のペインの項目・`warnings` を、決まったセッションだけに絞る（`pos` はセッション内の位置。`report_waiting` の `detail` のパスのファイル名は全体の位置から付く。§4.1）。`host`・`usage`・`omp`・`update`・`auth` と、ログインの要対応（`auth_expired`・`auth_expiring`）は絞らず全体の値を入れる。markdown も同じ（ペインの表・要対応のペインの項目・警告だけがそのセッション。見出し・使用状況は全体）。`pane` と一緒に指定したときは、`pane` をそのセッションの中で解決する（§4.1）。許可セッションが 2 つ以上のトークンが `session` を省略すると `session_required`。

```json
{
  "at": "2026-10-31T22:10:05+09:00",
  "host": {
    "load1": 98.2, "mem_free_gb": 41.3,
    "mem": {"available": true, "total_gb": 128.0, "used_gb": 86.7, "used_percent": 68},
    "cpu": {"available": true, "used_percent": 42},
    "swap": {"available": true, "total_gb": 8.0, "used_gb": 0.4, "used_percent": 5},
    "disk": [
      {"mount": "/", "available": true, "free_gb": 120, "total_gb": 450, "used_percent": 73},
      {"mount": "/mnt/nvme", "available": true, "free_gb": 830, "total_gb": 3700, "used_percent": 78}
    ]
  },
  "layout": {"rows": 2, "cols": [4, 4]},
  "panes": ["... panes_status と同じ（elapsed を含む）"],
  "attention": [
    {"kind": "asking", "pane": "T2", "detail": "(2) の Go での範囲をどうしますか？"},
    {"kind": "stalled", "pane": "B3", "detail": "20m"},
    {"kind": "report_waiting", "pane": "T1", "detail": "/tmp/swarm-console/reports/T1.md"},
    {"kind": "auth_expired", "pane": "", "detail": "claude"},
    {"kind": "auth_expiring", "pane": "", "detail": "codex"}
  ],
  "usage": {
    "status": "ok", "reason": null, "fetched_at": "2026-10-31T22:09:30+09:00",
    "claude": [
      {"account": "acct-a", "reason": null,
       "five_hour": {"available": false, "used": null, "unit": null, "status": null, "resets_at": null},
       "seven_day": {"available": true, "used": 48, "unit": "percent", "status": "ok", "resets_at": "2026-11-01T07:00:00+09:00"}},
      {"account": "acct-b", "reason": "without_usage",
       "five_hour": {"available": false, "used": null, "unit": null, "status": null, "resets_at": null},
       "seven_day": {"available": false, "used": null, "unit": null, "status": null, "resets_at": null}}
    ],
    "cursor": [
      {"account": "acct-a", "reason": null, "window": "monthly",
       "models": {"available": true, "used": 0.0, "unit": "percent", "status": "ok", "resets_at": "2026-12-01T09:00:00+09:00"}},
      {"account": "acct-b", "reason": null, "window": "weekly",
       "models": {"available": true, "used": 0.0, "unit": "usd", "status": "ok", "resets_at": "2026-11-02T09:00:00+09:00"}}
    ],
    "codex": [
      {"account": "acct-a", "reason": null,
       "five_hour": {"available": true, "used": 0.0, "unit": "percent", "status": "ok", "resets_at": "2026-11-02T03:09:00+09:00"},
       "seven_day": {"available": true, "used": 2.0, "unit": "percent", "status": "ok", "resets_at": "2026-11-04T09:00:00+09:00"}}
    ]
  },
  "omp": {"status": "up_to_date", "current": "18.14.2", "latest": "18.14.2", "reason": null, "checked_at": "2026-10-31T09:00:00+09:00"},
  "update": {"status": "up_to_date", "current": "v0.1.5", "latest": "v0.1.5", "checked_at": "2026-11-01T12:00:00+09:00", "apply": {"state": "idle"}},
  "auth": {"agents": [
    {"agent": "omp", "status": "unknown", "expires_at": null},
    {"agent": "claude", "status": "expired", "expires_at": null},
    {"agent": "codex", "status": "expiring_soon", "expires_at": "2026-11-01T08:10:00+09:00"}
  ]},
  "warnings": []
}
```

同じスナップショット・同じ `session` なら、クライアントによらず同じ出力（FR-REP-7）。

#### 足した値の形

`host.mem`・`host.cpu`・`host.swap`・`host.disk[]`・`usage`・`omp`・`update` は `report` の JSON と `host_status` で共通（`host_status` では `host.` を付けず、`mem`・`cpu`・`swap`・`disk` として直下に返す。FR-REP-17）。`auth`・`attention[]` は `report` の JSON だけで、`host_status` は返さない（ログイン期限は `agent_auth_status`）。

| キー | 形 | 取れないとき |
|------|-----|-------------|
| `host.mem` | `{available, total_gb, used_gb, used_percent}`（GB は小数 1 位、率は整数）。`used_gb` は `MemTotal − MemAvailable`、`used_percent` は `100 × used ÷ total` の整数。`host.mem_free_gb`（`MemAvailable`）は互換のため今までどおり返す（`used_gb + mem_free_gb ≒ total_gb`）。取り方は [report-values.md §3](../architecture/report-values.md#3-サーバー負荷issue-23) | `available: false`・数値は `null`（`/proc/meminfo` を読めない・項目がない・数値が不正なとき・`MemTotal` が 0 以下のとき・`MemAvailable` が `MemTotal` より大きいとき。メモリが読めなくても `host` の `load1` などほかの値は読めたまま。`host.mem_free_gb` は読めたときはその値、読めないときは `0` なので、読み手は `mem.available` を見る（`panes_status` の `host.mem_free_gb` も同じく 0 になり、そちらには `available` に当たる印がない）。P-95） |
| `host.cpu` | `{available, used_percent}`（整数 0〜100） | `{"available": false, "used_percent": null}`（起動後の最初のサンプルなど。取り方は [report-values.md §3](../architecture/report-values.md#3-サーバー負荷issue-23)） |
| `host.swap` | `{available, total_gb, used_gb, used_percent}`（GB は小数 1 位、率は整数）。スワップ無しは `total_gb: 0`・`used_percent: 0` | `available: false`・数値は `null` |
| `host.disk[]` | 既存の `mount`・`free_gb` に `available`・`total_gb`・`used_percent`（整数）を足す。要素は `disk_mounts` の順 | そのマウントを残し `available: false`・数値は `null` |
| `usage` | 下の表 | `status` と `reason` で示す |
| `omp` | 下の表 | `status: unknown` と `reason` |
| `update` | `host_status.update` と同じ（[§5.3](endpoints-state.md#53-サーバーの状態)） | 同じ |
| `auth`（`report` のみ） | `agent_auth_status` と同じ（`agent`・`status`・`expires_at`）。順は `omp`・`claude`・`codex` | `status: unknown`・`expires_at: null` |
| `attention[]`（`report` のみ） | 既存の 3 キー `kind`・`pane`・`detail`（どれも文字列）のまま。ログインの項目は `pane` を `""`、`detail` をエージェント名（`omp`・`claude`・`codex`）にする。期限の日時は `auth` の同じエージェントの `expires_at` を見る | — |

- `attention[].kind` は `asking`・`stalled`・`report_waiting`・`auth_expired`・`auth_expiring`。並びは、ペインの項目（質問待ち → 止まってそう → 報告待ち、各ペインの並び順）のあとに `auth_expired` → `auth_expiring`（それぞれ `auth.agents` の順）。`unknown` は入れない（FR-REP-16）。
- `pane` を指定した JSON では、`panes` と、ペインの項目（`asking`・`stalled`・`report_waiting`）はそのペインだけに絞る。`auth_expired`・`auth_expiring`・`usage`・`omp`・`update`・`auth`・`host` はペインに属さないので絞らず、全体の版と同じ値を常に入れる（markdown の詳しい版が、見出し・要対応・使用状況を全体の版と同じに出すのと同じ。FR-REP-16）。並びは変わらない（ペインの項目 → ログイン）。
- 既存の `attention[]` のキー・型は変えない（`pane` は常に文字列。ログインの項目だけ空文字列）。

`usage` のキー：

| キー | 内容 |
|------|------|
| `status` | `ok`（最後の取得が成功）・`stale`（最後の取得が失敗、前の成功分を残す）・`unavailable`（成功が一度も無い。アカウントは空）・`pending`（起動後まだ取得していない。アカウントは空）・`disabled`（`usage_check = false`。アカウントは空） |
| `reason` | `stale`・`unavailable` のとき `not_found`・`timeout`・`exec`・`parse`。それ以外は `null` |
| `fetched_at` | 最後に成功した取得の時刻（RFC 3339）。成功が無ければ `null` |
| `claude[]` | `account`・`reason`・`five_hour`・`seven_day`。`omp` が返した Claude のアカウントを全部出す（`account` の昇順） |
| `cursor[]` | `account`・`reason`・`window`（`monthly`・`weekly` など。枠が無ければ `null`）・`models` |
| `codex[]` | `account`・`reason`・`five_hour`・`seven_day` |
| 枠（`five_hour` など） | `available`・`used`（小数 1 位）・`unit`（`percent`・`usd`）・`status`（`ok`・`exhausted`・`unknown`）・`resets_at`（RFC 3339。無ければ `null`）。取れない枠は `available: false` で残り、ほかは `null` |
| `reason`（アカウントごと） | そのアカウントの値が取れない・名前が作れない理由。文字列の決まった値だけ：`without_usage`（`omp` の `accountsWithoutUsage` から来たアカウント。2 枠とも取得できず）・`no_email`（メールが空で、名前を `account-N` にしたアカウント）。どちらでもなければ `null`。両方に当てはまるときは `without_usage`。メール・`accountId`・`orgId`・`omp` の出力の文面は入れない（FR-REP-18）。読み手は知らない値を「取得できません」と扱う（値は将来足すことがある）。markdown には出さない。`host_status.usage` も同じ |

`omp` のキー：`status`（`up_to_date`・`update_available`・`unknown`・`pending`・`disabled`）、`current`・`latest`（`X.Y.Z` の形に合うものだけ。無ければ `null`）、`reason`（`unknown` のとき `not_found`・`timeout`・`exec`・`parse`、ほかは `null`）、`checked_at`（最後に確認した時刻。まだなら `null`）。

### 5.6 `dispatch`（`/ops` のみ）

| 引数 | 型 | 必須 | 説明 |
|------|-----|------|------|
| `pane` | string | 必須 | `shell` または `idle` のペイン |
| `session` | string | 任意 | [API 仕様 §4.1](endpoints.md#41-session-引数と許可セッション)。`pane` はこのセッションの中で解決する |
| `agent` | string | 必須 | `omp`・`claude`・`codex`。`idle` のペインで実際のエージェントと違えば `invalid_args` |
| `cwd` | string | `shell` のとき必須 | `pane_start` と同じ規則。`idle` のペインでは無視（省略可） |
| `title` | string | `shell` のとき必須 | `pane_start` と同じ規則 |
| `command` | string | 任意 | 1 行目のスラッシュコマンド（例：`/issue-sweep #982 --single-pr --base main`）。改行・制御文字不可。`profile` が `merge` 以外で、トークン（空白で区切る）のどれかが `/merge-closeout` のときは `merge_profile_required`（何も送らない。自動では `profile` を切り替えない。Issue #175） |
| `task` | string | 必須 | やることの本文 |
| `profile` | string | 必須 | `profiles.toml` のプロファイル名（`sweep`・`fix`・`investigate`・`merge` ほか）。`merge` はマージを頼む組み込みの profile で、共通の条件を付けない（[条件の一覧](../requirements/functional-report.md#71-条件の初期値)）。マージを頼めるのは `merge` だけ |
| `extra_rules` | string[] | 任意 | 追加の条件（各 1 行） |
| `note` | object | 任意 | メモ（`note_set` の `set` と同じ項目）。一緒に保存する |
| `model` | string | 任意 | `shell` から起動するときの起動時のモデル。規則・旗は [`pane_start`](endpoints-pane.md#pane_start) と同じ。省略（または `null`）で旗なし |
| `thinking` | string | 任意 | 同じく起動時の思考の強さ。`claude` は `--effort`、`codex` は指定不可（`thinking_not_applicable`）。省略（または `null`）で旗なし |

```json
{
  "ok": true, "state": "working", "accepted": true,
  "started": true,
  "sent": "/issue-sweep #982 --single-pr --base main\n\n## やること\n...\n\n## 条件\n- コミットは必ず ...\n",
  "note_saved": true
}
```

`shell` から `model`・`thinking` を指定して起動したときだけ、応答に `model`・`thinking`（指定したものだけ）・`start_command`（実際に送った 1 行）が `note_saved` の次に足され、`note` と合わせてメモの `model`・`thinking` に書く（同じ項目を `note` に書いていたら起動時の指定が勝つ）。起動に失敗（`ok: false`）して指示文を送らなかったときは、送った `start_command` は返すがメモは書かない。`start_command` は監査ログに残さない。

#### 指示文の組み立て

```
<command>                       ← 指定があれば 1 行目（なければ省略）

## やること
<task>

## 条件
- <共通の条件 1>                 ← inherit_common = false のプロファイルでは、共通の条件 1〜9 は付かない
...
- <共通の条件 9>
- <プロファイルの条件>
- <extra_rules の各行>
```

- 共通の条件 → プロファイルの条件 → `extra_rules` の順。ただし `inherit_common = false` のプロファイル（組み込みの `merge` など）は共通の条件を付けず、プロファイルの条件 → `extra_rules` の順（Issue #175）。`{report_path}` は最終報告ファイルの実パス（`/tmp/swarm-console/reports/<位置>.md`）に置換。`<位置>` はセッション内の位置ではなく全体の位置（既定セッションは `T1`、それ以外は `1:T1`）で、`:`・`/`・`\` は `_` にする（例 `1:T1` → `1_T1.md`。別のセッションのファイルが衝突しない。[er-config §7](../architecture/er-config.md#7-最終報告ファイル)）。
- 見出し（`## やること`・`## 条件`）と `profiles.toml` の条件文以外の文は足さない。人の名前・経緯は入れない。
- 組み立て後の全文は 8000 字以内。`forbidden_control_char`（`\n`・`\t` 以外）・`text_too_long`・`secret_detected`（`note`）はここで検出し、何も送らない。

- 共通の条件 8（`merge` では最後の条件）は、最終報告の先頭に `## 要点` ブロックを書く指示で、最初の項目は状態行（`- 状態: 完了`・`- 状態: 判断待ち`・`- 状態: 失敗` のどれか。Issue #180）、続くキーは「やったこと」「結果」「悠太さんに聞きたいこと」「次の一手」（無いときは「なし」）。共通の条件 9 は「状態: 完了と書く前にバックグラウンドのジョブを終わらせる」。書かれた要点は [`report_read`](endpoints-pane.md#report_read) の `summary` と `pane.idle_report` の `summary` で返る（Issue #176）。
- `send_text` の `task`（追加の指示。FR-DIS-9）は `profile: merge` を受けず `invalid_args`（`details.field = "profile"`）にする。マージを頼めるのは `dispatch`（と `dispatch_task`）だけ。
- profile の一覧と、各 profile が付ける条件は [機能要件 §7.1](../requirements/functional-report.md#71-条件の初期値) にある。設定の正本は [ER §6](../architecture/er-config.md#6-profilestoml)。

#### 手順と拒否

| ペインの状態 | 動き |
|-------------|------|
| `shell`（`model`・`thinking` なし） | `pane_start`（`cwd`・`title`）→ `idle` を待つ → 指示文を送る。`started: true` |
| `shell`（あり） | 同じ値で `pane_start` → 指示文を送る。`started: true`。値が不正なら何も送らない（`invalid_model`・`invalid_thinking`・`thinking_not_applicable`。ペインの状態を見る前に決まる） |
| `idle`（なし） | そのまま指示文を送る。`started: false` |
| `idle`（`model` または `thinking` あり。どちらか一方でも） | `start_options_not_applicable`。tmux へキーもペーストも送らず、古い最終報告も移さず、メモも更新しない |
| `working`・`asking`・`stalled`・`unknown` | `invalid_state`（何も送らない）。`model`・`thinking` の有無で緩めない |
| `dispatch_task` が予約中（`starting`）、または受理して作業中のペイン | `invalid_state`（`details.state` は `starting`・`working`。何も送らない）。`dispatch_task` と同じサーバーのロックで判定する（§5.7） |

送る前に、そのペインの古い最終報告ファイルを `archive/` へ移す。送ったあと（omp の貼り付け確認メニューが開いていれば閉じてから Enter を送る。閉じなければ `sent: true`・`ok: false`・`accepted: false`。`send_text` と同じ。Enter から 2 秒たっても画面が `idle` のままなら、期限の中で 2 秒おきに Enter を送り直す。Issue #101。この期限は、`dispatch` が omp を起動した直後（`started: true`）に限り `start_timeout`（既定 30 秒）まで延びる。Issue #103。送り直しは回数と経過時間をログに残す）、受理を確認し、`note` があれば保存して `note_saved` に入れる。**Issue #180 の追加（P-132）**：（1）呼べるクライアントは `config.toml` の `[ops] manual_dispatch_clients` で限れる。ないクライアントは、引数の検証より前に `manual_dispatch_forbidden`（`details.use: "dispatch_task"`。何も送らず、メモも書かない。[§3.2](endpoints.md#32-エラーコード)。キーが無い既定は全員に許す）。（2）自動クローズの引数 `autoclose` は無い。渡すと（`true`・`false` のどちらでも）`invalid_args`（`details.field: "autoclose"`）で、何も送らない。手で流したペインは自動クローズの対象にならず、そのペインの前の `dispatch_task` の対象は外れる（[§5.8](endpoints-autoclose.md#58-自動クローズissue-177180)）。（3）受理されたら（`accepted: true`）メモに `accepted_via: "manual"` を書く（`note`・`model`・`thinking` が無くてもメモができる。`note_set` では書けない。保存に失敗しても WARN ログだけ）。

### 5.7 `dispatch_task` と順番待ち（Issue #177）

#### `dispatch_task`（`/ops` のみ）

`repo`・`skill`・`issues`（`merge-closeout` は `pr`・`head`）・`comment` から、空きペインを選んで `dispatch` と同じ組み立て（`render.Dispatch`）・送信で依頼する。git・worktree はサーバーでは扱わない（NFR-SEC-7 のまま）。

| 引数 | 型 | 必須 | 説明 |
|------|-----|------|------|
| `session` | string | 任意 | [API 仕様 §4.1](endpoints.md#41-session-引数と許可セッション)。空きペインを探す・依頼を持つセッション |
| `repo` | string | 必須 | `owner/name` |
| `base` | string | 任意 | ベースブランチ。`command` に `--base <base>` として付く（`merge-closeout` には付けられない） |
| `skill` | string | 必須 | `issue-sweep`→`sweep`、`bug-fix-wt`→`fix`、`merge-closeout`→`merge`、調査系 16 個（`code-review`・`code-review-en`・`code-review-git`・`code-review-git-en`・`doc-drift`・`doc-drift-en`・`doc-drift-git`・`doc-drift-git-en`・`spec-audit`・`spec-audit-en`・`spec-audit-git`・`atomic-review`・`halt-review`・`halt-review-en`・`design-review`・`design-review-en`）→`investigate`。それ以外（`pr-merge`・`merge-chain`・未知）は `invalid_args`（`details.field` は `skill`）。勝手に `merge` にはしない |
| `issues` | integer[] | `issue-sweep`・`bug-fix-wt` は必須 | Issue 番号（1 以上・重複なし・20 個まで）。調査系は省略できる（リポジトリ全体）。`merge-closeout` に付けると `invalid_args` |
| `comment` | string | 任意 | 末尾の追加条件になる（1 行 1 条件。`extra_rules` と同じ検証）。先頭に並べた値なしのフラグ（`--single-pr` など）は `command` にも写る。`--base`・`--base=` は、`comment` のどこに書いても `invalid_args`（`details.field = "comment"`。`--baseline` など別の語には当たらない。ベースは `base` 引数）。`wait` の判定には使わない |
| `agent` | string | 必須 | `omp`・`claude`・`codex`。`idle` のペインは同じエージェントが起動しているものだけを空きとみなす（`cwd` も同じときだけ） |
| `cwd` | string | 必須 | リポジトリ直下の、許可されたフォルダの下の既存ディレクトリ。省略は `invalid_args`（`details.field = "cwd"`）。`idle` のペインは、いまの作業フォルダがこの `cwd` と同じときだけ使う（違えば選ばず次の空きへ。空きが無ければ待つ。`cd` は送らない）。`pane_start` と同じ `CheckCWD`（無い・許可外は `forbidden_path`。git は走らない）。キューに入れる前に検証する |
| `title` | string | 任意 | 省略すると `{リポ名} {skill} {PR #n または #issues}`（例 `nefos-spec merge-closeout PR #175`）。省略した既定が 80 字を超えるときは、入らない後ろの Issue を `他 N 件` にまとめる（それでも超えるときは 80 字で切る。省略で `invalid_args` にしない）。渡す title は 80 字まで・制御文字なし |
| `model`・`thinking` | string | 任意 | 規則は `pane_start` と同じ。`agent` が `omp` のとき、省略すると `anthropic/claude-sonnet-5-5`・`high`。`shell` から起動するときだけ旗になる（`idle` のペインには渡さない） |
| `wait` | boolean | 任意 | 既定 `true`。空きが無いとき `true` なら順番待ち、`false` ならすぐ `no_free_pane` |
| `pr`・`head` | integer・string | `merge-closeout` のとき必須 | PR 番号（1 以上）と、head の 40 桁の小文字 hex の完全 SHA。短い SHA・大文字・桁違いは `invalid_args`。ほかの skill に付けると `invalid_args` |
| `close` | string | 任意（`merge-closeout`） | close する Issue 番号を `"#120 #121"` の形で。文字列だけ（配列・数値・形違いは `invalid_args`）。省略と空文字は 1 件も close しない |
| `yes` | boolean | 任意（`merge-closeout`） | `true` で `command` に `--yes` を付ける |
| `autoclose` | boolean | 任意 | 既定 `true`。`false` なら受理しても自動クローズの対象にしない（自動クローズの対象は `dispatch_task` が受理したペインだけ。手で流す `dispatch` は対象外で `autoclose` を取らない。Issue #180）。受理したらメモに `accepted_via: "task"` を書く |

組み立て（`dispatch` の「指示文の組み立て」と同じ形）：

| 項目 | 内容 |
|------|------|
| `command` | `issue-sweep` など：`/<skill> #<issue>… <comment 先頭のフラグ>… [--base <base>]`（例 `/issue-sweep #172 #173 --single-pr --base main`）。`merge-closeout`：`/merge-closeout <pr> --head <sha> [--close "#N #M"] [--yes]`（スキルの呼び出し。自動の挿入ではない）。`merge-closeout` 以外の `command` に `/merge-closeout` は付かない |
| `task` | 固定の短い 1 文（`<repo> の #<n>… を <skill> で扱う（ベース <base>）。` または `<repo> の PR #<n> をマージする。`）。人の名前・経緯は足さない |
| 条件 | 同じ `skill`＋`issues`（または `pr`）＋`comment`＋ペインなら `dispatch` と同じ順・同じ文面（共通 → profile → `comment` の各行）。`merge` は共通を付けない |
| `note` | `repo` と `items`（`#172`・`PR #175`）。送信後に保存し（P-23）、`shell` から起動したときは `model`・`thinking` も書く |

応答はすぐ返る。順番待ちに入れたとき：

```json
{"ok": true, "queue_id": "q_0123456789abcdef0123456789abcdef", "state": "waiting", "position": 2}
```

空きペインへ流したとき（`dispatch` の応答に `queue_id`・`pane` を足した形。`state` はペインの状態、`started` は `shell` から起動したか）：

```json
{"ok": true, "queue_id": "q_...", "state": "working", "pane": "T2", "accepted": true, "started": false,
 "sent": "/issue-sweep #172 --single-pr --base main\n\n## やること\n...", "note_saved": true}
```

受理されなかった（`accepted: false`）ときは、そのペインを `pane_close` と同じ経路で閉じ、`shell` から 1 回だけ再送する（応答は再送の結果。受理されれば上の形）。再送も受理されなかった・閉じられなかったときは `ok: false`・`state: "failed"`、送れなかった（`tmux_error` など）ときはそのエラー（`details.queue_id` つき）。いずれも予約を解除し、依頼は `failed`（`queue_get` の `reason` は `not_accepted`・`close_failed`・`interrupted` かエラーコード）になる。

| 拒否 | エラー |
|------|--------|
| 引数・指示文・`cwd`・メモの検証に落ちた | `invalid_args`・`forbidden_path`・`forbidden_control_char`・`text_too_long`・`secret_detected` など。何も送らず、キューにも入れない |
| 同じ依頼がある | `duplicate_request`（`details.queue_id`・`state`・`pane`）。`comment`・`title`・`base` が違っても同じ依頼 |
| 空きが無く `wait: false` | `no_free_pane` |

#### 空きペインの選び方と共通のロック

- 空きは `shell` と `idle` を区別せず、`session` のペインを T1→T2→T3→T4→B1→B2→B3→B4 の順に見て最初の 1 つ。`idle` は、`agent` と同じエージェントが起動していて、いまの作業フォルダが依頼の `cwd` と同じものだけ（違うペインは飛ばす。`shell` は `cwd` へ移って起動するので `cwd` を問わない）。予約中（`starting`）と、`dispatch_task` が受理して作業中のペインは除く。順番待ちがあるときは、先に入れた依頼から流す（あとから来た依頼が追い越さない）。
- 空き→予約中→作業中は、サーバーの 1 つのロックで一度に切り替える。tmux への送信はロックを持たずに行い（予約をロック内で確定 → 送信 → 結果をロック内で反映）、送信の間も別のペインの操作は止まらない。
- 既存の `dispatch`（`pane` 指定）も同じロックの対象で、そのペインが予約中・作業中なら `invalid_state`（§5.6）。

#### `queue_list`（`/report`・`/ops`）

引数なし。許可セッションの依頼を作った順に `{"queue": [...]}` で返す。1 件は `queue_id`・`position`（`waiting`・`starting` の順番。1 から。`failed` は付かない）・`queued_at`（RFC 3339）・`repo`・`skill`・`issues`（`merge-closeout` 以外）または `pr`＋`head`・`title`・`state`。`state` は `waiting`・`starting`（予約から受理まで）・`failed` だけで、受理された依頼は載らない（ペインの `state` が `working`）。`comment` 全文は載せない。

#### `queue_get`（`/report`・`/ops`）

`queue_id`（必須。`q_` ＋ 32 桁の小文字 hex。形違いは `invalid_args`）の依頼を 1 件返す。`queue_list` の項目に、`session`・`base`・`comment` 全文・`agent`・`cwd`・`model`・`thinking`・`profile`・`command`・`task`・`pane`（`starting`・`failed` のとき）・`failed_at`・`reason`（`failed` のとき）を足す。無い・許可外のセッションの依頼・受理されて一覧から外れたものは `not_found`。

#### `queue_cancel`（`/ops` のみ）

`queue_id`（必須）の依頼を取り消す。消せるのは `waiting` と `failed`。`failed` を消すと、その鍵はすぐ重複判定から外れる（消していない `failed` は 7 日残る）。

```json
{"ok": true, "canceled": true, "queue_id": "q_..."}
{"ok": false, "canceled": false, "queue_id": "q_...", "state": "starting", "pane": "T1"}
```

`starting`（`state: "starting"`）と、受理されてペインが作業中（`working`・`asking`・`stalled`。`state: "working"`）の依頼は消さず `ok: false`。`pane` は予約中・作業中のペインの位置。動いている omp には何も送らない（Esc も送らない）。無い・許可外のセッションの依頼は `not_found`。

#### 順番待ちの自動消化・再送・再起動

- 空きペインが無いときの `waiting` は、ペインが空いたら（スナップショットを作るたびの観測、または待ちの変化で）自動で流れる。同じセッション・同じエージェントの待ちは作った順で、1 つのペインに流れる依頼は 1 件だけ。サーバーの起動時にも 1 回流す。GitHub には問い合わせない（FR-DIS-16）。
- `accepted: false` は、そのペインを閉じて 1 回だけ再送する。再送の回数（`resends`）は `queue.json` に保存し、再起動で戻らない。再送も失敗したら `failed` にしてペインを空きに戻し、次の待ちを流す。同じ依頼を並べ直さない。閉じようとしたらペインがもう作業中（`working`・`asking`・`stalled`）なら、重ねて送らず受理として扱う（FR-DIS-17）。
- 再起動のとき `starting` だった依頼：送り始めていなければ `waiting` に戻し、送り始めていてペインが作業中なら受理済み、それ以外（`idle`・`shell`・`unknown`・ペインなし）は送ったか確かめられないので再送せず `failed`（`reason: interrupted`）にする（FR-DIS-18）。

#### イベント（`queue.started`・`queue.failed`）

流れ始めたとき（ペインを予約して送り始めた。再送では増やさない）に `queue.started`、`failed` になったときに `queue.failed` を出す（FR-DIS-19）。ログには常に出す（`queue_id`・`pane`・`failed` は `reason`）。`[webhook]` を設定していれば、`pane.idle_report`・`pane.asking` と同じ送り先（依頼の `session` の `[webhook.sessions."<名>"]`、無ければ `[webhook]`）・署名・`Authorization`・再送・台帳で、依頼ごと・イベントごとに 1 件 POST する（FR-STATE-14・15。P-128）。`event_id` は `event` と `queue_id` から決まり、再送・再起動後も本文は 1 バイトも変わらない。

```json
{"event": "queue.failed", "event_id": "evt_…", "session": "0", "pane": "T2", "pane_id": "%3",
 "queue_id": "q_0123456789abcdef0123456789abcdef", "repo": "ousiassllc/swarm-console", "skill": "issue-sweep",
 "issues": [172, 173], "pr": 0, "title": "swarm-console issue-sweep #172 #173", "reason": "not_accepted", "at": "2026-11-29T01:00:00Z"}
```

| 項目 | 内容 |
|------|------|
| `event` | `queue.started` か `queue.failed` |
| `pane`・`pane_id` | セッション内の位置（`T2`。固定名があればそれ）と tmux のペイン ID（`%3`）。`pane.idle_report` と同じ |
| `issues`・`pr` | `issues` は `merge-closeout` のとき `[]`、`pr` は `merge-closeout` 以外のとき `0` |
| `reason` | `queue.failed` の固定の理由コード：`not_accepted`（再送しても受理されない）・`close_failed`（再送の前にペインを閉じられない）・`interrupted`（再起動のとき、送ったか確かめられなかった）・送信のエラーコード（`tmux_error` など）。`queue.started` は `""` |
| `at` | 流れ始めた・`failed` になった時刻（RFC 3339・UTC） |
| 載せないもの | `comment`・`task`・`note`・`head`・`cwd`・最終報告・トークン・`url`・署名の鍵（全文は `queue_get` だけ。NFR-SEC-18） |

**決定事項（Issue #175・#177。P-130）**：（1）`queue_cancel` は `waiting` と `failed` を消せる（`starting` と、作業中の `working`・`asking`・`stalled` は消さない。前の「待ち中だけ消せる」「`failed` は消さない」は置き換え）。（2）自動クローズの対象のペインが `working`・`asking`・`stalled` になったら対象から外し、次に `dispatch_task` が受理した依頼が新しい対象になる。（3）`cwd` は必須で、`idle` のペインはいまの作業フォルダが `cwd` と同じときだけ空き（違えば次の空きへ。空きが無ければ待つ。`cd` は送らない）。（4）`comment` のどこにあっても単語としての `--base`・`--base=` は `invalid_args`。（5）`command` のトークンのどれかが `/merge-closeout` で `profile` が `merge` 以外ならエラー（`task`・`extra_rules` は見ない）。（6）再送の前の `pane_close` が `working`・`asking`・`stalled` で失敗したら受理として扱う。（7）`merge-closeout` に `base` を付けるとエラー。（8）`issues` は 20 個まで、`comment` 先頭の値なしフラグは 8 個まで。（9）`model`・`thinking` の既定は `agent` が `omp` のときだけ付ける。（10）`idle` のペインは、起動中のエージェントが依頼の `agent` と同じときだけ空き。（11）自動クローズの通知は `pane.idle_report` に足さず、別イベント `queue.closed` にする。（12）自動クローズの「バックグラウンドジョブ無し」は、画面の `waiting on N job(s)` 行で判定する。完了したペインの自動クローズと、閉じるかどうかを決めたあとの `pane.idle_report`（`closed`・理由・控えのパス。`queue.closed` は無い）は [§5.8・§5.9](endpoints-autoclose.md#58-自動クローズissue-177180) にある。

#### 保存・重複・保持

- 待ちは `~/.local/share/swarm-console/queue.json`（600。[ER §10](../architecture/er-runtime.md#10-順番待ちqueuejson)）に保存し、再起動で消えない。GitHub には問い合わせない。
- 重複の鍵は `repo`＋`skill`＋（`merge-closeout` は `pr`、ほかは `issues` を順序なしで正規化）。`comment`・`title`・`base`・`head` は見ない。待ち中・`starting`・作業中・`failed`（7 日以内）の同じ鍵は入れず `duplicate_request`。作業中の鍵は、受理したペインが `idle`・`shell` に戻る（またはペインが消える）まで持つ。`failed` は 7 日で消える。

## 6. prompts と resources

### 6.1 prompts

| 名前 | 窓口 | 引数 | 内容 |
|------|------|------|------|
| `report` | `/report`・`/ops` | `lang`（任意） | 「`report` ツールを呼び、返った markdown を手を加えずそのまま表示する」というユーザーメッセージ |
| `dispatch` | `/ops` | `session`・`pane`・`agent`・`cwd`・`title`・`command`・`task`・`profile`・`extra_rules`（`profile` と `task` は必須。`session` は引数の先頭で、許可セッションがちょうど 1 つなら省略でき、そうでなければ指定が要る。prompt の定義としては任意の引数。P-86） | 「この引数のまま `dispatch` ツールを呼び、返った `sent` と結果を報告する」というユーザーメッセージ（引数を描画する JSON でも `session` は先頭） |

プロンプトの文面はサーバー側で固定（クライアントによらず同じ）。

### 6.2 resources

| URI | MIME | 内容 |
|-----|------|------|
| `swarm://report` | `text/markdown` | `report`（markdown、既定言語）と同じ。許可セッションがちょうど 1 つのときだけ読める（そのセッションの report）。2 つ以上のトークンは `session_required` で、`resources/list` にも載せない |
| `swarm://pane/<位置>` | `text/markdown` | `report` の `pane` 指定（1 ペインの詳しい版） |
| `swarm://notes/<位置>` | `application/json` | `note_get` と同じ |

- `<位置>` は位置の名前または tmux ID。ID の `%` は URI では `%25`、位置の `:` は `%3A` にする（`swarm://pane/%2512`・`swarm://pane/1%3AT1`。`resources/list` はこの形で載せる）。許可セッションが 1 つのトークンでは、位置はそのセッション内の位置（接頭辞なし）か tmux ID。2 つ以上のトークンでは、全体の名前（既定セッション以外は `1:T1`、既定セッションは `T1`。全体の名前は一意）か tmux ID で、`resources/list` も全体の名前で載せる。
- `resources/list` は許可セッションのペインぶんの URI だけを列挙し、`resources/templates/list` にテンプレート（`swarm://pane/{pos}`・`swarm://notes/{pos}`）を返す。`resources/read` もツールと同じ許可の検査をする。
- エラーは JSON-RPC エラーに [API 仕様 §3.1](endpoints.md#31-形式) の本文を `data` として載せる：解決できない位置は `pane_not_found`、許可外のセッションのペインは `session_forbidden`（どちらも `-32002`）、`swarm://report` の `session_required` は `-32602`（invalid params）。

## 7. 上限一覧

| 対象 | 上限 | 超えたとき |
|------|------|-----------|
| `send_text` の `text`／`file` の中身／`dispatch` の組み立て後の全文／`ask_pick` の `text` | 8000 字 | `text_too_long` |
| `pane_tail` の `lines` | 200 行（既定 30） | `invalid_args` |
| `pane_tail` の本文 | 20,000 字・1 行 500 字 | 切り詰め ＋ `truncated: true` |
| `report_read` の本文 | 20,000 字 | 切り詰め ＋ `truncated: true` |
| `report_read`・`pane.idle_report` の `summary` の各値（`what_done`・`result`・`ask`・`next`） | 各 1,000 字 | 切り詰め ＋ `summary.truncated: true` |
| `ask_card` の `question` | 1,000 字、選択肢 `label` 300 字、選択肢 20 個 | 切り詰め ＋ `truncated: true` |
| `panes_status` の `activity` | 120 字 | 切り詰め ＋ `truncated: true` |
| メモの文字列項目 | 2,000 字（`memo` 4,000 字）、配列 50 件 | `invalid_args` |
| `note_log` の 1 行 | 500 字 | `invalid_args` |
| `title` | 80 字 | `invalid_args` |
| `file_get` の 1 ファイル | 20 MiB（20971520 バイト。`file_get_max_bytes` で 1〜100 MiB に変更可） | `too_large` |
| リクエスト本文 | 256 KiB | 413 |
