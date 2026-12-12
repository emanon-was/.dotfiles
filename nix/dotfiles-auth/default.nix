{ buildGoModule, openssh, lib }:

buildGoModule {
  pname = "dotfiles-auth";
  version = "0";
  src = ./src;
  nativeCheckInputs = [ openssh ];
  vendorHash = "sha256-ZdxAabhgbfJJq9h3qtKLWGLCjdzaJMMEEagWimNMzzE=";
  ldflags = [ "-s" "-w" "-X main.sshPath=${openssh}/bin/ssh" ];
  postInstall = ''
    ln -s dotfiles-auth "$out/bin/dotfiles-ssh"
  '';
  meta.platforms = lib.platforms.linux;
}
