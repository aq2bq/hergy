# hergy

[English](README.md) | 日本語

> [!NOTE]
>
> hergyは実験中のプロジェクトです。当面の間は利用方法が大きく変わる恐れがあります。互換性はまだ保証できません。

hergyは[gy](https://github.com/aq2bq/gy)と[Rex](https://www.superlogical.com/rex)を使う、不確実性の高いものづくりをAIエージェントチームで乗り切るための小さなCLIです。

hergy は、AI で楽してチームを組み、ものづくりをしたい人のための道具です。誰を、どのロールで、どのモデルで動かすかを YAML に書けば、メンバー全員を含むチームインスタンスを一度に起動します。

## hergy は何をして、何をしないのか

hergy はチームテンプレートに書いた名簿と規則を読み、チームインスタンスを起動します。Claude Code・Codex・OpenCode など各ベンダーが提供するAIエージェントハーネスはそのまま利用します。エージェントの連携、状態確認、起動は、チームインスタンスを動かす端末が担います。
セッション中のニーズ、論点、要求、受け入れ条件、決定などは全てgyへ記録され、利用されます。

hergy では、ロールとチームテンプレートの規則をファイルで管理し、チームを組みやすくすることを目指しています。

## 仕様リファレンス

すべてのコマンド、日英の用語集、4 つの境界づけられたコンテキスト、主要な状態と制約は
[コードから生成した仕様リファレンス](docs/specification.md)で確認できます。

## インストール

```sh
go install github.com/aq2bq/hergy@latest

# 任意: AIエージェントが読む hergy スキルを入れる
npx skills add aq2bq/hergy
```

[Rex](https://www.superlogical.com/rex) と、使うエージェント CLI（`claude`、`codex`、`opencode` など）も必要です。

### hergy について伝える

以下のような文をプロンプトや AGENTS.md / CLAUDE.md へ書くなりして伝わるようにしておくと、AIエージェントは hergy のチームインスタンスを起動・片付けるとき、チームテンプレートを書くとき、hergy が起動したチームインスタンスの中で働くときに hergy スキルを読みます。

```
hergy のチームインスタンスを起動・片付けるとき、チームテンプレートを書くとき、hergy が起動したチームインスタンスの中で働くときは hergy スキルを読む。
```

## はじめかた

まずチームテンプレートのひな形を作ります。

```sh
hergy new myteam
```

Rex の端末で実行します。

```sh
hergy up myteam --dry
hergy up myteam
```

対応する CLI では、メンバーのロール、チーム規則、引き継ぎの指示をシステム指示として
渡します。起動時には、指示を読んで次の伝言を待つよう短いメッセージを送ります。
システム指示として渡せない場合や、Claude Code・Codex の会話を再開する場合は、
チャットでも全文を送ります。`hergy show myteam` と `hergy up myteam --dry` で、
指示の全文、起動時のメッセージ、変更が効く時期、渡せない理由を確認できます。
どちらも `--json` に対応しています。

`hergy apply --dry` で、保存した編集が起動中のメンバーにどう反映されるか確認できます。
agy・OpenCode は指示ファイルを書き換えます。Claude Code・Codex は同じ会話で起動し直し、
チャットで変更点を伝え、今の作業を続けるよう案内したうえで、新しい指示の全文を送ります。
現在の会話を確認できないときは理由を出し、
新しい会話で始める方法として `hergy refresh` を示します。

`hergy down myteam` でチームインスタンスを閉じます。表示された `next:` のコマンドか
`hergy up myteam --resume` を実行すると、このプロジェクトで最後に記録した
会話からメンバーを再開できます。`--as <team>` で起動したチームインスタンスには、同じ名前を
指定します。ワーカーは閉じたままです。`--dry` を付けると、再開できるメンバーと、
ほかのメンバーが新しく起動する理由を確認できます。再開できるメンバーが一人も
いなければ、チームインスタンスは閉じたままです。

迷ったら `hergy cheat` か `hergy <コマンド> --help` を読んでください。
チートシートやヘルプを含め、CLI の出力は常に英語です。`--lang` または `config.yaml` の `lang` で、エージェントに
渡す文と `hergy new` が作るひな形の言語を指定できます。

## チームインスタンス間の連携

`studio` のメンバーのペインから、別のプロジェクトにある `review` テンプレートを、
同じ Rex サーバー上で子チームインスタンスとして起動します。

```sh
hergy up review -C ../other --as audit --parent studio
hergy status audit
hergy transcript audit
hergy down audit
```

子は別の Rex セッションで動きます。`--session` でセッション名を指定できます。
最初のプロンプトが届く時点で、親子関係はすでに設定されています。子のメンバーは
`hergy tell @studio "<メッセージ>"` で親にターンを渡します。子がチーム外へ
ターンを渡すときの既定の宛先は親です。親がいる子で `hergy tell human` を
使えるのは、人間がメンバーのペインで直接始めた対話に返事をするときだけです。

起動済みのチームインスタンスは `hergy link audit --parent studio` で親子につなげます。
対等につなぐには `hergy link audit --pair design` を使います。`hergy tell @audit` は
`audit` の `turns:` で最初の `human -> member` に書かれたメンバーに届きます。
宛先のメンバーを指定するには `hergy tell @audit/writer "<メッセージ>"` を使います。
関係を解除するには `hergy unlink audit studio` を使います。

送信元のエージェントが全員待機中なら、`hergy status` とアクティビティに、
ターンを持つ相手チームと返事を待っている時間が表示されます。
相手チームが終了するか、連携を解除すると、ターンは人間に戻ります。
親が終了しても子は動き続けます。`hergy down` は動き続ける子を一覧表示します。

未配送のメッセージがあると、`hergy status` は受け手ごとに件数と、
最も古いメッセージが待っている時間および理由を表示します。
理由は watcher が最後に保存した checkpoint から求めるため、現在のメンバーの
状態と異なる場合があります。box と inbox の両方にあるメッセージは 1 件と数えます。
`hergy status --json` では `undelivered` に表示します。

## チームテンプレート（team.yaml）

```yaml
version: 1
description: "このチームテンプレートが想定するケース"
members:
  - name: lead
    role: lead
    profile: opus
workers:
  - from: lead
    purpose: 調査
    profile: opus
turns:
  - human -> lead
  - lead -> human
```

## profiles.yaml

`hergy serve` のプロファイル画面では、対応するエージェントのモデル、推論の強度、
高速モードを選べます。モデルと推論の強度には候補にない値も入力できます。
キーを省略すると、各 CLI 自体の設定が使われます。

```yaml
version: 1
profiles:
  opus:
    kind: claude
    model: claude-opus-5-5
    effort: high
    fast: false
  dev:
    kind: opencode
    model: provider/model
    effort: medium
    args: ["--standalone"]
```

OpenCode で `effort` を指定するには `model` が必要です。高速モードは対応する Claude と
Codex のモデルで使えます。追加の CLI オプションは `args` と `env` に書きます。
同じ設定を専用キーと CLI オプションの両方に書くと検証エラーになります。
Claude で `--settings` と `fast` キーを併用する場合は、`--settings` に JSON を直接渡します。

既存のプロファイルは、書かれているオプションで起動できます。エディターから保存すると、
移行できるオプションが専用キーに移ります。hergy 0.17.1 以前では旧形式の YAML が必要です。

## これから

- ターンを持っているメンバーの表示（`hergy turn`）
- メンバーどうしのやりとりの定型化と記録（`hergy pass`、`hergy log`）
- 決まりの一覧と、外して比べる仕組み（`hergy rules`）
- 人間への質問の受け取り（`hergy ask`）
- 設定の昇格（`hergy promote`）
- チームの入れ子、TUI

## 変更を送るとき

変更を送る前に `go run ./tools/check diff` を一度実行してください。手元では upstream からの
変更に応じた速い検査を 1 分ほどで回し、変更が選ぶブラウザの歩き（spec）を名指しします
（`go run ./tools/check e2e tests/<名前>.spec.ts` でその歩きだけを実行できます）。CI は push
ごとに、ブラウザの歩きと race 検出を含む全品質ゲートを実行します。失敗した段を修正した後は、
その段だけを実行します。修正範囲が別の段に広がったときは diff を実行し直します。
検査の一覧は `go run ./tools/check -h` で確認できます。

## ライセンス

[MIT](LICENSE)
