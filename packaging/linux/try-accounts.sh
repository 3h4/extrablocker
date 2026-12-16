#!/bin/sh
# Tries the account changes of the app's wizard on real accounts, in throwaway containers
# of Ubuntu, Debian and Fedora. Needs Linux with Podman. Changes nothing on the computer.
#   sh packaging/linux/try-accounts.sh <folder with extrablocker and accounts.test>
# The two come from:
#   CGO_ENABLED=0 GOOS=linux go build -o <folder>/extrablocker ./cmd/extrablocker
#   CGO_ENABLED=0 GOOS=linux go test -c -o <folder>/accounts.test ./accounts
set -e
programs=$(cd "$1" && pwd)
for image in ubuntu:26.04 debian:13 fedora:latest; do
    echo "$image"
    podman run --rm -i -v "$programs:/try:ro" "docker.io/library/$image" sh -e <<'X'
{ if command -v apt-get; then apt-get update -qq; apt-get install -y -qq sudo passwd; else dnf install -y -q sudo shadow-utils util-linux; fi; } >/dev/null 2>&1
printf '#!/bin/sh\n' > /usr/local/bin/pkexec; chmod 755 /usr/local/bin/pkexec
group=sudo; getent group sudo >/dev/null || group=wheel
groupadd docker
useradd -m -s /bin/bash -G $group,docker alex
echo 'alex:own' | chpasswd 2>/dev/null
echo 'alex ALL=(root) NOPASSWD: /usr/bin/uptime' > /etc/sudoers.d/alex
chmod 440 /etc/sudoers.d/alex
su alex -c 'EXTRABLOCKER_ACCOUNTS_TRY=/try/extrablocker /try/accounts.test -test.v -test.run InContainer' 2>&1
X
done
