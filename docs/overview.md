# プロジェクト概要

## 目的

tmux の中で動く AI コーディングエージェント（omp・Claude Code・Codex）を、MCP 経由で次の 4 点が満たせる形にする常駐サーバー Nefos Hub（リポジトリ・バイナリ名は `swarm-console`）を作る。

1. ペインの画面をまるごと読まずに、状態・質問カード・最終報告を短い JSON で取れる（文字量を減らす）
2. 貼り付け・選択・閉じるなどの手順を 1 回の呼び出しで正しく行える（SSH の回数と手順ミスを減らす）
3. ペインごとに「誰の依頼で、どこに報告し、次に何をするか」をメモとして残し、閉じたあとも履歴で探せる
4. omp だけでなく Claude Code と Codex も同じツールで扱える

## 背景

- example-host 上の tmux に複数のエージェントペインを並べて作業させており、運用エージェントがクライアント環境から tailnet 越しに SSH で画面を読み、キーを送って操作している。
- 画面全体を読むと文字量が大きく、貼り付け・選択・閉じるの手順を SSH 越しに毎回手で組み立てるため、手順ミスと呼び出し回数が増えている。
- ペインを引き継ぐたびに会話を遡って「依頼元・報告先・次にやること」を探している。
- 利用クライアントは curl に限らず、tailnet 内のパソコンの Claude Code・Codex・Cursor など MCP をしゃべれるものすべて。クライアントごとに表示や指示文が揺れないよう、見た目と指示文はサーバー側で組み立てる。
- 元仕様は「swarm-console 仕様 v1.1（完全版）」。本ドキュメント群はそれを仕様書として分割・具体化したもの。

## スコープ

### 含むもの

- MCP（Streamable HTTP）サーバー。窓口は `/report`（見るだけ）と `/ops`（見る＋操作）の 2 つ、ポート 48120（tailnet IP のみで待ち受け）
- 3 つのエージェント（omp・Claude Code・Codex）のアダプタ。画面から状態・質問カード・活動を判定する
- ツール 33 個：見る 15（`report`・`sessions_list`・`panes_status`・`pane_tail`・`ask_card`・`report_read`・`host_status`・`agent_auth_status`・`note_get`・`note_history`・`queue_list`・`queue_get`・`sweep_status`・`pane_tool_calls`・`pane_tool_output`）と操作 18（`ask_pick`・`send_text`・`send_escape`・`pane_start`・`pane_close`・`pane_reserve`・`dispatch`・`dispatch_task`・`queue_cancel`・`queue_move_front`・`notify_add`・`notify_list`・`notify_remove`・`notify_set_secret`・`note_set`・`note_log`・`file_get`・`dir_list`）
- ペインごとのメモと閉じたペインの履歴（JSON ファイル）
- サーバー側で組み立てる `report`（日本語・英語の markdown）と `dispatch`（条件のひな形つき指示文）
- MCP の prompts（`report`・`dispatch`）と resources（`swarm://report`・`swarm://pane/<位置>`・`swarm://notes/<位置>`）
- クライアントごとの Bearer トークン（窓口付き。触れる tmux セッションも付けられる）の発行・無効化 CLI
- ペインが `working` から `idle` になりレポートが書けたとき（`pane.idle_report`）と、ペインが `asking`（質問で止まっている）になったとき（`pane.asking`）と、順番待ちの依頼が流れ始めた・`failed` になったとき（`queue.started`・`queue.failed`）と、自動クローズの対象のペインについて閉じるかどうかを決めたとき（`pane.idle_report` に `closed`・理由・控えのパス。Issue #180）の webhook 通知（任意。既定はオフ。tailnet の外へ送るので、利用者が `[webhook] url`（またはセッションごとの `[webhook.sessions."<名>"] url`）を書いたときだけ。FR-STATE-1〜15）
- systemd ユーザーサービスとしての常駐、GitHub Releases での配布、CI（build・vet・golangci-lint・linterly・release plan test・install script test・test -race。[環境構築：CI/CD](environment/setup-ci.md#cicd)）
- 実 tmux と擬似エージェント画面を使ったテスト

### 含まないもの

- 任意のシェルコマンドの実行
- tmux セッション・ペインの作成・削除・分割（今あるペインを見つけて使う）
- コードのレビューや git 操作（エージェント側の仕事）
- インターネットへの公開（Funnel・Tunnel は使わない）
- ツールごと・クライアントごとの許可設定（`send_escape` の利用可否はクライアント単位では持たない。トークンに付けられるのは触れる tmux セッションだけ）
- クライアント側の呼び出しスクリプト `sc.sh`（リポジトリ外。本サーバーの利用側）
- 段階リリース（§9 のとおり全機能を 1 本で実装する）

## ステークホルダー / 想定ユーザー

| 区分 | 役割 | 備考 |
|------|------|------|
| オーナー | 依頼元・承認者。`send_escape` の OK を出す | 実装着手の最終 OK もオーナー |
| 運用エージェント | 主な利用者。クライアント環境から tailnet 越しに `/ops` を呼び、ペインの監視・指示・引き継ぎを行う | クライアント環境の curl（`sc.sh`） |
| agent-b・agent-a ほか依頼元エージェント | メモの `from`・`report_to` に現れる依頼元・報告先 | 本サーバーを直接呼ぶとは限らない |
| パソコンの AI ツール（Claude Code・Codex・Cursor など） | MCP クライアント。レポート表示や操作を行う | クライアントを決め打ちしない |
| ルーティン（定期レポート） | `/report` のみに接続して `report` を取る | `report` スコープのトークン |
| 運用者（オーナー兼任） | トークン発行、`update_auto = false` のときのバイナリ入れ替えと `systemctl --user restart`（既定は `serve` が自己更新する。機能要件 §12.4） | example-host 上で実施 |

## システム全体像

```mermaid
graph TD
    subgraph Clients["MCP クライアント（tailnet 内）"]
        CLIENT["クライアント環境: sc.sh (curl, SOCKS5 経由)"]
        PC["パソコン: Claude Code / Codex / Cursor ほか"]
        ROUTINE["ルーティン（レポートのみ）"]
    end

    subgraph Desktop["example-host"]
        subgraph SC["Nefos Hub（swarm-console。systemd user, tailnet IP:48120）"]
            REP["/report 窓口（見るだけ）"]
            OPS["/ops 窓口（見る＋操作）"]
            CORE["ペイン台帳・スナップショット・アダプタ・メモ・レンダラ"]
        end
        TMUX["tmux サーバー（セッション 0 ほか）"]
        AG["omp / claude / codex（各ペイン）"]
        FS["~/.config/swarm-console, ~/.local/share/swarm-console, /tmp/swarm-console/reports"]
    end

    CLIENT -->|tailscale / Bearer| OPS
    PC -->|tailscale / Bearer| OPS
    PC -->|tailscale / Bearer| REP
    ROUTINE -->|tailscale / Bearer| REP
    REP --> CORE
    OPS --> CORE
    CORE -->|capture-pane / send-keys / paste-buffer| TMUX
    TMUX --- AG
    CORE --> FS
```

アーキテクチャの詳細は [architecture/overview.md](architecture/overview.md) を参照。

### 2 セッション運用

tmux セッションを分けて（例：セッション `0` は agent-a、`1` は agent-b。どちらも 3 列×2 段で `T1`〜`T3`・`B1`〜`B3`）運用できる。トークンごとに触れるセッション（`allowed_sessions`。`token add --sessions 0`）を決め、ツールの任意引数 `session`（許可が 1 つなら省略可、2 つ以上なら必須）でセッションを選ぶ。ペインはセッションの中で解決するので、別のセッションの `T1` と取り違えず、許可外のセッションのペインは読めも操作もできない（`session_forbidden`）。`sessions_list` で自分が触れるセッションとそのレイアウトを取れる。`sessions = ["0"]` だけの運用は今までどおり引数なしで動く。詳細は [機能要件 FR-SESS](requirements/functional.md#21-セッションの許可と解決fr-sess)・[API 仕様 §4.1](api/endpoints.md#41-session-引数と許可セッション)。

## ドキュメントマップ

このプロジェクトの仕様は以下のドキュメントで構成される。実装時はそれぞれ参照すること。仕様書も 1 ファイル 300 行以内（Linterly の上限）にするため、長い文書は責務ごとに複数のファイルへ分けてある（節番号は通し）。

| ドキュメント | パス | 概要 |
|------------|------|------|
| 機能要件 | `docs/requirements/functional.md` | ユースケース、ペイン位置、セッションの許可と解決（FR-SESS）、状態遷移、機能一覧（29 ツール） |
| 機能要件：webhook | `docs/requirements/functional-webhook.md` | レポートが書けた・質問で止まった・順番待ちの webhook（FR-STATE） |
| 機能要件：レポート・質問カード・指示 | `docs/requirements/functional-report.md` | レポート、質問カードの操作、指示文の組み立て、受け入れ確認 |
| 機能要件：メモ・安全・設定 | `docs/requirements/functional-note.md` | メモ、安全のための決まり、対話型の設定（`setup`） |
| 機能要件：新しい版の確認と自己更新 | `docs/requirements/functional-update.md` | 新しい版の確認（`version --check`）と自己更新 |
| 機能要件：インストール | `docs/requirements/functional-install.md` | `make install`（最新リリースの取得・照合・配置・systemd 常駐。何回流しても同じ結果） |
| 非機能要件 | `docs/requirements/non-functional.md` | 性能目標、セキュリティ（tailnet 限定・認証・拒否規則）、可用性、運用、テスト・CI 要件 |
| アーキテクチャ設計 | `docs/architecture/overview.md` | 全体構成、技術選定、レイヤー構造、スナップショット方式、通信フロー、認証と窓口 |
| アーキテクチャ：デプロイ構成・設定ファイル | `docs/architecture/deployment.md` | デプロイ構成、設定ファイルの全体像 |
| アーキテクチャ：提案した既定値 | `docs/architecture/decisions.md` | 提案した既定値と実装時確認事項（P-xx）の一覧 |
| エージェントの画面判定 | `docs/architecture/agent-patterns.md` | 状態判定・質問カードの正規表現（P-22） |
| エージェントの認証期限 | `docs/architecture/agent-auth.md` | `agent_auth_status` の読み先と判定表（P-16） |
| レポートに足す値の集め方 | `docs/architecture/report-values.md` | 使用状況・メモリ・CPU・スワップ・ディスク・omp の版・ログイン期限の取り方、間隔、取れないときの値（P-60〜P-67） |
| ER / データモデル | `docs/architecture/er.md` | ファイル一覧、全体 ER 図、notes.json |
| ER：tokens.toml・実行時のペイン状態 | `docs/architecture/er-runtime.md` | tokens.toml、実行時のペイン状態（メモリ） |
| ER：config.toml ほか | `docs/architecture/er-config.md` | config.toml、最終報告ファイル、自己更新のファイル、webhook の台帳 |
| ER：profiles.toml | `docs/architecture/er-profiles.md` | profiles.toml |
| API 仕様 | `docs/api/endpoints.md` | 窓口・認証・エラー形式・共通の決まり |
| API 仕様：ペインを見る・操作する | `docs/api/endpoints-pane.md` | `panes_status`・`pane_tail`・`report_read`・`send_escape`・`pane_start`・`pane_close`・`file_get`・`dir_list`（`file_get`・`dir_list` 以外は `session` 引数付き） |
| API 仕様：質問カードを読む・答える | `docs/api/endpoints-ask.md` | `ask_card`・`ask_pick`（`session` 引数付き。§5.1・§5.2 の続き） |
| API 仕様：ツール呼び出し | `docs/api/endpoints-toolcalls.md` | `pane_tool_calls`・`pane_tool_output`（`session` 引数付き。§5.1 の続き） |
| API 仕様：ペインへテキストを送る | `docs/api/endpoints-send.md` | `send_text`（`session` 引数付き。§5.2 の続き） |
| API 仕様：サーバーの状態・メモ | `docs/api/endpoints-state.md` | `sessions_list`・`host_status`・`agent_auth_status`・`note_*` |
| API 仕様：レポート・指示・prompts・上限 | `docs/api/endpoints-report.md` | `report`・`dispatch`・prompts・resources・上限一覧 |
| API 仕様：dispatch_task | `docs/api/endpoints-task.md` | `dispatch_task`（§5.7） |
| API 仕様：順番待ちのツール | `docs/api/endpoints-queue.md` | スイープの待ち・`plugin_dir`・`queue_list`・`queue_get`・`queue_move_front`・`sweep_status`・`queue_cancel`・自動消化・イベント・保存 |
| コンポーネント設計 | `docs/components/overview.md` | Go パッケージ構成、アダプタ IF、責務、依存関係 |
| コンポーネント設計：テスト構成・CI | `docs/components/testing.md` | テスト構成、CI・リリース |
| webhook の使い方 | `docs/usage/webhook.md` | webhook の設定、送る内容と再送 |
| 環境構築 | `docs/environment/setup.md` | 概要、ディレクトリ構造、開発環境セットアップ |
| 環境構築：CI/CD | `docs/environment/setup-ci.md` | CI/CD（`ci.yml`・`release.yml`・自動タグ付きリリース・デプロイ） |
| 環境構築：Lint・Format・Linterly・Git Hooks・Makefile | `docs/environment/setup-quality.md` | golangci-lint、Linterly、Lefthook、Makefile（Swagger は対象外） |

## マイルストーン / リリース計画

段階リリースはしない。全機能を 1 本で実装する（元仕様 §9）。

- M1: §5〜§7 の全機能（3 アダプタ、見る・操作・メモ・サーバー状態・レポート・指示）を実装。完了条件は、テストが全部通り、CI が緑で、受け入れ確認（機能要件 §8）が通ること
- 実装着手はオーナーの OK のあと

## 用語集

| 用語 | 定義 |
|------|------|
| ペイン | tmux のペイン。1 ペインに 1 エージェント（またはシェル）が入る |
| 位置 | ペインの座標から自動で付ける名前（`T1`・`B4`、既定セッション以外の全体の名前は `1:T1`・`work:B2`）。1 つのセッションに絞った応答では、そのセッション内の位置（接頭辞なし）で返す。tmux ID（`%12`）でも指定できる |
| アダプタ | エージェントごとの違い（起動・終了・状態判定・質問カード・キー操作・飾りの除去）を閉じ込めたモジュール |
| 窓口 | 同じポート 48120 のパスで分けた入口。`/report`（見るだけ）と `/ops`（全部） |
| スコープ | トークンに付く使える窓口（`report` または `ops`） |
| 許可セッション | トークンに付く、触れる tmux セッション（`allowed_sessions`）。`config.toml` の `sessions` との共通部分。省略は `sessions` 全部。許可外のセッションのペインは読めも操作もできない |
| 質問カード | エージェントが選択肢つきで止まっている画面（omp の Ask カード、Claude Code の確認、Codex の承認） |
| 状態 | `working`・`asking`・`idle`・`shell`・`stalled`・`unknown` の 6 つ |
| メモ | ペインごとの引き継ぎ情報（依頼元・報告先・リポジトリ・次にやること など） |
| 履歴 | `pane_close` で閉じたペインのメモの保管（最大 500 件） |
| 最終報告 | エージェントが `/tmp/swarm-console/reports/<位置>.md` に書くファイル。`report_read` で読む |
| スナップショット | 全ペインの画面・状態・ホスト情報を一度に取った結果。`report` と `panes_status` はこれから作る（アーキテクチャ §4） |
| プロファイル | `dispatch` で指示文に足す条件のひな形（`sweep`・`fix`・`investigate`・`merge`）。`profiles.toml` に置く。`merge` は組み込みで、共通の条件を付けず（`inherit_common = false`）マージだけを頼む |
| 要点 | 最終報告の先頭に書く `## 要点` ブロック（やったこと・結果・悠太さんに聞きたいこと・次の一手）。`report_read` と `pane.idle_report` の `summary` になる |
| dispatch | 中身（task）と条件（profile）から決まった形の指示文を組み立てて送るツール |
| dispatch_task | リポジトリ・スキル・Issue 番号（`merge-closeout` は PR と head）・コメントから、空きペインを選んで dispatch と同じ形で依頼するツール。空きが無ければ順番待ち（`queue.json` に保存）に入る |
| 順番待ち（キュー） | `dispatch_task` で空きが無いときの待ち。`queue_id` で一覧・取得・取り消しができる。状態は `waiting`・`starting`・`failed` だけで、受理されたら一覧から外れ、作業中はペインの `working` で表す。ペインが空いたら自動で流れ、受理されなければペインを閉じて 1 回だけ再送する。`dispatch_task` が受理して終わったペイン（最終報告の状態行が `状態: 完了`・入力待ちを 2 回・ジョブ行無し。`autoclose: false` と `[autoclose]` で外したペインは除く。手で流した `dispatch` のペインは閉じない）は自動で閉じる。`dispatch` を呼べるクライアントは `[ops] manual_dispatch_clients` で限れる（P-132） |
| tailnet | Tailscale のネットワーク。本サーバーはこの中だけで待ち受ける |
| クライアント環境 | 運用エージェントが動く環境。ユーザースペース tailscale（SOCKS5 localhost:<port>）から接続する |
| omp | 本リポジトリの対象エージェントの 1 つ（`omp` コマンド） |

## 改訂履歴

| 版 | 日付 | 変更内容 | 変更理由 |
|----|------|---------|---------|
| 1.0 | 2026-10-31 | 新規作成（元仕様 v1.1 を仕様書に展開） | 初版 |
| 1.1 | 2026-10-31 | ドキュメントマップに環境構築を追加 | 環境構築ドキュメントの作成に伴い |
| 1.2 | 2026-11-01 | 運用者の役割を自己更新に合わせて更新 | Issue #7（自己更新で確定） |
| 1.3 | 2026-11-01 | 300 行超過ファイルを分割し、ドキュメントマップを新しいファイルに合わせて更新。内容の変更なし | Issue #3 |
| 1.4 | 2026-11-01 | ドキュメントマップに機能要件：インストール（`make install`）を追加 | Issue #18 |
| 1.5 | 2026-11-02 | スコープの CI の説明に linterly・release plan test・install script test を追加（`ci.yml` に合わせた） | Issue #41 |
| 1.6 | 2026-11-02 | ツール数 17→18（`sessions_list`）、トークンごとの許可セッション・2 セッション運用の概要・用語（許可セッション、位置）・ドキュメントマップを追加・更新 | セッション分割運用（許可セッションの分離） |
| 1.7 | 2026-11-03 | ツール数 18→19（`file_get`。`/ops` のみ）、ドキュメントマップの API 仕様：ペインを見る・操作するに `file_get` を追加 | Issue #82 |
| 1.8 | 2026-11-05 | ドキュメントマップ：レポートに足す値の集め方にメモリ（`host.mem`）を追記 | Issue #86・#87 |
| 1.9 | 2026-11-08 | ツール数 19→20（`dir_list`。`/ops` のみ）。`swarm-console pair --scope report\|ops` | Issue #90 |
| 1.10 | 2026-11-18 | 表示名を「Nefos Hub」（カタカナは「ネフォス」）に変更（Kozue → Nefos）。リポジトリ名・バイナリ名・パス・設定キー・ツール名・API パスは変えない | Issue #107 |
| 1.11 | 2026-11-22 | ドキュメントマップ：API 仕様（ペイン）の担当ツールに `dir_list` を足す（endpoints-pane.md 冒頭の担当ツールと合わせる）。`session` 引数は `file_get`・`dir_list` が取らないので、その旨に直す | Issue #130 |
| 1.12 | 2026-11-28 | ドキュメントマップ：`endpoints-pane.md` が 300 行を超えたので `send_text` を `docs/api/endpoints-send.md` に分け、API 仕様（ペイン）の担当ツールから `send_text` を外して新しい行を足す。内容の変更なし | Issue #160・#161 |
| 1.13 | 2026-11-28 | スコープ：webhook 通知（`pane.idle_report`・`pane.asking`、セッションごとの送り先 `[webhook.sessions."<名>"]`。既定はオフ）の行を足した変更（5247c9f・aa06e4a・68f1a42）を改訂履歴に補う。本文は変えない | Issue #93・#95・#111（記録の補完は Issue #163） |
| 1.14 | 2026-11-29 | 用語：プロファイルに `merge`（共通の条件を付けない）を足し、「要点」（最終報告の `## 要点` ブロック）を追加 | Issue #175・#176 |
| 1.15 | 2026-11-29 | スコープと機能要件の説明のツール数を 20 個から 24 個（見る 12・操作 12。`dispatch_task`・`queue_list`・`queue_get`・`queue_cancel`）に直し、用語に `dispatch_task`・順番待ち（キュー）を追加 | Issue #177 |
| 1.16 | 2026-11-29 | スコープの webhook の説明に、順番待ちの流れ始め・`failed`（`queue.started`・`queue.failed`）を追加し、用語の順番待ち（キュー）に自動消化・再送を足す | Issue #177 |
| 1.17 | 2026-11-29 | スコープの webhook の説明に自動クローズ（`queue.closed`）を追加し、用語の順番待ち（キュー）に、完了したペインの自動クローズ（`dispatch_task` が受理したペインだけ）を足す | Issue #177 |
| 1.18 | 2026-12-03 | スコープの webhook の説明：`queue.closed` をやめ、自動クローズの判定は `pane.idle_report` に載せる（Issue #180） |
| 1.19 | 2026-12-04 | 自動クローズの対象は `dispatch_task` が受理したペインだけ（手で流した `dispatch` は閉じない）。`dispatch` を呼べるクライアントを `[ops] manual_dispatch_clients` で限れる。メモの `accepted_via`（Issue #180 の追加。P-132） | Issue #180 |
| 1.20 | 2026-12-12 | ツール数 27→29（見る 13・操作 16。`sweep_status`・`queue_move_front` を追加）。ドキュメントマップに API 仕様：順番待ちのツール（endpoints-queue.md）を追加 | Issue #199〜#203 |
| 1.21 | 2026-12-15 | ツール数 29→30（操作 17。`notify_set_secret` を追加） | Issue #197 |
| 1.22 | 2026-12-18 | ドキュメントマップ：`endpoints-pane.md` が 300 行を超えたので `ask_card`・`ask_pick` を `docs/api/endpoints-ask.md` に分け、API 仕様（ペイン）の担当ツールから外す。内容の変更なし | Issue #160・#161 |
| 1.23 | 2026-12-18 | ツール数 30→32（見る 15。`pane_tool_calls`・`pane_tool_output` を追加。omp のツール呼び出しを構造化して返す。API 仕様：ツール呼び出し（endpoints-toolcalls.md）を追加） | Issue #227 |
| 1.24 | 2026-12-22 | ツール数 32→33（操作 18。`pane_reserve` を追加。専用のペインには依頼を流さない） | Issue #234 |
