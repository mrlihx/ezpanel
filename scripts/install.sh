#!/bin/bash
# 普通卸载保留业务，彻底卸载由已安装的面板程序读取本机记录后执行。
set -Eeuo pipefail
umask 077
github_repo=https://github.com/mrlihx/ezpanel
github_api=https://api.github.com/repos/mrlihx/ezpanel/releases
gitee_repo=https://gitee.com/mrlihx/ezpanel
gitee_api=https://gitee.com/api/v5/repos/mrlihx/ezpanel/releases
version_pattern='^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-r[1-9][0-9]*)?$'

# ── 终端样式与输出辅助 ─────────────────────────────────────────────────────
if [[ -t 1 && -z ${NO_COLOR:-} ]]; then
  C_RESET=$'\033[0m'
  C_BOLD=$'\033[1m'
  C_DIM=$'\033[2m'
  C_CYAN=$'\033[36m'
  C_BLUE=$'\033[34m'
  C_GREEN=$'\033[32m'
  C_YELLOW=$'\033[33m'
  C_RED=$'\033[31m'
  C_WHITE=$'\033[97m'
else
  C_RESET='' C_BOLD='' C_DIM='' C_CYAN='' C_BLUE='' C_GREEN='' C_YELLOW='' C_RED='' C_WHITE=''
fi

# 安装脚本可独立下载执行，词条随脚本携带。
install_language=en
install_text() {
  local code=$1 en zh
  shift
  case "$code" in
    error_prefix)
      en='Error: %s'
      zh='错误：%s' ;;
    missing_argument)
      en='%s requires a value.'
      zh='%s 缺少参数' ;;
    empty_release)
      en='The release version cannot be empty.'
      zh='发布版本不能为空' ;;
    unknown_argument)
      en='Unknown argument: %s'
      zh='未知参数 %s' ;;
    unknown_action)
      en='Unknown action.'
      zh='未知操作' ;;
    release_mode_conflict)
      en='Choose either a local release directory or a release URL.'
      zh='本地目录与下载地址只能选择一种' ;;
    invalid_release_source)
      en='Choose auto, github, or gitee as the release source.'
      zh='更新源只能选择 auto、github 或 gitee' ;;
    release_source_action)
      en='--release-source is available for installation and upgrades.'
      zh='--release-source 仅支持安装或升级' ;;
    release_source_official)
      en='--release-source is available for official releases only.'
      zh='--release-source 仅用于官方发布源' ;;
    version_action)
      en='--version is available for installation and upgrades.'
      zh='--version 仅支持安装或升级' ;;
    version_official)
      en='--version is available for official releases only.'
      zh='--version 仅用于官方发布源' ;;
    version_format)
      en='Specify vX.Y.Z, vX.Y.Z-rN, or latest.'
      zh='请使用 vX.Y.Z、vX.Y.Z-rN 或 latest' ;;
    root_linux)
      en='Run this script as root on a Linux host.'
      zh='需要 Linux 本机 root 权限运行' ;;
    systemd_required)
      en='systemd is required.'
      zh='需要 systemd' ;;
    systemd_inactive)
      en='systemd is not running.'
      zh='systemd 未运行' ;;
    invalid_directory)
      en='Use a canonical absolute installation path without spaces.'
      zh='安装目录须为无空格的规范绝对路径' ;;
    installation_symlink)
      en='The installation directory cannot be a symbolic link.'
      zh='安装目录不能是符号链接' ;;
    dedicated_install_directory)
      en='Use a dedicated subdirectory for the panel.'
      zh='必须使用面板专用子目录' ;;
    service_conflict)
      en='ezpanel.service belongs to a different installation directory.'
      zh='ezpanel.service 属于其他安装目录，拒绝覆盖' ;;
    binary_missing)
      en='The installed EzPanel program was not found.'
      zh='未找到已安装的 EzPanel 程序' ;;
    unsupported_architecture)
      en='Release binaries are available for Linux amd64 and arm64.'
      zh='仅提供 Linux amd64/arm64 发布物' ;;
    bootstrap_missing)
      en='Installing missing download tools: %s...'
      zh='检测到缺少基础下载工具（%s），正在自动安装...' ;;
    bootstrap_install_failed)
      en='Could not install %s. Install those dependencies manually and retry.'
      zh='自动安装基础依赖（%s）失败，请手工安装后重试' ;;
    bootstrap_ready)
      en='Download tools are ready.'
      zh='基础下载工具已就绪' ;;
    dependencies_present)
      en='All required dependencies are already installed.'
      zh='系统依赖全部满足，跳过安装' ;;
    installing_dependencies)
      en='Installing missing dependencies with %s: %s...'
      zh='正在通过 %s 安装缺失依赖：%s ...' ;;
    dependency_install_failed)
      en='Could not install system dependencies. Check the package repositories.'
      zh='系统依赖安装失败，请检查系统软件源配置' ;;
    dependencies_ready)
      en='Core system dependencies are installed.'
      zh='核心系统依赖安装完成' ;;
    archive_7z_ready)
      en='Installed 7z extraction support (%s).'
      zh='已安装 7z 解压缩支持（%s）' ;;
    installing_docker)
      en='Installing Docker Engine...'
      zh='正在安装 Docker Engine...' ;;
    apt_update_failed)
      en='Could not refresh APT indexes. Check the repository errors above.'
      zh='APT 软件索引更新失败，请检查上方的软件源错误' ;;
    configuring_docker_apt)
      en='Configuring the official Docker APT repository...'
      zh='正在配置 Docker 官方 APT 软件源...' ;;
    docker_install_failed)
      en='Could not install Docker Engine. Check the distribution package repositories.'
      zh='Docker Engine 安装失败，请检查发行版软件源' ;;
    docker_commands_missing)
      en='Docker packages were installed, but docker or dockerd is missing from PATH.'
      zh='Docker 软件包已安装，但 PATH 中找不到 docker 或 dockerd' ;;
    docker_start_failed)
      en='Could not start the Docker service.'
      zh='Docker 服务启动失败' ;;
    docker_not_ready)
      en='The Docker daemon is not ready.'
      zh='Docker 守护进程未就绪' ;;
    docker_running)
      en='Docker is running.'
      zh='Docker 已启动' ;;
    installation_missing)
      en='No valid EzPanel installation was found.'
      zh='未找到有效面板安装' ;;
    uninstall_scope)
      en='Uninstall removes the panel service and binary. Websites, backups, Nginx, and databases are retained.'
      zh='仅删除面板服务和二进制程序；网站、业务备份、Nginx、数据库均保留。' ;;
    cancelled)
      en='Cancelled.'
      zh='已取消' ;;
    private_data_warning)
      en='This removes panel credentials, certificates, settings, audit logs, plugins, and snapshots.'
      zh='将丢失连接凭据、面板证书、配置、审计、插件及面板快照。' ;;
    uninstalled)
      en='EzPanel has been uninstalled. Your data and services were retained.'
      zh='EzPanel 已卸载，业务数据与业务服务已完整保留。' ;;
    snapshot_required)
      en='Specify --snapshot to roll back.'
      zh='rollback 必须指定 --snapshot' ;;
    snapshot_external)
      en='Use a snapshot from this installation directory.'
      zh='只能使用此安装目录的面板快照' ;;
    incomplete_data)
      en='The existing panel data is incomplete. Restore a complete backup before proceeding.'
      zh='发现不完整旧数据，禁止重新初始化；请先恢复完整备份' ;;
    release_missing)
      en='Neither GitHub nor Gitee has a release with all required signature files.'
      zh='GitHub 和 Gitee 均未找到含完整签名附件的发行版' ;;
    invalid_menu_option)
      en='Invalid choice: %s'
      zh='无效选项：%s' ;;
    checking_dependencies)
      en='Checking system dependencies...'
      zh='检查系统依赖...' ;;
    checking_environment)
      en='Checking the system environment...'
      zh='检查基础环境...' ;;
    environment_ready)
      en='The system environment is ready.'
      zh='基础环境已就绪' ;;
    fetching_release)
      en='Getting and verifying the release (%s / %s)...'
      zh='获取并校验发布包（%s / %s）...' ;;
    invalid_release_url)
      en='Use an HTTPS release directory URL without credentials, a query, or a fragment.'
      zh='发布地址须为无凭据的HTTPS目录' ;;
    curl_required)
      en='curl is required to download releases.'
      zh='下载需要 curl' ;;
    openssl_required)
      en='OpenSSL is required to verify official release signatures.'
      zh='验证官方发布签名需要 openssl' ;;
    invalid_signature)
      en='The official release signature is invalid. The panel was left in place.'
      zh='官方发布签名无效，未替换面板' ;;
    downloading_artifact)
      en='Downloading %s...'
      zh='正在下载 %s ...' ;;
    official_download_failed)
      en='Neither official source could provide this release.'
      zh='两个官方源均无法下载该版本' ;;
    using_fallback_source)
      en='The preferred source is unavailable. Trying the same release on the alternate source.'
      zh='首选下载地址不可用，切换至备用源下载同一版本' ;;
    signature_verified)
      en='Verified the official signature (SHA256SUMS.sig).'
      zh='官方签名验证通过 (SHA256SUMS.sig)' ;;
    sha256_required)
      en='sha256sum is required to verify the release.'
      zh='需要 sha256sum 校验发布物' ;;
    checksum_entry_invalid)
      en='The manifest must contain exactly one SHA-256 checksum for this architecture.'
      zh='清单中匹配架构的SHA-256必须有且仅有一条' ;;
    checksum_mismatch)
      en='The SHA-256 checksum does not match. The panel was left in place.'
      zh='SHA-256 不匹配，未替换面板' ;;
    checksum_verified)
      en='Verified the binary checksum (SHA-256).'
      zh='二进制校验通过 (SHA-256)' ;;
    catalog_checksum_mismatch)
      en='The official app catalog SHA-256 checksum does not match.'
      zh='官方应用目录 SHA-256 校验不匹配' ;;
    version_mismatch)
      en='The binary version differs from the release tag. The panel was left in place.'
      zh='二进制版本与发布标签不一致，未替换面板' ;;
    revision_mismatch)
      en='The binary revision differs from the release tag. The panel was left in place.'
      zh='二进制修订号与发布标签不一致，未替换面板' ;;
    binary_version_verified)
      en='Verified the binary version (%s).'
      zh='程序版本校验通过（%s）' ;;
    replacing_program)
      en='Replacing the panel binary and restarting the service...'
      zh='替换面板程序并重启服务...' ;;
    reinstall_not_ready)
      en='The reinstalled service did not pass its readiness check.'
      zh='重装后的服务未通过就绪检查' ;;
    reinstalled)
      en='Reinstalled EzPanel %s and retained the panel configuration and data.'
      zh='EzPanel %s 已重新安装，原面板配置和数据已完整保留。' ;;
    installing_program)
      en='Installing the panel program and system service...'
      zh='安装面板程序与系统服务...' ;;
    reinstall_requires_retained_data)
      en='Only data retained by a standard uninstall can be reused by install.'
      zh='只有默认卸载后的保留数据可通过 install 重新安装' ;;
    retained_data_found)
      en='Found data retained by an uninstall. It will be backed up and reused.'
      zh='发现卸载后保留数据，将完整备份并沿用配置，不重新初始化。' ;;
    upgrade_scope)
      en='The panel will stop while its data is backed up and upgraded. Websites, databases, and system packages will be kept.'
      zh='即将停止面板、备份整份私有数据并升级，不修改网站/数据库/系统软件。' ;;
    snapshot_prune_failed)
      en='Some older upgrade snapshots could not be removed.\n'
      zh='部分旧升级快照未能移除。\n' ;;
    snapshot_saved)
      en='Saved the pre-upgrade snapshot to %s.'
      zh='升级前快照已备份至 %s' ;;
    upgrade_requires_install)
      en='No existing installation was found. Use install first.'
      zh='未找到已有安装，请使用 install' ;;
    interactive_init_required)
      en='First-time setup requires an interactive terminal.'
      zh='首次初始化必须在本机交互终端运行' ;;
    nonempty_target_directory)
      en='The target directory is not empty and does not belong to an initialized panel.'
      zh='目标目录非空且不属于已初始化面板' ;;
    useradd_required)
      en='useradd is required to create the plugin service account.'
      zh='创建插件用户需要 useradd' ;;
    nologin_required)
      en='nologin is required to create the plugin service account.'
      zh='创建插件用户需要 nologin' ;;
    binary_installed)
      en='Installed to %s (symbolic link: %s).'
      zh='已安装至 %s（软链 %s）' ;;
    initializing_panel)
      en='Initializing configuration and access credentials...'
      zh='初始化面板配置与安全凭据...' ;;
    initialized)
      en='Panel initialization complete.'
      zh='面板初始化完成' ;;
    using_existing_data)
      en='Using the existing configuration and data.'
      zh='沿用已有配置与数据' ;;
    starting_panel)
      en='Starting %s and waiting for the readiness check...'
      zh='启动 %s 并等待健康检查...' ;;
    service_not_ready)
      en='The new service did not pass the panel entry and anonymous-session checks.'
      zh='新服务未通过真实入口/匿名会话就绪检查' ;;
    service_ready)
      en='The panel service is running and passed the readiness check.'
      zh='面板服务已启动并通过健康检查' ;;
    banner)
      en='\n  %sLinux server management panel · Installer%s\n'
      zh='\n  %sLinux 服务器运维面板 · 一键安装管理脚本%s\n' ;;
    dependency_installed)
      en='  %s✓%s %-10s %sInstalled%s\n'
      zh='  %s✓%s %-10s %s已安装%s\n' ;;
    dependency_missing)
      en='  %s↓%s %-10s %sMissing (%s); will install it%s\n'
      zh='  %s↓%s %-10s %s未安装（%s），将自动安装%s\n' ;;
    link_exists)
      en='Warning: %s exists and is not a symbolic link. It was kept.\n'
      zh='警告：%s 已存在且非符号链接，未覆盖。\n' ;;
    incomplete_snapshot)
      en='Cannot restore an incomplete snapshot.\n'
      zh='快照不完整，拒绝恢复。\n' ;;
    restored_service_not_ready)
      en='The files were restored, but the old service is not ready. Check journalctl -u %s. Snapshot: %s\n'
      zh='回滚文件已恢复，但旧服务未就绪，请检查 journalctl -u %s。快照：%s\n' ;;
    restored_data_only)
      en='Restored the retained data. The previous installation had no binary or unit, so the service remains stopped.\n'
      zh='已恢复原保留数据状态；原安装无二进制或 unit，服务保持停止。\n' ;;
    snapshot_restored)
      en='Restored the complete snapshot. Data from the failed version was kept in %s.\n'
      zh='已恢复完整快照，失败版本数据保留在：%s\n' ;;
    previous_program_restored)
      en='Restored the pre-reinstall program.\n'
      zh='已恢复重装前的程序。\n' ;;
    previous_service_failed)
      en='Could not restart the previous service. Check the system journal.\n'
      zh='旧服务重启失败，请检查 journal。\n' ;;
    previous_program_restore_failed)
      en='Could not restore the previous program. It was kept in %s/previous-program.\n'
      zh='恢复重装前的程序失败。原程序保留在 %s/previous-program。\n' ;;
    recovering_pre_upgrade)
      en='The operation failed. Restoring the pre-upgrade snapshot.\n'
      zh='操作失败，恢复升级前快照。\n' ;;
    confirm_uninstall)
      en='  Type %sUNINSTALL%s to confirm: '
      zh='  输入 %sUNINSTALL%s 确认卸载： ' ;;
    confirm_remove_data)
      en='  Also delete private panel data (credentials, certificates, configuration, snapshots)? [y/N]: '
      zh='  是否同时彻底清理面板私有数据（凭据、证书、配置、快照）？[y/N]： ' ;;
    confirm_delete_private_data)
      en='  Type %sPURGE %s%s to delete the private data: '
      zh='  输入 %sPURGE %s%s 确认彻底清理： ' ;;
    rollback_scope)
      en='Rollback stops the panel and restores the old dataset. Changes made since the upgrade will be moved to the snapshot diagnostics directory.\n'
      zh='将停止面板并恢复整份旧数据；升级后的面板修改将被移至快照诊断目录。\n' ;;
    confirm_rollback)
      en='Type ROLLBACK to confirm: '
      zh='输入 ROLLBACK 确认： ' ;;
    current_missing)
      en='  %-16s : %sNot installed%s\n'
      zh='  %-10s : %s未安装%s\n' ;;
    current_latest)
      en='  %-16s : %s%s%s  %s(Up to date)%s\n'
      zh='  %-10s : %s%s%s  %s(已是最新)%s\n' ;;
    current_ahead)
      en='  %-16s : %s%s%s  %s(Newer than the release)%s\n'
      zh='  %-10s : %s%s%s  %s(高于发布版)%s\n' ;;
    new_release_available)
      en='  %-16s : %s%s%s (%s)  %s★ Update available%s\n'
      zh='  %-10s : %s%s%s (%s)  %s★ 发现新版本%s\n' ;;
    local_release_directory)
      en='  %-16s : %sLocal directory (%s)%s\n'
      zh='  %-10s : %s本地目录 (%s)%s\n' ;;
    custom_release_url)
      en='  %-16s : %sCustom source (%s)%s\n'
      zh='  %-10s : %s自建源 (%s)%s\n' ;;
    choose_operation)
      en='  %sChoose an operation:%s\n'
      zh='  %s请选择要执行的操作：%s\n' ;;
    menu_install)
      en='    %s[1]%s Install EzPanel%s\n'
      zh='    %s[1]%s 安装 EzPanel%s\n' ;;
    menu_exit)
      en='    %s[0]%s Exit\n\n'
      zh='    %s[0]%s 退出\n\n' ;;
    choose_default_one)
      en='  Enter a choice [%s1%s]: '
      zh='  请输入选项 [%s1%s]: ' ;;
    exited)
      en='  Exiting.\n'
      zh='  已退出。\n' ;;
    menu_upgrade)
      en='    %s[1]%s Upgrade EzPanel (%s -> %s)\n'
      zh='    %s[1]%s 更新 EzPanel (%s -> %s)\n' ;;
    menu_uninstall_nine)
      en='    %s[9]%s Uninstall EzPanel\n'
      zh='    %s[9]%s 卸载 EzPanel\n' ;;
    menu_reinstall)
      en='    %s[1]%s Reinstall EzPanel %s(keep configuration and data)%s\n'
      zh='    %s[1]%s 重新安装 EzPanel %s(保留配置与数据)%s\n' ;;
    menu_uninstall_two)
      en='    %s[2]%s Uninstall EzPanel\n'
      zh='    %s[2]%s 卸载 EzPanel\n' ;;
    choose_default_zero)
      en='  Enter a choice [%s0%s]: '
      zh='  请输入选项 [%s0%s]: ' ;;
    same_version)
      en='Version %s is already installed. Reinstalling replaces the program and keeps configuration and data.\n'
      zh='当前版本已是 %s。重装只替换程序，保留配置及数据。\n' ;;
    confirm_reinstall)
      en='Type REINSTALL to confirm or press Enter to exit: '
      zh='输入 REINSTALL 确认重装，直接回车退出： ' ;;
    installed_ahead)
      en='Installed version %s is newer than available version %s. Keeping the installed program.\n'
      zh='当前版本 %s 高于可用版本 %s，保留已安装程序。\n' ;;
    confirm_upgrade)
      en='  Type UPGRADE to confirm: '
      zh='  输入 UPGRADE 确认： ' ;;
    public_address)
      en='  %sPublic address%s : %s%s://%s:%s%s%s\n'
      zh='  %s外网访问地址%s : %s%s://%s:%s%s%s\n' ;;
    private_address)
      en='  %sPrivate address%s : %s%s://%s:%s%s%s\n'
      zh='  %s内网访问地址%s : %s%s://%s:%s%s%s\n' ;;
    panel_address)
      en='  %sPanel address%s : %s%s%s\n'
      zh='  %s面板访问地址%s : %s%s%s\n' ;;
    listen_port)
      en='  %sListening port%s : %s\n'
      zh='  %s监听端口    %s : %s\n' ;;
    entry_path)
      en='  %sEntry path%s : %s\n'
      zh='  %s安全入口    %s : %s\n' ;;
    initial_username)
      en='  %sInitial username%s : %s%s%s\n'
      zh='  %s初始用户名  %s : %s%s%s\n' ;;
    initial_password)
      en='  %sInitial password%s : %s%s%s  %s(Shown once. Save it securely.)%s\n'
      zh='  %s初始密码    %s : %s%s%s  %s(仅显示一次，请妥善保存)%s\n' ;;
    management_commands)
      en='  %sManagement commands%s:\n'
      zh='  %s常用管理命令%s :\n' ;;
    management_menu)
      en='    %sezpanel%s         Open the command-line management menu\n'
      zh='    %sezpanel%s         打开面板命令行管理菜单\n' ;;
    management_info)
      en='    %sezpanel info%s    Show access and listening information\n'
      zh='    %sezpanel info%s    查看当前访问地址与监听信息\n' ;;
    inbound_port_hint)
      en='  %sIf the panel is unreachable, allow port %s in the cloud security group and firewall.%s\n'
      zh='  %s提示：若云服务器无法访问，请在云安全组与防火墙放行 %s 端口。%s\n' ;;
    snapshot_secret_hint)
      en='  %sPre-upgrade snapshot: %s (contains secrets; keep it secure)%s\n'
      zh='  %s升级前完整快照：%s（含秘密，请妥善保护）%s\n' ;;
    dependency_downloads)
      en='Downloads and updates'
      zh='下载与更新' ;;
    dependency_signatures)
      en='Release signing and certificates'
      zh='发布包验签与证书' ;;
    dependency_directory_backups)
      en='Website and directory backups'
      zh='网站与目录备份' ;;
    dependency_firewall)
      en='System firewall'
      zh='系统防火墙' ;;
    dependency_zip)
      en='ZIP extraction'
      zh='ZIP 解压缩' ;;
    dependency_xz)
      en='XZ extraction'
      zh='XZ 解压缩' ;;
    dependency_bz2)
      en='BZ2 extraction'
      zh='BZ2 解压缩' ;;
    dependency_git)
      en='Remote Git downloads'
      zh='远程 Git 拉取' ;;
    system)
      en='System'
      zh='系统环境' ;;
    directory)
      en='Install directory'
      zh='安装目录' ;;
    current_release)
      en='Current version'
      zh='当前版本' ;;
    latest_release)
      en='Latest version'
      zh='最新版本' ;;
    release_origin)
      en='Release source'
      zh='安装来源' ;;
    installed_title)
      en='EzPanel %s installed successfully'
      zh='EzPanel %s 安装成功' ;;
    upgraded_title)
      en='EzPanel %s upgraded successfully'
      zh='EzPanel %s 升级完成' ;;
    usage)
      en='Usage: install.sh [install|upgrade|rollback|uninstall|purge] [options]
Run without an action to open the menu and check installed and available versions.
  --lang en|zh-CN                Set the language without prompting
  --version v0.1.2-r1             Select an official release tag (default: latest)
  --install-dir /opt/ezpanel      Dedicated absolute installation directory
  --release-source auto|github|gitee   Preferred source for official releases
  --release-dir /path/to/dist     Local release directory with SHA256SUMS
  --release-url https://...       Trusted custom HTTPS release directory
  --snapshot /path/to/snapshot    Complete snapshot to restore with rollback
  --purge                        Remove private panel data during uninstall
  purge                          Interactively remove the panel and data owned by it
Official releases are verified using signatures and SHA-256. For local and custom releases,
confirm the provenance of the checksum manifest.'
      zh='用法：install.sh [install|upgrade|rollback|uninstall|purge] [选项]
无子命令直接运行时进入交互菜单，自动检测已安装版本与官方最新版本。
  --lang en|zh-CN                 指定语言并跳过选择
  --version v0.1.2-r1            指定官方发布标签，默认选择最新可用版本
  --install-dir /opt/ezpanel     面板专用绝对目录
  --release-source auto|github|gitee   官方安装与后续更新首选源
  --release-dir /path/to/dist    本地发布物目录（含 SHA256SUMS）
  --release-url https://...      明确信任的自建 HTTPS 发布目录
  --snapshot /path/to/snapshot   rollback 使用的完整快照
  --purge                        uninstall 时明确删除面板私有数据
  purge                          交互式删除可确认归属的面板环境及本机业务数据
官方发布验证签名和 SHA-256。本地或自建发布源须由操作者确认清单来源。' ;;
    language_menu)
      en='Select language / 选择语言\n  1. English\n  2. 简体中文\nEnter a choice [1]: '
      zh='Select language / 选择语言\n  1. English\n  2. 简体中文\nEnter a choice [1]: ' ;;
    language_retry)
      en='Enter 1 or 2, or press Enter for English.\n'
      zh='请输入 1 或 2，或直接回车使用英文。\n' ;;
    invalid_language)
      en='Invalid language. Choose en or zh-CN.'
      zh='语言无效，请选择 en 或 zh-CN。' ;;
    *) printf '%s' "$code"; return ;;
  esac
  if [[ $install_language == zh-CN ]]; then
    printf "$zh" "$@"
  else
    printf "$en" "$@"
  fi
}

ui_info() { printf '  %s→%s %s\n' "$C_CYAN" "$C_RESET" "$(install_text "$@")"; }
ui_ok()   { printf '  %s✓%s %s\n' "$C_GREEN" "$C_RESET" "$(install_text "$@")"; }
ui_warn() { printf '  %s!%s %s\n' "$C_YELLOW" "$C_RESET" "$(install_text "$@")"; }
ui_step() {
  local step=$1
  shift
  printf '\n%s%s[%s]%s %s%s%s\n' "$C_BOLD" "$C_CYAN" "$step" "$C_RESET" "$C_BOLD" "$(install_text "$@")" "$C_RESET"
}
fail()    { printf '\n%s%s%s%s\n' "$C_BOLD" "$C_RED" "$(install_text error_prefix "$(install_text "$@")")" "$C_RESET" >&2; exit 1; }

# 支持管道执行（curl ... | bash）时仍可从 /dev/tty 读取交互输入
prompt_read() {
  local __var=$1
  if [[ -t 0 ]]; then
    IFS= read -r "$__var"
  elif [[ -r /dev/tty ]]; then
    IFS= read -r "$__var" < /dev/tty
  else
    return 1
  fi
}

can_interact() {
  [[ -t 1 ]] && { [[ -t 0 ]] || ( : < /dev/tty ) 2>/dev/null; }
}

print_banner() {
  printf '\n'
  printf '%s%s ███████╗ ███████╗ ██████╗   █████╗  ███╗   ██╗ ███████╗ ██╗     %s\n' "$C_BOLD" "$C_CYAN" "$C_RESET"
  printf '%s%s ██╔════╝ ╚══███╔╝ ██╔══██╗ ██╔══██╗ ████╗  ██║ ██╔════╝ ██║     %s\n' "$C_BOLD" "$C_CYAN" "$C_RESET"
  printf '%s%s █████╗     ███╔╝  ██████╔╝ ███████║ ██╔██╗ ██║ █████╗   ██║     %s\n' "$C_BOLD" "$C_CYAN" "$C_RESET"
  printf '%s%s ██╔══╝    ███╔╝   ██╔═══╝  ██╔══██║ ██║╚██╗██║ ██╔══╝   ██║     %s\n' "$C_BOLD" "$C_BLUE" "$C_RESET"
  printf '%s%s ███████╗ ███████╗ ██║      ██║  ██║ ██║ ╚████║ ███████╗ ███████╗%s\n' "$C_BOLD" "$C_BLUE" "$C_RESET"
  printf '%s%s ╚══════╝ ╚══════╝ ╚═╝      ╚═╝  ╚═╝ ╚═╝  ╚═══╝ ╚══════╝ ╚══════╝%s\n' "$C_BOLD" "$C_BLUE" "$C_RESET"
  install_text banner "$C_DIM" "$C_RESET"
  printf '  %s────────────────────────────────────────────────────────────────%s\n' "$C_DIM" "$C_RESET"
}

detect_os_pretty() {
  if [[ -r /etc/os-release ]]; then
    # shellcheck disable=SC1091
    local PRETTY_NAME=''
    . /etc/os-release 2>/dev/null || true
    if [[ -n $PRETTY_NAME ]]; then
      printf '%s' "$PRETTY_NAME"
      return
    fi
  fi
  uname -sr
}

usage() {
  install_text usage
  printf '\n'
}

choose_install_language() {
  local choice=''
  while true; do
    install_text language_menu
    prompt_read choice || return 0
    case "$choice" in
      ''|1) return 0 ;;
      2) install_language=zh-CN; return 0 ;;
      *) install_text language_retry ;;
    esac
  done
}

# ── 解析参数 ───────────────────────────────────────────────────────────────
explicit_action=false
action=install
if [[ $# -gt 0 && $1 != -* ]]; then
  explicit_action=true
  action=$1
  shift
fi
install=/opt/ezpanel
version=
release_dir=
release_url=
release_source=
snapshot=
purge=false
help_requested=false
requested_language=${EZPANEL_INSTALL_LANGUAGE:-}
while [[ $# -gt 0 ]]; do
  case "$1" in
    --install-dir|--version|--release-dir|--release-url|--release-source|--snapshot|--lang)
      [[ $# -ge 2 ]] || fail missing_argument "$1"
      case "$1" in
        --install-dir) install=$2 ;;
        --version) version=$2; [[ -n $version ]] || fail empty_release ;;
        --release-dir) release_dir=$2 ;;
        --release-url) release_url=$2 ;;
        --release-source) release_source=$2 ;;
        --snapshot) snapshot=$2 ;;
        --lang) [[ -n $2 ]] || fail invalid_language; requested_language=$2 ;;
      esac
      shift 2 ;;
    --purge) purge=true; shift ;;
    -h|--help) help_requested=true; shift ;;
    *) fail unknown_argument "$1" ;;
  esac
done
case "$requested_language" in
  en|zh-CN) install_language=$requested_language ;;
  '') if [[ $help_requested == false ]] && can_interact; then choose_install_language; fi ;;
  *) fail invalid_language ;;
esac
if [[ $help_requested == true ]]; then usage; exit 0; fi
export EZPANEL_CLI_LANGUAGE=$install_language
case "$action" in install|upgrade|rollback|uninstall|purge) ;; *) usage; fail unknown_action ;; esac
[[ -z $release_dir || -z $release_url ]] || fail release_mode_conflict
case "$release_source" in
  ''|auto|github|gitee) ;;
  *) fail invalid_release_source ;;
esac
if [[ -n $release_source ]]; then
  [[ $action == install || $action == upgrade ]] || fail release_source_action
  [[ -z $release_dir && -z $release_url ]] || fail release_source_official
fi
if [[ -n $version ]]; then
  [[ $action == install || $action == upgrade ]] || fail version_action
  [[ -z $release_dir && -z $release_url ]] || fail version_official
  [[ $version == latest || $version =~ $version_pattern ]] || fail version_format
fi
[[ $(uname -s) == Linux && $EUID -eq 0 ]] || fail root_linux
command -v systemctl >/dev/null || fail systemd_required
[[ -d /run/systemd/system ]] || fail systemd_inactive
[[ $install =~ ^/[a-zA-Z0-9_./-]+$ && $install != / && $install != *'/../'* && $install != */.. ]] || fail invalid_directory
[[ ! -L $install ]] || fail installation_symlink
install=$(realpath -m -- "$install")
case "$install" in /|/etc|/usr|/var|/www|/opt|/root|/home|/bin|/sbin|/lib|/lib64|/boot|/dev|/proc|/sys|/run|/tmp) fail dedicated_install_directory ;; esac
unit_name=ezpanel.service
unit=/etc/systemd/system/$unit_name
binary=/usr/local/bin/ezpanel
bin_link=/usr/bin/ezpanel
legacy_cli_link=/usr/local/bin/epanel
if [[ -f $unit ]] && ! grep -Fxq "WorkingDirectory=$install" "$unit"; then
  fail service_conflict
fi
if [[ $action == purge ]]; then
  [[ -x $binary ]] || fail binary_missing
  exec "$binary" purge --install-dir "$install"
fi
case $(uname -m) in x86_64|amd64) arch=amd64 ;; aarch64|arm64) arch=arm64 ;; *) fail unsupported_architecture ;; esac
work=$(mktemp -d /tmp/ezpanel-install.XXXXXXXX)
chmod 700 "$work"
rollback_needed=false
restoring=false
stopped_for_snapshot=false
replacing_program=false

# ── 系统依赖检测与自动安装 ─────────────────────────────────────────────────
pkg_mgr=''
apt_updated=false
detect_pkg_mgr() {
  if [[ -n $pkg_mgr ]]; then return 0; fi
  if command -v apt-get >/dev/null 2>&1; then
    pkg_mgr=apt
  elif command -v dnf >/dev/null 2>&1; then
    pkg_mgr=dnf
  elif command -v yum >/dev/null 2>&1; then
    pkg_mgr=yum
  else
    pkg_mgr=unknown
  fi
}

refresh_apt_indexes() {
  if [[ $apt_updated == false ]]; then
    apt-get update -qq -o APT::Update::Error-Mode=any || return 1
    apt_updated=true
  fi
}

install_os_packages() {
  local record=true
  if [[ ${1:-} == --keep ]]; then record=false; shift; fi
  local pkgs=("$@")
  [[ ${#pkgs[@]} -gt 0 ]] || return 0
  detect_pkg_mgr
  local before=false status=0
  if [[ $record == true ]] && installed_os_packages > "$work/packages.before"; then before=true; fi
  case "$pkg_mgr" in
    apt)
      refresh_apt_indexes || fail apt_update_failed
      DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends "${pkgs[@]}" || status=$?
      ;;
    dnf)
      dnf install -y -q "${pkgs[@]}" >/dev/null 2>&1 || dnf install -y "${pkgs[@]}" || status=$?
      ;;
    yum)
      yum install -y -q "${pkgs[@]}" >/dev/null 2>&1 || yum install -y "${pkgs[@]}" || status=$?
      ;;
    *)
      return 1
      ;;
  esac
  if [[ $before == true ]] && installed_os_packages > "$work/packages.after"; then
    LC_ALL=C comm -13 "$work/packages.before" "$work/packages.after" >> "$work/installed-os-packages"
  fi
  return "$status"
}

installed_os_packages() {
  case "$pkg_mgr" in
    apt) dpkg-query -W -f='${db:Status-Status}\t${Package}\n' | awk '$1 == "installed" { print $2 }' | LC_ALL=C sort -u ;;
    dnf|yum) rpm -qa --qf '%{NAME}\n' | LC_ALL=C sort -u ;;
    *) return 1 ;;
  esac
}

ensure_bootstrap_deps() {
  local missing=()
  command -v curl >/dev/null 2>&1 || missing+=(curl)
  command -v openssl >/dev/null 2>&1 || missing+=(openssl)
  if [[ ${1:-} == jq ]]; then
    command -v jq >/dev/null 2>&1 || missing+=(jq)
  fi
  if [[ ${#missing[@]} -gt 0 ]]; then
    ui_info bootstrap_missing "${missing[*]}"
    install_os_packages "${missing[@]}" ca-certificates || fail bootstrap_install_failed "${missing[*]}"
    ui_ok bootstrap_ready
  fi
}

ensure_system_dependencies() {
  detect_pkg_mgr
  if [[ $pkg_mgr == apt ]]; then
    refresh_apt_indexes || fail apt_update_failed
  fi
  local -a required_pkgs=()
  local -a check_items=(
    "curl:curl:dependency_downloads"
    "openssl:openssl:dependency_signatures"
    "tar:tar:dependency_directory_backups"
    "nft:nftables:dependency_firewall"
    "unzip:unzip:dependency_zip"
    "xz:xz:dependency_xz"
    "bzip2:bzip2:dependency_bz2"
    "git:git:dependency_git"
  )
  local item cmd pkg desc
  for item in "${check_items[@]}"; do
    IFS=: read -r cmd pkg desc <<< "$item"
    if [[ $pkg == xz && $pkg_mgr == apt ]]; then
      pkg=xz-utils
    fi
    if command -v "$cmd" >/dev/null 2>&1; then
      install_text dependency_installed "$C_GREEN" "$C_RESET" "$cmd" "$C_DIM" "$C_RESET"
    else
      install_text dependency_missing "$C_YELLOW" "$C_RESET" "$cmd" "$C_DIM" "$(install_text "$desc")" "$C_RESET"
      required_pkgs+=("$pkg")
    fi
  done
  if [[ ${#required_pkgs[@]} -eq 0 ]]; then
    ui_ok dependencies_present
  else
    ui_info installing_dependencies "$pkg_mgr" "${required_pkgs[*]}"
    install_os_packages "${required_pkgs[@]}" ca-certificates || fail dependency_install_failed
    ui_ok dependencies_ready
  fi
  # 可选 7z 支持（不阻塞主安装流程）
  if ! command -v 7z >/dev/null 2>&1 && ! command -v 7za >/dev/null 2>&1; then
    local pkg7z=p7zip
    if [[ $pkg_mgr == apt ]]; then pkg7z=p7zip-full; fi
    if install_os_packages "$pkg7z" >/dev/null 2>&1; then
      ui_ok archive_7z_ready "$pkg7z"
    fi
  fi
}

install_docker_apt() {
  local candidate distro suite docker_repo
  refresh_apt_indexes || fail apt_update_failed
  candidate=$(LC_ALL=C apt-cache policy docker.io | awk '$1 == "Candidate:" {print $2}') || fail docker_install_failed
  if [[ -n $candidate && $candidate != '(none)' ]]; then
    install_os_packages --keep docker.io || fail docker_install_failed
    # Debian 13 将 Docker 客户端拆为推荐包，禁用推荐包时需要显式安装。
    if ! command -v docker >/dev/null 2>&1; then
      candidate=$(LC_ALL=C apt-cache policy docker-cli | awk '$1 == "Candidate:" {print $2}') || fail docker_install_failed
      if [[ -n $candidate && $candidate != '(none)' ]]; then
        install_os_packages --keep docker-cli || fail docker_install_failed
      fi
    fi
    return
  fi

  candidate=$(LC_ALL=C apt-cache policy docker-ce | awk '$1 == "Candidate:" {print $2}') || fail docker_install_failed
  if [[ -z $candidate || $candidate == '(none)' ]]; then
    # 只为 Ubuntu 和 Debian 自动配置官方源，避免给衍生发行版套用错误的版本代号。
    read -r distro suite < <(
      . /etc/os-release
      printf '%s %s\n' "${ID:-}" "${VERSION_CODENAME:-}"
    ) || fail docker_install_failed
    [[ $distro == ubuntu || $distro == debian ]] || fail docker_install_failed
    [[ -n $suite ]] || fail docker_install_failed
    docker_repo="https://download.docker.com/linux/$distro"
    ui_info configuring_docker_apt
    install_os_packages --keep ca-certificates || fail docker_install_failed
    curl --fail --silent --show-error --proto '=https' --proto-redir '=https' --location \
      --connect-timeout 8 --max-time 30 "$docker_repo/gpg" --output "$work/docker.asc" || fail docker_install_failed
    install -d -m 0755 /etc/apt/keyrings
    install -m 0644 "$work/docker.asc" /etc/apt/keyrings/ezpanel-docker.asc
    cat > /etc/apt/sources.list.d/ezpanel-docker.sources <<EOF
Types: deb
URIs: $docker_repo
Suites: $suite
Components: stable
Architectures: $arch
Signed-By: /etc/apt/keyrings/ezpanel-docker.asc
EOF
    apt_updated=false
    if ! refresh_apt_indexes; then
      rm -f /etc/apt/sources.list.d/ezpanel-docker.sources
      fail apt_update_failed
    fi
  fi
  install_os_packages --keep docker-ce docker-ce-cli containerd.io docker-compose-plugin || fail docker_install_failed
}

ensure_docker() {
  local pkg
  if ! command -v dockerd >/dev/null 2>&1 || ! command -v docker >/dev/null 2>&1; then
    ui_info installing_docker
    if [[ $pkg_mgr == apt ]]; then
      install_docker_apt
    else
      for pkg in moby-engine docker-ce docker; do
        if install_os_packages --keep "$pkg" && command -v dockerd >/dev/null 2>&1 && command -v docker >/dev/null 2>&1; then
          break
        fi
      done
    fi
    if ! command -v dockerd >/dev/null 2>&1 || ! command -v docker >/dev/null 2>&1; then
      if [[ $pkg_mgr == apt ]]; then fail docker_commands_missing; fi
      fail docker_install_failed
    fi
  fi
  systemctl enable --now docker.service >/dev/null || fail docker_start_failed
  docker info >/dev/null 2>&1 || fail docker_not_ready
  if ! docker compose version >/dev/null 2>&1 && ! command -v docker-compose >/dev/null 2>&1; then
    local -a compose_pkgs=(docker-compose-plugin docker-compose)
    if [[ $pkg_mgr == apt ]]; then compose_pkgs=(docker-compose-v2 docker-compose-plugin docker-compose); fi
    for pkg in "${compose_pkgs[@]}"; do
      if install_os_packages --keep "$pkg"; then break; fi
    done
  fi
  ui_ok docker_running
}

# ── 服务与快照管理辅助 ─────────────────────────────────────────────────────
ensure_bin_link() {
  if [[ -L $bin_link || ! -e $bin_link ]]; then
    ln -sfn -- "$binary" "$bin_link"
  else
    install_text link_exists "$bin_link" >&2
  fi
}

remove_bin_link() {
  if [[ -L $bin_link && $(readlink -- "$bin_link") == "$binary" ]]; then
    rm -f -- "$bin_link"
  fi
  if [[ -L $legacy_cli_link && $(readlink -- "$legacy_cli_link") == "$binary" ]]; then
    rm -f -- "$legacy_cli_link"
  fi
}

wait_ready() {
  local service=${1:-$unit_name} exe=${2:-$binary} attempt
  for attempt in {1..20}; do
    if systemctl is-active --quiet "$service" && "$exe" ready --install-dir "$install" >/dev/null 2>&1; then return 0; fi
    sleep 1
  done
  return 1
}

install_program() {
  cp -- "$work/$artifact" "$binary.new"
  chmod 755 "$binary.new"
  mv -f -- "$binary.new" "$binary"
}


# 只轮换已完成的生产升级快照。失败现场和其他用途的备份单独保留。
prune_upgrade_snapshots() {
  local root=$1 current=$2 path name stamp kept=1
  local -a diagnostics
  while IFS= read -r path; do
    name=${path##*/}
    [[ $path != "$current" && ! -L $path && -f $path/.complete ]] || continue
    [[ $name =~ ^online-[[:alnum:]]{8}$ || $name =~ ^[0-9]{8}T[0-9]{6}Z-[0-9]+$ ]] || continue
    if (( kept < 3 )); then
      kept=$((kept + 1))
    else
      rm -rf -- "$path" || return 1
    fi
  done < <(
    for path in "$root"/*; do
      [[ ! -L $path && ! -L $path/.complete && -f $path/.complete && -d $path/data ]] || continue
      # 回滚时保存的故障现场需要单独检查和清理。
      diagnostics=("$path"/failed-*)
      [[ -e ${diagnostics[0]:-} ]] && continue
      stamp=$(find "$path/.complete" -maxdepth 0 -printf '%T@') || continue
      printf '%s %s\n' "$stamp" "$path"
    done | LC_ALL=C sort -k1,1nr -k2r | cut -d ' ' -f2-
  )
}

restore_snapshot() {
  # 完成标记最后写入，任何不完整快照都不能移动当前数据。
  [[ -f $snapshot/.complete && -d $snapshot/data ]] || { install_text incomplete_snapshot >&2; return 1; }
  if [[ -f $snapshot/binary.present && ! -f $snapshot/ezpanel ]]; then return 1; fi
  if [[ -f $snapshot/unit.present && ! -f $snapshot/$unit_name ]]; then return 1; fi
  restoring=true
  if [[ -f $unit ]]; then systemctl stop "$unit_name" || return 1; fi
  local name failed_dir
  failed_dir="$snapshot/failed-$(date -u +%Y%m%dT%H%M%SZ)-$$"
  mkdir -- "$failed_dir" || return 1
  for name in data plugins; do
    if [[ -e $install/$name ]]; then mv -- "$install/$name" "$failed_dir/$name" || return 1; fi
    if [[ -e $snapshot/$name ]]; then cp -a -- "$snapshot/$name" "$install/$name" || return 1; fi
  done
  if [[ -f $snapshot/binary.present ]]; then
    mkdir -p -- /usr/local/bin || return 1
    cp -a -- "$snapshot/ezpanel" "$binary" || return 1
    ensure_bin_link || return 1
  else
    remove_bin_link || return 1
    rm -f -- "$binary" || return 1
  fi
  if [[ -f $snapshot/unit.present ]]; then
    cp -a -- "$snapshot/$unit_name" "$unit" || return 1
  elif [[ -f $unit ]]; then
    systemctl disable "$unit_name" || return 1
    rm -f -- "$unit" || return 1
  fi
  systemctl daemon-reload || return 1
  if [[ -f $snapshot/binary.present && -f $snapshot/unit.present ]]; then
    if ! systemctl enable "$unit_name" || ! systemctl start "$unit_name" || ! wait_ready "$unit_name" "$binary"; then
      install_text restored_service_not_ready "$unit_name" "$snapshot" >&2
      return 1
    fi
  else
    install_text restored_data_only
  fi
  rollback_needed=false
  install_text snapshot_restored "$failed_dir"
}

finish() {
  local code=$?
  trap - EXIT
  if [[ $code -ne 0 && $replacing_program == true ]]; then
    if cp -a -- "$work/previous-program" "$binary.new" && mv -f -- "$binary.new" "$binary"; then
      install_text previous_program_restored >&2
      if [[ $stopped_for_snapshot == true ]]; then
        systemctl restart "$unit_name" || install_text previous_service_failed >&2
      fi
    else
      install_text previous_program_restore_failed "$work" >&2
      exit "$code"
    fi
  elif [[ $code -ne 0 && $rollback_needed == true && $restoring == false ]]; then
    install_text recovering_pre_upgrade >&2
    restore_snapshot || code=1
  elif [[ $code -ne 0 && $stopped_for_snapshot == true && $restoring == false ]]; then
    systemctl start "$unit_name" || install_text previous_service_failed >&2
  fi
  rm -rf -- "$work"
  exit "$code"
}
trap finish EXIT

select_official_sources() {
  if [[ -z $release_source && -f $install/data/panel-release-source ]]; then
    read -r release_source < "$install/data/panel-release-source" || true
  fi
  if [[ $release_source != gitee && $release_source != github ]]; then
    # 以安装服务器的公网出口为准，查询失败时继续尝试官方源。
    local region
    region=$(curl -fsS --proto '=https' --max-time 4 https://www.cloudflare.com/cdn-cgi/trace |
      sed -n 's/^loc=//p' | head -n 1) || region=''
    release_source=github
    if [[ $region == CN ]]; then release_source=gitee; fi
  fi
  if [[ $release_source == gitee ]]; then
    release_repo=$gitee_repo; release_api=$gitee_api
    fallback_repo=$github_repo; fallback_api=$github_api
  else
    release_repo=$github_repo; release_api=$github_api
    fallback_repo=$gitee_repo; fallback_api=$gitee_api
  fi
}

fetch_latest_official_tag() {
  local api=$1 list candidates channel tag id assets remaining deadline=$((SECONDS + 16))
  list=$(curl --fail --silent --show-error --proto '=https' --connect-timeout 5 --max-time 12 \
    "$api?per_page=20") || return 1
  candidates=$(jq -r '.[] | select(.draft != true) |
    [ (if .prerelease then 1 else 0 end), .tag_name, .id ] | @tsv' <<< "$list" |
    sort -t $'\t' -k1,1n -k2,2Vr) || return 1
  while IFS=$'\t' read -r channel tag id; do
    [[ $tag =~ $version_pattern ]] || continue
    if [[ $api == "$gitee_api" ]]; then
      [[ $id =~ ^[0-9]+$ ]] || continue
      remaining=$((deadline - SECONDS))
      (( remaining > 0 )) || break
      assets=$(curl --fail --silent --show-error --proto '=https' --connect-timeout 5 --max-time "$remaining" \
        "$api/$id/attach_files") || continue
    else
      assets=$(jq -c --arg tag "$tag" '.[] | select(.tag_name == $tag) | .assets' <<< "$list") || continue
    fi
    if jq -e --arg bin "$artifact" '
      [.[] | select(.size > 0 and (.state // "uploaded") == "uploaded") | .name] as $names |
      ($names | index($bin) != null and index("SHA256SUMS") != null and index("SHA256SUMS.sig") != null)
    ' <<< "$assets" >/dev/null; then
      printf '%s\t%s\n' "$channel" "$tag"
      return 0
    fi
  done <<< "$candidates"
  return 1
}

run_uninstall() {
  [[ -x $binary && -d $install/data ]] || fail installation_missing
  printf '\n'
  ui_warn uninstall_scope
  install_text confirm_uninstall "$C_RED" "$C_RESET"
  local answer=''
  prompt_read answer || fail cancelled
  [[ $answer == UNINSTALL ]] || fail cancelled
  if [[ $purge == false && $explicit_action == false ]] && can_interact; then
    install_text confirm_remove_data
    local purge_choice=''
    if prompt_read purge_choice && [[ $purge_choice == y || $purge_choice == Y ]]; then
      purge=true
    fi
  fi
  if [[ $purge == true ]]; then
    ui_warn private_data_warning
    install_text confirm_delete_private_data "$C_RED" "$install" "$C_RESET"
    prompt_read answer || fail cancelled
    [[ $answer == "PURGE $install" ]] || fail cancelled
  fi
  systemctl disable --now "$unit_name"
  remove_bin_link
  rm -f -- "$unit" "$binary"
  systemctl daemon-reload
  if [[ $purge == true ]]; then
    for name in data plugins tmp trash .snapshots; do rm -rf -- "$install/$name"; done
  fi
  printf '\n'
  ui_ok uninstalled
  exit 0
}

# ── 显式 uninstall / rollback 直接处理 ────────────────────────────────────
if [[ $explicit_action == true && $action == uninstall ]]; then
  run_uninstall
fi
if [[ $action == rollback ]]; then
  [[ -n $snapshot ]] || fail snapshot_required
  snapshot=$(realpath -e -- "$snapshot")
  [[ $snapshot == "$install/.snapshots/"* ]] || fail snapshot_external
  if systemctl is-active --quiet "$unit_name"; then "$binary" upgrade-check --install-dir "$install"; fi
  install_text rollback_scope
  install_text confirm_rollback; prompt_read answer || fail cancelled
  [[ $answer == ROLLBACK ]] || fail cancelled
  restore_snapshot
  exit 0
fi

# ── 检测当前安装状态与官方最新版本 ────────────────────────────────────────
artifact="ezpanel-linux-$arch"
official=false
automatic_version=false
reinstall=false
menu_confirmed=false
installed_version=
installed_tag=
if [[ -d $install/data ]]; then
  [[ -f $install/data/config.yaml && -f $install/data/panel.db ]] || fail incomplete_data
  if [[ -x $binary && -f $unit ]]; then
    installed_version=$("$binary" version 2>/dev/null || true)
    installed_tag=$("$binary" version --tag 2>/dev/null || true)
    if [[ ! $installed_tag =~ $version_pattern && v$installed_version =~ $version_pattern ]]; then
      installed_tag=v$installed_version
    fi
  fi
fi

latest_tag=''
latest_version=''
if [[ -z $release_dir && -z $release_url ]]; then
  official=true
  ensure_bootstrap_deps
  select_official_sources
  if [[ -z $version || $version == latest ]]; then
    automatic_version=true
    ensure_bootstrap_deps jq
    fetch_latest_official_tag "$release_api" > "$work/preferred-release" &
    preferred_pid=$!
    fetch_latest_official_tag "$fallback_api" > "$work/fallback-release" &
    fallback_pid=$!
    wait "$preferred_pid" || true
    wait "$fallback_pid" || true
    preferred_channel= latest_tag=
    alternate_channel= alternate_tag=
    IFS=$'\t' read -r preferred_channel latest_tag < "$work/preferred-release" || true
    IFS=$'\t' read -r alternate_channel alternate_tag < "$work/fallback-release" || true
    if [[ -n $alternate_tag ]] && { [[ -z $latest_tag || $alternate_channel < $preferred_channel ]] ||
      [[ $alternate_channel == "$preferred_channel" && $alternate_tag != "$latest_tag" &&
         $(printf '%s\n' "$latest_tag" "$alternate_tag" | sort -V | tail -n 1) == "$alternate_tag" ]]; }; then
      latest_tag=$alternate_tag
      fetch_repo=$fallback_repo
      fallback_repo=$release_repo
    fi
    [[ -n $latest_tag ]] || fail release_missing
    version=$latest_tag
  else
    latest_tag=$version
  fi
  latest_version=${latest_tag#v}
  latest_version=${latest_version%%-r*}
fi

# ── 交互主菜单（直接运行脚本且处于交互终端时展示） ────────────────────────
if [[ $explicit_action == false ]] && can_interact; then
  print_banner
  os_pretty=$(detect_os_pretty)
  printf '  %-10s : %s (%s/%s)\n' "$(install_text system)" "$os_pretty" "linux" "$arch"
  printf '  %-10s : %s\n' "$(install_text directory)" "$install"

  has_update=false
  is_latest=false
  if [[ -z $installed_version ]]; then
    install_text current_missing "$(install_text current_release)" "$C_DIM" "$C_RESET"
  elif [[ -n $latest_version ]]; then
    if [[ $installed_tag == "$latest_tag" ]]; then
      is_latest=true
      install_text current_latest "$(install_text current_release)" "$C_GREEN" "$installed_version" "$C_RESET" "$C_DIM" "$C_RESET"
    elif [[ $installed_tag =~ $version_pattern && $(printf '%s\n' "$installed_tag" "$latest_tag" | sort -V | tail -n 1) == "$latest_tag" ]]; then
      has_update=true
      printf '  %-10s : %s%s%s\n' "$(install_text current_release)" "$C_YELLOW" "$installed_version" "$C_RESET"
    else
      is_latest=true
      install_text current_ahead "$(install_text current_release)" "$C_GREEN" "$installed_version" "$C_RESET" "$C_DIM" "$C_RESET"
    fi
  else
    printf '  %-10s : %s%s%s\n' "$(install_text current_release)" "$C_GREEN" "$installed_version" "$C_RESET"
  fi

  if [[ -n $latest_version ]]; then
    if [[ $has_update == true ]]; then
      install_text new_release_available "$(install_text latest_release)" "$C_CYAN" "$latest_version" "$C_RESET" "$latest_tag" "$C_YELLOW" "$C_RESET"
    else
      printf '  %-10s : %s%s%s (%s)\n' "$(install_text latest_release)" "$C_CYAN" "$latest_version" "$C_RESET" "$latest_tag"
    fi
  elif [[ -n $release_dir ]]; then
    install_text local_release_directory "$(install_text release_origin)" "$C_CYAN" "$release_dir" "$C_RESET"
  else
    install_text custom_release_url "$(install_text release_origin)" "$C_CYAN" "$release_url" "$C_RESET"
  fi
  printf '  %s────────────────────────────────────────────────────────────────%s\n\n' "$C_DIM" "$C_RESET"

  choice=''
  if [[ -z $installed_version ]]; then
    install_text choose_operation "$C_BOLD" "$C_RESET"
    install_text menu_install "$C_GREEN" "$C_RESET" "${latest_version:+ ($latest_version)}"
    install_text menu_exit "$C_DIM" "$C_RESET"
    install_text choose_default_one "$C_CYAN" "$C_RESET"
    prompt_read choice || exit 0
    choice=${choice:-1}
    case "$choice" in
      1) action=install; menu_confirmed=true ;;
      0) install_text exited; exit 0 ;;
      *) fail invalid_menu_option "$choice" ;;
    esac
  elif [[ $has_update == true ]]; then
    install_text choose_operation "$C_BOLD" "$C_RESET"
    install_text menu_upgrade "$C_GREEN" "$C_RESET" "${installed_tag#v}" "${latest_tag#v}"
    install_text menu_uninstall_nine "$C_RED" "$C_RESET"
    install_text menu_exit "$C_DIM" "$C_RESET"
    install_text choose_default_one "$C_CYAN" "$C_RESET"
    prompt_read choice || exit 0
    choice=${choice:-1}
    case "$choice" in
      1) action=upgrade; menu_confirmed=true ;;
      9) run_uninstall ;;
      0) install_text exited; exit 0 ;;
      *) fail invalid_menu_option "$choice" ;;
    esac
  else
    install_text choose_operation "$C_BOLD" "$C_RESET"
    install_text menu_reinstall "$C_CYAN" "$C_RESET" "$C_DIM" "$C_RESET"
    install_text menu_uninstall_two "$C_RED" "$C_RESET"
    install_text menu_exit "$C_DIM" "$C_RESET"
    install_text choose_default_zero "$C_CYAN" "$C_RESET"
    prompt_read choice || exit 0
    choice=${choice:-0}
    case "$choice" in
      1) action=install; reinstall=true; menu_confirmed=true ;;
      2) run_uninstall ;;
      0) install_text exited; exit 0 ;;
      *) fail invalid_menu_option "$choice" ;;
    esac
  fi
fi

# ── 官方版本比对（非菜单或显式子命令时执行） ──────────────────────────────
if [[ $official == true ]]; then
  release_version=${version#v}
  release_version=${release_version%%-r*}
  if [[ $menu_confirmed == false && $action == install && -n $installed_version ]]; then
    if [[ $installed_tag == "$version" ]]; then
      install_text same_version "$installed_version"
      install_text confirm_reinstall
      if ! prompt_read answer || [[ $answer != REINSTALL ]]; then exit 0; fi
      reinstall=true
    elif [[ $automatic_version == true && $installed_tag =~ $version_pattern && $(printf '%s\n' "$installed_tag" "$version" | sort -V | tail -n 1) == "$installed_tag" ]]; then
      install_text installed_ahead "$installed_version" "$release_version"
      exit 0
    fi
  fi
  release_url="${fetch_repo:-$release_repo}/releases/download/$version"
fi

# ── Step 1: 全新安装时检查并自动安装系统依赖 ──────────────────────────────
fresh_install=false
if [[ ! -d $install/data ]]; then fresh_install=true; fi
ui_step "1/5" checking_environment
if [[ -z $release_dir ]]; then ensure_bootstrap_deps; fi
if [[ $fresh_install == true ]]; then
  ui_info checking_dependencies
  ensure_system_dependencies
  ensure_docker
fi
ui_ok environment_ready

# ── Step 2: 下载并校验发布包 ──────────────────────────────────────────────
ui_step "2/5" fetching_release "${version:-local}" "$arch"
download_release_file() {
  local name=$1 timeout=$2
  curl --fail --silent --show-error --proto '=https' --proto-redir '=https' --location \
    --connect-timeout 8 --max-time "$timeout" "$release_url/$name" --output "$work/$name"
}
if [[ -n $release_url ]]; then
  [[ $release_url == https://* && $release_url != *'?'* && $release_url != *'#'* && $release_url != *'@'* ]] || fail invalid_release_url
  command -v curl >/dev/null || fail curl_required
  if [[ $official == true ]]; then
    command -v openssl >/dev/null || fail openssl_required
    cat > "$work/release-signing.pem" <<'PUBLIC_KEY'
-----BEGIN PUBLIC KEY-----
MIIBojANBgkqhkiG9w0BAQEFAAOCAY8AMIIBigKCAYEAt+eYEoelJoOvpWvav2ov
A8CIp5+MafjGNox/ceb1O82lHUD5lqXZqO7cVlTICEwKPrL3vtzhWaJ3NeUTznM3
t/6vtGPHvMlhvSp6DS32Cyewl9k5AXuZb3czJY+JFmjy7wt6ByaOr3724rUI0HaZ
Ayy/RHIWn/z0CzbXYVdeKcQQO7/SAJ6SWezE+FRGcEVpArF2gcvLwQ/NAY6iIN8Z
5S5cavUd0DqqZqm9twa0Utjxe7eT/1htHP9u+V3mIoBkmoX3xL+e3ySoWjzeX6Yt
27c62Rcq8aMsazN87qj1N3H7ZaX3CCbS9okHptE36kcdOgsdTpByYPP5TgmKbMf+
rLBW9t2WGVs5bBqxHD4wwryLVZKdqyz+eQHfhXykeBZ2+pqlTmmx1ZfdxIFZFzMo
DAx5p2vnjS0ByDkfQ0X/RFl4RFBtkT3raZiIg5aXrVXd65JOKKpbsqKFYg17qfkM
Ylbws6P+LqytD+sDRE/MA3sSdRQYE2Yq0e7gjQAc9WWBAgMBAAE=
-----END PUBLIC KEY-----
PUBLIC_KEY
    while true; do
      if download_release_file SHA256SUMS 30 && download_release_file SHA256SUMS.sig 30; then
        openssl dgst -sha256 -verify "$work/release-signing.pem" -signature "$work/SHA256SUMS.sig" "$work/SHA256SUMS" >/dev/null || fail invalid_signature
        ui_info downloading_artifact "$artifact"
        if download_release_file "$artifact" 600; then break; fi
      fi
      [[ -n $fallback_repo ]] || fail official_download_failed
      ui_warn using_fallback_source
      release_url="$fallback_repo/releases/download/$version"
      fallback_repo=
    done
    ui_ok signature_verified
  else
    download_release_file SHA256SUMS 180
    download_release_file "$artifact" 600
  fi
else
  cp -- "$release_dir/SHA256SUMS" "$work/SHA256SUMS"
  cp -- "$release_dir/$artifact" "$work/$artifact"
fi
command -v sha256sum >/dev/null || fail sha256_required
expected=$(awk -v file="$artifact" '$2 == file && length($1) == 64 && $1 ~ /^[0-9a-fA-F]+$/ { print tolower($1) }' "$work/SHA256SUMS")
[[ $expected =~ ^[0-9a-f]{64}$ ]] || fail checksum_entry_invalid
actual=$(sha256sum "$work/$artifact"); actual=${actual%% *}
[[ $actual == "$expected" ]] || fail checksum_mismatch
ui_ok checksum_verified
catalog_verified=false
if [[ $official == true && ! -f $install/data/catalog/catalog.json ]]; then
  catalog_hash=$(awk '$2 == "catalog.json" && length($1) == 64 && $1 ~ /^[0-9a-fA-F]+$/ { print tolower($1) }' "$work/SHA256SUMS")
  if [[ $catalog_hash =~ ^[0-9a-f]{64}$ ]] && download_release_file catalog.json 30; then
    catalog_actual=$(sha256sum "$work/catalog.json")
    if [[ ${catalog_actual%% *} != "$catalog_hash" ]]; then
      fail catalog_checksum_mismatch
    fi
    catalog_verified=true
  fi
fi
chmod 755 "$work/$artifact"
artifact_version=$("$work/$artifact" version)
if [[ $official == true ]]; then
  [[ $artifact_version == "$release_version" ]] || fail version_mismatch
  artifact_tag=$("$work/$artifact" version --tag 2>/dev/null || true)
  [[ -z $artifact_tag || $artifact_tag == "$version" ]] || fail revision_mismatch
fi
ui_ok binary_version_verified "$artifact_version"

# ── 重装分支（同版本替换程序） ────────────────────────────────────────────
if [[ $reinstall == true ]]; then
  ui_step "3/5" replacing_program
  reinstall_active=false
  if systemctl is-active --quiet "$unit_name"; then
    "$binary" upgrade-check --install-dir "$install"
    reinstall_active=true
  fi
  cp -a -- "$binary" "$work/previous-program"
  if [[ $reinstall_active == true ]]; then
    systemctl stop "$unit_name"
    stopped_for_snapshot=true
  fi
  replacing_program=true
  install_program
  ensure_bin_link
  if [[ $stopped_for_snapshot == true ]]; then
    systemctl start "$unit_name" && wait_ready || fail reinstall_not_ready
  fi
  replacing_program=false
  printf '\n'
  ui_ok reinstalled "$artifact_version"
  exit 0
fi

# ── Step 3: 准备升级快照或全新目录 ────────────────────────────────────────
ui_step "3/5" installing_program
if [[ -d $install/data ]]; then
  if [[ -x $binary ]]; then
    "$binary" upgrade-check --install-dir "$install"
  else
    [[ $action == install && ! -e $binary && ! -f $unit ]] || fail reinstall_requires_retained_data
    ui_info retained_data_found
  fi
  if [[ $menu_confirmed == false ]]; then
    ui_warn upgrade_scope
    install_text confirm_upgrade; prompt_read answer || fail cancelled
    [[ $answer == UPGRADE ]] || fail cancelled
  fi
  if [[ -f $unit ]]; then
    systemctl stop "$unit_name"
    stopped_for_snapshot=true
  fi
  snapshot="$install/.snapshots/$(date -u +%Y%m%dT%H%M%SZ)-$$"
  mkdir -p -- "$snapshot"; chmod 700 "$install/.snapshots" "$snapshot"
  if [[ -x $binary ]]; then
    cp -a -- "$binary" "$snapshot/ezpanel"
    touch "$snapshot/binary.present"
  fi
  for name in data plugins; do
    if [[ -e $install/$name ]]; then cp -a -- "$install/$name" "$snapshot/$name"; fi
  done
  if [[ -f $unit ]]; then
    cp -a -- "$unit" "$snapshot/$unit_name"
    touch "$snapshot/unit.present"
  fi
  # 此前任一复制失败都会退出，未完成快照不能作为回滚来源。
  printf 'ezpanel-snapshot-v1\n' > "$snapshot/.complete"
  rollback_needed=true
  ui_ok snapshot_saved "$snapshot"
else
  [[ $action == install ]] || fail upgrade_requires_install
  can_interact || fail interactive_init_required
  if [[ -d $install && -n $(find "$install" -mindepth 1 -maxdepth 1 -print -quit) ]]; then fail nonempty_target_directory; fi
  mkdir -p -- "$install"; chmod 755 "$install"
fi

# 所有可信 process 插件共用此低权限身份，不承诺插件之间的文件隔离。
if ! id panel-plugin >/dev/null 2>&1; then
  command -v useradd >/dev/null || fail useradd_required
  nologin_shell=$(command -v nologin) || fail nologin_required
  useradd --system --user-group --home-dir /nonexistent --shell "$nologin_shell" panel-plugin
  id -u panel-plugin > "$work/installed-plugin-uid"
fi
mkdir -p -- /usr/local/bin
install_program
ensure_bin_link
ui_ok binary_installed "$binary" "$bin_link"

# ── Step 4: 初始化配置 ────────────────────────────────────────────────────
ui_step "4/5" initializing_panel
init_user=''
init_password=''
if [[ ! -d $install/data ]]; then
  init_out=$(EZPANEL_CLI_LANGUAGE=zh-CN "$binary" server --install-dir "$install" --init)
  init_user=$(printf '%s\n' "$init_out" | sed -nE 's/^用户名:[[:space:]]*(.+)$/\1/p' | head -n 1)
  init_password=$(printf '%s\n' "$init_out" | sed -nE 's/^初始密码[^:：]*[:：][[:space:]]*(.+)$/\1/p' | head -n 1)
  ui_ok initialized
else
  ui_ok using_existing_data
fi

if [[ -s $work/installed-os-packages ]]; then
  cat "$work/installed-os-packages" >> "$install/data/installed-os-packages"
fi
if [[ -s $work/installed-plugin-uid ]]; then
  install -m 0600 "$work/installed-plugin-uid" "$install/data/installed-plugin-uid"
fi

if [[ $official == true ]]; then
  source_file=$(mktemp "$install/data/.panel-release-source.XXXXXXXX")
  printf '%s\n' "$release_source" > "$source_file"
  mv -f -- "$source_file" "$install/data/panel-release-source"
fi

if [[ $catalog_verified == true && ! -f $install/data/catalog/catalog.json ]]; then
  install -d -m 0700 "$install/data/catalog"
  install -m 0600 "$work/catalog.json" "$install/data/catalog/catalog.json"
fi

# ── Step 5: 写入 systemd 并启动服务 ───────────────────────────────────────
ui_step "5/5" starting_panel "$unit_name"
cat > "$unit" <<UNIT
[Unit]
Description=ezpanel Server Management
After=network.target docker.service

[Service]
Type=simple
User=root
Group=root
WorkingDirectory=$install
ExecStart=$binary server --install-dir $install
Restart=on-failure
RestartSec=5
UMask=0077
KillMode=control-group
TimeoutStopSec=90

[Install]
WantedBy=multi-user.target
UNIT
chmod 644 "$unit"
systemctl daemon-reload
systemctl enable "$unit_name" >/dev/null 2>&1
if ! systemctl start "$unit_name" || ! wait_ready; then fail service_not_ready; fi
rollback_needed=false
ui_ok service_ready
if [[ -n $snapshot ]]; then
  prune_upgrade_snapshots "$install/.snapshots" "$snapshot" || install_text snapshot_prune_failed >&2
fi

# ── 美化展示面板连接信息卡片 ──────────────────────────────────────────────
info_out=$(EZPANEL_CLI_LANGUAGE=zh-CN "$binary" info --install-dir "$install" 2>/dev/null || true)
panel_url=$(printf '%s\n' "$info_out" | sed -nE 's#^(内网地址|外网地址|本机地址|访问地址):[[:space:]]*(https?://.+)$#\2#p' | head -n 1)
listen_addr=$(printf '%s\n' "$info_out" | sed -nE 's/^监听:[[:space:]]*(.+)$/\1/p' | head -n 1)
tls_flag=$(printf '%s\n' "$info_out" | sed -nE 's/^TLS:[[:space:]]*(.+)$/\1/p' | head -n 1)

scheme=http
if [[ $tls_flag == true ]]; then scheme=https; fi
port=${listen_addr##*:}
entry_path=''
if [[ $panel_url == *://*/* ]]; then
  entry_path="/${panel_url#*://*/}"
fi
lan_ip=$(hostname -I 2>/dev/null | awk '{print $1}' || true)
pub_ip=''
if command -v curl >/dev/null 2>&1; then
  pub_ip=$(curl --silent --max-time 3 https://api.ipify.org 2>/dev/null || true)
  if [[ ! $pub_ip =~ ^[0-9]+\.[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
    pub_ip=''
  fi
fi

title_text=$(install_text installed_title "$artifact_version")
if [[ $fresh_install == false ]]; then
  title_text=$(install_text upgraded_title "$artifact_version")
fi

printf '\n'
printf '%s%s╔════════════════════════════════════════════════════════════════╗%s\n' "$C_BOLD" "$C_CYAN" "$C_RESET"
printf '%s%s║%s  %s%s%s\n' "$C_BOLD" "$C_CYAN" "$C_RESET" "$C_BOLD$C_GREEN" "$title_text" "$C_RESET"
printf '%s%s╠════════════════════════════════════════════════════════════════╣%s\n' "$C_BOLD" "$C_CYAN" "$C_RESET"
if [[ -n $pub_ip && -n $port ]]; then
  install_text public_address "$C_BOLD" "$C_RESET" "$C_CYAN" "$scheme" "$pub_ip" "$port" "$entry_path" "$C_RESET"
fi
if [[ -n $lan_ip && -n $port ]]; then
  install_text private_address "$C_BOLD" "$C_RESET" "$C_CYAN" "$scheme" "$lan_ip" "$port" "$entry_path" "$C_RESET"
elif [[ -n $panel_url ]]; then
  install_text panel_address "$C_BOLD" "$C_RESET" "$C_CYAN" "$panel_url" "$C_RESET"
fi
if [[ -n $port ]]; then
  install_text listen_port "$C_BOLD" "$C_RESET" "$port"
fi
if [[ -n $entry_path ]]; then
  install_text entry_path "$C_BOLD" "$C_RESET" "$entry_path"
fi
if [[ -n $init_user ]]; then
  install_text initial_username "$C_BOLD" "$C_RESET" "$C_GREEN" "$init_user" "$C_RESET"
fi
if [[ -n $init_password ]]; then
  install_text initial_password "$C_BOLD" "$C_RESET" "$C_YELLOW" "$init_password" "$C_RESET" "$C_DIM" "$C_RESET"
fi
printf '%s%s╠════════════════════════════════════════════════════════════════╣%s\n' "$C_BOLD" "$C_CYAN" "$C_RESET"
install_text management_commands "$C_BOLD" "$C_RESET"
install_text management_menu "$C_CYAN" "$C_RESET"
install_text management_info "$C_CYAN" "$C_RESET"
printf '    %sjournalctl -u %s -n 100 --no-pager%s\n' "$C_DIM" "$unit_name" "$C_RESET"
printf '%s%s╚════════════════════════════════════════════════════════════════╝%s\n' "$C_BOLD" "$C_CYAN" "$C_RESET"
if [[ -n $port ]]; then
  install_text inbound_port_hint "$C_YELLOW" "$port" "$C_RESET"
fi
if [[ -n $snapshot ]]; then
  install_text snapshot_secret_hint "$C_DIM" "$snapshot" "$C_RESET"
fi
printf '\n'
