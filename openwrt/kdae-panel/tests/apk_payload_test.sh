#!/bin/sh
set -eu

script_dir=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
package_dir=$(CDPATH= cd -- "$script_dir/.." && pwd)
workdir=$(mktemp -d "${TMPDIR:-/tmp}/kdae-apk-payload.XXXXXX")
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

printf '%s\n' \
  'CONFIG_USE_APK := y' \
  'include Makefile' \
  '.PHONY: apk-payload' \
  'apk-payload:' \
  '	$(call Package/kdae-panel/install,$(DESTDIR))' \
  > "$workdir/payload.mk"

make -s -C "$package_dir" -f "$workdir/payload.mk" \
  TOPDIR="$workdir/openwrt" \
  PKG_BUILD_DIR="$workdir/build" \
  DESTDIR="$workdir/root" \
  apk-payload

for path in \
  usr/bin/kdae-panel \
  etc/init.d/kdae-panel \
  etc/config/kdae-panel
do
  if [ ! -f "$workdir/root/$path" ]; then
    printf 'FAIL: APK payload 缺少 %s\n' "$path" >&2
    exit 1
  fi
done

if [ -e "$workdir/root/etc/init.d/dae" ]; then
  printf 'FAIL: APK payload 不应包含 etc/init.d/dae\n' >&2
  exit 1
fi

printf 'PASS: APK payload 只包含面板服务，不包含 etc/init.d/dae\n'
