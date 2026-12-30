---
name: release
description: hergy の新しいバージョンを公開し、動いているチームに適用するときに使う。承認なしで進めてよい条件、依頼者に聞く場合、バージョンの番号、CHANGELOG、tag、1 チームずつの切り替え、戻し方、報告を決める。main に入れるまでの検証は verify-a-change、実物の Rex Server の操作方法は verify-on-real-rex で扱う。
---

# hergy を公開して、動いているチームに適用する

## 承認なしで進める条件

次を全部満たすときは、承認を待たずに公開と適用を進める。

1. main の CI がすべて成功し、直近の nightly にも失敗がない。直近の nightly の失敗が mutation の対象だけで、そのあとに直したなら、`go run ./tools/check mutation <package>` の結果がしきい値を上回ることで代えてよい。CI が 1 job だけ落ち、その commit の差分が失敗と関係しないとき（例：`CHANGELOG.md` だけ）は、失敗した job を 1 回だけ rerun してよい。もう一度落ちたら、原因を調べる。通ったときも、原因を別に調べて直す。
2. 作ったチームとは別の確認者が、差分と検証の結果を確かめた。
3. チームの起動、watcher（`hergy turns`）、保存する記録に関わる変更なら、専用の Rex Server で、新しいバージョンへの切り替えと、前のバージョンに戻すことの両方を試した。
4. 動いているメンバーを止めずに適用できる。
5. 適用は 1 チームずつ。最初の 1 チームは決めておく。想定と違うことが 1 つでも起きたら、そこで止めて前のバージョンに戻す。

次のときは、進める前に依頼者に聞く。

- 動いているメンバーを止める必要がある。
- いま使えるコマンドや設定の書き方が、使えなくなるか、意味が変わる。
- マシンや Rex Server の再起動、または利用者が書いた設定ファイルの変更が必要になる。

## 1. 専用の Rex Server で試す

1 と 2 は、どの公開でも行う。`go install` をした時点で、全チームが 2 の組み合わせになるため。3 から先は、条件 3 に当たる変更で行う。`check_watchers.py` で `NOT` と出るチームの watcher は、前のバージョンより古いことがある。起動した時刻からバージョンを調べ、前のバージョンと違えば、そのバージョンから始める 1〜3 も試す。終わったら `down` で片付ける。
1. `python3 tools/rexlab/lab.py --lab trial up --source <前のバージョンの worktree> --installed-rules` で始め、`tell` で値を 1 つ覚えさせる。
2. 新しいバージョンの worktree で `go build -o <main の checkout>/.local/rexlab/trial/bin/hergy .` を実行する。入れ替えた lab のバイナリで `hergy --version` を読み、その出力全体を `python3 tools/rexlab/lab.py --lab trial doctor --expect-version '<出力>'` に渡す。`doctor` は新しい専用 block からも同じバイナリとバージョンを確認し、全項目が通ったら期待値を記録する。watcher が前のバージョンのまま、`tell` が往復することを見る。`hergy install` が Rex の resume rule を `outdated` と出したら、更新前に `hergy.lua` があったか確認し、3 の手順 3 を lab 内で試す。
3. `lab.py --lab trial run -- python3 "$PWD/tools/release/switch_teams.py" probe` で watcher を切り替え、もう一度 `tell` を往復させる。
4. 前のバージョンの worktree から手順 2 と同じ方法で lab のバイナリを戻し、`doctor` で前のバージョンを確認する。resume rule を更新していたら、「戻し方」の `hergy.lua` の手順を lab 内で試す。手順 3 で watcher を戻し、覚えさせた値を答えることを見る。

保存した記録を前のバージョンが読めるかは、同じ試行の中で確かめる。記録には形式のバージョンが無く、知らない field は error にならずに無視されるので、exit 0 では読めたことにならない。
- `git diff <前の tag> HEAD -- '*.go' ':!*_test.go' | grep -E '^[+-].*json:"'` で、変わった field のうち、状態のディレクトリに保存するものを拾う。戻す前に、それを書く操作を新しいバージョンで行う。
- `hergy status probe --json`、`hergy up probe --resume --dry --json`、`hergy transcript probe --json` を、戻す直前に新しいバージョンで、直後に前のバージョンで読み、終了コードではなく値を比べる。
- lab の操作で作れない状態（特定の Recovery の phase、復元した質問など）は、2 つの worktree の間で file を受け渡して確かめる。新しいバージョンの worktree に一時の test を書き、その状態を domain の操作で作って、production の保存の関数で file に書く。前のバージョンの worktree の一時の test で、その file を production の関数で読み、そのあとの操作（表示、次の turn、`Step`）を続ける。error が無いことではなく、読んだ値と、続けたあとの状態を見る。状態の作り方は、その変更の回帰 test の組み立てを写す。一時の test は commit しない。前のバージョン自身が書いた file と key ごとに比べるのは、同じ状態を両方のバージョンが作れるときだけにする。
- box で待っている伝言を前のバージョンが届けることを見るときは、相手の作業が戻したあとも続くようにし、戻した直後に、伝言がまだ `turns/<チーム>.json` の `pending` にあることを先に記録する。戻す前に届いた伝言は、新しいバージョンが届けたもので、証拠にならない。届いた時刻は、相手の会話の記録で見る。
- 戻すと失われる値があれば、失わずに戻せる状態を決めて、戻し方に書く。v0.15.0 では、預かった伝言の本文を v0.14.0 が読まないので、復帰の途中のメンバーがいないときだけ戻せた。決められなければ、条件 3 を満たさない。v0.18.0 から前に戻すと、`turns/<チーム>.json` の `turntaking` は消える。従来の field に同じ内容があるので、これは想定どおり。前の版が続けられない「まだ送っていない質問」だけは、`--rollback` が表示する。

## 2. 公開する

1. 番号は、機能の追加か、使えなくなるものがあれば minor、直しだけなら patch を上げる。
2. `CHANGELOG.md` の `Unreleased` を `X.Y.Z - YYYY-MM-DD` に変える。利用者が気づく変化を 1 件 1 行で書き、確かめていないことも書く。`git diff <前の tag> -- CHANGELOG.md` で、公開済みの節が変わっていないことを見る。`docs(changelog): Prepare hergy X.Y.Z` で main に push し、その commit の CI が全部成功するのを待つ。
3. `git tag -a vX.Y.Z -m "hergy X.Y.Z" <commit>` を push する。tag は annotated なので、commit と比べるときは `git rev-parse 'vX.Y.Z^{commit}'` を使う（`git rev-parse vX.Y.Z` は tag の object を返す）。`go mod download -json github.com/aq2bq/hergy@vX.Y.Z` の `Origin.Hash` が、その commit と同じことを見る。GitHub Release は作らない。
4. 公開したバージョンに問題が見つかったら、tag を付け直さず、直した patch を公開する。公開したバージョンは proxy.golang.org に残る。

## 3. 適用する

1. `go install` の直前に、`hergy --version`、`hergy status --json` の `watching` と警告、全チームの `python3 tools/release/switch_watcher.py <チーム>`（`--apply` なし。watcher のコマンドが出る）の出力と、Rex の設定フォルダーに `hergy.lua` があるかを記録する。比較用に `members_file=$(mktemp "${TMPDIR:-/tmp}/hergy-members.XXXXXXXX")` で一時ファイルを作り、`python3 tools/release/members.py save "$members_file"` で JSON を保存する。切り戻しでも同じ基準を使えるよう、同じシェルの `members_before=$(cat "$members_file")` に内容を保持する。
2. `go install github.com/aq2bq/hergy@vX.Y.Z`。`hergy tell` と `hergy status` は、この時点で全チームが新しくなる。1 チームずつ切り替えられるのは watcher だけ。
3. `hergy install` が Rex の resume rule を `outdated` と出したら、`hergy install rex --dry` を見る。書く予定が `hergy.lua` だけなら `hergy install rex` を実行する。ほかのファイルが出たら、依頼者に聞く。
4. `python3 tools/release/switch_teams.py <最初のチーム>`。`hergy status` を読み、伝言を 1 件往復させてから、残りを 1 チームずつ進める。`LATER` のチームは、作業中のメンバーとワーカーが終わってから切り替える。作業中に watcher を起動し直すと、ターンの持ち主の記録が変わることがある。`--working-ok` は、最後に回す自分のチームだけに使う。
5. `python3 tools/release/members.py compare "$members_file"` の終了コードを記録し、成否を問わず直後に `rm -- "$members_file"` で一時 JSON を削除する。比較が exit 0、`check_watchers.py` が `not switched: 0`、`hergy status --json` の `watching` が全部 true で、警告が増えていないことを確かめる。適用が完了したら `unset members_before` を実行する。

**戻し方**　`switch_teams.py` が exit 0 で終わらない、比べた値の違い、届かない伝言が 1 つでもあれば、残りを止める。1 で決めた状態であることを確かめ、`go install github.com/aq2bq/hergy@<前のバージョン>` で前のバイナリに戻す。手順 3 で resume rule を更新していたら、更新前に `hergy.lua` があった場合は、更新した `hergy.lua` を残す。前のバージョンの規則が、動いているメンバーの起動の引数を知らないと、Rex の再起動でその引数が落ちる。手順 1 の 4 で、更新した `hergy.lua` のまま前のバージョンが Rex の再起動を通ることを確かめておく。更新前に無かった場合は、更新で作った `hergy.lua` を削除して `rex config reload` を実行する。

切り替えたチームだけを `python3 tools/release/switch_teams.py --rollback <チーム>` で起動し直す。旧版の watcher が起動する前に、まだ送っていない質問の宛先と本文が出る。必要な返事を手元に控える。`--rollback` で別のチームだけが待つ出題前の質問について `LATER` が出たら、質問が出てから同じコマンドを実行し、新しい版の watcher が動かず質問が出ない場合は `python3 tools/release/switch_watcher.py <チーム> --rollback --apply` を直接実行して表示された本文を控える。

最後に 5 と同じ項目を比べる。一時 JSON が残っていれば `python3 tools/release/members.py compare "$members_file"` の終了コードを記録し、成否を問わず直後に `rm -- "$members_file"` で削除する。手順 5 ですでに削除した場合は、`printf '%s\n' "$members_before" | python3 tools/release/members.py compare /dev/stdin` を使う。比較が終わったら `unset members_before` を実行する。

**watcher が止まったままのチーム**　`switch_teams.py` は、動いている watcher が無いと `HALT` になるので、手で開き直す。前のバージョンに戻してから行う。
1. `rex block ls --all --short=false` で、`<チーム>-turns` のペインと、そのチームのメンバーのペインの ID を見る。`<チーム>-turns` が残っていれば、`rex capture -s <watcher の ID> -b <watcher の ID> --trim` で error を控え、`rex block close -s <メンバーの ID> <watcher の ID>` で閉じる。
2. メンバーと同じ session の新しいペインで、控えたコマンドを実行する：`rex run -s <メンバーの ID> -c <コマンドの -C の値> --label <チーム>-turns --focus=false --shell=none -- <控えたコマンド>`

## 4. 報告する

終わったら、依頼者に 1 通で送る：何が変わったか（WebUI や help の新しい文を含む）、戻し方、バージョンと commit、比べた結果、確かめていないこと。
