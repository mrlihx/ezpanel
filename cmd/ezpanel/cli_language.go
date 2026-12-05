package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"ezpanel/internal/config"
	"ezpanel/internal/localize"
)

var cliLocale = localize.Chinese

func cliText(code string, args ...any) string {
	return cliLocale.Render(localize.New(code, args...))
}

// 安装脚本和外部自动化会读取非交互输出中的地址与凭据前缀。
func cliAccessText(code string, args ...any) string {
	locale := cliLocale
	if stdout, err := os.Stdout.Stat(); err == nil && stdout.Mode()&os.ModeCharDevice == 0 {
		override := localize.Locale(os.Getenv("EZPANEL_CLI_LANGUAGE"))
		if !override.Valid() {
			locale = localize.Chinese
		}
	}
	return locale.Render(localize.New(code, args...))
}

func cliLanguagePath(install string) string {
	return filepath.Join(install, "data", "cli-language")
}

func loadCLILanguage(args []string) localize.Locale {
	override := localize.Locale(os.Getenv("EZPANEL_CLI_LANGUAGE"))
	if override.Valid() {
		return override
	}
	install := config.DefaultInstallDir
	for i, arg := range args {
		if arg == "--install-dir" && i+1 < len(args) {
			install = args[i+1]
		} else if path, ok := strings.CutPrefix(arg, "--install-dir="); ok {
			install = path
		}
	}
	raw, _ := os.ReadFile(cliLanguagePath(install))
	preference := localize.Locale(strings.TrimSpace(string(raw)))
	if preference.Valid() {
		return preference
	}
	return localize.Chinese
}

func saveCLILanguage(install string, locale localize.Locale) error {
	path := cliLanguagePath(install)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".cli-language-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, err = file.WriteString(string(locale) + "\n")
	if err = errors.Join(err, file.Close()); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}
