# dotfiles ssh

Linux 用の認証グループを管理する。Home Manager でdotfiles-ssh パッケージを導入する。
passage や age CLI は不要。

## 使い方

従来の `dotfiles auth` は `dotfiles ssh askpass` に移行した。`add` は同名、`unlock` は `auth`、`status` は `list`、`lock` は `remove` に変わった。再登録は不要。

`auth` はグループごとに内部デーモン `askpassd` を起動する。`remove` はセッションを終了し、暗号化した登録ファイルは残す。`askpass` というホストには `dotfiles ssh -- askpass` で接続する。

AI エージェント向けの手順は `dotfiles ssh --skill` で認証グループ管理、接続、sudo をまとめて Markdown として表示できる。表示には登録や解除は不要。

本人の端末で登録と解除を行う。グループ名は接続先に送られない。`dotfiles ssh askpass` と `dotfiles ssh` は引数なしでヘルプを表示する。`askpass add`、`askpass auth`、`askpass remove` もグループ名やオプションなしで使い方を確認できる。

```sh
dotfiles ssh askpass add ad
dotfiles ssh askpass auth ad
dotfiles ssh askpass list
```

上の例では `~/.ssh/id_ed25519.pub` と `~/.ssh/id_rsa.pub` を探す。鍵が見つからない場合は登録せず、指定方法を表示する。

登録時は実ユーザー名、SSH パスワード、sudo パスワードを順に入力する。sudo パスワード欄を空にすると SSH と同じ値を使う。既存グループは上書きしない。

### 暗号化方式を指定する場合

```sh
dotfiles ssh askpass add ad --github GITHUB_USER
# またはローカルの公開鍵を選ぶ
dotfiles ssh askpass add ad --public-key ~/.ssh/id_ed25519.pub
# グループ専用のパスフレーズを使う
dotfiles ssh askpass add ad --passphrase
```

GitHub から取得するのは登録時の公開鍵一覧のみ。`--passphrase` では登録時にパスフレーズを2回入力する。従来のパスフレーズ形式も解除時に自動判別する。

公開鍵を使う場合は、表示された Ed25519・RSA のフィンガープリントを照合してから選択する。GitHub、ローカルの鍵ファイル、標準鍵の自動検出で共通の操作になる。

| 入力 | 暗号化に使う公開鍵 |
| --- | --- |
| Enter または `all` | 表示されたすべての鍵 |
| `1` | 1番のみ |
| `1,3` | 1番と3番 |

**選択した鍵のうち、どれか1本に対応する秘密鍵だけで解除できる。** 全選択する前に、すべての鍵を信頼できることを確認する。既存グループの宛先は自動では変わらない。

```sh
dotfiles ssh askpass auth ad --ttl 8h
# 標準以外の鍵を使う場合
dotfiles ssh askpass auth ad --private-key ~/.ssh/work_key --ttl 8h
```

解除はオフラインで行い、既定で `~/.ssh/id_ed25519`、`~/.ssh/id_rsa` の順に試す。対応する OpenSSH 秘密鍵が暗号化されている場合だけ端末でパスフレーズを求める。復号に使った秘密鍵やパスフレーズはデーモンに渡さない。`--private-key` は保管庫の復号専用。

**パスフレーズなしの秘密鍵と暗号化ファイルを両方読めるプロセスは、ロック中でも直接復号できる。** GitHub から鍵を削除しても暗号化済みファイルには反映されない。鍵を交換する前に新しい鍵で別グループに登録し、解除を確認する。

### 接続

既定では未登録のホスト鍵を拒否する。接続先のホスト鍵を信頼できる経路で確認し、OpenSSH の known_hosts に登録しておく。グループにはホスト一覧を持たせない。

初回接続時のホスト鍵を自動登録するには、本人の端末で解除時に `--accept-new` を指定する。

```sh
dotfiles ssh askpass auth ad --accept-new
dotfiles ssh askpass list
dotfiles ssh ad@server01
```

この解除中は `list` に `(accept-new)` が表示される。`dotfiles ssh` 側から設定を変更することはできない。ロックまたは期限切れで自動登録の許可は終了する。登録した鍵は共通の `~/.ssh/known_hosts` に残り、他グループや通常の SSH でも使われる。どちらのモードも登録済みの鍵が変わった場合は拒否する。

**初回接続では相手の正当性を確認できない。** 解除中に別のプロセスが未登録の接続先を指定した場合も自動登録され、認証情報が相手に渡り得る。接続先を信頼できる環境でのみ有効にする。

```sh
dotfiles ssh ad@server01
dotfiles ssh -l ad -p 2222 server02 uptime
dotfiles ssh -p 2222 server02 -l ad ls -l
dotfiles ssh -o HostKeyAlgorithms=+ssh-rsa ad@legacy uptime
dotfiles ssh ad@server01 'sudo systemctl status nginx'
dotfiles ssh --sudo ad@server01 journalctl -u nginx -n 100
dotfiles ssh askpass remove ad
dotfiles ssh askpass remove --all
```

- TTL は既定で 8h。`dotfiles ssh askpass auth ad --ttl 12h` のように変更できる。Linux のサスペンド時間も含む。スリープ中に期限を迎えた場合は復帰時に失効する。
- ロック・期限切れ時は対象グループのローカル SSH に終了を要求し、1 秒後も残っていれば強制終了する。デーモンが異常終了した場合も SSH は終了する。リモートに残るジョブの停止は保証しない。
- 対話接続時は接続元の `TERM` と端末サイズの変更を SSH に伝える。クライアントは終了時に接続前の端末設定を復元する。
- ユーザー指定がない場合や未登録のユーザーは通常の ssh に渡す。登録済みでロック中なら失敗する。sudo の代行には解除済みグループが必要。
- 接続先の前後に `-l`、`-p`、`-4`、`-6`、`-T`、`-t`、`-v`、`-q` と複数の `-o 名前=値` を混在させて指定できる。オプションの解析は `--` またはリモートコマンドの先頭で終了する。上の例では `-l ad` が認証グループを指定し、最後の `-l` は `ls` に渡る。`グループ@ホスト` と `-l` の併用や `-l` の重複はエラーになる。
- `-o` に対応する名前は HostKeyAlgorithms、PubkeyAcceptedAlgorithms、KexAlgorithms、Ciphers、MACs、ConnectTimeout、ServerAliveInterval、ServerAliveCountMax。古い署名方式の追加は必要な接続に限定する。
- グループ接続では OpenSSH が解除したユーザーの `~/.ssh/id_ed25519` と `~/.ssh/id_rsa` で公開鍵認証を優先する。ログインが完了しなければ、サーバーが許可する場合に登録済みの SSH パスワードを試す。公開鍵だけでログインできても sudo の認証は別に行う。
- パスフレーズ付きのログイン鍵は解除前に ssh-agent に読み込んでおく。解除時の `SSH_AUTH_SOCK` を使い、対象の標準鍵だけを許可する。接続先への agent 転送は無効。ログイン鍵のパスフレーズは自動入力しない。ssh_config、踏み台、接続共有には対応しない。
- sudo は行頭の `sudo ` または `--sudo` で指定する単一の非対話コマンド用。パイプ、リダイレクト、引用符を含む複雑なシェル式、標準入力を必要とする処理、詳細ログと併用できない。TTY は無効。sudo が指定プロンプトを標準エラーに出した場合だけ 60 秒以内に一度応答する。対話シェルで後から入力した sudo は対象外。

## 信頼範囲

エージェントの設定は各端末で既存設定にマージする。Codex は権限プロファイルの filesystem で `~/.ssh` と `~/.local/share/dotfiles/auth` の絶対パスを deny にする。Claude Code は両ディレクトリの `permissions.deny` の Read ルールと `sandbox.filesystem.denyRead` を設定し、sandbox を有効にする。sandbox 外での実行はこの制限の対象外になり得る。

`list` と `remove --all` は `/proc/net/unix` から同じ UID・ネットワーク名前空間のデーモンを探す。保管先が読めなくても、暗号化ファイルを移動しても、稼働中のグループは対象になる。`list` は保管先が読めるときにロック中のグループも表示する。別のネットワーク名前空間のデーモンには届かないため、一括ロックは解除した環境で実行する。

デーモンの実行自体が一時停止している間は、ロックや期限切れの処理も進まない。デーモンにシグナルを送れるプロセスとの隔離は別途必要になる。

同じ Linux UID とネットワーク名前空間のプロセスは、解除済みグループを使って任意のコマンドを実行できる。グループ別の接続先制限はない。sudoers が許す権限も使える。パスワードを返すクライアント API はないが、同一ユーザーの悪意あるコードからの完全な隔離は提供しない。

**接続先と known_hosts の管理者を信頼できる場合だけ使う。** ホスト鍵を検証しても、その相手には認証時にパスワードが届く。AI が known_hosts やリモートのログイン環境を書き換えられる場合も認証情報の漏洩につながる。AI からの強い隔離が必要な環境では、このまま実運用しない。

## 検証

リポジトリのルートで `make check` を実行する。ローカルの一時 SSH サーバーとダミー認証情報で初回ホスト鍵の保存、変更時の拒否、公開鍵優先とパスワードへの切り替え、終了コード、接続中のロックと期限切れを検査する。擬似端末でサイズ変更、デーモン強制終了時の切断と端末復元も検査する。sudo のプロンプトは模擬する。
