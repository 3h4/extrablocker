#!/bin/sh
# Makes the packages to double click, one .deb and one .rpm. Runs in the build-app
# container, see build-app.sh. Installs nothing.
#   sh build-packages.sh <version> <folder with the programs> <folder for the packages>
#
# A package carries a release folder for each processor in /usr/lib/extrablocker, so
# nobody has to know which one they have. Its scripts choose, and run the same
# `extrablocker install` and `uninstall` as everywhere else.
set -e
version=$1 programs=$2 out=$3
here=$(cd "$(dirname "$0")" && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
about="Blocks distracting websites on a schedule"
dir=/usr/lib/extrablocker
root="$work/root"

for arch in amd64 arm64; do
    mkdir -p "$root$dir/$arch"
    install -m 755 "$programs/extrablocker-linux-$arch" "$root$dir/$arch/extrablocker"
    install -m 755 "$programs/extrablockerd-linux-$arch" "$root$dir/$arch/extrablockerd"
    install -m 755 "$programs/extrablocker-app-linux-$arch" "$root$dir/$arch/extrablocker-app"
    install -m 644 "$here/../../app/icon/appicon-256.png" "$root$dir/$arch/extrablocker.png"
done

# The package says it is for every processor, so the scripts refuse the others, before
# anything is put in place. dpkg is asked where there is one: a 32-bit system can have a
# 64-bit kernel, and uname only knows the kernel.
cat > "$work/choose" <<'X'
case "$(dpkg --print-architecture 2>/dev/null || uname -m)" in
    amd64 | x86_64) arch=amd64 ;;
    arm64 | aarch64) arch=arm64 ;;
    *) echo "Sorry, Extra Blocker does not support this processor. It needs a 64-bit Intel, AMD or ARM computer." >&2; exit 1 ;;
esac
X
# On Fedora dpkg can be there as an ordinary program, so only uname counts.
sed 's/dpkg --print-architecture 2>\/dev\/null || //' "$work/choose" > "$work/choose-rpm"
# ldconfig first: a WebKitGTK installed in the same go is not in its cache yet, and the
# installer looks there.
cat > "$work/install" <<X
ldconfig
$dir/\$arch/extrablocker install --from $dir/\$arch --yes
X
# Nothing to do when the person has uninstalled already.
cat > "$work/remove" <<X
if [ -x /usr/local/bin/extrablocker ]; then $dir/\$arch/extrablocker uninstall --yes; fi
X

mkdir "$root/DEBIAN"
cat > "$root/DEBIAN/control" <<X
Package: extrablocker
Version: $version
Architecture: all
Maintainer: Extra Blocker <https://github.com/3h4/extrablocker>
Homepage: https://github.com/3h4/extrablocker
Section: net
Priority: optional
Depends: systemd, nftables, libgtk-3-0t64 | libgtk-3-0, libwebkit2gtk-4.1-0
Description: $about
X
{ echo '#!/bin/sh'; echo 'set -e'; cat "$work/choose"; } > "$root/DEBIAN/preinst"
{ echo '#!/bin/sh'; echo 'set -e'; echo '[ "$1" = configure ] || exit 0'; cat "$work/choose" "$work/install"; } > "$root/DEBIAN/postinst"
{ echo '#!/bin/sh'; echo 'set -e'; echo '[ "$1" = remove ] || exit 0'; cat "$work/choose" "$work/remove"; } > "$root/DEBIAN/prerm"
{ echo '#!/bin/sh'; echo 'if [ "$1" = purge ]; then rm -rf /var/lib/extrablocker; fi'; } > "$root/DEBIAN/postrm"
chmod 755 "$root/DEBIAN/preinst" "$root/DEBIAN/postinst" "$root/DEBIAN/prerm" "$root/DEBIAN/postrm"
dpkg-deb --root-owner-group -Zxz -b "$root" "$out/ExtraBlocker-$version-linux.deb" >/dev/null
rm -r "$root/DEBIAN"

cat > "$work/extrablocker.spec" <<X
Name: extrablocker
Version: $version
Release: 1
Summary: $about
License: MIT
URL: https://github.com/3h4/extrablocker
BuildArch: noarch
AutoReqProv: no
Requires: systemd, nftables, libgtk-3.so.0()(64bit), libwebkit2gtk-4.1.so.0()(64bit)
%description
$about.
%files
$dir
%pre
$(cat "$work/choose-rpm")
%post
$(cat "$work/choose-rpm" "$work/install")
%preun
if [ "\$1" -eq 0 ]; then
$(cat "$work/choose-rpm" "$work/remove")
fi
X
rpmbuild -bb --quiet --buildroot "$root" --define "_topdir $work/rpm" --define "_rpmdir $work/rpm" \
    --define "__os_install_post %{nil}" --define "_build_id_links none" --define "__spec_install_pre %{nil}" \
    --define "_binaries_in_noarch_packages_terminate_build 0" --define "_binary_payload w9.gzdio" "$work/extrablocker.spec"
mv "$work/rpm/noarch/"*.rpm "$out/ExtraBlocker-$version-linux.rpm"
