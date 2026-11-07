#!/usr/bin/env bash
set -e

# 切换到项目根目录
cd "$(dirname "$0")/.."
PROJECT_ROOT=$(pwd)
HOST_GOOS=$(go env GOHOSTOS)
HOST_GOARCH=$(go env GOHOSTARCH)
# Go 1.25 最低支持 macOS 12；同时设置编译、链接和应用元数据，
# 避免新版 Xcode SDK 默认生成只能在构建机系统版本上运行的程序。
export MACOSX_DEPLOYMENT_TARGET=12.0
export SDKROOT="$(xcrun --sdk macosx --show-sdk-path)"
export CGO_CFLAGS="${CGO_CFLAGS:-} -mmacosx-version-min=$MACOSX_DEPLOYMENT_TARGET"
export CGO_CXXFLAGS="${CGO_CXXFLAGS:-} -mmacosx-version-min=$MACOSX_DEPLOYMENT_TARGET"
export CGO_LDFLAGS="${CGO_LDFLAGS:-} -mmacosx-version-min=$MACOSX_DEPLOYMENT_TARGET"

APP_NAME="MShell"
VERSION="6.0.0"
PACKAGE_SUFFIX="${MSHELL_PACKAGE_SUFFIX:-}"
DIST_DIR="$PROJECT_ROOT/dist"
APP_BUNDLE="$DIST_DIR/$APP_NAME.app"
CONTENTS_DIR="$APP_BUNDLE/Contents"
MACOS_DIR="$CONTENTS_DIR/MacOS"
RESOURCES_DIR="$CONTENTS_DIR/Resources"

echo "=========================================="
echo "🚀 开始打包 $APP_NAME v$VERSION (macOS)"
echo "=========================================="

echo "==> 1. 清理旧的打包目录..."
rm -rf "$DIST_DIR"
mkdir -p "$MACOS_DIR" "$RESOURCES_DIR"

echo "==> 2. 生成高清应用图标 (icns)..."
GOOS="$HOST_GOOS" GOARCH="$HOST_GOARCH" go run ./scripts/gen_icon.go "$DIST_DIR/icon.png"

ICONSET="$DIST_DIR/icon.iconset"
mkdir -p "$ICONSET"
sips -z 16 16     "$DIST_DIR/icon.png" --out "$ICONSET/icon_16x16.png" >/dev/null 2>&1
sips -z 32 32     "$DIST_DIR/icon.png" --out "$ICONSET/icon_16x16@2x.png" >/dev/null 2>&1
sips -z 32 32     "$DIST_DIR/icon.png" --out "$ICONSET/icon_32x32.png" >/dev/null 2>&1
sips -z 64 64     "$DIST_DIR/icon.png" --out "$ICONSET/icon_32x32@2x.png" >/dev/null 2>&1
sips -z 128 128   "$DIST_DIR/icon.png" --out "$ICONSET/icon_128x128.png" >/dev/null 2>&1
sips -z 256 256   "$DIST_DIR/icon.png" --out "$ICONSET/icon_128x128@2x.png" >/dev/null 2>&1
sips -z 256 256   "$DIST_DIR/icon.png" --out "$ICONSET/icon_256x256.png" >/dev/null 2>&1
sips -z 512 512   "$DIST_DIR/icon.png" --out "$ICONSET/icon_256x256@2x.png" >/dev/null 2>&1
sips -z 512 512   "$DIST_DIR/icon.png" --out "$ICONSET/icon_512x512.png" >/dev/null 2>&1
cp "$DIST_DIR/icon.png" "$ICONSET/icon_512x512@2x.png"

iconutil -c icns "$ICONSET" -o "$RESOURCES_DIR/icon.icns"
rm -rf "$ICONSET" "$DIST_DIR/icon.png"

echo "==> 3. 编译二进制可执行程序..."
CGO_ENABLED=1 go build -ldflags "-s -w" -o "$MACOS_DIR/mshell" ./cmd/mshell
# 检查实际二进制的系统要求，不能只依赖 Info.plist。
BINARY_MIN_OS=$(otool -l "$MACOS_DIR/mshell" | awk '/LC_BUILD_VERSION|LC_VERSION_MIN_MACOSX/ {found=1; next} found && ($1 == "minos" || $1 == "version") {print $2; exit}')
if [ "$BINARY_MIN_OS" != "$MACOSX_DEPLOYMENT_TARGET" ]; then
    echo "错误：程序最低系统版本为 $BINARY_MIN_OS，预期为 $MACOSX_DEPLOYMENT_TARGET，停止打包。" >&2
    exit 1
fi
chmod +x "$MACOS_DIR/mshell"
bash "$PROJECT_ROOT/scripts/bundle_zmodem.sh" "$MACOS_DIR" "$RESOURCES_DIR"

echo "==> 4. 生成 Info.plist 和 PkgInfo..."
cat <<EOF > "$CONTENTS_DIR/Info.plist"
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
    <key>CFBundleExecutable</key>
    <string>mshell</string>
    <key>CFBundleIconFile</key>
    <string>icon.icns</string>
    <key>CFBundleIdentifier</key>
    <string>com.mshell.client</string>
    <key>CFBundleName</key>
    <string>$APP_NAME</string>
    <key>CFBundleDisplayName</key>
    <string>$APP_NAME</string>
    <key>CFBundlePackageType</key>
    <string>APPL</string>
    <key>CFBundleShortVersionString</key>
    <string>$VERSION</string>
    <key>CFBundleVersion</key>
    <string>$VERSION</string>
    <key>NSHighResolutionCapable</key>
    <true/>
    <key>LSMinimumSystemVersion</key>
    <string>$MACOSX_DEPLOYMENT_TARGET</string>
</dict>
</plist>
EOF

echo -n "APPL????" > "$CONTENTS_DIR/PkgInfo"

echo "==> 5. 生成精美 DMG 背景图 (小窗口居中、MShell在左、Applications在右、中置箭头)..."
BG_IMG="$DIST_DIR/dmg_background.png"
GOOS="$HOST_GOOS" GOARCH="$HOST_GOARCH" go run ./scripts/gen_dmg_bg.go "$BG_IMG"

echo "==> 6. 制作 DMG 安装磁盘镜像 (定制窗口布局)..."
TEMP_DMG="$DIST_DIR/pack_temp.dmg"
FINAL_DMG="$DIST_DIR/$APP_NAME-$VERSION$PACKAGE_SUFFIX.dmg"
MOUNT_DIR="/Volumes/$APP_NAME"

# 如果已挂载则先卸载
if [ -d "$MOUNT_DIR" ]; then
    hdiutil detach "$MOUNT_DIR" -force >/dev/null 2>&1 || true
fi

BUILD_DMG_SUCCESS=0
if hdiutil create -size 120m -fs HFS+ -volname "$APP_NAME" -ov "$TEMP_DMG" >/dev/null 2>&1; then
    if hdiutil attach -readwrite -noverify -noautoopen "$TEMP_DMG" >/dev/null 2>&1; then
        if [ -d "$MOUNT_DIR" ]; then
            cp -R "$APP_BUNDLE" "$MOUNT_DIR/"
            ln -s /Applications "$MOUNT_DIR/Applications"
            mkdir -p "$MOUNT_DIR/.background"
            cp "$BG_IMG" "$MOUNT_DIR/.background/background.png"

            # 使用 AppleScript 定制 Finder 视图：小窗口 (540x380)、左图标 (140, 175)、右图标 (400, 175)、隐藏工具栏
            osascript 2>/dev/null <<EOF || true
tell application "Finder"
    tell disk "$APP_NAME"
        open
        set current view of container window to icon view
        set toolbar visible of container window to false
        set statusbar visible of container window to false
        set the bounds of container window to {400, 200, 940, 580}
        set theViewOptions to the icon view options of container window
        set arrangement of theViewOptions to not arranged
        set icon size of theViewOptions to 96
        set background picture of theViewOptions to file ".background:background.png"
        set position of item "$APP_NAME.app" of container window to {140, 175}
        set position of item "Applications" of container window to {400, 175}
        close
        open
        update without registering applications
        delay 1
    end tell
end tell
EOF
            sync
            hdiutil detach "$MOUNT_DIR" -force >/dev/null 2>&1 || sleep 1 && hdiutil detach "$MOUNT_DIR" -force >/dev/null 2>&1 || true

            hdiutil convert "$TEMP_DMG" -format UDZO -imagekey zlib-level=9 -o "$FINAL_DMG" -ov >/dev/null 2>&1
            rm -f "$TEMP_DMG"
            BUILD_DMG_SUCCESS=1
        fi
    fi
fi

if [ $BUILD_DMG_SUCCESS -eq 1 ]; then
    echo "✓ DMG 定制镜像生成成功: $FINAL_DMG"
else
    # 在受限沙盒环境中若无内核虚拟盘挂载权限，降级使用标准打包，并提示在常规终端执行
    rm -f "$TEMP_DMG"
    echo "提示: 当前环境受到沙盒磁盘挂载限制，您可在系统的标准终端窗口中执行 ./scripts/package_macos.sh 即可自动完成带有 Finder 布局的 DMG 镜像封装。"
fi
rm -f "$BG_IMG"

echo "==> 7. 生成分发 ZIP 压缩包..."
FINAL_ZIP="$DIST_DIR/$APP_NAME-$VERSION-macOS$PACKAGE_SUFFIX.zip"
(cd "$DIST_DIR" && zip -q -r -y "$FINAL_ZIP" "$APP_NAME.app")
echo "✓ ZIP 发布包已生成: $FINAL_ZIP"

echo ""
echo "=========================================="
echo "🎉 打包完成！"
echo "1. 应用程序: $APP_BUNDLE"
if [ -f "$FINAL_DMG" ]; then
    echo "2. 安装镜像: $FINAL_DMG"
fi
echo "3. 压缩包:   $FINAL_ZIP"
echo "=========================================="
