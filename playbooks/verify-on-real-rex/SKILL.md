---
name: verify-on-real-rex
description: hergy のターン、再起動、会話の復帰、伝言を、専用の Rex Server と実物の AI エージェントで検証するときに使う。単体テストで足りる変更、CI、本番のチームの操作には使わない。
---

# 実物の Rex Server で検証する

操作は必ず `lab.py` から行う。自分のペインの `rex` と `hergy` は本番に届く。引数は `--help` で読む。

```sh
lab() { python3 tools/rexlab/lab.py --lab trial "$@"; }
lab up --source <対象の worktree>
lab doctor
lab up --team audit --project review  # 別の project。1 つの lab に 3 チームまで
lab member-run --team audit codex -- status audit  # 登録済みペインの専用ツールで 1 回実行
lab member-up --team probe --project plans codex design -- --session design  # probe のペインから起動
lab member-up --team studio --project review codex audit -- --parent studio
lab member-run --team audit codex -- tell @studio 'Audit complete.'
lab member-down --team probe codex design  # 同じペインから停止。再起動時の --session には未使用名を渡す
lab observe --team audit claude '<本文の一部>'  # 届いた本文と watcher のログ
lab tell codex 'Reply with OK only.'
lab restart-server
lab run -- hergy status probe
lab capture codex          # ペインの内容。メンバーかワーカーの短い名前、watcher は turns
lab down
python3 -B tools/rexlab/lab.py --lab receipt check prompt-receipt --source <対象の worktree>  # 未使用の lab を作り、検査後に終了
```

1. `up` の commit が対象と同じで、`doctor` が exit 0 なら始める。Rex の規則も試すなら `up --installed-rules`。
2. 再起動の前後で、会話 ID、引数、伝言の往復を比べる。hergy による復帰は、新しい lab の `check` で判定する。5 分ほどかかる。
3. claude のいるチームは `up` か `member-up` で起動する。`run -- hergy up` では、信頼や `CLAUDE.md` の import の確認に lab が答えず、止まる。
4. agy と opencode は `.local/rexlab/trial/p/.hergy` に種類ごとのチームを書き、`run -- hergy up` で起動する。1 人の失敗で後ろが止まるため、分ける。
   - agy：model は `agy models` から選ぶ。無い名前は、警告なしで既定のモデルに替わる。引数 `--settings '{"trustedWorkspaces":["<p の絶対パス>"]}'` で信頼の確認を避ける。
   - opencode：`tools/rexlab/openai_stub.py` が出すプロファイルを使う。外に送らず、届いた model と effort が出る。
5. ペインの内容は `lab capture <名前>` で読む。session や block の ID を手で渡さない。ID は起動し直すたびに変わり、`rex capture` に古い ID を渡すと `session ... not found` になる。
6. 証拠は stderr に出る場所の `events.jsonl` で読む。`fail` は直す前に依頼者へ知らせ、`unverified` は合格にしない。
7. `down` の `remaining_processes: 0` で終える。lab の名前は使い回す。

HOME を変えない。認証情報をコピーしない。ログインや未知の確認が出たら、選ばずに止めて知らせる。環境の理由で 2 回止まったら、繰り返さずに `tools/rexlab` を直す。
