package pkgmgr

import "ezpanel/internal/localize"

import (
	"bufio"
	"cmp"
	"compress/gzip"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// 旧版面板尚未写入归属清单，只认包管理器历史里与面板安装命令吻合的事务。
func legacyAPTPackages() ([]string, error) {
	entries, err := os.ReadDir("/var/log/apt")
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	type history struct {
		name string
		age  int
	}
	var logs []history
	for _, entry := range entries {
		name := entry.Name()
		if name == "history.log" {
			logs = append(logs, history{name: name})
			continue
		}
		rotation, ok := strings.CutPrefix(strings.TrimSuffix(name, ".gz"), "history.log.")
		if age, err := strconv.Atoi(rotation); ok && err == nil && age > 0 {
			logs = append(logs, history{name: name, age: age})
		}
	}
	slices.SortFunc(logs, func(a, b history) int { return cmp.Compare(b.age, a.age) })
	known := map[string]bool{"vsftpd": true}
	for _, app := range applications {
		if app.id == "docker" {
			continue
		}
		for _, name := range app.apt {
			known[name] = true
		}
	}
	owned := map[string]bool{}
	for _, log := range logs {
		if err := readAPTPackageHistory(filepath.Join("/var/log/apt", log.name), known, owned); err != nil {
			return nil, localize.Wrap("error.read_apt_installation_history", 1, fmt.Sprintf("%s", log.name), err)
		}
	}
	var names []string
	for name, panel := range owned {
		if panel {
			names = append(names, name)
		}
	}
	return names, nil
}

func readAPTPackageHistory(path string, known, owned map[string]bool) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	var reader io.Reader = file
	if strings.HasSuffix(path, ".gz") {
		compressed, err := gzip.NewReader(file)
		if err != nil {
			return err
		}
		defer compressed.Close()
		reader = compressed
	}
	options := []string{"-y", "--no-remove", "--no-upgrade", "-o", "Dpkg::Options::=--force-confold", "install"}
	scan := bufio.NewScanner(reader)
	scan.Buffer(make([]byte, 4096), 1<<20)
	panel, failed := false, false
	var installed, removed []string
	for scan.Scan() {
		field, value, _ := strings.Cut(scan.Text(), ": ")
		switch field {
		case "Start-Date":
			panel, failed, installed, removed = false, false, nil, nil
		case "Commandline":
			args := strings.Fields(value)
			if len(args) > len(options)+1 && filepath.Base(args[0]) == "apt-get" && slices.Equal(args[1:len(options)+1], options) {
				panel = true
				for _, arg := range args[len(options)+1:] {
					name, _, _ := strings.Cut(arg, "=")
					if !known[name] {
						panel = false
						break
					}
				}
			}
		case "Install", "Reinstall", "Remove", "Purge":
			for entry := range strings.SplitSeq(value, "), ") {
				pkg, _, _ := strings.Cut(strings.TrimSpace(entry), " ")
				name, _, _ := strings.Cut(pkg, ":")
				if !installedPackageName.MatchString(name) {
					continue
				}
				if field == "Install" || field == "Reinstall" {
					installed = append(installed, name)
				} else {
					removed = append(removed, name)
				}
			}
		case "Error":
			failed = true
		case "End-Date":
			for _, name := range removed {
				delete(owned, name)
			}
			for _, name := range installed {
				owned[name] = panel && !failed
			}
		}
	}
	return scan.Err()
}
