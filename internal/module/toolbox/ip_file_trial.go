package toolbox

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const ipTrialDir = "/var/lib/ezpanel-ip-trial"
const ipRollbackUnit = "ezpanel-ip-rollback"

const ipRollbackService = `[Unit]
Description=Restore unconfirmed EzPanel network settings
DefaultDependencies=no
After=local-fs.target
Before=sysinit.target network-pre.target network.target systemd-networkd.service networking.service
ConditionPathExists=/var/lib/ezpanel-ip-trial/applying

[Service]
Type=oneshot
TimeoutStartSec=45s
Restart=on-failure
RestartSec=15s
ExecStart=/bin/sh /var/lib/ezpanel-ip-trial/trial.sh /var/lib/ezpanel-ip-trial rollback

[Install]
WantedBy=sysinit.target
`

// 由 systemd 执行，面板退出后仍能恢复原配置。应用、确认和回滚共用同一把锁。
const ipFileTrialScript = `
set -eu
state=$1 action=$2
if [ "$action" = rollback ] && [ ! -f "$state/ready" ]; then
    exit 0
fi
exec 9<"$state/ready"
flock -x 9
if [ ! -f "$state/ready" ]; then
    [ "$action" = rollback ] && exit 0
    exit 1
fi
if [ "$action" = confirm ]; then
    if [ "$(date +%s)" -ge "$(cat "$state/ready")" ]; then
        exit 1
    fi
    mv -- "$state/applying" "$state/confirmed"
    if ! sync -f "$state"; then
        mv -- "$state/confirmed" "$state/applying"
        exit 1
    fi
    systemctl stop ezpanel-ip-rollback.timer || true
    rm -rf -- "$state"
    exit
fi
{
    IFS= read -r target
    IFS= read -r backend
    IFS= read -r iface
    IFS= read -r family
    IFS= read -r previous_ipv6
    IFS= read -r next_ipv6
} < "$state/args"
input=next
ipv6=$next_ipv6
boot_changed=no
if [ "$(cat "$state/boot-id")" != "$(cat /proc/sys/kernel/random/boot_id)" ]; then
    boot_changed=yes
fi
if [ "$action" = rollback ]; then
    [ -f "$state/applying" ] || exit 0
    input=original
    ipv6=$previous_ipv6
fi
if [ "$action" = apply ]; then
    : > "$state/applying"
    sync -f "$state"
fi
if [ "$boot_changed" = no ] && [ "$backend" = ifupdown ] &&
    ! command -v ifreload >/dev/null && command -v ifup >/dev/null; then
    ifdown --force "$iface" || true
fi
tmp=$(mktemp -- "$(dirname -- "$target")/.ezpanel.XXXXXX")
trap 'rm -f -- "$tmp"' EXIT
cp --preserve=mode -- "$state/$input" "$tmp"
mv -f -- "$tmp" "$target"
sync -f "$target"
# 重启后只还原文件，系统网络服务此时尚未启动。
if [ "$boot_changed" = no ]; then
case "$backend" in
networkd)
    networkctl reload
    networkctl reconfigure "$iface"
    ;;
ifupdown)
    if [ "$family" = 6 ]; then
        printf '%s\n' "$ipv6" > "/proc/sys/net/ipv6/conf/$iface/disable_ipv6"
    fi
    if command -v ifreload >/dev/null; then
        ifreload -a
    elif command -v ifup >/dev/null; then
        ifup "$iface" || systemctl restart networking
    else
        systemctl restart networking
    fi
    ;;
esac
fi
if [ "$action" = rollback ]; then
    if [ "$boot_changed" = no ]; then
        systemctl stop ezpanel-ip-rollback.timer || true
    fi
    rm -f -- "$state/applying"
    rm -rf -- "$state"
fi
`

func pendingIPFileTrial() *ipTrial {
	dir := ipTrialDir
	if _, err := os.Stat(filepath.Join(dir, "applying")); err != nil {
		// 兼容升级前已启动的临时回滚服务。
		dir = "/run/ezpanel-ip-trial"
	}
	info, err := os.Stat(filepath.Join(dir, "ready"))
	if err != nil {
		return nil
	}
	return &ipTrial{
		Deadline: info.ModTime().Add(ipTrySeconds * time.Second).Truncate(time.Second),
		confirm: func(ctx context.Context) error {
			_, err := command(ctx, "sh", filepath.Join(dir, "trial.sh"), dir, "confirm")
			return err
		},
		cancel: func(ctx context.Context) error {
			_, err := command(ctx, "systemctl", "start", ipRollbackUnit+".service")
			return err
		},
	}
}

func startIPFileTrial(ctx context.Context, backup fileBackup, next []byte, backend string, in ipUpdateRequest, previousIPv6, nextIPv6 string) (*ipTrial, error) {
	if _, err := command(ctx, "flock", "--version"); err != nil {
		return nil, err
	}
	if _, err := os.Stat(filepath.Join(ipTrialDir, "applying")); errors.Is(err, os.ErrNotExist) {
		if _, err := os.Stat(ipTrialDir); err == nil {
			_, _ = command(ctx, "systemctl", "stop", ipRollbackUnit+".timer")
		}
		// 准备阶段退出时尚未写入试用配置，可以清理未启动的快照。
		if err := os.RemoveAll(ipTrialDir); err != nil {
			return nil, err
		}
	}
	if err := os.Mkdir(ipTrialDir, 0700); err != nil {
		return nil, err
	}
	if strings.ContainsRune(backup.path, '\n') || strings.ContainsRune(in.Interface, '\n') {
		_ = os.Remove(ipTrialDir)
		return nil, errors.New("无效的网络配置路径或网卡名称")
	}
	armed := false
	defer func() {
		if !armed {
			_ = os.RemoveAll(ipTrialDir)
		}
	}()
	bootID, err := os.ReadFile("/proc/sys/kernel/random/boot_id")
	if err != nil {
		return nil, err
	}
	args := strings.Join([]string{backup.path, backend, in.Interface, strconv.Itoa(in.Family), previousIPv6, nextIPv6}, "\n") + "\n"
	for name, data := range map[string][]byte{"original": backup.content, "next": next, "trial.sh": []byte(ipFileTrialScript), "args": []byte(args), "boot-id": bootID} {
		path := filepath.Join(ipTrialDir, name)
		if err := os.WriteFile(path, data, backup.mode); err != nil {
			return nil, err
		}
		if err := os.Chmod(path, backup.mode); err != nil {
			return nil, err
		}
	}
	unitPath := "/etc/systemd/system/" + ipRollbackUnit + ".service"
	if old, err := os.ReadFile(unitPath); err == nil && string(old) != ipRollbackService {
		return nil, fmt.Errorf("回滚服务文件已存在且内容不匹配：%s", unitPath)
	} else if errors.Is(err, os.ErrNotExist) {
		if err := os.WriteFile(unitPath, []byte(ipRollbackService), 0644); err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, err
	}
	if _, err := command(ctx, "systemctl", "enable", ipRollbackUnit+".service"); err != nil {
		return nil, err
	}
	if _, err := command(ctx, "sync", "-f", "/etc/systemd/system"); err != nil {
		return nil, err
	}
	deadline := time.Now().Add(ipTrySeconds * time.Second)
	if err := os.WriteFile(filepath.Join(ipTrialDir, "ready"), []byte(strconv.FormatInt(deadline.Unix(), 10)), 0600); err != nil {
		return nil, err
	}
	if _, err := command(ctx, "systemd-run", "--quiet", "--collect", "--unit="+ipRollbackUnit+".service",
		fmt.Sprintf("--on-active=%ds", ipTrySeconds), "--timer-property=AccuracySec=1s"); err != nil {
		return nil, err
	}
	armed = true
	script := filepath.Join(ipTrialDir, "trial.sh")
	if _, err := command(ctx, "sh", script, ipTrialDir, "apply"); err != nil {
		if trial := pendingIPFileTrial(); trial != nil {
			if rollback := trial.cancel(context.WithoutCancel(ctx)); rollback != nil {
				return nil, errors.Join(err, rollback)
			}
		} else {
			_, _ = command(context.WithoutCancel(ctx), "systemctl", "stop", ipRollbackUnit+".timer")
			armed = false
		}
		return nil, err
	}
	trial := pendingIPFileTrial()
	if trial == nil {
		return nil, errors.New("网络配置试用已过期或已回滚")
	}
	return trial, nil
}
