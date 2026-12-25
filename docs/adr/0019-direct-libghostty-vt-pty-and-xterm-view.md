# 0019: libghostty-vt と PTY を直接扱い、ビューは xterm.js で描画する

## Status

Accepted

Supersedes: [0001](0001-tech-stack-bun-hono-ghostty-web.md) の Terminal rendering の部分、[0011](0011-ghostty-web-integer-scroll-workaround.md)、[0012](0012-remove-auto-scroll-toggle.md)、[0017](0017-host-owned-terminal-state.md) のスナップショットの extras とスクロールバックの換算、[0018](0018-go-host-and-typescript-view.md) の PTY と VT の採用、go-libghostty に合わせたビルド、ビューの描画エンジン

## Context

[0017](0017-host-owned-terminal-state.md) と [0018](0018-go-host-and-typescript-view.md) で、端末状態はホストの libghostty-vt が持ち、ビューは描画だけを行う構成にした。この構成とプロトコルは問題なく機能しているが、OS や端末エンジンとの間に置いた 3 つの依存に、それぞれ回避策が必要だった。

- **go-libghostty**: API の安定性を約束しておらず、固定している ghostty のコミットにホストのビルドが縛られる。cgo 指令が `pkg-config` を呼ぶため、代わりのスクリプトも必要だった。また、libghostty-vt のスクロールバックにはデフォルトでバイト数の上限があり、行数の上限と先に達した方が効く。行数だけを設定していたため、`--scrollback 50000` でも 80 桁の端末で 1,000 行前後しか残らなかった
- **creack/pty**: マスター側をブロッキングのファイルとして返すため、Go のランタイムポーラーに載らず、`Close` で待機中の `Read` を中断できない。`dup` して開き直す回避策が必要だった
- **ghostty-web**: 安定版の 0.4.0 には、小数のスクロール位置で描画が崩れる（[0011](0011-ghostty-web-integer-scroll-workaround.md)）、出力のたびに下端へ戻る（[0012](0012-remove-auto-scroll-toggle.md)）、`reset()` の後に選択範囲が解放済みの端末を参照する、OSC 4 の `rgb:` 形式を解釈できない、`scrollback` が行数でなくバイト容量である、といった問題をビュー側で補っていた

いずれも、必要な機能に対して依存が大きい。ホストが使う libghostty-vt の C API は 20 個ほどの関数で、PTY に必要なのは数個の `ioctl` である。

## Decision

プロトコル（[0017](0017-host-owned-terminal-state.md)）は変えず、3 つの依存を次のように置き換える。

| 役割 | 採用 | 置き換えたもの |
|---|---|---|
| VT | libghostty-vt の C API を cgo で直接呼ぶ（`internal/vt/ghostty`） | go-libghostty |
| PTY | `golang.org/x/sys/unix` で `/dev/ptmx` を直接開く（`internal/pty`） | `github.com/creack/pty` |
| ビューの描画 | `@xterm/xterm` 6.1 と WebGL2 レンダラー | ghostty-web |

### VT

- libghostty-vt の C API を呼ぶのは `internal/vt/ghostty` だけとする。問い合わせへの応答とタイトルの変更は C 側の構造体に溜め、書き込みとリサイズの後に Go から読み出す。C から Go へのコールバックは使わない
- ghostty のコミットは `scripts/libghostty-vt.sh` と flake の `ghostty` input で固定し、`make lint` で一致を検査する。cgo には `CGO_CFLAGS` と `CGO_LDFLAGS` でヘッダーと静的ライブラリの場所を渡す
- スクロールバックはバイト数の上限を外し、行数の上限だけを設定する。libghostty-vt は上限を超えると最も古いページを丸ごと捨てるため、保持する行数は `--scrollback` の値を 1 ページ分まで下回ることがある
- 書記素クラスタリング（mode 2027）をデフォルトで有効にする。ZWJ で連結した絵文字、国旗、肌の色の修飾の幅が、書記素単位で幅を決めるビューと一致する

### スナップショット

[0017](0017-host-owned-terminal-state.md) の構成（主画面、代替画面、タイトルの順）を維持し、次の点を変える。

- palette を有効にし、OSC 4 で変更された色を復元する。Formatter が出力しない OSC 10 / 11 / 12 の色と DECSCUSR のカーソル形状は、変更されているときだけ後ろに付ける
- 自動折り返し（mode 7）が有効なときは、ソフトラップされた行をつなげて出力する。スナップショットから復元したビューでも、リサイズ時に行が再び折り返される
- 代替画面の内容の前で、主画面から引き継いだペン、文字集合、スクロール領域を初期化する
- PTY の読み取りはエスケープシーケンスや UTF-8 の文字の途中で終わることがある。その未完了のバイト列を最後に付け、続くライブ出力をビューが正しく解釈できるようにする

### PTY

- `/dev/ptmx` を `O_NONBLOCK` で開き、最初からランタイムポーラーに載せる。バックグラウンドジョブがスレーブ側を開いたままでも、コマンドの終了から 200 ms で `Close` が `Read` を中断し、Session を終えられる
- スレーブ側の解錠と名前の取得は OS ごとに異なるため、`open_darwin.go` と `open_linux.go` に分ける

### ビュー

- xterm.js の `scrollback` は行数なので、`attached.view.scrollback` をそのまま渡す
- `@xterm/xterm` は `6.1.0-beta.340` に固定する。Kitty keyboard protocol と、リサイズ前に未解析の出力を処理する動作が 6.1 で入ったためである。6.1 の安定版が出たら移行する
- WebGL2 を使えないときや、コンテキストが失われたときは DOM レンダラーで描画する
- 16 色と前景、背景、カーソルのデフォルトを Ghostty のデフォルトに合わせ、ホストと同じパレットから始める
- xterm.js は出力を非同期に解析し、その中で問い合わせに応答する。応答を生成するシーケンス（DA、DSR、DECRQM、XTVERSION、ウィンドウ操作、Kitty keyboard、OSC 4 / 10 / 11 / 12、DECRQSS、DECSET）の処理中に出たデータは、ホストへ送らない。シーケンスのほかの効果と、解析待ちの間に入力されたデータには影響しない。`?1004h` の直後に出るフォーカス報告も応答として扱う
- 再同期のリセットは、RIS と、RIS で戻らない状態（色、カーソル、LNM）を戻すシーケンスを出力と同じキューに書く。未解析の出力がリセット後の画面に現れることはない
- 非表示のタブではブラウザがタイマーを抑制し、解析が進まない。xterm.js は 50 MB を超えて溜まると例外を投げるため、未解析の出力が 16 MiB を超えたら同期的に解析する

### エンジン間のテスト

`internal/vt` のテストは、同じ出力をホストの libghostty-vt とビューの xterm.js の両方に流し、テキスト、カーソル、パレット、スクロールバックの行数、タイトル、画面の種類を比べる。さらに、ビューがライブ出力を受けた場合、スナップショットで attach した場合、リセットして再同期した場合の全セルが一致し、入力がホストに送られないことを確かめる。ビュー側は `web/src/headless-xterm-cli.ts` を Bun で実行する。

## Consequences

### Positive

- `--scrollback` の行数がほぼそのまま保持される
- スクロール中に新しい出力があっても、表示位置が下端へ戻らない
- Go の直接の依存は `coder/websocket` と `golang.org/x/sys` だけになり、`pkg-config` の代わりのスクリプトも不要になる
- ホストとビューの食い違いを、実際のビューのエンジンを使ったテストで検出できる

### Negative

- ghostty のコミットを上げるときは、C API の変更に `internal/vt/ghostty` を手作業で合わせる
- ホストとビューのエンジンが別の実装になる。文字の幅の判定などは、テストにないケースで食い違う可能性がある
- xterm.js のベータ版に依存する。未解析の出力の同期的な解析には非公開の `flushSyncAttempt` を使うため、更新時に確認が要る
- `go test` の実行に Bun と `bun install` が必要になる
- ターミナルに表示された URL はリンクにならない。リンクになるのは OSC 8 のハイパーリンクだけである

### Neutral

- DECSC で保存されたカーソルは Formatter が出力しないため、スナップショットでは復元されない
