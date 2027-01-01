# 機能要件：レポート・質問カード・指示

[機能要件](functional.md) の続き。§5 レポート（FR-REPORT）、§6 質問カードの操作（FR-ASK）、§7 指示の組み立て（FR-DISPATCH）、§8 受け入れ確認を定める。

改訂履歴は [機能要件（本書）](functional.md#改訂履歴) にまとめてある。

## 5. レポート（FR-REPORT）

### 5.1 要件

| ID | 要件 |
|----|------|
| FR-REP-1 | `report` は全ペインの状況をサーバーが組み立てた markdown で返す。クライアントは手を加えずそのまま表示する（ツールの説明に書く） |
| FR-REP-2 | 中身は、見出し（時刻・サーバー負荷・CPU・スワップ・ディスク・更新確認・ログイン期限）、ペインの表（位置・エージェント・状態・経過・依頼元・リポジトリ／Issue・いまやっていること・次にやること。起動時のモデル・思考があるときは、エージェントの右に列「モデル」「思考」。FR-REP-20）、要対応の一覧（質問カードで止まっている・止まっているように見える・完了して報告待ち・ログイン期限切れ・ログイン期限間近）、使用状況（Claude・Cursor・Codex） |
| FR-REP-3 | 状態は絵文字つきの決まった言葉で出す（下表） |
| FR-REP-4 | 引数：`format`（`markdown` 既定・`json`）、`pane`（1 ペインの詳しい版）、`session`（任意。FR-REP-19）、`lang`（`ja` 既定・`en`）。既定の言語は `default_lang` で変えられる |
| FR-REP-5 | テンプレートは言語ごとに `templates/report.ja.md`・`templates/report.en.md`。サーバーの設定フォルダ（`~/.config/swarm-console/templates/`）に置けば組み込みのものより優先され、直せばどのクライアントにも同じく反映される |
| FR-REP-6 | メモの中身（依頼元・次にやること など）は書かれたままの言葉で出す（訳さない）。ただし `origin` が `agent` のときの依頼元の横の印 `🤖 <started_by>発`（`started_by` が空なら `🤖 エージェント発`）は、言語によらず固定の語（FR-NOTE-3） |
| FR-REP-7 | 同じスナップショットからは、クライアントによらず 1 文字も違わない出力を返す（時刻はスナップショットの時刻を使い、呼び出し時刻・クライアント名などを含めない）。受け入れ確認 §8 の条件 |
| FR-REP-8 | 「完了して報告待ち」は、状態が `idle` で、最終報告ファイルが存在するペイン（P-11） |
| FR-REP-9 | `format: json` は `panes_status` と同じペイン配列に要対応の一覧（`attention`）を足した JSON を返す。言語に依存しない。FR-REP-10〜16 の値のキーも同じ JSON に入る（形は API 仕様 §5.5） |
| FR-REP-10 | 足す値（使用状況・メモリ・CPU・スワップ・ディスク・omp の版・ログイン期限・ペインの経過）は、**スナップショットを作るときにまとめて入れる**。描画は入った値だけを使い、コマンド実行・ファイル読み取り・呼び出し時刻の参照をしない。遅い取得（`omp usage --json`・`omp update --check`）は `serve` の別の収集器が決まった間隔で実行し、最後の結果をスナップショットに載せる。FR-REP-7 を崩さない（集め方は [report-values.md](../architecture/report-values.md)） |
| FR-REP-11 | 取れない値は消さない。JSON はキーを残して `available: false` と `null` を返し（取得の失敗は固定の `reason` コードだけ）、markdown は「取得できず」と出す。値が無い（スワップ無し・Cursor の枠なし など）のと取得できないのを区別する |
| FR-REP-12 | 使用状況（Issue #21）：Claude の 5 時間枠・7 日枠、Cursor の使用量、Codex の 5 時間枠・7 日枠を、アカウントごとに返す。Claude は `omp` が返したアカウントを全部返し、ある枠が取れなくてもアカウントを消さない。取れなかったアカウント（`accountsWithoutUsage` から来たもの）と名前が作れなかったアカウント（メールが空）には、JSON だけ理由 `reason`（`without_usage`・`no_email`。どちらでもなければ `null`。両方なら `without_usage`。Issue #87）を付ける。JSON は `usage`（API 仕様 §5.5）、markdown は「使用状況」の節。取り方・間隔は [report-values.md §2](../architecture/report-values.md#2-使用状況issue-21) |
| FR-REP-13 | サーバー負荷（Issue #23・#86）：メモリの全体・使用量・使用率（`MemTotal − MemAvailable`。`mem_free_gb` は互換のため残す）・CPU 使用率・スワップの使用量と使用率・`disk_mounts` の各マウントの使用率を、数値で返す。バーなどの見た目は仕様に入れず、値だけを返す。メモリの markdown の行は変えない（空きだけ）。SSD 2 台は既存の `disk_mounts`（既定 `/` と `/mnt/nvme`）。取れない値は FR-REP-11 |
| FR-REP-14 | ペインの経過（Issue #22）：ペインの表に列「経過」を、状態の右に足す。値は `panes_status` の `elapsed`（エージェントの画面の経過表示、読めなければサーバーが `working` を観測し始めてからの経過。ER §4）をそのまま使い、`null` は `—`。新しい項目・起点は足さない。JSON は既存の `panes[].elapsed` |
| FR-REP-15 | omp の更新確認（Issue #24）：omp の今の版と、新しい版があるかを返す（`omp.status`：`up_to_date`・`update_available`・`unknown`・`pending`・`disabled`）。`update_check`・`update_check_interval` に従う。Nefos Hub 自身の状態（`host_status.update` と同じ）も `update` として一緒に返す（JSON は `update`、markdown は見出しの「更新」の 1 行に omp と並べる。FR-UPD-9）。取れないときは `unknown` と `reason`（markdown は「取得できず」） |
| FR-REP-16 | ログイン期限（Issue #25）：`agent_auth_status` と同じ判定を `auth` として返す。`expired`・`expiring_soon`（48 時間以内）だけ要対応の一覧に入れる（`kind`：`auth_expired`・`auth_expiring`）。`unknown` は要対応に入れず、`auth` に `unknown` のまま残し、markdown の見出しに「不明」と出す。`pane` を指定した場合も、ログインの要対応は入れる（ペインに属さないので絞らない。並びはペインの項目のあと。API 仕様 §5.5）。閾値・設定は足さない |
| FR-REP-17 | `host_status` は、同じスナップショットの値として `mem`・`cpu`・`swap`・拡張した `disk`・`usage`（アカウントごとの `reason` を含む）・`omp` を返す（キーと形は `report` の JSON と同じ。API 仕様 §5.3。`mem_total_gb`・`mem_free_gb` も残す）。`format: markdown` に出す新しい値の見た目（行の並び・言葉）は §5.3・§5.4 に従う |
| FR-REP-18 | メール・`accountId`・`orgId`・トークン・`omp` のコマンド出力の文面・パスは、レポートと `host_status` のどこにも出さない（アカウントごとの `reason` は決まった値だけで、これらを含めない）。アカウントは [report-values.md §2.2](../architecture/report-values.md#22-アカウント名) の名前だけで示す（NFR-SEC-5） |
| FR-REP-19 | `report` は任意の `session` を取る（決め方は FR-SESS-5）。ペインの表・`layout`・要対応のペインの項目（`asking`・`stalled`・`report_waiting`）・警告をそのセッションだけに絞り、位置はセッション内の位置にする（FR-SESS-7・8）。見出し（時刻・サーバー負荷・CPU・スワップ・ディスク・更新・ログイン）・使用状況・ログインの要対応はホスト全体のままで、`session` に関係なく同じ（FR-SESS-9）。許可が 2 つ以上のトークンが省略すると `session_required` |
| FR-REP-20 | 起動時に指定した `model`・`thinking`（メモの値。FR-NOTE-2）：json（`panes_status` と `report`）は `panes[]` のトップレベルとメモの要約の両方に同じ値で出し、無ければキーごと省略する（指定のないペインの出力は今までと同じ）。markdown のペインの表は、どれかのペインに値があるときだけ、エージェントの右に列「モデル」「思考」（`en` は `Model`・`Thinking`）を足す。指定のないペインのセルは空文字（`—` にしない）。どのペインにも無ければ列を出さず、表は今までと同じ形のまま。詳細（`pane` 指定）のメモにも `model`・`thinking` が項目として出る |

### 5.2 状態の言葉

| 状態 | 日本語（`ja`） | 英語（`en`） |
|------|---------------|-------------|
| `working` | 🟢 作業中 | 🟢 Working |
| `asking` | 🟡 質問待ち | 🟡 Asking |
| `idle` | ⚪ 入力待ち | ⚪ Idle |
| `shell` | ⬜ 空き | ⬜ Free |
| `stalled` | 🔴 止まってそう | 🔴 Stalled |
| `unknown` | ❔ 不明 | ❔ Unknown |

### 5.3 出力レイアウト（`ja`、例）

````markdown
# Nefos Hub レポート

- 時刻: 2026-10-31 22:10:05 (+09:00)
- サーバー負荷: load1 98.2 / CPU 42% / メモリ空き 41.3 GB / スワップ 5%
- ディスク: / 73%（空き 120 GB）、/mnt/nvme 78%（空き 830 GB）
- 更新: omp 18.14.2（最新）／ Nefos Hub v0.1.5（最新）
- ログイン: omp 不明 / claude 期限切れ / codex 期限間近

## ペイン

| 位置 | エージェント | 状態 | 経過 | 依頼元 | リポジトリ / Issue | いまやっていること | 次にやること |
|------|------------|------|------|--------|------------------|------------------|------------|
| T1 | omp | ⚪ 入力待ち | — | — | — | — | — |
| B4 | omp | 🟢 作業中 | 42m | agent-b 🤖 かな発 | ousiassllc/funid #982 | Running go test ./... | 完了したら #983 を入れる |
| B1 | — | ⬜ 空き | — | — | — | — | — |

## 要対応

- 🟡 質問待ち: T2 — (2) の Go での範囲をどうしますか？
- 🔴 止まってそう: B3 — 変化なし 20m
- 📩 報告待ち: T1 — 最終報告あり（`report_read` で読む）
- 🔑 ログイン期限切れ: claude
- ⏳ ログイン期限間近: codex — あと 10 時間 5 分（2026-11-01 08:15）

## 使用状況

### Claude

| アカウント | 5 時間枠 | 7 日枠 |
| --- | --- | --- |
| acct-a | 取得できず | 48%（リセット 2026-11-01 07:00） |
| acct-b | 0% | 7%（リセット 2026-11-06 10:00） |

### Cursor

| アカウント | 枠 | 使用 |
| --- | --- | --- |
| acct-a | monthly | 0%（リセット 2026-12-01 09:00） |
| acct-b | weekly | 0 USD（リセット 2026-11-02 09:00） |

### Codex

| アカウント | 5 時間枠 | 7 日枠 |
| --- | --- | --- |
| acct-a | 0%（リセット 2026-11-02 03:09） | 2%（リセット 2026-11-04 09:00） |

## 警告

- 並びが変わりました: B3 が追加されました
````

- 要対応がなければ `- なし`。警告がなければ「警告」見出しごと出さない。
- 表のセルは `|` と改行をエスケープし、空は `—`。長いセルは 80 字で `…` に切る。
- `en` は見出し・ラベル・状態の言葉が英語になり、メモの中身は同じ。
- `pane` 指定の詳しい版は、上記に加えて「メモ全項目」「質問カード（あれば）」「画面の最後の 15 行（飾りなし）」「最終報告ファイルの有無と更新時刻」を出す。見出し・使用状況は全ペインの版と同じ（`pane` の指定では変わらない）。
- 見出しの新しい行は値を出すだけで、バー・色分け・警告記号は使わない。時刻は `at` のオフセットで `YYYY-MM-DD HH:MM`。「あと N 時間」は `expires_at` と `at` の差（分未満は切り捨て）から描画で計算する：1 時間未満は「M 分」、24 時間未満は「N 時間 M 分」（M が 0 なら「N 時間」）、24 時間以上は「N 日 M 時間」（M が 0 なら「N 日」）。呼び出し時刻は使わない。英語は同じ形で単位を `d`・`h`・`min` にし、前に `in` を付ける（`in 5 min`・`in 10 h 5 min`・`in 2 d 3 h`。§5.4）。
- 使用状況・見出しの行は、`status` が `disabled` なら「無効」、`pending` なら「未取得」、取得できなければ「取得できず」を 1 行で出す（節の見出しは残す）。`stale` は表を出したうえで、節の末尾に「取得できず（最後の成功: 時刻）」を 1 行足す。

### 5.4 新しい値の言葉（`ja`・`en`）

| 意味 | 日本語（`ja`） | 英語（`en`） |
|------|---------------|-------------|
| 取れない | 取得できず | Unavailable |
| 未取得（起動直後） | 未取得 | Pending |
| 止めてある | 無効 | Disabled |
| 最新・更新あり | 最新 / 新しい版 X あり | Up to date / Update X available |
| ログインの状態 `valid`・`expiring_soon`・`expired`・`unknown` | 有効・期限間近・期限切れ・不明 | Valid・Expiring soon・Expired・Unknown |
| 要対応 `auth_expired`・`auth_expiring` | 🔑 ログイン期限切れ・⏳ ログイン期限間近 | 🔑 Login expired・⏳ Login expiring |
| 枠が上限 `exhausted` | 上限到達 | Exhausted |
| 枠の名前 | 5 時間枠・7 日枠・リセット | 5-hour・7-day・Resets |
| 見出しの行 | 更新・ログイン・ディスク・使用状況 | Updates・Login・Disk・Usage |
| 期限までの時間（`at` との差。分未満は切り捨て） | あと 5 分・あと 10 時間 5 分・あと 2 日 3 時間 | in 5 min・in 10 h 5 min・in 2 d 3 h |

## 6. 質問カードの操作（FR-ASK）

### 6.1 `ask_pick` の手順

```mermaid
flowchart TD
    A["ask_pick(pane, n | text)"] --> B{"状態は asking か"}
    B -- いいえ --> E1["not_asking"]
    B -- はい --> C["ask_card を読む"]
    C --> D{"n が範囲内か / text なら allows_custom か"}
    D -- いいえ --> E2["option_out_of_range / custom_not_allowed"]
    D -- はい --> F["アダプタが必要なキー列を作る（↑↓ または番号）"]
    F --> G["キーを送る"]
    G --> H["カードを再読み取りしてカーソル位置を確認"]
    H --> I{"目的の位置か"}
    I -- いいえ、再試行回数内 --> F
    I -- いいえ、上限超え --> E3["cursor_mismatch（Enter は送らない）"]
    I -- はい --> J{"text があるか"}
    J -- はい --> K["「その他」欄に text を貼り付け"]
    J -- いいえ --> J2{"複数選択でまだチェックが無いか"}
    J2 -- はい --> J3["Space を送りチェックが付いたのを画面で確かめる"]
    J2 -- いいえ --> L["Enter"]
    J3 -- 付かない --> E4["cursor_mismatch（not_checked。Enter は送らない）"]
    J3 -- 付いた --> L
    K --> L
    L --> L2{"カーソルが Submit の行に移ったか（omp v19）"}
    L2 -- はい --> L3["Enter をもう 1 回だけ送る（回答の確定）"]
    L2 -- いいえ --> M["accept_timeout までカードが閉じ idle か working になるのを待つ"]
    L3 --> M
    M --> N["ok・state（取り直した値）・card_closed を返す"]
```

- `n`（選ぶ番号）と `text`（「その他」に打つ文字）は同時に指定できない。どちらも指定しなければ `invalid_args`。`text` を指定すると「その他」の選択肢を選んで `text` を入れる（P-10）。
- 再試行は 2 回まで。カーソルが合わないままの Enter は送らない。
- 複数選択の質問（omp v19）は、カーソルを合わせたあと Space でチェックを付け、付いたのを画面で確かめてから Enter を送る（付かなければ `cursor_mismatch`・`reason: not_checked`。Enter は送らない）。チェック済み・単一選択では Space を送らない（Issue #111）。
- omp v19 の質問フォームは、選択肢を選ぶ Enter のあとカーソルが `Submit` の行に移り、もう 1 回 Enter を送るまで回答は確定しない（Issue #111）。`ask_pick` は `Submit` の行にカーソルが移ったのを画面で確かめてから Enter を 1 回だけ送る（画面の反映が遅れても重ねて送らない）。質問が複数のフォームは、選んだ Enter のあとに次の質問が開くので、待たずに `ok: false`・`state: asking`・`card_closed: false` を返す（選んだ分は済んでいる）。次の質問は `ask_card` で読み直して選ぶか、最初から `answers` でまとめて答える。最後の質問を選ぶと `Submit` へ進み、上の手順で確定する。
- `answers`（質問が複数のフォームへのまとめた答え。Issue #185）は、何も送る前に、答えの数が質問の数と同じか・各 `n` が範囲内か・`text` が「その他」のある質問かを検査し、合わなければ `invalid_args`・`option_out_of_range`・`custom_not_allowed` で断る。送り始めたら質問ごとに上の手順（カーソル確認 → 複数選択なら Space → Enter）を繰り返し、2 問目からは次の質問が開いたのを画面で確かめてから進む。画面の質問が答えようとしている質問と違う・次の質問が開かずに `Submit` やフォームの終わりになったときは、Enter を送らずに `cursor_mismatch`（`question_mismatch`・`form_ended`）で止める。 複数選択の質問は、`answers` の 1 つに `ns`（選ぶ番号の配列。Issue #235）を渡せる（`text` と一緒に渡せば、チェックと「その他」の文章を 1 問の答えにする。「その他」の行へカーソルを動かして貼り付け、Enter。Issue #237）。`ns` は小さい順に、1 番から順に画面のチェックを見て答えと違うものだけ Space で付け外しし、最後にチェックが `ns` と同じと確かめてから Enter を送る（複数選択でない質問は `invalid_args`、チェックが付かなければ `cursor_mismatch`）。

## 7. 指示の組み立て（FR-DISPATCH）

| ID | 要件 |
|----|------|
| FR-DIS-1 | 引数：`session`（任意。許可が 1 つなら省略可。FR-SESS-5）、`pane`、`agent`、`cwd`、`title`、`command`（1 行目のスラッシュコマンド）、`task`（本文）、`profile`（`sweep`・`fix`・`investigate`・`merge`。マージを頼めるのは `merge` だけ。FR-DIS-10）、`extra_rules`（追加の条件）、`note`（メモ。一緒に保存する）。`pane` を呼び出し側が決めない短い入り口は `dispatch_task`（FR-DIS-11〜15）。`pane` は決めたセッションの中で解決する（FR-SESS-6）。`{report_path}` のファイル名は全体の位置から付ける（FR-SESS-7） |
| FR-DIS-2 | 指示文は `command` ＋ `task` ＋ 条件（共通の条件 → プロファイル固有の条件 → `extra_rules`。`inherit_common = false` のプロファイルは共通の条件を付けず、プロファイル固有の条件 → `extra_rules`。`omit_common` に完全一致する共通の行は外す。FR-DIS-3）の決まった形に組み立てる（API 仕様 §5.6）。`task` と `extra_rules` 以外にサーバーが足すのは、固定の見出しとプロファイルの条件文だけ。人の名前・経緯は足さない |
| FR-DIS-3 | 条件のひな形は `profiles.toml` に置く。初期値は元の omp-dispatch の条件そのまま（下表。§7.1。最終報告の行だけ Issue #176 で `## 要点` ブロックの指定に変えた）。`[profile.<name>]` の `omit_common`（文字列の配列。共通の条件と文面が完全に一致する行をそのプロファイルでは付けない。一致しない行は何もしない。`merge` が共通の「マージ・Issue の close・デプロイはしない」「CI が緑になったら止める」を外すのに使う。Issue #208。`inherit_common = false` とは併用できず起動時エラー）と、`inherit_common`（bool、既定 `true`）が `false` のプロファイルは、共通の条件を付けず、そのプロファイルの `rules` だけを条件にする（Issue #175）。bool 以外・未知のキーは起動時エラー。`inherit_common = false` のプロファイル（`merge` を含む）は、`rules` に「秘密を書かない」条件と、最終報告の条件（`{report_path}` と `## 要点` ブロックの指定。キーは「やったこと」「結果」「悠太さんに聞きたいこと」「次の一手」）が無ければ起動時エラー（判定基準は [ER §6](../architecture/er-profiles.md#6-profilestoml)）。`merge` は組み込みで持ち、必須のプロファイルにはしない（`profiles.toml` に無ければ組み込みを使う） |
| FR-DIS-4 | ペインが `shell` なら `pane_start` してから送り、`idle` ならそのまま送る。`working`・`asking` ほかは拒否（何も送らない） |
| FR-DIS-5 | 返り値は送った指示文の全文と、受け付けたか。同じ引数なら、どのクライアントから送っても、ペインに入る指示文は同じ |
| FR-DIS-6 | `note` は送信後に `note_set` と同じ検証・マージ規則で保存する（P-23）。保存したかを返り値の `note_saved` に入れる |
| FR-DIS-7 | 送信前に、そのペインの古い最終報告ファイルをアーカイブへ移す（P-11） |
| FR-DIS-8 | 組み立てた指示文は 8000 字以内（超えたら `text_too_long`、何も送らない） |
| FR-DIS-9 | 作業中のペインに足す指示（`send_text` の `task`＋`profile`＋`extra_rules`。FR-O2）は、FR-DIS-2 と同じ組み立て（同じ条件・同じ順・同じ `{report_path}` の置換・同じ 8000 字の上限）で、見出しだけ「## やること」の代わりに「## 追加の指示（いまの作業への追記。条件は dispatch で渡したものと同じ）」にする。`command` は取らない。組み立て後の全文を返す（FR-DIS-5 と同じ。Issue #120）。`profile: merge` は受け付けず `invalid_args`（マージを頼めるのは `dispatch` と `dispatch_task` だけ。Issue #175） |
| FR-DIS-10 | マージは `profile: merge` だけで頼める。自由文の `dispatch` で、`profile` が `merge` 以外なのに `command` を空白で区切ったトークンのどれかが `/merge-closeout` のときは（`/issue-sweep /merge-closeout` も。`task`・`extra_rules` の本文は見ない）、何も送らず `merge_profile_required`（「マージは profile=merge で頼んでね」）にする。自動では `profile` を切り替えない。`profile: merge` のときの `command` は呼び出し側が書いたまま使う（サーバーは `/merge-closeout` を足さない。`--yes` も付けない）（Issue #175） |
| FR-DIS-11 | `dispatch_task`（`/ops` のみ。Issue #177）は、`pane`・`profile`・`command`・`task`・`note` を手で組まずに依頼する入り口。引数：`session`（任意）、`repo`（`owner/name`）、`base`（任意）、`skill`、`issues`（整数の配列。`merge-closeout`・`pr-batch`・`merge-sweep`・`pr-flow`・`impl`・`resolve-conflicts` 以外（`impl`・`resolve-conflicts` は FR-DIS-33）。`refine-sweep` は省略できる。`bug-fix-wt` は `comment` に直す内容（空白以外）があれば省略でき、`issues` も `comment` も空なら `invalid_args`（`field: "issues"`）。省略したときの `command` に `comment` 本文は入れず条件の末尾に入れ、`task` に Issue が無いことと直す内容の場所、それをバグ報告として扱い症状のヒアリングから始めないことを書く（無人のペインがヒアリングで止まらないように）。Issue #240）、`comment`、`agent`、`cwd`（必須。`CheckCWD`。git は走らない）、`title`、`model`、`thinking`、`wait`（bool、既定 `true`）、`pr`・`head`・`close`・`yes`（`merge-closeout` だけ。`pr` は `pr-flow`・`resolve-conflicts` にも必須、`head` は `pr-flow` の `--merge` で必須。FR-DIS-30）、`prs`（`pr-batch`・`merge-sweep` だけ。FR-DIS-25・29）、`front`（bool、既定 `false`。FR-DIS-24）、`plugin_dir`（`claude` だけ。FR-DIS-28）。`skill` から `profile` を決める：`issue-sweep`・`refine-sweep`→`sweep`、`bug-fix-wt`・`impl`・`resolve-conflicts`→`fix`、`merge-closeout`→`merge`、`pr-batch`→`pr-batch`（Issue #211）、`merge-sweep`→`merge-sweep`（Issue #216。FR-DIS-29）、調査系 16 個（`code-review`・`code-review-en`・`code-review-git`・`code-review-git-en`・`doc-drift`・`doc-drift-en`・`doc-drift-git`・`doc-drift-git-en`・`spec-audit`・`spec-audit-en`・`spec-audit-git`・`atomic-review`・`halt-review`・`halt-review-en`・`design-review`・`design-review-en`）→`investigate`。それ以外（`pr-merge`・`merge-chain`・未知）は `invalid_args`（`details.field = "skill"`）で、勝手に `merge` にはしない。worktree・ディレクトリはサーバーでは作らない（NFR-SEC-7 のまま。`cwd` はリポジトリ直下の既存ディレクトリ） |
| FR-DIS-12 | `dispatch_task` の組み立ては `dispatch` と同じ `render.Dispatch`（FR-DIS-2・8）。同じ `skill`＋`issues`（または `pr`）＋`comment`＋選ばれたペインなら、条件の順（共通 → profile → `extra_rules`。`merge` は共通を付けない）も全文も `dispatch` と同じ。`command` は `/<skill> #<issue>… <comment 先頭のフラグ>… [--base <base>]`（例 `/issue-sweep #172 #173 --single-pr --base main`）。`comment` の先頭に並んだ値なしのフラグ（`--` ＋小文字英数字とハイフン。8 個まで。例 `--single-pr`）だけを `command` に写し（フラグの意味はサーバーのテンプレに持たない）、`comment` は 1 行 1 条件としてそのまま `extra_rules`（末尾の追加条件）に入れる。`--base` は `base` 引数だけ（`comment` のどこに書いても、単語としての `--base`・`--base=` は `invalid_args`、`details.field = "comment"`。`--baseline` など別の語には当たらない）。`merge-closeout` は `command` を `/merge-closeout <pr> --head <sha> [--close "#N #M"] [--yes]` に組む（これはスキルの呼び出しで、自動の挿入ではない。ほかの skill の `command` に `/merge-closeout` は付かず、`pr`・`head`・`close`（空文字以外）・`yes`（`true`）を渡すと `invalid_args`）。`pr`・`head` は必須で、`head` は 40 桁の小文字 hex だけ（短い SHA・大文字・桁違いは `invalid_args`）。`close` は文字列だけ（例 `"#120 #121"`）で、省略と空文字は `--close` を付けない（1 件も close しない）。配列・数値・形違いは `invalid_args`。`yes: true` で `--yes`。`task` は固定の短い 1 文（`<repo> の #<n>… を <skill> で扱う（ベース <base>）。` または `<repo> の PR #<n> をマージする。`）で、人の名前・経緯は足さない（FR-DIS-2）。`note` は `repo` と `items`（`#172`・`PR #175`）。`title` の既定は `{リポ名} {skill} {PR #n または #issues}`（例 `nefos-spec merge-closeout PR #175`。80 字を超えるときは後ろの Issue を `他 N 件` にまとめ、それでも超えるときは 80 字で切る）、`model`・`thinking` は指定した項目だけを検証して起動の旗にする（省略した項目は旗を付けず、エージェントの既定に任せる。`omp` は `~/.omp/agent/config.yml`。Issue #244）。引数・指示文（8000 字・制御文字）・`cwd`・メモをキューに入れる前にすべて検証し、1 つでも落ちたら何も送らず、キューにも入れない |
| FR-DIS-13 | 空きペインは `shell` と `idle` を区別せず（`idle` は `agent` のエージェントが起動していて、いまの作業フォルダが引数の `cwd` と同じで、`plugin_dir` も同じもの（FR-DIS-28）だけ。違うペインは選ばず次の空きへ、空きが無ければ待つ。`cd` はサーバーから送らない。`shell` は `cwd` へ移って起動するので `cwd` を問わない）、指定セッションのペインを T1→T2→T3→T4→B1→B2→B3→B4 の順に見て、最初の 1 つを選ぶ（予約中・`dispatch_task` が受理して作業中のペインは除く）。空き→予約中（`starting`）→作業中は、サーバーの 1 つのロック（`queue.Scheduler`）で一度に切り替える。ロックの中は状態の切り替えと `queue.json` の書き込みだけで、tmux の操作（`Ops.Dispatch`）はロックの外で行う（予約をロック内で確定 → ロックを離して送信 → 結果をロック内で反映）。既存の `dispatch`（ペイン指定）も同じロックの対象で、指定ペインが予約中・`dispatch_task` が受理して作業中なら `invalid_state`（`details.state` は `starting` か `working`）。`dispatch` の引数・条件文面は変えない。ペインごとの操作の排他（FR-O-C1）は別にそのまま残る |
| FR-DIS-14 | 空きが無いとき、`wait`（既定 `true`）なら `waiting` で順番待ちに入れる（件数の上限・期限なし。空くまで待つ）。`wait: false` ならすぐ `no_free_pane`（キューに残さない）。`comment` の文面は `wait` の判定に使わない。応答はすぐ `queue_id`（`q_` ＋ 32 桁の小文字 hex。16 バイトの暗号学的乱数）を返し、空きがあって流れたときは選んだ `pane` と `sent` の全文も返す。メモは送信後に保存する（FR-DIS-6）。待ちは `~/.local/share/swarm-console/queue.json`（600）に保存し、再起動で消えない。GitHub には問い合わせない（`head` の確認は omp の `--head` に任せる）。送れなかった（`tmux_error` など。何も貼っていない）ときは、予約を解除して `failed` にする。受理されなかった（`accepted: false`）ときは、ペインを閉じて 1 回だけ再送する（FR-DIS-17） |
| FR-DIS-15 | 一覧の `state` は `waiting`・`starting`（予約から受理まで。受理を確かめきれず画面も読めない間も含む）・`failed` だけ。受理（`accepted: true`）されたら一覧から外し、重複判定用に `repo`＋`skill`＋（`merge-closeout`・`pr-flow`・`resolve-conflicts` は `pr`、`pr-batch`・`merge-sweep` は `prs`、`issues` の無い `bug-fix-wt` と `impl` は `comment`（各行の前後の空白と空行を除いた内容の SHA-256）、ほかは `issues`。`prs`・`issues` は順序なしで正規化）だけを保持する。作業中はキューの `state` にせず、ペインの `state: working` で表す。保持は、受理したペインが `idle`・`shell` に戻る（またはペインが消える）まで（受理より前のスナップショットでは外さない）。`failed` は一覧と重複判定に 7 日残し、過ぎたら消す。同じ `repo`＋`skill`＋（`pr`・`prs`・`issues` のどれか）が待ち中・`starting`・作業中・`failed`（7 日以内）にあれば、入れず `duplicate_request`（`details` に既存の `queue_id`・`state`、作業中は `pane`。`comment`・`title`・`base` が違っても同じ依頼。変えたいときは取り消してから出し直す）。`queue_list`・`queue_get`（`/report` と `/ops`。`comment` 全文は `queue_get` だけ）で見て、`queue_cancel`（`/ops` のみ）は `waiting` と `failed` を消せる（`ok: true`・`canceled: true`。消した `failed` の鍵はすぐ重複判定から外れる。消していない `failed` は 7 日残る）。`starting` と、ペインが作業中（`working`・`asking`・`stalled`）の受理済みの依頼は消さず `ok: false`・`state`・`pane`（Esc は送らない。動いている omp は止めない）。どのツールも、呼び出し元の許可セッション（FR-SESS）の依頼だけを扱う |
| FR-DIS-16 | **順番待ちの自動消化**（Issue #177 決定事項 9。`autorun.Runner`）：ペインが空いたら、待ちを作った順に流す。きっかけは、(1) スナップショットを作るたび（`pane.SnapshotObserver`。サンプラーの観測に乗る。専用のポーリングは持たない）、(2) 待ちの変化（`dispatch_task` で待ちが入った・取り消された、`failed` や `dispatch` の終了でペインの予約が解けた、送信が終わった）。きっかけごとに、まず `Current` のスナップショットで「空きペインのある待ち」があるかだけを調べ（受理済みの記録のうち、ペインが `idle`・`shell` に戻ったものはここで外れる）、あるときだけ強制再取得つきで 1 件予約して（`ClaimNext`）送る。空きペインのある待ちが無ければ何もしない（強制再取得でスナップショットが作られ直しても、きっかけの繰り返しにならない）。同じセッション・同じエージェントの待ちは作った順（空きが 1 つなら先頭の 1 件。あとの待ちが追い越さない）。予約は FR-DIS-13 の 1 つのロックで 1 件ずつ確定するので、`dispatch_task`・ランナー・`dispatch` のどれが同時に取りに来ても、同じペインに 2 つの依頼は走らない。送信は予約した 1 件ずつ別の goroutine でロックの外で行い、終わったら次の待ちを流す。起動時にも 1 回回して、永続化された待ちを流す（前回から残った `starting` の整理（FR-DIS-18）が先）。`serve` を止めるときは新しく流すのをやめ、送信中の依頼の終了を待ってから終わる（中断しない。goroutine を残さない）。GitHub には問い合わせない。`[webhook]` が無効でも動く |
| FR-DIS-17 | **`accepted: false` の再送**（Issue #177 決定事項 8）：いま流している依頼（`dispatch_task` が直接流した件も、順番待ちの先頭から流した件も）が受理されなかった（`accepted: false`。FR-O6 の確認で `working` にならなかった）ときは、そのペインを `pane_close` と同じ経路（`queue.ClosePane` → `Ops.Close`。終了コマンド・`cd ~`・`clear`。git は使わない。worktree とブランチは残す。自動クローズ（決定事項 7）も同じ関数を使う）で閉じ、`shell` から（`model`・`thinking` も効く）**1 回だけ**自動で再送する（`queue.MaxResends`）。再送の回数は閉じる前に `queue.json` の `resends` へ書き、再起動でも戻らない。再送が受理されたら作業中（`failed` にならず、`queue.started` も増やさない）。再送も受理されない（`not_accepted`）・ペインを閉じられない（`close_failed`）・送れない（そのエラーコード）ときは、その依頼を `failed` にしてペインの予約を解き（空きに戻る）、次の待ちを流す。同じ依頼を待ちに並べ直さない。閉じようとしたらペインがもう `working`・`asking`・`stalled` だったとき（受理の表示が遅れていただけ。FR-STATE-12）は、重ねて送らず受理として扱う。送信のエラー（`tmux_error` など。何も貼っていない）は再送せずに `failed`。送り始める前に `sending_at` を `queue.json` へ書き、書けなければ送らず `waiting` に戻す |
| FR-DIS-18 | **再起動時の `starting`**（二重に送らないことを最優先にし、観測できたことだけで決める。投機的に再送しない。P-128）：前回から `starting` のまま残った依頼を、起動時に 1 度だけ（`Scheduler.Reconcile`）整理する。(1) `sending_at` が無い（予約しただけで、何も送っていない）→ `waiting` に戻す。(2) `sending_at` があり、そのペインが作業中（`working`・`asking`・`stalled`）→ 受理済みとして一覧から外し、重複判定の記録を残す（再送しない）。(3) それ以外（`idle`・`shell`・`unknown`・ペインが無い。貼ったかどうか確かめられない）→ `failed`（`reason: interrupted`）にしてペインを空きに戻し、`queue.failed` を出す（再送しない）。スナップショットを取れなければ `starting` のまま、次のきっかけで試す。再起動のあとに予約した依頼には触れない |
| FR-DIS-19 | **イベント**（Issue #177 決定事項 18）：流れ始め（ペインを予約して送り始めたとき。空きがあって `dispatch_task` が直接流したときも、ランナーが待ちを流したときも。再送では増やさない）に `queue.started`、`failed` になったときに `queue.failed` を出す。どちらも `queue_id` と `pane` を持つ。ログ（`queue.started`・`queue.failed`。`queue_id`・`pane`・`failed` は理由コード）には常に出し、`[webhook]` を設定していれば `pane.idle_report`・`pane.asking` と同じ送信の道（台帳の outbox・署名・再送。FR-STATE-14）にも載せる。本文は `queue_id`・`pane`・`repo`・`skill`・`issues` か `pr`・`title`・理由コードだけで、`comment`・`task`・`note`・最終報告・`head`・`cwd` は載せない（NFR-SEC-18）。`[webhook]` が無効でも、キューは動く（ログだけ） |
| FR-DIS-20 | **自動クローズの対象と閉じる条件**（Issue #177 決定事項 7・Issue #180 仕様 1・2・5・6。`autoclose.Closer`。P-129・P-131・P-132）：**対象は `dispatch_task` が受理して投入したペインだけ**（`accepted: true` になったペイン。手で流した `dispatch` が受理したペインは対象にせず、`queue.json` の `active`・`closable` にも入れない。`dispatch` の受理は、そのペインの前の対象があれば外すだけ。利用者が自分で開いているペイン・受理のあとに別のエージェントへ起動し直したペインも対象にしない。Issue #180 の追加。P-132）。`dispatch_task` の `autoclose`（既定 `true`）が `false` の依頼と、`config.toml` の `[autoclose]`（`exclude_sessions`・`exclude_panes`。ペインの名前はコードに書かず設定で外す）に当たるペインも対象にしない。受理したペインが `idle` に戻ると対象（`queue.json` の `closable`）に移る。対象のペインが `working`・`asking`・`stalled` になったら外す（次に受理されるまで戻らない）。閉じるのは、下の表の 4 条件をすべて満たすときだけ。待てば満たすかもしれない間（最終報告がまだ・ジョブ行がある・2 回目の入力待ちがまだ）は決めずに 15 秒ごとに確かめ直し、状態行が「完了」でないと分かったら閉じないと決める |
| FR-DIS-21 | **閉じる順番**（Issue #180 仕様 3）：(1) 最終報告を `<report_dir>/archive/<位置>-<unix 秒>.md` へ**コピー**（元は残る）→ (2) そのペインのメモ（`notes.json` の現行メモ）を同じ名前の `.note.json` に書き出す → (3) 両方そろったのを確かめる（メモがあるのに `.note.json` が無ければ失敗）→ (4) `pane_close` と同じ経路（`queue.ClosePane` → `Ops.Close`。終了コマンド・`cd ~`・`clear`。git は使わない。worktree とブランチは残す）で閉じる。`<位置>`・`<unix 秒>` は `pane_close`・`dispatch` が古い最終報告を移す `archive/` と同じ規則（P-11）。パスはサーバーが組み立てたものだけ。`archive/` は 0700、ファイルは 0600。コピー元は `O_NOFOLLOW` で開いて通常ファイルだけを読み、コピー先は `O_EXCL` で新しく作り、同じ名前があれば `-1`… の別名にする。閉じている間はペインを予約し（`dispatch` は `invalid_state`・`details.state: "closing"`）、閉じたら空きになって順番待ちが流れる |
| FR-DIS-22 | **失敗と通知**（Issue #180 仕様 3・4・7）：(1)〜(4) のどれかが失敗したら閉じず、試し直さない。ログ（`自動クローズできませんでした`。`reason`・`code`）とペインのメモのログ（固定の文。`archive_report_failed`・`archive_note_failed`・`close_failed` の語だけで、パスや本文は書かない）に残す。(4) が失敗したら (1)(2) の控えを消す。取り直したらペインが作業中だった（`invalid_state`）ときは失敗にせず、入力待ちを数え直す。**通知は 1 本**：閉じるかどうかを決めたあとに `pane.idle_report` を 1 回だけ出す（`closed`・`close_reason`・`status`・`summary`・控えのパス。FR-STATE-16。`queue.closed` は無い）。状態が「判断待ち」「失敗」・状態行が無いときは開けたまま、閉じない通知だけを出す。webhook が置いた通知は、決める前に対象から外れた（次の受理・`dispatch` の受理・`shell`・消えた・別のペイン）ら `superseded` で 1 回だけ出す（`status`・`summary.status` は `superseded` にし、置いたときの要点は `held_summary` に分ける）。次の依頼・手の `dispatch` では指示文を送る前に出す（Issue #261）。ペインが作業中になっただけ（omp の再開）では出さず、対象に残して、次の入力待ちの通知をその依頼の 1 件にする。置いてから `[ops] autoclose_hold_limit`（既定 5 分。作業中の間は数えず、入力待ちに戻ったら数え直す）たっても決まらなければ `wait_timeout` で出すが、対象からは外さず、閉じてよくなれば閉じて、その通知を別の `event_id` で出す（置いた通知は `queue.json` に残すので再起動でも消えない・二重に出ない） |
| FR-DIS-23 | **`dispatch`（手動の投入）の制限と、受理の経路の印**（Issue #180 の追加。P-132）：(1) `dispatch` に `autoclose` 引数は無い。渡すと（`true`・`false` のどちらでも）`invalid_args`（`details.field: "autoclose"`）で、何も送らない。(2) `config.toml` の `[ops]` `manual_dispatch_clients`（`tokens.toml` の `name` と同じ形の文字列の配列。形が違えば起動拒否）にないクライアントが `dispatch` を呼ぶと、引数の検証より前に `manual_dispatch_forbidden`（`details.use: "dispatch_task"`）で断り、何も送らず、メモも書かない。キーを書かない（既定）と全員に許し、`serve` の起動時に WARN を 1 回出す。`[]` はだれにも許さない。`dispatch_task` は設定によらず呼べる。`setup` は手で書いた `[ops]` を変えない。(3) 受理したとき（`accepted: true`）にサーバーがメモの `accepted_via`（`dispatch_task`＝`task`、`dispatch`＝`manual`）を書く（FR-NOTE-2）。書けなかったときは送信が済んでいるのでエラーにせず WARN ログだけ。`model`・`thinking`・`note` を指定しない `dispatch` でも、受理されればメモ（`accepted_via` だけ）ができる |
| FR-DIS-24 | **先頭へ入れる `front` と `queue_move_front`**（Issue #201。P-138）：`dispatch_task` の `front: true` は、そのセッションの順番待ちの `waiting` の先頭側（先頭へ入れた依頼があればその後ろ＝先頭へ入れた順、それ以外の `waiting` の前）に入れる。`waiting` がほかに無ければ末尾と同じ。ツール `queue_move_front`（`/ops` のみ。`queue_id` 必須。形違いは `invalid_args`）は `waiting` の依頼を `waiting` の先頭（`front: true` で入れた依頼よりも前）へ移し、`front` を立て、`{"ok": true, "queue_id": …, "position": N}` を返す。走っている依頼・`starting` は追い越さない（`position` は `starting` を先に、そのあとに `waiting` を並び順に数える）。`starting`・`failed`・受理済み（作業中）は `invalid_state`（`details.state`・あれば `details.pane`）、無い・許可外のセッションは `not_found`。FR-DIS-26 で止められている依頼は、先頭でも前のスイープが終わるまで流れない |
| FR-DIS-25 | **`pr-batch`・`refine-sweep`**（Issue #202）：`skill=refine-sweep` は `profile=sweep`（`issues` は省略できる。付けてもよい。`command` は `/refine-sweep [#issues…] [flags] [--base <base>]`。同じ repo では 1 本ずつ。FR-DIS-26）。`skill=pr-batch` は `profile=pr-batch`（Issue #211。共通の条件の外し方は `merge` と同じで、profile の条件は `/pr-batch` で複数の PR を扱う内容。`merge` の「指定された 1 本の PR」「`pr` と `head`」「`--close`」の文は付かない）で、`prs`（PR 番号の配列。1〜20 個・各 1 以上・重複なし。無い・0 個・21 個以上・重複・0 以下は `invalid_args`、`field: prs`）が必須。`issues`（1 件でもあれば）・`pr`・`head`・`close`・`yes` を付けると `invalid_args`、`prs` を `pr-batch` 以外に付けても `invalid_args`（`field: prs`）。`command` は `/pr-batch #<pr>… [--review fix\|ai] [--max-fix N] [--base <base>]`（`base` を受ける。`--review`・`--max-fix` は `comment` の先頭に並べた旗から、書いた順に 1 回ずつ写す。値が不正・同じ旗が 2 回は `invalid_args`、`field: comment`。無ければ付けない。`comment` 全文は末尾の追加条件にもなる）。重複の鍵は `repo`＋`skill`＋`prs`（順序なし） |
| FR-DIS-26 | **同じ repo のスイープを 1 本ずつ流す**（Issue #199。P-137。FR-DIS-13 の「先に入れた依頼から流す」の例外）：スイープ系（`issue-sweep`・`refine-sweep`）の `waiting` は、同じ `repo`（大文字小文字を区別しない）のスイープ系の依頼が `starting`・作業中（受理したペインが `idle`・`shell` に戻る、またはペインが消えるまで）のあいだは、空きペインがあっても流さず順番待ちに残す（作業フォルダの `.sweep/lock` で後の起動がすぐ終わるのを避ける）。止められた依頼の後ろの、ほかの依頼（スイープ系でない・別の `repo`）は先に流す。`queue_list`・`queue_get` の止められた `waiting` の依頼に `held_by`（止めている先の依頼の `queue_id`）を付ける（止められていなければ出さない） |
| FR-DIS-27 | **`sweep_status`**（`/report`・`/ops`。Issue #200）：`queue_id`（必須。形違いは `invalid_args`）のスイープ系の依頼の `cwd` のメインのリポジトリ（`git rev-parse --git-common-dir` の親）の `.sweep/` の `state.json`・`queue.txt`・`metrics.jsonl` だけを読み、`{"ok": true, "found": true, "phase", "mode", "parallel", "queue_total", "processed_count", "queue"（残りのバッチ）, "done"（終わったバッチ。`issues`・`status`・`pr`・`at`）, "pr", "updated_at"}` を返す。読むだけで書かない。まだ受理されていない（`waiting`・`starting`・`failed`）・`cwd` が記録に無い古い依頼・前のスイープの残り（`started_at` が受理の 1 分前より前）・`.sweep/` が無い・読めない・形が違うときは `{"ok": true, "found": false}`。スイープ系でない依頼は `invalid_args`（`field: queue_id`）、無い・許可外のセッションの依頼は `not_found`。引けるのは `entries`（`waiting`・`starting`・`failed`）・受理済みで作業中（`active`）・`idle` に戻って自動クローズを決める前（`closable`）の依頼で、ペインを閉じたあと・`queue.json` から外れたあとは `not_found`（API 仕様 §5.7） |
| FR-DIS-28 | **`plugin_dir`**（Issue #203。P-139。NFR-SEC-21）：`dispatch_task` の `plugin_dir`（Claude Code の plugin のフォルダの絶対パス）は `agent` が `claude` のときだけ（ほかは `invalid_args`）。`config.toml` の `plugin_dir_roots`（既定 `~/.nefos-base/skills/`）の下・`denied_paths` の外・`.claude-plugin/plugin.json` の `name` が正しいものだけ受け、どれが外れても `invalid_args`（`field: plugin_dir`）。`shell` のペインから起動するときだけ、起動コマンドの末尾に ` --plugin-dir '<実パス>'` を付ける（`start_command` にも出る。`idle` のペインには付けない）。`command` の 1 行目は `/<plugin.json の name>:<skill> …`（`skill` の検証と `profile` の対応は素の名前のまま）。空きペイン：`shell` は常に空き。`idle` は、依頼に `plugin_dir` が無ければ plugin なしで起動したペインだけ、あれば同じ `plugin_dir` で起動したペインだけ（`queue.json` の `plugin_panes`）。重複の鍵に `plugin_dir` は入れない |
| FR-DIS-29 | **`merge-sweep`**（Issue #216。P-143）：`skill=merge-sweep` は `profile=merge-sweep`（複数の PR を、スキル側でまとめのブランチ 1 本に取り込み、ベースへの PR（統合 PR）を 1 本作る）。profile は**ベースへのマージを許さない**：`omit_common` を持たず、共通の「マージ・Issue の close・デプロイはしない」「CI が緑になったら止める」をそのまま付け、`pr-batch` の「通常マージすること」「マージの後は…報告」の行は付けない（統合 PR を作って CI の全ジョブが終わったら止まる。`pr-batch` の「対象は並べた PR だけ」「`--delete-branch` を付けない」「Issue は close しない」は流用）。`prs`（`pr-batch` と同じ検証）が必須で、`issues`（1 件でもあれば）・`pr`・`head`・`close`・`yes` は `invalid_args`。`command` は `/merge-sweep #<pr>… [--base <base>]`（`base` を受ける。`comment` の旗は写さず、`--max-fix <N>` は `comment` の追加条件として渡る）。`task` は `<repo> の PR #<n>… を merge-sweep で1本の PR にまとめる（ベース <base>）。`。重複の鍵は `repo`＋`skill`＋`prs`（順序なし）。`pr-batch` は変わらない |
| FR-DIS-30 | **`pr-flow`**（Issue #224。P-144）：`skill=pr-flow` は PR 1 本のレビュー・修正・コメント（・マージ）を頼む。`pr`（1 以上の整数）が必須で、`issues`・`prs`・`close`・`yes`・`base` が付いている・`pr` が無いときは `invalid_args`（`details.field` はその引数）。`head`（40 桁の小文字 hex）は `--merge` のとき必須で、無い・形違いは `invalid_args`（`field: "head"`。送らない）。`--merge` が無くても `head` があれば形を確かめて渡す。`command` は `/pr-flow #<pr> [--fix] [--post-comments] [--merge] [--head <sha>]`（旗は `comment` の 1 行目が旗（`--fix`・`--post-comments`・`--merge`、`--head <40 桁の小文字 hex>`）だけでできているときだけ、この順・重複なしで写す。旗のあとに文が続く 1 行目・ほかの旗・`--merge=true`・`--merge。` が混ざる 1 行目は文として扱い、旗を 1 つも読まない（`--merge` も効かない）。2 行目以降は見ない。語の区切りは半角スペースとタブだけで、全角スペース（U+3000）は区切りにしない（それを含む語は旗でないので、旗を 1 つも読まない）。1 行目の `--head <sha>` が `head` と違う・`head` が無ければ `invalid_args`（`field: "head"`））。`profile` は **`comment` の 1 行目が旗だけでできていて、そこに `--merge` があるときだけ `pr-flow-merge`**（共通の「マージ・Issue の close・デプロイはしない」だけ `omit_common` で外し、通常マージ `gh pr merge --merge` だけを許す。squash・rebase・`--admin`・`--auto`・`--delete-branch` は使わない。Issue は close しない。レビュー OK・必須の CI 全 pass・CLEAN でなければマージせず止まる）、**無ければ `pr-flow`＝共通の条件を 1 行も外さずマージ禁止のまま**。`pr-flow` 以外の skill に `--merge` があっても何も変わらない。`pr-flow-merge` は `send_text` の `profile` にも手動の `dispatch` の `profile` にも指定できない（`invalid_args`。`field: "profile"`）。重複の鍵は `repo`＋`skill`＋`pr`（旗・`comment` は見ない）。title の既定は `<リポ名> pr-flow PR #<n>`、メモの `items` は `PR #<n>` |
| FR-DIS-31 | **専用のペイン**（Issue #234。P-148）：`pane_reserve` で専用にしたペイン（セッションとセッション内の位置で持つ）は、空きペインの選択（FR-DIS-13 の `shell`・条件の合う `idle`）から外す。`wait`・`skill` によらず、`Submit`・順番待ちの自動消化とも同じ。空きが専用のペインだけなら、`wait: true` は `waiting`、`wait: false` は `no_free_pane`（何も入れない）。専用にしても、`starting`・作業中の依頼は止めない（次の依頼から入らない）。外すと待ちを流せるかを見直す。専用のペインは自動クローズの対象にしない（対象だったものは外す。置いた `pane.idle_report` は `superseded`）。`autoclose.exclude_panes` の意味は変えない。位置を指定する手の操作（`dispatch`・`send_text`・`pane_tail`）は変わらない |
| FR-DIS-32 | **`dispatch_task` の `note`**（Issue #253。P-151）：`note` は `note_set` の `set` と同じキー・型・上限・秘密検査で、読み取り専用・未知のキー・型違いは何も積まず送らずに拒否する。サーバーの `repo`・`items` の上に重ね、`items` は `note` が勝ち、`repo` は常に `dispatch_task` の `repo`、起動時の `model`・`thinking` 引数は `note` より優先する。重ねた項目は順番待ち・再起動・再送のあとも残り、送ったペインのメモに書く。`note` を渡した依頼だけ、`queue_get`・`queue_list` に `note` が出て、受理後の作業中も引ける（`accepted`）。渡さない依頼の出力は変わらない（省略・`null`・`{}` は渡していない扱い） |
| FR-DIS-33 | **`impl`・`resolve-conflicts`**（Issue #254。P-152）：どちらも `profile=fix`。`impl` は `comment` の実装内容だけが対象で、`issues`（1 件以上）・`pr`・`prs`・`head`・`close`・`yes`・`base` が付いている・`comment` に文が無い（未指定・空白と改行だけ・値なしのフラグだけ）ときは `invalid_args`（`details.field` はその引数）。`command` は `/impl <comment 先頭のフラグ>…`、`task` に Issue が無いことと実装する内容の場所、要件のヒアリングから始めないことを足す。`resolve-conflicts` は `pr`（1 以上）が必須で、`issues`・`prs`・`head`・`close`・`yes`・`base` は `invalid_args`。`command` は `/resolve-conflicts #<pr>` だけ（`comment` は条件に入るだけ）。`task` には「コンフリクトは git merge --signoff で解消し、rebase と force push はしない。解消方法はユーザーに聞かない。git reset --hard は使わず origin/<head> から worktree を作る。push の前の確認はせず、通常の push をする。」が必ず入る（`/resolve-conflicts` スキルは解消の方式をユーザーに聞いて rebase を勧め、worktree を `git reset --hard` で合わせ、push の前に確認を取るため）。`plugin_dir` があれば `/<name>:<skill>` | — |

#### 自動クローズの判定（FR-DIS-20）

| # | 条件 | 判定に使う信号 | 満たさないとき |
|---|------|----------------|----------------|
| 1 | 状態が「完了」 | 最終報告の `## 要点` の状態行（`- 状態: 完了`。`reportsummary.Summary.Status`）。「結果」などの自由文は読まない | `判断待ち`（`status_pending`）・`失敗`（`status_failed`）・状態行が無い／要点が読めない（`status_missing`）・ほかの値（`status_unknown`）は閉じないと決める |
| 2 | 最終報告が受理より新しい | `<report_dir>/<受理時の位置>.md` を `O_NOFOLLOW` で開き、通常ファイルで、更新時刻が受理時刻（`accepted_at`）**より後** | 無い・リンク・ディレクトリ・受理以前なら、まだ決めない |
| 3 | 入力待ちを 15 秒あけて 2 回続けて見る | `Registry` のスナップショットで `state: idle` を、最初に見てから 15 秒（`queue.IdleConfirm`。ちょうど 15 秒で満たす）後にも見る。間に `idle` 以外・ペインが見えない・受理以前のスナップショットがあれば数え直す。再起動したら数え直す | まだ決めない |
| 4 | 画面にバックグラウンドのジョブの行が無い | `agent.JobProbe`（画面の下 60 行に `waiting on N job(s)`・`waiting on N service(s)`・`Waiting for background job …`・`Stopped waiting · N background job(s) still running` が無い）。共通の条件で「完了と書く前にジョブを終わらせる」を求め、画面の判定は保険 | 行がある・画面を読めないなら、まだ決めない。`JobProbe` を持たないエージェントは閉じないと決める（`unobservable`） |

受理したときのペインのままか（tmux サーバーの起動時刻・エージェントの pid が受理後と同じ）も確かめ、違えば閉じない。`asking`・`stalled`・`unknown` も閉じない。5 分 idle・omp のログ（`WorkProbe`）・会話の記録（`OutcomeProbe`）は判定に使わない（Issue #180 仕様 2）。

### 7.1 条件の初期値

共通の条件（全プロファイル）：

| # | 条件 |
|---|------|
| 1 | コミットは必ず `git commit -s`（cherry-pick も `-s`）、マージは `git merge --signoff` |
| 2 | force push・rebase・amend・squash・reset・`--no-verify` はしない。フックが落ちたら止めて報告する |
| 3 | リモートブランチは作業用でも消さない（削除はローカルだけ） |
| 4 | マージ・Issue の close・デプロイはしない（`merge` だけ `omit_common` で外す。Issue #208） |
| 5 | トークン・パスワードなどの秘密をコード・ログ・PR・Issue に書かない |
| 6 | オーナーの checkout と `~/dotfiles` には触らず、worktree で作業する |
| 7 | CI が緑になったら止める（`merge` だけ `omit_common` で外す。マージ後に main の CI を待って報告するため） |
| 8 | pkill・killall などパターンでプロセスを止めない。止めるのは自分で起動したものだけで、PID を指定して止める（Issue #208） |
| 9 | push は `git push origin HEAD:refs/heads/<ブランチ>` で行う |
| 10 | `core.hooksPath` を上書きしない |
| 11 | CI・ジョブの再実行をしない。落ちたら直すか、止めて報告する |
| 12 | テストを消す・skip する・期待値を緩めるだけで進めない |
| 13 | テスト用の HOME やプロセスを立てたら、止める前に `/proc/<pid>/environ` の HOME を確かめ、PID を指定して止める |
| 14 | 調べるための workflow を push しない・動かさない |
| 15 | 最終報告を `report_read` のファイル（`/tmp/swarm-console/reports/<位置>.md`）にも書く。先頭に「## 要点」ブロック（最初の項目は状態行で、`- 状態: 完了`・`- 状態: 判断待ち`・`- 状態: 失敗` のどれか 1 つ（Issue #180。自動クローズはこの行だけで決める）。続くキーは「やったこと」「結果」「悠太さんに聞きたいこと」「次の一手」。無いときは「なし」）を置き、「結果」には PR・head・CI を書く。マージしたなら、同じ「結果」にマージ SHA と親も書く（Issue #176。書式の例とパースは FR-R4） |
| 16 | 「状態: 完了」と書く前に、自分で始めたバックグラウンドのジョブ・サービスをすべて終わらせる（終わらせられないなら「状態: 判断待ち」にする。Issue #180） |

プロファイル固有の条件（共通に足す）：

| プロファイル | 足す条件 |
|-------------|---------|
| `sweep` | `--single-pr` で PR は 1 本まで。PR を出して CI が緑になったら止まる |
| `fix` | PR は 1 本まで。バグの再現確認と回帰テストを含める。PR を出して CI が緑になったら止まる |
| `investigate` | 調査だけを行い、ファイルの変更・コミット・push・PR 作成はしない。分かったこと・根拠・残りの判断を報告する |

`merge`（Issue #175・#208。共通の条件を付け、共通の 4「マージ・Issue の close・デプロイはしない」と 7「CI が緑になったら止める」だけ `omit_common` で外す。共通の 14 行 → 次の 7 行 → `extra_rules` の順に「## 条件」へ入る。秘密・最終報告・ジョブの条件は共通のものを使い、merge では複製しない）：

| # | 条件 |
|---|------|
| 1 | このペインの仕事は、指定された 1 本の PR を `/merge-closeout` で通常マージすること。squash・rebase・fast-forward・`--admin`・`--auto` は使わない |
| 2 | `pr` と `head`（40 桁の完全 SHA）は必須。短い SHA は受け付けない |
| 3 | PR の head が指定された SHA と一致しない・競合がある（CLEAN でない）・必須の CI が pass でないときは、マージせず理由を報告して止まる |
| 4 | `--delete-branch` は付けない。リモートブランチは消さない |
| 5 | `--close` に無い Issue は close しない。引数が無ければ 1 件も close しない。それ以外を閉じようとしたら、何も続けず止まって報告する。PR 本文の Fixes による自動 close は GitHub の動作なので止めなくてよい |
| 6 | リリース・タグ・デプロイを手で起こさない |
| 7 | マージの後は、マージコミットの SHA・親・main の CI の結果・close した Issue を調べて報告する。それを理由に、頼まれていない操作（追加の close・修正・追加の PR など）はしない |

`pr`・`head`・`close` は `dispatch_task`（`skill=merge-closeout`）の入力で、`command`（`/merge-closeout <pr> --head <sha> [--close "#N #M"] [--yes]`）に組まれる。自由文の `dispatch` では、呼び出し側が `command` を書く。

profile の一覧：

| profile | 共通の条件 | 付く条件 | 用途 |
|---------|-----------|---------|------|
| `sweep` | 付く | 共通 1〜16 → `sweep` の条件 → `extra_rules` | Issue を実装して PR を出す |
| `fix` | 付く | 共通 1〜16 → `fix` の条件 → `extra_rules` | バグを直して PR を出す |
| `investigate` | 付く | 共通 1〜16 → `investigate` の条件 → `extra_rules` | 調査だけ |
| `merge` | 付く（4・7 だけ外す） | 共通 14 行 → 上の 7 行 → `extra_rules` | 1 本の PR を通常マージする（マージを頼めるのはこの profile だけ） |
| `pr-flow` | 付く（外さない。マージ禁止のまま） | 共通 16 行 → `pr-flow` の 4 行 → `extra_rules` | 1 本の PR のレビュー・修正・コメント（`--merge` が無い依頼。FR-DIS-30） |
| `pr-flow-merge` | 付く（4 だけ外す） | 共通 15 行 → `pr-flow-merge` の 5 行 → `extra_rules` | `pr-flow` に `--merge` が付いた依頼。通常マージだけを許す（`dispatch_task` が選ぶ。`send_text`・手動の `dispatch` では指定できない） |
| 利用者が足したもの | `inherit_common` による（既定は付く） | `profiles.toml` の `rules` | — |

## 8. 受け入れ確認（元仕様 §10）

| ID | 確認内容 | 検証方法 |
|----|---------|---------|
| AC-1 | 同じペインの状態で、Claude Code・Codex・Cursor・curl（クライアント環境）の 4 つから `report` を呼び、返る markdown が 1 文字も違わない（`lang` が `ja` でも `en` でも） | 4 クライアントの実接続 ＋ 自動テスト（同一スナップショットを固定したレンダリングの一致） |
| AC-2 | `/report` の `tools/list` に操作のツールが出ない。`report` のトークンで `/ops` を呼ぶと 403 | 自動テスト ＋ 実接続 |
| AC-3 | ペインを増やす・減らす・別セッションを足したとき、次の `panes_status` で新しい並びと警告が出て、メモがずれない | 実 tmux の統合テスト ＋ 実機 |
| AC-4 | 同じ `dispatch` の引数を 2 つのクライアントから送り、ペインに入る指示文が同じ | 実 tmux ＋ 擬似エージェントで貼り付け内容を比較 |
| AC-5 | 認証なし・違うトークン・窓口違い・許可していないフォルダ・作業中のペインを閉じる・Esc の `confirm` なし、がどのクライアントからでも同じエラーになる | 自動テスト ＋ 実接続 |
| AC-6 | 非機能要件 §7 のテスト（実 tmux、擬似画面、拒否、メモの書き込み途中停止）が全部通り、CI が緑 | CI |
| AC-7 | `sessions = ["0", "1"]`、トークン A は `["0"]`・B は `["1"]` のとき、A は `session` を省略するとセッション `0` の位置（`T1`〜）だけが返り、`1` の `panes_status`・`pane_tail`・`dispatch` は `session_forbidden`。許可が 2 つのトークンが省略すると `session_required`、`sessions` にない名前は `invalid_args`。`sessions = ["0"]` だけ・`allowed_sessions` なしでは、どのツールも `session` なしで今までどおり動く（FR-SESS） | 実 tmux の統合テスト（2 セッション）＋ 自動テスト |
