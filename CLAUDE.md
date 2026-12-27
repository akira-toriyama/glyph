# CLAUDE.md — glyph

このファイルに書くのは、これが**無い**とセッションが間違えることだけ。ほかの事実にはすべて置き場所がすでにあり、
このファイルは 2 つ目の写しを持たずに、そこを指す。各節は指示から始まり、その後に、理由と、指示を決めるもとになった
事故が続く。

## 影響の範囲

- `main` への merge を release と見なさない。tag が切られ、**かつ** 6 か所の pin が動くまで、その変更は誰も実行しない。
- fleet に届けるつもりの変更をする前に、手順を
  [`glyph-rollout-runbook.md`](https://github.com/akira-toriyama/.github/blob/main/docs/glyph-rollout-runbook.md)
  で、先にどこまで検証するかを
  [`fleet-change-policy.md`](https://github.com/akira-toriyama/.github/blob/main/docs/fleet-change-policy.md)
  で読む。

理由: fleet のどの repo も、このバイナリを commit-lint の gate と merge preview の判定として動かす。ただし、動くのは
**その repo が pin した tag** の版だけで、6 か所の pin をすべて動かす単一の仕組みは無い。それぞれの pin を何が動かすかは、
runbook に書いてある。major を rollout するセッションが、その major の pin の pull request を、runbook の step 5 の順番で
自分で merge することも、runbook に書いてある。だから誤った答えは、tag が切られるまではこの repo の中だけで誤りで、
切られた後は、pin が戻るまで fleet 全体で誤りになる。

## 事実の置き場所

- 問いはその置き場所に持っていき、記憶からではなく、置き場所を読んで答える:
  - コマンドの表面、flag、glyph がある理由 → **README.md**
  - モデルと、承認済みの決定 → **docs/DESIGN.md**
  - commit をどの gemoji で書くか → `go run ./cmd/glyph emoji`（順序のある辞書。その根拠と、あえて外したコードは
    **DESIGN §2** の「The gemoji dictionary」）
  - task の本文が変わった意味で使うことのある語（*merge point*、*footprint*、*residual* と *stale* の draft の違い）→
    **docs/glossary.md**
  - commit の規約 →
    [`.github/CONTRIBUTING.md`](https://github.com/akira-toriyama/.github/blob/main/CONTRIBUTING.md)
    （正本。この repo の `docs/commit-convention.md` はそこを指すだけなので、規約についての問いに、この repo の中の
    文書で答えない）
  - 文書の規則（1 つの事実に置き場所は 1 つ、翻訳を保存しない）→
    [`doc-consistency-policy.md`](https://github.com/akira-toriyama/.github/blob/main/docs/doc-consistency-policy.md)
- 振る舞いを変える**前に**、DESIGN の関係する節を読む。すぐに思いつく直し方は、たいていそこで検討されて退けられていて、
  退ける決め手になった事故も名指されている。節は DESIGN.md の先頭の Contents から探す。§ の番号は番地であって、
  読む順番ではない。
- `glyph.toml` を文法として扱う。commit の意味は、最初に一致した `[[patterns]]` の項目が言うとおりになる（v3.0.0 から。
  つまり v2 engine の世代で、DESIGN §2 にある。埋め込みの表も `glyph rules` も無い）。pattern を文章に書き写さない。

## exit code は機械向けの API

- 新しい exit code は破壊的変更として扱う。整数は凍結されている。
- **真偽ではなく、正確な code を assert する** — `if glyph …; then` は `3` と `2` を区別できない。
- 文章の写しをこれ以上増やさない。実装は `internal/core/errors.go` の 1 か所だけにある。
  `internal/workflows/exitcodes_test.go` が一致を保つ写しの一覧は、`internal/workflows/doc.go` の header にある。
  `glyph doctor --help` の Exit の段落は doctor だけの部分集合で（その `4` は、実行できなかった検査を表す）、これを
  守る test は無い。code の番号を変えるときは、この段落を手で直す。

理由: `TestOutOfGoConsumersBranchOnTheContractIntegers` が列挙する Go の外の利用者は、どれも正確な値で分岐する。
かつて `lint --stdin=false` が `3` で終了し、commit が 1 つも渡されていないのに、commit が規約に違反したと CI の gate に
伝えたことがある。

## PATH の `glyph` は、自分の作業ツリーではない

- 自分のツリーを動かすには、`sh build.sh`（版を git から刻む）か `go run ./cmd/glyph` を使う。主 checkout でも
  worktree でも、PATH の `glyph` は使わない。
- commit の前に `glyph lint --range origin/main..HEAD` を実行する。CI はこの repo 自身の commit も lint する。

理由: wrapper は、**ハードコードされた** clone（`/Volumes/workspace/github.com/akira-toriyama/glyph`。仕組みは wrapper の
header にある）の `origin/main` を `git archive` して build し、作業ツリーを build することは無い。だから、どの checkout
でも、push していない変更は実行されず、それでも成功と報告される。インストール済みの hook も同じ wrapper を呼び、止めるのは
exit 3 の**ときだけ**で、ほかの失敗は設計としてすべて通す（DESIGN §7、`commit-msg-hook-fires`）。そのため、壊れた手元の
gate が判定に見えることは無い。

## 検証

- 手元での全体の実行には **`sh scripts/check.sh`** を使う。push せずに CI を再現するのはこれだけ（repo の中の何も
  これを呼び出さないので、ここで名指している）。エラーが無いことではなく、最後の行を読む:
  `✓ N/N mirrored gates passed — NOT mirrored: …`（実行されなかった gate があるとこの行が出ない理由は、check.sh の
  header にある）。
  - 足りないツールと govulncheck: 何がそれぞれを用意するかは、check.sh の golangci-lint の拒否の文言と、go-vuln の
    コメントにある。govulncheck は `@latest` で取得するので、実行にはネットワークが要る。
  - 同時に実行するときは、それぞれに自分の `GOLANGCI_LINT_CACHE` だけでなく、自分の `TMPDIR` も要る。golangci-lint の
    実行の lock は `TMPDIR` にあるので、それを共有する 2 つの実行は、片方が `parallel golangci-lint is running` で
    失敗する。
  - 4 つの gate（bite、lint の下限、deadcode、repo-policy）では、呼び出し側が pin している tag の hub を読む（hub をどこで見つけ、
    tag をどう取得するかは、check.sh の `hub_at` のコメントにある）。hub の origin に届かないときは、clone が持つ tag の
    写しで判定し、最後の行がそのことを言う。bite が読むのは **commit 済み**の履歴だけで、commit していない test は
    bite には見えない。
  - 意図して空けてある 3 つの穴（`-count=1`、`taplo`、触れていない mutation の行）を「直さない」。理由は、check.sh の
    `go test` の行と、NOT-mirrored の manifest にある。
- 直しを、もう一度壊して証明するには **`sh scripts/mutations.sh`** を使う。`testdata/mutations/*.patch` はそれぞれ、
  議論して決めた決定を 1 つ壊し、そのとき失敗しなければならない test を ledger が名指す。決定を足すなら、行を足す
  （方法は `testdata/mutations/README.md` にある）。patch が当たらなくなったら、作り直す。行を消すと、決定は
  ただ 1 つの守りを失う。
- **`sh scripts/fleet-preflight.sh <candidate-binary>`** は、push の前ではなく、tag を切る前に実行する（先に
  `sh build.sh`。必要なものは、この script の header と拒否の文言が言う。`check.sh` の gate にしない理由も header に
  ある）。runbook には答えられない問いに答える: glyph を pin している repo のうち、この release で判定が変わるのは
  いくつか。出力は、runbook の step 0 が言うとおりに読む。
  - 繰り返してはならない訂正が 2 つある。lint の差分が比べるのは、exit code ではなく**指摘の集合**（理由は
    fleet-preflight.sh の `probe_lint` のコメントにある）。bump の probe が実行するのは、`--range` ではなく、
    `release.yml` が実際に行う walk である `--since-tag`（2 つの答えが食い違うところは、script の header の `bump` の
    probe の項にある）。
- 実弾は **`glyph-livefire`** で撃つ。この repo の恒久的な実弾用の harness なので（2026-08-27 にユーザーが承認）、
  そこでは本物の pull request、release、force-push した branch を使ってよい。履歴と tag は消さない。`e2e-v2.yml` と
  `livefire.yml` が古い tag を凍結した座標として参照し、rollout の runbook も glyph-livefire を canary として名指している。
- **packages** の実弾は **`glyph-monorepo-livefire`** で撃つ（2026-09-10 に作成。位置づけは glyph-livefire と同じ）。
  この harness の line、各 workflow がすること、凍結した pull request と merge commit は、その README に並んでいる。
  凍結したものは書き換えない。
- **`glyph-usage-example`** と **`glyph-monorepo-usage-example`** では何も撃たない。どちらも glyph の導入の見本で、
  probe の pull request、e2e の実行、使い捨ての release は、読み手が手本にする記録に残ってしまう。
- `glyph-test` と `glyph-monorepo-test` は、`glyph-livefire` と `glyph-monorepo-livefire` の古い名前として読む。
  古い名前で引用された pull request、実行、tag は実弾用の harness のもので、GitHub は古い名前をそれぞれの harness に
  転送する。どちらの古い名前も、repo に付けてはならない。付けるとその repo が名前を引き取り、転送が終わる。
  2026-12-10 から 2026-12-11 まで、見本の repo がこの 2 つの名前を持っていた間、転送はこうして終わっていた（t-ncsv）。
- 変更が `glyph.toml` の schema を狭めるときは、先に両方の harness を直す。凍結した座標は当時の `glyph.toml` を持つので、
  それぞれの harness が凍結した写しを直すまで、その変更は両方の walk の tier を赤くする（glyph-livefire#130、
  glyph-monorepo-livefire#43）。e2e は main から dispatch する。drafts の tier が書き込みをするため。
- DESIGN.md、コード、test、mutation の ledger では、glyph を試すために作った repo を、見本と実弾用の harness のほかは
  引用しない。ほかの repo で取った測定は、日付の付いた事実として書く（`measured 2026-11-04 on a since-deleted harness`）。
  その repo の名前も、pull request、実行、commit の番号も書かない。空の repo が要る検査は使い捨ての repo で実行し、
  それを作った epic が閉じるときに消す。理由: 2026-12-10 に消した 4 つの harness は、この repo の 108 行で名前で引用されて
  いて、その行をすべて書き直すことになった（t-16dz）。

## 生成されたデータと固定されたデータ — 作り直し、手で編集しない

- `glyph.toml` ← `glyph init --gemoji`。`TestGlyphOwnConfigIsTheGemojiPreset` が守る（バイト単位の一致）。編集するのは
  元のほうで、`internal/config/presets/gemoji.toml` か、どの preset も持つコメントアウトされた `[[packages]]` の段落なら
  `internal/config/presets/packages.snippet`。その後、`go run ./cmd/glyph init --gemoji --force` で作り直す。
- `testdata/fuzz` は、作業用の置き場ではなく、回帰の corpus として扱う。そこに**新しい**ファイルがあれば、コードが
  失敗する入力を engine が報告している。欠陥にちなんだ名前に変えて commit する（Go は、対象のディレクトリにある
  ファイルを、名前を問わず再生する）。緑にするために消してはならない。commit 済みの項目は
  `git ls-files '*testdata/fuzz/*'` が一覧にし、普通の `go test` がそれぞれを名前付きの subtest として再生する。新しい
  `Fuzz` の対象を足しても、CI や check.sh の編集は要らない（理由は `scripts/fuzz-smoke.sh` の header にある）。

## `internal/emoji/table.json` は、順序を保って手で編集する

- 新しい種類は、その具体性が決める位置に入れる。順序と、各 field が持つものは、DESIGN §2 の「The gemoji dictionary」に
  ある。`emoji` は `"?"` のままにする。すると `go test ./internal/emoji` が、GitHub がその shortcode に対応させている
  code point を表示する。
- 正解の基準は `internal/emoji/testdata/gemoji.tsv` で、日付の付いた `GET /emojis` の snapshot。手で編集せず、その
  header にあるコマンドで更新する。表を作り直すものは無く、ほかに表を読むものも無い。議論して決めたこと（あえて
  入れていないものと、その理由）は、DESIGN §2 の「The gemoji dictionary」にある。

## diff からは分からない理由で落ちる CI の gate

- **bite** — pull request が足した・変えた test を、その pull request の前のソースに対して実行する。2 つの免除と、
  それぞれが取るべき正確な形は、
  [`docs/go-bite.md`](https://github.com/akira-toriyama/.github/blob/main/docs/go-bite.md) にある。判定は
  「**少なくとも 1 つ**が噛む」なので、聞こえるより弱い。名指した test がすべて失敗することを求める
  `scripts/mutations.sh` よりも弱い。
- **`internal/workflows`** — workflow の YAML そのものを test する。主な guard は `internal/workflows/doc.go` が名指し、
  コメントアウトされた stub の `@vX.Y.Z` placeholder もその 1 つ。残りは失敗のメッセージが名指し、もとになった事故も
  伝える。何かが無いことを assert する guard を足すときは、`TestNaiveGrepSeesNoPinInTheReusables` の
  **positive control** の形を写す。pattern が今も本物の例に一致することを示す canary が正規表現の guard に無いと、
  fleet の不変条件は緑のまま失われる。
- **zizmor** — 第三者の action は完全な SHA で pin する（tag のままでよいものは、`.github/zizmor.yml` の `unpinned-uses`
  の policy が名指す）。新しい `actions/checkout` には、必ず `persist-credentials:` を明示する。

## 自分で編集してはいけないファイル

- ファイルの header に fleet-sync が管理すると書いてあれば、代わりに `akira-toriyama/.github/fleet/` にある正本を
  編集する。手元の写しは、次の sync で上書きされる。正本の一覧は
  [`fleet/README.md`](https://github.com/akira-toriyama/.github/blob/main/fleet/README.md) の Files の一覧で、ここに
  写しは置かない。
- 例外: `.github/dependabot.yml` は写しではなく、**組み立てた**もの。組み立て方と、base だけで上書きすると repo の本物の
  ecosystem が消える理由は、その header にある。だから、glyph のものが hub のものと違うのは正しい。
- caller に、reusable と同じファイル名を付けてはならない。glyph は `lint.yml` / `release.yml` / `pr-verdict.yml` を
  **定義**し、それらを `commit-lint.yml` / `version-preview.yml` として**使う**。この区別を無視して、`pr-verdict.yml` を
  上書きしたことがある。

## 何にも守られていない編集が 1 つある

- `go.mod` / `go.sum` を手で変えたら、push の前に `sh scripts/repin-vendorhash.sh` を実行する（nix が要る）。dependabot
  の gomod の pull request は、hub の fleet-repin が pin し直す。古くなった `vendorHash` を捕まえる CI の job は、ここには
  無い。
