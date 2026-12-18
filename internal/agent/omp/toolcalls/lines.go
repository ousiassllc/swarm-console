// Package toolcalls は omp のセッションの記録（~/.omp/agent/sessions の jsonl）から、ツール呼び出し 1 件ごとの
// 構造化した値（呼び出し・結果・状態・行番号）を新しいほうから読む（Issue #227）。
package toolcalls

import (
	"bytes"
	"io"
)

// chunkSize は後ろ向きに読む 1 回の大きさ。
const chunkSize = 256 << 10

// maxLine はこれより長い 1 行（ツールの結果）は読まずに飛ばす（行番号は数える）。テストだけが替える。
var maxLine = 16 << 20

// readFull は off から len(buf) バイトを読む。読み切れなければ（ファイルが縮んだ）エラー。
func readFull(r io.ReaderAt, buf []byte, off int64) error {
	n, err := r.ReadAt(buf, off)
	if n == len(buf) {
		return nil
	}
	if err == nil || err == io.EOF {
		return io.ErrUnexpectedEOF
	}
	return err
}

// lastNewline は r の先頭 size バイトのうち、最後の改行の位置。無ければ -1。
func lastNewline(r io.ReaderAt, size int64) (int64, error) {
	buf := make([]byte, chunkSize)
	for end := size; end > 0; {
		start := max(end-chunkSize, 0)
		n := int(end - start)
		if err := readFull(r, buf[:n], start); err != nil {
			return -1, err
		}
		if i := bytes.LastIndexByte(buf[:n], '\n'); i >= 0 {
			return start + int64(i), nil
		}
		end = start
	}
	return -1, nil
}

// countNewlines は r の先頭 size バイトの改行の数。
func countNewlines(r io.ReaderAt, size int64) (int, error) {
	buf := make([]byte, chunkSize)
	total := 0
	for off := int64(0); off < size; {
		n := int(min(chunkSize, size-off))
		if err := readFull(r, buf[:n], off); err != nil {
			return 0, err
		}
		total += bytes.Count(buf[:n], []byte{'\n'})
		off += int64(n)
	}
	return total, nil
}

// eachLineReverse は r の先頭 size バイトのうち、改行で終わった完全な行を新しい（後ろの）ほうから fn に渡す。
// no は 1 始まりの行番号、off は行の先頭のバイト位置。data は fn を呼んでいる間だけ有効（保持するなら複製する）。
// maxLine より長い行は fn を呼ばずに飛ばす。fn が false を返したら止める。
func eachLineReverse(r io.ReaderAt, size int64, fn func(no int, off int64, data []byte) bool) error {
	nl, err := lastNewline(r, size)
	if err != nil || nl < 0 {
		return err
	}
	// 最後の改行より前だけが対象（書きかけの最後の行は読まない）。行は改行で区切られ、最後の改行は取り除く。
	end := nl + 1
	total, err := countNewlines(r, end)
	if err != nil {
		return err
	}
	no := total
	pos := nl // 未処理の範囲 [0,pos)。pos は最後の行の終わり（取り除いた改行の位置）
	var carry []byte
	skip := false // 長すぎる行の途中を読み飛ばしている
	buf := make([]byte, chunkSize)
	for {
		n := int(min(int64(chunkSize), pos))
		start := pos - int64(n)
		if err := readFull(r, buf[:n], start); err != nil {
			return err
		}
		data := make([]byte, 0, n+len(carry))
		data = append(append(data, buf[:n]...), carry...)
		for {
			i := bytes.LastIndexByte(data, '\n')
			if i < 0 {
				break
			}
			if skip {
				skip = false
			} else if !fn(no, start+int64(i)+1, data[i+1:]) {
				return nil
			}
			no--
			data = data[:i]
		}
		carry = data
		if len(carry) > maxLine {
			carry, skip = nil, true
		}
		pos = start
		if start == 0 {
			if !skip {
				fn(no, 0, carry)
			}
			return nil
		}
	}
}
