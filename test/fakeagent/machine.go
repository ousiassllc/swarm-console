package main

import (
	"bytes"
	"strings"
	"unicode/utf8"
)

// mode は擬似エージェントの画面の状態。
type mode int

const (
	modeIdle      mode = iota // 入力待ち
	modeWorking               // 作業中（スピナーのコマが tick ごとに変わる）
	modeAsk                   // 質問カード
	modeCustom                // 「その他」の自由入力中
	modePasteMenu             // omp の貼り付けの確認メニュー（pasteMenuLines 行以上を貼った直後）
)

// pasteMenuLines は omp が貼り付けの確認メニューを開く行数（設定 paste.largeMenuThreshold の既定）。
const pasteMenuLines = 100

var (
	pasteStart = []byte("\x1b[200~")
	pasteEnd   = []byte("\x1b[201~")
)

// machine は画面の状態遷移だけを持つ（入出力は main.go）。キーの列 Feed を受けて状態を変え、
// 記録すべき出来事を record に渡す。
type machine struct {
	agent    string
	scenario string
	rows     rows // 質問カードの行の構成
	mode     mode
	cursor   int    // 質問カードのカーソル（1 始まり）
	typed    []byte // 自由入力中の本文
	line     []byte // 入力待ちで打った文字（/exit・/quit の判定用）
	pasted   bool   // 直近の Enter のあとに貼り付けがあったか
	inPaste  bool
	paste    []byte
	tick     int
	quit     bool
	record   func(event)
}

// rows は質問カードの構成。
type rows struct {
	options   int // 選択肢の数（「その他」を除く）
	customRow int // 「その他」の行（なければ 0）。options+1
	start     int // カーソルの初期位置
}

// event は --log に残す出来事。
type event struct {
	kind string // PASTE・PICK・CUSTOM・SUBMIT・ESCAPE
	n    int    // PICK の番号
	text string // PASTE・CUSTOM の本文
}

func newMachine(agent, scenario string, record func(event)) *machine {
	m := &machine{agent: agent, scenario: scenario, record: record}
	switch scenario {
	case "working":
		m.mode = modeWorking
	case "ask", "ask-custom", "ask-frozen":
		m.rows = askRows(agent, scenario)
		m.mode = modeAsk
		m.cursor = m.rows.start
	}
	return m
}

// askRows は質問カードの行の構成。サンプル画面（testdata/screens）の選択肢に合わせてある。
func askRows(agent, scenario string) rows {
	switch {
	case agent == "omp":
		return rows{options: 3, customRow: 4, start: 2}
	case agent == "claude" && scenario == "ask-custom":
		return rows{options: 3, customRow: 4, start: 2}
	case agent == "claude":
		return rows{options: 4, start: 1} // 許可確認は 4 択（Yes・always allow・switch to auto mode・No）で、自由入力の項はない
	default: // codex の承認カードは 3 択で、自由入力の項がない
		return rows{options: 3, start: 1}
	}
}

// lastRow はカーソルが動ける最後の行。
func (m *machine) lastRow() int {
	if m.rows.customRow > 0 {
		return m.rows.customRow
	}
	return m.rows.options
}

// Tick は一定間隔の時報。画面を描き直す必要があれば true。
func (m *machine) Tick() bool {
	if m.mode != modeWorking {
		return false
	}
	m.tick++
	return true
}

// Feed はキー入力のバイト列を処理する。分割された ESC シーケンス（1 回の read をまたぐもの）は扱わない。
func (m *machine) Feed(data []byte) {
	if m.scenario == "ask-frozen" {
		return // 質問カードを出したまま、どのキーにも反応しない
	}
	for i := 0; i < len(data) && !m.quit; {
		if m.inPaste {
			end := bytes.Index(data[i:], pasteEnd)
			if end < 0 {
				m.paste = append(m.paste, data[i:]...)
				return
			}
			m.paste = append(m.paste, data[i:i+end]...)
			m.finishPaste()
			i += end + len(pasteEnd)
			continue
		}
		i += m.key(data[i:])
	}
}

// key は先頭の 1 キーを処理して、読み進めたバイト数を返す。
func (m *machine) key(b []byte) int {
	switch c := b[0]; {
	case c == 0x1b:
		return m.escape(b)
	case c == 0x03: // Ctrl+C は入力欄を空にする（omp の app.clear）
		m.line, m.pasted = nil, false
	case c == '\r' || c == '\n':
		m.enter()
	case c == 0x7f || c == 0x08:
		m.backspace()
	case c >= 0x20:
		_, size := utf8.DecodeRune(b)
		m.char(b[:size])
		return size
	}
	return 1
}

// escape は ESC で始まる列を処理する。単独の ESC は中断、`ESC [ A/B`（↑/↓）は移動、ほかは読み捨てる。
func (m *machine) escape(b []byte) int {
	switch {
	case bytes.HasPrefix(b, pasteStart):
		m.inPaste, m.paste = true, nil
		return len(pasteStart)
	case len(b) == 1:
		m.interrupt()
		return 1
	case len(b) >= 3 && (b[1] == '[' || b[1] == 'O') && (b[2] == 'A' || b[2] == 'B'):
		m.move(map[byte]int{'A': -1, 'B': 1}[b[2]])
		return 3
	case b[1] == '[':
		n := 2
		for n < len(b) && (b[n] < 0x40 || b[n] > 0x7e) {
			n++
		}
		return min(n+1, len(b))
	}
	return 2
}

func (m *machine) move(delta int) {
	if m.mode != modeAsk {
		return
	}
	before := m.cursor
	m.cursor = min(max(m.cursor+delta, 1), m.lastRow())
	if m.cursor != before {
		m.typed = nil
	}
}

// inlineCustom は、カーソルが「その他」の項にあるとき入力・貼り付けがその行の本文になる画面（Claude Code の
// `Type something.`）か。omp は Enter で別の入力枠（modeCustom）が開くのでこちらではない。
func (m *machine) inlineCustom() bool {
	return m.mode == modeAsk && m.agent == "claude" && m.rows.customRow > 0 && m.cursor == m.rows.customRow
}

func (m *machine) interrupt() {
	switch m.mode {
	case modeWorking, modeAsk, modeCustom:
		m.record(event{kind: "ESCAPE"})
		m.mode, m.typed = modeIdle, nil
	case modePasteMenu: // Esc は「Paste inline」。貼った本文はそのまま入力欄に載る
		m.mode = modeIdle
	}
}

func (m *machine) backspace() {
	switch m.mode {
	case modeIdle:
		m.line = trimLastRune(m.line)
	case modeCustom:
		m.typed = trimLastRune(m.typed)
	case modeAsk:
		if m.inlineCustom() {
			m.typed = trimLastRune(m.typed)
		}
	}
}

func trimLastRune(b []byte) []byte {
	_, size := utf8.DecodeLastRune(b)
	return b[:len(b)-size]
}

// char は印字できる 1 文字（UTF-8 の 1 文字分のバイト列）を処理する。
func (m *machine) char(c []byte) {
	switch m.mode {
	case modeIdle:
		m.line = append(m.line, c...)
	case modeCustom:
		m.typed = append(m.typed, c...)
	case modeAsk:
		if m.inlineCustom() {
			m.typed = append(m.typed, c...)
			return
		}
		// omp は ↑/↓ と Enter だけ。Codex は実画面（codex-cli 0.167.0）で、押した時点で選択が確定した（`3` で「No」が実行された）。
		// Claude Code も実画面（v2.1.332）で、質問カードの数字キー `2` だけで確定した（Enter を待たない）。
		if n := int(c[0] - '0'); len(c) == 1 && n >= 1 && n <= m.lastRow() && m.agent != "omp" {
			m.cursor = n
			m.record(event{kind: "PICK", n: n})
			m.mode = modeWorking
		}
	}
}

func (m *machine) enter() {
	switch m.mode {
	case modeIdle:
		cmd := strings.TrimSpace(string(m.line))
		m.line = nil
		switch {
		case cmd == "/exit" || cmd == "/quit":
			m.quit = true
		case m.pasted:
			m.pasted = false
			m.record(event{kind: "SUBMIT"})
			m.mode = modeWorking
		}
	case modeAsk:
		if m.inlineCustom() {
			if len(m.typed) > 0 { // 本文が空の Enter は何も起きない
				m.record(event{kind: "CUSTOM", text: string(m.typed)})
				m.mode, m.typed = modeWorking, nil
			}
			return
		}
		if m.cursor == m.rows.customRow {
			m.mode, m.typed = modeCustom, nil
			return
		}
		m.record(event{kind: "PICK", n: m.cursor})
		m.mode = modeWorking
	case modePasteMenu:
		// 開いている間の Enter は「Attach as a wrapped block」の選択になり、送信にならない（実機の omp、Issue #99）。
		m.record(event{kind: "PASTE_MENU_ENTER"})
		m.mode = modeIdle
	case modeCustom:
		m.record(event{kind: "CUSTOM", text: string(m.typed)})
		m.mode, m.typed = modeWorking, nil
	}
}

// finishPaste は貼り付けの本文（CR は LF にそろえる）を記録する。画面には反映しない。
// 自由入力中だけは入力欄の本文にも足す。omp が pasteMenuLines 行以上を入力待ちで受けたときは、確認メニューを開く。
func (m *machine) finishPaste() {
	m.inPaste = false
	body := strings.ReplaceAll(strings.ReplaceAll(string(m.paste), "\r\n", "\n"), "\r", "\n")
	m.paste = nil
	m.record(event{kind: "PASTE", text: body})
	m.pasted = true
	if m.mode == modeCustom || m.inlineCustom() {
		m.typed = append(m.typed, body...)
	}
	if m.mode == modeIdle && m.agent == "omp" && strings.Count(body, "\n")+1 >= pasteMenuLines {
		m.mode = modePasteMenu
	}
}
