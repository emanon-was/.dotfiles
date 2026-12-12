{
  description = "Global Claude Code working environment";

  inputs.nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";

  outputs = { nixpkgs, ... }:
    let
      supportedSystems = [
        "aarch64-linux"
        "x86_64-linux"
      ];
      forAllSystems = nixpkgs.lib.genAttrs supportedSystems;
      toolsFor = pkgs: [ ];
    in
    {
      # claude alias が起動時にビルドし、リンクの bin を PATH へ追加する。PATH 以外の環境変数は変えない。
      packages = forAllSystems (
        system:
        let
          pkgs = import nixpkgs { inherit system; };
        in
        {
          default = pkgs.buildEnv {
            name = "claude-agent-tools";
            paths = toolsFor pkgs;
            pathsToLink = [ "/bin" ];
          };
        }
      );

      devShells = forAllSystems (
        system:
        let
          pkgs = import nixpkgs { inherit system; };
        in
        {
          default = pkgs.mkShell {
            packages = toolsFor pkgs;
          };
        }
      );
    };
}
