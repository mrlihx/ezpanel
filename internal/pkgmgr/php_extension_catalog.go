package pkgmgr

import (
	"ezpanel/internal/localize"
	"path/filepath"
	"strings"
)

type PHPExtensionOption struct {
	Name        string `json:"name"`
	Category    string `json:"category"`
	Description string `json:"description"`
	Module      string `json:"module"`
	Source      string `json:"source"`
	Notice      string `json:"notice,omitempty"`
	Disabled    bool   `json:"disabled"`
}

// 显示名保留面板习惯；真实模块名和安装来源单独解析。
var phpExtensionCatalog = []PHPExtensionOption{
	{Name: "ionCube"},
	{Name: "fileinfo"},
	{Name: "opcache"},
	{Name: "memcache"},
	{Name: "memcached"},
	{Name: "redis"},
	{Name: "mcrypt"},
	{Name: "apcu"},
	{Name: "imagemagick"},
	{Name: "xdebug"},
	{Name: "imap"},
	{Name: "exif"},
	{Name: "intl"},
	{Name: "xsl"},
	{Name: "Swoole4"},
	{Name: "xlswriter"},
	{Name: "oci8"},
	{Name: "pdo_oci"},
	{Name: "rdkafka"},
	{Name: "geoip"},
	{Name: "yaf"},
	{Name: "phalcon"},
	{Name: "php_mongodb"},
	{Name: "yac"},
	{Name: "sg11"},
	{Name: "sg14"},
	{Name: "sg15"},
	{Name: "sg16"},
	{Name: "sg17"},
	{Name: "xload"},
	{Name: "pgsql"},
	{Name: "ssh2"},
	{Name: "grpc"},
	{Name: "xhprof"},
	{Name: "pdo_pgsql"},
	{Name: "readline"},
	{Name: "snmp"},
	{Name: "ldap"},
	{Name: "enchant"},
	{Name: "pspell"},
	{Name: "bcmath"},
	{Name: "gd"},
	{Name: "zip"},
	{Name: "soap"},
	{Name: "sockets"},
	{Name: "pcntl"},
	{Name: "bz2"},
	{Name: "sysvshm"},
	{Name: "calendar"},
	{Name: "gmp"},
	{Name: "sysvmsg"},
	{Name: "igbinary"},
	{Name: "zmq"},
	{Name: "zstd"},
	{Name: "smbclient"},
	{Name: "event"},
	{Name: "mailparse"},
	{Name: "yaml"},
}

func PHPExtensionModule(name string) string {
	switch name = strings.ToLower(name); name {
	case "zend opcache":
		return "opcache"
	case "ioncube loader", "ioncube":
		return "ioncube"
	case "sg11", "sg14", "sg15", "sg16", "sg17", "sourceguardian":
		return "sourceguardian"
	case "swoole4":
		return "swoole"
	case "imagemagick":
		return "imagick"
	case "php_mongodb":
		return "mongodb"
	}
	return name
}
func phpExtensionSource(id, module string) string {
	switch module {
	case "bcmath", "fileinfo", "opcache", "exif", "intl", "xsl", "pgsql", "pdo_pgsql", "readline", "snmp", "ldap", "enchant", "bz2", "sysvshm", "sysvsem", "sysvmsg", "calendar", "gmp", "gd", "zip", "soap", "sockets", "pcntl", "shmop", "gettext", "dba", "ftp", "tidy", "ffi", "mysqli", "pdo_mysql":
		return "php"
	case "imap", "pspell":
		if phpBranch(id) < "8.4" {
			return "php"
		}
	case "pdo_oci":
		if phpBranch(id) < "8.3" {
			return "php"
		}
	case "ioncube", "sourceguardian":
		return "loader"
	case "xload":
		return "manual"
	}
	return "pecl"
}
func PHPExtensionCatalog(id string) []PHPExtensionOption {
	rows := append([]PHPExtensionOption(nil), phpExtensionCatalog...)
	for i := range rows {
		row := &rows[i]
		row.Module = PHPExtensionModule(row.Name)
		row.Source = phpExtensionSource(id, row.Module)
		switch row.Module {
		case "sourceguardian":
			row.Notice = localize.Encode(localize.New("php.installation_of_the_current_official_source_guardian"))
		case "swoole":
			row.Notice = localize.Encode(localize.New("php.this_entrance_is_equipped_with_swoole_4"))
		case "oci8", "pdo_oci":
			row.Notice = localize.Encode(localize.New("php.the_installation_of_oracle_instant_clinic_basic"))
		case "xload":
			row.Notice = localize.Encode(localize.New("php.there_is_no_verifiable_source_of_the"))
			row.Disabled = true
		}
	}
	return rows
}

func (m *Manager) phpExtensionINI(id, name string) string {
	order := "50"
	if name == "ioncube" {
		order = "00"
	}
	return filepath.Join(m.phpDirectory(id), "conf.d", order+"-panel-"+name+".ini")
}
