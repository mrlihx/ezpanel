package sitemonitor

import (
	"net/netip"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
)

var (
	spiderRegexMu    sync.RWMutex
	spiderRegexCache = make(map[string]*regexp.Regexp)
)

func getCompiledSpiderRegex(pattern string) *regexp.Regexp {
	spiderRegexMu.RLock()
	re, ok := spiderRegexCache[pattern]
	spiderRegexMu.RUnlock()
	if ok {
		return re
	}
	compiled, err := regexp.Compile("(?i)" + pattern)
	if err != nil {
		return nil
	}
	spiderRegexMu.Lock()
	if len(spiderRegexCache) >= 512 {
		clear(spiderRegexCache)
	}
	spiderRegexCache[pattern] = compiled
	spiderRegexMu.Unlock()
	return compiled
}

var AllClientTypes = []string{
	"360", "Safari", "Chrome", "Firefox", "Opera", "IE", "Edge",
	"蜘蛛", "机器", "扫描器", "QQ", "微信", "遨游", "搜狗", "猎豹", "UC",
}

var AllSpiderTypes = []string{
	"百度", "谷歌", "头条", "必应", "360", "搜狗", "神马", "Yandex", "假蜘蛛",
}

var staticExtSet = map[string]bool{
	"css": true, "js": true, "mjs": true, "map": true,
	"jpg": true, "jpeg": true, "png": true, "gif": true, "webp": true,
	"svg": true, "ico": true, "bmp": true, "avif": true,
	"woff": true, "woff2": true, "ttf": true, "eot": true, "otf": true,
	"mp4": true, "webm": true, "mp3": true, "wav": true,
	"zip": true, "tar": true, "gz": true, "rar": true, "7z": true,
	"pdf": true, "txt": true, "xml": true, "json": true,
}

func uriExtension(uri string) string {
	clean := uri
	if idx := strings.IndexByte(clean, '?'); idx >= 0 {
		clean = clean[:idx]
	}
	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(clean), "."))
	return ext
}

func isStaticResource(uri string) bool {
	ext := uriExtension(uri)
	return ext != "" && staticExtSet[ext]
}

// detectSpider 返回蜘蛛名称（百度/谷歌/头条/必应/360/搜狗/神马/Yandex/假蜘蛛 或自定义规则名）。
func detectSpider(ua string, customRules []SpiderRule) string {
	if ua == "" {
		return ""
	}
	lower := strings.ToLower(ua)
	for _, r := range customRules {
		if !r.Enabled || r.Pattern == "" {
			continue
		}
		if re := getCompiledSpiderRegex(r.Pattern); re != nil && re.MatchString(ua) {
			return r.Name
		}
	}
	switch {
	case strings.Contains(lower, "baiduspider"):
		return "百度"
	case strings.Contains(lower, "googlebot") || strings.Contains(lower, "adsbot-google"):
		return "谷歌"
	case strings.Contains(lower, "bytespider") || strings.Contains(lower, "toutiaospider"):
		return "头条"
	case strings.Contains(lower, "bingbot") || strings.Contains(lower, "msnbot"):
		return "必应"
	case strings.Contains(lower, "360spider") || strings.Contains(lower, "haosouspider"):
		return "360"
	case strings.Contains(lower, "sogou"):
		return "搜狗"
	case strings.Contains(lower, "yisouspider"):
		return "神马"
	case strings.Contains(lower, "yandex"):
		return "Yandex"
	case strings.Contains(lower, "applebot") || strings.Contains(lower, "duckduckbot") ||
		strings.Contains(lower, "twitterbot") || strings.Contains(lower, "slackbot") ||
		strings.Contains(lower, "telegrambot") || strings.Contains(lower, "whatsapp"):
		return ""
	case strings.Contains(lower, "mj12bot") || strings.Contains(lower, "ahrefsbot") ||
		strings.Contains(lower, "semrushbot") || strings.Contains(lower, "dotbot") ||
		strings.Contains(lower, "scrapy") || strings.Contains(lower, "spider") ||
		strings.Contains(lower, "crawler") || strings.Contains(lower, "bot/"):
		return "假蜘蛛"
	}
	return ""
}

// detectClient 归类 16 种客户端类型。
func detectClient(ua, spiderType string) string {
	if spiderType != "" {
		return "蜘蛛"
	}
	if ua == "" {
		return "机器"
	}
	lower := strings.ToLower(ua)
	switch {
	case strings.Contains(lower, "acunetix") || strings.Contains(lower, "netsparker") ||
		strings.Contains(lower, "appscan") || strings.Contains(lower, "sqlmap") ||
		strings.Contains(lower, "nikto") || strings.Contains(lower, "nessus") ||
		strings.Contains(lower, "masscan") || strings.Contains(lower, "nuclei") ||
		strings.Contains(lower, "nmap"):
		return "扫描器"
	case strings.Contains(lower, "curl/") || strings.Contains(lower, "wget/") ||
		strings.Contains(lower, "python-requests") || strings.Contains(lower, "python-urllib") ||
		strings.Contains(lower, "go-http-client") || strings.Contains(lower, "java/") ||
		strings.Contains(lower, "httpclient") || strings.Contains(lower, "axios/") ||
		strings.Contains(lower, "node-fetch") || strings.Contains(lower, "postmanruntime") ||
		strings.Contains(lower, "aiohttp") || strings.Contains(lower, "headless"):
		return "机器"
	case strings.Contains(lower, "micromessenger"):
		return "微信"
	case strings.Contains(lower, "qqbrowser") || strings.Contains(lower, "qq/"):
		return "QQ"
	case strings.Contains(lower, "ucbrowser") || strings.Contains(lower, "ucweb"):
		return "UC"
	case strings.Contains(lower, "metasr") || strings.Contains(lower, "se 2.x"):
		return "搜狗"
	case strings.Contains(lower, "maxthon"):
		return "遨游"
	case strings.Contains(lower, "lbbrowser"):
		return "猎豹"
	case strings.Contains(lower, "360se") || strings.Contains(lower, "360ee") || strings.Contains(lower, "qihoobrowser"):
		return "360"
	case strings.Contains(lower, "edg/") || strings.Contains(lower, "edge/"):
		return "Edge"
	case strings.Contains(lower, "opr/") || strings.Contains(lower, "opera"):
		return "Opera"
	case strings.Contains(lower, "msie") || strings.Contains(lower, "trident/"):
		return "IE"
	case strings.Contains(lower, "firefox/") || strings.Contains(lower, "fxios/"):
		return "Firefox"
	case strings.Contains(lower, "chrome/") || strings.Contains(lower, "crios/"):
		return "Chrome"
	case strings.Contains(lower, "safari/"):
		return "Safari"
	}
	return "机器"
}

func isPageView(method, uri string, status int, spiderType, clientType string) bool {
	if method != "GET" && method != "HEAD" {
		return false
	}
	if status < 200 || status >= 400 {
		return false
	}
	if spiderType != "" || clientType == "机器" || clientType == "扫描器" {
		return false
	}
	return !isStaticResource(uri)
}

func normalizeProvince(prov string) string {
	p := strings.TrimSpace(prov)
	if p == "" || p == "0" {
		return ""
	}
	return p
}

func matchExclude(rules ExcludeRulesConfig, host, ip, method, uri string, status int, ua string) bool {
	for _, h := range rules.ExcludeHosts {
		if h != "" && strings.EqualFold(h, host) {
			return true
		}
	}
	if ip != "" && len(rules.ExcludeIPs) > 0 {
		addr, addrErr := netip.ParseAddr(strings.TrimSpace(ip))
		if addrErr == nil {
			addr = addr.Unmap()
		}
		for _, eip := range rules.ExcludeIPs {
			eip = strings.TrimSpace(eip)
			if eip == "" {
				continue
			}
			if eip == ip {
				return true
			}
			if addrErr == nil {
				if strings.Contains(eip, "/") {
					if pfx, err := netip.ParsePrefix(eip); err == nil && pfx.Contains(addr) {
						return true
					}
				} else if a, err := netip.ParseAddr(eip); err == nil && a.Unmap() == addr {
					return true
				}
			}
		}
	}
	for _, m := range rules.ExcludeMethods {
		if m != "" && strings.EqualFold(m, method) {
			return true
		}
	}
	for _, sc := range rules.ExcludeStatusCodes {
		if sc == status {
			return true
		}
	}
	ext := uriExtension(uri)
	if ext != "" {
		for _, ex := range rules.ExcludeExtensions {
			if strings.EqualFold(strings.TrimPrefix(ex, "."), ext) {
				return true
			}
		}
	}
	for _, u := range rules.ExcludeURIs {
		if u != "" && strings.HasPrefix(uri, u) {
			return true
		}
	}
	lowerUA := strings.ToLower(ua)
	for _, eua := range rules.ExcludeUAs {
		if eua != "" && strings.Contains(lowerUA, strings.ToLower(eua)) {
			return true
		}
	}
	return false
}
