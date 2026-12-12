{ username, homeDirectory, nixos-unstable, claudePackage, codexPackage, dotfilesAuthPackage, ... }:

{
  # この seed は最小限に保つ。package は Home Manager、file はこの repo の profile 生成で管理する。
  home = {
    inherit username homeDirectory;
    stateVersion = "26.05";

    packages = with nixos-unstable; [
      # build tools
      gnumake

      # password manager
      passage

      # terminal multiplexers
      tmux
      zellij
      herdr

      # AI coding tools
      claudePackage
      codexPackage
    ] ++ lib.optional stdenv.hostPlatform.isLinux bubblewrap
    ++ [
      # Neovim and LazyVim
      neovim
      git
      curl
      tree-sitter
      gcc
      ripgrep
      fd
      fzf
      lazygit
      shfmt
      stylua
    ] ++ lib.optionals stdenv.hostPlatform.isLinux [
      dotfilesAuthPackage
      # clipboard providers for Neovim
      wl-clipboard
      xclip
    ];
  };

  programs.home-manager.enable = true;
}
