package sweeptests_test

import (
	"context"
	"testing"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/apperr"
	"github.com/ousiassllc/swarm-console/internal/queue"
)

const (
	pluginA = "/plugins/a"
	pluginB = "/plugins/b"
)

func withPlugin(e queue.Entry, dir string) queue.Entry {
	e.PluginDir = dir
	return e
}

// pick は e を waiting 付きで受け付けず（wait: false）、流れた先のペイン位置を返す。流れなければ "" 。
// 流れたペインは starting で予約されたままにせず、取り消して戻す（同じ盤面で続けて試せるように）。
func (r *rig) pick(t *testing.T, e queue.Entry) string {
	t.Helper()
	sub, err := r.Submit(context.Background(), e, false)
	if codeOf(err) == apperr.NoFreePane {
		return ""
	}
	if err != nil {
		t.Fatal(err)
	}
	// starting は取り消せないので、失敗にして予約を解く（failed は重複の鍵として残るので、取り消して鍵ごと消す）。
	r.Fail(*sub.Claim, "test")
	if _, err := r.Cancel(context.Background(), sub.Entry.ID, all); err != nil {
		t.Fatal(err)
	}
	return sub.Claim.Ref.Pos
}

// plugin つきの依頼は shell の空きペインへ流れる（起動時に --plugin-dir が付く）。
func TestPluginEntryTakesShellPane(t *testing.T) {
	r := newRig(t, map[string]agent.State{"T1": agent.StateShell})
	if pos := r.pick(t, withPlugin(entry("bug-fix-wt", 1), pluginA)); pos != "T1" {
		t.Errorf("shell のペインへ流れません: %q", pos)
	}
}

// plugin なしで idle のペインは、plugin つきの依頼には選ばれない（plugin は起動してから読ませられない）。shell が後ろにあればそちらへ。
func TestPluginEntrySkipsIdlePaneWithoutPlugin(t *testing.T) {
	r := newRig(t, map[string]agent.State{"T1": agent.StateIdle})
	if pos := r.pick(t, withPlugin(entry("bug-fix-wt", 1), pluginA)); pos != "" {
		t.Errorf("plugin なしの idle ペインへ流れました: %q", pos)
	}
	r.become("T3", agent.StateShell)
	if pos := r.pick(t, withPlugin(entry("bug-fix-wt", 1), pluginA)); pos != "T3" {
		t.Errorf("shell へ流れません: %q", pos)
	}
	// plugin なしの依頼は、plugin なしの idle ペイン（T1）を選ぶ。
	if pos := r.pick(t, entry("bug-fix-wt", 2)); pos != "T1" {
		t.Errorf("plugin なしの依頼: %q", pos)
	}
}

// 受理した plugin つきの依頼のペインが idle に戻ると、同じ plugin_dir の依頼は流れる。plugin_dir の違う依頼・plugin なしの依頼は選ばない。
func TestPluginPaneReusedOnlyBySamePlugin(t *testing.T) {
	r := newRig(t, map[string]agent.State{"T1": agent.StateShell})
	r.serverStart("srv-1")
	sub := r.accept(t, withPlugin(entry("bug-fix-wt", 1), pluginA))
	if sub.Claim.Ref.Pos != "T1" {
		t.Fatalf("pane = %s", sub.Claim.Ref.Pos)
	}
	r.become("T1", agent.StateWorking)
	r.idleAs("T1", 100)
	if pos := r.pick(t, withPlugin(entry("bug-fix-wt", 2), pluginA)); pos != "T1" {
		t.Errorf("同じ plugin_dir で起動した idle へ流れません: %q", pos)
	}
	if pos := r.pick(t, withPlugin(entry("bug-fix-wt", 3), pluginB)); pos != "" {
		t.Errorf("別の plugin_dir のペインへ流れました: %q", pos)
	}
	if pos := r.pick(t, entry("bug-fix-wt", 4)); pos != "" {
		t.Errorf("plugin つきで起動したペインへ plugin なしの依頼が流れました: %q", pos)
	}
	// shell が空いたら、plugin なし・別 plugin はそちらへ。
	r.become("T2", agent.StateShell)
	if pos := r.pick(t, entry("bug-fix-wt", 4)); pos != "T2" {
		t.Errorf("plugin なしの依頼は shell へ: %q", pos)
	}
	if pos := r.pick(t, withPlugin(entry("bug-fix-wt", 3), pluginB)); pos != "T2" {
		t.Errorf("別 plugin の依頼は shell へ: %q", pos)
	}
	// 同じ plugin なら位置順で先の T1。
	if pos := r.pick(t, withPlugin(entry("bug-fix-wt", 2), pluginA)); pos != "T1" {
		t.Errorf("同じ plugin: %q", pos)
	}
}

// plugin の記録はエージェントの pid・tmux サーバーの起動時刻が違えば無効（別のエージェント扱い）。
func TestPluginRecordInvalidWhenAgentOrServerChanges(t *testing.T) {
	changes := map[string]func(r *rig){
		"agent pid":    func(r *rig) { r.idleAs("T1", 200) },
		"server start": func(r *rig) { r.serverStart("srv-2") },
	}
	for name, change := range changes {
		t.Run(name, func(t *testing.T) {
			r := newRig(t, map[string]agent.State{"T1": agent.StateShell})
			r.serverStart("srv-1")
			r.accept(t, withPlugin(entry("bug-fix-wt", 1), pluginA))
			r.become("T1", agent.StateWorking)
			r.idleAs("T1", 100)
			if pos := r.pick(t, withPlugin(entry("bug-fix-wt", 2), pluginA)); pos != "T1" {
				t.Fatalf("前提: 同じ plugin で流れません: %q", pos)
			}
			change(r)
			if pos := r.pick(t, withPlugin(entry("bug-fix-wt", 2), pluginA)); pos != "" {
				t.Errorf("別のエージェントのペインへ plugin つきの依頼が流れました: %q", pos)
			}
			if pos := r.pick(t, entry("bug-fix-wt", 3)); pos != "T1" {
				t.Errorf("別のエージェントは plugin なしとして空きになるはず: %q", pos)
			}
		})
	}
}

// plugin つきのペインが shell に戻ると記録は外れる。同じ pid の idle になっても plugin なしとして扱う。
func TestPluginRecordDroppedWhenPaneReturnsToShell(t *testing.T) {
	r := newRig(t, map[string]agent.State{"T1": agent.StateShell})
	r.serverStart("srv-1")
	r.accept(t, withPlugin(entry("bug-fix-wt", 1), pluginA))
	r.become("T1", agent.StateWorking)
	r.idleAs("T1", 100)
	if pos := r.pick(t, withPlugin(entry("bug-fix-wt", 2), pluginA)); pos != "T1" {
		t.Fatalf("前提: %q", pos)
	}
	r.become("T1", agent.StateShell)
	r.Claimable(r.Reg.get()) // shell に戻ったことを見る（待ちは無いので結果は見ない）
	r.idleAs("T1", 200)      // plugin なしで起動し直した（別のエージェント）
	if pos := r.pick(t, withPlugin(entry("bug-fix-wt", 2), pluginA)); pos != "" {
		t.Errorf("shell に戻ったあとの idle へ plugin つきの依頼が流れました: %q", pos)
	}
	if pos := r.pick(t, entry("bug-fix-wt", 3)); pos != "T1" {
		t.Errorf("plugin なしの依頼は流れるはず: %q", pos)
	}
}

// tmux サーバーの起動時刻を一時的に読めなくても（ServerStart が空）、plugin つきペインの記録は外れない
// （plugin なしの依頼に再利用させない）。読めるようになれば、同じサーバーとして引き続き有効。
func TestPluginRecordSurvivesUnreadableServerStart(t *testing.T) {
	r := newRig(t, map[string]agent.State{"T1": agent.StateShell})
	r.serverStart("srv-1")
	r.accept(t, withPlugin(entry("bug-fix-wt", 1), pluginA))
	r.become("T1", agent.StateWorking)
	r.idleAs("T1", 100)
	if pos := r.pick(t, withPlugin(entry("bug-fix-wt", 2), pluginA)); pos != "T1" { // idle に戻ったことをここで見て、plugin つきのペインとして記録する
		t.Fatalf("前提: 同じ plugin で流れません: %q", pos)
	}
	r.serverStart("")
	r.Claimable(r.Reg.get()) // 起動時刻なしのスナップショットで記録の整理が走る
	r.serverStart("srv-1")
	if pos := r.pick(t, withPlugin(entry("bug-fix-wt", 2), pluginA)); pos != "T1" {
		t.Errorf("一時的に起動時刻を読めなかっただけで記録が消えました: %q", pos)
	}
	if pos := r.pick(t, entry("bug-fix-wt", 3)); pos != "" {
		t.Errorf("plugin つきのペインへ plugin なしの依頼が流れました: %q", pos)
	}
}
