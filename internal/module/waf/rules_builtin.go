package waf

import "ezpanel/internal/localize"

// BuiltinRule 表示一条内置安全检测规则。
type BuiltinRule struct {
	ID          string `json:"id"`
	Group       string `json:"group"`      // sensitive | sqli | xss | rce | traversal | scanner | upload
	GroupLabel  string `json:"groupLabel"` // 中文分组名
	Name        string `json:"name"`
	Description string `json:"description"`
	Target      string `json:"target"`  // uri | query | args | user_agent | upload
	Pattern     string `json:"pattern"` // PCRE 正则（OpenResty ngx.re.find）
	Enabled     bool   `json:"enabled"`
	Action      string `json:"action"` // block | observe
}

// builtinCatalog 是精选低误报规则库，参考 1Panel / 宝塔常见 Web 攻击防护分组。
var builtinCatalog = []BuiltinRule{
	// 敏感文件与配置泄露
	{
		ID: "sensitive-vcs", Group: "sensitive",
		Target: "uri", Pattern: `/(?:\.git(?:/|$)|\.svn(?:/|$)|\.hg(?:/|$)|\.env(?:[./]|$)|\.ht(?:access|passwd)$)`,
		Enabled: true, Action: "block",
	},
	{
		ID: "sensitive-backup", Group: "sensitive",
		Target: "uri", Pattern: `\.(?:sql|bak|old|orig|swp|swo|dump|tar\.gz|tgz|zip|rar|7z)$`,
		Enabled: true, Action: "block",
	},
	{
		ID: "sensitive-cms", Group: "sensitive",
		Target: "uri", Pattern: `(?:/wp-config\.php|/xmlrpc\.php|/phpinfo\.php|/\.DS_Store|/actuator(?:/env|/heapdump|/mappings)?)`,
		Enabled: true, Action: "block",
	},
	// SQL 注入
	{
		ID: "sqli-union", Group: "sqli",
		Target: "args", Pattern: `\bunion\b[\s/+*]+(?:all[\s/+*]+)?\bselect\b`,
		Enabled: true, Action: "block",
	},
	{
		ID: "sqli-func", Group: "sqli",
		Target: "args", Pattern: `(?:information_schema\b|extractvalue\s*\(|updatexml\s*\(|benchmark\s*\(|sleep\s*\(\s*\d+\s*\)|waitfor\s+delay\b|load_file\s*\(|into\s+(?:out|dump)file\b)`,
		Enabled: true, Action: "block",
	},
	{
		ID: "sqli-boolean", Group: "sqli",
		Target: "args", Pattern: `(?:['"]\s*(?:or|and)\s+['"]?\d+['"]?\s*=\s*['"]?\d+|;\s*(?:drop|alter|truncate|delete|insert|update)\s+(?:table|database|from|into)\b)`,
		Enabled: true, Action: "block",
	},
	// XSS 跨站脚本
	{
		ID: "xss-script", Group: "xss",
		Target: "args", Pattern: `(?:<\s*script\b|</\s*script\s*>|\bjavascript\s*:|\bvbscript\s*:)`,
		Enabled: true, Action: "block",
	},
	{
		ID: "xss-event", Group: "xss",
		Target: "args", Pattern: `<\s*(?:img|svg|iframe|body|input|details|marquee|object|embed)\b[^>]*\bon[a-z]+\s*=`,
		Enabled: true, Action: "block",
	},
	// 命令注入与代码执行
	{
		ID: "rce-shell", Group: "rce",
		Target: "args", Pattern: `(?:[;|` + "`" + `]\s*(?:cat|id|whoami|uname|wget|curl|nc|bash|sh|python3?|perl|php)\b|\$\(\s*(?:cat|id|whoami|wget|curl|bash|sh)\b)`,
		Enabled: true, Action: "block",
	},
	{
		ID: "rce-php-jndi", Group: "rce",
		Target: "args", Pattern: `(?:\$\{\s*jndi\s*:|(?:eval|assert|system|passthru|shell_exec|popen|proc_open)\s*\(|php://(?:input|filter))`,
		Enabled: true, Action: "block",
	},
	// 目录穿越
	{
		ID: "traversal-dotdot", Group: "traversal",
		Target: "args", Pattern: `(?:\.\./\.\./|%2e%2e(?:/|%2f)|/etc/(?:passwd|shadow|hosts)|/proc/self/environ|win\.ini)`,
		Enabled: true, Action: "block",
	},
	// 恶意扫描器与爬虫
	{
		ID: "scanner-ua", Group: "scanner",
		Target: "user_agent", Pattern: `(?:sqlmap|nikto|nmap|masscan|dirbuster|gobuster|ffuf|wfuzz|acunetix|netsparker|appscan|nessus|openvas|nuclei|zgrab|httpx|hydra|havij)`,
		Enabled: true, Action: "block",
	},
	// 危险文件上传 / 动态脚本执行
	{
		ID: "upload-webshell", Group: "upload",
		Target: "uri", Pattern: `/(?:uploads?|static|assets|images?|media|files?)/.*\.(?:php[3-8]?|phtml|phar|jsp|jspx|asp|aspx|cgi|sh)$`,
		Enabled: true, Action: "block",
	},
}

func defaultBuiltinRules() []BuiltinRule {
	out := make([]BuiltinRule, len(builtinCatalog))
	copy(out, builtinCatalog)
	for i := range out {
		rule := &out[i]
		code := "waf.rule." + rule.ID
		rule.Name = localize.Chinese.Render(localize.New(code + ".name"))
		rule.Description = localize.Chinese.Render(localize.New(code + ".description"))
		rule.GroupLabel = localize.Chinese.Render(localize.New("waf.group." + rule.Group))
	}
	return out
}
