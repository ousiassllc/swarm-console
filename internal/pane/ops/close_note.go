package ops

import "context"

// serverStart はいまのスナップショットの tmux サーバーの起動時刻（取れなければ ""）。
func (o *Operator) serverStart(ctx context.Context) string {
	snap, err := o.reg.Current(ctx)
	if err != nil {
		return ""
	}
	return snap.ServerStart
}
