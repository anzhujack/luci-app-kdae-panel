# DAE 在 WAN 上线后重新探测接口

## 背景

OpenWrt 会在启动早期拉起 procd 服务,PPPoE 则要等链路建立和认证完成后才创建三层设备。当前软件包把 DAE 的启动顺序设为 `START=90`,`openwrt/kdae-panel/files/dae.init` 没有等待 WAN,也没有监听后续接口事件。

配置使用 `wan_interface: auto` 时,dae 在构建控制面时一次性解析 `auto`:扫描携带默认路由的接口(`common.GetDefaultIfnames`),PPPoE 未拨通时得到空列表且不报错。dae 照常启动、WAN 绑定为空,也不会为 WAN 注册任何接口监听,此后 `pppoe-wan` 出现也不会被绑定——错误状态一直保留,直到控制面重建。

运行期间的 PPPoE 重连与此不同:dae 自带 `InterfaceManager`(netlink `LinkSubscribe`),启动时解析到的接口名注册了回调,同名接口删除后重建会自动重挂 eBPF。官方 v1.0.0 起与 kdae 分支都有这套机制,v0.9.0 有内联的等价实现。因此运行期重连多数情况下 dae 能自愈,本修复对它只是兜底;真正非修不可的是开机竞态,而只增加开机延时覆盖不了"WAN 何时可用没有稳定边界"这个本质。

## 目标

kdae 软件包监听逻辑接口 `wan` 的 `ifup` 事件。WAN 稳定后:运行中的 DAE 执行无损 reload——dae 的 reload 与启动共用控制面构建路径,会重新解析 `auto`、重新绑定接口并重新注册监听;停着但**开了自启动**的 DAE 执行 start 拉起。开机竞态下 dae 通常是"运行中但 WAN 绑定为空"(空解析不阻止启动),reload 修它;自启动开着却没在跑的属于启动失败或异常退出,WAN 就绪后拉起正是自启动的语义。

修复需要满足这些条件:

- 覆盖路由器启动竞态,并为运行期 PPPoE 重连兜底。
- 只响应 `wan` 的 `ifup`,忽略 `ifdown`、`ifupdate`、`wan_6` 和其他接口。
- **自启动开关是唯一的拉起依据**(用户明确要求):停着且没开自启动的 DAE 绝不被任何自动化启动;停着且开着自启动的允许拉起。reload 不是拉起,不看该开关。
- 遵循 `kdae-panel.main.service_name`,不把服务名写死为 `dae`。
- 不阻塞 netifd 的 hotplug 调用链。
- 不修改 DAE 配置格式,也不增加 LuCI 设置项。

已知局限:逻辑接口名写死为 `wan`。多 WAN 或接口名非 `wan` 的环境不在覆盖范围——为它们引入配置项与"不增加设置项"的目标冲突,而 OpenWrt 默认拨号接口就叫 `wan`。

## 方案选择

### 软件包内置 iface hotplug

新增一个由 `kdae-panel` 软件包管理的 iface hotplug 脚本,安装到 `/etc/hotplug.d/iface/90-kdae-dae`。脚本精确检查 `ACTION=ifup` 与 `INTERFACE=wan`,适合当前需求。fw4 自带的 `/etc/hotplug.d/iface/20-firewall` 是同一模式的现成参照。

### 恢复动作:运行中 reload,停着看自启动开关

dae 的 reload(SIGUSR1)与启动共用 `newControlPlaneWithMode`:重新读配置、重新跑 `auto` 解析、重新绑定接口并重新注册接口监听,且不中断存量连接。restart 则会断掉所有进行中的连接——`dae.init` 的 `reload_service` 注释写的就是这一点。

运行中的服务无论是否开自启动都 reload(reload 不拉起任何东西);restart 只作为"reload 失败且服务**仍在运行**"的兜底——再查一次 `running` 是竞态防护,防止 reload 因服务恰好被停而失败时兜底分支把它拉回来。停着的服务只看自启动开关:`enabled` 则 start,否则不碰。

`dae reload` CLI 读 `/var/run/dae.pid`、同步等待重载结果(上限 60 秒)、失败时非零退出,分支条件清晰可测。

### 不用 procd 的通用接口触发器

`procd_add_interface_trigger "interface.*" "wan" ...` 只能按逻辑接口名过滤。它会同时收到接口的 down、up 和 update 事件,DAE 可能在 WAN 尚未恢复时重启,PPPoE 建链过程中也可能重复重启。

### 不用固定开机延时

在 `dae.init` 里等待固定时间只能缓解开机竞态,不能处理运行期间的 PPPoE 重连。不同线路的建链时间也不相同,延时值没有稳定边界。

## 文件与职责

`openwrt/kdae-panel/files/dae.hotplug` 负责识别 WAN 上线事件并让 DAE 重新探测接口。它不负责启动顺序、配置解析或网络探测之外的服务管理。

`openwrt/kdae-panel/Makefile` 把脚本以可执行文件安装到 `/etc/hotplug.d/iface/90-kdae-dae`。

`openwrt/kdae-panel/tests/dae_hotplug_test.sh` 覆盖事件过滤、自启动开关分支、自定义服务名、WAN 状态复查和 reload/start/restart 分支;`openwrt/kdae-panel/tests/dae_init_upgrade_test.sh` 覆盖 `dae.init` 的升级守卫。测试通过临时命令目录与函数桩模拟 OpenWrt 环境,不访问宿主机的 UCI 或服务。

`.github/workflows/ci.yml` 与 `.github/workflows/release.yml` 运行 shell 测试,避免发布路径绕过该检查。`.github/workflows/openwrt.yml` 的 ipk/apk 内容校验清单加入 `/etc/hotplug.d/iface/90-kdae-dae`。

`docs/openwrt.md` 说明触发条件、三秒等待、reload/restart 分支、日志标签和对连接的影响。

## 事件流

hotplug 脚本先检查事件:

```text
ACTION=ifup
INTERFACE=wan
```

任一条件不满足就立即退出。条件满足后,脚本从 UCI 读取 `kdae-panel.main.service_name`,空值按 `dae` 处理,并定位 `/etc/init.d/<service_name>`。服务脚本不存在、不可执行,或者服务既没在运行也没开自启动时不再继续。

后续工作放进后台子进程并重定向标准流,hotplug 主调用立即返回。必须后台化的依据:netifd 对 iface hotplug 是全局单任务串行队列,fork+exec `/sbin/hotplug-call` 后只等待该子进程退出——不建管道、不读输出,前台等待会挡住所有接口的后续事件;`hotplug-call` 逐个 source 脚本、退出时不等待后台任务,因此子进程放进后台即可解除阻塞,重定向输出是卫生习惯而非解除阻塞的条件。

后台进程等待三秒,再通过 `ubus call network.interface.wan status` 读取状态。只有 `up=true` 且 `l3_device` 非空时才记录日志并执行恢复:

```text
wan ifup(且服务在运行或开了自启动)
  → 等待三秒
  → 读取 up 和 l3_device
  → running? 是 → logger → reload;失败且仍在 running → restart 兜底
            否 → enabled? 是 → logger → start 拉起
                          否 → 不碰
```

三秒等待给 `ifup` 之后路由等状态的收敛留出余量;同一事件里 fw4 的 `20-firewall` 按文件名顺序先于本脚本在前台执行完毕,防火墙 reload 不依赖这三秒。WAN 在等待期间再次掉线时,状态检查失败,DAE 保持原状,等待下一次 `ifup`。

## 服务语义

自启动开关(`enabled`)是用户表达"这台机器上 dae 该不该自己跑"的唯一信号,这是用户的明确要求。由此得出三条分支:

- **运行中 → reload。** reload 不"拉起"任何东西,它只让一个已经在跑的 dae 重新探测接口,与配置保存、Geo 更新走的 `dae reload` 是同一语义,因此不看自启动开关。
- **停着且开自启动 → start。** 自启动开着却没在跑,属于启动失败或异常退出(面板的停止操作会连带 disable),WAN 就绪后把它带回来正是自启动的语义。这同时覆盖了"启动早于 WAN 且启动失败"的场景。
- **停着且没开自启动 → 不碰。** 手工停掉并 disable 的服务必须保持停止。

reload 失败且服务仍在运行时退回 restart:恢复路径的目标是"一个已经重新探测过接口的 dae",reload 失败后放着不管,就回到了本设计要修的状态。restart 前再查一次 `running` 是竞态防护——reload 因服务恰好被停而失败时,兜底分支交还给上面的自启动规则,不自作主张。

同一条规则也约束包升级路径,见"打包与升级"。

## 并发与重复事件

脚本只处理 `ifup`。netifd 在 PPPoE 建链时还会发送 `ifupdate` 和 `wan_6` 事件,这些事件不会进入恢复路径。netifd 自身对同接口的 hotplug 事件有队列去重(每接口至多一个在排队、一个在执行),同一会话重复 `ifup` 并不常见;即便发生,重复动作是无损 reload,代价可接受。为未观察到的异常增加常驻状态、时间戳或锁文件,会让启动恢复路径更难排查,本设计保留无状态实现。

## 可测试性

生产脚本允许用 `KDAE_INIT_DIR` 覆盖默认的 `/etc/init.d`,其余命令通过 `PATH` 解析。OpenWrt 的 `/sbin/hotplug-call` 已设置包含 `/usr/sbin:/usr/bin:/sbin:/bin` 的 PATH;测试则把 `uci`、`ubus`、`jsonfilter`、`logger`、`sleep` 和服务脚本替换为临时桩,并以 `. 脚本; wait` 的方式等待后台子进程结束,使断言同步化。

测试至少覆盖:

- `lan/ifup` 不动作。
- `wan/ifdown` 与 `wan/ifupdate` 不动作。
- 停着且没开自启动的服务不被触碰。
- 停着且开自启动的服务恰好 start 一次,不 reload 不 restart。
- 运行中但被 disable 的服务照样 reload。
- `wan` 未 up 或没有 `l3_device` 时不动作。
- `wan/ifup`、服务在运行、WAN 就绪时恰好调用一次 reload,不调用 restart。
- reload 失败且服务仍在运行时退回 restart。
- reload 失败且服务同时被停掉时不 restart。
- 自定义 `service_name` 时调用对应的 init 脚本。
- hotplug 脚本能通过 `sh -n`。
- Makefile 把脚本安装到约定路径。

`dae.init` 的升级守卫单独一份测试(`dae_init_upgrade_test.sh`),桩掉 rc.common/procd 的依赖后覆盖:`PKG_UPGRADE=1` 且未 enabled 时 `start_service` 不启动;`PKG_UPGRADE=1` 且 enabled 时照常启动;手动 start(无 `PKG_UPGRADE`)不受自启动开关影响;`sh -n` 通过。

## 打包与升级

hotplug 脚本属于 `kdae-panel` 软件包,不列为 conffile。升级软件包会更新它,卸载软件包会删除它,不留下失去维护的网络钩子。现有用户安装含此修复的新版本后无需新增 UCI 配置;下一次 `wan ifup` 开始生效。

设备验证时暴露了包升级路径的同类缺陷:OpenWrt 的 `default_prerm`/`default_postinst` 对包内每个 init 脚本无条件执行 `stop`/`start`(`/lib/functions.sh`,24.10 与 main 一致;apk 的 post-upgrade 包装器同样导出 `PKG_UPGRADE=1`),因此每次升级 `kdae-panel` 都会把手工停掉的 dae 拉起来——正是用户实机撞到的现象。修复与 hotplug 同一条规则:`dae.init` 的 `start_service` 在 `PKG_UPGRADE=1` 且未 `enabled` 时直接返回。净效果:开自启动的 dae 升级时短暂重启;没开的保持停止(推论:正在运行但没开自启动的 dae 会被升级停下,不再拉起)。`PKG_UPGRADE` 只存在于包管理器的维护脚本环境,手动 start 不受影响。

LuCI 软件包不需要修改。它仍只负责菜单入口和面板设置,WAN 生命周期属于 DAE 服务包的职责。

## 验证

自动验证运行 shell 行为测试、现有 LuCI 测试和 Go 测试。构建软件包后由 `openwrt.yml` 断言归档内存在 `/etc/hotplug.d/iface/90-kdae-dae`。

设备验证不主动断开生产 WAN。WAN 已经 up 且 dae 在运行时,受控调用已安装的 hotplug 脚本应走 reload(PID 不变,日志出现 `kdae-dae` 记录,代理与 DNS 不中断);dae 停着且没开自启动时受控触发必须毫无动作;停着且开着自启动时受控触发会把它拉起,验证前先确认这符合当下意图。用 `INTERFACE=lan` 的负向触发可以在完全不接触 dae 的情况下确认脚本在真机上可执行且过滤生效。升级守卫的实机验证就是升级本身:升级前后 dae 的运行状态只应在"开自启动"时发生"短暂重启/拉起",没开时保持原样。下一次自然 PPPoE 重连或计划重启完成真实 netifd 事件的端到端验证。
