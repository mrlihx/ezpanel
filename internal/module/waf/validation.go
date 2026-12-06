package waf

import (
	"net/netip"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"ezpanel/internal/localize"
)

var validHeaderName = regexp.MustCompile(`^[A-Za-z0-9-]+$`)

func ipv4ToUint32(addr netip.Addr) uint32 {
	b := addr.As4()
	return uint32(b[0])<<24 | uint32(b[1])<<16 | uint32(b[2])<<8 | uint32(b[3])
}

func normalizeIPOrCIDRList(list []string, maxLen int) ([]string, error) {
	if len(list) > maxLen {
		return nil, localize.Error("error.the_number_of_ip_net_list_entries")
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(list))
	for _, raw := range list {
		item := strings.TrimSpace(raw)
		if item == "" {
			continue
		}
		var normalized string
		if strings.Contains(item, "-") {
			left, right, ok := strings.Cut(item, "-")
			if !ok {
				return nil, localize.Error("error.the_ip_paragraph_format_shall_be_the")
			}
			a1, err1 := netip.ParseAddr(strings.TrimSpace(left))
			a2, err2 := netip.ParseAddr(strings.TrimSpace(right))
			if err1 != nil || err2 != nil || !a1.Unmap().Is4() || !a2.Unmap().Is4() {
				return nil, localize.Error("error.ip_paragraph_only_supports_a_valid_ipv4")
			}
			a1 = a1.Unmap()
			a2 = a2.Unmap()
			if ipv4ToUint32(a1) > ipv4ToUint32(a2) {
				return nil, localize.Error("error.the_start_address_of_the_ip_segment")
			}
			normalized = a1.String() + "-" + a2.String()
		} else if strings.Contains(item, "/") {
			prefix, err := netip.ParsePrefix(item)
			if err != nil || prefix.Addr().Is4In6() {
				return nil, localize.Error("error.please_enter_a_standard_ipv4_or_ipv6")
			}
			normalized = prefix.Masked().String()
		} else {
			addr, err := netip.ParseAddr(item)
			if err != nil || addr.Zone() != "" {
				return nil, localize.Error("error.ip_list_must_fill_out_a_valid")
			}
			normalized = addr.Unmap().String()
		}
		if !seen[normalized] {
			seen[normalized] = true
			out = append(out, normalized)
		}
	}
	return out, nil
}

func normalizeStringList(list []string, maxLen, maxItemLen int) ([]string, error) {
	if len(list) > maxLen {
		return nil, localize.Error("error.list_of_entries_exceeding_the_maximum")
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(list))
	for _, raw := range list {
		v := strings.TrimSpace(raw)
		if v == "" {
			continue
		}
		if len(v) > maxItemLen || strings.ContainsRune(v, 0) {
			return nil, localize.Error("error.list_item_is_too_long_or_contains")
		}
		if !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	return out, nil
}

func normalizeExtensionList(list []string, maxLen int) ([]string, error) {
	if len(list) > maxLen {
		return nil, localize.Error("error.number_of_extensions_above_ceiling")
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(list))
	for _, raw := range list {
		v := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(raw), "."))
		if v == "" {
			continue
		}
		if len(v) > 24 || strings.ContainsAny(v, "/\\?#@ ") {
			return nil, localize.Error("error.invalid_file_extension_format")
		}
		if !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	return out, nil
}

func normalizePathList(list []string, maxLen int, allowRoot bool) ([]string, error) {
	if len(list) > maxLen {
		return nil, localize.Error("error.path_list_above_limit")
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(list))
	for _, raw := range list {
		v := strings.TrimSpace(raw)
		if v == "" {
			continue
		}
		if len(v) > 256 || !strings.HasPrefix(v, "/") || strings.ContainsAny(v, "?#\\") ||
			strings.IndexFunc(v, func(r rune) bool { return !unicode.IsPrint(r) }) >= 0 {
			return nil, localize.Error("error.path_must_be_a_valid_url_path")
		}
		cleaned := path.Clean(v)
		if !allowRoot && cleaned == "/" {
			return nil, localize.Error("error.intercept_path_cannot_be_root_path")
		}
		if !seen[cleaned] {
			seen[cleaned] = true
			out = append(out, cleaned)
		}
	}
	return out, nil
}

func validateGlobalConfig(cfg *GlobalConfig) error {
	if !slices.Contains([]string{"block", "observe"}, cfg.Mode) {
		return localize.Error("error.protection_mode_only_supports_block_or_observ")
	}
	if !slices.Contains([]string{"block", "observe", "challenge"}, cfg.CCAction) {
		return localize.Error("error.cc_disposal_action_only_supports_block_observ")
	}
	if cfg.CCWindowSeconds < 1 || cfg.CCWindowSeconds > 3600 {
		return localize.Error("error.cc_access_must_be_between_1_and")
	}
	if cfg.CCMaxRequests < 1 || cfg.CCMaxRequests > 100000 {
		return localize.Error("error.cc_visits_must_be_between_1_and")
	}
	if cfg.CCBlockSeconds == 0 {
		cfg.CCBlockSeconds = 7200
	}
	if cfg.CCBlockSeconds < 1 || cfg.CCBlockSeconds > 86400*365 {
		return localize.Error("error.cc_lockdown_time_must_be_between_1")
	}
	if cfg.CCDailyMaxRequests == 0 {
		cfg.CCDailyMaxRequests = 5000
	}
	if cfg.CCSingleIPEnabled && cfg.CCDailyMaxRequests < 5000 {
		return localize.Error("error.the_maximum_number_of_ip_defense_visits")
	}
	if cfg.CCDailyMaxTrafficMB == 0 {
		cfg.CCDailyMaxTrafficMB = 1024
	}
	if cfg.CCDailyMaxTrafficMB < 1 || cfg.CCDailyMaxTrafficMB > 1048576 {
		return localize.Error("error.single_ip_defense_maximum_flow_must_be")
	}
	if cfg.CCVerifyMode == "" {
		cfg.CCVerifyMode = "off"
	}
	if !slices.Contains([]string{"off", "browser", "human", "js"}, cfg.CCVerifyMode) {
		return localize.Error("error.access_authentication_method_is_invalid")
	}
	if cfg.AutoBanWindow < 10 || cfg.AutoBanWindow > 86400 {
		return localize.Error("error.automatically_blocked_detection_window_must_be_between")
	}
	if cfg.AutoBanThreshold < 1 || cfg.AutoBanThreshold > 10000 {
		return localize.Error("error.the_automatic_ban_threshold_must_be_between")
	}
	if cfg.AutoBanDuration < 0 || cfg.AutoBanDuration > 86400*365 {
		return localize.Error("error.invalid_time_limit_for_automatic_containment")
	}
	if cfg.RetentionDays < 1 || cfg.RetentionDays > 365 {
		return localize.Error("error.logs_must_keep_between_1_and_365")
	}
	if len(cfg.BlockHTML) > 32768 {
		return localize.Error("error.custom_intercept_page_html_cannot_exceed_32kb")
	}
	var err error
	if cfg.AllowIPs, err = normalizeIPOrCIDRList(cfg.AllowIPs, 1024); err != nil {
		return err
	}
	if cfg.DenyIPs, err = normalizeIPOrCIDRList(cfg.DenyIPs, 1024); err != nil {
		return err
	}
	if cfg.AllowUAs, err = normalizeStringList(cfg.AllowUAs, 512, 256); err != nil {
		return err
	}
	if cfg.DenyUAs, err = normalizeStringList(cfg.DenyUAs, 512, 256); err != nil {
		return err
	}
	if cfg.AllowPaths, err = normalizePathList(cfg.AllowPaths, 512, true); err != nil {
		return err
	}
	if cfg.DenyPaths, err = normalizePathList(cfg.DenyPaths, 512, false); err != nil {
		return err
	}
	cfg.DisabledRuleGroups = nonNilSlice(cfg.DisabledRuleGroups)

	if err = normalizeRealIP(&cfg.RealIP); err != nil {
		return err
	}

	// Attack Alert
	if cfg.AttackAlert.WindowSeconds < 10 || cfg.AttackAlert.WindowSeconds > 86400 {
		cfg.AttackAlert.WindowSeconds = 300
	}
	if cfg.AttackAlert.Threshold < 1 || cfg.AttackAlert.Threshold > 100000 {
		cfg.AttackAlert.Threshold = 30
	}
	if cfg.AttackAlert.CooldownSeconds < 30 || cfg.AttackAlert.CooldownSeconds > 86400 {
		cfg.AttackAlert.CooldownSeconds = 600
	}
	cfg.AttackAlert.ChannelIDs = nonNilSlice(cfg.AttackAlert.ChannelIDs)
	if cfg.AttackAlert.DigestFrequency != "daily" && cfg.AttackAlert.DigestFrequency != "weekly" {
		cfg.AttackAlert.DigestFrequency = "daily"
	}
	cfg.AttackAlert.DigestChannelIDs = nonNilSlice(cfg.AttackAlert.DigestChannelIDs)

	// Static Protect
	if cfg.StaticProtect.Extensions, err = normalizeExtensionList(cfg.StaticProtect.Extensions, 64); err != nil {
		return err
	}
	if cfg.StaticProtect.AllowedReferers, err = normalizeStringList(cfg.StaticProtect.AllowedReferers, 128, 256); err != nil {
		return err
	}
	if cfg.StaticProtect.CCWindowSeconds < 1 || cfg.StaticProtect.CCWindowSeconds > 3600 {
		cfg.StaticProtect.CCWindowSeconds = 60
	}
	if cfg.StaticProtect.CCMaxRequests < 1 || cfg.StaticProtect.CCMaxRequests > 100000 {
		cfg.StaticProtect.CCMaxRequests = 600
	}

	// Single URL CC
	if len(cfg.SingleURLCC.Rules) > 100 {
		return localize.Error("error.single_url_cc_rule_maximum_100")
	}
	cleanSingle := make([]SingleURLCCRule, 0, len(cfg.SingleURLCC.Rules))
	for _, r := range cfg.SingleURLCC.Rules {
		r.Path = strings.TrimSpace(r.Path)
		if r.Path == "" {
			continue
		}
		if !strings.HasPrefix(r.Path, "/") {
			return localize.Error("error.single_url_cc_path_must_start_with")
		}
		if len(r.Path) > 1 {
			r.Path = strings.TrimRight(r.Path, "/")
			if r.Path == "" {
				r.Path = "/"
			}
		}
		if r.WindowSeconds < 1 || r.WindowSeconds > 3600 {
			r.WindowSeconds = 60
		}
		if r.MaxRequests < 1 || r.MaxRequests > 100000 {
			r.MaxRequests = 30
		}
		if !slices.Contains([]string{"block", "observe", "challenge"}, r.Action) {
			r.Action = "block"
		}
		cleanSingle = append(cleanSingle, r)
	}
	cfg.SingleURLCC.Rules = cleanSingle

	// URL Enhanced
	if len(cfg.URLEnhanced.Rules) > 200 {
		return localize.Error("error.up_to_200_url_enhancement_rules")
	}
	cleanEnh := make([]URLEnhancedRule, 0, len(cfg.URLEnhanced.Rules))
	for _, r := range cfg.URLEnhanced.Rules {
		r.URL = strings.TrimSpace(r.URL)
		if r.URL == "" {
			continue
		}
		if r.MatchType != "regex" {
			r.MatchType = "url"
		} else if _, err := regexp.Compile(r.URL); err != nil {
			return localize.Error("error.invalid_url_regexp", r.URL)
		}
		if !slices.Contains([]string{"js", "browser", "human"}, r.VerifyMode) {
			r.VerifyMode = "js"
		}
		if r.Params, err = normalizeStringList(r.Params, 100, 256); err != nil {
			return err
		}
		cleanEnh = append(cleanEnh, r)
	}
	cfg.URLEnhanced.Rules = cleanEnh
	if cfg.URLEnhanced.Paths, err = normalizePathList(cfg.URLEnhanced.Paths, 128, true); err != nil {
		return err
	}
	if !slices.Contains([]string{"challenge", "block"}, cfg.URLEnhanced.Action) {
		cfg.URLEnhanced.Action = "challenge"
	}
	if cfg.URLEnhanced.WindowSeconds < 1 || cfg.URLEnhanced.WindowSeconds > 3600 {
		cfg.URLEnhanced.WindowSeconds = 60
	}
	if cfg.URLEnhanced.MaxRequests < 1 || cfg.URLEnhanced.MaxRequests > 10000 {
		cfg.URLEnhanced.MaxRequests = 20
	}

	// Challenge Whitelist
	if cfg.ChallengeWhitelist.TTLSeconds < 60 || cfg.ChallengeWhitelist.TTLSeconds > 86400*7 {
		cfg.ChallengeWhitelist.TTLSeconds = 1800
	}
	if cfg.ChallengeWhitelist.IPs, err = normalizeIPOrCIDRList(cfg.ChallengeWhitelist.IPs, 256); err != nil {
		return err
	}
	if cfg.ChallengeWhitelist.Paths, err = normalizePathList(cfg.ChallengeWhitelist.Paths, 256, true); err != nil {
		return err
	}

	// Access Filtering
	if !slices.Contains([]string{"block", "challenge", "observe"}, cfg.NonBrowser.Action) {
		cfg.NonBrowser.Action = "challenge"
	}
	if cfg.NonBrowser.ExcludePaths, err = normalizePathList(cfg.NonBrowser.ExcludePaths, 128, true); err != nil {
		return err
	}
	if !slices.Contains([]string{"block", "observe"}, cfg.HTTPFilter.Action) {
		cfg.HTTPFilter.Action = "block"
	}
	if len(cfg.HTTPFilter.AllowedMethods) == 0 {
		cfg.HTTPFilter.AllowedMethods = []string{"GET", "POST", "HEAD", "PUT", "DELETE", "PATCH", "OPTIONS"}
	} else {
		for i, m := range cfg.HTTPFilter.AllowedMethods {
			cfg.HTTPFilter.AllowedMethods[i] = strings.ToUpper(strings.TrimSpace(m))
		}
	}
	if cfg.HTTPFilter.ResponseStatus == 0 {
		cfg.HTTPFilter.ResponseStatus = 403
	}
	cleanHdrs := make([]HeaderLimitRule, 0, len(cfg.HTTPFilter.HeaderLimits))
	for _, h := range cfg.HTTPFilter.HeaderLimits {
		name := strings.ToLower(strings.TrimSpace(h.Name))
		if name == "" || !validHeaderName.MatchString(name) {
			continue
		}
		maxLen := h.MaxLength
		if maxLen < 1 {
			maxLen = 500
		}
		if maxLen > 1048576 {
			maxLen = 1048576
		}
		cleanHdrs = append(cleanHdrs, HeaderLimitRule{Name: name, MaxLength: maxLen})
	}
	cfg.HTTPFilter.HeaderLimits = cleanHdrs
	if cfg.HTTPFilter.MaxContentLength < 1024 {
		cfg.HTTPFilter.MaxContentLength = 800000
	}
	if cfg.HTTPFilter.MaxPostParams < 1 {
		cfg.HTTPFilter.MaxPostParams = 8000
	}
	if cfg.HTTPFilter.MaxGetParams < 1 {
		cfg.HTTPFilter.MaxGetParams = 1000
	}
	if cfg.HTTPFilter.MaxURILength < 128 || cfg.HTTPFilter.MaxURILength > 65536 {
		cfg.HTTPFilter.MaxURILength = 4096
	}
	if cfg.HTTPFilter.MaxHeaders < 10 || cfg.HTTPFilter.MaxHeaders > 500 {
		cfg.HTTPFilter.MaxHeaders = 100
	}

	if cfg.GeoBlockForeign.Enabled && cfg.GeoBlockDomestic.Enabled {
		return localize.Error("error.the_ban_on_visits_abroad_and_domestic")
	}
	if !slices.Contains([]string{"block", "observe"}, cfg.GeoBlockForeign.Action) {
		cfg.GeoBlockForeign.Action = "block"
	}
	if cfg.GeoBlockForeign.ExcludePaths, err = normalizePathList(cfg.GeoBlockForeign.ExcludePaths, 128, true); err != nil {
		return err
	}
	if !slices.Contains([]string{"block", "observe"}, cfg.GeoBlockDomestic.Action) {
		cfg.GeoBlockDomestic.Action = "block"
	}
	if cfg.GeoBlockDomestic.ExcludePaths, err = normalizePathList(cfg.GeoBlockDomestic.ExcludePaths, 128, true); err != nil {
		return err
	}

	if !slices.Contains([]string{"block", "observe"}, cfg.URLTypeBlock.Action) {
		cfg.URLTypeBlock.Action = "block"
	}
	if cfg.URLTypeBlock.ResponseStatus == 0 {
		cfg.URLTypeBlock.ResponseStatus = 403
	}
	cleanURLRules := make([]URLMethodRule, 0, len(cfg.URLTypeBlock.Rules))
	for _, r := range cfg.URLTypeBlock.Rules {
		r.URL = strings.TrimSpace(r.URL)
		if r.URL == "" {
			continue
		}
		if r.Mode != "allow_only" {
			r.Mode = "block"
		}
		methods := make([]string, 0, len(r.Methods))
		for _, m := range r.Methods {
			m = strings.ToUpper(strings.TrimSpace(m))
			if m != "" && !slices.Contains(methods, m) {
				methods = append(methods, m)
			}
		}
		r.Methods = methods
		cleanURLRules = append(cleanURLRules, r)
	}
	cfg.URLTypeBlock.Rules = cleanURLRules
	if cfg.URLTypeBlock.Extensions, err = normalizeExtensionList(cfg.URLTypeBlock.Extensions, 128); err != nil {
		return err
	}
	if cfg.URLTypeBlock.BlockedContentTypes, err = normalizeStringList(cfg.URLTypeBlock.BlockedContentTypes, 64, 128); err != nil {
		return err
	}

	if cfg.APIProtect.Paths, err = normalizePathList(cfg.APIProtect.Paths, 128, true); err != nil {
		return err
	}
	if cfg.APIProtect.WindowSeconds < 1 || cfg.APIProtect.WindowSeconds > 3600 {
		cfg.APIProtect.WindowSeconds = 60
	}
	if cfg.APIProtect.MaxRequests < 1 || cfg.APIProtect.MaxRequests > 100000 {
		cfg.APIProtect.MaxRequests = 300
	}
	if cfg.APIProtect.MaxBodyKB < 1 || cfg.APIProtect.MaxBodyKB > 102400 {
		cfg.APIProtect.MaxBodyKB = 2048
	}
	cfg.APIProtect.RequiredHeader = strings.TrimSpace(cfg.APIProtect.RequiredHeader)
	if cfg.APIProtect.RequiredHeader != "" && !validHeaderName.MatchString(cfg.APIProtect.RequiredHeader) {
		return localize.Error("error.api_must_request_invalid_header_name")
	}
	if !slices.Contains([]string{"block", "observe"}, cfg.APIProtect.Action) {
		cfg.APIProtect.Action = "block"
	}

	if cfg.SpiderPool.AllowedBots, err = normalizeStringList(cfg.SpiderPool.AllowedBots, 128, 128); err != nil {
		return err
	}
	if cfg.SpiderPool.BlockedBots, err = normalizeStringList(cfg.SpiderPool.BlockedBots, 128, 128); err != nil {
		return err
	}
	if !slices.Contains([]string{"block", "observe"}, cfg.SpiderPool.Action) {
		cfg.SpiderPool.Action = "block"
	}

	// VulnDefense defaults
	for _, ptr := range []*string{
		&cfg.VulnDefense.SQLiAction,
		&cfg.VulnDefense.XSSAction,
		&cfg.VulnDefense.RCEAction,
		&cfg.VulnDefense.SensitiveAction,
		&cfg.VulnDefense.UploadAction,
		&cfg.VulnDefense.ScannerAction,
		&cfg.VulnDefense.DirScanAction,
	} {
		if !slices.Contains([]string{"block", "observe"}, *ptr) {
			*ptr = "block"
		}
	}
	for _, stPtr := range []*int{
		&cfg.HTTPFilter.ResponseStatus,
		&cfg.URLTypeBlock.ResponseStatus,
		&cfg.APIProtect.ResponseStatus,
		&cfg.SpiderPool.ResponseStatus,
		&cfg.VulnDefense.SQLiStatus,
		&cfg.VulnDefense.XSSStatus,
		&cfg.VulnDefense.UploadStatus,
		&cfg.VulnDefense.ScannerStatus,
		&cfg.URLKeywords.ResponseStatus,
		&cfg.ForbiddenWords.ResponseStatus,
	} {
		if !slices.Contains([]int{200, 403, 404, 444, 500, 502, 503}, *stPtr) {
			*stPtr = 403
		}
	}
	if !slices.Contains([]int{200, 403, 404, 444, 500, 502, 503}, cfg.VulnDefense.DirScanStatus) {
		cfg.VulnDefense.DirScanStatus = 444
	}
	for _, pat := range []string{
		cfg.VulnDefense.ScannerHeaderRegex,
		cfg.VulnDefense.ScannerCookieRegex,
		cfg.VulnDefense.ScannerArgsRegex,
	} {
		if strings.TrimSpace(pat) != "" {
			if _, err := regexp.Compile(pat); err != nil {
				return localize.Error("error.invalid_scanner_regexp", err.Error())
			}
		}
	}
	if cfg.VulnDefense.UploadBlockedExts, err = normalizeExtensionList(cfg.VulnDefense.UploadBlockedExts, 128); err != nil {
		return err
	}
	if cfg.VulnDefense.ScannerExtraUAs, err = normalizeStringList(cfg.VulnDefense.ScannerExtraUAs, 128, 128); err != nil {
		return err
	}
	if cfg.VulnDefense.DirScanWindow < 5 || cfg.VulnDefense.DirScanWindow > 3600 {
		cfg.VulnDefense.DirScanWindow = 60
	}
	if cfg.VulnDefense.DirScanThreshold < 3 || cfg.VulnDefense.DirScanThreshold > 10000 {
		cfg.VulnDefense.DirScanThreshold = 30
	}
	if cfg.VulnDefense.DirScanBanDuration < 0 || cfg.VulnDefense.DirScanBanDuration > 86400*30 {
		cfg.VulnDefense.DirScanBanDuration = 1800
	}
	if cfg.VulnDefense.LogMaxMatchLen < 32 || cfg.VulnDefense.LogMaxMatchLen > 4096 {
		cfg.VulnDefense.LogMaxMatchLen = 256
	}
	if cfg.VulnDefense.MaxInspectBodyKB < 8 || cfg.VulnDefense.MaxInspectBodyKB > 4096 {
		cfg.VulnDefense.MaxInspectBodyKB = 256
	}

	// Sensitive Words
	if len(cfg.SensitiveReplace.Rules) > 200 {
		return localize.Error("error.maximum_200_rules_for_the_replacement_of")
	}
	cleanRep := make([]SensitiveReplaceRule, 0, len(cfg.SensitiveReplace.Rules))
	for _, r := range cfg.SensitiveReplace.Rules {
		if r.Find == "" {
			continue
		}
		if len(r.Find) > 256 || len(r.Replace) > 256 {
			return localize.Error("error.the_sensitive_word_replacement_rule_cannot_be")
		}
		cleanRep = append(cleanRep, r)
	}
	cfg.SensitiveReplace.Rules = cleanRep

	for _, kwCfg := range []*KeywordBlockConfig{&cfg.URLKeywords, &cfg.ForbiddenWords} {
		if !slices.Contains([]string{"block", "observe"}, kwCfg.Action) {
			kwCfg.Action = "block"
		}
		if kwCfg.Keywords, err = normalizeStringList(kwCfg.Keywords, 500, 256); err != nil {
			return err
		}
		if kwCfg.IsRegex {
			for _, pat := range kwCfg.Keywords {
				if _, err := regexp.Compile(pat); err != nil {
					return localize.Error("error.invalid_keyword_regexp", pat)
				}
			}
		}
	}
	return nil
}

func normalizeRealIP(cfg *RealIPConfig) error {
	var err error
	if len(cfg.Headers) == 0 {
		cfg.Headers = []string{"CF-Connecting-IP", "True-Client-IP", "X-Real-IP", "X-Forwarded-For"}
	} else {
		if cfg.Headers, err = normalizeStringList(cfg.Headers, 16, 64); err != nil {
			return err
		}
		for _, header := range cfg.Headers {
			if !validHeaderName.MatchString(header) {
				return localize.Error("error.real_ip_requested_header_name_invalid")
			}
		}
	}
	cfg.TrustedProxies, err = normalizeIPOrCIDRList(cfg.TrustedProxies, 256)
	return err
}

func validateSitePolicy(p *SitePolicy) error {
	if !slices.Contains([]string{"off", "observe", "block"}, p.Mode) {
		return localize.Error("error.site_protection_mode_only_supports_off_observ")
	}
	if !slices.Contains([]string{"block", "observe", "challenge"}, p.CCAction) {
		return localize.Error("error.cc_disposal_action_invalid")
	}
	if p.CCWindowSeconds < 1 || p.CCWindowSeconds > 3600 || p.CCMaxRequests < 1 || p.CCMaxRequests > 100000 {
		return localize.Error("error.site_cc_parameters_expansion")
	}
	var err error
	if p.AllowIPs, err = normalizeIPOrCIDRList(p.AllowIPs, 256); err != nil {
		return err
	}
	if p.DenyIPs, err = normalizeIPOrCIDRList(p.DenyIPs, 256); err != nil {
		return err
	}
	if p.AllowPaths, err = normalizePathList(p.AllowPaths, 256, true); err != nil {
		return err
	}
	if p.DenyPaths, err = normalizePathList(p.DenyPaths, 256, false); err != nil {
		return err
	}
	if p.GeoBlockForeign && p.GeoBlockDomestic {
		return localize.Error("error.the_ban_on_visits_abroad_and_domestic")
	}
	p.DisabledGroups = nonNilSlice(p.DisabledGroups)
	return nil
}

func validateCustomRule(r *CustomRule) error {
	r.Name = strings.TrimSpace(r.Name)
	r.MatchValue = strings.TrimSpace(r.MatchValue)
	r.HeaderName = strings.TrimSpace(r.HeaderName)
	r.Remark = strings.TrimSpace(r.Remark)
	if r.Name == "" || len(r.Name) > 64 {
		return localize.Error("error.rule_name_cannot_be_empty_and_not")
	}
	if !slices.Contains([]string{"block", "observe", "allow"}, r.Action) {
		return localize.Error("error.actions_support_only_block_observ_or_allow")
	}
	if !slices.Contains([]string{"uri", "query", "args", "user_agent", "method", "ip", "header"}, r.MatchField) {
		return localize.Error("error.match_field_invalid")
	}
	if !slices.Contains([]string{"contains", "prefix", "exact", "regex"}, r.MatchOperator) {
		return localize.Error("error.the_matching_operator_is_invalid")
	}
	if r.MatchValue == "" || len(r.MatchValue) > 512 {
		return localize.Error("error.match_content_cannot_be_empty_and_not")
	}
	if r.MatchField == "header" && !validHeaderName.MatchString(r.HeaderName) {
		return localize.Error("error.request_header_name_only_for_letters_numbers")
	}
	if r.MatchOperator == "regex" {
		if _, err := regexp.Compile(r.MatchValue); err != nil {
			return localize.Error("error.regular_expression_syntax_invalid")
		}
	}
	if r.Priority < 1 || r.Priority > 9999 {
		r.Priority = 100
	}
	return nil
}
