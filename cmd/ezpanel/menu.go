package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"unicode"

	"ezpanel/internal/config"
	"ezpanel/internal/version"
)

type menuAction struct {
	id      int
	command string
	label   string
	option  string
	prompt  string
}

type menuSection struct {
	title string
	items []menuAction
}

type menuStatus struct {
	version string
	running bool
	port    int
}

var menuSections = []menuSection{
	{
		title: "【服务管理】",
		items: []menuAction{
			{id: 1, command: "info", label: "查看面板信息"},
			{id: 2, command: "status", label: "查看面板状态"},
			{id: 3, command: "start", label: "启动面板"},
			{id: 4, command: "stop", label: "停止面板"},
			{id: 5, command: "restart", label: "重启面板"},
			{id: 6, command: "logs", label: "查看面板日志"},
		},
	},
	{
		title: "【账号与访问】",
		items: []menuAction{
			{id: 7, command: "reset-username", label: "重置管理员用户名", option: "--username", prompt: "请输入新用户名"},
			{id: 8, command: "reset-password", label: "重置管理员密码"},
			{id: 9, command: "reset-port", label: "重置监听端口", option: "--port", prompt: "请输入新端口（1–65535）"},
			{id: 10, command: "reset-entry", label: "重置安全入口", option: "--entry", prompt: "请输入新入口（至少 5 位字母或数字，留空随机生成）"},
			{id: 11, command: "external-access", label: "开启/关闭外网直连", option: "--mode", prompt: "输入 on 开启，或 off 关闭"},
			{id: 12, command: "unlock-login", label: "解除登录锁定", option: "--ip", prompt: "请输入需要解锁的来源 IP"},
		},
	},
	{
		title: "【安全应急】",
		items: []menuAction{
			{id: 13, command: "clear-ua", label: "移除 UA 限制"},
			{id: 14, command: "disable-totp", label: "移除动态口令认证"},
			{id: 15, command: "clear-domain", label: "移除面板域名"},
			{id: 16, command: "disable-ssl", label: "关闭面板 SSL"},
		},
	},
	{
		title: "【维护与升级】",
		items: []menuAction{
			{id: 17, command: "upgrade", label: "升级面板"},
			{id: 19, command: "help", label: "查看命令帮助"},
			{id: 99, command: "uninstall", label: "卸载面板"},
			{id: 0, command: "", label: "退出菜单"},
		},
	},
}

func findMenuAction(id int) (menuAction, bool) {
	for _, sec := range menuSections {
		for _, item := range sec.items {
			if item.id == id && item.command != "" {
				return item, true
			}
		}
	}
	return menuAction{}, false
}

func currentMenuStatus() menuStatus {
	st := menuStatus{
		version: version.Version,
		running: isPanelServiceActive(),
	}
	if cfg, err := config.Load("/opt/ezpanel"); err == nil && cfg.Port > 0 {
		st.port = cfg.Port
	}
	return st
}

// displayWidth 计算字符串在终端中的显示列宽，自动忽略 ANSI 转义序列并正确处理 CJK 全角字符。
func displayWidth(s string) int {
	width := 0
	runes := []rune(s)
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		if r == '\x1b' && i+1 < len(runes) && runes[i+1] == '[' {
			i += 2
			for i < len(runes) && !((runes[i] >= 'A' && runes[i] <= 'Z') || (runes[i] >= 'a' && runes[i] <= 'z')) {
				i++
			}
			continue
		}
		width += runeDisplayWidth(r)
	}
	return width
}

func runeDisplayWidth(r rune) int {
	if r == 0 || unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Me, r) || unicode.Is(unicode.Cf, r) {
		return 0
	}
	if isWideRune(r) {
		return 2
	}
	return 1
}

func isWideRune(r rune) bool {
	return (r >= 0x1100 && r <= 0x115F) ||
		r == 0x2329 || r == 0x232A ||
		(r >= 0x2E80 && r <= 0x303E) ||
		(r >= 0x3040 && r <= 0xA4CF) ||
		(r >= 0xAC00 && r <= 0xD7A3) ||
		(r >= 0xF900 && r <= 0xFAFF) ||
		(r >= 0xFE10 && r <= 0xFE19) ||
		(r >= 0xFE30 && r <= 0xFE6F) ||
		(r >= 0xFF01 && r <= 0xFF60) ||
		(r >= 0xFFE0 && r <= 0xFFE6) ||
		(r >= 0x20000 && r <= 0x2FFFD) ||
		(r >= 0x30000 && r <= 0x3FFFD)
}

func padRight(s string, targetWidth int) string {
	w := displayWidth(s)
	if w >= targetWidth {
		return s
	}
	return s + strings.Repeat(" ", targetWidth-w)
}

func renderMenu(status menuStatus, useColor bool) string {
	const (
		colWidth   = 28
		innerWidth = colWidth*2 + 1 // 两列 + 中间分隔线
	)

	cReset, cBold, cDim, cCyan, cGreen, cYellow, cRed := "", "", "", "", "", "", ""
	if useColor {
		cReset = "\x1b[0m"
		cBold = "\x1b[1m"
		cDim = "\x1b[2m"
		cCyan = "\x1b[36m"
		cGreen = "\x1b[32m"
		cYellow = "\x1b[33m"
		cRed = "\x1b[31m"
	}

	bdr := func(s string) string { return cDim + s + cReset }
	horizFull := strings.Repeat("─", innerWidth)
	horizCol := strings.Repeat("─", colWidth)

	var b strings.Builder
	b.WriteString(bdr("╭" + horizFull + "╮"))
	b.WriteByte('\n')

	// 标题行
	ver := strings.TrimSpace(status.version)
	if ver == "" {
		ver = version.Version
	}
	titleContent := "  " + cBold + cCyan + "EzPanel 运维管理菜单" + cReset + "  " + cDim + ver + cReset
	b.WriteString(bdr("│") + padRight(titleContent, innerWidth) + bdr("│") + "\n")

	// 状态行
	statusBadge := cYellow + "○ 未运行" + cReset
	if status.running {
		statusBadge = cGreen + "● 运行中" + cReset
	}
	portText := "未初始化"
	if status.port > 0 {
		portText = strconv.Itoa(status.port)
	}
	infoContent := "  " + cDim + "状态:" + cReset + " " + statusBadge + "   " + cDim + "端口:" + cReset + " " + cCyan + portText + cReset
	b.WriteString(bdr("│") + padRight(infoContent, innerWidth) + bdr("│") + "\n")

	formatCell := func(item menuAction) string {
		num := fmt.Sprintf("[%2d]", item.id)
		if item.command == "uninstall" {
			return padRight(" "+cRed+num+" "+item.label+cReset, colWidth)
		}
		if item.id == 0 {
			return padRight(" "+cDim+num+cReset+" "+item.label, colWidth)
		}
		return padRight(" "+cCyan+num+cReset+" "+item.label, colWidth)
	}

	for sIdx, sec := range menuSections {
		if sIdx == 0 {
			b.WriteString(bdr("├" + horizFull + "┤"))
		} else {
			b.WriteString(bdr("├" + horizCol + "┴" + horizCol + "┤"))
		}
		b.WriteByte('\n')

		secHeader := " " + cBold + sec.title + cReset
		b.WriteString(bdr("│") + padRight(secHeader, innerWidth) + bdr("│") + "\n")
		b.WriteString(bdr("├"+horizCol+"┬"+horizCol+"┤") + "\n")

		for i := 0; i < len(sec.items); i += 2 {
			left := formatCell(sec.items[i])
			right := strings.Repeat(" ", colWidth)
			if i+1 < len(sec.items) {
				right = formatCell(sec.items[i+1])
			}
			b.WriteString(bdr("│") + left + bdr("│") + right + bdr("│") + "\n")
		}
	}

	b.WriteString(bdr("╰" + horizCol + "┴" + horizCol + "╯"))
	b.WriteByte('\n')
	return b.String()
}

func runMenu() error {
	if !terminal() {
		printHelp()
		return nil
	}
	useColor := os.Getenv("NO_COLOR") == ""
	input := bufio.NewReader(os.Stdin)
	readLine := func(prompt string) (string, error) {
		fmt.Print(prompt, "：")
		text, err := input.ReadString('\n')
		return strings.TrimSpace(text), err
	}
	showMenu := func() {
		fmt.Println()
		fmt.Print(renderMenu(currentMenuStatus(), useColor))
	}
	showMenu()
	for {
		choice, err := readLine("\n请输入操作编号（? 显示菜单）")
		if errors.Is(err, io.EOF) || choice == "0" {
			return nil
		}
		if err != nil {
			return err
		}
		if choice == "?" {
			showMenu()
			continue
		}
		index, err := strconv.Atoi(choice)
		if err != nil {
			fmt.Println("请输入菜单中的操作编号。")
			continue
		}
		action, ok := findMenuAction(index)
		if !ok {
			fmt.Println("请输入菜单中的操作编号。")
			continue
		}
		args := []string{action.command}
		if action.option != "" {
			value, err := readLine(action.prompt)
			if errors.Is(err, io.EOF) {
				return nil
			}
			if err != nil {
				return err
			}
			args = append(args, action.option+"="+value)
		}
		// 菜单和直接调用共用命令校验与执行流程。
		if err := run(args); err != nil {
			fmt.Fprintln(os.Stderr, "操作失败：", err)
			continue
		}
		switch action.command {
		case "start", "stop", "restart":
			fmt.Println(action.label + "成功。")
		case "uninstall":
			return nil
		}
	}
}
