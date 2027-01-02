# アーキテクチャ設計 改訂履歴

[アーキテクチャ設計](overview.md) の改訂履歴。

| 版 | 日付 | 変更内容 | 変更理由 |
|----|------|---------|---------|
| 1.0 | 2026-10-31 | 新規作成 | 初版 |
| 1.1 | 2026-11-01 | P-16・P-24 を確定、P-22 を omp で確定（Claude Code は一部推定、Codex は未確定）。agent-patterns.md・agent-auth.md を追加。P-25〜P-31 を追加 | 実装時確認事項の反映（Issue #1） |
| 1.2 | 2026-11-01 | §2 に設定の対話型・書き戻しの選定、P-32〜P-39（`setup`）を追加 | Issue #5 |
| 1.3 | 2026-11-01 | 新しい版の確認の選定と設定キー、P-40〜P-47（P-46 は更新の方式で未決）を追加 | Issue #7 |
| 1.4 | 2026-11-01 | 更新の方式を自己更新で確定（P-40・P-41・P-46 を更新、P-54〜P-58 を追加）。技術選定・デプロイ構成・設定キー（`update_auto`）を自己更新に合わせて改訂 | Issue #7（自己更新で確定） |
| 1.5 | 2026-11-01 | P-20 を更新、P-48〜P-53（自動タグ付きリリース）を追加 | Issue #8 |
| 1.6 | 2026-11-01 | 配布・デプロイの記述を自己更新（Issue #7）に合わせて更新。リリースの成果物名を `swarm-console_vX.Y.Z_linux_amd64` に変更（環境構築 CI/CD） | Issue #8（Issue #7 の自己更新で確定） |
| 1.7 | 2026-11-01 | 300 行超過ファイルを分割（§7〜§9 を deployment.md・decisions.md へ移動。P-31 は除外の廃止に合わせて更新、ほかの内容は変更なし） | Issue #3 |
| 1.8 | 2026-11-01 | §4 スナップショット方式に、レポートに足す値（収集器の最後の結果・CPU・スワップ・ディスク・ログイン期限）を追加。P-60〜P-67 を追加 | Issue #21〜#25 |
| 1.9 | 2026-11-01 | §7 デプロイ構成に最初の導入（`make install`）を追加 | Issue #18 |
| 1.10 | 2026-11-02 | §4：`host_status.update` もスナップショットの値として返す（FR-UPD-9）。P-64 を実機の出力で確定、P-65 を確定し、P-68・P-69 を追加 | Issue #21〜#25（実装時の確認） |
| 1.11 | 2026-11-02 | P-70 を追加（`pane_close` が終了コマンドのあと `shell` に戻るまで待ち、上限で `exit_timeout`） | Issue #30 |
| 1.12 | 2026-11-02 | agent-patterns.md：omp の `/exit` を実機（omp v18.15.0）で確認した内容に更新（Issue #53）。`command`・`exit_command` の空文字は設定エラーと明記（Issue #45）。コード・設定は変えない | Issue #45・#53 |
| 1.13 | 2026-11-02 | §2 のテンプレートの理由を実装どおりに直した（言語ごとに差し替えるのはレポートだけ。指示文は `profiles.toml` の条件から組み立てる） | Issue #42 |
| 1.14 | 2026-11-02 | §3 の依存の文を実装の名前（`pane.Tmux`・`agent.Adapter`・`clock.Clock`・`pane.ReportFS`）に合わせ、実装にない tmux のインターフェース名を除いた。エントリ層の CLI に `setup` を追加（コード・設定は変えない） | Issue #60 |
| 1.15 | 2026-11-02 | agent-auth.md：ログイン期限の判定を入れるのは `report` だけで、`host_status` には入れない（`agent_auth_status` が同じ判定を返す）と直した。コード・設定は変えない | Issue #61 |
| 1.16 | 2026-11-02 | decisions.md：P-30 に、最終報告の有無の判定（`report_exists`・1 ペインの詳しい版の最終報告欄・アーカイブ先の重複判定）もシンボリックリンクを辿らない（`lstat`）と追記。er-config.md §7 も同じ（er.md 1.7）。コード・設定は変えない | Issue #55 |
| 1.17 | 2026-11-02 | decisions.md：P-11 の最終報告ファイル名の規則を、位置の `:` だけでなく `/`・`\` も `_` にする（実装の `reportBase` と同じ。アーカイブ名も同じ）と直し、例 `a/b:T1` → `a_b_T1.md` を足した。er-config.md §7 も同じ（er.md 1.9）。コード・設定は変えない | Issue #74・#75（Issue #69 の仕様書側の追記） |
| 1.18 | 2026-11-02 | agent-patterns.md：`[agents.<name>]` の空文字は `command`・`exit_command` に加えて `auth_file` も設定エラー（起動拒否）と直した（ほかのキーの空文字・空配列は「上書きしない」）。er-config.md §5 の `agents.<name>` 行も同じ（er.md 1.10）。コード・設定は変えない | Issue #76 |
| 1.19 | 2026-11-02 | §tmux の許可サブコマンドに `delete-buffer` を追加（`Paste` の失敗時・中断時の後始末だけ）。decisions.md に P-71〜P-75 を追加（Issue #57・#70・#72・#71・#40 の方針） | Issue #57・#70・#72・#71・#40 |
| 1.20 | 2026-11-02 | §1・§4・§5.1・§6：ツール層が許可セッションを検査し `pane` を決めたセッションの中で解決する（認証後・ツールの中）、並びの変化の検知をセッションごとに。ツール数 17→18。deployment.md §8 の `sessions`・`default_session` の説明。decisions.md に P-76〜P-90（セッションごとの許可・`session` の省略規則・`sessions_list`・セッション内の位置・resources・dispatch prompt の `session`・監査ログ・既知の限界）を追加し、P-27 を改訂 | セッション分割運用（許可セッションの分離） |
| 1.21 | 2026-11-03 | §1：ツール数 18→19（`file_get`）。§6：監査ログに `file_get` のパス・サイズ。decisions.md に P-91（`file_get` の許可リスト・秘密・上限）を追加。deployment.md §8 に `file_get_roots`・`file_get_max_bytes` | Issue #82 |
| 1.22 | 2026-11-04 | decisions.md P-91：ペインの `cwd` が `/` やホームそのもの（実パス）のときは許可リストに入れず、明示した `file_get_roots`・`report_dir` はそのまま許可と追記。deployment.md §8 の `file_get_roots` の説明も同じ | Issue #82 |
| 1.23 | 2026-11-04 | §3：ツール層のパッケージを `internal/tools`（`toolkit`・`view`・`ops`）に更新（Linterly のディレクトリ上限のための分割。振る舞いは変えない） | Issue #82（PR #84） |
| 1.24 | 2026-11-04 | decisions.md P-91：宛先が存在しないリンク・循環は外のパスと区別しない、先頭 12 バイトを先に読む、同時実行は制限しない、`/proc/self/fd` が必須（読めなければ `internal`）を追記 | Issue #82（PR #84 の独立レビューの指摘） |
| 1.25 | 2026-11-05 | decisions.md P-93（`report`・`host_status` のメモリ `mem`）・P-94（使用状況のアカウントごとの `reason`）を追加。report-values.md §2.1・§2.2・§3・§7 を改訂 | Issue #86・#87 |
| 1.26 | 2026-11-05 | decisions.md P-95（`/proc/meminfo` を読めなくても `host` を捨てず、メモリだけ取得できずにする。P-93 の「変えない」を改めた）・P-96（`accountsWithoutUsage` に理由のキーがなく、`reason` は 2 値のまま）を追加。report-values.md §2.1・§2.2・§3 を改訂 | Issue #86・#87 |
| 1.27 | 2026-11-05 | decisions.md P-95：メモリのエラーは `host.Status.MemErr` で返し、`internal/pane/build.go` が警告ログに残す（「記録しない」から改める）。`mem_free_gb`・`mem_total_gb` が 0 になることと、読み手は `mem.available` を見ることを明記。report-values.md §3 を改訂 | Issue #86 |
| 1.28 | 2026-11-05 | decisions.md P-97（実機の `accountsWithoutUsage[]` はメールがトップレベルの `email` にある。読む位置だけを直し、無ければ `metadata.email`。名前の作り方は変えず、実機の出力ではこれまで空だった入力が入るため、名前と `reports` との重複の除去が変わる）を追加。report-values.md §2.1・§2.2・§7 を改訂 | Issue #87 |
| 1.29 | 2026-11-08 | §1：ツール数 19→20（`dir_list`）。decisions.md P-98（`dir_list` の判定を `file_get`・`pane_start` と共通にする。`pair --scope ops`。P-92 の「`ops` は出さない」を改めた）を追加 | Issue #90 |
| 1.30 | 2026-11-09 | decisions.md P-99（`pair --qr`。QR は標準エラー・PNG は書かない・発行前に QR にできるか確かめる）、P-41（確認の既定間隔を 24 時間→6 時間）の注記 | Issue #89・#79 |
| 1.31 | 2026-11-09 | decisions.md P-22：Codex を実画面（codex-cli 0.167.0）で確定（Claude Code の作業中・許可確認・質問は、ログイン切れのため推定のまま）。agent-patterns.md の codex 列・判定規則・採取手順を実画面に合わせて改訂（`status_line_re`・承認カードの質問文・折り返した選択肢・数字キーは押した時点で確定するので `PickKeys` は Up/Down を優先） | Issue #4 |
| 1.32 | 2026-11-16 | シーケンス図（dispatch）：貼り付けの 1 秒後に、omp の貼り付け確認メニューが開いていれば閉じてから Enter を送る。decisions.md P-100（Issue #99） |
| 1.33 | 2026-11-17 | シーケンス図（dispatch）：受理確認で 2 秒たっても `idle` なら Enter を送り直す。decisions.md P-101（Enter が効かないときの送り直し） | Issue #101 |
| 1.34 | 2026-11-17 | シーケンス図（dispatch）：omp を起動した直後の受理確認は上限を `start_timeout` まで延ばし、Enter を送り直したらログに残す。decisions.md P-102（omp を起動した直後の dispatch が高負荷で受理されないときの待ち） | Issue #103 |
| 1.35 | 2026-11-17 | decisions.md P-103（`pane_close` の `note_archived` は「この呼び出しで移したか」。仕様書を今の動きに合わせた） | Issue #105 |
| 1.36 | 2026-11-19 | deployment.md：webhook の表と通知の台帳に `pane.asking`（質問で止まったときの通知。FR-STATE-9〜11）を追記。agent-patterns.md：omp の asking は「最後の枠の上枠が `╭─ Ask`、下枠が画面の最後から 10 行以内」（v19 は枠のあとにステータス行が続く）、v19 のカード（区切りなし・`Other: …`・`Submit` の行・質問が複数のフォーム）、`Submit` の Enter と複数選択の Space を追記（P-22）。decisions.md P-104（omp の質問フォームを asking と判定できなかった原因と通知） | Issue #111 |
| 1.37 | 2026-11-20 | decisions.md P-106（1 件送ったあとも作業が続き、2 回目の idle で `pane.idle_report` が飛ばなかった原因と、次の回の基準を「件を作ったときの最終報告」にした直し方。台帳に `report_sent`（ER §9）。画面が変わらないままログにも作業の跡が無い間は判定できないことと、候補 2 つ（要判断）） | Issue #115 |
| 1.38 | 2026-11-20 | decisions.md P-107（件を送ったあとのペインは、ログに作業の行が 10 分以上出なくても見るのをやめない。ログを読む間隔 30 秒・見張るペイン 16 まで・やめる条件。P-106 の候補 (A)） | Issue #115 |
| 1.39 | 2026-11-20 | decisions.md P-108（受理を確かめられなかった dispatch のあと、長いコマンドの間も会話の記録＝omp のセッションの jsonl の最後が番の途中なら `working` と読む。見張りを台帳の `watch` に持ち、サーバーの再起動をまたぐ。台帳の版は 2 のまま） | Issue #118 |
| 1.40 | 2026-11-20 | decisions.md P-109（作業中のペインへの `send_text` が、指示を実行したか・無視したか・確かめられなかったかを、omp のセッションの jsonl で返す。判断の根拠・待つ上限・`text` を残す理由・`task` の形） | Issue #120 |
| 1.41 | 2026-11-20 | decisions.md P-111（omp が tern の画面になる条件と、14:26 以降の不具合との関係。同じ日 14:53 の `statusLine.preset: minimal` も別の原因）・P-112（会話の記録から画面を組み立てて読む）・P-113（tern の画面の限界）・P-114（テスト）。agent-patterns.md に「omp（tern の画面）」を追加 | Issue #121 |
| 1.42 | 2026-11-21 | decisions.md P-115〜P-121（起動時の `model`・`thinking`：起動行・検査・拒否の順・メモとレポート・列の出し方・実機確認）。`pane_start`・`dispatch` に任意の `model`・`thinking`（API 仕様 1.30、ER 1.22） | Issue #124 |
| 1.43 | 2026-11-22 | §3 レイヤー構造のエントリ行の CLI 列挙に `pair` を足す（実装の subcommand と合わせる） | Issue #129 |
| 1.44 | 2026-11-22 | §5.3 `ask_pick` のシーケンス図を実装（`PickAsk`）に合わせた：複数選択の Space のチェック（付かなければ `cursor_mismatch`）、Submit の Enter、次の質問が開いたときの `ok: false`・`card_closed: false`、`state` は取り直した値。`text`・tern の画面の経路は注記で §6.1・P-113 を指す。コード・設定は変えない | Issue #142 |
| 1.45 | 2026-11-22 | §7 デプロイ構成の設定の列挙に `tokens.toml.lock`（600・ロック専用）を足す（ER 1.26） | Issue #141 |
| 1.46 | 2026-11-22 | decisions.md P-122（`report_dir` の起動時検査：自分の uid 所有・リンクでない・0700、親フォルダも根へ向かって検査。検査する理由と見ない範囲）。deployment.md の設定表と config.toml.example の `report_dir` にも検査を追記 | Issue #128・#137・#140 |
| 1.47 | 2026-11-22 | decisions.md P-122：親フォルダのグループ書き込みは gid == uid（自分専用グループ）のときだけ許し、gid != uid の 0775 は拒否のまま・エラーに直し方を出す（Issue #143）。P-123（`report_dir` は `/tmp/swarm-console` の下だけ。NFR-SEC-14。Issue #136）を追加。NFR-SEC-20・NFR-AVL-11・NFR-TEST-20 を要件に追加したので、P-122 に要件 ID を足す（Issue #144）。deployment.md の `report_dir` の行も合わせる | Issue #136・#143・#144 |
| 1.48 | 2026-11-27 | decisions.md P-22・P-116・P-120 と agent-patterns.md を実機の結果に更新：Claude Code（2.1.332）の作業中（ステータス行の `esc to interrupt`。スピナー行は考え中だけ）・許可確認（4 択）・質問（数字キー `2` だけで確定）、Codex（0.172.0）のファイル編集の承認カード（3 択）・`/quit`・`--model=` を、推定・未確認から確認済みにした。確認していないこと（bypass・auto・plan でのステータス行、Claude の許可確認と `Type something.` の行での数字キー）は未確認のまま | Issue #154・#155 |
| 1.49 | 2026-11-29 | decisions.md：P-18 に補足（`inherit_common = false` の profile は共通を付けない）、P-30 に `## 要点` のパースも `O_NOFOLLOW` と追記、P-124（`merge` profile・`inherit_common`・必須条件の判定基準・自由文 `dispatch` のガード）、P-125（最終報告の `## 要点` と `summary`）を追加 | Issue #175・#176 |
| 1.50 | 2026-11-29 | decisions.md に P-126（`dispatch_task` と順番待ち。`skill`→`profile`、`command` の組み立て、空きペインの選び方、重複、`failed` の保持。NFR-SEC-7 は変えない）・P-127（空き→予約中→作業中の 1 つのロック、`dispatch` との共通化、受理後の重複キーの保持の解釈）を追加。ツール層は 24 ツール。deployment.md のデータに `queue.json` | Issue #177 |
| 1.51 | 2026-11-29 | decisions.md に P-128（順番待ちの自動消化・`accepted: false` の再送・再起動時の `starting`・`queue.started`／`queue.failed` を `pane.idle_report`・`pane.asking` と同じ送信の道に載せる決定と、載せる項目）を追加。ツール数・ツール層の構成は変えない | Issue #177 |
| 1.52 | 2026-11-29 | decisions.md に P-129（完了したペインの自動クローズ。対象は `dispatch_task` が受理したペインだけ。4 条件の判定の信号、`closable` の持ち方、控え（`archive/`）・失敗の扱い・`queue.closed`（別イベント）の理由）を追加。ツール数・ツール層の構成は変えない。NFR-SEC-7・NFR-SEC-14 の範囲は変えない | Issue #177 |
| 1.53 | 2026-12-03 | decisions.md に P-131（自動クローズの条件を状態行・入力待ち 2 回・ジョブ行に置き換え、`dispatch` も対象・`autoclose`・`[autoclose]`、通知は `pane.idle_report` 1 件、`pane_close` の呼び直しの `note_archived`。Issue #180）。P-103・P-129 に置き換えの注記 |
| 1.54 | 2026-12-04 | decisions.md に P-132（手で流した `dispatch` は自動クローズしない・`[ops] manual_dispatch_clients` で `dispatch` を呼べるクライアントを限る（既定は全員許可＋起動時 WARN）・受理の経路の印 `accepted_via`。P-131 の「`dispatch` の受理も対象」を置き換え）。deployment.md の設定表に `[ops]` | Issue #180 の追加 |
| 1.55 | 2026-12-05 | §5.3 `ask_pick` のシーケンス：質問が複数のフォームの `answers`（質問ごとの繰り返し・`question_mismatch`・`form_ended`・`Submit` の Enter 1 回）と、全問を会話の記録から読むことを追記。decisions.md に P-134（`ask_card` の `questions`・`current`、`ask_pick` の `answers`、質問中の `send_escape` の 2 回送り） | Issue #185 |
| 1.56 | 2026-12-06 | decisions.md P-113 に (7)：tern の画面の `ask_pick` の `answers` は、閉じたあと会話の記録（`ask` の結果の `details.answers`）と照らし合わせ、違えば `ok: false` と記録の答え（`picks`・`custom`）を返す。§5.3 の注記に追記 | Issue #185 |
| 1.57 | 2026-12-07 | decisions.md に P-135 を追加（`pane_close` の待ちの上限を `accept_timeout` と `start_timeout` の長いほうにし、`ok: false` のあとの呼び直しの扱いを確かめた。P-70 の上限を置き換える） | Issue #187 |
| 1.58 | 2026-12-12 | §1：ツール数 27→29（`queue_move_front`・`sweep_status`）。decisions.md に P-137（同じ repo のスイープを 1 本ずつ流す・追い越しの例外）・P-138（`front`・`queue_move_front`）・P-139（`plugin_dir`・`plugin_dir_roots`）。deployment.md §8 に `plugin_dir_roots` | Issue #199〜#203 |
| 1.61 | 2026-12-18 | §1 の図：ツール層 29→32 ツール（`pane_tool_calls`・`pane_tool_output` を追加。記録の jsonl を読む。API 仕様：ツール呼び出し）。decisions.md に P-145 | Issue #227 |
| 1.62 | 2026-12-22 | §1 の図：ツール層 32→33 ツール（`pane_reserve` を追加）。decisions.md に P-148（専用のペイン。流し先から外し、自動クローズもしない。`queue.json` の `dedicated_panes`） | Issue #234 |
| 1.63 | 2026-12-24 | decisions.md に P-149（`issues` の無い `bug-fix-wt` を `comment` から受ける。重複の鍵は `comment` のハッシュ） | Issue #240 |
| 1.64 | 2026-12-24 | decisions.md に P-150（`dispatch_task` の `model`・`thinking` を省略したら旗を付けない。P-130 (d) を置き換え） | Issue #244 |
| 1.65 | 2026-12-28 | decisions.md に P-152（`dispatch_task` の `skill` に `impl`・`resolve-conflicts`。どちらも profile `fix`） | Issue #254 |
| 1.66 | 2027-01-01 | decisions.md の P-154〜P-156 を更新（手の `dispatch` は貼る直前に前の通知を出す・受理を決められない依頼を確かめ直す・残った指示を次に貼る前に片付ける・C-c の前にメニューが無いことを確かめる） | Issue #258・#259・#261 の独立レビューの指摘 |
| 1.67 | 2027-01-01 | decisions.md に P-157（`ask_pick` が途中で断ったときの戻しは、画面の質問と印を確かめてから行う） | Issue #257 |
| 1.68 | 2027-01-01 | decisions.md の P-155（確かめ直しで再送するのは送れていない根拠があるときだけ）・P-157（Enter は送る前に記録する）を更新 | Issue #257・#258 の最終レビューの指摘 |
| 1.69 | 2027-01-02 | decisions.md に P-158（トークンごとの通知先は `tokens.toml` の `notify_id` と CLI） | Issue #198 |
