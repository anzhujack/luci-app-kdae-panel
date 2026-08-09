#!/bin/sh
# dae.hotplug 的行为测试。
#
# 不访问宿主机的 UCI、ubus 或服务:每个用例在独立临时目录里用桩替换
# uci/ubus/jsonfilter/logger/sleep 与 init 脚本,通过 PATH 与 KDAE_INIT_DIR 注入。
# 生产里 hotplug-call 对脚本是 source 后不等后台任务;测试用 ". 脚本; wait"
# 等到后台子进程结束,让断言同步化——sleep 是桩,等待不花真实时间。

set -u

TESTS_DIR="$(cd "$(dirname "$0")" && pwd)"
PKG_DIR="$(dirname "$TESTS_DIR")"
SCRIPT="$PKG_DIR/files/dae.hotplug"
MAKEFILE="$PKG_DIR/Makefile"

failures=0

fail() {
	echo "失败: $1" >&2
	failures=$((failures + 1))
}

# 每个用例的隔离环境。布置桩命令目录与假 init 脚本,把参数化的行为
# 写进环境目录里的标记文件,桩按标记决定退出码。
setup() {
	work="$(mktemp -d)"
	stubs="$work/stubs"
	initdir="$work/init.d"
	mkdir -p "$stubs" "$initdir"

	# uci:只认 kdae-panel.main.service_name;值取自标记文件,缺省模拟未配置(-q 时退出 1)。
	cat > "$stubs/uci" <<EOF
#!/bin/sh
if [ -s "$work/uci_service_name" ]; then
	cat "$work/uci_service_name"
	exit 0
fi
exit 1
EOF

	# ubus:输出标记文件里的接口状态 JSON。
	cat > "$stubs/ubus" <<EOF
#!/bin/sh
echo "\$*" >> "$work/ubus_calls"
cat "$work/ubus_status"
EOF

	# jsonfilter:只实现本脚本用到的两个表达式。
	cat > "$stubs/jsonfilter" <<'EOF'
#!/bin/sh
json="$(cat)"
case "$2" in
"@.up")
	printf '%s\n' "$json" | grep -o '"up":[a-z]*' | head -n1 | cut -d: -f2
	;;
"@.l3_device")
	printf '%s\n' "$json" | grep -o '"l3_device":"[^"]*"' | head -n1 | cut -d'"' -f4
	;;
esac
EOF

	cat > "$stubs/logger" <<EOF
#!/bin/sh
echo "\$*" >> "$work/logger_calls"
EOF

	# sleep 是桩:记录调用但不真等,测试因此不花三秒。
	cat > "$stubs/sleep" <<EOF
#!/bin/sh
echo "\$*" >> "$work/sleep_calls"
EOF

	chmod +x "$stubs"/*

	# 默认状态:WAN 已就绪。
	printf '{"up":true,"l3_device":"pppoe-wan"}\n' > "$work/ubus_status"
}

# 假 init 脚本:记录每个子命令,按标记文件决定 enabled/running/reload 的结果。
# stop_during_reload 模拟 reload 进行中服务被人停掉:reload 失败且 running 消失。
write_init() {
	name="$1"
	cat > "$initdir/$name" <<EOF
#!/bin/sh
echo "\$1" >> "$work/init_calls"
case "\$1" in
enabled) [ ! -e "$work/disabled" ] ;;
running) [ -e "$work/running" ] ;;
reload)
	[ -e "$work/stop_during_reload" ] && rm -f "$work/running"
	[ ! -e "$work/reload_fails" ]
	;;
*) : ;;
esac
EOF
	chmod +x "$initdir/$name"
}

teardown() {
	rm -rf "$work"
}

# 以 hotplug-call 的方式执行脚本(source),随后 wait 等后台子进程结束。
run_hotplug() {
	ACTION="$1" INTERFACE="$2" KDAE_INIT_DIR="$initdir" \
		PATH="$stubs:$PATH" sh -c ". '$SCRIPT'; wait"
}

count_calls() {
	[ -f "$work/init_calls" ] || { echo 0; return; }
	grep -c "^$1\$" "$work/init_calls"
}

# --- 用例 ---

test_ignores_other_interface() {
	setup; write_init dae
	run_hotplug ifup lan
	[ ! -f "$work/init_calls" ] || fail "lan/ifup 不该触碰 init 脚本"
	teardown
}

test_ignores_other_actions() {
	setup; write_init dae
	run_hotplug ifdown wan
	run_hotplug ifupdate wan
	[ ! -f "$work/init_calls" ] || fail "wan/ifdown 与 wan/ifupdate 不该触碰 init 脚本"
	teardown
}

test_missing_init_script() {
	setup
	run_hotplug ifup wan
	[ ! -f "$work/init_calls" ] || fail "init 脚本不存在时不该有动作"
	teardown
}

# 停着且没开自启动的服务绝不拉起:disable 表达的就是"这台机器上它不该自己跑"。
test_stopped_disabled_untouched() {
	setup; write_init dae
	: > "$work/disabled"
	run_hotplug ifup wan
	[ ! -f "$work/init_calls" ] || ! grep -qE '^(start|restart|reload)$' "$work/init_calls" \
		|| fail "停着且未开自启动的服务不该被触碰"
	teardown
}

# 自启动开着的服务停着,说明启动失败或异常退出:WAN 就绪后拉起正是自启动的语义。
test_stopped_enabled_starts_once() {
	setup; write_init dae
	run_hotplug ifup wan
	[ "$(count_calls start)" = 1 ] || fail "停着且开自启动的服务应恰好 start 一次"
	[ "$(count_calls reload)" = 0 ] || fail "未运行的服务不该 reload"
	[ "$(count_calls restart)" = 0 ] || fail "start 拉起时不该 restart"
	grep -q kdae-dae "$work/logger_calls" 2>/dev/null || fail "拉起应以 kdae-dae 标签记录日志"
	teardown
}

# reload 不是拉起:运行中但被 disable 的服务照样 reload。
test_running_but_disabled_still_reloads() {
	setup; write_init dae
	: > "$work/running"
	: > "$work/disabled"
	run_hotplug ifup wan
	[ "$(count_calls reload)" = 1 ] || fail "运行中的服务不论 enabled 与否都该 reload"
	[ "$(count_calls restart)" = 0 ] || fail "reload 成功后不该 restart"
	teardown
}

test_wan_not_up() {
	setup; write_init dae
	: > "$work/running"
	printf '{"up":false,"l3_device":"pppoe-wan"}\n' > "$work/ubus_status"
	run_hotplug ifup wan
	[ "$(count_calls reload)" = 0 ] || fail "WAN 未 up 时不该 reload"
	[ "$(count_calls restart)" = 0 ] || fail "WAN 未 up 时不该 restart"
	[ -f "$work/ubus_calls" ] || fail "WAN 未 up 用例应当查询过 ubus"
	teardown
}

test_wan_without_l3_device() {
	setup; write_init dae
	: > "$work/running"
	printf '{"up":true}\n' > "$work/ubus_status"
	run_hotplug ifup wan
	[ "$(count_calls reload)" = 0 ] || fail "没有 l3_device 时不该 reload"
	[ "$(count_calls restart)" = 0 ] || fail "没有 l3_device 时不该 restart"
	teardown
}

test_running_service_reloads_once() {
	setup; write_init dae
	: > "$work/running"
	run_hotplug ifup wan
	[ "$(count_calls reload)" = 1 ] || fail "运行中的服务应恰好 reload 一次"
	[ "$(count_calls restart)" = 0 ] || fail "reload 成功后不该 restart"
	grep -q kdae-dae "$work/logger_calls" 2>/dev/null || fail "应当以 kdae-dae 标签记录日志"
	[ -f "$work/sleep_calls" ] || fail "应当先等待再复查状态"
	teardown
}

test_reload_failure_falls_back_to_restart() {
	setup; write_init dae
	: > "$work/running"
	: > "$work/reload_fails"
	run_hotplug ifup wan
	[ "$(count_calls reload)" = 1 ] || fail "应当先尝试 reload"
	[ "$(count_calls restart)" = 1 ] || fail "reload 失败且服务仍在运行时应退回 restart"
	teardown
}

# reload 失败的同时服务被人停掉:restart 兜底必须让位,不能把停掉的服务拉起来。
test_reload_failure_after_stop_leaves_service_alone() {
	setup; write_init dae
	: > "$work/running"
	: > "$work/reload_fails"
	: > "$work/stop_during_reload"
	run_hotplug ifup wan
	[ "$(count_calls reload)" = 1 ] || fail "应当先尝试 reload"
	[ "$(count_calls restart)" = 0 ] || fail "服务已被停掉时不该 restart"
	teardown
}

test_custom_service_name() {
	setup; write_init daed
	printf 'daed\n' > "$work/uci_service_name"
	: > "$work/running"
	run_hotplug ifup wan
	[ "$(count_calls reload)" = 1 ] || fail "自定义 service_name 应调用对应 init 脚本"
	teardown
}

test_script_parses() {
	sh -n "$SCRIPT" || fail "dae.hotplug 未通过 sh -n"
}

test_makefile_installs_hotplug() {
	grep -q 'hotplug.d/iface/90-kdae-dae' "$MAKEFILE" \
		|| fail "Makefile 未把脚本安装到 /etc/hotplug.d/iface/90-kdae-dae"
	grep -q 'INSTALL_BIN) ./files/dae.hotplug' "$MAKEFILE" \
		|| fail "Makefile 未以可执行文件安装 dae.hotplug"
}

[ -f "$SCRIPT" ] || { echo "缺少 $SCRIPT" >&2; exit 1; }

test_ignores_other_interface
test_ignores_other_actions
test_missing_init_script
test_stopped_disabled_untouched
test_stopped_enabled_starts_once
test_running_but_disabled_still_reloads
test_wan_not_up
test_wan_without_l3_device
test_running_service_reloads_once
test_reload_failure_falls_back_to_restart
test_reload_failure_after_stop_leaves_service_alone
test_custom_service_name
test_script_parses
test_makefile_installs_hotplug

if [ "$failures" -gt 0 ]; then
	echo "dae_hotplug_test: $failures 个断言失败" >&2
	exit 1
fi
echo "dae_hotplug_test: 全部通过"
