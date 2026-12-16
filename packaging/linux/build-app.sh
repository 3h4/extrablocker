#!/bin/sh
# Builds the Linux desktop app for both processors, in containers, into the folder given.
# With a version it also makes the .deb and .rpm packages there, from the app and the
# command and service that are in the folder already. Needs Linux on an Intel or AMD
# computer with Podman, no administrator. Installs nothing.
#   sh packaging/linux/build-app.sh <folder> [version]
set -e
out=$(mkdir -p "$1" && cd "$1" && pwd)
cd "$(dirname "$0")/../.."
for arch in amd64 arm64; do
    podman build -q --build-arg "ARCH=$arch" -t "extrablocker-build-$arch" packaging/linux >/dev/null
    [ "$arch" = arm64 ] && triple=aarch64-linux-gnu || triple=x86_64-linux-gnu
    podman run --rm -v "$PWD:/src:ro" -v "$out:/out" -v extrablocker-go:/root/go -v "extrablocker-cache-$arch:/root/.cache" \
        -w /src/app -e CGO_ENABLED=1 -e GOOS=linux -e "GOARCH=$arch" -e "CC=$triple-gcc" \
        -e "PKG_CONFIG_LIBDIR=/usr/lib/$triple/pkgconfig:/usr/share/pkgconfig" "extrablocker-build-$arch" \
        go build -buildvcs=false -tags desktop,production,webkit2_41 -trimpath -ldflags "-w -s" \
        -o "/out/extrablocker-app-linux-$arch" .
    echo "  extrablocker-app-linux-$arch"
done
if [ -n "${2:-}" ]; then
    podman run --rm -v "$PWD:/src:ro" -v "$out:/out" extrablocker-build-amd64 \
        sh /src/packaging/linux/build-packages.sh "$2" /out /out
fi
