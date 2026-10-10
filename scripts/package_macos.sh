#!/usr/bin/env bash
set -e

# 切换到项目根目录
cd "$(dirname "$0")/.."
PROJECT_ROOT=$(pwd)

APP_NAME="MShell"
VERSION="6.0.0"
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
go run ./scripts/gen_icon.go "$DIST_DIR/icon.png"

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
    <string>11.0</string>
</dict>
</plist>
EOF

echo -n "APPL????" > "$CONTENTS_DIR/PkgInfo"

echo "==> 5. 生成精美 DMG 背景图 (小窗口居中、MShell在左、Applications在右、中置箭头)..."
BG_IMG="$DIST_DIR/dmg_background.png"
go run ./scripts/gen_dmg_bg.go "$BG_IMG"

echo "==> 6. 制作 DMG 安装磁盘镜像 (定制窗口布局)..."
TEMP_DMG="$DIST_DIR/pack_temp.dmg"
FINAL_DMG="$DIST_DIR/$APP_NAME-$VERSION.dmg"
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
(cd "$DIST_DIR" && zip -q -r -y "$APP_NAME-$VERSION-macOS.zip" "$APP_NAME.app")
echo "✓ ZIP 发布包已生成: $DIST_DIR/$APP_NAME-$VERSION-macOS.zip"

echo ""
echo "=========================================="
echo "🎉 打包完成！"
echo "1. 应用程序: $APP_BUNDLE"
if [ -f "$FINAL_DMG" ]; then
    echo "2. 安装镜像: $FINAL_DMG"
fi
echo "3. 压缩包:   $DIST_DIR/$APP_NAME-$VERSION-macOS.zip"
echo "=========================================="
