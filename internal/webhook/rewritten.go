package webhook

import (
	"time"

	"github.com/ousiassllc/swarm-console/internal/pane"
)

// IdleSettle は、送ったあと idle のまま最終報告が書き直されたとき、新しい件を作る前に idle が続き、最終報告が変わらないのを確かめる間
// （自動クローズの入力待ちの確認 queue.IdleConfirm と同じ 15 秒。Issue #191）。書き込みの途中・作業中の中間の書き込みで送らないため。
const IdleSettle = 15 * time.Second

// stepRewritten は done の回のペインが idle のとき、送ったあとに最終報告が書き直されたかを見る（Issue #191）。台帳が変わったら true。
//
// 画面が working を見せない（描き直しが止まった・ターンの隙間を idle と読んだ）まま作業が続き、最終報告が書き直されても、
// working→idle の遷移が無いと次の回が始まらない。そこで、最終報告が Sent（件を作ったときの様子）から変わったまま、
// IdleSettle の間 idle が続き、その間に最終報告の更新時刻・サイズが変わらなかったときだけ、同じ回で新しい event_id の件を 1 件足す。
// 更新がない・書き込みが続いている・idle でなくなった（asking・unknown をはさんだ）間は作らない。
func (n *Notifier) stepRewritten(snap *pane.Snapshot, p *pane.PaneState, e *entry) bool {
	if e.Sent == nil || e.BasePath != n.reportPath(p) { // 比べる元が無い（#115 より前の台帳）・違うファイル
		return false
	}
	cur := n.stat(p)
	if !cur.Exists || cur == *e.Sent {
		e.quiet = nil
		return false
	}
	if e.quiet == nil || e.quiet.stat != cur {
		e.quiet = &quiet{stat: cur, since: snap.At}
		n.logRound("idle のまま最終報告が書き直されました。書き込みが止まるのを待ちます", p, cur, "settle", IdleSettle.String())
		return false
	}
	if snap.At.Sub(e.quiet.since) < IdleSettle {
		return false
	}
	since := e.quiet.since
	e.quiet = nil
	e.ChangedAt, e.EventID = since, eventID(p.Session, p.ID, since)
	n.completeRoundLocked(snap, p, e, cur, "rewrite")
	return true
}

// logRound は回の遷移を INFO で journal に残す。出すのはペイン・セッションの名前と、最終報告の更新時刻・サイズだけ
// （最終報告・メモの中身、パス、送り先の設定は出さない）。送り先の無いセッションのペインは、何も出さない（FR-STATE-8）。
func (n *Notifier) logRound(msg string, p *pane.PaneState, st reportStat, kv ...any) {
	if _, ok := n.o.Config.Target(p.Session); !ok {
		return
	}
	args := []any{"session", p.Session, "pane", p.LocalPos(), "pane_id", p.ID, "report_exists", st.Exists}
	if st.Exists {
		args = append(args, "report_mtime", time.Unix(0, st.ModNS).UTC().Format(time.RFC3339Nano), "report_size", st.Size)
	}
	n.o.Logger.Info("webhook: "+msg, append(args, kv...)...)
}
