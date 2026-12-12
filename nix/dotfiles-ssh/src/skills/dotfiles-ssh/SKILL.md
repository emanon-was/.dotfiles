---
name: dotfiles-ssh
description: dotfiles ssh askpass で認証プロファイルを管理するときや、dotfiles ssh で SSH 接続、リモートコマンド実行、sudo 代行を行うときに使う。
---

例の `<...>` は山括弧ごと実際の値に置き換える。

# 認証プロファイルを管理する

- 稼働確認には `dotfiles ssh askpass list` を使う。同じ Linux UID とネットワーク名前空間のデーモンが対象。保管先を読めない環境では無効なプロファイルが表示されないため、表示がなくても未登録と断定しない。
- 新規登録は `dotfiles ssh askpass add <profile>`、有効化は `dotfiles ssh askpass enable <profile>` を本人の端末で行ってもらう。秘密鍵や保管庫を直接読まず、パスワードやパスフレーズをチャットで求めない。
- 有効化するとプロファイルごとに内部デーモン `askpassd` が自動起動する。既定の有効期間はサスペンドを含む 8 時間。必要に応じて有効化時に `--ttl 30m` などを指定する。同じ UID とネットワーク名前空間のプロセスも有効なプロファイルを利用できる。
- `dotfiles ssh askpass disable <profile>` または期限切れで対象のデーモンと接続中のローカル SSH が終了する。登録ファイルは残る。リモートジョブの停止は保証されない。全プロファイルの無効化を依頼された場合だけ、有効化した環境で `dotfiles ssh askpass disable --all` を使う。

# 認証プロファイルで接続する

1. 接続先と実行内容が依頼の範囲内か確認する。公開鍵認証が失敗すると接続先にパスワードが送られ得るため、信頼できるホストに限る。ホスト鍵の不一致では接続を止める。未知の鍵を自動承認したり、known_hosts を書き換えたりしない。
2. `dotfiles ssh askpass list` で対象が `enabled` か確認する。`disabled` なら本人に端末で有効化してもらう。プロファイル名の省略や未登録名は通常の ssh に渡るため、プロファイル名を推測しない。
3. 対話接続は `dotfiles ssh <profile>@<host>`、コマンド実行は `dotfiles ssh -p <port> -l <profile> <host> uptime` の形式を使う。`<profile>` は登録名で、実ユーザー名は登録内容から決まる。`-l` と `<profile>@<host>` は併用しない。オプション解析は `--` またはコマンド名で終わる。
4. 許可された単一の非対話コマンドに sudo が必要な場合は `dotfiles ssh --sudo <profile>@<host> journalctl -u nginx -n 20` の形式を使う。パイプ、リダイレクト、標準入力、詳細ログとの併用や対話中の sudo には対応しない。

無効化や期限切れで接続が切れてもリモート処理が続く場合がある。変更を伴う操作は結果を確認してから再実行を判断する。
