package safety

import (
	"regexp"
	"strings"
)

// tokenPattern は P-14 の秘密文字列のうち、キーの種類ごとの本体。
//
//	GitHub トークン: gh[pousr]_ ＋ 20 字以上、github_pat_ ＋ 英数字
//	OpenAI 系: sk- ＋ 16 字以上　JWT: eyJ ＋ 20 字以上　AWS: AKIA ＋ 16 字
//	自分のトークン: sc_ ＋ 40 字以上の base64url
const tokenPattern = `gh[pousr]_[A-Za-z0-9_]{20,}` +
	`|github_pat_[A-Za-z0-9_]+` +
	`|sk-[A-Za-z0-9_-]{16,}` +
	`|eyJ[A-Za-z0-9_-]{20,}` +
	`|AKIA[0-9A-Z]{16}` +
	`|sc_[A-Za-z0-9_-]{40,}`

// pemHeader は PEM 秘密鍵の見出し。
const pemHeader = `-----BEGIN (?:[A-Z0-9]+ )*PRIVATE KEY-----`

// boundary はキーの種類の先頭の直前。英数字でないときだけ秘密と見る
// （"task-run-integration-tests" の "sk-…" のようなハイフン区切りの語を秘密と誤判定しない）。
const boundary = `[^A-Za-z0-9]`

// secretRe は P-14 の秘密文字列のパターン（キーの種類の先頭は直前が英数字でないときだけ。PEM 秘密鍵は見出し）。
var secretRe = regexp.MustCompile(`(?:^|` + boundary + `)(?:` + tokenPattern + `)|` + pemHeader)

// redactRe は伏せる範囲。1 つ目の括弧が直前の 1 字（残す）、2 つ目がキーの本体。
// PEM 秘密鍵は見出しから終わりの行（無ければ文字列の終わり）までを 1 つの塊として伏せる。
var redactRe = regexp.MustCompile(
	`(^|` + boundary + `)(` + tokenPattern + `)` +
		`|(?s:` + pemHeader + `.*?(?:-----END (?:[A-Z0-9]+ )*PRIVATE KEY-----|$))`)

// Redacted は RedactSecrets が秘密に見える値の代わりに入れる印。
const Redacted = "[redacted]"

// DetectSecret は s に秘密に見える文字列が含まれるか返す。見つけた値は返さない（ログ・応答に出さないため）。
func DetectSecret(s string) bool { return secretRe.MatchString(s) }

// RedactSecrets は s の、DetectSecret が秘密と見る値を Redacted に置き換えた文字列と、置き換えたかを返す。
// 置き換えは切り詰めより前に行うこと（切り口にかかった秘密の断片を残さない）。見つけた値は返さない。
func RedactSecrets(s string) (string, bool) {
	out, changed := s, false
	// 1 回の置き換えで境界の字（PEM の末尾の `-` など）を使い切ると、直後の秘密が残る。置き換えの印 `]` が境界になるので、残らなくなるまで繰り返す。
	for DetectSecret(out) {
		next, ok := redactOnce(out)
		if !ok {
			break
		}
		out, changed = next, true
	}
	return out, changed
}

// redactOnce は s の、redactRe に当たる範囲を Redacted にする。当たらなければ ok=false。
func redactOnce(s string) (string, bool) {
	ms := redactRe.FindAllStringSubmatchIndex(s, -1)
	if len(ms) == 0 {
		return s, false
	}
	var b strings.Builder
	last := 0
	for _, m := range ms {
		from := m[0]
		if m[2] >= 0 { // キーの本体。直前の 1 字（m[2]〜m[3]）は残す
			from = m[3]
		}
		b.WriteString(s[last:from])
		b.WriteString(Redacted)
		last = m[1]
	}
	b.WriteString(s[last:])
	return b.String(), true
}
