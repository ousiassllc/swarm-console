package ops

// ツールの説明。日本語の固定文で、クライアントによらず同じ（API 仕様 §1.1・§5）。
const (
	descAskPick = "質問中のペインのカードに答える。n で選択肢の番号を選ぶか、text で「その他」に文字を入れる（トップレベルの n・text はどちらか一方。answers の中は下記）。" +
		"質問が複数のフォームは、answers（[{n:1},{n:2},{text:\"…\"}]。先頭の質問から順に、質問の数だけ）でまとめて答えて Submit まで進める。" +
		"複数選択（multi: true）の質問は、answers の 1 つを {ns:[1,3]} にすると、選ぶ番号をまとめて渡せる（ちょうどその番号だけにチェックが付く。質問が 1 つの複数選択カードも answers: [{ns:[1,3]}] で答える）。" +
		"チェックと「その他」の文章を一緒に渡すときは {ns:[1,3],text:\"…\"}（ns と text だけ同時に指定できる。n は ns・text と同時に指定しない）。" +
		"質問の数・選択肢は ask_card の questions で読む。カーソルが合わなければ Enter を送らずに中止する。" +
		"カードがスクロールして選択肢やカーソルが画面の外にあっても、表示とカーソルを動かして n・text・answers のとおりに答える（1 つの選択肢がカードより長くてもよい）。確かめられなければ Enter・Space を送らずに cursor_mismatch。ask_card が blocked: \"offscreen\" で question を返さなかったフォームに n・text で答えると、表示を戻したうえで offscreen で断るので、ask_card を読み直す。" +
		"html フォームの途中で断ったときは付けた印を戻して最初の質問を開き直す。details.restored が false なら、details.left の質問（answers の何問目か）に印が残っているか、戻ったと確かめられない（html フォームでないカードは戻せないので、常に false）。details.form_closed は、戻す前にフォームが閉じていたこと。" +
		"reason が not_submitted なら、Submit の Enter が効かず確定していない。"
	descSendText = "ペインのエージェントへ text（またはサーバー上の file）を貼り付けて Enter を送る。許可する制御文字は改行とタブだけ。8000 字まで。Ctrl-C などの特別なキーは送れない。" +
		"作業中（working・stalled）のペインに足す指示は、task・profile（・extra_rules）で渡すと dispatch と同じ形（追加の指示の見出し＋条件）に組み立てて送り、全文を sent に返す。" +
		"作業中のペインへ送ったときは、エージェントの会話の記録から、指示が実行された（reaction: acted）・無視された（ignored）・確かめられなかった（unverified）かを reaction と reaction_basis に返す。ok・accepted は受理だけを指し、ignored でも ok: true になりうるので、ok だけで成功と判断せず reaction を見る。" +
		"accepted が null は、Enter は送ったが受理を確かめきれなかったこと（失敗ではない。実際は作業中のことがあるので、送り直さず pane_tail で確かめる）。false は Enter を送らなかったこと。"
	descSendEscape = "作業中・質問中のエージェントへ Esc を送って中断する（質問は取り消しになる）。オーナーの OK があるときだけ使う。" +
		"質問中は、質問にフォーカスがある限り 1 回目の Esc は入力欄へフォーカスを移すだけなので、質問が残っていればもう 1 回送る。" +
		"confirm: true が必須。実行したことはメモのログに自動で残る。"
	descPaneStart = "shell のペインで cwd へ移動してエージェント（omp・claude・codex）を起動し、タイトルを設定する。" +
		"cwd は許可されたフォルダの下の既存ディレクトリだけ。" +
		"model・thinking を指定すると起動コマンドの末尾に旗を足す（省略すると足さず、エージェントの既定で起動する）。" +
		"指定して起動したときは、応答に model・thinking・start_command（実際に送った 1 行）を返し、メモの model・thinking に書く。"
	descPaneClose = "idle または shell のペインのエージェントを終了し、画面を片づけてタイトルを消す。" +
		"終了コマンドのあとは shell に戻るまで待ってから片づける（上限までに戻らなければ exit_timeout で、cd ~ 以降は送らない）。" +
		"入力欄に残った文字は送らずに捨てる。" +
		"片づけを確かめられたら、メモを履歴へ移し最終報告ファイルをアーカイブする。失敗のエラーには details.note_archived（メモを移したか）が付く。"
	descDispatch = "空きペイン（shell または idle）へ、決まった形の指示文（command・やること・条件）を組み立てて送る。" +
		"shell なら先にエージェントを起動する（model・thinking を指定すれば起動コマンドの末尾に旗を足す。省略すると足さない）。note があれば一緒に保存する。送った指示文の全文を sent に返す。" +
		"model・thinking を指定して起動したときは、応答に model・thinking・start_command を返し、メモにも書く。idle のペインに指定すると start_options_not_applicable で、何も送らない。" +
		"人が手で流す作業用で、受理したペインは自動で閉じない（メモの accepted_via は manual）。呼べるのは config の [ops] manual_dispatch_clients にあるクライアントだけ（ないと manual_dispatch_forbidden）。ボットの作業は dispatch_task で流す。" +
		"accepted が null は、Enter は送ったが受理を確かめきれなかったこと（失敗ではない。送り直さず pane_tail で確かめる）。"
	descDispatchTask = "リポジトリ・スキル・Issue 番号（merge-closeout は PR と head の 40 桁 SHA。bug-fix-wt は comment に直す内容を書けば Issue 番号を省略できる。impl は comment の実装内容だけ、resolve-conflicts は PR 番号）・コメントから、profile・command・やること・メモを組み立てて空きペインへ流す（dispatch と同じ送信。git・worktree はサーバーでは扱わない）。" +
		"空きは shell と idle を区別せず、T1→T2→T3→T4→B1→B2→B3→B4 の順でいちばん若いものを選ぶ。空きが無ければ順番待ち（wait 既定 true。件数・期限の上限なし。ディスクに保存）に入れ、wait: false ならすぐ no_free_pane。" +
		"応答はすぐ queue_id を返し、流れたときは pane と sent の全文も返す。同じ repo＋skill＋（merge-closeout・pr-flow・resolve-conflicts は pr、pr-batch・merge-sweep は prs（順序なし）、issues の無い bug-fix-wt と impl は comment（各行の前後の空白と空行を除いて比べる）、ほかは issues）が待ち中・starting・作業中・failed（7 日以内）にあれば duplicate_request で、既存の queue_id（作業中は pane も）を返す。" +
		"skill は issue-sweep・refine-sweep→sweep、bug-fix-wt・impl・resolve-conflicts→fix（impl は comment に実装内容の文が必須で、issues・pr・prs・head・close・yes・base は invalid_args。resolve-conflicts は pr が必須で、issues・prs・head・close・yes・base は invalid_args）、調査系 16 個→investigate、merge-closeout→merge、pr-batch→pr-batch（複数の PR 向けの条件）、merge-sweep→merge-sweep（複数の PR を 1 本の統合 PR にまとめる。ベースへのマージは許さない）、pr-flow→pr-flow（PR 1 本のレビュー・修正・コメント。pr が必須で、issues・prs・close・yes・base は invalid_args。comment の 1 行目が旗 --fix・--post-comments・--merge（--head <sha> も可）だけでできているときだけ、その旗が command に付き（旗のあとに文が続く 1 行目は旗として読まず、--merge も効かない）、--merge のときは head（40 桁の小文字 hex）が必須（無い・形違いは invalid_args で、送らない。--merge が無くても head があれば形を確かめて --head <sha> を付ける）。--merge があるときだけ profile が pr-flow-merge になって通常マージを許す。ないときはマージしない）。受け付ける skill の名前の全部は、inputSchema の skill の enum に並ぶ。cwd は必須で、許可されたフォルダの下の既存ディレクトリ（idle のペインは、いまの作業フォルダが cwd と同じときだけ空きとして使う）。" +
		"accepted が null は受理を確かめきれなかったこと（失敗ではない。作業中なら受理として扱う。画面が読めなければ starting のまま持ち、読めたら確かめ直す。pane_tail で確かめる）。" +
		"待ちの終わりに idle で会話の記録にも無ければ受理されなかったものとして、ペインを閉じて 1 回だけ再送し、駄目なら failed（not_accepted。指示は入力欄から捨てる）。" +
		"受理したペインのメモの accepted_via は task。note を渡すと受理したペインのメモに載り、queue_get・queue_list にも出る。" +
		"issue-sweep・refine-sweep（スイープ系）は、同じ repo のスイープ系が starting・作業中のあいだ流さず順番待ちに残し（queue_list・queue_get の held_by に前の queue_id）、後ろのほかの依頼（スイープ系でない・別の repo）は先に流す。" +
		"front: true で順番待ちの先頭（waiting の先頭。先頭へ入れた順）に入れる（走っている依頼・starting は追い越さない）。pr-batch・merge-sweep は prs で PR を渡し（profile は pr-batch・merge-sweep）、plugin_dir で Claude Code の plugin（claude のとき）を渡して起動できる。"
	descNotifyAdd      = "完了通知（webhook）の送り先を、SQLite のマスターに登録する（id・name・origin を返す。URL は返さない）。dispatch_task の notify_id にこの id を渡すと、その依頼の通知はこの送り先だけに届く。url は https（http はループバックと localhost だけ）。secret（任意）を渡すと、この送り先への通知に [webhook] の secret と同じ形の署名（X-Swarm-Console-Signature: sha256=<本文の HMAC-SHA256>）が付く。secret は書き込み専用で応答に出ない（has_secret の真偽だけ返す）。省略すると署名は付かない。トークンは付かない。"
	descNotifyList     = "登録した完了通知の送り先を、登録順に返す（id・name・origin・has_secret・created_at。URL・secret の値は返さない）。"
	descNotifySetKey   = "完了通知の送り先の署名の鍵（secret）を id で登録・更新する。空文字で消す（署名を付けない送り先に戻る）。secret は書き込み専用で、どの応答・ログにも値は出ない（応答は ok・id・has_secret だけ）。サーバーを止めずに次の送信から効く。無い id は not_found。"
	descNotifyRemove   = "完了通知の送り先を id で消す。消した送り先を指す、まだ送っていない通知は、デフォルトの送り先へは回さず送らずに諦める（ログに残る）。無い id は not_found。"
	descQueueCancel    = "dispatch_task の順番待ち（waiting）と failed を取り消す（ok: true・canceled: true。failed は消すとすぐ重複判定から外れる）。starting と、ペインが作業中（working・asking・stalled）の依頼は消さず ok: false と state（あれば pane）を返し、動いている omp には何も送らない（Esc も送らない）。"
	descQueueMoveFront = "順番待ちの waiting の依頼を、waiting の先頭（dispatch_task の front: true で入れた依頼よりも前）へ移す（応答は ok: true・queue_id・position）。" +
		"走っている依頼・starting は追い越さない（position は starting のあと）。同じ repo のスイープに止められている依頼（held_by）は、先頭へ移しても前のスイープが終わるまで流れない。" +
		"starting・failed・受理済み（作業中）は invalid_state（state と、あれば pane）。無い queue_id は not_found。"
	frontPropDesc = "true なら、このセッションの順番待ちの先頭（waiting の中でいちばん前。先頭へ入れた依頼があればその後ろ）に入れる。既定 false（作った順）。" +
		"走っている依頼・starting は追い越さない。同じ repo のスイープに止められている依頼は、先頭でも前のスイープが終わるまで流れない"
	pluginDirPropDesc = "Claude Code の plugin のフォルダの絶対パス（.claude-plugin/plugin.json があること。agent が claude のときだけ。ほかは invalid_args）。" +
		"config の plugin_dir_roots（既定 ~/.nefos-base/skills/）の下だけ。shell のペインから起動するとき claude に --plugin-dir を付け、command の 1 行目は /<plugin.json の name>:<skill> になる。" +
		"idle のペインは、同じ plugin_dir で起動したものだけ空きとして使う（plugin_dir の無い依頼は plugin_dir で起動したペインを使わない）。重複判定には使わない"
	notePropDesc = "受理したペインのメモに載せる項目（任意。note_set の set と同じキー・型・上限・秘密検査。例 from・started_by・items・next）。updated_at・log・accepted_via・notify_to・未知のキーは invalid_args。" +
		"repo は常にこの依頼の repo、items は渡せばサーバーが issues・pr・prs から作る値より優先し（null・[] は消す）、model・thinking は shell のペインを起動するときに指定した引数が優先する。渡さない項目はペインのメモの値を残す。" +
		"from は「誰が頼んだか」をメモに残すもので、サーバーはそこへ通知を届けない（通知の送り先は notify_id）。null・{} は渡していない扱い"
	modelPropDesc    = "起動時のモデル。英数字と . _ : / @ - だけ・100 字まで（例 anthropic/claude-opus-5-5）。照合・実在確認はしない。省略すると旗を付けない"
	thinkingPropDesc = "起動時の思考の強さ。off・minimal・low・medium・high・xhigh・max・auto のどれか（小文字）。" +
		"omp は --thinking。claude は --effort で、low・medium・high・xhigh・max だけ（off・minimal・auto は invalid_thinking）。codex は指定できない（thinking_not_applicable）。省略すると旗を付けない"
	autoclosePropDesc = "受理して作業が終わったペインを自動で閉じるか（既定 true）。閉じるのは、最終報告の「## 要点」の状態行が「状態: 完了」で、入力待ちを 15 秒あけて 2 回見て、画面にバックグラウンドのジョブの行が無いときだけ。" +
		"同じペインで続きを流すときは false（閉じない）。config の [autoclose] で外したセッション・ペインは true でも閉じない。自動で閉じるのは dispatch_task で受理したペインだけ（dispatch のペインは閉じない）"
	descNoteSet = "ペインのメモを、渡した項目だけ書き換える。値が null ならその項目を消す。秘密に見える文字列は拒否する。"
	descNoteLog = "ペインのメモのログに、時刻つきで 1 行（500 字まで）足す。直近 50 行を残す。"
	descFileGet = "サーバー上の画像・動画（png・jpg・jpeg・webp・gif・mp4）を 1 つ、base64 で返す（path・mime・size・sha256・data_base64）。" +
		"取れるのは、いま見えているペインの cwd の下・レポート置き場・設定で足した根の下だけ。" +
		"秘密に見えるファイル・中身が画像／動画でないもの・上限（既定 20 MiB）を超えるものは断る。"
	descDirList = "pane_start の cwd に選べるディレクトリを 1 階層ずつ返す（path・entries（name・path・git）・truncated）。" +
		"path を省略すると許可されたフォルダ（allowed_roots）そのもの。返すのは直下のサブディレクトリだけで、" +
		"ファイル・隠しディレクトリ・denied_paths の配下・許可の外へ出るリンクは載せない。limit は既定 200、1〜500。"
)
