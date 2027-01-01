#!/usr/bin/env bash
# winget.sh: the WinGet manifest of a release, which installs the desktop app.
#
# Usage: packaging/windows/winget.sh <version, as v0.6.0> <checksums.txt> <out dir>
set -euo pipefail

version=${1#v}
sums=$2 out=$3
id=momoelbn.vramless
files="https://github.com/momoElbn/vramless/releases/download/v$version"
sum() {
  local s
  s=$(awk -v f="$1" '$2 == f { print $1 }' "$sums")
  [[ $s =~ ^[0-9a-f]{64}$ ]] || { echo "winget.sh: $sums has no checksum for $1" >&2; exit 1; }
  tr '[:lower:]' '[:upper:]' <<<"$s"
}
x64=$(sum Vramless-Windows-x64-Setup.exe)
arm64=$(sum Vramless-Windows-arm64-Setup.exe)
mkdir -p "$out"

cat >"$out/$id.yaml" <<YAML
# yaml-language-server: \$schema=https://aka.ms/winget-manifest.version.1.28.0.schema.json
PackageIdentifier: $id
PackageVersion: $version
DefaultLocale: en-US
ManifestType: version
ManifestVersion: 1.28.0
YAML

cat >"$out/$id.installer.yaml" <<YAML
# yaml-language-server: \$schema=https://aka.ms/winget-manifest.installer.1.28.0.schema.json
PackageIdentifier: $id
PackageVersion: $version
InstallerType: nullsoft
Scope: user
UpgradeBehavior: install
Commands:
  - vramless
ProductCode: Vramless
ReleaseDate: $(date -u +%F)
Installers:
  - Architecture: x64
    InstallerUrl: $files/Vramless-Windows-x64-Setup.exe
    InstallerSha256: $x64
  - Architecture: arm64
    InstallerUrl: $files/Vramless-Windows-arm64-Setup.exe
    InstallerSha256: $arm64
ManifestType: installer
ManifestVersion: 1.28.0
YAML

cat >"$out/$id.locale.en-US.yaml" <<YAML
# yaml-language-server: \$schema=https://aka.ms/winget-manifest.defaultLocale.1.28.0.schema.json
PackageIdentifier: $id
PackageVersion: $version
PackageLocale: en-US
Publisher: momoElbn
PublisherUrl: https://github.com/momoElbn
PackageName: Vramless
PackageUrl: https://vramless.com
License: Apache-2.0
LicenseUrl: https://github.com/momoElbn/vramless/blob/main/LICENSE
ShortDescription: Coding agents on a scale-to-zero GPU in your own AWS account
Description: >-
  Vramless is a desktop app for coding agents that runs open models on a GPU in
  your own AWS account, and turns the GPU off when you stop. The vramless command
  does the same for opencode in your own editor or terminal.
ReleaseNotesUrl: https://github.com/momoElbn/vramless/releases/tag/v$version
Tags:
  - aws
  - coding-agent
  - gpu
  - llm
  - opencode
  - vllm
ManifestType: defaultLocale
ManifestVersion: 1.28.0
YAML
