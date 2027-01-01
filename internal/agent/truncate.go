package agent

// TruncateRunes は s を limit 文字（rune）までに切る。切ったら truncated=true。
func TruncateRunes(s string, limit int) (out string, truncated bool) {
	if limit < 0 {
		limit = 0
	}
	n := 0
	for i := range s {
		if n == limit {
			return s[:i], true
		}
		n++
	}
	return s, false
}
