#!/usr/bin/env bash
set -euo pipefail

# 在 Intel 或 Apple Silicon Mac 上生成 amd64 桌面应用及安装包。
if [[ "$(uname -s)" != "Darwin" ]]; then
    echo "请在 macOS 上运行此脚本（需要 macOS 图标及磁盘镜像工具）。" >&2
    exit 1
fi

if ! command -v go >/dev/null 2>&1; then
    echo "请先安装 Go，并将 go 加入 PATH。" >&2
    exit 1
fi

if ! xcrun --find clang >/dev/null 2>&1; then
    echo "请先运行 xcode-select --install 安装 Xcode 命令行工具。" >&2
    exit 1
fi

export SDKROOT="$(xcrun --sdk macosx --show-sdk-path)"

# 自动编译并缓存 Intel 版 sz/rz，无需安装 Intel Homebrew 或 Rosetta。
CACHE_DIR="${XDG_CACHE_HOME:-$HOME/Library/Caches}/MShell/lrzsz-0.13.1-amd64"
valid_tools() {
    [[ -f "$1/COPYING" ]] &&
        lipo "$1/bin/sz" -verify_arch x86_64 >/dev/null 2>&1 &&
        lipo "$1/bin/rz" -verify_arch x86_64 >/dev/null 2>&1
}

if ! valid_tools "$CACHE_DIR"; then
    echo "首次打包：自动下载并编译 Intel 版 sz/rz..."
    mkdir -p "$(dirname "$CACHE_DIR")"
    BUILD_DIR="$(mktemp -d "$(dirname "$CACHE_DIR")/lrzsz-build.XXXXXX")"
    trap 'rm -rf "$BUILD_DIR"' EXIT
    ARCHIVE="$BUILD_DIR/lrzsz.tar.gz"
    curl -fL --retry 2 --connect-timeout 15 --max-time 180 \
        https://www.ohse.de/uwe/releases/lrzsz-0.13.1.tar.gz -o "$ARCHIVE"
    echo "112f91059fbd118e016d800c1a5c5a1702e965d8b9bfbda6015e44e20bfb93c9  $ARCHIVE" | shasum -a 256 -c -
    tar -xzf "$ARCHIVE" -C "$BUILD_DIR"
    (
        cd "$BUILD_DIR/lrzsz-0.13.1" || exit 1
        CC="$(xcrun --find clang)" \
        CFLAGS="-O2 -arch x86_64 -mmacosx-version-min=11.0 -Wno-implicit-int" \
        LDFLAGS="-arch x86_64 -mmacosx-version-min=11.0" \
            ./configure --build="$(sh ./config.guess)" --host=x86_64-apple-darwin --disable-nls || exit 1
        make -j "$(sysctl -n hw.ncpu)" || exit 1
        mkdir -p "$BUILD_DIR/install/bin" || exit 1
        cp src/lsz "$BUILD_DIR/install/bin/sz" || exit 1
        cp src/lrz "$BUILD_DIR/install/bin/rz" || exit 1
        cp COPYING "$BUILD_DIR/install/COPYING"
    ) >"$BUILD_DIR/build.log" 2>&1 || {
        cat "$BUILD_DIR/build.log" >&2
        exit 1
    }
    valid_tools "$BUILD_DIR/install" || {
        echo "Intel 版 sz/rz 编译结果验证失败。" >&2
        exit 1
    }
    mkdir -p "$CACHE_DIR/bin"
    cp "$BUILD_DIR/install/bin/"* "$CACHE_DIR/bin/"
    cp "$BUILD_DIR/install/COPYING" "$CACHE_DIR/COPYING"
    rm -rf "$BUILD_DIR"
    trap - EXIT
fi
export MSHELL_LRZSZ_PREFIX="$CACHE_DIR"

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
export GOOS=darwin
export GOARCH=amd64
export MSHELL_PACKAGE_SUFFIX=-Intel
export GOAMD64=v1
export CGO_ENABLED=1
export CC="$(xcrun --find clang)"
export CXX="$(xcrun --find clang++)"

echo "开始打包 Intel Mac 版本（darwin/amd64）..."
exec bash "$SCRIPT_DIR/package_macos.sh"
