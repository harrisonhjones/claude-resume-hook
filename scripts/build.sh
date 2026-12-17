#!/bin/sh
# Builds the release binaries into OUT_DIR:
#   claude-resume-hook-<os>-<arch>[.exe]  Linux and Windows, amd64 and arm64
#   checksums.txt                         their SHA-256
# Static (CGO_ENABLED=0), stripped and path-free, like install.ps1. macOS isn't
# built: the hook has no process-table code for it (proc_linux.go,
# proc_windows.go).
# Usage: scripts/build.sh <out-dir>
set -eu
out="$1"
name=claude-resume-hook
mkdir -p "$out"
for target in linux/amd64 linux/arm64 windows/amd64 windows/arm64; do
  os="${target%/*}"
  arch="${target#*/}"
  ext=""
  [ "$os" = windows ] && ext=.exe
  bin="$name-$os-$arch$ext"
  echo "building $bin"
  CGO_ENABLED=0 GOOS="$os" GOARCH="$arch" go build -trimpath -ldflags '-s -w' -o "$out/$bin" .
done
(cd "$out" && sha256sum "$name"-* > checksums.txt && cat checksums.txt)
