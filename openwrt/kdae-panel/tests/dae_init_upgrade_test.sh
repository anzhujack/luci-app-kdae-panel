#!/bin/sh
# dae.init 升级守卫的行为测试。
#
# OpenWrt 的 default_postinst 会无条件 start 包内每个 init 脚本(default_prerm
# 无条件 stop),PKG_UPGRADE=1 只存在于 opkg/apk 的升级维护脚本环境。守卫的
# 契约:升级路径上只有开了自启动的 dae 才会被启动;手动 start 不受影响。
#
# 测试在子 shell 里 source dae.init(只取函数定义),用桩替换 rc.common 与
# procd 提供的 config_load/config_get/enabled/procd_* 及 mount,不碰宿主机。

set -u

TESTS_DIR="$(cd "$(dirname "$0")" && pwd)"
INIT_SCRIPT="$(dirname "$TESTS_DIR")/files/dae.init"

failures=0

fail() {
	echo "失败: $1" >&2
	failures=$((failures + 1))
}

# 每个用例独立环境:假 dae 二进制与配置齐备,让守卫成为唯一变量。
setup() {
	work="$(mktemp -d)"
	printf '#!/bin/sh\n' > "$work/dae"
	chmod +x "$work/dae"
	: > "$work/config.dae"
}

teardown() {
	rm -rf "$work"
}

# 在子 shell 里布置桩、source init 脚本、执行 start_service,把 procd 调用
# 记进文件。$1 为 PKG_UPGRADE 的取值(空串表示不设),$2 为 enabled 与否。
run_start_service() {
	(
		config_load() { :; }
		config_get() {
			case "$3" in
			dae_binary) eval "$1=\"$work/dae\"" ;;
			dae_config) eval "$1=\"$work/config.dae\"" ;;
			*) eval "$1=\"\${4:-}\"" ;;
			esac
		}
		enabled() { [ -e "$work/enabled" ]; }
		procd_open_instance() { echo open >> "$work/procd_calls"; }
		procd_set_param() { :; }
		procd_close_instance() { echo close >> "$work/procd_calls"; }
		mount() { :; }
		if [ -n "$1" ]; then
			PKG_UPGRADE="$1"
		fi
		[ "$2" = enabled ] && : > "$work/enabled"
		. "$INIT_SCRIPT"
		start_service
	) >/dev/null 2>&1
}

test_upgrade_disabled_does_not_start() {
	setup
	run_start_service 1 disabled
	[ ! -f "$work/procd_calls" ] || fail "升级且未开自启动时不该启动 dae"
	teardown
}

test_upgrade_enabled_starts() {
	setup
	run_start_service 1 enabled
	grep -q open "$work/procd_calls" 2>/dev/null || fail "升级且开了自启动时应照常启动"
	teardown
}

test_manual_start_ignores_autostart() {
	setup
	run_start_service "" disabled
	grep -q open "$work/procd_calls" 2>/dev/null || fail "手动 start 不该被自启动开关拦下"
	teardown
}

test_init_parses() {
	sh -n "$INIT_SCRIPT" || fail "dae.init 未通过 sh -n"
}

[ -f "$INIT_SCRIPT" ] || { echo "缺少 $INIT_SCRIPT" >&2; exit 1; }

test_upgrade_disabled_does_not_start
test_upgrade_enabled_starts
test_manual_start_ignores_autostart
test_init_parses

if [ "$failures" -gt 0 ]; then
	echo "dae_init_upgrade_test: $failures 个断言失败" >&2
	exit 1
fi
echo "dae_init_upgrade_test: 全部通过"
