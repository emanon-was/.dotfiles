{ lib
, stdenvNoCC
, fetchurl
, nodejs
, glibc
, jq
, makeWrapper
, patchelf
, installShellFiles
, versionCheckHook
}:

let
  sources = lib.importJSON ./sources.json;
  inherit (sources) version;
  platformPackages = sources.platforms;
  platform = platformPackages.${stdenvNoCC.hostPlatform.system};
  isLinux = stdenvNoCC.hostPlatform.isLinux;
  voiceDir = "lib/codex/node_modules/@openai/codex-${platform.suffix}/vendor/${stdenvNoCC.hostPlatform.parsed.cpu.name}-unknown-linux-musl/codex-resources/voice";
  releaseUrl = "https://registry.npmjs.org/@openai/codex/-/codex-${version}";
  launcher = fetchurl {
    url = "${releaseUrl}.tgz";
    hash = sources.launcherHash;
  };
  binary = fetchurl {
    url = "${releaseUrl}-${platform.suffix}.tgz";
    inherit (platform) hash;
  };
in
stdenvNoCC.mkDerivation {
  pname = "codex";
  inherit version;

  nativeBuildInputs = [ nodejs makeWrapper installShellFiles ] ++ lib.optionals isLinux [ jq patchelf ];
  dontUnpack = true;
  dontBuild = true;
  dontStrip = true;
  dontPatchELF = true;

  installPhase = ''
    runHook preInstall

    export HOME="$TMPDIR"
    # Install the platform package under the alias used by the upstream launcher.
    cat > package.json <<'EOF'
    ${builtins.toJSON {
      private = true;
      dependencies = {
        "@openai/codex" = "file:${launcher}";
        "@openai/codex-${platform.suffix}" = "file:${binary}";
      };
    }}
    EOF
    npm install --offline --ignore-scripts --omit=optional --no-package-lock --no-audit --no-fund

    mkdir -p "$out/lib/codex/node_modules"
    mv node_modules/@openai "$out/lib/codex/node_modules/"
    makeWrapper ${lib.getExe nodejs} "$out/bin/codex" \
      --add-flags "$out/lib/codex/node_modules/@openai/codex/bin/codex.js"

    installShellCompletion --cmd codex \
      --bash <("$out/bin/codex" completion bash) \
      --fish <("$out/bin/codex" completion fish) \
      --zsh <("$out/bin/codex" completion zsh)

    runHook postInstall
  '';

  postInstall = lib.optionalString isLinux ''
    # Keep the bundled voice libraries intact and use the Nix glibc loader for the helper.
    voiceDir="$out/${voiceDir}"
    voiceHost="$voiceDir/bin/codex-voice-host"
    interpreter=$(patchelf --print-interpreter "$voiceHost")
    patchelf --set-interpreter "${lib.getLib glibc}/lib/''${interpreter##*/}" "$voiceHost"
    digest=$(sha256sum "$voiceHost")
    jq --arg hash "''${digest%% *}" \
      '.sha256["codex-resources/voice/bin/codex-voice-host"] = $hash' \
      "$voiceDir/manifest.json" > voice-manifest.json
    mv voice-manifest.json "$voiceDir/manifest.json"
  '';

  doInstallCheck = true;
  nativeInstallCheckInputs = [ versionCheckHook ];
  postInstallCheck = lib.optionalString isLinux ''
    "$out/${voiceDir}/bin/codex-voice-host" --build-commit
  '';

  meta = {
    description = "OpenAI Codex CLI from the official npm distribution";
    homepage = "https://github.com/openai/codex";
    license = lib.licenses.asl20;
    sourceProvenance = [ lib.sourceTypes.binaryNativeCode ];
    mainProgram = "codex";
    platforms = lib.attrNames platformPackages;
  };
}
