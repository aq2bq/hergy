---
name: refactor-survey
description: >
  Go repository で refactor 候補の read-only 調査を lead から依頼されたときに使う。
  成果は根拠、削減見積り、危険度、機械検査を付けた順位付き報告。
  実装、nightly の実行、未再現不具合の再現調査は扱わない。
---

# Refactor survey

## 範囲と記録

1. source、branch、ledger は read-only にする。書き込みは依頼で許可された報告先だけにする。
2. 調査を始める前に現在の branch と HEAD を記録する。worktree の clean/dirty も記録する。調査中に branch が移ったら記録し、自分では切り替えない。
3. 依頼された ledger entry を読む。未再現と書かれた候補は仮説として扱う。

## 候補の根拠

4. 各候補に次を書く。
   - source の file:line、関係する test 名、分かる場合は commit。
   - 確かめた方法。読んだだけか、実行した command かを分ける。
   - 変更案。
   - 削れる production Go 行と test Go 行の見積り。
   - 壊すおそれと、type・linter・test による機械検査。
5. 確認していない主張は未確認と書く。dead function の個数を LOC と混ぜない。
6. 期待する効果が大きく、変更の危険が小さい候補から並べる。根拠が弱いものや package 境界を変える案は後ろにする。

## 静的確認

7. tools/check/runner.go から固定された tool version を読む。次の read-only command を使う。

~~~sh
./.bin/deadcode -test ./...
./.bin/deadcode -json ./...
./.bin/golangci-lint linters --json
~~~

8. deadcode の JSON から package ごとの未到達関数を数え、削除を提案する前に用途を読む。役割が残る test fixture と互換コードは保持する。
9. golangci-lint の出力で有効な linter と導入可能だが無効な linter を分ける。検査する性質が一致しない linter を代替として扱わない。

## nightly の比較

10. nightly は実行しない。指定された成功 run と失敗 run を `gh run view <run-id>` で読む。
11. head SHA、結論、killed、lived、not-covered、efficacy を比べて差分を書く。repository の efficacy 計算式を読み、not-covered が分母に入るかも書く。
12. run の根拠が無い限り、regression を特定 commit のせいと断定しない。原因は未確認とする。

## Kind と payload の調査

13. test 以外の Go file から Kind/Operation enum、これらを field に持つ struct、Kind/Operation を見る switch を rg で探す。該当 struct と switch を読む。
14. discriminant と variant ごとに意味が異なる payload field が同じ値にある場合を候補として数える。variant switch と wire decode switch は分ける。method に移す場合は package 境界上、その method が責務を持てるかを書く。

## 未再現の不具合

15. 指定 ledger の候補は未再現のまま記録し、再現手順または test 案を書く。再現した事実として報告しない。
16. 必要な再現または source 確認を扱う playbook が無ければ、その確認を始めずに止める。不足と playbook 改善案を報告する。

## 報告

17. 候補を約10件まとめたら途中経過を1回送り、最後に報告先と要点を hergy tell で伝える。
18. 実行しなかった check を明記する。提案した test を実行済みと書かない。
