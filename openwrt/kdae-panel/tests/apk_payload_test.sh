#!/bin/sh
set -eu

script_dir=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
package_dir=$(CDPATH= cd -- "$script_dir/.." && pwd)
workdir=$(mktemp -d "${TMPDIR:-/tmp}/kdae-package-payload.XXXXXX")
trap 'rm -rf "$workdir"' EXIT HUP INT TERM

mkdir -p "$workdir/openwrt/include" "$workdir/build"
printf '%s\n' 'test binary' > "$workdir/build/kdae-panel"
chmod 0755 "$workdir/build/kdae-panel"

printf '%s\n' \
  'INCLUDE_DIR := $(TOPDIR)/include' \
  'CP := cp -fpR' \
  'INSTALL_DIR := mkdir -p' \
  'INSTALL_BIN := cp' \
  'INSTALL_CONF := cp' \
  > "$workdir/openwrt/rules.mk"

printf '%s\n' \
  'define BuildPackage' \
  'endef' \
  > "$workdir/openwrt/include/package.mk"

{
  printf '%s\n' \
    'include Makefile' \
    '.PHONY: package-payload' \
    'package-payload:'
  printf '\t%s\n' '$(call Package/kdae-panel/install,$(DESTDIR))'
} > "$workdir/payload.mk"

build_payload() {
  format=$1
  use_apk=$2
  destination="$workdir/$format-root"
  make -s -C "$package_dir" -f "$workdir/payload.mk" \
    TOPDIR="$workdir/openwrt" \
    PKG_BUILD_DIR="$workdir/build" \
    DESTDIR="$destination" \
    CONFIG_USE_APK="$use_apk" \
    package-payload
}

assert_present() {
  root=$1
  shift
  for path in "$@"; do
    if [ ! -f "$root/$path" ]; then
      printf 'FAIL: payload 缺少 %s\n' "$path" >&2
      exit 1
    fi
  done
}

build_payload apk y
assert_present "$workdir/apk-root" \
  usr/bin/kdae-panel \
  etc/init.d/kdae-panel \
  etc/config/kdae-panel
for path in etc/init.d/dae etc/hotplug.d/iface/90-kdae-dae; do
  if [ -e "$workdir/apk-root/$path" ]; then
    printf 'FAIL: APK payload 不应包含 %s\n' "$path" >&2
    exit 1
  fi
done

build_payload ipk ''
assert_present "$workdir/ipk-root" \
  usr/bin/kdae-panel \
  etc/init.d/kdae-panel \
  etc/config/kdae-panel \
  etc/init.d/dae \
  etc/hotplug.d/iface/90-kdae-dae

printf 'PASS: APK 只管理面板，IPK 保留 dae init/hotplug payload\n'
