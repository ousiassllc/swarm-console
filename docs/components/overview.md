# コンポーネント設計

Go 1 バイナリを、責務ごとのパッケージに分ける。層の考え方は [アーキテクチャ設計 §3](../architecture/overview.md#3-レイヤー構造)、要件は [機能要件](../requirements/functional.md) を参照する。

## 1. コンポーネント依存関係

```mermaid
graph TD
    MAIN["cmd/swarm-console"]
    CFG["internal/config"]
    SRV["internal/server"]
    AUTH["internal/auth"]
    MCPAPI["internal/mcpapi"]
    TOOLS["internal/tools"]
    SESSION["internal/session"]
    PANE["internal/pane"]
    NOTES["internal/notes"]
    RENDER["internal/render"]
    SAFETY["internal/safety"]
    AGENT["internal/agent"]
    OMP["agent/omp"]
    CLAUDE["agent/claude"]
    CODEX["agent/codex"]
    TMUX["internal/tmux"]
    HOST["internal/host"]
    STORE["internal/store"]
    CLOCK["internal/clock"]

    MAIN --> CFG
    MAIN --> SRV
    MAIN --> AUTH
    SRV --> AUTH
    SRV --> MCPAPI
    MCPAPI --> TOOLS
    MCPAPI --> SESSION
    TOOLS --> PANE
    TOOLS --> SESSION
    SESSION --> PANE
    TOOLS --> NOTES
    TOOLS --> RENDER
    TOOLS --> SAFETY
    TOOLS --> HOST
    PANE --> AGENT
    PANE --> TMUX
    PANE --> HOST
    PANE --> CLOCK
    PANE --> NOTES
    RENDER --> PANE
    AGENT --> OMP
    AGENT --> CLAUDE
    AGENT --> CODEX
    NOTES --> STORE
    AUTH --> STORE
    TMUX --> CLOCK
    SAFETY --> CFG
    PANE --> CFG
```

- 依存は一方向。`internal/pane` はドメインの中心で、`tools`（`view`・`ops`・`toolkit`）・`render` が使う。
- `agent/*` は `internal/agent` の `Adapter` を実装し、`init()` で登録する（アダプタを足すには 1 パッケージ足すだけ。FR-AD-4）。
- 時計（`clock`）・tmux 実行（`pane.Tmux`。実装は `tmux.Client`）・ファイル（`store`）は差し替えられるインターフェース越しに使う。

## 2. パッケージ構成

```
swarm-console/
├── cmd/swarm-console/        main.go（serve / setup / token add|revoke|list / pair / version [--check]）。token・setup の引数と TTY 判定は `internal/cli`（`setup` の画面と保存は `internal/setup`）
├── internal/
│   ├── config/               config.toml・profiles.toml の読み込み・検証・既定値
│   │   └── tomledit/         config.toml の部分編集（値の範囲の置き換え・キーの追加。I/O なしの純関数）
│   ├── setup/                `setup` の画面（huh）、tailnet 候補の列挙、入力 → 編集操作の変換、保存（競合・検査・原子的書き込み）
│   ├── server/               HTTP サーバー、窓口ルーティング、リクエスト上限、監査ログ
│   ├── auth/                 tokens.toml、Bearer 検証、スコープ、token CLI
│   ├── pair/                 `pair`（swarm-viewer の接続文字列。`listen_addr` から url、4,096 バイトの事前確認、自動の token 名、`--scope report|ops` に応じた発行、`--qr` の QR 描画〔`qr.go`〕）
│   ├── session/              セッション ACL とセッション内のペイン解決（許可セッションの決定・`session` 引数の決め方・ペインの解決。状態を持たない純関数）
│   ├── mcpapi/               MCP サーバー（/report・/ops）、ツール・prompts・resources の登録
│   ├── tools/                ツールの組み立て（`New`・`Registry`。resources 用の窓口）。Linterly のディレクトリ上限のため、ハンドラは下の 3 つに分ける
│   │   ├── toolkit/          ハンドラの共有部品（`Tool`・`Result`・`Deps`・`Env`、引数の検証、JSON Schema の部品、エラー本文、監査用の `Audit`）
│   │   ├── view/             読み取り系 15 ツールのハンドラと、resources が使う同じ本文の組み立て
│   │   └── ops/              操作系 16 ツールのハンドラ（`file_get` は `ops/file.go`、`dir_list` は `ops/dir.go`、`dispatch_task` は `ops/task*.go`（メモの組み立ては `internal/tasknote`）、`queue_cancel` は `ops/queue_cancel.go`、`queue_move_front` は `ops/queue_move_front.go`）
│   ├── pane/                 ペイン台帳、位置解決、スナップショット、サンプラー、ロック、操作の実行
│   │   ├── layout/           位置の命名と段ごとの列数の計算（`pane.NamePositions`・`pane.NameLocalPositions`・`pane.ComputeLayout` の本体。Linterly のディレクトリ上限のため分離。`pane` を import しない）。質問カードとフォームの整形は `cardview/`
│   │   └── ops/              操作の実行（`pane.Ops` の実装。Linterly のディレクトリ上限のため分離）。ペインごとの排他は `panelock/`
│   ├── agent/                Adapter インターフェース、レジストリ、共通ヘルパー
│   │   ├── omp/
│   │   │   ├── transcript/   会話の記録（セッションの jsonl）の末尾の読み取りと、`ask` ツールの引数の解析（tern の画面の土台。Issue #121）
│   │   │   └── toolcalls/    会話の記録の、ツール呼び出し 1 件ごとの構造化（後ろ向きの読み取り。`pane_tool_calls`・`pane_tool_output`。Issue #227）
│   │   ├── claude/
│   │   └── codex/
│   ├── queue/                `dispatch_task` の順番待ち・ペインの予約（`Scheduler`。`queue.json`）・自動消化（`autorun.Runner`）・再送・再起動時の整理・`dispatch_task` が受理して完了したペインの自動クローズ（`autoclose.Closer`。状態行・入力待ち 2 回・ジョブ行。FR-DIS-13〜22）・同じ repo のスイープを 1 本ずつ流す待ち（`sweep.go`）・先頭への割り込み（`front`・`MoveFront`）・`plugin_dir` つきペインの記録（`plugin.go`）
│   │   └── autorun/          順番待ちの自動消化（`Runner`）。自動クローズは `autoclose/`（どちらも Linterly のディレクトリ上限のため分離）
│   ├── sweepstatus/          `sweep_status`：スイープの作業フォルダのメインのリポジトリの `.sweep/`（`state.json`・`queue.txt`・`metrics.jsonl`）を読むだけの純粋な読み取り（`Read(ctx, cwd)`。FR-DIS-27）
│   ├── notes/                メモ・履歴、検証、秘密検出
│   ├── render/               report のテンプレート組み立てと、dispatch の指示文の組み立て（`profiles.toml` の条件から。テンプレートなし）
│   ├── safety/               パス検証、制御文字・長さの検証、秘密文字列
│   ├── tmux/                 tmux コマンド実行（`Client`。`pane.Tmux` インターフェースを実装）
│   ├── host/                 負荷・メモリ・ディスク・/proc・認証期限の読み取り
│   ├── store/                原子的ファイル書き込み、権限検査
│   ├── clock/                時計インターフェース（テストで固定）
│   ├── updatecheck/          GitHub Releases の最新版の取得・版の比較・結果の保持・定期確認（FR-UPD）
│   ├── selfupdate/           自己更新（ダウンロード・SHA256SUMS の検証・入れ替え・試運転と戻し。FR-UPD-11〜20）
│   ├── reportsummary/        最終報告の先頭の `## 要点` ブロックのパース（`summary`。`report_read` と webhook の件を作るときが同じ関数を使う。FR-R4）
│   ├── reportvalues/         レポートに足す値の収集（`omp usage --json`・`omp update --check` の実行と読み取り・間隔・最後の結果の保持。FR-REP-10〜18）
│   ├── webhook/              ペインが working → idle になりレポートが書けた回ごと（pane.idle_report）・asking になった回ごと（pane.asking）・順番待ちの流れ始め／failed（queue.started・queue.failed）と自動クローズの判定（閉じたあとの pane.idle_report。`queuehook/`。対象のペインは `Options.Hold` で Notifier が件を作らない）の webhook 送信（回の台帳・本文・再送。FR-STATE-1〜16）。POST 1 回分（署名・認証ヘッダー・再送の間隔）は `transport/`、失敗の分類は `httpfail/`、台帳の見張りの写しは `watchledger/`
│   ├── apperr/               エラーコードと固定メッセージ（API 仕様 §3）
│   └── app/                  配線（設定・アダプタ・tmux・pane・tools・mcpapi・server の組み立て）
├── templates/                report.ja.md・report.en.md（go:embed の既定。dispatch の指示文はテンプレートではなく `profiles.toml` の条件から `render` が組み立てる）
├── testdata/screens/         実画面サンプル（omp/ claude/ codex/）
├── testdata/native/          tern の画面の実機サンプル（`omp/`：会話の記録 `session.jsonl` と画面 `classic-*.txt`・`title-*.txt`。decisions.md P-114）
├── testdata/config/          手書きの config.toml の見本（`handwritten.toml`。`setup` の編集テスト）
├── test/fakeagent/           擬似エージェント（サンプル画面を出し、キーに反応する）
├── test/integration/         実 tmux ＋ fakeagent ＋ MCP クライアントの統合・受け入れテスト
│   └── toolintegration/      `file_get`・`ask_pick`・複数セッションの統合テスト（Linterly のディレクトリ上限のため分離）
├── test/setup/               `setup` の画面のテスト（実 tmux の専用ソケットのペインで `swarm-console setup` を起動し、`send-keys` で入力して確かめる。NFR-TEST-13）
├── deploy/                   swarm-console.service（systemd ユーザーサービス）
├── scripts/                  install.sh（`make install`。最新リリースの取得・照合・配置・systemd 常駐。FR-INS）と、そのテスト install_test.sh
├── docs/                     仕様書
└── .github/                  workflows/ci.yml・release.yml、scripts/plan-release.sh（次の版を決める）と、そのテスト
```

## 3. コンポーネントの責務

| コンポーネント | 責務 | 主な公開 IF | 依存する要件 |
|---------------|------|-----------|-------------|
| `config` | 設定の読み込み・検証（未知キー拒否）、既定値、`~` 展開、`profiles.toml`。`setup` も同じ検証を使えるよう、検証関数と読み込み本体を公開する（コピーしない） | `Load(path) (*Config, error)`、`ParseBytes(data, path)`、`CheckListenAddr`・`CheckSessions`・`ExpandPath`、`Profiles`、`Webhook`（`[webhook]`。`Enabled()`）・`Ops`（`[ops]`。`ManualDispatchClients`・`ManualDispatchAllowed(name)`・`HoldLimit`。キーが無ければ全員に許す。`HoldLimit` は `autoclose_hold_limit`、既定 5 分）・`Secret`（URL・鍵・トークンを伏せ字で持つ型。`Reveal()` だけが値を出す）・`WebhookStatePath`（台帳のパス）・`PluginRoots`（`plugin_dir_roots`。`dispatch_task` の `plugin_dir` を置いてよい根。既定 `~/.nefos-base/skills/`。リンク解決済み） | FR-POS-1, FR-AD-2, FR-DIS-3, FR-SET-5 |
| `config/tomledit` | `go-toml/v2` の `unstable.Parser` で値のバイト範囲を取り、変更したキーの値だけを置き換える・無いキーを足す。変更範囲の外を 1 バイトも変えない（ER §5.1） | `Edit(src []byte, ops []Op) ([]byte, error)`、`Op{Key []string, Value any}` | FR-SET-3, NFR-OPS-8 |
| `setup` | `huh` のフォーム（項目と順番は FR-SET §11.1）、`net.InterfaceAddrs` による tailnet 候補、現在値の読み込み、変更したキーだけの `Op` への変換、保存前の検査・競合検出・`store.WriteFileAtomic`、任意のトークン発行（`auth.Add`） | `Run(ctx, Options) error`（`Options{Path, Out, Home, Prompter, IssueToken}`。`Path` は `config.toml` のパス、`Prompter` は画面の差し替え、`IssueToken` は `token add` と同じ処理の注入で FR-SET-10）。tailnet 候補は `HostCandidates()`（`net.InterfaceAddrs` を直接呼ぶ）と `Candidates(addrs)`（引数のアドレスから選ぶ純関数。差し替えの接点） | FR-SET, NFR-OPS-8, NFR-OPS-9 |
| `server` | `net/http` の起動、`/report`・`/ops` のマウント、本文上限、`listen_addr` の検証、監査ログ、グレースフル停止 | `New(Options) (*Server, error)`（`Options{ListenAddr, Auth, Report, Ops, Logger, ShutdownTimeout}`）、`Server.Serve(ctx)` | NFR-SEC-1, NFR-SEC-13, NFR-AVL-7 |
| `auth` | `tokens.toml` の読み込み（更新時刻で再読込）、`allowed_sessions` の検証、定数時間照合、スコープ判定、`token add/revoke/list`（`add` は `--sessions`。`pair` も `add` を使う）、`Add`・`Revoke` が書く前に `<tokens.toml>.lock` を `flock` してプロセス間も直列化する（`List` はロックしない） | `Open(path, clk, logger)`（`logger` は再読み込み失敗の警告の出力先。nil なら出さない）、`Authenticator.Authenticate(header) (Client, error)`、`Client{Name, Scope, AllowedSessions []string}`（`nil` は `sessions` 全部、値があれば明示のリスト）、`Add`（名前が使われていれば `ErrNameInUse` を `errors.Is` で判定できる形で返す）・`Revoke`・`List(path) ([]Info, error)`（`Info` はハッシュ・平文を持たない） | NFR-SEC-3〜6, FR-SESS-1〜3, FR-PAIR-6〜7 |
| `pair` | `swarm-console pair`：`listen_addr` から tailnet の IP の `url` を作る（決められなければ発行しない）、接続文字列の組み立て（順は `v`・`url`・`token`・`name`・`sessions`。4,096 バイトを仮の token で事前確認）、自動の token 名（`viewer-<ホスト名>-<yyyymmdd>`、`--scope ops` は `viewer-ops-<ホスト名>-<yyyymmdd>`。重なれば `-2`…。`auth.ErrNameInUse`）、`--scope`（`report` 既定・`ops`）に応じた発行（`auth.Add`）と `url` の path（`/report`・`/ops`）、`ops` の標準エラーの警告 | `Run(args, stdout, stderr) error`、`Help`、`ErrUsage`（テストでは `Deps{Hostname, Now}` を差し替える） | FR-PAIR-1〜6 |
| `mcpapi` | 公式 SDK で 2 つの MCP サーバーを作り、窓口ごとにツールを登録（`/report` には見るツールだけ）。prompts・resources の登録。`tools/call` ごとに `toolkit.Audit` を ctx に載せ、`file_get` が埋めた取得先のパス・サイズを監査ログの `Event`（`Path`・`Size`・`HasSize`）に写す | `NewReportServer(Options)`、`NewOpsServer(Options)`（`Options{Tools, Version, Logger, Audit}`）、`NewHTTPHandler(s)` | FR-SAFE-6, NFR-SEC-12 |
| `tools` | ツール 33 個のハンドラ。`pane_reserve`（`tools/ops/panereserve`）は `queue.Scheduler.SetDedicated` で専用のペインを変える。`pane_tool_calls`・`pane_tool_output`（`tools/view/toolcalls.go`）は `toolkit.Deps.ToolProbes`（エージェント名 → `agent.ToolCallProbe`。omp は `agent/omp/toolcalls`）でセッションの記録を読み、`safety.RedactSecrets` で秘密を伏せてから切る。`notify_add`・`notify_list`・`notify_remove`・`notify_set_secret`・`dispatch_task` の `notify_id` は `destination.Store`（`toolkit.Deps.Destinations`）を使う。`dispatch_task`・`queue_list`・`queue_get`・`queue_cancel`・`queue_move_front`・`sweep_status` は `queue.Scheduler` を使う（`toolkit.Deps.Queue`）。`sweep_status`（`tools/view/sweep.go`）は `Scheduler.Lookup` で依頼の `cwd` を引き、`sweepstatus.Read` で `.sweep/` を読む。`dispatch_task` の `plugin_dir` は `safety.Policy.CheckPluginDir` で検証し、`agent.StartOptions.PluginDir` に渡す。引数検証、窓口の権限確認、`dispatch` を呼べるクライアントの確認（`[ops] manual_dispatch_clients`。引数検証より前。`manual_dispatch_forbidden`）、`session` の決定と `pane` の解決（`session` パッケージ経由）、エラーコードへの変換。`dir_list`（`tools/ops/dir.go`）は `pane_start` の `cwd` の候補を 1 階層ずつ返す（隠し・ファイル・`denied_paths` の配下・外へ出るリンクは載せない）。`file_get`（`tools/ops/file.go`）は許可リスト（ペインの `cwd`・`report_dir`・`file_get_roots`）の組み立て、有限読み取り、先頭 12 バイトでの種類判定（違えば残りを読まない）を持つ | `New(toolkit.Deps)`、`Registry`。共有部品は `toolkit` パッケージ（`Tool` 構造体（名前・説明・スキーマ・ハンドラ・`Scope`）、`Deps`、`ErrorText`、`WithAudit(ctx)`・`Audit`（ツールが監査ログへ足す値））。ハンドラは `tools/view`（見る 13）と `tools/ops`（操作 16） | API 仕様 §5 |
| `session` | 許可セッション（`auth.Client.AllowedSessions` と `config.sessions` の共通部分）の計算、`session` 引数の決め方（`invalid_args`・`session_forbidden`・`session_required`）、決めたセッションの中での `pane` の解決（別のセッションのペインに当たるときの `session_forbidden`・`invalid_args`）。`tools` と `mcpapi`（resources）が使う | `Allowed(granted, configured)`、`Pick(allowed, configured, arg)`、`Resolve(snap, allowed, in, arg)` | FR-SESS-4〜6・11 |
| `pane` | スナップショットとサンプラー、位置の命名（全体の名前とセッション内の名前）、ペインロック（`pane/ops` の `Operator.Lock`）、`send_text`・`ask_pick` などの操作実行（ペイン引数の解決は `session` パッケージ） | `Registry`（`Current`・`Refresh`・`Tail`・`Card`）、`Snapshot`（`Find`・`ForSession(session)`。`ServerStart` は tmux の起動時刻）、`Deps.Observer`（`SnapshotObserver`。`build` が作ったスナップショットを作った順に 1 つずつ受け取る。nil なら何もしない）、`Ops` | FR-POS, FR-STATE, FR-O |
| `queue` | 順番待ち・空きペインの選択・予約（空き→予約中→作業中）・重複判定・`failed` の保持・取り消しを 1 つのミューテックスで持つ（`Scheduler`）。`queue.json`（600・アトミック書き・壊れたら退避）に保存する。ロックの中で tmux に触れず、送信は予約を確定してからロックの外で行う（`Run` が結果をロック内で反映）。`dispatch`（ペイン指定）も `Guard` で同じロックの対象。同じ repo のスイープ系（`issue-sweep`・`refine-sweep`。`IsSweepSkill`）が `starting`・作業中のあいだ、後ろのスイープ系の待ちを流さず（`sweepHolderLocked`。`Listed.HeldBy`）、ほかの依頼を先に流す（`nextLocked`）。`front: true`・`MoveFront` は先頭へ入れた待ち（`Entry.Front`）を `waiting` の先頭側に並べる（順番は `starting` が先）。`idle` のペインは `plugin_dir` が合うものだけ空き（`freePaneLocked`。`plugin_panes`＝`pluginOfLocked`）。`Lookup` は `entries`・`active`・`closable`（自動クローズを決める前）から依頼を引き、`sweep_status` に `cwd` を返す（ペインを閉じたあと・`queue.json` から外れたあとは `not_found`）。`Runner` は `Registry` のスナップショットの観測（`Observe` は印を付けるだけ）と `Wake`（待ちの変化）で目を覚まし、流せる待ちがあるときだけ `ClaimNext` → `Run` を別の goroutine で行う（専用のポーリングなし。起動時に `Reconcile` と 1 回目の消化。停止は送信中の依頼を待つ）。`Closer` は `dispatch_task` が受理して idle に戻ったペイン（`closable`。`autoclose: false`・`Options.Exclude`（`[autoclose]`）は除く。手で流した `dispatch` の受理は `AcceptDispatch(ref)` がそのペインの前の `closable` を外すだけで、対象にしない。Issue #180）を、同じスナップショットの観測で見て、閉じる 4 条件（FR-DIS-20。要点の状態行 `状態: 完了`・受理後の最終報告・入力待ちを 15 秒あけて 2 回・`agent.JobProbe` のジョブ行無し）をすべて満たしたときだけ、`BeginClose` でペインを予約し、`archive.Archiver`（`archive.FileArchiver`。最終報告のコピーとメモの書き出し）の控えが両方できたのを確かめてから `ClosePane` により閉じる。閉じるかどうかを決めたら（閉じた・閉じない・失敗。試し直さない）`Settle` で対象から外し、`EventSink.IdleReport` を 1 回だけ出す（停止は閉じている最中のペインを待つ）。`HoldsIdleReport` は webhook の `Options.Hold` に渡り、対象のペインの `pane.idle_report` を Notifier に作らせない（置いた回の要点・パスは `webhook.HeldRound` で受け取り、対象の `held` に残す）。決める前に対象から外れた対象の置いた通知は `superseded`（状態は `superseded`、置いた要点は `HeldSummary`）（次の依頼・手の `dispatch` では指示文を送る前に `Run`・`Guard` が `FlushHeldReports` を呼ぶ）、`Options.HoldLimit`（`[ops] autoclose_hold_limit`。既定 5 分）たっても決まらない対象の置いた通知は `wait_timeout` で、`Closer.Pass` が `FlushHeldReports` で出す。置いた対象がまた動き出しただけ（`Resumed`）では出さず外さない。`wait_timeout` のあとも対象には残り（`TimedOut`）、決めた通知は `Report.AfterTimeout` で `event_id` を変える。`app` の `snapshotFan` が `webhook`・`autorun.Runner`・`Closer` に同じスナップショットを配る | `New(Options)`、`Submit`・`ClaimNext`・`Run`（`accepted: false` の再送つき）・`Fail`・`Guard`・`Reconcile`（再起動時の `starting` の整理）・`Claimable`・`Wake`・`List`・`Get`・`Cancel`・`MoveFront`・`Lookup`（`Ref`）、`autorun.Runner`（`autorun.New`・`Observe`・`Start`。順番待ちの自動消化。`pane.SnapshotObserver`）、`Closer`（`NewCloser`・`Observe`・`Start`・`Pass`。完了したペインの自動クローズ）、`Targets`・`BeginClose`・`Settle`・`HoldsIdleReport`・`FlushHeldReports`・`AcceptDispatch`（自動クローズの対象と予約。`dispatch` の受理で、そのペインの前の対象を外すだけ）、`archive.FileArchiver`（`archive.Archiver`。閉じる前の控え）、`ClosePane`（`pane_close` と同じ経路の `CloseFunc`。再送と自動クローズが使う）、`EventSink`（`queue.started`・`queue.failed`・自動クローズの判定（`Report`）の出口。`LogSink`・`Sinks`。webhook へは `webhook/queuehook.Sink`） | FR-DIS-13〜22 |
| `agent` | アダプタの契約（下記 §4）とレジストリ。設定の上書きの適用。組み込みのエージェント名の一覧（`Builtin()`・`IsBuiltin(name)`。並びの定義はここ 1 か所）。起動時の `model`・`thinking` の検査と起動行の組み立て（`startopts.go`。シェルを通る値の検査はここ 1 か所。`notes` の `model`・`thinking` の検査も同じ関数） | `Adapter`、`Register(name, factory)`、`New(name, ov)`、`Names()`、`Builtin()`、`IsBuiltin(name)`、`StartOptions`（`NewStartOptions(agent, model, thinking)`・`Validate`・`Command(agent, base)`・`IsZero`。`PluginDir` は `dispatch_task` が検証して入れ、claude のとき ` --plugin-dir '<実パス>'` を足す）、`ValidModel`・`ValidThinking` | FR-AD |
| `notes` | `notes.json` の読み書き、`note_set` のマージ・検証、履歴、孤児化 | `Store`、`Get/Set/Log/Archive/History`、`MarkAccepted(ctx, paneID, via)`（受理の経路の印 `accepted_via` をサーバーが書く。`Set` は書けない） | FR-NOTE |
| `render` | `report`（markdown/json、`ja`/`en`）と `dispatch` の指示文のレンダリング。純関数（スナップショット＋設定 → 文字列） | `Report(ReportInput)`、`Dispatch(DispatchInput)` | FR-REP, FR-DIS |
| `reportsummary` | 最終報告の先頭の `## 要点` ブロックだけを読み、`summary`（`ok`・`status`（状態行。Issue #180）・`what_done`・`result`・`ask`・`next`・`truncated`。失敗は `{ok: false, error}`）にする純関数。各値 1,000 字・窓 20,000 字。`report_read` と `webhook`（件を作るとき）が同じ関数を使う。ファイルは開かない（開くのは `pane.ReadReportHead`。`O_NOFOLLOW`）。GitHub には問い合わせない | `Parse(text)`、`FromBytes(b)`、`Failed(reason)`、`Summary`（`MarshalJSON`） | FR-R4, FR-STATE-3 |
| `safety` | `cwd`・`file`・`file_get`・`dir_list` の許可判定（シンボリックリンク解決。`dir_list` は `file_get` の判定を根 `allowed_roots` で共有）、貼り付けテキストの検証、秘密パターン、秘密のファイル名（`IsSecretName`）、`file_get` の根にしない広すぎる `cwd`（`IsBroadCWD`）、`dispatch_task` の `plugin_dir` の許可判定（`CheckPluginDir`。`plugin_dir_roots` の下・`denied_paths` の外・`.claude-plugin/plugin.json` の `name` の検査。`internal/safety/plugin.go`） | `NewPolicy(cfg)`、`Policy`（`CheckCWD`・`CheckFile`・`CheckFileGet`・`CheckDirList`・`IsListableDir`・`CheckText`・`DetectSecret`・`CheckPluginDir`）、`DetectSecret(s)`、`IsSecretName(name)`、`IsBroadCWD(cwd, home)` | FR-SAFE, NFR-SEC |
| `tmux` | `list-panes`・`capture-pane`・`send-keys`・`load-buffer`＋`paste-buffer -p`（失敗時・中断時は自分が作った一意名のバッファだけ `delete-buffer -b`）・`select-pane -T`・`display -p`（開始時刻・ペインの pid とタイトル `PaneMeta`）の実行と出力の解析 | `Client`（`New(socket, opts...)`。`pane.Tmux` を実装する） | NFR-SEC-7, NFR-ENV-2 |
| `host` | `/proc`（負荷・メモリ・スワップ・CPU の差・稼働時間・プロセス木）、`statfs`（空きと使用率）、認証ファイルの期限 | `Host`（インターフェース）、`Reader`（実装。`NewReader(clk)`）。`Status(ctx, diskMounts)`、`ProcTree(pid)`、`AuthStatus(agent, authFile, now)`、`SampleCPU()` | FR-R5, FR-R6, FR-AD-5, FR-REP-13 |
| `updatecheck` | `releases/latest` の取得（タイムアウト・本文上限・`api.github.com` 以外へリダイレクトしない）、`vX.Y.Z` の検査、`semver` 比較、失敗の分類（`reason`）、最後の結果の保持、`serve` の定期確認の goroutine | `Checker.Check(ctx) Result`（`New(Options)`）、`Runner`（`NewRunner(RunnerOptions)`、`Start(ctx)`、`Snapshot() Snapshot`）。HTTP クライアントと `clock` を差し替え可能 | FR-UPD-1〜10, NFR-SEC-15, NFR-AVL-9 |
| `selfupdate` | `updatecheck` が `update_available` を返したときの入れ替え：許可ホスト内のダウンロード（サイズ上限・リダイレクト制限）、`SHA256SUMS` の検証、`~/bin/swarm-console/` の 5 ファイルへの書き込み（`.new` → `.old` ハードリンク → マーカー → `rename`）、起動時の試運転と戻し（`boots`・`.old` の `rename`・`update-failed`）、`apply` の状況の保持。入れ替え後は `serve` に正常終了を要求する（`systemctl` は実行しない） | `Updater`（`New(Options, trial)`、`Apply(ctx, latest) error`、`Status() Apply`）、`Probation(dir, version, clk, logger) Decision`（起動の最初）。HTTP クライアント・実行ファイルのパス・`clock`・ホームを `Options` で差し替え可能 | FR-UPD-11〜20, NFR-SEC-14・15・16, NFR-AVL-10 |
| `reportvalues` | `omp usage --json`・`omp update --check` の引数固定の実行（シェルなし・`/dev/null`・打ち切り・出力上限）、出力の読み取りとアカウント名の規則、`status`・`reason` の分類、最後の結果の保持（`stale`・`pending`・`disabled`）、`usage_interval`・`update_check_interval` ごとの収集（前の実行が終わるまで次を始めない）。メール・`accountId` を結果に持たない | `Collector`（`New(Options)`、`Usage() Usage`、`Omp() Omp`、`Start(ctx)`（終了待ちの `wait func()` を返す））、`Runner`（インターフェース。`Run(ctx, Command)`。`Command` は引数固定の 2 つだけ。実体は `ExecRunner`）。実行ファイル・`clock` を差し替え可能。`app` が `pane` の `Values`（`Usage()`・`Omp()`・`UpdateInfo()`）として渡し、スナップショットを作るときに最後の結果を読む | FR-REP-10〜18, NFR-SEC-7, NFR-TEST-17 |
| `webhook` | `pane.SnapshotObserver` として、スナップショットごとにペインの回（`working` を見る → `idle` → 最終報告が基準から変わった。基準は、その回の `working` を最初に見たときの最終報告。1 件送った回のあとの次の回は、その件を作ったときの最終報告＝台帳の `report_sent`。FR-STATE-1）を進め、回ごとに 1 件（outbox）を作り、さらにペインが `asking` になった回（`asking` を見始めてから `asking`・`unknown` 以外を見るまで。台帳の `asked`）ごとに `pane.asking` を 1 件（FR-STATE-9〜11）作って、ペインのセッションの送り先（`[webhook.sessions."<名>"]`、無ければ `[webhook]`。`config.Webhook.Target`。FR-STATE-8）へ POST する。回（ペインごと）と件（本文・送った回数。回と独立に再起動をまたぐ）は `webhook-state.json`（600。ER §9）に記録する。tmux の起動時刻（`Snapshot.ServerStart`）が変われば回を捨て、続けて 2 回見えないペインの回も捨てる（ペインが 1 つも無いスナップショットは数えない）。最終報告が通常のファイルでない（リンク）ときは「無し」。受理を確かめられなかった指示の見張り（`pane.Unaccepted`。FR-STATE-12）は、スナップショットごとに台帳の `watch` へ写し、起動時に台帳から引き継ぐ（Issue #118）。再送は上限つきの倍々の間隔（送った回数は再起動をまたいで共有）、リダイレクトは追わず、失敗の理由は URL を含まない固定の語でログに残す（POST・署名・認証・間隔は `webhook/transport`、分類は `webhook/httpfail`）。秘密の値は `config.Secret`（`fmt`・`slog`・JSON で伏せ字）で持つ。`url` が無ければ作らない（`app` が nil） | `Notifier`（`New(Options)`、`Observe(snap)`、`Start(ctx)`（終了待ちの `wait func()` を返す）。`fmt`・`slog` には固定の文だけを出す）、`Payload`。`ReportFS`・`http.Client`・`Sleep` を差し替え可能。`Enqueue(session, event_id, body)` で、呼び出し側が作った本文を同じ outbox に入れられる（`webhook/queuehook` が `queue.EventSink` を実装し、`queue.started`・`queue.failed` の本文 `Payload` を作って入れる。FR-STATE-14・15）。`pane` の `Deps.Observer` に渡す（`build` がスナップショットを作った直後に呼ぶ） | FR-STATE-1〜7, NFR-SEC-18, NFR-TEST-19 |
| `store` | 一時ファイル → fsync → rename の書き込み、権限検査（600）、フォルダの検査（持ち主・リンクでないこと・親フォルダを根へ向かって検査。権限だけなら直す。`report_dir` が使う） | `WriteFileAtomic`、`CheckMode`、`CheckDir(path, want, uid)` | NFR-AVL-3 |
| `clock` | `Now()`、`After()` を持つインターフェース。テストでは固定・手動進行 | `Clock` | NFR-TEST-5, NFR-TEST-7 |

## 4. アダプタのインターフェース

アダプタは「起動コマンド」「終了コマンド」「状態の判定」「質問カードの読み取り」「選択のキー操作」「画面の飾りの取り除き」を持つ（FR-AD-1）。

```go
// 画面は capture-pane -p の出力を行に分けたもの（ANSI なし）。
type Screen struct {
    Lines  []string // 画面の最後から最大 80 行
    Width  int
    Height int
}

type Detection struct {
    State    State  // Working | Asking | Idle | Unknown（shell はプロセス情報で決める）
    Activity string // いまの 1 行（なければ ""）
    Elapsed  string // 画面の経過時間表示（なければ ""）
}

type Card struct {
    Question     string
    Options      []Option // N（1 始まり）, Label, Recommended
    Cursor       int      // 現在のカーソル番号（1 始まり、不明なら 0）
    AllowsCustom bool
}

type Key struct {
    Name string // "Up" | "Down" | "Enter" | 数字 "1".."9"
}

// 任意のインターフェース（アダプタが Adapter に加えて実装する）：
//   PasteMenu・Submitter・Toggler・WorkProbe・TurnProbe・ReactionProbe（omp。Issue #120）・OutcomeProbe・JobProbe（omp。自動クローズ。Issue #177）、
//   Native（omp。Issue #121）：tern の画面（TSP）のペインを会話の記録から読む。
type Native interface {
    NativeTitle(title string) bool                           // pane_title が tern の画面か（omp は "tsp;" で始まる）
    NativeScreen(pid, maxLines int) (NativeView, bool)       // 会話の記録から組み立てた、普通の画面と同じ形の画面
    NativeDelivered(pid int, text string, since time.Time) bool // since 以降に text が指示として記録されたか
}

type Adapter interface {
    Name() string                         // "omp" | "claude" | "codex"
    StartCommand() string                 // "omp"
    ExitCommand() string                  // "/exit" | "/quit"
    MatchProcess(argv []string) bool      // /proc で見たプロセスが自分か（process_match）
    MatchScreen(s Screen) bool            // プロセスで特定できないときの補助
    Detect(s Screen) Detection            // working / asking / idle の判定と活動・経過
    ParseCard(s Screen) (Card, bool)      // 質問カードの読み取り（asking のとき）
    PickKeys(c Card, n int) ([]Key, error) // カーソルを n へ動かすキー列
    CustomKeys(c Card) ([]Key, error)     // 「その他」を選ぶキー列（text 用）
    Clean(lines []string) []string        // 枠線・TODO 表示・ステータス行を除く
    StableText(lines []string) string     // 揮発部分（スピナー・経過）を除いた本文（ハッシュ用）
}

// 大きな貼り付けの直後に確認メニューを開くエージェント（omp）のアダプタだけが、Adapter に加えて実装する（Issue #99）。
type PasteMenu interface {
    PasteMenuOpen(s Screen) bool          // 画面が貼り付けの確認メニューを出しているか
    PasteMenuClose() Key                  // メニューを閉じるキー（本文を変えない選択肢。omp は Escape）
}
```

- 各アダプタは、判定に使う正規表現を `Patterns`（`working`・`ask`・`idle`・`spinner`・`status_line`・`border`・`process_match`）として持つ。組み込みの既定値を `config.toml` の `[agents.<name>]` で上書きできる（FR-AD-2）。
- 状態の決定（`pane` パッケージ）：①プロセス木で `Adapter` を特定（なければ `MatchScreen`。木が読めても読めなくても、前面コマンドがシェルでエージェントがいなければ画面は見ずエージェントなし。Issue #35）→ ②`Detect` が `Asking` なら `asking`、`Working` なら `working`、どちらでもなければエージェントありで `idle` → ③エージェントなしで前面コマンドがシェルなら `shell` → ④それ以外 `unknown` → ⑤`working` で画面無変化が `stalled_after` 以上なら `stalled`。
- 質問カードの操作は、omp は ↑/↓＋Enter、Claude Code・Codex は ↑/↓＋Enter（カーソルが読めないときだけ数字キー。数字キーは押した時点で確定する画面がある：Codex の実画面と Claude の質問カードの実画面で確認。Claude の許可確認は未確認。P-22）。具体的な画面の目印は [agent-patterns.md](../architecture/agent-patterns.md)（P-22。実画面サンプルは `testdata/screens/`）。

| アダプタ | `PickKeys` | `CustomKeys` | 備考 |
|----------|-----------|--------------|------|
| `omp` | `Up`/`Down` を差分だけ | 「その他」の項へ `Down` | Ask カード |
| `claude` | `Up`/`Down` の差分（カーソルが読めないときだけ数字キー。質問カードでは数字キーを押した時点で確定する。許可確認は未確認） | 「その他」の項へ | 選択肢つき確認 |
| `codex` | `Up`/`Down` の差分（カーソルが読めないときだけ数字キー。数字キーは押した時点で確定する） | 常に `custom_not_allowed`（自由入力の項がない） | 承認の確認 |

## 5. 主要な型とフロー

### 5.1 ペイン台帳とスナップショット

```go
type Snapshot struct {
    At       time.Time
    Host     host.Status
    Layout   Layout
    Panes    []PaneState      // 位置順
    Warnings []Warning
}

type Registry interface {
    Current(ctx) (*Snapshot, error)   // snapshot_ttl 内ならキャッシュ、古ければ singleflight で取り直す
    Refresh(ctx) (*Snapshot, error)   // 強制再取得（操作の後）
    Tail(ctx, ref Ref, lines int, raw bool) (Tail, error) // pane_tail
    Card(ctx, ref Ref) (*agent.Card, error)               // 質問カード（asking でなければ nil）
}
```

- サンプラーは `poll_interval` ごとに `Refresh` を呼ぶ。ペイン単位の取得は並列（同時 8、各 tmux 呼び出し 3 秒でタイムアウト）。
- 位置の命名は純関数 `NamePositions(panes, cfg) map[string]string`（キーは tmux のペイン ID）。テストは座標表から期待値を引く。
- ペインごとの排他（`lock_timeout`）は `Registry` ではなく、操作を実行する `pane/ops` の `Operator.Lock(ctx, id) (unlock func(), error)` が持つ。

### 5.2 操作の実行（`pane.Ops`）

| 操作 | 主な手順 |
|------|---------|
| `PickAsk(ref, n, text)` | ロック → カード読み取り → `PickKeys` → キーのあと画面に反映されるまで（最大 1 秒）取り直して検証（合わなければ読めたカーソルから差分を送り直す。最大 3 回）→ Enter → 閉じ・`working` を待つ |
| `SendText(ref, text)` | ロック → 検証 → `load-buffer -`（標準入力・一意なバッファ名）→ `paste-buffer -p -d`（失敗・中断したら `delete-buffer -b <一意名>` で本文を残さない）→ 1 秒 → 貼り付けの確認メニューが開いていれば閉じるキーを送って閉じるまで待つ（`agent.PasteMenu` を実装したアダプタだけ。閉じなければ Enter を送らず `ok:false`）→ Enter → 受理を待つ（2 秒たっても `idle` と読めるときは、期限の中で Enter を 2 秒おきに送り直し、回数・経過時間をログに残す。P-101・P-102）→ 送る前が `working`・`stalled` なら、`agent.ReactionProbe`（omp のセッションの jsonl。`PaneState.AgentPID`）で `reaction` が決まるまで待つ（500 ms ごと。上限は受理のあと `max(accept_timeout, start_timeout)`。`acted` なら `ok`・`accepted` を `true`。`idle` のペインでは読まない。P-109）。`render.DispatchInput.FollowUp` で組み立てた全文は tools 層が渡す |
| `Escape(ref)` | ロック → `send-keys Escape` → 状態遷移を待つ → `notes.Log` |
| `Start(ref, agent, cwd, title, opts)` | 検証（`opts` を含む。何も送る前に落とす）→ ロック → `select-pane -T` → `cd <cwd>` → 起動コマンド（`opts.Command(agent, 上書き後の起動コマンド)`。指定があれば末尾に旗を足した 1 行。`opts` が空なら今までと同じ）→ `idle` を待つ。`opts` があれば結果の `StartCommand` に送った 1 行を載せる |
| `Close(ref)` | ロック → 終了コマンドを「文字列 → 1 秒 → Enter → 1 秒」で送る → 状態が `shell` に戻るまで待つ（スナップショットを 500 ms ごとに取り直す。上限は `accept_timeout` と `start_timeout` の長いほう（`closeWindow`。P-135）。超えたら何も送らず `apperr.ExitTimeout`）→ `cd ~`・`clear` を同じ間隔で送る → タイトル消し → 画面確認（同じ上限まで待つ）→ `notes.Archive` |
| `Dispatch(ref, args)` | ロック → 状態確認（`idle` に `args.Start`（`model`・`thinking`）があれば `start_options_not_applicable`）→ `render.Dispatch` → 検証 → （`Start`。`args.Start` を渡す）→ 古い報告を移動 → `SendText` と同じ貼り付け・メニューを閉じる・Enter・受理待ち（閉じなければ `sent: true`・`ok: false`）→ `notes.Set` |

固定時間の待ち（1 秒）は元仕様の手順どおり。それ以外の待ちは上限付きの条件待ち（ポーリング）で、`clock` を通す。

### 5.3 ツール層

```go
type Tool struct {
    Name        string
    Description string   // クライアントによらず同じ文面（report には「手を加えず表示する」、send_escape には「オーナーの OK があるとき」）
    Scope       Scope    // ScopeReport（/report と /ops）| ScopeOps（/ops のみ）
    Schema      any      // 引数の JSON Schema（未知キー拒否）
    Handler     func(ctx, Client, json.RawMessage) (Result, error)
}
```

- `Registry.ForEndpoint(endpoint)` が窓口に応じたツール集合を返す。`/report` の MCP サーバーには `ScopeReport` のツールだけ登録する（API 仕様 §1.1）。
- ハンドラは `*Error{Code, Message, Details}` を返し、`mcpapi` が `isError: true` の応答に変換する（API 仕様 §3）。メッセージ文は `internal/tools/toolkit/errors.go` の表に集約する（クライアントで差が出ない）。

## 6. テスト構成

| 層 | 方法 | 主な確認 |
|----|------|---------|
| アダプタ | `testdata/screens/<agent>/*.txt` ＋ 期待結果の表（`state`・`card`・`activity`・`PickKeys`） | 状態判定・カード読み取り・キー列（NFR-TEST-6） |
| 位置の命名 | 座標表の単体テスト | 段・列・複数セッション・複数ウィンドウ・固定名 |
| レンダリング | ゴールデンファイル（`report` の `ja`・`en`、`dispatch` の全プロファイル） | 決定性・1 文字一致（NFR-TEST-5） |
| メモ | 一時ディレクトリ ＋ 書き込み途中停止の注入 | 壊れない・秘密拒否・500 件・50 行 |
| 安全 | 表駆動 | 許可外の `cwd`・`file`・制御文字・シンボリックリンク・秘密パターン |
| 認証・許可セッション | `httptest`、`session` パッケージの表駆動の単体テスト | 401・403・失効・定数時間の経路・`/report` の `tools/list`、`allowed_sessions` の読み込み、`session` の決め方とセッション内のペイン解決（AC-7） |
| 統合 | 実 tmux（専用ソケット `-L`、一時セッション。2 セッション）＋ `test/fakeagent` | 各ツールの正常系と拒否（NFR-TEST-1〜4）、`pane_close` の画面確認、並び変更の警告、セッションごとの許可・`sessions_list`・resources の許可 |
| 受け入れ（自動化分） | MCP クライアント（SDK の client）で `/report`・`/ops` に接続 | AC-1〜AC-5・AC-7 のうち自動で担保できる範囲 |
| 設定の編集（`setup`） | `tomledit` の表駆動の単体テスト ＋ 手書きの見本ファイル（`testdata/config/handwritten.toml`）に対する「入力値 → 編集」の検査 ＋ 実 tmux のペインで `setup` を起動して `send-keys` で入力 | 変更範囲の外のバイト列が同一・`serve` と同じ検証・TTY でない起動の拒否・中止で書かない（NFR-TEST-12・13） |
| 新しい版の確認 | `httptest` で GitHub の応答を差し替え ＋ `clock` を進める | 結果の区別・版の比較・失敗の分類・`serve` が止まらない・`host_status.update`（NFR-TEST-14） |
| 自己更新 | `httptest` の偽の配信元 ＋ 一時ディレクトリの `HOME` ＋ `clock` を進める。実 systemd は使わない | 入れ替えの成功・検証失敗・各ステップの失敗で本体が残る・許可外のリダイレクト・ダウングレードしない・試運転の `boots` と 60 秒・戻し・`blocked`・`working` でも待たない（NFR-TEST-16）。実機の再起動と戻しは未確認の報告に明記 |
| レポートに足す値 | 録った `omp usage --json`・`omp update --check` の出力と偽の実行ファイル ＋ `/proc` 相当の固定入力 ＋ `clock` を進める | 5 アカウント・枠なし・`usd`・`exhausted`・壊れた JSON・打ち切り・`stale`・`pending`・`disabled`・CPU の 1 回目と 2 回目・スワップ無し・要対応への入り方・収集器の更新で同じスナップショットの出力が変わらない（NFR-TEST-17） |

### 6.1 擬似エージェント `test/fakeagent`

- 引数でアダプタ種別（`omp`・`claude`・`codex`）とシナリオ（`idle`・`working`・`ask`・`ask-custom`）を取り、サンプル画面を出力する。
- 標準入力のキー（↑/↓・数字・Enter・bracketed paste）に反応して画面を書き換える（`ask` で ↑/↓ → カーソル移動、Enter → 閉じて `working` へ）。omp は 100 行以上の bracketed paste を `idle` で受けると貼り付けの確認メニューを出す（Esc → `idle` に戻る。Enter → ログに `PASTE_MENU_ENTER` を残して `idle` に戻り、送信にならない）。`/exit`・`/quit` でシェルに戻る。
- 起動待ち・受理待ちはすべて準備完了の出力（標準出力の `READY` 行など）で同期し、固定時間の `sleep` を使わない（NFR-TEST-7）。

## 7. CI・リリース

| ワークフロー | トリガー | 内容 |
|-------------|---------|------|
| `ci.yml` | push・PR | `go build ./...` → `go vet ./...` → `golangci-lint` → `linterly check` → `bash .github/scripts/plan-release_test.sh`（release plan test）→ `bash scripts/install_test.sh`（install script test）→ `go test -race ./...`（tmux を `apt-get install tmux` で入れ、`tmux -V` で確かめる）。各コマンドは別ステップ。`runs-on: ubuntu-latest`。ステップの骨子は [環境構築：CI/CD](../environment/setup-ci.md#cicd) |
| `release.yml` | `ci.yml` の `workflow_run`（main への push の CI が成功）、タグ `v*` の push | `plan`（次の版を決め、main の先頭だけ通す）→ `verify`（main の履歴・CI 成功）→ `build`（`GOOS=linux GOARCH=amd64`）→ `release`（`gh release create --target` でタグとリリースを同時に作り、Releases に載せる）。`release` だけが `contents: write`。`concurrency: release`（P-20・P-48〜P-53。環境構築 CI/CD） |

## 改訂履歴

[コンポーネント設計 改訂履歴](history.md)（行数の上限のため別ファイル）。
