package queue

import "log/slog"

// Event は流れ始め・failed のときに出す通知の中身。queue_id と pane（位置）だけを持つ。
type Event struct {
	QueueID string
	Pane    string // 予約したペインの位置（接頭辞つき）
	Reason  string // failed のときだけ
}

// EventSink は Scheduler が状態を切り替えたときに呼ぶ通知の出口。呼び出しはロックの外で行う。
type EventSink interface {
	Started(Event) // 予約して送り始めた（starting になった）
	Failed(Event)  // failed になった
}

// LogSink は通知をログに出す既定の EventSink。
type LogSink struct{ Logger *slog.Logger }

// Started は queue.started をログに出す。
func (l LogSink) Started(e Event) {
	l.Logger.Info("queue.started", "queue_id", e.QueueID, "pane", e.Pane)
}

// Failed は queue.failed をログに出す。
func (l LogSink) Failed(e Event) {
	l.Logger.Warn("queue.failed", "queue_id", e.QueueID, "pane", e.Pane, "reason", e.Reason)
}
