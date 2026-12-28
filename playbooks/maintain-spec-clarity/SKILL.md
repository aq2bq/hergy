---
name: maintain-spec-clarity
description: >-
  hergy の機能追加や仕様変更で、概念・状態・コマンド・設定を変えるときに使う。
  用語集、4 つの Bounded Context、実装、人間向けの入口、gy 台帳の判断をそろえ、
  正本と生成物を同期した差分を検証へ渡す。
  リファクタリング候補の読み取り調査、CI・単体テスト・e2e の実行、
  リリースと適用、実物 Rex での検証は、各専用の手順で扱う。
---

# 仕様と人間向けの入口をそろえる

## 役割分担

| 確かめること | 任せる検査 |
| --- | --- |
| [生成仕様書](../../docs/specification.md)、[en.json](../../internal/i18n/locales/en.json)、[ja.json](../../internal/i18n/locales/ja.json)、用語生成物と正本の一致 | `go run ./tools/check words` |
| [レイヤー定義](../../internal/archspec/layers.go)に沿ったパッケージの帰属と import 方向 | `go run ./tools/check arch` |
| README の YAML 例、日英の節ごとのコマンド、相対リンク | [readme_test.go](../../readme_test.go) |
| 禁止した言い換え | [glossary_test.go](../../internal/words/glossary_test.go) |
| 仕様書の状態表と Go AST の状態定義の一対一の対応 | [specification_test.go](../../tools/check/specification_test.go) |

この表の確認は検査に任せる。コードの検証から `main` への着地は[変更の検証](../verify-a-change/SKILL.md)、公開と適用は[リリース](../release/SKILL.md)、実物 Rex の確認は[実物 Rex での検証](../verify-on-real-rex/SKILL.md)、読み取り専用のリファクタリング調査は[リファクタリング調査](../refactor-survey/SKILL.md)を使う。

## 手順

1. **用語と概念を決める。** 新しい概念、状態、操作を既存の用語で表せるかを [terms.go](../../internal/words/terms.go) と [catalog.go](../../internal/words/catalog.go) で確かめる。新語が要るなら英語名、日本語名、Meaning を登録し、誤解を招く言い換えがあれば禁止語に加える。表示名を変えても wire 名を維持する（`d-ab45`）。CLI の出力と `hergy serve` API の人向け文言は英語で書き、言語設定の対象はエージェントに渡す文と `hergy new` のひな形に限る（`d-8e53`）。
   失敗例は、`cheat --ai` の説明だけに「常に英語」と書き、通常の `cheat` が多言語に対応しているように見せること。
2. **責務の帰属と投影元を決める。** 新しいパッケージや責務を、ドメインモデルが何を所有するかで Settings、Staffing、Recovery、Turn-taking、または補助レイヤーに割り当てる。判断を [layers.go](../../internal/archspec/layers.go) に反映する。状態型、不変条件、ドライバー制約を追加したら、[仕様の生成処理](../../tools/check/specification.go)が正本を読むようにする。状態表の対象が増える場合は [AST の読み取り](../../tools/check/specification_source.go)と[状態の網羅検査](../../tools/check/specification_test.go)にも組み込む。
3. **入口の説明を実装と照らす。** [README.md](../../README.md)、[README.ja.md](../../README.ja.md)、[cheat の文言](../../internal/words/catalog.go)を読み、日英で操作の対象や条件が同じかを確かめる。たとえば、親子とペアの両方を解除できる操作を片方に限って説明していないかを見る。初めて使う人の作業の流れが変わるなら README を直し、一覧や制約は[生成仕様書](../../docs/specification.md)に反映する。[hergy スキル](../../skills/hergy/SKILL.md)は、エージェントの判断指針が変わるときに更新する。
4. **gy 台帳を整える。** 読み書きの対象は `product` スコープに限る。`common` は凍結済み（`d-fbc8`）。作業前後に `gy handover --scope product` を読み、未接続の決定、本文のない受け入れ基準、孤立した質問を増やしていないかを確かめる。新しい仕様判断は `gy decide --scope product "<タイトル>" --scope-note "<適用範囲>" --serves "<対象ID>"` で記録する。`--serves` にはニーズ、要求、受け入れ基準のいずれかの ID を指定する。既存決定の一部を変える場合は `--relate narrows <決定ID>`、全体を置き換える場合は `--relate supersedes <決定ID>` で結び、`--mark` に旧決定の該当箇所を指定する。受け入れ基準を新設するときは、観測できる合格条件を本文に書く。
5. **同期して検証へ渡す。** 正本を変えたら `go run ./tools/check words -write` で生成物を同期する。用語、責務、入口、台帳で行った判断と未解決点を添え、[変更の検証](../verify-a-change/SKILL.md)へ引き渡す。
