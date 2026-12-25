{
  lib,
  stdenv,
  buildGoModule,
  stdenvNoCC,
  bun,
  fzf,
  less,
  vim,
  writableTmpDirAsHomeHook,
  libghostty-vt,
  commit ? "",
}:

let
  version = lib.pipe ../CHANGELOG.md [
    builtins.readFile
    (lib.splitString "\n")
    (map (builtins.match "## \\[v([0-9]+\\.[0-9]+\\.[0-9]+)].*"))
    (lib.findFirst (match: match != null) (throw "CHANGELOG.md has no release heading"))
    builtins.head
  ];

  src = lib.fileset.toSource {
    root = ../.;
    fileset = lib.fileset.unions [
      ../.npmrc
      ../bun.lock
      ../cmd
      ../go.mod
      ../go.sum
      ../internal
      ../package.json
      ../tsconfig.json
      ../web
    ];
  };

  nodeModules = stdenvNoCC.mkDerivation {
    pname = "kastty-node-modules";
    inherit version src;

    impureEnvVars = lib.fetchers.proxyImpureEnvVars;
    nativeBuildInputs = [
      bun
      writableTmpDirAsHomeHook
    ];

    dontConfigure = true;
    buildPhase = ''
      runHook preBuild
      export BUN_INSTALL_CACHE_DIR=$(mktemp -d)
      bun install --frozen-lockfile --production --omit=peer --ignore-scripts --no-progress
      runHook postBuild
    '';
    installPhase = ''
      runHook preInstall
      cp -R node_modules $out
      runHook postInstall
    '';
    # Fixup would patch the output and make its hash unstable.
    dontFixup = true;

    outputHash = "sha256-ueRjVYYYziLyZfp6hbacBneF3R4a6DV8jYTzV0XM3KI=";
    outputHashMode = "recursive";
  };

  web = stdenvNoCC.mkDerivation {
    pname = "kastty-web";
    inherit version src;

    nativeBuildInputs = [ bun ];

    dontConfigure = true;
    buildPhase = ''
      runHook preBuild
      ln -s ${nodeModules} node_modules
      bun web/build.ts
      runHook postBuild
    '';
    installPhase = ''
      runHook preInstall
      cp -R web/dist $out
      runHook postInstall
    '';
  };
in
buildGoModule {
  pname = "kastty";
  inherit version src;

  vendorHash = "sha256-U2xUilhExQtbvToTwLr7y4bMK1l4Bn6XO2m2SGiEgEE=";

  # GNU ld, lld and mold reject the compiler_rt.o that nixpkgs' Zig bundles into libghostty-vt.a
  # (relocations against an empty symbol); gold links it.
  preConfigure = ''
    cp -R ${web}/. web/dist
    chmod -R u+w web/dist
    export CGO_CFLAGS="-O2 -g -I${libghostty-vt.dev}/include"
    export CGO_LDFLAGS="-O2 -g ${lib.optionalString stdenv.hostPlatform.isLinux "-fuse-ld=gold"} ${libghostty-vt.dev}/lib/libghostty-vt.a"
  '';

  nativeCheckInputs = [
    bun
    fzf
    less
    vim
  ];
  preCheck = ''
    ln -s ${nodeModules} node_modules
  '';

  ldflags = [
    "-s"
    "-w"
    "-X main.version=v${version}"
    "-X main.commit=${commit}"
  ];

  passthru = { inherit libghostty-vt web; };

  meta = {
    description = "Share a terminal in the browser";
    homepage = "https://github.com/shuymn/kastty";
    license = lib.licenses.mit;
    mainProgram = "kastty";
    platforms = lib.platforms.darwin ++ lib.platforms.linux;
  };
}
