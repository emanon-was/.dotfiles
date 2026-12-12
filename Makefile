.PHONY: init clean build check update-agent update-claude update-codex update-skills

NIX_CACHE_HOME ?= $(CURDIR)/.cache

# static/ln と generated/ を symlink、static/cp を copy で $HOME へ展開する。
init:
	./generated/.local/bin/dotfiles-ln apply --src static/ln --dest "$(HOME)"
	./generated/.local/bin/dotfiles-cp apply --src static/cp --dest "$(HOME)"
	./generated/.local/bin/dotfiles-ln apply --src generated --dest "$(HOME)"

# static/ と generated/ で展開した file と symlink を外す。
clean:
	./generated/.local/bin/dotfiles-ln unapply --src generated --dest "$(HOME)"
	./generated/.local/bin/dotfiles-cp unapply --src static/cp --dest "$(HOME)"
	./generated/.local/bin/dotfiles-ln unapply --src static/ln --dest "$(HOME)"

# 主要な非破壊チェックをまとめて実行する。
check:
	mkdir -p "$(NIX_CACHE_HOME)/nix"
	XDG_CACHE_HOME="$(NIX_CACHE_HOME)" nix flake check --impure

# nix/<package>/sources.json を npm 配布物に合わせる（claude は stable、codex は latest）。
update-agent: update-claude update-codex

update-claude:
	./nix/claude/update.sh

update-codex:
	./nix/codex/update.sh

# flake で固定した herdr の公式 skill を static/cp へ書き出し、Claude Code 用の zellij skill を .agents の内容に揃える。
# Codex は symlink の skill を読まないため、static/cp で通常 file として配置する。
update-skills:
	@set -e; \
	mkdir -p "$(NIX_CACHE_HOME)/nix"; \
	herdr="$$(XDG_CACHE_HOME="$(NIX_CACHE_HOME)" nix build --impure --inputs-from . nixos-unstable#herdr --no-link --print-out-paths)/bin/herdr"; \
	for dir in static/cp/.agents/skills/herdr static/cp/.claude/skills/herdr; do \
		mkdir -p "$$dir"; \
		"$$herdr" --skill >"$$dir/SKILL.md.tmp"; \
		mv "$$dir/SKILL.md.tmp" "$$dir/SKILL.md"; \
	done; \
	mkdir -p static/cp/.claude/skills/zellij; \
	cp static/cp/.agents/skills/zellij/SKILL.md static/cp/.claude/skills/zellij/SKILL.md

# generated/ を Nix build の成果物で再生成する。
build:
	@set -e; \
	mkdir -p "$(NIX_CACHE_HOME)/nix"; \
	out="$$(XDG_CACHE_HOME="$(NIX_CACHE_HOME)" nix build --impure .#dotfiles-generated --no-link --print-out-paths)"; \
	tmp_generated=".generated.tmp.$$$$"; \
	old_generated=".generated.old.$$$$"; \
	rm -rf "$$tmp_generated" "$$old_generated"; \
	trap 'rm -rf "$$tmp_generated"; if [ -e "$$old_generated" ] && [ ! -e generated ]; then mv "$$old_generated" generated; fi' EXIT; \
	cp -R "$$out" "$$tmp_generated"; \
	chmod -R u+w "$$tmp_generated"; \
	if [ -e generated ]; then mv generated "$$old_generated"; fi; \
	mv "$$tmp_generated" generated; \
	if [ -e "$$old_generated" ]; then chmod -R u+w "$$old_generated"; rm -rf "$$old_generated"; fi; \
	trap - EXIT
