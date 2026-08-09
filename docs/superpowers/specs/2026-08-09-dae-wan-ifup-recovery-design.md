# DAE 在 WAN 上线后重新绑定接口

## 背景

OpenWrt 会在启动早期拉起 procd 服务，PPPoE 则要等链路建立和认证完成后才创建三层设备。当前软件包把 DAE 的启动顺序设为 `START=90`，`openwrt/kdae-panel/files/dae.init` 没有等待 WAN，也没有监听后续接口事件。配置使用 `wan_interface: auto` 时，DAE 可能在 `pppoe-wan` 出现前完成接口探测，之后一直保留错误状态，直到服务被重启。

同一问题也会在运行期间的 PPPoE 重连后出现。只增加开机延时无法覆盖这条路径，固定延时也无法保证 WAN 已经可用。

## 目标

kdae 软件包监听逻辑接口 `wan` 的 `ifup` 事件。WAN 稳定后，软件包重启已经启用的 DAE 服务，让 DAE 重新探测接口并重挂 eBPF 与透明代理状态。

修复需要满足这些条件：

- 覆盖路由器启动和运行期间的 PPPoE 重连。
- 只响应 `wan` 的 `ifup`，忽略 `ifdown`、`ifupdate`、`wan_6` 和其他接口。
- DAE 没有启用时不启动它。
- 遵循 `kdae-panel.main.service_name`，不把服务名写死为 `dae`。
- 不阻塞 netifd 的 hotplug 调用链。
- 不修改 DAE 配置格式，也不增加 LuCI 设置项。

## 方案选择

### 软件包内置 iface hotplug

新增一个由 `kdae-panel` 软件包管理的 iface hotplug 脚本，安装到 `/etc/hotplug.d/iface/90-kdae-dae`。脚本精确检查 `ACTION=ifup` 与 `INTERFACE=wan`，适合当前需求。

### 不用 procd 的通用接口触发器

`procd_add_interface_trigger "interface.*" "wan" ...` 只能按逻辑接口名过滤。它会同时收到接口的 down、up 和 update 事件，DAE 可能在 WAN 尚未恢复时重启，PPPoE 建链过程中也可能重复重启。

### 不用固定开机延时

在 `dae.init` 里等待固定时间只能缓解开机竞态，不能处理运行期间的 PPPoE 重连。不同线路的建链时间也不相同，延时值没有稳定边界。

## 文件与职责

`openwrt/kdae-panel/files/dae.hotplug` 负责识别 WAN 上线事件并重启 DAE。它不负责启动顺序、配置解析或网络探测之外的服务管理。

`openwrt/kdae-panel/Makefile` 把脚本以可执行文件安装到 `/etc/hotplug.d/iface/90-kdae-dae`。

`openwrt/kdae-panel/tests/dae_hotplug_test.sh` 覆盖事件过滤、禁用状态、自定义服务名、WAN 状态复查和重启动作。测试通过临时命令目录模拟 OpenWrt 命令，不访问宿主机的 UCI 或服务。

`.github/workflows/ci.yml` 与 `.github/workflows/release.yml` 运行 shell 测试，避免发布路径绕过该检查。

`docs/openwrt.md` 说明触发条件、三秒等待、日志标签和服务重启对连接的影响。

## 事件流

hotplug 脚本先检查事件：

```text
ACTION=ifup
INTERFACE=wan
```

任一条件不满足就立即退出。条件满足后，脚本从 UCI 读取 `kdae-panel.main.service_name`，空值按 `dae` 处理，并定位 `/etc/init.d/<service_name>`。服务脚本不存在、不可执行或没有启用时不再继续。

后续工作放进后台子进程，hotplug 主调用立即返回。后台进程等待三秒，再通过 `ubus call network.interface.wan status` 读取状态。只有 `up=true` 且 `l3_device` 非空时才记录日志并执行服务重启：

```text
wan ifup
  → 等待三秒
  → 读取 up 和 l3_device
  → logger -t kdae-dae
  → /etc/init.d/<service_name> restart
```

三秒等待给默认路由和防火墙 reload 留出时间。WAN 在这段时间内再次掉线时，状态检查失败，DAE 保持原状。

## 服务语义

脚本检查的是 `enabled`，不是 `running`。已启用但未运行的 DAE 可能正是因为启动早于 WAN 而失败，`ifup` 后执行 restart 可以恢复它。用户明确禁用 DAE 后，WAN 事件不会把它重新拉起。

PPPoE 重连已经中断了大部分外部连接，restart 仍会短暂影响新建的代理流量，并可能打断不依赖 WAN 的存量转发，因此文档需要明确说明这一点。正常配置保存和 Geo 更新仍走现有的 `dae reload`，不改成 restart。

## 并发与重复事件

脚本只处理 `ifup`。当前 netifd 在 PPPoE 建链时还会发送 `ifupdate` 和 `wan_6` 事件，这些事件不会进入重启路径，因此不需要额外锁或去抖进程。

如果系统为同一个 `wan` 会话重复发送两个 `ifup`，可能发生两次 restart。这个情况不在当前已观察到的事件序列中；为未出现的异常增加常驻状态、时间戳或锁文件，会让启动恢复路径更难排查。本设计保留无状态实现。

## 可测试性

生产脚本允许用 `KDAE_INIT_DIR` 覆盖默认的 `/etc/init.d`，其余命令通过 `PATH` 解析。OpenWrt 的 `/sbin/hotplug-call` 已设置包含 `/usr/sbin:/usr/bin:/sbin:/bin` 的 PATH；测试则把 `uci`、`ubus`、`jsonfilter`、`logger`、`sleep` 和服务脚本替换为临时桩。

测试至少覆盖：

- `lan/ifup` 不重启。
- `wan/ifdown` 与 `wan/ifupdate` 不重启。
- DAE 未启用时不重启。
- `wan` 未 up 或没有 `l3_device` 时不重启。
- `wan/ifup`、服务已启用且 WAN 就绪时恰好调用一次 restart。
- 自定义 `service_name` 时调用对应的 init 脚本。
- hotplug 脚本能通过 `sh -n`。
- Makefile 把脚本安装到约定路径。

## 打包与升级

hotplug 脚本属于 `kdae-panel` 软件包，不列为 conffile。升级软件包会更新它，卸载软件包会删除它，不留下失去维护的网络钩子。现有用户安装含此修复的新版本后无需新增 UCI 配置；下一次 `wan ifup` 开始生效。

LuCI 软件包不需要修改。它仍只负责菜单入口和面板设置，WAN 生命周期属于 DAE 服务包的职责。

## 验证

自动验证运行 shell 行为测试、现有 LuCI 测试和 Go 测试。构建软件包后检查归档内存在 `/etc/hotplug.d/iface/90-kdae-dae` 且文件可执行。

设备验证不主动断开生产 WAN。可以在 WAN 已经 up 时用受控环境调用已安装的 hotplug 脚本，确认 DAE PID 变化、日志出现 `kdae-dae` 记录，并检查代理和 DNS 恢复。下一次自然 PPPoE 重连或计划重启完成真实 netifd 事件的端到端验证。
