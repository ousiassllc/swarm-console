// Package watchledger は webhook の台帳に持つ、受理を確かめられなかった指示の見張りの写し。
package watchledger

import (
	"time"

	"github.com/ousiassllc/swarm-console/internal/pane"
)

// Entry は、受理を確かめられなかった指示（send_text・dispatch）の見張りの 1 ペイン分（Issue #118。P-108）。
// サーバーの再起動で見張りが消えないよう、台帳に持つ。見張りの中身は pane.Unaccepted が持ち、これはその写し。
type Entry struct {
	Enter    time.Time `json:"enter"`              // 受理を確かめられなかった Enter の時刻
	Retained uint64    `json:"retained,omitempty"` // 0 でなければ、件を送ったあとも見続ける対象で、その印を付けた順
	PID      int       `json:"pid,omitempty"`      // 見張ったエージェントの pid。別のプロセスになっていたら捨てる
}

func of(w pane.Watch) Entry {
	return Entry{Enter: w.Enter, Retained: w.Retained, PID: w.PID}
}

func (e Entry) same(o pane.Watch) bool { return e == of(o) }

// Watch は pane.Unaccepted に引き継ぐ形にする。
func (e Entry) Watch() pane.Watch {
	return pane.Watch{Enter: e.Enter, Retained: e.Retained, PID: e.PID}
}

// DropAll は台帳の見張りをすべて捨てる（tmux サーバーが再起動して、ペイン ID が別のペインを指すようになったとき）。
// un のうち、台帳の記録そのもの（同じ Enter の時刻）だけを消し、再起動のあとに受けた新しい指示の記録は残す。un は nil でもよい。
func DropAll(un *pane.Unaccepted, watch map[string]Entry) {
	if un != nil {
		for id, w := range watch {
			un.Drop(id, w.Enter)
		}
	}
	clear(watch)
}

// Sync は un（操作とスナップショットの組み立てが書く）の見張りの記録を、台帳に書く写し watch へ取り込む。変わっていたら true。
// 受理を確かめられなかった指示の記録がサーバーの再起動で消えないようにするため（Issue #118。P-108）。un が nil なら何もしない。
func Sync(un *pane.Unaccepted, watch map[string]Entry) bool {
	if un == nil {
		return false
	}
	cur := un.Export()
	if len(cur) == len(watch) {
		same := true
		for id, w := range cur {
			if old, ok := watch[id]; !ok || !old.same(w) {
				same = false
				break
			}
		}
		if same {
			return false
		}
	}
	clear(watch)
	for id, w := range cur {
		watch[id] = of(w)
	}
	return true
}
