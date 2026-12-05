package main

import (
	"context"
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"ezpanel/internal/executor"
	"ezpanel/internal/hardening"
	"ezpanel/internal/localize"
)

func recoverHardening(installDir string) error {
	// 先停止面板，避免运行中的管理器把恢复结果覆盖回旧配置。
	running := false
	if runtime.GOOS == "linux" {
		result, _ := executor.Run(context.Background(), 10*time.Second, "systemctl", "is-active", panelUnit)
		running = strings.TrimSpace(result.Stdout) == "active"
		if running {
			result, err := executor.Run(context.Background(), 10*time.Second, "systemctl", "show", "--property=WorkingDirectory", "--value", panelUnit)
			if err != nil {
				return err
			}
			if filepath.Clean(strings.TrimSpace(result.Stdout)) != filepath.Clean(installDir) {
				return localize.Error("error.runn_panel_installation_directories_with_different_please", fmt.Sprintf("%s", installDir))
			}
			if _, err = executor.Run(context.Background(), 45*time.Second, "systemctl", "stop", panelUnit); err != nil {
				return err
			}
		}
	}
	manager, err := hardening.New(filepath.Join(installDir, "data", "hardening"))
	if err == nil {
		err = manager.Recover()
	}
	if err != nil {
		return localize.Wrap("error.restore_not_completed_please_check_file_protection", 0, err)
	}
	fmt.Println(cliText("cli.hardening.disabled"))
	if running {
		if _, err = executor.Run(context.Background(), 45*time.Second, "systemctl", "start", panelUnit); err != nil {
			return err
		}
		fmt.Println(cliText("cli.hardening.service_restored"))
	}
	return nil
}
