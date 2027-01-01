package askscrolltest

import "strings"

// questionWidth は質問文の折り返しの幅（閉じた質問の続きの行は 2 字下げ）。
const questionWidth = 73

func wrap(text string, width int) []string {
	var out []string
	line := ""
	for _, w := range strings.Fields(text) {
		if line != "" && len(line)+1+len(w) > width {
			out = append(out, line)
			line = ""
		}
		line = strings.TrimPrefix(line+" "+w, " ")
	}
	return append(out, line)
}

type column struct {
	lines                                      []string
	groupStart, groupEnd, focusStart, focusEnd int
}

func (s *ompForm) column() column {
	var c column
	add := func(l ...string) { c.lines = append(c.lines, l...) }
	for i, q := range s.fields {
		if i > 0 {
			add("")
		}
		if i != s.active {
			mark, opts := "○", make([]string, len(q.Options))
			if len(s.checked[i]) > 0 || s.otherChosen[i] {
				mark = "✓"
			}
			for j, o := range q.Options {
				opts[j] = strings.Fields(o.Label)[0]
			}
			for n, l := range wrap(q.Question, questionWidth) {
				add(map[bool]string{true: mark + " ", false: "  "}[n == 0] + l)
			}
			add("   " + strings.Join(opts, "   "))
			continue
		}
		c.groupStart = len(c.lines)
		add(wrap(q.Question, questionWidth)...)
		for j := range len(q.Options) + 1 {
			box, label := "○", ""
			if q.Multi {
				box = "☐"
			}
			other := j == len(q.Options)
			if other {
				label = "Other: type your own"
				if s.other[i] != "" {
					label = "Other: " + s.other[i]
				}
			} else {
				label = q.Options[j].Label
			}
			if (!other && s.checked[i][j]) || (other && s.otherChosen[i]) {
				box = map[bool]string{false: "◉", true: "☑"}[q.Multi]
			}
			lead := "  "
			if j == s.row && !s.unfocused {
				lead = "❯ "
				c.focusStart = len(c.lines)
			}
			for n, l := range wrap(label, simWidth) {
				if n == 0 {
					add(lead + box + " " + l)
				} else {
					add("    " + l)
				}
			}
			if j == s.row && !s.unfocused {
				c.focusEnd = len(c.lines)
			}
		}
		c.groupEnd = len(c.lines)
	}
	add("")
	if s.active == len(s.fields) {
		c.groupStart, c.focusStart = len(c.lines), len(c.lines)
		c.focusEnd, c.groupEnd = len(c.lines)+1, len(c.lines)+1
		add("❯ Submit")
	} else {
		add("  Submit")
	}
	if s.unfocused {
		c.focusStart, c.focusEnd = c.groupStart, c.groupStart
	}
	return c
}
