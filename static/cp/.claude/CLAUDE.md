# グローバル指示

Codex と共通のグローバル指示を読み込む。

@~/.codex/AGENTS.md

## Claude Code 固有の指示

共通の指示と食い違う場合は、この節を優先する。

### 共通 flake

- AI エージェント用の共通 flake は `~/.claude/env/flake.nix` とし、Codex の共通 flake とは独立して管理する。認証情報などが Nix ストアへコピーされないよう、`~/.claude` 直下には flake を置かない。
- 共通 flake のツール一覧は `packages.default` と `devShells.default` で共有する。`claude` の alias は起動時に `packages.default` を `${XDG_STATE_HOME:-$HOME/.local/state}/claude-env` へビルドし、その `bin` を PATH に追加する。
- 共通 flake にツールを追加したら、`nix build "$HOME/.claude/env" -o "${XDG_STATE_HOME:-$HOME/.local/state}/claude-env"` を実行する。PATH の項目は変わらないため、次のコマンドから追加したツールを使える。ユーザーに再起動を求めない。
- 共通 flake に宣言済みのツールが PATH にない場合は、上のリンクを更新してから使う。

### プロジェクトの作業規範

- 作業規範は Codex と共有するため、ルートの `AGENTS.md` を正とする。
- ルートに `CLAUDE.md` がない場合は、`@AGENTS.md` を読み込む記述だけの `CLAUDE.md` を、作成してよいかユーザーに確認してから作成する。既存の `CLAUDE.md` が `AGENTS.md` を読み込んでいなければ、`@AGENTS.md` の追加を提案する。
- プロジェクト外では `CLAUDE.md` を作成しない。
