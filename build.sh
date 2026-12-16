#!/bin/sh
# Builds Extra Blocker and its installation packages. Installs nothing and changes
# no system settings.
#
#   dist/extrablocker-<os>-<arch>      the command for macOS, Linux and Windows
#   dist/extrablockerd-<os>-<arch>     the service, with its own DNS resolver
#   dist/apps.noindex/                 the desktop apps, in a folder Spotlight skips, so
#                                      that a search finds only an installed one:
#       Extra Blocker.app                macOS (Apple Silicon and Intel)
#       extrablocker-app.bin             Windows, Extra Blocker.exe once installed
#       extrablocker-app-linux-<arch>    Linux, only with EXTRABLOCKER_LINUX=user@computer,
#                                        a Linux computer with Podman that ssh reaches
#   dist/SHA256SUMS, install.sh, install.ps1
#   dist/release/                    ready to hand out:
#       ExtraBlocker-<v>-macos.pkg                 double click, administrator once
#       ExtraBlocker-<v>-windows-amd64.zip         unpack, double click Install.cmd
#       ExtraBlocker-<v>-linux.deb, .rpm           double click (with EXTRABLOCKER_LINUX)
#       ExtraBlocker-<v>-linux-<arch>.tar.gz       unpack, sh install.sh
#       SHA256SUMS
#
# Needs Go 1.27+ and, for the macOS app, Apple's Command Line Tools. The Windows app
# gets its icon and manifest from go-winres (go install github.com/tc-hib/go-winres).
set -e
cd "$(dirname "$0")"
export PATH="$HOME/.local/go/bin:$PATH"
VERSION=$(sed -n 's/^const Version = "\(.*\)"$/\1/p' version/version.go)
[ -n "$VERSION" ] || { echo "no version in version/version.go" >&2; exit 1; }
HOSTARCH=$(uname -m | sed 's/x86_64/amd64/')

echo "== Tests"
go vet ./...
go test ./...

echo "== Command and service for every platform"
mkdir -p dist
for target in darwin/arm64 darwin/amd64 linux/amd64 linux/arm64 windows/amd64; do
    os=${target%/*}; arch=${target#*/}
    ext=""; [ "$os" = windows ] && ext=".exe"
    for prog in extrablocker extrablockerd; do
        CGO_ENABLED=0 GOOS=$os GOARCH=$arch go build -trimpath -ldflags "-s -w" -o "dist/$prog-$os-$arch$ext" "./cmd/$prog"
    done
    echo "  $os/$arch"
done
cp "dist/extrablocker-darwin-$HOSTARCH" dist/extrablocker
cp "dist/extrablockerd-darwin-$HOSTARCH" dist/extrablockerd
cp install.sh install.ps1 dist/

# One file for both kinds of Mac.
lipo -create dist/extrablocker-darwin-arm64 dist/extrablocker-darwin-amd64 -output dist/extrablocker-darwin-universal
lipo -create dist/extrablockerd-darwin-arm64 dist/extrablockerd-darwin-amd64 -output dist/extrablockerd-darwin-universal
# After the last of the programs is written, so that every sum is of this build.
(cd dist && shasum -a 256 extrablocker-* extrablockerd-* > SHA256SUMS)

echo "== Desktop app for macOS (Wails)"
cd app
# The Command Line Tools SDK here is older than macOS 14: link UniformTypeIdentifiers
# explicitly and let one Security symbol resolve from the system at run time.
LDF="-framework UniformTypeIdentifiers -Wl,-U,_SecTrustCopyCertificateChain"
CGO_LDFLAGS="$LDF" go test -count=1
mkdir -p build
for arch in arm64 amd64; do
    cc="clang -arch arm64"; [ "$arch" = amd64 ] && cc="clang -arch x86_64"
    # A failed build stops here. The linker's warnings about the older SDK are left out.
    CGO_ENABLED=1 GOARCH=$arch CC="$cc" CGO_LDFLAGS="$LDF" \
        go build -tags desktop,production -trimpath -ldflags "-w -s" -o "build/ExtraBlocker-$arch" . \
        > build/go-build.log 2>&1 || { cat build/go-build.log; exit 1; }
    grep -v "was built for newer macOS version" build/go-build.log | grep -v "^# extrablocker/app$" || true
done
rm -f build/ExtraBlocker
lipo -create build/ExtraBlocker-arm64 build/ExtraBlocker-amd64 -output build/ExtraBlocker-universal
APP="../dist/apps.noindex/Extra Blocker.app"
rm -rf "$APP"
mkdir -p "$APP/Contents/MacOS" "$APP/Contents/Resources"
cp build/ExtraBlocker-universal "$APP/Contents/MacOS/ExtraBlocker"
# The command inside the bundle: the app runs it as an administrator to unlock.
cp ../dist/extrablocker-darwin-universal "$APP/Contents/Resources/extrablocker"
cp icon/AppIcon.icns "$APP/Contents/Resources/AppIcon.icns"
cat > "$APP/Contents/Info.plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>CFBundleName</key><string>Extra Blocker</string>
<key>CFBundleDisplayName</key><string>Extra Blocker</string>
<key>CFBundleIdentifier</key><string>se.extrablocker.desktop</string>
<key>CFBundleExecutable</key><string>ExtraBlocker</string>
<key>CFBundleIconFile</key><string>AppIcon</string>
<key>CFBundlePackageType</key><string>APPL</string>
<key>CFBundleShortVersionString</key><string>$VERSION</string>
<key>CFBundleVersion</key><string>$VERSION</string>
<key>LSMinimumSystemVersion</key><string>12.0</string>
<key>NSHighResolutionCapable</key><true/>
<key>NSAppleEventsUsageDescription</key><string>Extra Blocker logs you out when you choose Log out now.</string>
</dict></plist>
PLIST
codesign --force --sign - "$APP" >/dev/null 2>&1 || true
echo "  dist/apps.noindex/Extra Blocker.app"

echo "== Desktop app for Windows (Wails, no cgo needed)"
WINRES="$HOME/go/bin/go-winres"
if [ -x "$WINRES" ]; then
    "$WINRES" simply --arch amd64 --manifest gui --icon icon/appicon-256.png --product-name "Extra Blocker" \
        --file-description "Extra Blocker" --product-version "$VERSION" --file-version "$VERSION" --original-filename "Extra Blocker.exe"
else
    echo "  go-winres is missing: the Windows app gets no icon or manifest"
fi
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -tags desktop,production -trimpath -ldflags "-s -w -H windowsgui" -o ../dist/apps.noindex/extrablocker-app.bin .
rm -f rsrc_windows_amd64.syso
echo "  dist/apps.noindex/extrablocker-app.bin"
cd ..

echo "== Desktop app for Linux (Wails, in containers on a Linux computer)"
rm -f dist/apps.noindex/extrablocker-app-linux-* dist/apps.noindex/ExtraBlocker-*-linux.*
if [ -n "${EXTRABLOCKER_LINUX:-}" ]; then
    # The files git knows, as they are now, go to a folder of their own there.
    there=$(ssh "$EXTRABLOCKER_LINUX" 'mktemp -d "$HOME/extrablocker-build.XXXXXX"')
    git ls-files -z | COPYFILE_DISABLE=1 tar --no-xattrs --null -T - -cf - | ssh "$EXTRABLOCKER_LINUX" "mkdir '$there/src' && tar -xf - -C '$there/src'"
    COPYFILE_DISABLE=1 tar --no-xattrs -cf - -C dist extrablocker-linux-amd64 extrablocker-linux-arm64 extrablockerd-linux-amd64 extrablockerd-linux-arm64 |
        ssh "$EXTRABLOCKER_LINUX" "mkdir '$there/out' && tar -xf - -C '$there/out'"
    ssh "$EXTRABLOCKER_LINUX" "sh '$there/src/packaging/linux/build-app.sh' '$there/out' '$VERSION'"
    ssh "$EXTRABLOCKER_LINUX" "cd '$there/out' && tar -cf - extrablocker-app-linux-* ExtraBlocker-*" | tar -xf - -C dist/apps.noindex
    ssh "$EXTRABLOCKER_LINUX" "rm -rf '$there'"
else
    echo "  EXTRABLOCKER_LINUX=user@computer is not set: the Linux packages get no app"
fi

echo "== Release packages"
REL=dist/release
rm -rf "$REL"
mkdir -p "$REL"
STAGE=$(mktemp -d)
crlf() { awk '{ printf "%s\r\n", $0 }' "$1"; }

# macOS: an installer package. The payload is staged in the service folder, and the
# package's postinstall script runs `extrablocker install` from there.
ROOT="$STAGE/macos-root"
INST="$ROOT/Library/Application Support/ExtraBlocker/installer.noindex"
mkdir -p "$INST"
cp dist/extrablocker-darwin-universal "$INST/extrablocker"
cp dist/extrablockerd-darwin-universal "$INST/extrablockerd"
ditto "dist/apps.noindex/Extra Blocker.app" "$INST/Extra Blocker.app"
# The app goes where the package says. Otherwise macOS puts it over any copy of the app it
# finds, such as the one in dist, and leaves out one that is older.
pkgbuild --quiet --analyze --root "$ROOT" "$STAGE/components.plist"
for key in BundleIsRelocatable BundleIsVersionChecked BundleHasStrictIdentifier; do
    plutil -replace "0.$key" -bool NO "$STAGE/components.plist"
done
pkgbuild --quiet --root "$ROOT" --component-plist "$STAGE/components.plist" --scripts packaging/macos/scripts --identifier se.extrablocker \
    --version "$VERSION" --install-location / "$STAGE/ExtraBlocker-component.pkg"
sed -e "s/@VERSION@/$VERSION/g" packaging/macos/distribution.xml > "$STAGE/distribution.xml"
# The pages and the choices' texts, one folder per language, with the versions
# filled in.
RES="$STAGE/resources"
cp -R packaging/macos/resources "$RES"
for strings in "$RES"/*.lproj/Localizable.strings; do
    sed -e "s/@VERSION@/$VERSION/g" "$strings" > "$strings.new"
    mv "$strings.new" "$strings"
done
if grep -rq "@[A-Z_]*@" "$STAGE/distribution.xml" "$RES"; then
    echo "  distribution.xml or a Localizable.strings still has a placeholder" >&2
    exit 1
fi
if pkgutil --expand "$STAGE/ExtraBlocker-component.pkg" "$STAGE/check" && grep -A1 "<relocate>" "$STAGE/check/PackageInfo" | grep -q "<bundle"; then
    echo "  the package would let macOS move the app" >&2
    exit 1
fi
productbuild --quiet --distribution "$STAGE/distribution.xml" --resources "$RES" \
    --package-path "$STAGE" "$REL/ExtraBlocker-$VERSION-macos.pkg"
echo "  $REL/ExtraBlocker-$VERSION-macos.pkg"

# Windows: a folder to unpack, with Install.cmd. Text files get Windows line
# endings, and the PowerShell script and the instructions a UTF-8 mark.
W="ExtraBlocker-$VERSION-windows-amd64"
mkdir -p "$STAGE/$W"
cp dist/extrablocker-windows-amd64.exe "$STAGE/$W/extrablocker.exe"
cp dist/extrablockerd-windows-amd64.exe "$STAGE/$W/extrablockerd.exe"
# Not an .exe until it is installed, so that a search does not offer the unpacked copy.
cp dist/apps.noindex/extrablocker-app.bin "$STAGE/$W/extrablocker-app.bin"
{ printf '\357\273\277'; crlf install.ps1; } > "$STAGE/$W/install.ps1"
{ printf '\357\273\277'; crlf packaging/windows/INSTALL.txt; } > "$STAGE/$W/INSTALL.txt"
crlf packaging/windows/Install.cmd > "$STAGE/$W/Install.cmd"
(cd "$STAGE/$W" && shasum -a 256 extrablocker.exe extrablockerd.exe > SHA256SUMS)
(cd "$STAGE" && zip -qrX "$W.zip" "$W")
mv "$STAGE/$W.zip" "$REL/"
echo "  $REL/$W.zip"

# Linux: one archive per processor, for desktops and servers.
for arch in amd64 arm64; do
    L="ExtraBlocker-$VERSION-linux-$arch"
    mkdir -p "$STAGE/$L"
    cp "dist/extrablocker-linux-$arch" "$STAGE/$L/extrablocker"
    cp "dist/extrablockerd-linux-$arch" "$STAGE/$L/extrablockerd"
    cp install.sh packaging/linux/INSTALL.txt "$STAGE/$L/"
    if [ -f "dist/apps.noindex/extrablocker-app-linux-$arch" ]; then
        cp "dist/apps.noindex/extrablocker-app-linux-$arch" "$STAGE/$L/extrablocker-app"
        cp app/icon/appicon-256.png "$STAGE/$L/extrablocker.png"
        chmod 755 "$STAGE/$L/extrablocker-app"
    fi
    (cd "$STAGE/$L" && shasum -a 256 extrablocker extrablockerd $(ls extrablocker-app 2>/dev/null) > SHA256SUMS)
    COPYFILE_DISABLE=1 tar --no-xattrs -C "$STAGE" --uid 0 --gid 0 --uname root --gname root -czf "$REL/$L.tar.gz" "$L"
    echo "  $REL/$L.tar.gz"
done
# One package of each kind, with both processors in it.
for kind in deb rpm; do
    P="ExtraBlocker-$VERSION-linux.$kind"
    if [ -f "dist/apps.noindex/$P" ]; then
        mv "dist/apps.noindex/$P" "$REL/"
        echo "  $REL/$P"
    fi
done

(cd "$REL" && shasum -a 256 ExtraBlocker-* > SHA256SUMS)
rm -rf "$STAGE"
echo "Nothing was installed."
