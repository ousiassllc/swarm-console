package claude

import "github.com/ousiassllc/swarm-console/internal/agent"

var _ agent.SlashTyper = (*adapter)(nil)

// TypesLeadingSlash は true。claude は長い貼り付けを `[Pasted text #N +M lines]` にまとめ、先頭の `/スキル名` をスラッシュコマンドとして展開しない（Issue #213）。
func (a *adapter) TypesLeadingSlash() bool { return true }
