package destination

import (
	"context"
	"errors"

	"github.com/ousiassllc/swarm-console/internal/config"
)

// Resolver は webhook が送るたびに通知先を引く口（Store が満たす）。
type Resolver interface {
	Get(ctx context.Context, id string) (Destination, error)
}

// 送らずに諦めた理由（webhook のログに出す固定の語。URL・ホスト名は含めない）。
const (
	// ReasonNoTarget は、項目のセッションに、今の設定では送り先（[webhook]・セッションの表）が無い。
	ReasonNoTarget = "no_destination"
	// ReasonNotFound は、項目の通知先 ID がマスターに無い（消された）。デフォルトの送り先へは回さない。
	ReasonNotFound = "destination_not_found"
	// ReasonUnreadable は、マスターを読めなかった。
	ReasonUnreadable = "destination_unreadable"
)

// Route は項目の送り先を決める。dest（通知先 ID）が空なら session の送り先（[webhook]・セッションの表）、
// dest があればマスターのその送り先だけ（Issue #195。デフォルトの送り先には回さない）。
// マスターの送り先は URL と、送り先ごとの署名の鍵（secret。Issue #197）・トークン（token。Issue #262）を持つ。
// 鍵が無ければ署名を、トークンが無ければ Authorization を付けない（[webhook] の secret・token の未設定と同じ）。
// [webhook] の鍵・トークンは別の受け手へ渡さない。
// 再送の設定（max_attempts・retry_interval・timeout）は [webhook] のものを使う。決められなければ reason に固定の語を返す。
func Route(ctx context.Context, r Resolver, base config.Webhook, dest, session string) (cfg config.Webhook, reason string) {
	if dest == "" {
		cfg, ok := base.Target(session)
		if !ok {
			return cfg, ReasonNoTarget
		}
		return cfg, ""
	}
	if r == nil {
		return cfg, ReasonNotFound
	}
	d, err := r.Get(ctx, dest)
	switch {
	case errors.Is(err, ErrNotFound), errors.Is(err, ErrInvalidID):
		return cfg, ReasonNotFound
	case err != nil:
		return cfg, ReasonUnreadable
	}
	cfg = base
	cfg.URL, cfg.Secret, cfg.Token, cfg.Sessions = d.URL, d.Secret, d.Token, nil
	return cfg, ""
}
