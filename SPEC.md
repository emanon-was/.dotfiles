# Dotfiles Specification

このリポジトリの現在仕様をまとめる。

- 利用手順：[README.md](./README.md) を参照する。
- 作業規範：[AGENTS.md](./AGENTS.md) を参照する。
- 未完了の作業：[TASKS.md](./TASKS.md) を参照する。
- 記録する内容：
  - 管理範囲、配置・ビルドの契約、ツール間の依存関係を記録する。
  - 単独で完結する alias、キー割り当て、表示設定などは設定ファイルを正とし、列挙しない。
  - 具体的な設定値は、他のツールとの連携に必要な場合に理由と併せて記載する。

## 管理範囲と構成

- 設定ファイルの配置と Home Manager によるパッケージ管理は、別々に適用する。
- `static/` は手で編集する設定の生成元とする。
- `generated/` は Nix で生成して commit する成果物とする。

| 場所 | 役割 |
| --- | --- |
| `static/ln/` | `$HOME` と同じ構成で置く、symlink 配置用の設定 |
| `static/cp/` | `$HOME` と同じ構成で置く、copy 配置用の設定 |
| `generated/` | ビルド済みコマンド、補完、local root 検出用 marker |
| `nix/dotfiles/` | `dotfiles` と `dotfiles configure` の dispatcher package |
| `nix/dotfiles-ssh/` | Linux 用の認証プロファイル管理と SSH 実行を提供する Home Manager package |
| `nix/dotfiles-ln/`、`nix/dotfiles-cp/` | symlink / copy 配置を行う package |
| `nix/claude/` | 公式 npm 配布物を使う Claude Code CLI package |
| `nix/codex/` | 公式 npm 配布物を使う Codex CLI package |
| `default.nix` | `generated/` の構成を定義する集約層 |
| `home.nix` | Home Manager 設定 |
| `flake.nix` | packages / checks / devShells / apps と Home Manager の出力 |
| `Makefile` | 配置・削除・ビルド・検証の入口 |
| `notes/` | Home Manager 管理対象外の個人メモ。`templates/` は project 用の参考ファイル |

## SSH 認証プロファイル（Linux）

- `dotfiles ssh askpass`、`dotfiles ssh` と `askpass add`、`askpass enable`、`askpass disable` は引数なしでヘルプを表示する。登録は既定でローカルの標準 SSH 公開鍵を検出し、`--github`、`--public-key`、`--passphrase` で方式を指定できる。有効化時の秘密鍵指定は `--private-key` とする。
- `dotfiles ssh --skill` は単独引数の場合に認証プロファイル管理と接続の共通 `SKILL.md` を標準出力に書き出す。保管庫へのアクセス、デーモンの起動、SSH 接続は行わない。
- Home Manager で`dotfiles-ssh` を PATH に配置する。dispatcher や generated/ に組み込まない。
- `~/.local/share/dotfiles/auth/store/<profile>.age` に実ユーザー名と SSH・sudo の認証情報を age の scrypt 方式または選択した SSH 公開鍵（Ed25519・RSA）で個別に暗号化する。公開鍵は登録時に GitHub またはローカルから読み、有効化時はローカルの秘密鍵を使用する。`askpass enable` でプロファイルごとに期限付きの `askpassd` を起動する。`askpass disable` または期限切れで管理下の SSH を終了し、登録ファイルは残す。
- 公開鍵の選択は Enter または `all` で表示された全鍵、番号またはカンマ区切りの番号で指定した鍵を宛先とする。重複・範囲外・不正な入力は拒否する。宛先のどれか1本に対応する秘密鍵で有効化できる。
- Linux の抽象 Unix ソケットで同一 UID を確認し、標準入出力と実行要求を渡す。有効な間は同一 UID からの操作を許可する。
- 有効化の既定 TTL は 8 時間。`--ttl` で変更できる。期限はサスペンド時間を含む `CLOCK_BOOTTIME` で管理する。デーモンの異常終了時も管理下の SSH を終了する。対話接続では端末種別とサイズ変更を伝え、クライアントで端末設定を復元する。
- `list` は有効なプロファイルに `enabled`、無効なプロファイルに `disabled` を表示する。
- `list` と `disable --all` は同じ UID・ネットワーク名前空間にある稼働中のプロファイルを `/proc/net/unix` から検出する。`list` は保管先を読める場合に登録済みのプロファイルも表示する。
- 先頭の `askpass` は管理用に予約する。同名のホストは `dotfiles ssh -- askpass` で指定する。
- `<profile>@<host>` と `-l <profile>` を解決する。プロファイルの重複指定は拒否する。対応オプションはホストの前後に混在でき、`--` またはリモートコマンドの先頭で解析を終了する。
- OpenSSH でホスト鍵を検証する。既定は `StrictHostKeyChecking=yes`。`askpass enable <profile> --accept-new` を指定したプロファイルが有効な間だけ初回鍵を共通の `~/.ssh/known_hosts` に自動登録し、`list` に表示する。登録済みの鍵の変更は拒否する。
- SSH ログインは標準鍵 `id_ed25519` と `id_rsa` による公開鍵認証を優先し、次にパスワード認証を試す。存在しない鍵は指定しない。秘密鍵ファイルがなくても `SSH_AUTH_SOCK` が設定されていれば対応する `.pub` でエージェントの鍵を選択できる。候補がなければ `IdentityFile=none` で他の鍵の自動選択を防ぐ。保管庫の復号鍵指定はログイン鍵の選択に使わない。対応引数、sudo 代行の条件と信頼範囲は [パッケージ README](nix/dotfiles-ssh/README.md) に記載する。

## 設定ファイルの配置と削除

- 配置・削除の対象：
  - 配置対象は各 tree 内の directory、file、symlink とする。
  - `make init` は `static/ln/` と `generated/` を `dotfiles-ln`、`static/cp/` を `dotfiles-cp` で `$HOME` に配置する。
  - `make clean` は `generated/`、`static/cp/`、`static/ln/` の順に管理対象を外す。
  - manifest や `$HOME/home-files` のような managed copy は作らない。
- conflict と再実行：
  - 既存 path が管理対象と異なる場合は、退避や上書きをせず conflict とする。
  - conflict がある場合、そのコマンドは filesystem を変更せず失敗する。
  - init / clean 系は、再実行しても既存の状態ファイルを空にしたり、管理対象 entry を失ったりしない。
- `--dry-run`：
  - filesystem を変更せず、実行予定の操作と conflict を表示する。

| コマンド | 動作 |
| --- | --- |
| `dotfiles-ln apply/unapply` | symlink tree を配置・削除する |
| `dotfiles-cp apply` | 未配置 file を copy し、同一内容なら保持する。異なる既存 path は conflict とする |
| `dotfiles-cp unapply` | 生成元と内容が同一の配置先 file だけを削除する。変更済み file は conflict とする |

詳細は [dotfiles-ln](./nix/dotfiles-ln/README.md) と [dotfiles-cp](./nix/dotfiles-cp/README.md) を参照する。

## Nix と Home Manager

- 入力とバージョン管理：
  - root flake は `github:NixOS/nixpkgs/nixos-unstable` を `nixos-unstable` input に宣言する。
  - Home Manager は `github:nix-community/home-manager` を input に宣言する。
  - `flake.lock` を commit して、Nixpkgs と Home Manager のリビジョンを固定する。
  - Home Manager の Nixpkgs input は dotfiles の `nixos-unstable` input に follows させ、`home.packages` は `with nixos-unstable;` で通常のパッケージの接頭辞を省略する。
  - Nixpkgs の取得元は、システムやユーザーの channel、`NIX_PATH` に依存しない。
  - lock の更新は明示的な操作で行い、生成物の再ビルドや Home Manager の適用とは分ける。
- 評価環境：
  - `builtins.currentSystem` により、実行 host 向けの packages / checks / devShells / apps を出力する。
  - cross build や pure flake としての利用は対象外とする。
  - `homeConfigurations.default` は、実環境の `USER` と `HOME` から username と home directory を決める。
  - `--impure` を前提とし、`USER` と `HOME` のどちらかが空なら評価エラーにする。
  - 仮の既定値や固定の home path は使わない。
- ビルドと適用：
  - Home Manager activation package を直接 build する場合は、`result` symlink を作らず store path を使う。
  - 副作用のある外部環境の操作は、明示的なコマンドで実行する。
  - 外部環境の操作を Home Manager activation や build check に組み込まない。
  - Home Manager の build / switch に重いネットワーク処理を混ぜない。
- direnv と GNU Screen を利用する場合は、環境の PATH にあるコマンドを使う。
- `make update-agent` は `update-claude` と `update-codex` を実行して両方の `sources.json` を更新する。
- Claude Code のパッケージ：
  - flake の `packages.<system>.claude` と Home Manager は `nix/claude/` の同じ package を使う。
  - Linux と macOS の x86_64 / aarch64 向けに Anthropic 公式 npm 配布のバイナリをバージョンとハッシュで固定し、本体の自動更新を無効にする。
  - バージョンとハッシュは `nix/claude/sources.json` に置き、`nix/claude/update.sh`（`make update-claude`）が npm registry の stable の `dist.integrity` から更新する。
  - Linux では `bubblewrap` と `socat` を実行時の PATH に含める。`make check` で実行 host 向けの `claude --version` を検証する。
- Codex のパッケージ：
  - flake の `packages.<system>.codex` と Home Manager は `nix/codex/` の同じ package を使う。
  - OpenAI 公式 npm 配布の launcher と実行 host 向けのビルド済みバイナリを、バージョンとハッシュを固定して取得する。取得済みの配布物を `npm install --offline` で Nix store 向けに配置する。
  - バージョンとハッシュは `nix/codex/sources.json` に置き、`nix/codex/update.sh`（`make update-codex`）が npm registry の latest の `dist.integrity` から更新する。
  - Linux と macOS の x86_64 / aarch64 を対象とする。`make check` で実行 host 向けの package をビルドし、`codex --version` を検証する。
  - Linux では Home Manager が `bubblewrap` も導入し、Codex がサンドボックスで使う `bwrap` をユーザーの PATH に追加する。

## dotfiles CLI

- `dotfiles` は Go 製の Cargo 風 dispatcher とする。
  - `dotfiles <name>` は同じ directory または PATH 上の `dotfiles-<name>` を実行する。
  - `dotfiles configure` は `dotfiles-configure-<command>` を呼び出す。
- shell subcommand は `static/ln/.local/bin/` に置く任意の拡張とする。
  - 個別コマンドの名前・内容・構造は repo 全体の仕様や checks に固定しない。

### Root の検出と環境変数

| Root | 判定に使う構成 |
| --- | --- |
| repository root | `flake.nix`、`home.nix`、`nix/` がある directory |
| local root | `.local/bin` と `.local/share/dotfiles` がある directory |

- executable から上位 directory を探索する。repository root より手前で local root が見つかった場合は local root を採用する。
- 検出した root を `DOTFILES_HOME` として子コマンドに渡す。
- 外部から渡された `DOTFILES_HOME` も、いずれかの root として検証する。検証に失敗した場合は子コマンドを実行せず、usage error として終了する。

## ビルドと検証

### 生成物

- `make build` は `generated/` を再生成する。
  - 生成物は直接編集しない。

| 配置先 | 内容 |
| --- | --- |
| `generated/.local/bin/` | `dotfiles`、`dotfiles-configure`、`dotfiles-ln`、`dotfiles-cp` |
| `generated/.local/share/` | bash / zsh の補完 |
| `generated/.local/share/dotfiles/.keep` | local root 検出用 marker |

- 生成時に `/nix/store` と固定 home path が成果物に残らないことを検査する。
- 成果物の置換：
  - 新しい成果物を準備してから、既存の `generated/` を置換する。
  - 置換に失敗した場合は、既存成果物を復元する。
- 成果物の権限：
  - 作業ツリーにコピーした成果物には所有者の書き込み権限を付与し、Git による更新・削除を可能にする。
  - Nix store 内の権限は変更しない。

### 開発環境と checks

- 開発環境：
  - `devShells.<current system>.default` は Go と gopls を提供する。
  - `.envrc` は `use flake . --impure` で repository root の flake を読み込む。
  - root の `go.work` は `nix/dotfiles/src`、`nix/dotfiles-ln/src`、`nix/dotfiles-cp/src` を workspace として扱う。
- `make build` と `make check` は `NIX_CACHE_HOME`（既定値は repository root の `.cache`）を `XDG_CACHE_HOME` として、Nix を `--impure` 付きで実行する。
- 検証内容：
  - `make check` は `nix flake check --impure` により `checks.<current system>.dotfiles-tests` を実行する。
  - Nix sandbox 内で3つの Go package の test、生成物の smoke check、`make build` の失敗時復元を検査する。
  - tests は Nix 環境で build / 実行し、生成済み `generated/` 上での実行を前提にしない。
- 変更後の確認：
  - 生成元を変更した場合は、先に `make build` で反映する。
  - 影響範囲に応じて `make check` を実行する。

## ツール間の連携

以下の path は、特記がなければ `static/ln/` を基準とする。

### Neovim と LazyVim

- 導入するパッケージ：
  - Neovim と LazyVim の実行に使う `neovim`、`git`、`curl`、`tree-sitter`、`gcc`、`ripgrep`、`fd`、`fzf`、`lazygit`、`shfmt`、`stylua` は Home Manager で導入する。
  - Linux ではクリップボード連携用の `wl-clipboard` と `xclip` も Home Manager で導入する。
- 設定とプラグイン：
  - Neovim と LazyVim の設定は `.config/nvim/`（repository root からは `static/ln/.config/nvim/`）に置く。
  - 初回起動時に lazy.nvim がプラグインを取得する。
- ファイルエクスプローラー（Snacks Explorer）：
  - dot ファイルと Git で無視されたファイルを初期状態で表示する。
  - ノーマルモードの `<leader>fD` は、現在のバッファーのファイルがあるディレクトリを開く。
- キャンセル操作（`Ctrl-g`）：
  - 通常の Neovim モードでは `Esc` として扱う。
  - Snacks picker では picker を閉じる。
  - Neovim のターミナル入力モードでは通常モードへ戻る。

### シェルとターミナル

- 共通設定：
  - session 環境変数は `.profile.d/*.sh` に置き、`.bashrc` / `.zshrc` から読み込む。
  - 共通設定の `.profile.d/env.sh` は PATH entry を重複させない。
  - `.profile.d/env.sh` は `EDITOR=nvim`、`VISUAL=nvim`、`SUDO_EDITOR=nvim` を設定し、これらを参照するツールの外部エディタを Neovim に揃える。
  - `.profile.d/env.sh` は `AGE_PQC_WARNINGS=SILENCE_I_KNOW_ITS_NOT_SAFE` を設定し、SSH 鍵など耐量子でない recipient を使う age / passage の警告を出さない。
  - bash / zsh の共通 alias は `.config/shell/aliases.sh` に集約する。
- bash：
  - login shell は `.bash_profile` から `.bashrc` を読み込む。
  - `.bashrc` の `set -o emacs` で Emacs キーバインドに固定する。
  - `generated/` から配置する補完を使うため、`~/.local/share/bash-completion/completions` を読み込む。
- zsh：
  - login shell は `.zprofile` のあと `.zshrc` を読み込む。
  - `.zshrc` の `bindkey -e` で Emacs キーバインドに固定し、`EDITOR` / `VISUAL` が Neovim でも `Ctrl-r` で履歴検索できるようにする。
  - `compinit` 前に `~/.local/share/zsh/site-functions` を `fpath` に追加する。
- direnv：
  - `.config/direnv/direnvrc` は `use flake` / `use nix` の前後で元の `$SHELL` を保持し、他の開発環境変数は通常どおり取り込む。
  - nix-direnv と併用する場合は、その読み込み後にこの設定を読み込む。
- Herdr：
  - `.config/herdr/config.toml` は `sidebar_start_collapsed = true` と `sidebar_collapsed_mode = "compact"` で、起動時にサイドバーを細いバーへ畳む。
  - `tab_bar_position = "top"` でタブを画面上に配置する。`tab_bar_right` はズーム状態と `HERDR_ACTIVE_TAB_ID` / `HERDR_ACTIVE_PANE_ID` を表示し、ID は1秒間隔で更新する。
  - `pane_borders = "always"` で単一ペインにも枠を表示し、`show_agent_labels_on_pane_borders = true` で手動名がないペインにエージェント名を表示する。`status_indicators = "dots"` でエージェントの状態を色付きの点で区別する。
  - `prefix+shift+q` のカスタム shell コマンドで `"$HERDR_BIN_PATH" server stop` を実行し、サーバーと全 pane のプロセスを終了する。通常の `prefix+q` はデタッチとして保持する。
- Zellij：
  - `.config/zellij/config.kdl` の `scrollback_editor "nvim"` で Neovim を明示指定する。

### Codex の管理対象

この節の path は repository root を基準とする。

| 対象 | 生成元・管理範囲 |
| --- | --- |
| グローバル指示 | `static/cp/.codex/AGENTS.md` |
| 共通の Nix 開発環境の雛形 | Codex 用は `static/cp/.codex/env/flake.nix`、Claude Code 用は `static/cp/.claude/env/flake.nix` |
| ユーザー共通の Skill | Codex 用は `static/cp/.agents/skills/`、Claude Code 用は `static/cp/.claude/skills/`。Codex は symlink の Skill を読まないため、通常 file として配置する |
| 外部ツールの実行許可 | `static/cp/.codex/rules/external-tools.rules` |
| Claude Code のグローバル指示 | `static/cp/.claude/CLAUDE.md`。`~/.codex/AGENTS.md` を import して Codex と同じ指示を使い、Claude Code 固有の指示（共通 flake、`CLAUDE.md` の作成）だけを追記する |

- 管理範囲：
  - 個別の Skill や許可コマンドは、各設定ファイルで管理する。
  - 公式の Skill があるツールはそれを使う。herdr の Skill は、flake で固定した herdr の `herdr --skill` の出力を `make update-skills` で Codex 用と Claude Code 用に書き出す。
  - 公式の Skill がない Zellij は repo の Skill を使い、Claude Code 用は `make update-skills` で `.agents` の内容に揃える。
  - Codex 用の `flake.lock`、認証情報、履歴、セッション、キャッシュは管理対象に含めない。
  - 端末ごとの承認で Codex が追記する `rules/default.rules` は管理対象に含めない。共通の許可は `external-tools.rules` に置く。
  - Claude Code の `~/.claude/settings.json`（permissions を含む）は、hook など端末固有の内容を含むため管理対象に含めない。
- 変更作業と言語：
  - 作業用のスクリプトは bash と Python 3 を基本とし、Node.js などはプロジェクトの言語である場合、その言語でしか実現できない場合、ユーザーが指定した場合に使う。
  - 回答は日本語で行う。承認が必要な変更は、適用と反映確認のコマンド全文と影響を示して 1 回の承認で行い、対話式エディタを前提とするコマンドは使わない。
- 端末マルチプレクサを操作する場合の端末環境：
  - グローバル指示には特定のツール名を書かず、端末マルチプレクサ一般の挙動として記載する。ツール固有の手順は各ツールの skill に任せる（herdr は組み込みの `herdr --skill`、Zellij は `static/cp/.agents/skills/zellij/`）。
  - 操作する前に、ツールが設定する環境変数と実際の状態を照合して所属を確認し、内側、外側、判定不能を区別して報告する。
  - 確認とワークスペース・タブ・ペインの新規作成は行ってよく、ペインでのコマンド実行はユーザーが明示的に依頼した場合だけ行う。
  - パスワードなどの入力は新しいタブまたはペインでユーザーに直接入力してもらい、作業用に開いたものは用が済んだら閉じる。
- サブエージェントと並列作業：
  - 待ち時間の短縮を優先し、独立した作業は並列に進める。委任によるコストの増加は作業全体でおよそ 1.2 倍以内に抑え、待つだけの処理はバックグラウンド実行、まとまった独立作業はサブエージェントに分ける。
  - Codex は指示ファイルに委任の指示がある場合に自発的にサブエージェントを使うため、許可ではなく方針として記載する。
  - 新しく起動するサブエージェントへの依頼には共通の前置きを付け、再委任と端末マルチプレクサの操作をさせない。
- Codex と Claude Code の相互連携：
  - ユーザーが明示的に依頼した場合だけ、`codex exec` / `codex review` / `claude -p` の非対話モードで一問一答として相手を呼び出し、読み取りの作業だけを依頼する。
- 作業環境：
  - `static/cp/.codex/env/flake.nix` はコピー元の雛形とする。実際のツール宣言は `$CODEX_HOME/env/flake.nix`（未設定なら `~/.codex/env/flake.nix`）に追加する。認証情報などが Nix ストアへコピーされないよう、`$CODEX_HOME` 直下には flake を置かない。
  - 雛形はツールを宣言しない空の `packages.default` と `devShells.default` を保持する。`codex` alias は `packages.default` を `${XDG_STATE_HOME:-$HOME/.local/state}/codex-env` へ `nix build -o` し、そのリンクの `bin` を PATH に追加して `codex --no-daemon` を起動する。sandbox 内では Nix daemon に接続できないため、リンクの更新は sandbox 外で行う。
  - `static/cp/.claude/env/flake.nix` はコピー元の雛形とし、ツールを宣言しない空の `packages.default` と `devShells.default` を保持する。実際のツール宣言は `~/.claude/env/flake.nix` に追加する。`claude` alias は `packages.default` を `${XDG_STATE_HOME:-$HOME/.local/state}/claude-env` へ `nix build -o` し、そのリンクの `bin` を PATH に追加して起動する。リンクの向き先を更新すれば、起動中のセッションでも追加したツールを使える。
  - 作業ツールは Codex の共通開発環境で管理する。
  - ツールの宣言先は用途で決める。プロジェクト自体のビルド、実行、テスト、整形、開発に必要なツールはプロジェクトの flake に、AI の作業用ツールは Codex 共通の flake に宣言する。両方で必要なツールは双方に宣言してよい。
  - プロジェクトの `.envrc` はプロジェクトの flake を読み込み、AI の作業用ツールのために共通 flake へ切り替えない。
  - 作業環境の作成ルールは、`/etc/nixos` 以下を例外とする。
  - システム設定への作業用 flake・direnv 設定の追加を避ける。
