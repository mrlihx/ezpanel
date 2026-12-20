package pkgmgr

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"strings"
	"time"

	"ezpanel/internal/localize"
	"github.com/shirou/gopsutil/v3/mem"
)

type PHPInfoDetail struct {
	Version           string   `json:"version"`
	InstallDir        string   `json:"installDir"`
	PHPIni            string   `json:"phpIni"`
	MemoryLimit       string   `json:"memoryLimit"`
	UploadMaxFilesize string   `json:"uploadMaxFilesize"`
	PostMaxSize       string   `json:"postMaxSize"`
	Timezone          string   `json:"timezone"`
	LoadedExtensions  []string `json:"loadedExtensions"`
	Content           string   `json:"content"`
	HTML              string   `json:"html"`
}

func (m *Manager) PHPInfoDetail(ctx context.Context, id string) (PHPInfoDetail, error) {
	iniPath := m.phpDirectory(id) + "/php.ini"
	script := `ob_start();phpinfo(INFO_GENERAL | INFO_CONFIGURATION | INFO_MODULES);$raw=ob_get_clean();` +
		`$exts=array_values(array_unique(array_merge(get_loaded_extensions(),get_loaded_extensions(true))));` +
		`$tz=ini_get('date.timezone')?:date_default_timezone_get();` +
		`echo json_encode(['version'=>PHP_VERSION,'phpIni'=>php_ini_loaded_file()?:'','memoryLimit'=>ini_get('memory_limit')?:'','uploadMaxFilesize'=>ini_get('upload_max_filesize')?:'','postMaxSize'=>ini_get('post_max_size')?:'','timezone'=>$tz?:'','loadedExtensions'=>$exts,'content'=>$raw], JSON_INVALID_UTF8_SUBSTITUTE);`
	result, err := m.docker(ctx, 15*time.Second, "exec", "ezpanel-"+id, "php", "-d", "disable_functions=", "-d", "display_errors=0", "-d", "display_startup_errors=0", "-c", iniPath, "-r", script)
	if err != nil {
		return PHPInfoDetail{}, err
	}
	if result.Truncated {
		return PHPInfoDetail{}, localize.Error("error.php_information_exceeding_1mib_limit")
	}
	var raw struct {
		Version           string   `json:"version"`
		PHPIni            string   `json:"phpIni"`
		MemoryLimit       string   `json:"memoryLimit"`
		UploadMaxFilesize string   `json:"uploadMaxFilesize"`
		PostMaxSize       string   `json:"postMaxSize"`
		Timezone          string   `json:"timezone"`
		LoadedExtensions  []string `json:"loadedExtensions"`
		Content           string   `json:"content"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(result.Stdout)), &raw); err != nil {
		return PHPInfoDetail{}, err
	}
	if raw.PHPIni == "" {
		raw.PHPIni = iniPath
	}
	return PHPInfoDetail{
		Version:           raw.Version,
		InstallDir:        m.phpDirectory(id),
		PHPIni:            raw.PHPIni,
		MemoryLimit:       raw.MemoryLimit,
		UploadMaxFilesize: raw.UploadMaxFilesize,
		PostMaxSize:       raw.PostMaxSize,
		Timezone:          raw.Timezone,
		LoadedExtensions:  raw.LoadedExtensions,
		Content:           raw.Content,
		HTML:              renderPHPInfoHTML(raw.Version, raw.Content),
	}, nil
}

// renderPHPInfoHTML converts CLI phpinfo() text into the classic purple-header HTML phpinfo() layout.
func renderPHPInfoHTML(version, raw string) string {
	var b strings.Builder
	b.WriteString(`<!DOCTYPE html><html><head><meta charset="utf-8"><style>
body{background:#fff;color:#222;font-family:sans-serif;font-size:13px;margin:16px;}
.center{text-align:center;}
.center table{margin:12px auto;text-align:left;width:934px;max-width:100%;border-collapse:collapse;}
.center th{text-align:center!important;}
td,th{border:1px solid #666;font-size:12px;vertical-align:baseline;padding:4px 6px;word-break:break-word;}
h1{font-size:18px;margin:0;color:#000;}
h2{font-size:15px;margin:20px 0 6px;color:#000;}
.p{text-align:left;}
.e{background:#ccf;width:280px;font-weight:bold;color:#000;}
.h{background:#99c;font-weight:bold;color:#000;}
.v{background:#ddd;color:#000;}
.vr{background:#ddd;text-align:right;color:#000;}
.logo{float:right;font-size:26px;font-weight:900;font-style:italic;color:#222;background:#8892bf;border:2px solid #4f5b93;border-radius:50%;padding:2px 14px;line-height:1.2;}
</style></head><body><div class="center">`)

	b.WriteString(`<table><tr class="h"><td><span class="logo">php</span><h1 class="p">PHP Version `)
	b.WriteString(html.EscapeString(version))
	b.WriteString(`</h1></td></tr></table>`)

	lines := strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")
	inTable := false
	openTable := func() {
		if !inTable {
			b.WriteString(`<table>`)
			inTable = true
		}
	}
	closeTable := func() {
		if inTable {
			b.WriteString(`</table>`)
			inTable = false
		}
	}

	for i := 0; i < len(lines); i++ {
		line := strings.TrimRight(lines[i], " \t")
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || trimmed == "phpinfo()" || strings.HasPrefix(trimmed, "PHP Version =>") {
			continue
		}
		if strings.Contains(line, " => ") {
			parts := strings.Split(line, " => ")
			openTable()
			if len(parts) >= 3 && strings.TrimSpace(parts[0]) == "Directive" {
				b.WriteString(`<tr class="h"><th>`)
				b.WriteString(html.EscapeString(strings.TrimSpace(parts[0])))
				b.WriteString(`</th><th>`)
				b.WriteString(html.EscapeString(strings.TrimSpace(parts[1])))
				b.WriteString(`</th><th>`)
				b.WriteString(html.EscapeString(strings.TrimSpace(strings.Join(parts[2:], " => "))))
				b.WriteString(`</th></tr>`)
			} else if len(parts) >= 3 {
				b.WriteString(`<tr><td class="e">`)
				b.WriteString(html.EscapeString(strings.TrimSpace(parts[0])))
				b.WriteString(`</td><td class="v">`)
				b.WriteString(html.EscapeString(strings.TrimSpace(parts[1])))
				b.WriteString(`</td><td class="v">`)
				b.WriteString(html.EscapeString(strings.TrimSpace(strings.Join(parts[2:], " => "))))
				b.WriteString(`</td></tr>`)
			} else {
				b.WriteString(`<tr><td class="e">`)
				b.WriteString(html.EscapeString(strings.TrimSpace(parts[0])))
				b.WriteString(`</td><td class="v">`)
				b.WriteString(html.EscapeString(strings.TrimSpace(parts[1])))
				b.WriteString(`</td></tr>`)
			}
			continue
		}
		// Section heading (e.g., "Configuration", "Core", "curl", "Zend OPcache")
		closeTable()
		b.WriteString(`<h2>`)
		b.WriteString(html.EscapeString(trimmed))
		b.WriteString(`</h2>`)
	}
	closeTable()
	b.WriteString(`</div></body></html>`)
	return b.String()
}

type PHPFPMProfile struct {
	PM                 string
	MaxChildren        int
	StartServers       int
	MinSpareServers    int
	MaxSpareServers    int
	MaxRequests        int
	ProcessIdleTimeout string
}

// DefaultPHPFPMProfile picks balanced PHP-FPM concurrency settings for the given host memory in bytes.
func DefaultPHPFPMProfile(totalBytes uint64) PHPFPMProfile {
	gb := float64(totalBytes) / (1024 * 1024 * 1024)
	switch {
	case gb >= 120:
		return PHPFPMProfile{PM: "dynamic", MaxChildren: 1600, StartServers: 320, MinSpareServers: 180, MaxSpareServers: 800, MaxRequests: 3000, ProcessIdleTimeout: "10s"}
	case gb >= 90:
		return PHPFPMProfile{PM: "dynamic", MaxChildren: 1200, StartServers: 240, MinSpareServers: 140, MaxSpareServers: 600, MaxRequests: 3000, ProcessIdleTimeout: "10s"}
	case gb >= 60:
		return PHPFPMProfile{PM: "dynamic", MaxChildren: 900, StartServers: 180, MinSpareServers: 100, MaxSpareServers: 460, MaxRequests: 2500, ProcessIdleTimeout: "10s"}
	case gb >= 44:
		return PHPFPMProfile{PM: "dynamic", MaxChildren: 700, StartServers: 140, MinSpareServers: 80, MaxSpareServers: 360, MaxRequests: 2000, ProcessIdleTimeout: "10s"}
	case gb >= 28:
		return PHPFPMProfile{PM: "dynamic", MaxChildren: 500, StartServers: 100, MinSpareServers: 60, MaxSpareServers: 260, MaxRequests: 2000, ProcessIdleTimeout: "10s"}
	case gb >= 14:
		return PHPFPMProfile{PM: "dynamic", MaxChildren: 300, StartServers: 60, MinSpareServers: 40, MaxSpareServers: 160, MaxRequests: 1500, ProcessIdleTimeout: "10s"}
	case gb >= 7:
		return PHPFPMProfile{PM: "dynamic", MaxChildren: 180, StartServers: 40, MinSpareServers: 25, MaxSpareServers: 100, MaxRequests: 1000, ProcessIdleTimeout: "10s"}
	case gb >= 3.5:
		return PHPFPMProfile{PM: "dynamic", MaxChildren: 100, StartServers: 25, MinSpareServers: 15, MaxSpareServers: 60, MaxRequests: 1000, ProcessIdleTimeout: "10s"}
	case gb >= 1.7:
		return PHPFPMProfile{PM: "dynamic", MaxChildren: 50, StartServers: 12, MinSpareServers: 8, MaxSpareServers: 30, MaxRequests: 1000, ProcessIdleTimeout: "10s"}
	case gb >= 0.85:
		return PHPFPMProfile{PM: "dynamic", MaxChildren: 25, StartServers: 6, MinSpareServers: 4, MaxSpareServers: 15, MaxRequests: 500, ProcessIdleTimeout: "10s"}
	default:
		return PHPFPMProfile{PM: "ondemand", MaxChildren: 15, StartServers: 5, MinSpareServers: 3, MaxSpareServers: 10, MaxRequests: 500, ProcessIdleTimeout: "10s"}
	}
}

func HostPHPFPMProfile() PHPFPMProfile {
	if vm, err := mem.VirtualMemory(); err == nil && vm != nil && vm.Total > 0 {
		return DefaultPHPFPMProfile(vm.Total)
	}
	return DefaultPHPFPMProfile(2 * 1024 * 1024 * 1024)
}

func formatPHPFPMProcessBlock(p PHPFPMProfile) string {
	if p.PM == "dynamic" {
		return fmt.Sprintf("pm = dynamic\npm.max_children = %d\npm.start_servers = %d\npm.min_spare_servers = %d\npm.max_spare_servers = %d\npm.max_requests = %d",
			p.MaxChildren, p.StartServers, p.MinSpareServers, p.MaxSpareServers, p.MaxRequests)
	}
	return fmt.Sprintf("pm = ondemand\npm.max_children = %d\npm.process_idle_timeout = %s\npm.max_requests = %d",
		p.MaxChildren, p.ProcessIdleTimeout, p.MaxRequests)
}
