# ER / データモデル：profiles.toml

[ER / データモデル](er.md) の続き。§6 profiles.toml を定める。

改訂履歴は [ER / データモデル（本書）](er.md#改訂履歴) にまとめてある。

## 6. profiles.toml

```mermaid
erDiagram
    PROFILES_FILE ||--|| COMMON : "common"
    PROFILES_FILE ||--o{ PROFILE : "profile.<name>"
    COMMON ||--o{ RULE : "rules"
    PROFILE ||--o{ RULE : "rules"

    PROFILE {
        string name PK "sweep | fix | investigate | merge | pr-batch | merge-sweep | pr-flow | pr-flow-merge（追加可）"
        bool inherit_common "既定 true。false なら共通の条件を付けない"
        array omit_common "共通の条件のうち、この profile では付けない行（文面が完全一致するもの）"
        array rules "共通の条件に足す条件（inherit_common = false ならこれだけ）"
    }
    RULE {
        string text "1 行。{report_path} が使える"
    }
```

初期値（正本 `internal/config/profiles.default.toml` と同じ。共通の条件の 8〜14 番目は Issue #208 の決まり、最後の 2 つは Issue #180 の状態行とジョブの条件）：

```toml
[common]
rules = [
  "コミットは必ず `git commit -s` で行う（cherry-pick も `-s`）。マージは `git merge --signoff`。",
  "force push・rebase・amend・squash・reset・`--no-verify` はしない。フックが落ちたら止めて報告する。",
  "リモートブランチは作業用でも消さない（削除はローカルだけ）。",
  "マージ・Issue の close・デプロイはしない。",
  "トークン・パスワードなどの秘密をコード・ログ・PR・Issue に書かない。",
  "オーナーの checkout と `~/dotfiles` には触らず、worktree で作業する。",
  "CI が緑になったら止める。",
  "pkill・killall などパターンでプロセスを止めない。止めるのは自分で起動したものだけで、PID を指定して止める。",
  "push は `git push origin HEAD:refs/heads/<ブランチ>` で行う。",
  "`core.hooksPath` を上書きしない。",
  "CI・ジョブの再実行をしない。落ちたら直すか、止めて報告する。",
  "テストを消す・skip する・期待値を緩めるだけで進めない。",
  "テスト用の HOME やプロセスを立てたら、止める前に `/proc/<pid>/environ` の HOME を確かめ、PID を指定して止める。",
  "調べるための workflow を push しない・動かさない。",
  "最終報告を {report_path} にも書く。先頭に「## 要点」ブロック（最初の項目は状態行で、`- 状態: 完了`・`- 状態: 判断待ち`・`- 状態: 失敗` のどれか 1 つをそのまま書く。続くキーは「やったこと」「結果」「悠太さんに聞きたいこと」「次の一手」。無いときは「なし」）を置き、「結果」には PR・head・CI を書く。マージしたなら、同じ「結果」にマージ SHA と親も書く。",
  "「状態: 完了」と書く前に、自分で始めたバックグラウンドのジョブ・サービスをすべて終わらせる（終わらせられないなら「状態: 判断待ち」にする）。",
]

[profile.sweep]
rules = ["PR は 1 本まで（`--single-pr`）。PR を出して CI が緑になったら止まる。"]

[profile.fix]
rules = ["PR は 1 本まで。バグの再現確認と回帰テストを含める。PR を出して CI が緑になったら止まる。"]

[profile.investigate]
rules = [
  "調査だけを行い、ファイルの変更・コミット・push・PR 作成はしない。",
  "分かったこと・根拠・残りの判断を報告する。",
]

# マージだけを頼む profile（Issue #175・#208）。共通の条件を付け、共通の「マージ・Issue の close・デプロイはしない。」と「CI が緑になったら止める。」だけ omit_common で外す。
# omit_common は共通の条件と文面が完全に一致する行を外す（一致しない行は何もしない。組み込みの文面の一致はテストで固定）。
# 必須ではない: profiles.toml に [profile.merge] が無ければ、この定義を使う。
[profile.merge]
omit_common = ["マージ・Issue の close・デプロイはしない。", "CI が緑になったら止める。"]
rules = [
  "このペインの仕事は、指定された 1 本の PR を `/merge-closeout` で通常マージすること。squash・rebase・fast-forward・`--admin`・`--auto` は使わない。",
  "`pr` と `head`（40 桁の完全 SHA）は必須。短い SHA は受け付けない。",
  "PR の head が指定された SHA と一致しない・競合がある（CLEAN でない）・必須の CI が pass でないときは、マージせず理由を報告して止まる。",
  "`--delete-branch` は付けない。リモートブランチは消さない。",
  "`--close` に無い Issue は close しない。引数が無ければ 1 件も close しない。それ以外を閉じようとしたら、何も続けず止まって報告する。PR 本文の Fixes による自動 close は GitHub の動作なので止めなくてよい。",
  "リリース・タグ・デプロイを手で起こさない。",
  "マージの後は、マージコミットの SHA・親・main の CI の結果・close した Issue を調べて報告する。それを理由に、頼まれていない操作（追加の close・修正・追加の PR など）はしない。",
]

# 複数の PR をまとめてマージする `pr-batch` の profile（Issue #211）。merge と同じ omit_common で、rules は渡された複数の PR 向け。
# 必須ではない: profiles.toml に [profile.pr-batch] が無ければ、この定義を使う。
[profile.pr-batch]
omit_common = ["マージ・Issue の close・デプロイはしない。", "CI が緑になったら止める。"]
rules = [
  "このペインの仕事は、command に並べた複数の PR（`#<pr>…`）を `/pr-batch` で通常マージすること。squash・rebase・fast-forward・`--admin`・`--auto` は使わない。",
  "対象は command に並べた PR だけ。並べていない PR には触らない。",
  "競合がある（CLEAN でない）・必須の CI が pass でない PR は、マージせず理由を報告する。そのあと残りの PR をどう進めるかは `/pr-batch` の手順に従う。",
  "`--delete-branch` は付けない。リモートブランチは消さない。リリース・タグ・デプロイを手で起こさない。",
  "Issue は close しない。PR 本文の Fixes による自動 close は GitHub の動作なので止めなくてよい。",
  "マージの後は、PR ごとにマージコミットの SHA・親・main の CI の結果を調べて報告する。それを理由に、頼まれていない操作（追加の close・修正・追加の PR など）はしない。",
]

# 複数の PR を、まとめのブランチ 1 本に取り込んで統合 PR を 1 本作る `merge-sweep` の profile（Issue #216）。omit_common は付けず、共通の「マージ・Issue の close・デプロイはしない。」「CI が緑になったら止める。」を残す（ベースへのマージは許さない）。
# 必須ではない: profiles.toml に [profile.merge-sweep] が無ければ、この定義を使う。
[profile.merge-sweep]
rules = [
  "このペインの仕事は、command に並べた複数の PR（`#<pr>…`）を `/merge-sweep` で、最新の `origin/<base>` から切ったまとめのブランチ 1 本に取り込み、ベースへの PR（統合 PR）を 1 本だけ作ること。統合 PR を作って CI の全ジョブが終わったら止まる。",
  "統合 PR も元の PR も、ベースへマージしない（`gh pr merge`・`--auto`・`--admin`・ベースへの push をしない）。取り込みはまとめのブランチでの `git merge --signoff --no-ff` だけ。",
  "対象は command に並べた PR だけ。並べていない PR には触らない。",
  "元の PR のブランチには push しない・書き換えない。元の PR へのコメント・レビュー返信・resolve・close はしない。組から外した PR にも何もしない。",
  "Issue は close しない。統合 PR の本文は `Refs #N` で書き、`Fixes`・`Closes` は書かない。",
  "`--delete-branch` は付けない。リモートブランチは消さない。リリース・タグ・デプロイを手で起こさない。",
  "全部の PR が組から外れたときは、PR を作らずに止まって報告する。",
  "CI の全ジョブが終わるまで待ち、落ちたら直して追加コミットで push する（上限は `/merge-sweep` の `--max-fix`。既定 3。超えたら `状態: 判断待ち` で止まる）。テストを消す・skip する・無効化する・期待値を消すことで通さない。",
  "最終報告に、取り込んだ元の PR の番号（マージ後に閉じる候補。close はこのペインではしない）・外した PR と理由・確かめていないところを並べる。",
]
```

組み込みの初期値の正本は `internal/config/profiles.default.toml` の 1 つだけ（`[profile.merge]`・`[profile.pr-batch]`・`[profile.merge-sweep]`・`[profile.pr-flow]`・`[profile.pr-flow-merge]` もここ。コード側に文面を重複して持たない）。

| 検証 | 内容 |
|------|------|
| 必須 | `common` と、`sweep`・`fix`・`investigate` の 3 プロファイルが存在する（追加は可）。`merge`・`pr-batch`・`merge-sweep`・`pr-flow`・`pr-flow-merge` は必須にしない（Issue #175・#211・#216・#224） |
| `pr-flow`・`pr-flow-merge` | 組み込みで、`profiles.toml` に無ければ初期値を使う（書いてあればそれ。互いに効かない）。`pr-flow` は共通の条件を 1 行も外さず、マージを許さない。`pr-flow-merge` は共通の「マージ・Issue の close・デプロイはしない。」だけ `omit_common` で外し、通常マージ（`gh pr merge --merge`）だけを許す。`dispatch_task` が `skill=pr-flow` で `comment` の 1 行目が旗だけでできていて `--merge` があるときだけ `pr-flow-merge` を選ぶ（`send_text` の `profile` には指定できない）（Issue #224） |
| `merge`・`pr-batch`・`merge-sweep` | `profiles.toml` に `[profile.merge]`（`[profile.pr-batch]`・`[profile.merge-sweep]`）が無ければ、組み込みの `merge`（`pr-batch`・`merge-sweep`）（上記の初期値）を使う。書いてあればそれを使う（組み込みで上書きしない。`merge` を書き換えても `pr-batch`・`merge-sweep` には効かない） |
| 規則 | 各 `rules` は空でない 1 行の文字列（改行不可）。プレースホルダーは `{report_path}` だけ。他の `{...}` は起動時エラー |
| `inherit_common` | 任意の bool（既定 `true`）。`true` を省略した今までの `profiles.toml` はそのまま動く。bool 以外（文字列・数値）・綴り違いなどの未知のキーは起動時エラー。`common` には書けない（未知のキー） |
| `omit_common` | 任意の文字列の配列。共通の条件と文面が完全に一致する行を、その profile では付けない（順は変えない）。一致する行が無ければ何もしない（共通を書き換えた `profiles.toml` でも組み込みの `merge` が起動できる）。各行は `rules` と同じ規則（空でない 1 行）。`inherit_common = false` の profile では意味が無いので起動時エラー。組み込みの `merge` の文面が組み込みの共通と一致することは `profiles_test.go` で固定する（Issue #208） |
| 必須条件 | `inherit_common = false` の profile は、`rules` に次の 2 つの条件が無ければ起動時エラー（警告ではない。FR-DIS-3） |
| 不在 | ファイルが無ければ、上記の初期値を組み込みで使う |

`inherit_common = false` の必須条件の判定基準（固定の部分一致。組み込みの文面と同じ語を使う。`internal/config/profiles.go`）：

| 条件 | 判定（`rules` のうち 1 つの rule が、次の語をすべて含む） |
|------|------------------------------------------------------|
| 秘密を書かない | 「秘密」と「書かない」 |
| 最終報告（`## 要点` ブロックの指定） | `{report_path}`・「## 要点」・要点の 4 つのキー（「やったこと」「結果」「悠太さんに聞きたいこと」「次の一手」）の全部 |

根拠：言い回しの違いを解釈する判定（自然言語の理解）はサーバーに持たせず、組み込み文面の語を固定の基準にして、テストで固定する（`profiles_test.go`）。語は 1 つの rule の中でそろえるので、別々の rule に散らした語の寄せ集めでは通らず、関係の無い rule に偶然現れた語で通ることもない。共通の条件を付ける profile（既定）には適用しないので、通常のカスタム profile は誤検出で壊れない。
