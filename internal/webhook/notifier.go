package webhook

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/ousiassllc/swarm-console/internal/config"
	"github.com/ousiassllc/swarm-console/internal/destination"
	"github.com/ousiassllc/swarm-console/internal/pane"
	"github.com/ousiassllc/swarm-console/internal/reportsummary"
	"github.com/ousiassllc/swarm-console/internal/webhook/watchledger"
)

// Options は Notifier の依存。Config・ReportDir・StatePath は必須で、残りは空なら既定。
type Options struct {
	Config       config.Webhook       // 送り先は Config.Target(セッション名) で引く（[webhook] とセッションごとの表）
	Destinations destination.Resolver // 通知先のマスター（Issue #195）。ID の送り先は送るたびに引く。nil なら通知先を使わず、Config の送り先が 1 つ以上要る
	ReportDir    string
	StatePath    string // 台帳（回と、送る約束をした項目）の保存先
	Version      string // User-Agent に入れる
	Logger       *slog.Logger
	FS           pane.ReportFS // 最終報告ファイルの様子（Lstat と、件を作るときの要点の読み取り ReadHead だけ使う）。nil なら OSReportFS
	Client       *http.Client  // nil なら送り先の Timeout のクライアント（リダイレクトは追わない）
	// Sleep は再送の間隔の待ち。ctx が終わったらそのエラーで戻る。テストは待たずに間隔を記録する実装に替える。
	Sleep func(ctx context.Context, d time.Duration) error
	// Unaccepted は Registry・Ops と共有する、受理を画面で確かめられなかった指示の記録（Issue #113）。nil なら何もしない。
	// pane.idle_report の件を作ったペインを Retain して、そのあとも作業が続くかをログで見続ける（Issue #115）。
	Unaccepted *pane.Unaccepted
	// Hold は p のペインの pane.idle_report を、ここでは作らずに置いておくか（自動クローズの対象。Issue #180 仕様 4）。
	// true のペインは、回を done にするだけで件を作らない（閉じるかどうかを決めた自動クローズが、閉じた・閉じない・理由を載せて 1 回だけ出す。
	// 決める前に対象から外れたら、r の中身で 1 回だけ出す）。nil なら置いておかない（今までどおり）。
	Hold func(snap *pane.Snapshot, p *pane.PaneState, r HeldRound) bool
}

// HeldRound は Hold に渡す、件にするはずだった回の中身（最終報告のパスと要点・idle を見始めた時刻）。
// 最終報告は次の dispatch で archive/ へ移るので、件にするときと同じ時点で読んだ要点を渡す。
type HeldRound struct {
	ReportPath string
	Summary    reportsummary.Summary
	IdleSince  time.Time
}

// Notifier はスナップショットを見て、ペインが working → idle になり最終報告が書かれた回ごと（pane.idle_report）と、ペインが asking になった回ごと
// （pane.asking）に 1 件の送信（outbox の項目）を作り、送り終える（または諦める）まで届ける。pane.SnapshotObserver として registry に渡し、Start で送信を始める。
//
// 回（ペインごとの entries）と送信（outbox）は独立している。回は「いつ項目を作るか」だけを決め、項目を作ったら回は done になる。
// 項目はペインの状態に左右されず、本文も回数の上限も再起動をまたいで引き継ぐ。
type Notifier struct {
	o Options

	mu          sync.Mutex
	entries     map[string]*entry            // キーは tmux のペイン ID
	asked       map[string]string            // ペイン ID → いまの asking の回の event_id（pane.asking を作った回。asking でなくなったら消す）
	outbox      map[string]*item             // キーは event_id
	serverStart string                       // 台帳に書いた tmux サーバーの起動時刻
	watch       map[string]watchledger.Entry // ペイン ID → 台帳に書いた、受理を確かめられなかった指示の見張り（pane.Unaccepted の写し。Issue #118）
	absent      map[string]int               // ペイン ID → 続けてスナップショットに無かった回数（保存しない）
	ctx         context.Context              // Start が決める。nil の間は送らず、待ちのままにする
	closed      bool                         // wait が呼ばれた。以後は新しく送らない
	wg          sync.WaitGroup
}

var (
	_ pane.SnapshotObserver = (*Notifier)(nil)
	_ slog.LogValuer        = (*Notifier)(nil)
)

// New は台帳を読んで Notifier を作る。台帳が壊れていても、空から始める（警告のログだけ）。
// 呼び出し側は Config.Enabled() か、通知先のマスター（Destinations）があるときだけ作る（送り先が 1 つも無ければ何も作らない）。
func New(o Options) (*Notifier, error) {
	switch {
	case !o.Config.Enabled() && o.Destinations == nil:
		return nil, errors.New("webhook: 送り先の url が設定されていません")
	case o.ReportDir == "" || o.StatePath == "":
		return nil, errors.New("webhook: ReportDir と StatePath が必要です")
	}
	if o.Logger == nil {
		o.Logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	if o.FS == nil {
		o.FS = pane.OSReportFS{}
	}
	if o.Sleep == nil {
		o.Sleep = sleepCtx
	}
	led, err := loadLedger(o.StatePath)
	if err != nil {
		o.Logger.Warn("webhook の台帳を読めませんでした。空から始めます", "path", o.StatePath, "err", err)
	}
	if o.Unaccepted != nil {
		// 台帳の見張りを引き継ぐ。サーバーの再起動のあとも、受理を確かめられなかった指示の作業が終わるのを見逃さない（Issue #118）。
		ws := make(map[string]pane.Watch, len(led.Watch))
		for id, w := range led.Watch {
			ws[id] = w.Watch()
		}
		o.Unaccepted.Restore(ws)
	}
	return &Notifier{o: o, entries: led.Panes, asked: led.Asked, watch: led.Watch, outbox: led.Outbox, serverStart: led.ServerStart, absent: map[string]int{}}, nil
}

// Start は送信を始める。台帳から読んだ項目と、これ以前に作った項目の送信がここから動く。ctx が終わると再送の待ち・通信を中断し、
// 返した関数が進行中の送信の終了を待つ。中断した項目は台帳に残るので、再起動後に同じ本文で続きから送る。
func (n *Notifier) Start(ctx context.Context) (wait func()) {
	n.mu.Lock()
	n.ctx = ctx
	for _, it := range n.outbox {
		n.startItemLocked(it)
	}
	n.mu.Unlock()
	return func() {
		n.mu.Lock()
		n.closed = true
		n.mu.Unlock()
		n.wg.Wait()
	}
}

// String・GoString・LogValue は、設定（URL・鍵・トークン）を持つ Notifier を fmt・slog に渡しても何も出さないための固定の文。
// Options は unexported のフィールドに入っているので、fmt は Secret の String を呼ばず、値をそのまま出してしまう。
func (*Notifier) String() string { return "webhook.Notifier" }

// GoString は fmt の %#v に使われる。
func (*Notifier) GoString() string { return "webhook.Notifier" }

// LogValue は slog の属性に使われる。
func (*Notifier) LogValue() slog.Value { return slog.StringValue("webhook.Notifier") }

func (n *Notifier) saveLocked() {
	f := ledgerFile{ServerStart: n.serverStart, Panes: n.entries, Asked: n.asked, Watch: n.watch, Outbox: n.outbox}
	if err := saveLedger(n.o.StatePath, f); err != nil {
		n.o.Logger.Warn("webhook の台帳を書けませんでした", "path", n.o.StatePath, "err", err)
	}
}
