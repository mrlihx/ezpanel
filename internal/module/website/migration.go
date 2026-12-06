package website

import (
	"encoding/json"

	"ezpanel/internal/localize"
	"ezpanel/internal/store"
)

// ValidateMigratedSite 使用站点编辑的输入校验，保留已规范化的域名和目录。
func (m *Module) ValidateMigratedSite(row store.Website) (store.Website, error) {
	var domains []string
	if json.Unmarshal([]byte(row.Domains), &domains) != nil {
		return row, localize.Error("error.invalid_list_of_domain_names")
	}
	if err := validateRewrite(row.RewriteRule); err != nil {
		return row, err
	}
	// 目标机应重新绑定证书、环境变量和预先安装的运行环境。
	row.SSLEnabled, row.ForceHTTPS, row.SSLAllowMismatch = false, false, false
	row.CertificateID, row.RuntimeEnv, row.RuntimeRegistry = "", "", ""
	row.SSLBindings = nil
	row.Enabled, row.RuntimeAutoStart, row.RootCreatedByPanel = false, false, false
	row.RuntimeExposePort = false

	return m.validate(input{
		ProjectType: row.ProjectType, Name: row.Name, Domains: domains, Type: row.Type,
		Root: row.Root, ProxyRoutes: row.ProxyRoutes, Remark: row.Remark, PHPVersion: row.PHPVersion,
		RuntimeEnvironment: row.RuntimeEnvironment, RuntimeVersion: row.RuntimeVersion,
		RuntimeLaunch: row.RuntimeLaunch, RuntimeEntry: row.RuntimeEntry, RuntimeCommand: row.RuntimeCommand,
		RuntimePort: row.RuntimePort, RuntimeWorkers: row.RuntimeWorkers, RuntimeThreads: row.RuntimeThreads,
		RuntimeTimeout: row.RuntimeTimeout, RuntimeFile: row.RuntimeFile,
		RuntimePackageManager: row.RuntimePackageManager, RuntimeScript: row.RuntimeScript,
	}, row)
}
