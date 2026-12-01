#!/bin/sh
# Builds Lasagna.app for Apple silicon and Intel, ad-hoc signed, and zips it.
#
#   macapp/scripts/bundle.sh v0.2.0 [out-dir]
#
# The version is the release tag; the app and its zip land in out-dir
# (default macapp/dist). Ad-hoc signing needs no certificate: an app fetched
# with curl isn't quarantined, so Gatekeeper doesn't ask.
set -eu

tag="${1:-v0.0.0-dev}"
version="${tag#v}"
here="$(cd "$(dirname "$0")/.." && pwd)"
out="${2:-$here/dist}"
mkdir -p "$out"
out="$(cd "$out" && pwd)"

cd "$here"
swift build -c release --arch arm64 --arch x86_64
bin="$(swift build -c release --arch arm64 --arch x86_64 --show-bin-path)"

app="$out/Lasagna.app"
rm -rf "$app" "$out/Lasagna.app.zip"
mkdir -p "$app/Contents/MacOS" "$app/Contents/Resources"
cp "$bin/Lasagna" "$app/Contents/MacOS/Lasagna"
# SwiftPM resource bundles, should a dependency ever have some.
for b in "$bin"/*.bundle; do
    [ -e "$b" ] && cp -R "$b" "$app/Contents/Resources/"
done

# The icon, built from the one SVG in Resources.
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
swift "$here/scripts/icon.swift" "$here/Resources/AppIcon.svg" "$tmp/icon.png"
mkdir "$tmp/AppIcon.iconset"
for size in 16 32 128 256 512; do
    sips -z "$size" "$size" "$tmp/icon.png" --out "$tmp/AppIcon.iconset/icon_${size}x${size}.png" >/dev/null
    double=$((size * 2))
    sips -z "$double" "$double" "$tmp/icon.png" --out "$tmp/AppIcon.iconset/icon_${size}x${size}@2x.png" >/dev/null
done
iconutil -c icns "$tmp/AppIcon.iconset" -o "$app/Contents/Resources/AppIcon.icns"

cat > "$app/Contents/Info.plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
    <key>CFBundleName</key><string>Lasagna</string>
    <key>CFBundleDisplayName</key><string>Lasagna</string>
    <key>CFBundleIdentifier</key><string>com.github.vaibhavkaul.lasagna</string>
    <key>CFBundleExecutable</key><string>Lasagna</string>
    <key>CFBundlePackageType</key><string>APPL</string>
    <key>CFBundleShortVersionString</key><string>$version</string>
    <key>CFBundleVersion</key><string>$version</string>
    <key>CFBundleIconFile</key><string>AppIcon</string>
    <key>LSMinimumSystemVersion</key><string>14.0</string>
    <key>LSApplicationCategoryType</key><string>public.app-category.developer-tools</string>
    <key>NSHighResolutionCapable</key><true/>
    <key>NSPrincipalClass</key><string>NSApplication</string>
</dict>
</plist>
PLIST

codesign --force --deep -s - "$app"
codesign --verify --deep "$app"
ditto -c -k --keepParent "$app" "$out/Lasagna.app.zip"
echo "Built $app ($version) and $out/Lasagna.app.zip"
