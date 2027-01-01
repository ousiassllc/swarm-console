# API 仕様：質問カードを読む・答える（ask_card・ask_pick）

[API 仕様](endpoints.md) の続き。§5 ツールのうち、§5.1 見る の `ask_card` と、§5.2 操作する（`/ops` のみ）の `ask_pick` を定める（[ペインを見る・操作する](endpoints-pane.md) から 300 行の上限のため分けた）。節番号は分割前のまま、§5.1・§5.2 として引く。

改訂履歴は [API 仕様（本書）](endpoints.md#改訂履歴) にまとめてある。

## 5. ツール

### 5.1 見る

`session`（任意）の省略の規則・ペインの解決は [API 仕様 §4.1](endpoints.md#41-session-引数と許可セッション) にまとめてある。

#### `ask_card`

| 引数 | 型 | 必須 |
|------|-----|------|
| `pane` | string | 必須 |
| `session` | string | 任意 |

```json
{"asking": true, "question": "(2) の Go での範囲をどうしますか？",
 "options": [{"n": 1, "label": "TS 仕様どおり", "recommended": true}, {"n": 2, "label": "ライブラリ関数として拡張"}],
 "cursor": 1, "allows_custom": true}
```

`question`・`options`・`cursor`・`allows_custom` は、画面に開いているカードのもの。

質問が 2 つ以上のフォーム（omp の `ask` が `fieldset` を複数並べた html）は、全問を `questions` で返し、画面に開いている質問の番号を `current` で返す（Issue #185）。全問は会話の記録（omp はセッションの jsonl の `ask` の呼び出し）から読む。1 問だけのフォーム・普通のカードには `questions`・`current` を付けない（今までの形のまま）。

```json
{"asking": true, "question": "2. 時刻の入れ方",
 "options": [{"n": 1, "label": "同意の時刻を入れる", "recommended": true}, {"n": 2, "label": "入れない"}],
 "cursor": 1, "allows_custom": true,
 "questions": [
   {"n": 1, "question": "1. 入力の検証", "options": [{"n": 1, "label": "必須にする"}, {"n": 2, "label": "任意にする", "recommended": true}], "allows_custom": true},
   {"n": 2, "question": "2. 時刻の入れ方", "options": [{"n": 1, "label": "同意の時刻を入れる", "recommended": true}, {"n": 2, "label": "入れない"}], "allows_custom": true},
   {"n": 3, "question": "3. 対応する範囲", "options": [{"n": 1, "label": "読み取り"}, {"n": 2, "label": "書き込み"}], "multi": true, "allows_custom": true}],
 "current": 2}
```

- `questions[].options` の `recommended` は、html の `checked`（`questions` 形式は `recommended`）の選択肢（omp が最初にカーソルを合わせる位置）。`multi` は複数選択（チェックボックス）の質問だけ `true`。`allows_custom` は「その他」の行があるか。
- `current` は、画面のカードの質問文が `questions` のどれかと一致したときの番号。omp が tern の画面（TSP）を出しているペインは、画面に最初の 1 問しか映らず、いま開いている質問が分からないので、`current` を付けない。
- 上限は質問 20・選択肢 20（質問ごと）・質問文 1000 字・選択肢の文言 300 字（html フォームがスクロールしているときは画面で読み直せないので、質問文 8000 字・文言 4000 字。Issue #257）。切ったら `truncated: true`。

`asking` でなければ `{"asking": false}`。`unknown` のペインは `unsupported_agent`。

#### omp の html フォーム（Issue #242）

omp v19.8 の `ask` の画面（選択肢が `◉`/`○`・`☑`/`☐`、閉じた質問が `✓ 質問`・`○ 質問`、一番下に `Submit`）は、次を足して返す。1 問だけのフォームもこの形になる。ほかの形式の応答は変わらない。

```json
{"asking": true, "question": "main の wtest 3 件",
 "options": [{"n": 1, "label": "(a) この sweep で直す（…おすすめ）", "recommended": true}, {"n": 2, "label": "(c) 止めておく"}],
 "cursor": 1, "allows_custom": true, "selected": [1],
 "questions": [
   {"n": 1, "question": "main の wtest 3 件", "options": [], "allows_custom": true, "answered": true},
   {"n": 2, "question": "#1287 のモーダル", "options": [], "allows_custom": true, "answered": false}],
 "current": 1}
```

- `multi`：開いている質問が複数選択なら `true`（質問が 1 つでも付く）。
- `selected`：開いている質問で、いま `◉`/`☑` が付いている番号。最初から `checked` の選択肢を含む。スクロールしている画面では、映っている分だけ。
- `questions[].answered`：画面に答えが入っているか。最初から `checked` のある質問は、人が何もしなくても `true`。スクロールで見えない質問には付かない。
- `recommended`：html の `checked`（複数選択は最初の 1 つ）か、文言の `(recommended)`・かっこ書きの「おすすめ」「推奨」（`非推奨`・`おすすめしない`・`not recommended` などの否定は除く）。
- 選択肢・質問文は会話の記録から読み、画面の選択肢と突き合わせる。縦に収まらずスクロールしている画面も、記録と突き合わせられれば全部の選択肢を返す。入力欄の下書きでカードの下に注意の行（`Sending your message skips these questions`）が付く画面も読む。
- スクロールしていて、開いている質問の選択肢が画面の外にある（本文だけが映っている・1 つの選択肢がカードより長く終わりだけが映っているなど）ときも、`question`・`options`（全部）・`allows_custom` を会話の記録から返す（Issue #257）。カーソルは、終わりだけが映る長い選択肢なら映っている文で決まり、本文だけの画面では `cursor: 0`。どちらもそのまま `ask_pick` で答えられる。
- 選択肢が同じ質問（はい／いいえ など）が 2 つ以上あるフォームは、選択肢の上に映る質問文（途中からなら、その終わり）、下に映る次の質問の行か `Submit`、上に映る閉じた質問の行で、開いている質問を決める。質問文の全部が画面に入らなくてもよい。
- 複数の質問のフォームで、開いている質問が画面から決まらない（本文だけが映っている、映っている終わりの文で終わる選択肢が 2 つ以上ある、選択肢が同じ質問が 2 つ以上あって上の手がかりでも 1 つに決まらない、記録が読めない、質問文が途中からしか映らず突き合わせられない）ときだけ、`asking: false` にせず `cursor: 0`・`blocked: "offscreen"`・`question: ""`・`options: []` で返し、`current` を付けない（全問は `questions`）。
- `{"asking": false}` になる画面：カーソルが `Submit` の行にある（`ask_pick` は下記のとおり扱える）、開いている欄が文字の入力欄・`select`（`<input type="text">`・`<textarea>`・`<select>`）、`<booldeck>` の画面、Alt+H で畳んだ画面。

### 5.2 操作する（`/ops` のみ）

共通の返り値：`{"ok": bool, "state": "...", ...}`。操作後の状態はスナップショットを取り直した結果。

#### `ask_pick`

| 引数 | 型 | 必須 | 説明 |
|------|-----|------|------|
| `pane` | string | 必須 | |
| `session` | string | 任意 | §4.1 |
| `n` | int | `text`・`answers` がなければ必須 | 選ぶ番号（1 始まり） |
| `text` | string | 任意 | 「その他」に打つ文字。`n` と同時指定は不可（P-10）。8000 字まで、制御文字は §5.2 [`send_text`](endpoints-send.md#send_text) と同じ規則 |
| `answers` | array | 任意 | 質問が複数のフォームに、先頭の質問から順にまとめて答える（Issue #185）。1 つが 1 問の答えで、`{"n": 2}`・`{"ns": [1, 3]}`・`{"text": "…"}` のどれか 1 つ（`text` の規則は上と同じ）。`ns` は複数選択（`multi: true`）の質問に、チェックを付ける番号をまとめて渡す（Issue #235。下記）。`ns` と `text` は一緒に指定でき、チェックした番号と「その他」の文章を 1 問の答えとして渡せる（Issue #237。下記）。`n` は `ns`・`text` と同時指定できず、トップレベルの `n`・`text` とも同時指定は不可。空配列は `invalid_args` |

```json
{"ok": true, "state": "working", "picked": {"n": 1, "label": "TS 仕様どおり"}, "card_closed": true}
```

`answers` で答えたときの応答（質問ごとの結果が `answers` に入る。`question` は質問の番号。「その他」に打ったときは `custom: true` だけで、本文は返さない。`picked` は付かない）:

```json
{"ok": true, "state": "working", "card_closed": true,
 "answers": [{"question": 1, "picked": {"n": 1, "label": "必須にする"}}, {"question": 2, "custom": true}]}
```

複数選択の質問は、`answers` の 1 つに `ns`（1 以上の整数の配列。順序は問わず、重ならない）を入れて、選ぶ番号を複数まとめて渡す。質問が 1 つだけの複数選択カードも `answers: [{"ns": [1, 3]}]` で答える（`n` は 1 つしか選べない）。**ちょうどその番号だけにチェックが付いた状態**で確定する（最初からチェックが付いていて `ns` に無い選択肢は外す）。リクエストの例（1 問目は 1 つだけ選ぶ、2 問目は複数選択で 1 番と 3 番、3 問目は「その他」）:

```json
{"pane": "T2", "answers": [{"n": 2}, {"ns": [1, 3]}, {"text": "自由な答え"}]}
```

`ns` が空・0 以下・重なる・`n` と同時、または複数選択でない質問（`details.reason: not_multi`）は `invalid_args`、範囲外は `option_out_of_range`（`details.question`）で、キーを 1 つも送らずに断る（普通の画面で全問を読めないときは、画面の質問に当たったときに断る）。普通の画面では、選択肢を 1 番から順に見て、チェックの状態が答えと違うものだけカーソルを合わせて Space で付け外しし、最後にチェックが `ns` と同じになったのを画面で確かめてから Enter を送る（付かなければ `cursor_mismatch`、`details.reason: not_checked`。Enter は送らない）。結果は、選んだ選択肢が 1 つなら `picked`、2 つ以上なら `picks`（選択肢の順）:

```json
{"ok": true, "state": "working", "card_closed": true,
 "answers": [{"question": 1, "picked": {"n": 2, "label": "任意にする"}},
             {"question": 2, "picks": [{"n": 1, "label": "読み取り"}, {"n": 3, "label": "管理"}]},
             {"question": 3, "custom": true}]}
```

tern の画面では、最初の位置（`recommended` のある複数選択は断る）から、`ns` を小さい順に番号ごとに Up/Down と Space を送って Enter する。フォームが閉じたあと、記録の答えが `ns` の番号と 1 つも違わない（チェックの数も同じ）ときだけ `ok: true`。

複数選択の質問に、チェックした番号と「その他」の文章を一緒に渡すには、`answers` の 1 つに `ns` と `text` の両方を入れる（Issue #237）。`ns` だけ・`n` だけ・`text` だけの答えは、これまでどおり。`ns` と `text` の両方を入れられるのは、複数選択（`multi: true`）で「その他」のある質問だけ。リクエストの例（質問が 1 つだけの複数選択カードに、1 番と 3 番にチェックを付け、「その他」に文章を入れる）:

```json
{"pane": "T2", "answers": [{"ns": [1, 3], "text": "自由な答え"}]}
```

結果は、その問の `answers` に、チェックした選択肢（1 つなら `picked`、2 つ以上なら `picks`）と `custom: true`（本文は返さない）の両方が入る。

```json
{"ok": true, "state": "working", "card_closed": true,
 "answers": [{"question": 1, "picks": [{"n": 1, "label": "読み取り"}, {"n": 3, "label": "管理"}], "custom": true}]}
```

「その他」のない質問・複数選択でない質問・範囲外の `ns` は、キーを 1 つも送らずに `custom_not_allowed`・`invalid_args`（`details.reason: not_multi`）・`option_out_of_range` で断る。`n` と `text`、`n` と `ns` の組み合わせは `invalid_args`。普通の画面では、`ns` のとおりにチェックが付いたのを画面で確かめたあと、「その他」の行へカーソルを動かして `text` を貼り付け、Enter を送る（カーソルが合わなければ `cursor_mismatch`。Enter は送らない）。tern の画面（TSP）は「その他」への自由入力ができないので、`ns` と `text` を一緒に渡すと、キーを 1 つも送らずに `custom_not_allowed`（`details.reason: native`）で断る。フォームの全問を読めないときは、その手前で `cursor_mismatch`（`details.reason: native_form`）で断る（どちらもキーは送らない）。

`answers` は、答えの数が質問の数（`ask_card` の `questions`）と同じで、各 `n` が選択肢の範囲内、`text` が「その他」のある質問のときだけ受け付ける。合わなければ、キーを 1 つも送らずに `invalid_args`（`details.questions`）・`option_out_of_range`・`custom_not_allowed`（`details.question`）で断る。送り始めたあとは質問ごとに画面を取り直して確かめ、質問が答えようとしている質問と違う（`details.reason: question_mismatch`）・次の質問が開かずに `Submit` の行やフォームの終わりになった（`details.reason: form_ended`）・カーソルが合わない、のどれかなら、そこで Enter を送らずに `cursor_mismatch` で止める（`details.question` は止まった質問の番号。それまでの答えは送ってあるので、残りは `ask_card` で読み直す）。最後の質問のあと `Submit` の行へカーソルが移ったら Enter を 1 回だけ送って確定し、フォームが閉じて作業に戻ったか（`card_closed`）を返す。

キーを送ったあとは、画面にカーソルの移動が映るまで（1 試行あたり最大 1 秒）画面を取り直して確かめる。映る前に次のキーを送らない。カーソルが 3 回の試行で合わなければ（最大 3 秒）`cursor_mismatch`（Enter は送らない）。カードが閉じず `working` にもならなければ `{"ok": false, "state": "asking", "card_closed": false}`。ただし、カーソルが `Submit` の行のまま（`Submit` の Enter が効かない）か、html フォームの同じ質問のまま `accept_timeout` が過ぎたら、`cursor_mismatch`（`details.reason: not_submitted`）にし、下の「途中で断るとき」のとおり戻す（次の質問が開いた正常な `ok: false` と区別する。Issue #257）。
omp v19 の質問フォームは、選択肢を選ぶ Enter のあとカーソルが `Submit` の行に移り、もう 1 回 Enter を送るまで回答が確定しない。`ask_pick` は、カードが閉じるのを待つ間に `Submit` の行へカーソルが移ったのを見たら、Enter をもう 1 回だけ送る（`text` で「その他」を選んだときも同じ）。質問が複数のフォームで、選んだあとに別の質問が開いたときは、待たずに `{"ok": false, "state": "asking", "picked": {…}, "card_closed": false}` を返す。次の質問は `ask_card` で読み直すか、最初から `answers` でまとめて答える。複数選択（チェックボックス）の質問は、`n` 番にカーソルを合わせたあと、`n` 番がまだチェックされていなければ Space でチェックを付け、画面にチェックが映るのを確かめてから Enter を送る（すでにチェックされていれば Space は送らない＝外さない。ほかの選択肢のチェックは触らない）。チェックが映らなければ `cursor_mismatch`（Enter は送らない）。

omp の html フォーム（Issue #242）には、次の規則が加わる。

- 選択肢の Enter で次の質問へ進み、最後の質問のあとは `Submit` の行へ移るので、`ask_pick` が Enter を 1 回足して確定する。最初から答えが入っていて `N of N answered` の画面でも同じ。
- `answers` は、画面の欄の数（`N of M answered` の M）が、記録から読めた質問の数と違うと、何も送らずに（スクロールしている画面では下の `Home` だけを送ることがある）`cursor_mismatch`（`details.reason: unsupported_field`）。文字の入力欄・`select` を含むフォームは答えきれない（`n`・`text` で選択肢の質問に答えることはできるが、入力欄から先は人が操作する）。
- `answers` は、開いている質問を記録の質問と突き合わせられない画面（`disabled` の選択肢がある、質問文も選択肢も同じ質問が複数ある、など。質問文だけが同じで選択肢が違う質問は答えられる）では `cursor_mismatch`（`details.reason: question_mismatch`）。`n`・`text` は画面の番号で答えられる。ただし、スクロールした画面で突き合わせられず、映っている文が「1 つの質問の全文で、ほかの質問の終わりではない」と言えないときは、`ask_card` は `blocked: "offscreen"`、`ask_pick` の `n`・`text` は何も送らずに（`Home` を除く）`cursor_mismatch`（`details.reason: offscreen`）。映っている終わりの文が別の短い質問と同じことがあるため。
- 次のときも、何も送らずに（スクロールしている画面では下の `Home` だけを送ることがある）`cursor_mismatch`。`not_focused`（どの選択肢にもカーソルが無い。Esc で入力欄へ移った）・`custom_filled`（「その他」の行に文字があるのに `text` を渡した。複数選択では、その文章がチェックされていて `text` を渡さないときも）・`clipped`（スクロールしていない画面で、複数選択のチェックが全部は見えない）。
- 複数選択の `n` は `ns: [n]` と同じで、最初から付いているチェックは外して `n` 番だけにする。`text` だけを渡すと、付いているチェックを全部外してから「その他」に入れる。
- `text` の改行は、omp には CR（`\r`）で渡る。

#### 画面に収まらない html フォーム（Issue #246・#257）

omp の質問カードは端末の高さの 70% までで、収まらない分はスクロールする。1 つの選択肢がカードより長いと、その選択肢の終わりだけが映り、`❯` の行は映らない。`ask_pick` は次の順で読み、番号（`n`・`answers`）でも文章（`text`）でも、複数質問・複数選択でも答える。どのキーも、確かめてからでないと答えを変えない。

- 選択肢かカーソルが画面の外にあるときは、最初に `Home` を 1 回送る。omp は Up/Down でないキーでスクロールをカーソルの位置へ戻し、`Home` は選択もカーソルも変えない。
- 終わりだけが映る選択肢は、映っている文で番号を見当づけ、`Enter`・`Space` の前に `PageUp` で `❯` の行まで戻して確かめ、`Home` で表示を戻す。
- スクロールしている複数選択は、全部のチェックが一度には映らないので、「その他」の行と選択肢を 1 つずつカーソルを合わせて読み、違うものだけ `Space` で付け外しする。
- カーソルが `Submit` の行にあるとき（人が動かした、前の回答が途中で止まったなど）は、`Shift+Tab` で質問へ戻ってから答える。1 問のフォームの `n`・`text` と、`answers`（1 問目まで戻る）が対象。質問が複数のフォームの `n`・`text` はどの質問か決まらないので `cursor_mismatch`（`details.reason: at_submit`）で、キーを送らない。

確かめられないときは、`Enter`・`Space` を送らずに断る。

- 戻しても読めないとき・戻す前に返せた選択肢（画面で読めたもの・1 問のフォームの記録のもの）と戻した画面の選択肢が違うとき（本文の `○` などの行を読んでいた、記録と画面が合わない）は `cursor_mismatch`（`details.reason: offscreen`）。
- `n`・`text` で、戻す前の画面から開いている質問が分からなかった（質問が複数のフォームで `question` が空だった）ときは、表示を戻したうえで `cursor_mismatch`（`offscreen`）で断る。`ask_card` を読み直すと開いている質問が分かる。`answers` は 1 問目から画面と記録を確かめるので、そのまま答える。
- カーソルが入力欄にある（Esc で移った・下書きがある）ときは、キーは入力欄に入り表示が戻らない。選択肢が映っていれば `not_focused`、画面の外なら `offscreen` で断る。

- 「その他」に文字が残っていれば、行が画面の外にあっても、そこへ動かしてから確かめて `custom_filled` で断る（貼り付けない）。
- `Submit` の段から戻る `Shift+Tab` は、1 回ごとに質問が変わったのを確かめる。変わらなければ `cursor_mismatch`。

途中で断るときは、この呼び出しで付けた印を戻し、答え始めた質問を開き直す（`Submit` の段に残さない）。戻す前に、開いている質問と今の印を画面で読み、元と違う印だけを `Space` で戻す。キーを送って何か変えたか次へ進めたときだけ、`details` に次を付ける。

- 質問を確定する `Enter` の送信がエラー（`tmux_error`。高負荷の時間切れなど）でも、届いて次へ進んでいることがあるので、印を変えていなくても、開いている質問を画面で読んで戻す。
- ただし、その `Enter` でフォームが閉じうる（1 問のフォーム・`Submit` の行）ときは、遅れて届くと戻すキーがフォームの外へ届くので、キーを送らずに閉じるのを待つ（5 秒まで）。閉じれば `form_closed: true`、閉じなければ `restored: false`（付けた印は `left`）。
- `restored`：全部の印が元どおりで、答え始めた質問が開いているのを画面で確かめたときだけ `true`。
- `left`：印や文章が残った（または、戻ったと確かめられない）質問の番号（`answers` の何問目か。`n`・`text` は 1）。`restored: false` で `left` が無いときは、印は残っていないが、答え始めた質問を開き直せていない（`form_closed` のときを除く）。
- `form_closed: true`：戻す前にフォームが閉じていた（人が取り消したなど）。`restored: false` で、`left` は付かない。何も送らない。

キーで戻せないのは、もともと何も選ばれていなかった（または、選ばれていた番号が画面の外で分からなかった）単一選択、「その他」に入れた文章。前の質問へ移れない・入力欄にフォーカスがある・会話の記録が読めず同じ文の質問が複数あって区別できないときも、そこから先はキーを送らず `left` に入れる。html フォームでない質問カードは前の質問へ戻れないので、戻すキーは送らず、`restored: false` と `left` だけを返す。

残る制限：

- 選択肢が同じ質問が 2 つ以上あり、映っている質問文の終わりも同じで、前後の質問の行も `Submit` も映っていない（または前後の質問も同じ文の）ときは、開いている質問を決められない（上記の `blocked`。`ask_pick` は `offscreen`、質問文の一部だけが読める画面の `answers` は `question_mismatch` で断る）。
- 見出しの下に説明がある質問で、選択肢が記録と突き合わず（`disabled` の選択肢があるなど）、質問の先頭が画面の上端かその外にあるスクロールした画面では、質問文が全部映っていても決まらないものとして断る（`blocked`・`offscreen`）。端末を高くしてスクロールが消えれば番号で答えられる。
- 開いている質問と同じ語で始まる見出しの文字入力欄が前後にあると、スクロールで選択肢の一部が隠れた画面では、その行を別の質問と区別できずに断る（`blocked`・`offscreen`）。端末を高くしてスクロールが消えれば番号で答えられる。
- 終わりの文（映る行）が同じ長い選択肢が 2 つ以上あると、質問が複数のフォームでは `ask_card` が開いている質問を決められないことがある（上記の `blocked`）。
- フォームが閉じた・入力欄へフォーカスが移ったのが、画面を確かめてから `Shift+Tab` が届くまでのわずかな間だと、キーは omp の通常の画面に届く（思考の強さが変わることがある）。
- 記録が読めないペインでは、映っていない選択肢は読めない（`offscreen` で断る）。
- 端末がとても低く、`PageUp` 30 回でも長い選択肢の先頭に届かないときは `offscreen` で断る。

omp が tern の画面（TSP）のペインでは、カーソルが画面に映らないので、カーソルは最初の位置（`recommended`、無ければ 1 番）にあるとして Up/Down の差分・（複数選択なら Space）・Enter を送り、500 ms たっても質問のままなら Submit の Enter を送って、回答が記録されて質問でなくなったら閉じたと見る。**質問が 2 つ以上のフォーム**に `n` だけで答えるのは `cursor_mismatch`（`details.reason: native_form`、`details.questions`）、**`text`（その他への自由入力）**は `custom_not_allowed`（`details.reason: native`）で、キーを送らずに断る（[P-113](../architecture/decisions.md)）。質問が複数のフォームは `answers` でまとめて答える。会話の記録から読んだ全問について、質問ごとに最初の位置（`recommended`、無ければ 1 番）からの Up/Down の差分・（複数選択なら Space）・Enter を送り（質問のあと 500 ms 待つ）、最後に質問のままなら Submit の Enter を 1 回送る。`answers` に `text` を含むとき、`recommended` を持つ複数選択の質問（最初からチェックが付いているか画面から読めない。`details.reason: native_multi_recommended`）、全問を読めないときは、キーを送らずに断る（P-134）。

tern の画面の `answers` は、送る前にフォーカスとカーソルを確かめられない。質問の枠ではなく入力欄にフォーカスがある（人が Esc を押した・`send_escape` の Esc が 1 回だけ効いた）・人がカーソルを動かした、のどれかだと、キーが答えのとおりに効かず、別の答えで確定することがある。そのため、フォームが閉じたら会話の記録（omp の `ask` の結果の `details.answers`）を読んで、送った答えと照らし合わせる。全問が送った番号どおりなら、これまでどおり `ok: true`。1 問でも違う（「その他」になった・チェックが 2 つ以上付いた・答えが無いを含む）か、記録を読めなければ `{"ok": false, "card_closed": true}` で、`answers` には**記録された実際の答え**を返す（送るつもりだった答えではない）。記録の答えが選択肢と結び付かない（答えが無い）質問は `question` だけ、複数選択で 2 つ以上にチェックが付いた質問は `picked` ではなく `picks`（`[{"n": 1, "label": "…"}, …]`）に全部入れる。記録を読めない（取り消された・答えが書かれていない）ときは `answers` を付けない。確定した答えは取り消せないので、違っていたら作業中のエージェントへ正しい答えを `send_text` で伝える。

```json
{"ok": false, "state": "working", "card_closed": true,
 "answers": [{"question": 1, "picked": {"n": 2, "label": "任意にする（おすすめ）"}}, {"question": 2, "picked": {"n": 2, "label": "入れない"}},
             {"question": 3, "picked": {"n": 1, "label": "読み取り"}}, {"question": 4, "picked": {"n": 2, "label": "数値"}}]}
```
