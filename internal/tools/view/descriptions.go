package view

// ツールの説明。日本語の固定文で、クライアントによらず同じ（API 仕様 §1.1・§5）。
const (
	descReport = "全ペインの状況をサーバーが組み立てた報告にして返す。" +
		"markdown（既定）の場合、返った markdown に手を加えずそのまま表示する（要約・言い換え・省略をしない）。" +
		"pane を指定すると 1 ペインの詳しい版。format=json は panes_status と同じ構造に、要対応の一覧と、" +
		"使用状況・メモリ・CPU・スワップ・ディスク・更新確認・ログイン期限を足したもの。"
	descSessionsList = "tmux セッションの一覧を返す。既定は呼び出し元に許可されたセッションだけで、" +
		"セッションごとに layout・ペインの位置・操作できるか（operable）を持つ。all=true なら許可外のセッションも id だけで含める。"
	descPanesStatus = "対象セッションの全ペインを 1 回で返す（位置・ID・エージェント・状態・タイトル・cwd・経過・活動・" +
		"画面変化からの時間・メモ要約）。ホスト負荷・並びの警告・layout も返す。" +
		"plugin_dir つき（dispatch_task の plugin_dir）で起動した claude のペインには、その plugin_dir（検証済みの実パス）が付く。plugin なしで起動した・shell・このサーバーが起動を覚えていないペインには plugin_dir のキーが無い。" +
		"omp がサブエージェントを動かしているペインには、subagents[]（名前・状態・stage・進捗%・経過・ctx・費用・ログ・直近ファイル・親子）が付く。いないペイン・omp 以外のペインには subagents のキーが無い。"
	descPaneTail = "1 ペインの最後の n 行を、枠線・TODO 表示・ステータス行を取り除いた本文だけで返す。" +
		"raw=true なら飾りも残す。unknown のペインは飾りの除去をしない。"
	descAskCard = "ペインの質問カード（質問・選択肢・カーソル・自由入力の可否）を返す。質問中でなければ {\"asking\":false}。" +
		"質問が複数のフォームは、全問（questions: 質問ごとの文・選択肢・おすすめ・複数選択か・自由入力の可否）と、画面に開いている質問の番号（current）も返す。" +
		"omp の html フォーム（◉/○・☑/☐ と Submit）は、開いている質問の multi・selected（いま選ばれている番号）と、questions の answered（回答が入っているか。最初から選ばれている質問も含む）も返す。" +
		"カードが長くスクロールして選択肢が画面の外にあっても、question・options は会話の記録から全部返す（カーソルが画面から分からなければ cursor: 0）。そのまま ask_pick で答えられる。" +
		"複数の質問のフォームで、開いている質問が画面から決まらないときだけ、blocked: \"offscreen\"・question が空・options が空（全問は questions）。"
	descReportRead = "ペインの最終報告ファイル（<位置>.md）を読む。ファイルがなければ {\"exists\":false}。" +
		"あれば、先頭の「## 要点」ブロックを読んだ summary（ok・what_done・result・ask・next・truncated。読めなければ ok: false と error）も返す。"
	descHostStatus = "サーバーの負荷・CPU 数・CPU 使用率・メモリ・スワップ・ディスク（使用率つき）・tmux セッションの有無・" +
		"エージェント種別ごとのペイン数・稼働時間と、使用状況（usage）・omp の新しい版の確認（omp）・" +
		"Nefos Hub の新しい版の確認の結果と自己更新の状況（update）を返す。"
	descAgentAuthStatus = "エージェント（omp・claude・codex）ごとのログイン状態（valid・expired・expiring_soon・unknown）と期限日時を返す。" +
		"鍵・トークンの中身は返さない。"
	descNoteGet     = "1 ペインのメモを全項目返す。メモがなければ note は null。"
	descNoteHistory = "閉じたペインのメモを新しい順に返す。repo・from・origin・started_by・items（指定したものをすべて含む）で絞り込める。"
	descQueueList   = "dispatch_task の順番待ちを、流れる順（starting を先に、そのあとに waiting。waiting は先頭へ入れた依頼が前）に返す（queue_id・position・queued_at・repo・skill・issues または pr と head または prs・title・state・held_by）。" +
		"held_by は、同じ repo のスイープ系（issue-sweep・refine-sweep）の先の依頼が starting・作業中のため止められている waiting の依頼に付く、その先の依頼の queue_id（前のスイープが終わるまで流れない。止められていなければ付かない）。" +
		"state は waiting・starting（予約から受理まで）・failed（7 日残る）だけ。受理されて作業中のものは queue に載せない（ペインの state が working）。comment 全文は載せない（queue_get で見る）。" +
		"dispatch_task に note を渡した依頼は各項目に note が付き、受理されて作業中の間は別の配列 accepted（queue_id・queued_at・repo・skill・issues または pr と head または prs・title・state: working・pane・note。無ければ配列ごと省く）に出る。"
	descQueueGet = "queue_id の依頼を 1 件返す。一覧の項目に、comment 全文と、送る内容（profile・command・task・agent・cwd・model・thinking）、failed の理由を足す。held_by も出る。無ければ not_found。" +
		"dispatch_task に note を渡した依頼は note が付き、受理されて作業中の間も引ける（state: working。queue_id・session・queued_at・repo・skill・issues または pr と head または prs・title・pane・note だけ）。note の無い依頼は、受理されたら not_found。"
	descSweepStatus = "スイープ系（issue-sweep・refine-sweep）の依頼の、作業フォルダのメインのリポジトリ（git rev-parse --git-common-dir の親）の .sweep/ を読んで、進み具合を返す。読むだけで書かない。" +
		"読むのは .sweep/ の state.json・queue.txt・metrics.jsonl だけ（metrics.jsonl は末尾 1,000 行まで）。" +
		"応答は {ok, found, phase, mode, parallel, queue_total, processed_count, queue, done, pr, updated_at}。queue は queue.txt の残り（進める順。1 バッチ 1 要素の Issue 番号の配列）、" +
		"done は metrics.jsonl のうち state.json の started_at 以後の行（issues・status・pr・at）、pr は --single-pr の最後の PR（まだ無ければ null）。" +
		"まだ受理されていない（waiting・starting・failed）依頼・.sweep/ が無い・読めない・形が違う（壊れた JSON を含む）・前のスイープの残り（state.json の started_at が受理の 1 分前より前）のときは {ok: true, found: false}。" +
		"スイープ系でない依頼は invalid_args、無い queue_id は not_found。引けるのは、順番待ち・starting・failed・受理済みで作業中・idle に戻って自動クローズを決める前の依頼まで（ペインを閉じたあとは not_found）。"
)
