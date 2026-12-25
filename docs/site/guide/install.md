# 安装与首次登录

## 准备服务器

使用采用 systemd 的 Linux amd64 或 arm64 服务器，推荐 Ubuntu 22.04+ 或 Debian 12+。准备具备 sudo 权限的 SSH 账号、Bash 和 curl。首次安装会准备 Docker Engine 和 Compose。已有生产服务时先确认端口、数据位置和维护窗口。

## 运行安装器

在目标服务器的交互终端执行，按提示选择语言和安装操作。

```bash
curl -fsSL https://raw.githubusercontent.com/mrlihx/ezpanel/main/scripts/install.sh -o ezpanel-install.sh && sudo bash ezpanel-install.sh
```

目标服务器访问 GitHub 较慢时，可用 Gitee 下载脚本。

```bash
curl -fsSL https://gitee.com/mrlihx/ezpanel/raw/main/scripts/install.sh -o ezpanel-install.sh && sudo bash ezpanel-install.sh
```

## 登录面板

1. 记录终端显示的完整地址、管理员用户名和初始密码。完整地址包含管理端口和安全入口，初始密码只显示一次。
2. 若从外网登录，在云安全组允许管理端口，来源限定为自己的管理 IP。打开终端给出的完整地址，有 IP 占位符时换成实际地址。
3. 首次直连使用 HTTP。登录后可到「设置 → 基本设置」切换网页语言，公开使用前可按[面板访问控制](security.md#配置面板访问地址)配置 HTTPS。
4. 前往「应用商店」安装需要的运行环境或数据库。可在[网站](websites.md)或[数据库](databases.md)章节按任务继续。

## 检查服务与升级

| 问题 | 检查方式 |
| --- | --- |
| 打开终端运维菜单 | 运行 `sudo ezpanel`，编号和完整命令见[终端运维菜单](#终端运维菜单) |
| 忘了入口或用户名 | `sudo ezpanel info` |
| 忘了密码 | `sudo ezpanel reset-password`，按提示输入新密码 |
| 登录地址打不开 | 先运行 `sudo ezpanel ready`，再核对监听地址、完整入口和云安全组 |
| 面板启动失败 | `sudo ezpanel status` 或 `sudo ezpanel logs`，按日志核对缺失的依赖或文件 |
| 计划升级 | 备份业务数据，运行 `sudo ezpanel upgrade-check` 查看活动任务，再重新运行安装器 |

同版本重装、快照回滚和卸载范围见[升级、回滚与卸载](../../operations.md#升级回滚与卸载)。

## 终端运维菜单

通过 SSH 登录服务器，在交互终端运行 `sudo ezpanel`。已用 root 登录时直接运行 `ezpanel`。输入菜单编号并回车，按提示补充参数。下表中的用户名、端口和来源 IP 是示例值。

| 编号 | 用途 | 对应命令或菜单操作 |
| --- | --- | --- |
| `1` | 查看面板地址、用户名和版本 | `sudo ezpanel info` |
| `2` | 查看面板服务状态 | `sudo ezpanel status` |
| `3` | 启动面板 | `sudo ezpanel start` |
| `4` | 停止面板 | `sudo ezpanel stop` |
| `5` | 重启面板 | `sudo ezpanel restart` |
| `6` | 查看面板日志 | `sudo ezpanel logs`，持续查看用 `sudo ezpanel logs --follow` |
| `7` | 修改管理员用户名 | `sudo ezpanel reset-username --username admin_new` |
| `8` | 重置管理员密码并注销旧会话 | `sudo ezpanel reset-password`，按提示输入新密码 |
| `9` | 修改面板管理端口 | `sudo ezpanel reset-port --port 18080` |
| `10` | 重设安全入口，留空时随机生成 | `sudo ezpanel reset-entry`，指定入口可加 `--entry newentry` |
| `11` | 开启或关闭面板外网直连 | `sudo ezpanel external-access --mode on` 或 `sudo ezpanel external-access --mode off` |
| `12` | 解除指定来源 IP 的面板登录锁定 | `sudo ezpanel unlock-login --ip 192.0.2.10` |
| `13` | 移除面板的 User-Agent 限制 | `sudo ezpanel clear-ua` |
| `14` | 移除初始管理员的动态口令认证 | `sudo ezpanel disable-totp` |
| `15` | 移除面板绑定域名 | `sudo ezpanel clear-domain` |
| `16` | 关闭面板原生 TLS | `sudo ezpanel disable-ssl` |
| `17` | 打开面板升级流程 | `sudo ezpanel upgrade` |
| `19` | 查看命令帮助 | `ezpanel help` |
| `20` | 切换并保存终端菜单语言 | 选择 `20`，再输入 `1` 选英文或 `2` 选简体中文 |
| `98` | 彻底卸载，清理清单中的面板资源及数据 | `sudo ezpanel purge`，先用 `sudo ezpanel purge --preview` 核对清单 |
| `99` | 普通卸载，移除面板程序及服务并保留数据 | `sudo ezpanel uninstall` |
| `0` | 退出菜单 | 在菜单输入 `0` 并回车 |
| `?` | 重新显示菜单 | 在菜单输入 `?` 并回车 |

卸载前核对[清理范围](../../operations.md#卸载前选择清理范围)。面板就绪检测、升级检查及其他可直接执行的命令见[常用 CLI 运维命令](../../operations.md#常用-cli-运维命令)。

## 首次部署需要记下什么

| 项目 | 示例 | 用途 |
| --- | --- | --- |
| 面板管理地址 | `http://203.0.113.10:18081/示例入口` | 仅展示地址各部分，实际以安装终端给出的完整地址为准。 |
| 管理员用户名 | 安装终端显示的账号 | 初始密码只显示一次，和账号一并保存到密码管理器。 |
| 主机架构和安装目录 | `uname -m`、默认 `/opt/ezpanel` | 当启动失败、升级或恢复时，用于核对软件包架构与路径。 |
| 管理和业务端口 | 面板安装给出的 TCP 端口，站点常用 80、443 | 按实际服务分别放行。先限制面板管理端口的来源，再从管理网络打开完整入口。 |

系统服务显示运行后，可用 `sudo ezpanel ready` 看面板是否就绪。网页登录后确认「概览」显示预期主机和版本，再按实际需求安装 OpenResty、语言环境或数据库实例。应用商店刚提交的安装任务需要等任务日志完成。

## 按症状排查安装和访问

1. **安装时拉取失败**。区分安装脚本与发行包的下载失败、APT 报错和 Docker 安装失败。必要时从另一个官方地址下载脚本，或按[安装失败参考](../../operations.md#安装失败时)检查软件源和 Docker Compose。
2. **服务启动失败**。先看 `sudo ezpanel status`，再用 `sudo ezpanel logs` 找第一条错误。若 Systemd 报 `203/EXEC`，检查可执行文件、架构、权限和服务实际的 `ExecStart`。
3. **本地就绪，远程连接超时**。先通过 SSH 查看监听端口，再按浏览器的访问路径逐一检查云安全组、主机防火墙、代理以及解析地址。
4. **浏览器有响应，但进不了登录页**。复制 `sudo ezpanel info` 给出的完整入口，核对协议和路径。如果通过代理访问，再检查配置的公开地址与代理收到的主机名是否一致。

## 升级前后核对

升级前备份站点、数据库与应用持久化数据，并检查活动任务。升级完成后先验证面板就绪、登录和已知站点，再核对节点、备份任务与服务状态。若需要用面板快照回滚，先阅读[快照恢复范围](../../operations.md#从升级快照回滚)，确认当前面板数据及安装目录下的业务数据已妥善备份。
