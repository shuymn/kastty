#!/usr/bin/env bash
set -euo pipefail

GHOSTTY_COMMIT=f54340ad77814fe319d136e5e915d6a48de8dd23
ZIG=${ZIG:-zig}

target=${1:-native}
root=$(cd "$(dirname "$0")/.." && pwd)
cache="$root/.cache"
prefix="$cache/libghostty-vt/$GHOSTTY_COMMIT/$target"

lib="$prefix/lib/libghostty-vt.a"

if [[ ! -f "$lib" ]]; then
  mkdir -p "$cache"
  lock="$cache/libghostty-vt.lock"
  until mkdir "$lock" 2>/dev/null; do
    if [[ -z "${waiting:-}" ]]; then
      echo "Waiting for another libghostty-vt build; remove $lock if none is running." >&2
      waiting=1
    fi
    sleep 1
  done
  tmpsrc="" tmp=""
  trap 'rm -rf "$lock" ${tmpsrc:+"$tmpsrc"} ${tmp:+"$tmp"}' EXIT
fi

if [[ ! -f "$lib" ]]; then
  src="$cache/ghostty-$GHOSTTY_COMMIT"
  if [[ ! -d "$src" ]]; then
    tmpsrc=$(mktemp -d "$cache/ghostty-src.XXXXXX")
    curl -fsSL "https://codeload.github.com/ghostty-org/ghostty/tar.gz/$GHOSTTY_COMMIT" | tar -xz -C "$tmpsrc"
    mv "$tmpsrc/ghostty-$GHOSTTY_COMMIT" "$src"
  fi
  tmp="$prefix.partial"
  rm -rf "$tmp"
  # Ghostty's XCFramework build requires full Xcode and builds iOS slices.
  args=(build -Demit-lib-vt -Demit-xcframework=false -Doptimize=ReleaseFast --prefix "$tmp")
  if [[ "$target" != native ]]; then
    args+=("-Dtarget=$target")
  fi
  # Ghostty derives its version from Git and can panic if Git discovers a kastty release tag.
  (cd "$src" && GIT_DIR="$src/.git" "$ZIG" "${args[@]}") >&2
  rm -rf "$prefix"
  mv "$tmp" "$prefix"
fi

echo "$prefix"
