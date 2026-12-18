{
  lib,
  stdenv,
  stdenvNoCC,
  fetchurl,
  autoPatchelfHook,
  versionCheckHook,
}:
let
  # The vercel npm package launches one of these native packages on our platforms.
  inherit (stdenv.hostPlatform) system;
  target =
    {
      aarch64-darwin = "darwin-arm64";
      x86_64-darwin = "darwin-x64";
      aarch64-linux = "linux-arm64";
      x86_64-linux = "linux-x64";
    }
    .${system};
  hashes = {
    darwin-arm64 = "sha512-vMyrY3oaeFOCaX4/cD8x1wAk3tZlJhaO8/m5raEfOCN4nYaMws/Qy9h5c2iDtrxIM1mhKiPCUie+liHIAoIOow==";
    darwin-x64 = "sha512-KFyvGZEisQeQKyADYkA+EnF5QQAxO+i9VPpnnDvArroQwNE2jw8R9ksrs03VHWOsKdfugRVDaruk+/yaHmqslg==";
    linux-arm64 = "sha512-HfKIhHzgIgw2o4w5eHC8qq36fyJg4VJCwfsBikaeenDSdEZuX3qJNWzDl+wamEHvYqeZg6BOy3TKTsbLvVw5dA==";
    linux-x64 = "sha512-O2UpbCzcEO2ehbUe+3lCzysd3C8IH7xytRVCFnZ3tkekZufQJbvnE5m0VuAZ4UKoIaTWQ1nPWPC3H7HiMObsqA==";
  };
in
stdenvNoCC.mkDerivation (finalAttrs: {
  pname = "vercel";
  version = "69.5.0";

  src = fetchurl {
    url = "https://registry.npmjs.org/@vercel/vc-native-${target}/-/vc-native-${target}-${finalAttrs.version}.tgz";
    hash = hashes.${target};
  };

  nativeBuildInputs = lib.optionals stdenv.hostPlatform.isLinux [ autoPatchelfHook ];
  buildInputs = lib.optionals stdenv.hostPlatform.isLinux [ stdenv.cc.cc.lib ];
  dontStrip = true;

  installPhase = ''
    runHook preInstall
    install -Dm755 bin/vercel "$out/bin/vercel"
    ln -s vercel "$out/bin/vc"
    runHook postInstall
  '';

  nativeInstallCheckInputs = [ versionCheckHook ];
  doInstallCheck = true;
  versionCheckProgramArg = "--version";
  # The hook clears the environment. Keep OpenSSL off the Darwin sandbox's
  # /System/Library/OpenSSL path and disable telemetry during the check.
  versionCheckKeepEnvironment = [
    "OPENSSL_CONF"
    "VERCEL_TELEMETRY_DISABLED"
  ];
  env.OPENSSL_CONF = "/dev/null";
  env.VERCEL_TELEMETRY_DISABLED = "1";

  meta = {
    description = "Vercel CLI";
    homepage = "https://vercel.com/docs/cli";
    license = lib.licenses.asl20;
    mainProgram = "vercel";
    platforms = [
      "aarch64-darwin"
      "x86_64-darwin"
      "aarch64-linux"
      "x86_64-linux"
    ];
  };
})
