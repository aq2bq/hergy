---
name: verify-on-real-rex
description: Claude Code と Codex を実際の Rex Server で動かし、hergy のターン、再起動、会話の復帰、伝言や片付けを検証するときに使う。Go の単体テストだけで確かめられる変更、CI、本番のチーム、OpenCode や Antigravity CLI の検証には使わない。
---

# 実物の Rex Server で hergy を検証する

macOS で、`rex`、`claude`、`codex`、Go、Python 3.10 以上、`lsof` がコマンドとして使えること。Claude Code と Codex は普段使っている認証で起動する。ログインを求められたり画面にダイアログが出たりしたら、そこで止め、出た操作と証拠の場所を依頼者へ渡す。

lab（専用の Rex Server とその上のチーム）への操作は、すべて `lab.py` から行う。自分のペインで `rex` や `hergy` を直接実行すると、普段使っている Rex Server とチームに届く。

## 立ち上げと往復

hergy 自身の復帰を測るときは普段の lab を使う。`hergy install rex` の規則や `hergy status` の再起動の警告を測るときは、`up --installed-rules` を使う。

`tools/rexlab/lab.py` を含む hergy の checkout を作業場所にする。検証対象の hergy を別の worktree から作るときは、その絶対パスを `--source` に渡す。同じ checkout を対象にするなら `--source` は省ける。

```sh
tool="$PWD/tools/rexlab/lab.py"
source_tree=/path/to/hergy-worktree
python3 "$tool" --lab trial up --source "$source_tree"
python3 "$tool" --lab trial doctor
python3 "$tool" --lab trial status
python3 "$tool" --lab trial tell claude 'Reply with TRIAL_CLAUDE only. Do not use tools.'
python3 "$tool" --lab trial tell codex 'Reply with TRIAL_CODEX only. Do not use tools.'
```

`up` は対象の hergy をビルドし、専用の Rex Server を立ち上げ、Claude Code と Codex の初回応答、会話 ID、見張りを待つ。出力の commit、version、team を依頼と照合する。lab は `up` が終わっても動き続ける。同時に置ける lab は 2 つまで。`up` が途中で止まったときも、証拠を読んだあとに `down` で片付ける。

かかる時間の目安は、`up` が約 10 秒（初めてのビルドはもっと長い）、`check normal` が約 4 分 20 秒、`check two-teams` が約 1 分、`check no-status` が約 4 分 30 秒。コマンドを実行する道具に時間の上限があれば、`check` には 10 分を指定する。

`doctor` は exit 0 と、`checks` の全項目が `true` であることを確かめる。項目が偽なら、その lab への入力はここで止める。`language_and_rules` は普段の lab で確認する。`rules_source` には設定のパス、`settings_incomplete`、エラー数、規則の出どころが出る。

| 項目 | 確かめていること |
| --- | --- |
| `endpoint` | 専用ソケットの持ち主が記録された Rex PID で、block とサーバーの接続先が一致する |
| `binary` | block の `hergy` の絶対パスとバージョンが今回のビルドに一致する |
| `language_and_rules` | 専用設定で英語の見張りを復元する規則が読み込めている |
| `home` | block から見える HOME が普段の HOME と一致する |
| `dedicated_block` | その値を出したプロセスが専用の作業フォルダにある block で動いている |

`tell` では `delivered` の送信者つきの本文、`count: 1`、指定した応答、`watcher_turn` のターン終了を確認する。`status` では member ごとの block、PID、会話 ID、program status、復帰の記録を読める。

## 再起動と専用の block での操作

```sh
python3 "$tool" --lab trial run -- hergy status probe --json --lang en
python3 "$tool" --lab trial restart-server
python3 "$tool" --lab trial doctor
python3 "$tool" --lab trial status
python3 "$tool" --lab trial tell claude 'Reply with RESTORED_CLAUDE only. Do not use tools.'
python3 "$tool" --lab trial tell codex 'Reply with RESTORED_CODEX only. Do not use tools.'
```

`run` は専用の block でコマンドを実行し、その出力と終了コードを返す。チームを指定する場合は `run --team <name> -- <command>` の順に渡す。

```sh
python3 "$tool" --lab trial run -- hergy hire resume-worker --from codex --purpose 'resume trust verification' --task 'Reply with WORKER_READY only. Do not use tools.' --team probe --lang en
python3 "$tool" --lab trial run -- hergy tell resume-worker 'Reply with WORKER_HELLO only. Do not use tools.' --team probe --lang en
```

lab の `tell` は Claude Code と Codex 用。ワーカーへの伝言は上の `run -- hergy tell` で送る。

- ワーカーの会話 ID は lab の `status` に出ない。`<lab>/state-hergy/hergy/teams/<team>.json` の `rex_attempts["<team>-<worker>"].session_id` を再起動の前後で比べる。
- ワーカーの画面は `run -- rex capture --session <session-id> --block <block-id>` で読む。同じ JSON の `workspace.id` とワーカーの `block_id` を使う。

`restart-server` は専用のサーバーだけを起動し直す。再起動後の `doctor` では `witness_origin` が `restored login shell`、`checks` の全項目が `true` であることを確認する。復元の検証では、前後の会話 ID を比べ、見張りのログに Claude Code と Codex の `[signal: …]` が各伝言のあとに出ることを見る。`server.log` の `resuming saved program` は Rex が復元した記録。`not resuming saved program … trust_reason=…` は Rex が復元しなかった理由を示す。hergy が起動し直した場合は `status` の復帰の記録に `restarts` が入る。

シェルだけを残す試験では `restart-server --no-resume claude,codex` を使う。`restart-turns` は古い見張りのペインを閉じ、新しい block で `hergy turns` を起動する。チームが作ったペインでも、Rex が復元したペインでも使える。

## インストールした規則での検証

```sh
python3 "$tool" --lab trial up --installed-rules --source "$source_tree"
python3 "$tool" --lab trial doctor
```

`up` はチームを立ち上げる前に `hergy install rex --dry` と `hergy install rex` 2 回を実行し、終了コード、設定の generation の差、`hergy.lua` の有無を記録する。この lab の `restart-server` は設定を保存したまま起動し直す。`--no-resume` は普段の lab で使う。

手書きの規則は `<lab>/config/rex/init.lua` に書く。手書きの規則だけを試すときは `hergy.lua` の読み込みを外す。管理ファイルの破損を試すときは `<lab>/config/rex/hergy.lua` を編集する。判定の前に `doctor` の `rules_source` を読み、どの規則がどのファイルから読まれたか、エラーが意図したものかを確かめる。

lab の見張りは `--lang en` で動くので、手書きの resume rule も `--lang en` に合わせる。

## 復帰の判定

復帰の記録を持つ対象版を `--source` で指定して、新しい lab を使う。

```sh
python3 "$tool" --lab ordinary up --source "$source_tree"
python3 "$tool" --lab ordinary check normal
python3 "$tool" --lab ordinary down

python3 "$tool" --lab pair up --source "$source_tree"
python3 "$tool" --lab pair up --team second
python3 "$tool" --lab pair check two-teams
python3 "$tool" --lab pair down

python3 "$tool" --lab trial check no-status --source "$source_tree"
python3 "$tool" --lab trial down
```

- `check normal` は、見張りを起動し直したあとと、各 member を `/exit` で終えたあとの 2 回、観測する。そのあいだ、member の PID、Rex の instance、復帰が始まった時刻（`since`）、復帰の試行、ログの再起動行が変わらないことを確かめる。
  - 1 回目は、生きている member の最後の操作から `QuietTerminal` + `RestingGrace` + 40 秒（いまの値で 180 秒）が過ぎるまで続ける。hergy は、最後の操作から `QuietTerminal` が過ぎるまで、生きている Claude Code を起動し直さない。これより短い観測では、誤って起動し直す不具合があっても見えない。
  - 2 回目は `ShellGrace` + 45 秒（いまの値で 75 秒）続ける。
  - 値は、対象版の `internal/recovery/recovery.go` から読む。旧版では `internal/ops/internal/recovery/step.go` を使う。読めなければ `unverified` になる。
- `check two-teams` は、同じ専用サーバーと状態ディレクトリで2チームを使う。Rex の復元でシェルだけを残し、4人が同じ会話 ID に各1回の試行で戻ること、複数人の起動し直しが同時に記録されないこと、預けた伝言が各1回届くことを確かめる。
- `check no-status` は、使っていない lab を自分で立ち上げる。OSC 7501 の応答が 2 秒を超える場合と、CSI c の応答が先に着く場合を順に測る。異常を入れるのは、各試行で Rex が Claude Code を復元するときの 1 回だけ。応答の順と遅れ、Claude Code の生存、program status の record 0 件を確かめられなければ `unverified` になる。人の操作なしに同じ会話へ 1 回の試行で戻り、預けた伝言が 1 回だけ届き、先に覚えさせた値を答え、そのターンの終わりが見張りのログに出れば合格。復帰の待ち時間は対象版の `internal/recovery/recovery.go` から読む。旧版では `internal/ops/internal/recovery/step.go` を使う。
  - `events.jsonl` では、応答の順と遅れを `no-status-terminal-replies`、Claude Code の生存と record 0 件を `no-status-restored-live`、戻ったあとの会話 ID、試行、伝言、答えを `no-status-recovered` で読む。
  - `no-status-control` は、戻る前の記録を同じ判定に渡した対照で、`fail` が期待どおりの結果である。製品の不合格として数えない。
- まだツールに入っていないものは、未送信の文・background task・進行中のターンがあるときに起動し直さないこと、起動し直しのあいだに打った文字の行き先、ワーカーからの伝言、1 回目の起動し直しだけが失敗する場合、5 回で戻らない場合、OpenCode と agy。復帰の動きを変えるときに、要る分だけ足す。
- 結果は JSON の `verdict` と終了コードで読む。合格は `pass` と 0、不合格は `fail` と 1、環境などの理由で測れなかった場合は `unverified` と 2。判定には `events.jsonl` の観測と理由を添える。
- `fail` は製品の不合格である。直し始める前に、証拠の場所と一緒に依頼者へ知らせる。`unverified` は合格として扱わない。

この検証では、利用者の普段の `resume-rules.lua` で戻るかは分からない。

## 証拠と片付け

各コマンドは stderr に証拠のディレクトリを出す。場所は、どの worktree から実行しても main の checkout の `.local/rexlab/evidence/<commit>-<日時>-<command>/`。後の試行で上書きしない。まず `events.jsonl` を読み、対象 commit、コマンド、Rex の instance、会話 ID、伝言とターンの記録、`verdict` を照合する。起動で止まった場合は同じディレクトリの `server.log` も読む。

終わったら、使った lab 名で `python3 "$tool" --lab trial down` を実行する。`remaining_processes: 0` を確認する。lab の一時ファイルは消え、証拠は残る。作業フォルダを開いている別のシェルがいれば、`down` はその PID と名前を出して止まる。使用者がそのフォルダから出たあと、片付けを続ける。

HOME が普段のままなので、`down` のあとも、Claude Code と Codex の会話の記録と、Claude Code がフォルダを信頼した記録は、普段の設定に残る。lab の名前は試行ごとに変えず、この playbook の `trial`、`ordinary`、`pair` を使い回す。新しい名前を付けると、そのたびに記録が増える。`~/.claude.json` は動いている Claude Code が使っているので、記録を消すために書き換えない。

## 環境の問題を防ぐ箇所

| 過去に止まった原因 | ツールで固定する箇所 |
| --- | --- |
| HOME を変えたため認証や初回設定が出た | HOME を引き継ぎ、XDG の設定と状態だけを lab に分ける |
| 復元したシェルから本番へつながりうる | 起動環境、専用の `.zshenv`、rex の wrapper で接続先を固定し、操作前にソケットの PID を確かめる |
| PATH から別の hergy が選ばれた | `up` で対象をビルドし、絶対パスとバージョンを doctor で読む |
| 実行ファイルの名前や言語が規則に合わなかった | 名前を `hergy`、言語を `en` にして専用の復元規則を生成する |
| 手書きの規則が再起動で消えた | 普段の `restart-server` は lab の規則を書き直す。手書きの規則を使う試験は `up --installed-rules` で始める |
| ワーカーの設定がなく雇えなかった | lab のチームに Codex から雇えるワーカーを 1 種類入れる |
| 設定にエラーがあり `rex config check` が exit 1 になった | `doctor` はその JSON を読み、エラー数と規則の出どころを残す |
| `run` で相対パスが違う場所を指した | lab の作業フォルダから解決される。設定を調べるときは `rules_source.config` の絶対パスを渡す |
| 信頼の問いで止まった、画面の path が折り返された | lab の作業フォルダを固定し、既知の問いだけを表示文と選択肢で判定する |
| 自分のペインでチーム操作をした | `run` が専用の block で実行する |
| 閉じた古い block を読み続けた | member 名から現在の block を引く |
| 過去のログを上書きした | commit と日時と操作が付く証拠ディレクトリを毎回作る |
| 伝言の本文だけを探した | 送信者が付いた保存済みのメッセージで回数を数える |
| ソケットのパスが長すぎた | `r.sock` に固定し、103バイトを超えたら起動前に止める |
| 見張りを止めたペインにシェルが残ると思った | `restart-turns` が古い block を閉じて新しい block を作る |
| Codex のターンの終わりの通知を試験用の script に差し替え、製品の誤りを隠しうる形になった | プロファイルに `notify` を書かず、hergy の配線をそのまま使う |
| 会話や instance が書かれる前に読んだ | 会話と instance の読み取りは記録を待つ処理から行う |
| 専用の Rex Server が、起動した人のチームの変数を引き継いだ | サーバー起動時の環境に `GY_ACTOR`、`REX_BLOCK`、`REX_SESSION` を入れない |

失敗したら、同じコマンドを通るまで繰り返さず、最初に止まった場所を証拠から確かめる。新しい環境の問題が分かったら、個別の試行に回避を足す前に、共通ツールの固定とこの playbook を直す。環境の理由で2回止まったら、上の表で足りない固定を特定する。共通ツールを直すまで同じ検証を続けず、依頼者へ知らせる。本番への接続のおそれがあれば、操作を止めて報告する。
