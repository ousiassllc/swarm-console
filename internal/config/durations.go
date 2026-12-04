package config

import (
	"fmt"
	"time"
)

// buildDurations は期間のキーを既定値つきで読み、下限・正の値を検査する（ER §5）。
func buildDurations(r *rawConfig, c *Config) error {
	items := []struct {
		key string
		src *string
		dst *time.Duration
		def time.Duration
		min time.Duration
	}{
		{"poll_interval", r.PollInterval, &c.PollInterval, defaultPollInterval, minPollInterval},
		{"snapshot_ttl", r.SnapshotTTL, &c.SnapshotTTL, defaultSnapshotTTL, minSnapshotTTL},
		{"stalled_after", r.StalledAfter, &c.StalledAfter, defaultStalledAfter, time.Nanosecond},
		{"layout_warning_ttl", r.LayoutWarningTTL, &c.LayoutWarningTTL, defaultLayoutWarningTTL, time.Nanosecond},
		{"accept_timeout", r.AcceptTimeout, &c.AcceptTimeout, defaultAcceptTimeout, time.Nanosecond},
		{"start_timeout", r.StartTimeout, &c.StartTimeout, defaultStartTimeout, time.Nanosecond},
		{"lock_timeout", r.LockTimeout, &c.LockTimeout, defaultLockTimeout, time.Nanosecond},
		{"update_check_interval", r.UpdateCheckInterval, &c.UpdateCheckInterval, defaultUpdateCheckInterval, minUpdateCheckInterval},
		{"usage_interval", r.UsageInterval, &c.UsageInterval, defaultUsageInterval, minUsageInterval},
	}
	for _, it := range items {
		var err error
		if *it.dst, err = parseDuration(it.key, it.src, it.def, it.min, 0); err != nil {
			return err
		}
	}
	return nil
}

// parseDuration は期間のキー（表の中なら ops.autoclose_hold_limit のような完全な key）を読む。書いていなければ def。
// lo 以上 hi 以下（hi が 0 なら上限なし。lo が 1ns なら「0 より大きい」）だけ受け付け、書式の間違い・範囲外はキー名と書かれた値を入れたエラーにする。
func parseDuration(key string, src *string, def, lo, hi time.Duration) (time.Duration, error) {
	if src == nil {
		return def, nil
	}
	d, err := time.ParseDuration(*src)
	if err != nil {
		return 0, fmt.Errorf("%s は 5s・2m のような期間で書いてください（%q）", key, *src)
	}
	if d >= lo && (hi == 0 || d <= hi) {
		return d, nil
	}
	msg := "0 より大きい期間"
	switch {
	case hi > 0:
		msg = fmt.Sprintf("%s 以上 %s 以下", lo, hi)
	case lo != time.Nanosecond:
		msg = fmt.Sprintf("%s 以上", lo)
	}
	return 0, fmt.Errorf("%s は %sにしてください（%q）", key, msg, *src)
}
