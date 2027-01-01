package askscrolltest

import (
	"fmt"
	"strings"
	"testing"

	"github.com/ousiassllc/swarm-console/internal/agent"
	"github.com/ousiassllc/swarm-console/internal/pane/panetest"
)

// ompForm は omp v19.9.1 の html フォームの、キーと画面を再現する擬似端末（Issue #257）。
// 本家の ui/forms/html-form/model.ts（キー）と ui/styles/forms/html-form.ts（枠の高さと表示位置）に合わせ、専用の tmux で取った実画面で確かめた：
//   - 枠より長い中身はスクロールする。開いている質問の先頭が入るなら先頭、入らなければカーソルのある行の下端（1 行なら上端）を枠に合わせる。
//     そのため、枠より長い選択肢は終わりだけが映り、`❯` の行は PageUp で戻すまで見えない。
//   - Up/Down はカーソル、Tab/Shift+Tab は質問（答えは変えない）、PageUp は質問の中の表示、Home は表示だけを戻す。Space は選ぶ、Enter は選んで次へ。
type ompForm struct {
	t           *testing.T
	f           *fixture
	height      int // 枠の中身の行数
	fields      []agent.FormQuestion
	checked     []map[int]bool
	other       []string
	otherChosen []bool
	active, row int // active == len(fields) は Submit の行。row == len(Options) は「その他」
	scroll      int
	unfocused   bool
	submitted   bool
	painted     struct{ rows, above, below int }
}

const simWidth = 69

func newOmpForm(t *testing.T, f *fixture, height int, fields []agent.FormQuestion) *ompForm {
	t.Helper()
	s := &ompForm{t: t, f: f, height: height, fields: fields, other: make([]string, len(fields)), otherChosen: make([]bool, len(fields))}
	for _, q := range fields {
		c := map[int]bool{}
		for i, o := range q.Options {
			if o.Recommended {
				c[i] = true
			}
		}
		s.checked = append(s.checked, c)
	}
	return s
}

// start は画面を出し、キーと貼り付けを受け付ける。
func (s *ompForm) start() {
	s.draw()
	s.f.env.Tmux.OnOp(s.apply)
}

// apply は 1 回の操作を処理する。貼り付けは「その他」の文字の後ろに足される。
func (s *ompForm) apply(o panetest.Op) {
	if o.Kind == "paste" {
		s.other[s.active], s.otherChosen[s.active] = s.other[s.active]+o.Text, true
		if !s.fields[s.active].Multi {
			s.checked[s.active] = map[int]bool{}
		}
	}
	for _, k := range o.Keys {
		s.key(k)
		s.draw()
	}
	s.draw()
}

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
			add(mark+" "+q.Question, "   "+strings.Join(opts, "   "))
			continue
		}
		c.groupStart = len(c.lines)
		add(q.Question)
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

func (s *ompForm) draw() {
	if s.submitted {
		s.f.env.Tmux.SetScreen("%0", screenOf(s.t, "idle-after-ask-v19.txt"))
		return
	}
	c := s.column()
	rows := min(s.height, len(c.lines))
	offset := c.focusEnd - rows
	switch {
	case c.focusEnd-c.groupStart <= rows:
		offset = c.groupStart
	case c.focusEnd-c.focusStart <= 1:
		offset = c.focusStart
	}
	offset = max(0, min(offset, len(c.lines)-rows))
	s.painted.rows = rows
	s.painted.above = max(0, offset-c.groupStart)
	s.painted.below = max(0, min(c.groupEnd, len(c.lines))-(offset+rows))
	offset -= max(-s.painted.below, min(s.scroll, s.painted.above))
	answered := 0
	for i := range s.fields {
		if len(s.checked[i]) > 0 || s.otherChosen[i] {
			answered++
		}
	}
	head := "╭─ Ask "
	if len(s.fields) > 1 {
		head += fmt.Sprintf("· %d of %d answered ", answered, len(s.fields))
	}
	out := []string{head + strings.Repeat("─", 79-len([]rune(head))) + "╮"}
	for i := range rows {
		line := c.lines[offset+i]
		bar := " "
		if len(c.lines) > rows {
			bar = "│"
			if i == 0 {
				bar = "█"
			}
		}
		out = append(out, "│ "+line+strings.Repeat(" ", max(0, 75-len([]rune(line))))+bar+" │")
	}
	out = append(out, "╰"+strings.Repeat("─", 78)+"╯")
	_, footer, _ := strings.Cut(screenOf(s.t, "ask-form-tall.txt"), "╯\n")
	s.f.env.Tmux.SetScreen("%0", strings.Join(out, "\n")+"\n"+footer)
}

func (s *ompForm) enter(i int) {
	s.active, s.row = i, 0
	if i < len(s.fields) {
		for j := range s.fields[i].Options {
			if s.checked[i][j] {
				s.row = j
				break
			}
		}
	}
}

func (s *ompForm) pick() {
	q, i := s.fields[s.active], s.active
	switch {
	case q.Multi && s.checked[i][s.row]:
		delete(s.checked[i], s.row)
	case q.Multi:
		s.checked[i][s.row] = true
	default:
		s.checked[i], s.otherChosen[i] = map[int]bool{s.row: true}, false
	}
}

func (s *ompForm) advance() {
	if len(s.fields) == 1 {
		s.submitted = true
		return
	}
	s.enter(s.active + 1)
}

func (s *ompForm) key(k string) {
	if s.submitted {
		return
	}
	submit := s.active == len(s.fields)
	other := !submit && s.row == len(s.fields[s.active].Options)
	if k == "Escape" {
		s.unfocused = true
		return
	}
	if s.unfocused {
		return
	}
	if s.scroll > 0 && k == "Down" {
		s.scroll--
		return
	}
	if s.scroll < 0 && k == "Up" {
		s.scroll++
		return
	}
	if k == "PageUp" || k == "PageDown" {
		delta := map[string]int{"PageUp": -1, "PageDown": 1}[k]
		shown := max(-s.painted.below, min(s.scroll, s.painted.above))
		next := max(-s.painted.below, min(shown-delta*max(1, s.painted.rows-1), s.painted.above))
		if next != shown {
			s.scroll = next
		} else if to := s.active + delta; to >= 0 && to <= len(s.fields) {
			s.scroll = 0
			s.enter(to)
		}
		return
	}
	s.scroll = 0
	switch {
	case k == "BTab":
		s.enter(max(0, s.active-1))
	case submit && k == "Enter":
		s.submitted = true
	case submit && k == "Up":
		s.enter(s.active - 1)
		s.row = len(s.fields[s.active].Options)
	case submit:
	case k == "Tab":
		s.enter(s.active + 1)
	case k == "Up" && s.row > 0:
		s.row--
	case k == "Up" && s.active > 0:
		s.enter(s.active - 1)
		s.row = len(s.fields[s.active].Options)
	case k == "Down" && !other:
		s.row++
	case k == "Down":
		s.enter(s.active + 1)
		s.row = 0
	case k == "Space" && !other:
		s.pick()
	case k == "Enter" && other:
		s.advance()
	case k == "Enter":
		if !s.fields[s.active].Multi || len(s.checked[s.active]) == 0 {
			s.pick()
		}
		s.advance()
	}
}
