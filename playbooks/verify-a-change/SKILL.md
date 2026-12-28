---
name: verify-a-change
description: hergy のコードやテストを変えて main に入れるまでの検証に使う。作業中、push の前、push のあとに何を実行して何で終わりとするか、テストを置く層、テストを消す・弱めるときの確認、失敗したテストと nightly の扱いを決める。公開、動いているチームへの適用、実物の Rex Server の操作方法は扱わない。 機能追加・仕様変更時の用語、ドメインの帰属、人間向けの入口、台帳の判断は maintain-spec-clarity で扱う。
---

# 変更を検証して main に入れる

機能追加・仕様変更時の用語、ドメインの帰属、人間向けの入口、台帳の判断は[仕様と入口をそろえる手順](../maintain-spec-clarity/SKILL.md)で扱う。

gate の一覧は `go run ./tools/check -h`、`diff` が gate を選ぶ規則は `tools/check/diff.go` の冒頭を読む。

## 進め方

1. **始める前**　作業を引き受けた 1 人（チームでは lead）が `gh run list --branch main --limit 10` を見る。main の CI が失敗していたら先に直す。nightly の失敗は「nightly が失敗したとき」へ進む。
2. **作業中**　変えたパッケージの `go test`、WebUI を変えたら `go run ./tools/check unit`、関係する spec だけを実行する。
3. **push の前**　`go run ./tools/check diff` を実行し、exit 0 にする。失敗したら直して、失敗した gate だけを実行する。
   - PR の前に `go run ./tools/check test coverage` も実行する。race 検査と、他のパッケージの試験から実行した分を含む全体のカバレッジを確かめる。
   - Turn-taking の保存形式を変える PR では、`go run ./tools/check turns-compatibility` も手元で実行する。このコマンドは旧版との等価比較、混在 writer、rollback、切替時の B1 を全 seed で実行する。通常の gate はそれぞれの代表 seed を使い、等価比較は model-throughout、legacy-to-model、model-to-legacy の3通りを毎回通す。全 seed は nightly の定期実行でも確かめる。
   - `diff` は、変えたパッケージに依存するパッケージのテストを実行しない。help、cheat、エラー文のように、ほかのパッケージのテストも読む出力を変えたら、`go test ./...` も実行する。
   - `diff` が spec の実行コマンドを表示したら、そのとおりに実行する。`every spec` と出たら CI に任せる。
   - テストを消した、または弱めたら、「テストを消す・弱めるとき」を済ませる。
4. **push のあと**　PR の `gh pr checks <番号> --watch` が全部 pass になったら merge する。PR の CI は push した時点の main を相手に走る。merge の前に `git fetch origin && git merge-base --is-ancestor origin/main origin/<branch>` を実行し、exit 0 でなければ（CI のあとに main が動いていれば）、いまの main に merge した状態で `go build ./...`、`go vet ./...`、root と変えた package の `go test` を実行してから merge する。別の行を変えた 2 つの PR は Git では衝突しないが、片方が足した検査がもう片方の変更を拒否することがある。同じ package を続けて変えるときは、前の PR が merge されてから次の PR を作る。main の CI も全部成功したら終わり。失敗したら、次の作業の前に直す。

## 識別子を改名するとき

差分をステージしてから、製品の改名前後で JSON・YAML タグの値を照合する。タグ付き行はフィールド名や桁揃えでも変わるため、同じファイルと構造体の対応するタグを比べる。積んだ PR では `origin/main` を PR のベースに置き換える。

```sh
git diff origin/main -- '*.go' ':(exclude,glob)**/*_test.go' | grep -E '^[-+][^-+].*(json|yaml):"'
git grep -nE '(json|yaml)\.(Unmarshal|NewDecoder)|\.Decode\(' -- ':(glob)**/*_test.go'
```
デコーダーが読むテスト構造体で改名するフィールドにタグがなければ、従来のキーをタグに書き、対象テストを実行する。

## テストを置く層

確かめたいことを、確かめられる最も下の層に置く。

1. **単体テスト**（Go の `_test.go`、`internal/web/jstest`）　判定、状態遷移、応答が届く順。時刻、乱数、ポート、環境変数は注入し、sleep で順序を作らない。
2. **e2e**（`e2e/tests`）　ブラウザが無いと確かめられない操作、表示、接続だけ。単体テストで確かめた中身は重ねて測らず、画面につながっていることだけを見る。待ち方と読み方は `e2e/tests/helpers.ts` の関数を使う。
3. **実物の Rex Server**　Rex や AI エージェントの実際の動きに頼ることだけ。`playbooks/verify-on-real-rex/SKILL.md` に従う。そこに無い動きは、確かめる方法を `tools/rexlab` に足すか、確かめていないと PR の説明に書く。

## テストを消す・弱めるとき

弱めるとは、assertion を減らす、期待値を緩める、skip する、しきい値を下げること。仕組みごと消す作業を頼むときは、残る動きのテストを移すことも依頼文に書く。

1. commit してから、消えた名前を出す。ファイルの間で移しただけのテストは出ない。弱めた所は、テストの差分で消えた行を読んで拾う。

   ```sh
   names() { git grep -hoE "^func (Test|Fuzz)[A-Za-z0-9_]+|^\s*(test|it)\([^,]+" "$1" -- '*_test.go' '*.test.js' '*.spec.ts' | sort; }
   comm -23 <(names "$(git merge-base origin/main HEAD)") <(names HEAD)
   ```

2. 1 つずつ、テストが確かめていた動きを読んで分ける。テストが使っていたフェイクやツールが無くなることは、消す理由にならない。
   - **動きも製品から無くなった**　消してよい。
   - **動きは残り、別のテストが確かめている**　そのテストの名前を書いて消す。
   - **動きは残り、ほかに確かめるテストが無い**　先に新しい形へ移す。移せないなら消さず、依頼者に相談する。
3. PR の説明に、消した数と、名前ごとの分類と理由を書く。同じ理由のものはまとめてよい。レビューする人は、1 の出力と突き合わせ、理由の無い名前があれば merge しない。
4. リファクタリングの PR では nightly を実行せず、毎日 03:00 JST の定期実行の結果を見る。失敗したら「nightly が失敗したとき」に従う。それ以外の PR では、対象のパッケージが `tools/check/nightly.yml` にあれば、merge の前に `gh workflow run nightly.yml --ref <branch>` を実行する（GitHub Actions で 30 分ほど）。efficacy がしきい値を下回ったら merge しない。main でもう下回っている対象は、直前の nightly より下がったら merge しない。

## 失敗したテスト

- 原因が分かるまで閉じない。再実行で成功しても、直ったことにしない。再実行は、直したあとの確認に使う。
- 製品の競合状態（race condition）、テストの順序や共有状態、環境の順に疑う。製品の競合状態なら、失敗した順序を固定した単体テストを先に書き、失敗するのを見てから直す。
- timeout を延ばす、リトライを足す、skip する、しきい値を下げることは、修正に数えない。
- main でも同じ失敗が出るか、変更と関係が無いと確かめられたら、この PR では直さない。テスト名、出力、原因の仮説を依頼者に知らせる。

## nightly が失敗したとき

失敗を知らせる仕組みは無い。「始める前」に見た人が、次を最後まで受け持つ。

1. `gh run view <run-id> --log | grep -E 'FAILED|--- FAIL'` で、失敗した対象を見つける。対象のログから数値や seed を読み、前の run と比べる。失敗が続いていても、対象が変わっていれば新しい失敗である。最新の run で成功している対象は追わない。
2. 最新の run で失敗した対象ごとに、最後に成功した run と、最初に失敗した run の `headSha` を `gh run list --workflow nightly.yml --json databaseId,createdAt,headSha` で調べ、`git log --merges <成功した sha>..<失敗した sha>` で原因の候補を出す。候補を見る前に「今回の変更と関係ない」「前からある」と書かない。
3. 依頼者に、ほかの報告と分けて 1 通で知らせる。失敗した対象と数値、始まった run、候補の変更、だれが直すかを書く。
4. 候補の変更を入れたチームが、次の作業の前に直す。承認は要らない。急ぎの作業を先にするなら、理由を知らせて進めてよい。返事は待たない。同じ対象が 3 回続けて失敗したら、ほかの作業を止めて直す。その対象が nightly で成功したら終わり。mutation の対象は、直したあとに `go run ./tools/check mutation <package>` で、その package だけを手元で測れる（launcher で約 20 秒）。nightly の全体を起動し直さない。
