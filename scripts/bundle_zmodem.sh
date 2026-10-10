#!/usr/bin/env bash
set -euo pipefail

# Include the local protocol executables so a Finder-launched app needs no brew
# or shell configuration on the machine where it runs.
MACOS_DIR="$1"
RESOURCES_DIR="$2"
if [ -n "${MSHELL_LRZSZ_PREFIX:-}" ]; then
    LRZSZ_PREFIX="$MSHELL_LRZSZ_PREFIX"
else
    BREW_BIN="$(command -v brew || true)"
    if [ -z "$BREW_BIN" ] && [ -x /opt/homebrew/bin/brew ]; then
        BREW_BIN=/opt/homebrew/bin/brew
    fi
    if [ -z "$BREW_BIN" ]; then
        echo '打包 sz/rz 需要 lrzsz：安装 brew install lrzsz，或设置 MSHELL_LRZSZ_PREFIX。' >&2
        exit 1
    fi
    LRZSZ_PREFIX="$("$BREW_BIN" --prefix lrzsz)"
fi
mkdir -p "$MACOS_DIR" "$RESOURCES_DIR"
for TOOL in sz rz; do
    if [ -f "$MACOS_DIR/$TOOL" ]; then
        chmod u+w "$MACOS_DIR/$TOOL"
    fi
    cp -L "$LRZSZ_PREFIX/bin/$TOOL" "$MACOS_DIR/$TOOL"
    chmod 755 "$MACOS_DIR/$TOOL"
done
if [ -f "$RESOURCES_DIR/lrzsz-COPYING" ]; then
    chmod u+w "$RESOURCES_DIR/lrzsz-COPYING"
fi
cp "$LRZSZ_PREFIX/COPYING" "$RESOURCES_DIR/lrzsz-COPYING"
