{ lib
, stdenvNoCC
, fetchurl
, autoPatchelfHook
, makeShellWrapper
, alsa-lib
, bubblewrap
, procps
, ripgrep
, socat
, versionCheckHook
, writableTmpDirAsHomeHook
}:

let
  isLinux = stdenvNoCC.hostPlatform.isLinux;
  sources = lib.importJSON ./sources.json;
  platformPackages = sources.platforms;
  platform = platformPackages.${stdenvNoCC.hostPlatform.system};
  package = "claude-code-${platform.suffix}";
  tools = [ procps ripgrep ] ++ lib.optionals isLinux [ bubblewrap socat ];
in
stdenvNoCC.mkDerivation rec {
  pname = "claude-code";
  inherit (sources) version;

  src = fetchurl {
    url = "https://registry.npmjs.org/@anthropic-ai/${package}/-/${package}-${version}.tgz";
    inherit (platform) hash;
  };

  nativeBuildInputs = [ makeShellWrapper ] ++ lib.optionals isLinux [ autoPatchelfHook ];
  dontBuild = true;
  # Stripping removes the application embedded in the Bun executable.
  dontStrip = true;
  # libasound is loaded with dlopen. Adding it to RUNPATH also breaks the Bun executable, so use LD_LIBRARY_PATH.

  installPhase = ''
    runHook preInstall
    install -Dm755 claude "$out/bin/claude"
    wrapProgram "$out/bin/claude" \
      --set DISABLE_AUTOUPDATER 1 \
      --set DISABLE_INSTALLATION_CHECKS 1 \
      --set USE_BUILTIN_RIPGREP 0 \
      ${lib.optionalString isLinux "--prefix LD_LIBRARY_PATH : ${lib.makeLibraryPath [ alsa-lib ]}"} \
      --prefix PATH : ${lib.makeBinPath tools}
    runHook postInstall
  '';

  doInstallCheck = true;
  nativeInstallCheckInputs = [ writableTmpDirAsHomeHook versionCheckHook ];
  versionCheckKeepEnvironment = [ "HOME" ];
  versionCheckProgramArg = "--version";

  meta = {
    description = "Claude Code CLI from Anthropic's official npm distribution";
    homepage = "https://claude.com/product/claude-code";
    license = lib.licenses.unfree;
    sourceProvenance = [ lib.sourceTypes.binaryNativeCode ];
    mainProgram = "claude";
    platforms = lib.attrNames platformPackages;
  };
}
