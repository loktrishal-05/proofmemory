#!/bin/sh
# Invoked only by unshare in new user, mount and PID namespaces.
# Do not make the host checkout, sibling jobs or a persistent home reachable.
set -eu
PATH=/usr/local/bin:/usr/bin:/bin
jail_path=$PATH
mount --make-rprivate /
mount -t tmpfs -o nosuid,nodev tmpfs root
mkdir -p root/usr root/dev root/etc/ssl root/proc root/work root/tmp root/home

readonly_bind() {
  mount --bind "$1" "$2"
  mount -o remount,bind,ro,nosuid,nodev "$2"
}

# Bind only runtime directories. /usr can itself contain other locked mounts.
for path in /usr/bin /usr/lib64 /usr/lib/*-linux-gnu /usr/lib/git-core /usr/lib/cargo/bin/coreutils \
  /usr/lib/node_modules /usr/local/bin /usr/local/lib /usr/share/nodejs /usr/share/zoneinfo
do
  if test -d "$path"
  then
    mkdir -p "root$path"
    readonly_bind "$path" "root$path"
  fi
done
if test -d cli
then
  mkdir root/cli
  readonly_bind cli root/cli
fi
if test -x root/cli/proofmemory
then
  jail_path=/cli:$jail_path
fi
for name in bin sbin lib lib64
do
  if test -e "/$name"
  then
    ln -s "usr/$name" "root/$name"
  fi
done
for name in hosts resolv.conf nsswitch.conf
do
  cp -L "/etc/$name" root/etc/
done
printf 'root:x:0:0:Runner:/home:/bin/sh\n' > root/etc/passwd
printf 'root:x:0:\n' > root/etc/group
mkdir root/etc/ssl/certs
readonly_bind /etc/ssl/certs root/etc/ssl/certs
for name in null zero random urandom
do
  touch "root/dev/$name"
  mount --bind "/dev/$name" "root/dev/$name"
done
ln -s /proc/self/fd root/dev/fd
mount -t proc -o nosuid,nodev,noexec proc root/proc
mount --bind repo root/work
mount -o remount,bind,nosuid,nodev root/work
exec unshare --root root --wd /work setpriv --no-new-privs --bounding-set=-all \
  --inh-caps=-all --ambient-caps=-all /usr/bin/env "PATH=$jail_path" "$@"
