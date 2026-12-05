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
	"ezpanel/internal/localize"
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
		title: "cli.menu.section.services",
		items: []menuAction{
			{id: 1, command: "info", label: "cli.menu.action.info"},
			{id: 2, command: "status", label: "cli.menu.action.status"},
			{id: 3, command: "start", label: "cli.menu.action.start"},
			{id: 4, command: "stop", label: "cli.menu.action.stop"},
			{id: 5, command: "restart", label: "cli.menu.action.restart"},
			{id: 6, command: "logs", label: "cli.menu.action.logs"},
		},
	},
	{
		title: "cli.menu.section.account",
		items: []menuAction{
			{id: 7, command: "reset-username", label: "cli.menu.action.reset_username", option: "--username", prompt: "cli.menu.prompt.username"},
			{id: 8, command: "reset-password", label: "cli.menu.action.reset_password"},
			{id: 9, command: "reset-port", label: "cli.menu.action.reset_port", option: "--port", prompt: "cli.menu.prompt.port"},
			{id: 10, command: "reset-entry", label: "cli.menu.action.reset_entry", option: "--entry", prompt: "cli.menu.prompt.entry"},
			{id: 11, command: "external-access", label: "cli.menu.action.external_access", option: "--mode", prompt: "cli.menu.prompt.access"},
			{id: 12, command: "unlock-login", label: "cli.menu.action.unlock_login", option: "--ip", prompt: "cli.menu.prompt.unlock"},
		},
	},
	{
		title: "cli.menu.section.security",
		items: []menuAction{
			{id: 13, command: "clear-ua", label: "cli.menu.action.clear_ua"},
			{id: 14, command: "disable-totp", label: "cli.menu.action.disable_totp"},
			{id: 15, command: "clear-domain", label: "cli.menu.action.clear_domain"},
			{id: 16, command: "disable-ssl", label: "cli.menu.action.disable_ssl"},
		},
	},
	{
		title: "cli.menu.section.maintenance",
		items: []menuAction{
			{id: 17, command: "upgrade", label: "cli.menu.action.upgrade"},
			{id: 19, command: "help", label: "cli.menu.action.help"},
			{id: 20, command: "language", label: "cli.menu.action.language"},
			{id: 99, command: "uninstall", label: "cli.menu.action.uninstall"},
			{id: 98, command: "purge", label: "cli.menu.action.purge"},
			{id: 0, command: "", label: "cli.menu.action.exit"},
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
	colWidth := 28
	for _, section := range menuSections {
		for _, item := range section.items {
			colWidth = max(colWidth, displayWidth(cliText(item.label))+7)
		}
	}
	innerWidth := colWidth*2 + 1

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
	titleContent := "  " + cBold + cCyan + cliText("cli.menu.title") + cReset + "  " + cDim + ver + cReset
	b.WriteString(bdr("│") + padRight(titleContent, innerWidth) + bdr("│") + "\n")

	// 状态行
	statusBadge := cYellow + cliText("cli.menu.inactive") + cReset
	if status.running {
		statusBadge = cGreen + cliText("cli.menu.active") + cReset
	}
	portText := cliText("cli.menu.uninitialized")
	if status.port > 0 {
		portText = strconv.Itoa(status.port)
	}
	infoContent := "  " + cDim + cliText("cli.menu.status") + cReset + " " + statusBadge + "   " + cDim + cliText("cli.menu.port") + cReset + " " + cCyan + portText + cReset
	b.WriteString(bdr("│") + padRight(infoContent, innerWidth) + bdr("│") + "\n")

	formatCell := func(item menuAction) string {
		num := fmt.Sprintf("[%2d]", item.id)
		if item.command == "uninstall" || item.command == "purge" {
			return padRight(" "+cRed+num+" "+cliText(item.label)+cReset, colWidth)
		}
		if item.id == 0 {
			return padRight(" "+cDim+num+cReset+" "+cliText(item.label), colWidth)
		}
		return padRight(" "+cCyan+num+cReset+" "+cliText(item.label), colWidth)
	}

	for sIdx, sec := range menuSections {
		if sIdx == 0 {
			b.WriteString(bdr("├" + horizFull + "┤"))
		} else {
			b.WriteString(bdr("├" + horizCol + "┴" + horizCol + "┤"))
		}
		b.WriteByte('\n')

		secHeader := " " + cBold + cliText(sec.title) + cReset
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
		fmt.Print(cliText("cli.menu.prompt_format", cliText(prompt)))
		text, err := input.ReadString('\n')
		return strings.TrimSpace(text), err
	}
	showMenu := func() {
		fmt.Println()
		fmt.Print(renderMenu(currentMenuStatus(), useColor))
	}
	showMenu()
	for {
		choice, err := readLine("cli.menu.prompt.choice")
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
			fmt.Println(cliText("cli.menu.invalid_action"))
			continue
		}
		action, ok := findMenuAction(index)
		if !ok {
			fmt.Println(cliText("cli.menu.invalid_action"))
			continue
		}
		if action.command == "language" {
			englishMarker, chineseMarker := "", ""
			if cliLocale == localize.English {
				englishMarker = " ✓"
			} else {
				chineseMarker = " ✓"
			}
			fmt.Println(cliText("cli.menu.languages", englishMarker, chineseMarker))
			value, err := readLine("cli.menu.prompt.language")
			if errors.Is(err, io.EOF) {
				return nil
			}
			if err != nil {
				return err
			}
			var selected localize.Locale
			switch value {
			case "", "0":
				continue
			case "1":
				selected = localize.English
			case "2":
				selected = localize.Chinese
			default:
				fmt.Println(cliText("cli.menu.invalid_action"))
				continue
			}
			if err := saveCLILanguage(config.DefaultInstallDir, selected); err != nil {
				fmt.Fprintln(os.Stderr, cliText("cli.menu.error", err))
				continue
			}
			cliLocale = selected
			showMenu()
			continue
		}
		if action.command == "purge" {
			if err := runPanelPurge(config.DefaultInstallDir, false, input); err != nil {
				fmt.Fprintln(os.Stderr, cliText("cli.menu.error", err))
				continue
			}
			return nil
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
			fmt.Fprintln(os.Stderr, cliText("cli.menu.error", err))
			continue
		}
		switch action.command {
		case "start", "stop", "restart":
			fmt.Println(cliText("cli.menu.completed." + action.command))
		case "uninstall":
			return nil
		}
	}
}
