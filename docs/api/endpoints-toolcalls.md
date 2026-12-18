# API 仕様：ツール呼び出し

[API 仕様](endpoints.md) の続き。§5.1 見る のうち `pane_tool_calls`・`pane_tool_output`（Issue #227）。どちらも `/report` と `/ops` の両方に出る（見るだけ）。既存のツール（`pane_tail` など）の応答は変えない。

エージェントがペインで行ったツール呼び出し（bash の実行・ファイルの読み書きなど）を、1 件ずつ構造化して返す。`pane_tail` の画面の文字列から呼び出しの境界・状態・入出力を読み取る代わりに、折りたたみ表示・詳細の展開に使う。

- **対象のエージェントは `omp` だけ**。`claude`・`codex`・エージェントなし（`unknown`）のペインは `unsupported_agent`（何も読まない）。エージェントごとの読み取りは `toolkit.Deps.ToolProbes`（エージェント名 → `agent.ToolCallProbe`）で決まり、後から足せる。
- 読むのはペインの `omp` が開いているセッションの記録（jsonl。`~/.omp/agent/sessions/<作業ディレクトリ>/<日時>_<id>.jsonl`）。tmux の画面の行は使わない。記録が見つからない（`omp` を起動しただけ・pid が分からない）ときは、`pane_tool_calls` は空の一覧（`log_id` は `""`）、`pane_tool_output` は `not_found`。
- 秘密に見える値（P-14 の `DetectSecret` と同じパターン）は、swarm-console が `[redacted]` に置き換えてから返す。置き換えたあとの文字列で切る・字数を数える。値そのもの・断片は応答にもログにも出ない。

#### `pane_tool_calls`

呼び出しを新しいほうから最大 `limit` 件選び、古い順（記録の順）で返す。

| 引数 | 型 | 必須 | 説明 |
|------|-----|------|------|
| `pane` | string | 必須 | |
| `session` | string | 任意 | §4.1 |
| `limit` | int | 任意 | 既定 50、1〜100。範囲外は `invalid_args` |
| `before` | int | 任意 | この行番号（`call_line`）より前の呼び出しだけ返す。前の応答の `next_before` を渡すと古い方へ遡れる。1 以上（0 以下は `invalid_args`） |

```json
{"pane": "T1", "log_id": "2026-12-01T03-00-00-000Z_01a2…", "next_before": 118,
 "calls": [
  {"id": "toolu_01Jz…", "tool": "bash", "started_at": "2026-12-01T12:00:02+09:00", "finished_at": "2026-12-01T12:00:05+09:00",
   "state": "done", "input_summary": "go test ./...", "output": "ok  \t…", "output_chars": 312, "call_line": 120, "result_line": 121},
  {"id": "toolu_01Ab…", "tool": "bash", "started_at": "2026-12-01T12:01:00+09:00", "finished_at": null,
   "state": "running", "input_summary": "sleep 600", "output": "", "output_chars": 0, "call_line": 130, "result_line": null}
 ]}
```

| 項目 | 内容 |
|------|------|
| `log_id` | セッションの記録の jsonl のファイル名から `.jsonl` を除いたもの（`pane_tool_output` の応答も同じ）。記録が無ければ `""` |
| `id` | ツール呼び出しの識別子（モデルの `toolCall` の `id`。1 つの記録の中で一意）。`pane_tool_output` の `id` に渡す |
| `tool` | ツール名（`bash`・`read`・`edit`・`task` など） |
| `started_at` / `finished_at` | 呼び出し・結果を記録した時刻（RFC 3339）。結果が無ければ `finished_at: null`。時刻が読めなければ `null` |
| `state` | `running`・`done`・`error`（この 3 つだけ）。結果が失敗として返った（記録の `isError`）呼び出しは `error`。結果が無い呼び出しは次の表 |
| `error_reason` | `interrupted` のときだけ付く（それ以外はキーごと出さない） |
| `input_summary` | 入力の要約：`command`・`cmd`・`path`・`file_path`・`pattern`・`query`・`url`・`task`・`description`・`prompt` の最初の文字列、なければ引数の JSON（omp が足す意図 `i`・`intent` を除く）。300 字で切り、切ったら `input_truncated: true` |
| `output` | 結果の本文（`text` のブロックを改行でつないだもの）の**末尾 2,000 字**。結果が無ければ `""`。切ったら `output_truncated: true`、全体の字数は `output_chars`（常に付く）。全文は `pane_tool_output` |
| `call_line` / `result_line` | セッションの記録の jsonl の **1 始まりの行番号**（呼び出しの行・結果の行。1 行目が先頭）。結果が無ければ `result_line: null`。`pane_tail` の `text` の行番号とは対応しない |
| `contains_secret` | `input_summary`・`output` のどちらかで秘密に見える値を `[redacted]` に置き換えたとき `true`（置き換えなければキーごと出さない） |
| `next_before` | 古い呼び出しがまだあるとき、次の `before` に渡す値（この応答の最も古い `call_line`）。無ければ `null` |

結果が無い呼び出しの `state`：

| 記録の状態 | `state` | `error_reason` |
|-----------|---------|---------------|
| 呼び出しの応答が `toolUse` で終わり、そのあと会話（ユーザーの指示・モデルの応答）が進んでいない | `running` | — |
| 結果が無いまま、応答が中断・失敗した（`aborted`・`error` など `toolUse` 以外）、またはそのあと会話が進んだ | `error` | `interrupted` |

- 同じ応答の中の並列の呼び出し（同じ `call_line`）は分けず、`limit` を超えても 1 応答ぶん全部返す。1 応答だけで `limit` を超えるときは、その応答の呼び出しだけを返す。
- `before` に古すぎる値・範囲外の値を渡すと、該当が無く空の一覧と `next_before: null` になる（エラーにしない）。
- 呼び出しが記録に書かれたあとに書き足された行は、その応答に入らないことがある（読み始めた時点の大きさまで読む）。1 行が 16 MiB を超える結果の行は読まない（行番号は数えるが、その呼び出しは結果が無いものとして扱う）。

#### `pane_tool_output`

呼び出し 1 件の出力の全文を、字数で区切って返す。

| 引数 | 型 | 必須 | 説明 |
|------|-----|------|------|
| `pane` | string | 必須 | |
| `session` | string | 任意 | §4.1 |
| `id` | string | 必須 | `pane_tool_calls` の `id`（200 字まで。空・超過は `invalid_args`） |
| `offset` | int | 任意 | 読み始める位置（字。既定 0。負は `invalid_args`）。`[redacted]` に置き換えたあとの文字列で数える |
| `limit` | int | 任意 | 返す字数。既定・上限 20,000（1〜20,000。範囲外は `invalid_args`） |

```json
{"pane": "T1", "id": "toolu_01Jz…", "tool": "bash", "state": "done", "log_id": "2026-12-01T03-00-00-000Z_01a2…",
 "call_line": 120, "result_line": 121, "offset": 0, "text": "…", "total_chars": 45210, "truncated": true, "next_offset": 20000}
```

- `truncated: true` のとき `next_offset`（次の `offset`）が付き、最後まで読めたら `truncated: false`・`next_offset: null`。`offset` が `total_chars` 以上なら `text: ""`（エラーにしない）。
- `state`・`error_reason`・`call_line`・`result_line`・`contains_secret` は `pane_tool_calls` と同じ意味。結果が無い呼び出しは `text: ""`・`total_chars: 0`。
- `id` が記録に無い（別のペインの `id`・古すぎて消えたなど）なら `not_found`（`details.field` は `id`）。

エラー：§3.2 のとおり。`pane`・`session` は `pane_tail` と同じ、`omp` 以外のペインは `unsupported_agent`、`invalid_args`、記録を読めないときは `internal`。
