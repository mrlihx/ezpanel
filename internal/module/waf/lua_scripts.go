package waf

import "ezpanel/internal/pkgmgr"

// 独立 OpenResty Lua WAF 引擎脚本（零外部 LuaRocks 依赖，仅使用 OpenResty 内建模块）。

func luaCoreScript(luaDir string) string {
	return `local cjson = require "cjson.safe"
local bit = require "bit"
local ffi = require "ffi"

ffi.cdef[[
int inet_pton(int af, const char *src, void *dst);
const char *inet_ntop(int af, const void *src, char *dst, unsigned int size);
uint32_t ntohl(uint32_t netlong);
int open(const char *pathname, int flags, unsigned int mode);
long pwrite(int fd, const void *buf, size_t count, long offset);
int ftruncate(int fd, long length);
typedef struct { uint32_t start; uint8_t region; uint8_t padding[3]; } ezwaf_geo4;
typedef struct { uint32_t a, b, c, d; uint8_t region; uint8_t padding[3]; } ezwaf_geo6;
]]
local ipv6_bytes = ffi.new("uint8_t[16]")
local ipv6_text = ffi.new("char[46]")
local geo_ipv6_words = ffi.new("uint32_t[4]")

local _M = {
    version = "",
    cfg = nil,
    base_dir = "` + luaDir + `",
    log_path = "` + pkgmgr.ContainerWAFEventLog() + `",
    monitor_log_path = "` + pkgmgr.ContainerWAFEventLog()[:len(pkgmgr.ContainerWAFEventLog())-len("events.jsonl")] + `site_monitor.jsonl",
    metrics_path = "` + pkgmgr.ContainerWAFEventLog()[:len(pkgmgr.ContainerWAFEventLog())-len("events.jsonl")] + `metrics.json",
    challenge_secret = "ezwaf-default-secret",
}

local function read_file(path)
    local f = io.open(path, "r")
    if not f then
        return nil
    end
    local data = f:read("*a")
    f:close()
    return data
end

local function parse_ipv4_u32(ip)
    if type(ip) ~= "string" then return nil end
    local a, b, c, d = ip:match("^(%d+)%.(%d+)%.(%d+)%.(%d+)$")
    if not a then return nil end
    a, b, c, d = tonumber(a), tonumber(b), tonumber(c), tonumber(d)
    if not a or not b or not c or not d or a > 255 or b > 255 or c > 255 or d > 255 then return nil end
    return ((a * 256 + b) * 256 + c) * 256 + d
end

local function u32_to_i32(v)
    return bit.tobit(v)
end

local function parse_ipv6(ip)
    if ip:find(":", 1, true) and not ip:find("\0", 1, true) and ffi.C.inet_pton(10, ip, ipv6_bytes) == 1 then
        return ffi.string(ipv6_bytes, 16)
    end
end

local function compile_ip_set(list)
    local exact = {}
    local cidrs = {}
    local cidrs6 = {}
    local ranges = {}
    local set = { exact = exact, cidrs = cidrs, cidrs6 = cidrs6, ranges = ranges }
    if type(list) ~= "table" then
        return set
    end
    for _, item in ipairs(list) do
        if type(item) == "string" and item ~= "" then
            local s_ip, e_ip = item:match("^([^%-]+)%-([^%-]+)$")
            if s_ip and e_ip then
                local s_num = parse_ipv4_u32(s_ip)
                local e_num = parse_ipv4_u32(e_ip)
                if s_num and e_num and s_num <= e_num then
                    ranges[#ranges + 1] = { s_num, e_num }
                end
            else
                local ip_part, prefix = item:match("^([^/]+)/(%d+)$")
                if ip_part and prefix then
                    local num = parse_ipv4_u32(ip_part)
                    local bits = tonumber(prefix)
                    if num and bits and bits >= 0 and bits <= 32 then
                        local mask = bits == 0 and 0 or bit.lshift(0xffffffff, 32 - bits)
                        cidrs[#cidrs + 1] = { net = bit.band(u32_to_i32(num), mask), mask = mask }
                    elseif bits and bits <= 128 then
                        local addr = parse_ipv6(ip_part)
                        if addr then
                            local full = math.floor(bits / 8)
                            cidrs6[#cidrs6 + 1] = { addr:sub(1, full), bits % 8, addr:byte(full + 1) }
                        end
                    end
                else
                    exact[parse_ipv6(item) or item] = true
                end
            end
        end
    end
    return set
end

local function match_ip_set(set, ip, ip_u32)
    if not set then return false end
    if set.exact[ip] then return true end
    if ip_u32 then
        if #set.cidrs > 0 then
            local i32 = u32_to_i32(ip_u32)
            for _, c in ipairs(set.cidrs) do
                if bit.band(i32, c.mask) == c.net then
                    return true
                end
            end
        end
        if #set.ranges > 0 then
            for _, r in ipairs(set.ranges) do
                if ip_u32 >= r[1] and ip_u32 <= r[2] then
                    return true
                end
            end
        end
    else
        local addr = parse_ipv6(ip)
        if not addr then return false end
        if set.exact[addr] then return true end
        for _, prefix in ipairs(set.cidrs6) do
            local full, tail, octet = prefix[1], prefix[2], prefix[3]
            if addr:sub(1, #full) == full and
                (tail == 0 or bit.rshift(addr:byte(#full + 1), 8 - tail) == bit.rshift(octet, 8 - tail)) then
                return true
            end
        end
    end
    return false
end

local function is_private_or_loopback_u32(ip, u)
    if ip == "::1" then return true end
    if not u then return false end
    -- 127.0.0.0/8, 10.0.0.0/8, 172.16.0.0/12, 192.168.0.0/16, 169.254.0.0/16
    local a = math.floor(u / 16777216)
    local b = math.floor(u / 65536) % 256
    if a == 127 or a == 10 or a == 0 then return true end
    if a == 172 and b >= 16 and b <= 31 then return true end
    if a == 192 and b == 168 then return true end
    if a == 169 and b == 254 then return true end
    return false
end

local function load_geo_index()
    local data = read_file(_M.base_dir .. "/regions.bin")
    if not data or #data < 32 then return nil end
    local raw = ffi.cast("const uint8_t *", data)
    local count4 = tonumber(ffi.cast("const uint32_t *", raw)[0])
    local offset6 = 4 + count4 * ffi.sizeof("ezwaf_geo4")
    local count6 = (#data - offset6) / ffi.sizeof("ezwaf_geo6")
    if count4 < 1 or count6 < 1 or count6 ~= math.floor(count6) then return nil end
    -- FFI 指针指向 Lua 字符串，随索引保留字符串本身。
    return { data = data, v4 = ffi.cast("const ezwaf_geo4 *", raw + 4), n4 = count4,
             v6 = ffi.cast("const ezwaf_geo6 *", raw + offset6), n6 = count6 }
end

local function geo_ipv4(index, ip, address)
    if is_private_or_loopback_u32(ip, address) then return 0 end
    local lo, hi = 0, index.n4
    while hi - lo > 1 do
        local mid = math.floor((hi + lo) / 2)
        if address < index.v4[mid].start then hi = mid else lo = mid end
    end
    return index.v4[lo].region
end

local function geo_region(index, ip, address)
    if not index then return 0 end
    if address then return geo_ipv4(index, ip, address) end
    if ffi.C.inet_pton(10, ip, geo_ipv6_words) ~= 1 then return 0 end
    local a, b, c, d = ffi.C.ntohl(geo_ipv6_words[0]), ffi.C.ntohl(geo_ipv6_words[1]),
                        ffi.C.ntohl(geo_ipv6_words[2]), ffi.C.ntohl(geo_ipv6_words[3])
    if a == 0 and b == 0 and c == 65535 then return geo_ipv4(index, ip, d) end
    if (a == 0 and b == 0 and c == 0 and d <= 1) or
        (a >= 0xfc000000 and a <= 0xfdffffff) or
        (a >= 0xfe800000 and a <= 0xfebfffff) or a >= 0xff000000 then return 0 end
    local lo, hi = 0, index.n6
    while hi - lo > 1 do
        local mid = math.floor((hi + lo) / 2)
        local entry = index.v6[mid]
        if a < entry.a or (a == entry.a and (b < entry.b or
            (b == entry.b and (c < entry.c or (c == entry.c and d < entry.d))))) then
            hi = mid
        else
            lo = mid
        end
    end
    return index.v6[lo].region
end

local function compile_bool_map(list)
    local m = {}
    if type(list) == "table" then
        for _, v in ipairs(list) do
            if type(v) == "string" and v ~= "" then
                m[v] = true
            end
        end
    end
    return m
end

local function compile_lower_map(list)
    local m = {}
    if type(list) == "table" then
        for _, v in ipairs(list) do
            if type(v) == "string" and v ~= "" then
                m[string.lower(v)] = true
            end
        end
    end
    return m
end

local compile_config
local function compile_real_ip(raw)
    raw = raw or {}
    return {
        enabled = raw.enabled == true,
        headers = raw.headers or { "CF-Connecting-IP", "True-Client-IP", "X-Real-IP", "X-Forwarded-For" },
        trusted = compile_ip_set(raw.trustedProxies),
    }
end

compile_config = function(raw)
    if type(raw) ~= "table" then return nil end
    local http_filter = raw.httpFilter or {}
    local static_p = raw.staticProtect or {}
    local url_type = raw.urlTypeBlock or {}
    local vuln = raw.vulnDefense or {}
    local raw_cc = raw.cc
    if type(raw_cc) ~= "table" then
        raw_cc = {
            enabled = raw.ccEnabled == true,
            windowSeconds = raw.ccWindowSeconds,
            maxRequests = raw.ccMaxRequests,
            blockSeconds = raw.ccBlockSeconds,
            urlLevel = raw.ccURLLevel == true,
            singleIPEnabled = raw.ccSingleIPEnabled == true,
            dailyMaxRequests = raw.ccDailyMaxRequests,
            dailyMaxTrafficMB = raw.ccDailyMaxTrafficMB,
            verifyMode = raw.ccVerifyMode,
            action = raw.ccAction,
        }
    end
    local cfg = {
        cdn_origins = {},
        enabled = raw.enabled == true,
        mode = raw.mode or "block",
        cc = raw_cc,
        auto_ban = raw.autoBan or {},
        allow_ips = compile_ip_set(raw.allowIPs),
        deny_ips = compile_ip_set(raw.denyIPs),
        allow_uas = raw.allowUAs or {},
        deny_uas = raw.denyUAs or {},
        allow_paths = raw.allowPaths or {},
        deny_paths = raw.denyPaths or {},
        disabled_groups = compile_bool_map(raw.disabledRuleGroups),
        block_html = raw.blockHtml or "",
        builtin_rules = raw.builtinRules or {},
        custom_rules = raw.customRules or {},
        exemptions = {},
        bans = {},
        ban_cidrs = {},
        ban_v6_prefixes = {},
        unbanned = raw.unbanned or {},
        sites = {},
        host_to_site = raw.hostToSite or {},
        secret = raw.challengeSecret or _M.challenge_secret,


        static_protect = static_p,
        static_exts = compile_lower_map(static_p.extensions),
        single_url_cc = raw.singleURLCC or {},
        url_enhanced = raw.urlEnhanced or {},
        challenge_wl = raw.challengeWhitelist or {},
        challenge_wl_ips = compile_ip_set((raw.challengeWhitelist or {}).ips),

        non_browser = raw.nonBrowser or {},
        http_filter = http_filter,
        http_methods = compile_bool_map(http_filter.allowedMethods),
        geo_foreign = raw.geoBlockForeign or {},
        geo_domestic = raw.geoBlockDomestic or {},
        url_type = url_type,
        url_type_exts = compile_lower_map(url_type.extensions),
        api_protect = raw.apiProtect or {},
        spider_pool = raw.spiderPool or {},

        vuln = vuln,
        upload_exts = compile_lower_map(vuln.uploadBlockedExts),
        sensitive_replace = raw.sensitiveReplace or {},
        url_keywords = raw.urlKeywords or {},
        forbidden_words = raw.forbiddenWords or {},
    }
    if type(raw.exemptions) == "table" then
        for _, ex in ipairs(raw.exemptions) do
            local key = (ex.siteId or "") .. "|" .. (ex.ruleId or "") .. "|" .. (ex.uri or "")
            cfg.exemptions[key] = true
        end
    end
    if type(raw.bans) == "table" then
        for _, b in ipairs(raw.bans) do
            local bip = b.ip or ""
            local ip_part, prefix = bip:match("^([^/]+)/(%d+)$")
            if ip_part and prefix then
                local num = parse_ipv4_u32(ip_part)
                local bits = tonumber(prefix)
                if num and bits and bits >= 0 and bits <= 32 then
                    local mask = bits == 0 and 0 or bit.lshift(0xffffffff, 32 - bits)
                    cfg.ban_cidrs[#cfg.ban_cidrs + 1] = {
                        siteId = b.siteId or "",
                        net = bit.band(u32_to_i32(num), mask),
                        mask = mask,
                        expiresAt = b.expiresAt or 0,
                    }
                elseif ip_part:find(":", 1, true) then
                    local pfx = string.lower(ip_part):gsub("::$", ":")
                    cfg.ban_v6_prefixes[#cfg.ban_v6_prefixes + 1] = {
                        siteId = b.siteId or "",
                        prefix = pfx,
                        expiresAt = b.expiresAt or 0,
                    }
                end
            else
                local key = (b.siteId or "") .. "|" .. bip
                cfg.bans[key] = b.expiresAt or 0
            end
        end
    end
    for _, origin in ipairs(raw.cdnOrigins or {}) do
        cfg.cdn_origins[#cfg.cdn_origins + 1] = {
            provider = origin.provider, headers = { origin.header },
            trusted = compile_ip_set(origin.ranges), expires_at = origin.expiresAt,
        }
    end
    if raw.cdnReportedHeader then
        cfg.cdn_reported_ip = { headers = { raw.cdnReportedHeader } }
    end
    if type(raw.sites) == "table" then
        for site_id, s in pairs(raw.sites) do
            local full_compiled = nil
            if type(s.fullConfig) == "table" then
                full_compiled = compile_config(s.fullConfig)
            end
            cfg.sites[site_id] = {
                inherit = s.inheritGlobal ~= false,
                mode = s.mode or "block",
                effective_mode = s.effectiveMode,
                cc_enabled = s.ccEnabled == true,
                cc_window = tonumber(s.ccWindowSeconds) or 60,
                cc_max = tonumber(s.ccMaxRequests) or 120,
                cc_action = s.ccAction or "block",
                geo_foreign = s.geoBlockForeign == true,
                geo_domestic = s.geoBlockDomestic == true,
                crawler_protect = s.crawlerProtect == true,
                allow_ips = compile_ip_set(s.allowIPs),
                deny_ips = compile_ip_set(s.denyIPs),
                allow_paths = s.allowPaths or {},
                deny_paths = s.denyPaths or {},
                disabled_groups = compile_bool_map(s.disabledGroups),
                full = full_compiled,
                project_real_ip = s.projectRealIP and compile_real_ip(s.projectRealIP),
                cdn_enabled = s.cdnEnabled == true,
            }
        end
    end
    return cfg
end

function _M.load(force)
    local ver = read_file(_M.base_dir .. "/version.txt") or ""
    ver = ver:gsub("%s+$", "")
    if not force and _M.cfg ~= nil and ver == _M.version then
        return true
    end
    local text = read_file(_M.base_dir .. "/config.json")
    if not text or text == "" then
        return false
    end
    local parsed = cjson.decode(text)
    if not parsed then
        ngx.log(ngx.ERR, "ezwaf: failed to parse config.json")
        return false
    end
    local cfg = compile_config(parsed)
    local geo_version = parsed.geoIndexVersion
    if geo_version then
        local previous = _M.cfg
        if previous and previous.geo_index_version == geo_version then
            cfg.geo_index = previous.geo_index
        else
            cfg.geo_index = load_geo_index()
        end
        if cfg.geo_index then
            cfg.geo_index_version = geo_version
        else
            ngx.log(ngx.ERR, "ezwaf: failed to load regions.bin")
            cfg.geo_index = previous and previous.geo_index
        end
    end
    _M.cfg = cfg
    _M.version = ver
    return true
end

local function match_prefix_list(list, uri)
    if type(list) ~= "table" then return false end
    for _, p in ipairs(list) do
        if type(p) == "string" and p ~= "" then
            local base = p:gsub("/+$", "")
            if base == "" or uri == base or uri:sub(1, #base + 1) == base .. "/" then
                return true
            end
        end
    end
    return false
end

local function match_substring_list(list, text)
    if type(list) ~= "table" or text == "" then return nil end
    local lower_text = string.lower(text)
    for _, pat in ipairs(list) do
        if type(pat) == "string" and pat ~= "" then
            if string.find(lower_text, string.lower(pat), 1, true) then
                return pat
            end
        end
    end
    return nil
end

local function match_keyword_cfg(kw_cfg, text)
    if type(kw_cfg) ~= "table" or kw_cfg.enabled ~= true or type(kw_cfg.keywords) ~= "table" or text == "" then
        return nil
    end
    local lower_text = string.lower(text)
    for _, kw in ipairs(kw_cfg.keywords) do
        if type(kw) == "string" and kw ~= "" then
            if kw_cfg.isRegex == true then
                local m = ngx.re.match(text, kw, "ijo")
                if m then return m[0] end
            else
                if string.find(lower_text, string.lower(kw), 1, true) then
                    return kw
                end
            end
        end
    end
    return nil
end

local function trim(s)
    return (s:gsub("^%s+", ""):gsub("%s+$", ""))
end

local function normalize_client_ip(ip)
    ip = ip:match("^%[([^%]]+)%]:%d+$") or ip:match("^(%d+%.%d+%.%d+%.%d+):%d+$") or ip
    local u32 = parse_ipv4_u32(ip)
    if u32 then
        return string.format("%d.%d.%d.%d", bit.rshift(u32, 24), bit.band(bit.rshift(u32, 16), 255),
            bit.band(bit.rshift(u32, 8), 255), bit.band(u32, 255)), u32
    end
    if not parse_ipv6(ip) then return nil end
    local canonical = ffi.string(ffi.C.inet_ntop(10, ipv6_bytes, ipv6_text, 46))
    local mapped = canonical:match("^::ffff:(%d+%.%d+%.%d+%.%d+)$")
    return mapped or canonical, mapped and parse_ipv4_u32(mapped)
end

local function forwarded_chain(value)
    -- 引号内的分隔符属于参数值，不能把它们当成新的代理条目。
    local token = [[[-\w.!#$%&'*+^|\x60~]+]]
    local pattern = [[\G[ \t]*(]] .. token .. [[)=("(?:[^"\\]|\\.)*"|]] .. token .. [[)[ \t]*([;,]|$)]]
    local next_pair = ngx.re.gmatch(value, pattern, "jo")
    if not next_pair then return nil end
    local chain, node, consumed = {}, nil, 0
    local ended = false
    for pair in next_pair do
        consumed = consumed + #pair[0]
        if string.lower(pair[1]) == "for" then
            if node then return nil end
            node = pair[2]
            if node:sub(1, 1) == '"' then
                node = node:sub(2, -2):gsub("\\(.)", "%1")
            end
            node = node:match("^%[([^%]]+)%]:%d+$") or node:match("^%[([^%]]+)%]$")
                or node:match("^(%d+%.%d+%.%d+%.%d+):%d+$") or node
        end
        ended = pair[3] == ""
        if ended or pair[3] == "," then
            chain[#chain + 1] = node or ""
            node = nil
        end
    end
    if ended and consumed == #value then return chain end
end

local function resolve_client_ip(policy, enabled, trust_all, origins)
    local remote = ngx.var.remote_addr or ""
    if not enabled then return remote, parse_ipv4_u32(remote) end
    if not trust_all then
        local peer, peer_u32 = normalize_client_ip(ngx.var.realip_remote_addr or remote)
        if not peer or not match_ip_set(policy.trusted, peer, peer_u32) then
            return remote, parse_ipv4_u32(remote)
        end
    end
    local headers, err = ngx.req.get_headers(120)
    if err then return remote, parse_ipv4_u32(remote) end
    for _, h_name in ipairs(policy.headers) do
        local lower_h = string.lower(h_name)
        local val = headers[lower_h]
        if val ~= nil then
            if lower_h == "x-forwarded-for" or lower_h == "forwarded" or lower_h == "x-forwarded" or lower_h == "forwarded-for" then
                if type(val) == "table" then val = table.concat(val, ",") end
                local parts
                if lower_h == "forwarded" then
                    parts = forwarded_chain(val)
                    if not parts then return remote, parse_ipv4_u32(remote) end
                else
                    parts = {}
                    for part in (val .. ","):gmatch("([^,]*),") do
                        parts[#parts + 1] = part
                    end
                end
                local cand, cand_u32, nearest, nearest_u32
                for i = #parts, 1, -1 do
                    cand, cand_u32 = normalize_client_ip(trim(parts[i]))
                    if not cand then return remote, parse_ipv4_u32(remote) end
                    if origins then
                        if i == #parts then nearest, nearest_u32 = cand, cand_u32 end
                        local is_proxy = match_ip_set(policy.trusted, cand, cand_u32)
                        for _, origin in ipairs(origins) do
                            if (not origin.expires_at or origin.expires_at > ngx.time()) and match_ip_set(origin.trusted, cand, cand_u32) then
                                is_proxy = true
                                break
                            end
                        end
                        if not is_proxy then return cand, cand_u32, true end
                    elseif trust_all or not match_ip_set(policy.trusted, cand, cand_u32) then
                        return cand, cand_u32, true
                    end
                end
                if nearest then return nearest, nearest_u32, true end
                if cand then return cand, cand_u32, true end
            elseif type(val) == "string" then
                local address = trim(val)
                if lower_h == "cloudfront-viewer-address" then
                    address = address:match("^%[([^%]]+)%]:%d+$") or address:match("^(.+):%d+$") or ""
                end
                local cand, cand_u32 = normalize_client_ip(address)
                if cand then return cand, cand_u32, true end
            end
            -- 首选请求头存在但无效时，不再从其他上游头猜测客户端地址。
            return remote, parse_ipv4_u32(remote)
        end
    end
    return remote, parse_ipv4_u32(remote)
end

local function waf_cdn_visitor(cfg)
    local peer, peer_u32 = normalize_client_ip(ngx.var.realip_remote_addr or ngx.var.remote_addr or "")
    if not peer then return nil end
    local matched
    for _, origin in ipairs(cfg.cdn_origins) do
        if match_ip_set(origin.trusted, peer, peer_u32) then
            if origin.expires_at and origin.expires_at <= ngx.time() then return nil end
            if origin.provider == "Cloudflare" and ngx.var.http_cf_worker then return nil end
            matched = origin
            break
        end
    end
    if not matched then return nil end
    -- 只读取与该回源绑定的请求头，拒绝使用共享代理地址冒充访客。
    local ip, ip_u32, valid = resolve_client_ip(matched, true, true)
    if not valid or ip == peer or match_ip_set(matched.trusted, ip, ip_u32) then return nil end
    for _, origin in ipairs(cfg.cdn_origins) do
        if match_ip_set(origin.trusted, ip, ip_u32) then return nil end
    end
    return ip, ip_u32
end

function _M.access_log_ip(site_id)
    local cfg = _M.cfg
    local site = cfg and cfg.sites[site_id]
    local project = site and site.project_real_ip
    if not project then return ngx.var.remote_addr end
    return resolve_client_ip(project, project.enabled, true, cfg.cdn_origins)
end

local function get_uri_ext(uri)
    local last = uri:match("([^/]+)$") or ""
    local ext = last:match("%.([A-Za-z0-9]+)$")
    return ext and string.lower(ext) or ""
end

local function is_exempt(cfg, site_id, rule_id, uri)
    if cfg.exemptions[site_id .. "|" .. rule_id .. "|" .. uri] then return true end
    if cfg.exemptions["|" .. rule_id .. "|" .. uri] then return true end
    return false
end

local function trunc(s, max_len)
    if type(s) ~= "string" then return "" end
    if #s > max_len then return s:sub(1, max_len) end
    return s
end

function _M.open_log()
    local file, err = io.open(_M.log_path, "a")
    if not file then
        ngx.log(ngx.ERR, "ezwaf: cannot open event log: ", err)
    else
        file:setvbuf("no")
        _M.event_log = file
    end
    local mfile, merr = io.open(_M.monitor_log_path, "a")
    if not mfile then
        ngx.log(ngx.ERR, "ezwaf: cannot open monitor log: ", merr)
    else
        mfile:setvbuf("no")
        _M.monitor_log = mfile
    end
    -- 在主进程以 root 预打开 metrics.json，降权后的工作进程直接沿用 fd 写入，无需开放 ezwaf 目录写权限。
    local mfd = ffi.C.open(_M.metrics_path, 2, 0)
    if mfd >= 0 then
        _M.metrics_fd = mfd
    else
        ngx.log(ngx.ERR, "ezwaf: cannot open metrics file: ", _M.metrics_path)
    end
end

local function log_event(cfg, site_id, domain, ip, method, uri, ua, group, rule_id, rule_name, action, matched, status)
    local stats = ngx.shared.ezwaf_stats
    if stats then
        stats:incr(action == "observe" and "observed" or "blocked", 1, 0)
    end
    if cfg and cfg.vuln and cfg.vuln.loggingEnabled == false then
        return
    end
    if action == "observe" and cfg and cfg.vuln and cfg.vuln.logObserved == false then
        return
    end
    -- 请求头、查询值、请求体和命中原文可能含凭据，仅保留请求摘要。
    local reported_ip
    local reported_policy = ngx.ctx.ezwaf_reported_ip
    if reported_policy then
        local candidate, _, valid = resolve_client_ip(reported_policy, true, true)
        if valid and candidate ~= ip then reported_ip = candidate end
    end
    local line = cjson.encode({
        ts = ngx.time(),
        siteId = site_id,
        domain = domain,
        scheme = ngx.var.scheme or "",
        ip = ip,
        reportedIP = reported_ip,
        unverifiedIP = ngx.ctx.ezwaf_unverified_ip == true,
        method = method,
        uri = trunc(uri, 512),
        ua = trunc(ua, 256),
        ruleGroup = group,
        ruleId = rule_id,
        ruleName = rule_name,
        action = action,
        matchBytes = type(matched) == "string" and #matched or nil,
        status = status,
    })
    if line and _M.event_log then
        local ok, err = _M.event_log:write(line .. "\n")
        if not ok then
            ngx.log(ngx.ERR, "ezwaf: cannot write event log: ", err)
        end
    end
end

local default_block_html = [[<!DOCTYPE html>
<html lang="zh-CN">
<head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>403 Forbidden - WAF</title>
<style>body{font-family:-apple-system,BlinkMacSystemFont,"Segoe UI",Roboto,sans-serif;background:#f5f5f7;color:#1d1d1f;display:flex;align-items:center;justify-content:center;min-height:100vh;margin:0}
.card{background:#fff;border-radius:16px;padding:32px 36px;max-width:460px;box-shadow:0 8px 30px rgba(0,0,0,.08);text-align:center}
h1{margin:0 0 12px;font-size:22px}p{margin:0 0 16px;color:#6e6e73;font-size:14px;line-height:1.6}
code{background:#f2f2f7;padding:4px 8px;border-radius:6px;font-size:12px;color:#1d1d1f}</style>
</head><body><div class="card"><h1>请求已被安全防护拦截</h1><p>当前请求触发了 Web 应用防火墙安全策略，如有疑问请联系站点管理员。</p><code>%s</code></div></body></html>]]

local function respond_close()
    return ngx.exit(444)
end

local function respond_status(cfg, status, custom_html, rule_id)
    local st = tonumber(status) or 403
    if st == 444 then
        return ngx.exit(444)
    end
    ngx.status = st
    ngx.header["Content-Type"] = "text/html; charset=utf-8"
    ngx.header["X-EzWAF-Action"] = "block"
    local html = custom_html
    if not html or html == "" then
        html = cfg.block_html
    end
    if not html or html == "" then
        html = string.format(default_block_html, rule_id or "waf")
    end
    ngx.say(html)
    return ngx.exit(st)
end

local function respond_block(cfg, rule_id)
    return respond_status(cfg, 403, nil, rule_id)
end

local function sign_challenge(secret, ip, ua, ts_str)
    local raw = ngx.hmac_sha1(secret, ip .. "|" .. (ua or "") .. "|" .. ts_str)
    local b64 = ngx.encode_base64(raw, true)
    return (b64:gsub("%+", "-"):gsub("/", "_"))
end

local function verify_challenge(eff, secret, ip, ua)
    local cookie = ngx.var.cookie___ezwaf_pass
    if not cookie or cookie == "" then return false end
    local ts_str, sig = cookie:match("^(%d+)%.([A-Za-z0-9_%-]+)$")
    if not ts_str or not sig then return false end
    local ts = tonumber(ts_str)
    local ttl = (eff.challenge_wl and tonumber(eff.challenge_wl.ttlSeconds)) or 1800
    if not ts or ngx.time() - ts > ttl or ts > ngx.time() + 60 then return false end
    local expected = sign_challenge(secret, ip, ua, ts_str)
    return sig == expected
end

local function respond_challenge(eff, secret, ip, ua, mode)
    local ttl = (eff.challenge_wl and tonumber(eff.challenge_wl.ttlSeconds)) or 1800
    local ts_str = tostring(ngx.time())
    local sig = sign_challenge(secret, ip, ua, ts_str)
    local token = ts_str .. "." .. sig
    -- 将令牌按字节异或混淆，避免无 JS 执行能力的简单抓取器直接正则提取。
    local key = (tonumber(ts_str) % 97) + 31
    local codes = {}
    for i = 1, #token do
        codes[i] = tostring(bit.bxor(string.byte(token, i), key))
    end
    local js_arr = "[" .. table.concat(codes, ",") .. "]"
    local js_build = "var _k=" .. tostring(key) .. ",_a=" .. js_arr .. ",_t='';for(var i=0;i<_a.length;i++)_t+=String.fromCharCode(_a[i]^_k);"
    ngx.status = ngx.HTTP_SERVICE_UNAVAILABLE
    ngx.header["Content-Type"] = "text/html; charset=utf-8"
    ngx.header["Cache-Control"] = "no-store"
    if mode == "human" then
        ngx.say([[<!DOCTYPE html><html lang="zh-CN"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>安全人机验证</title><style>body{font-family:-apple-system,BlinkMacSystemFont,"Segoe UI",Roboto,sans-serif;background:#f5f5f7;color:#1d1d1f;display:flex;align-items:center;justify-content:center;min-height:100vh;margin:0}.box{background:#fff;border-radius:16px;padding:32px 36px;max-width:420px;box-shadow:0 8px 30px rgba(0,0,0,.08);text-align:center}h2{margin:0 0 10px;font-size:20px}p{margin:0 0 20px;color:#6e6e73;font-size:14px;line-height:1.6}button{background:#1677ff;color:#fff;border:0;border-radius:8px;padding:10px 24px;font-size:14px;cursor:pointer}button:hover{background:#4096ff}</style></head><body><div class="box"><h2>安全人机验证</h2><p>系统检测到当前访问需要人机校验，请点击下方按钮完成验证后继续访问。</p><button id="ez-verify-btn">点击完成验证并继续</button></div><script>document.getElementById('ez-verify-btn').addEventListener('click',function(){]] .. js_build .. [[document.cookie='__ezwaf_pass='+_t+'; path=/; max-age=]] .. tostring(ttl) .. [[; SameSite=Lax';window.location.reload();});</script></body></html>]])
    else
        ngx.say([[<!DOCTYPE html><html lang="zh-CN"><head><meta charset="utf-8"><title>安全校验中...</title></head><body><script>(function(){]] .. js_build .. [[document.cookie='__ezwaf_pass='+_t+'; path=/; max-age=]] .. tostring(ttl) .. [[; SameSite=Lax';window.location.reload();})();</script><noscript>请启用浏览器 JavaScript 以继续访问。</noscript></body></html>]])
    end
    return ngx.exit(ngx.HTTP_SERVICE_UNAVAILABLE)
end

local function check_custom_rule(r, ip, uri, qs, ua, method, headers, args_str)
    local val = ""
    if r.matchField == "uri" then val = uri
    elseif r.matchField == "query" then val = qs
    elseif r.matchField == "user_agent" then val = ua
    elseif r.matchField == "method" then val = method
    elseif r.matchField == "ip" then val = ip
    elseif r.matchField == "args" then val = args_str
    elseif r.matchField == "header" then
        val = headers[r.headerName or ""] or headers[string.lower(r.headerName or "")] or ""
        if type(val) == "table" then val = table.concat(val, ",") end
    end
    if type(val) ~= "string" then val = "" end
    local op = r.matchOperator
    local pat = r.matchValue or ""
    if op == "exact" then
        if val == pat then return val end
    elseif op == "prefix" then
        if val:sub(1, #pat) == pat then return val end
    elseif op == "contains" then
        if string.find(string.lower(val), string.lower(pat), 1, true) then return pat end
    elseif op == "regex" then
        local m = ngx.re.match(val, pat, "ijo")
        if m then return m[0] end
    end
    return nil
end

local function is_vuln_group_enabled(cfg, group)
    local v = cfg.vuln or {}
    if group == "sqli" then return v.sqliEnabled ~= false
    elseif group == "xss" then return v.xssEnabled ~= false
    elseif group == "rce" then return v.rceEnabled ~= false
    elseif group == "sensitive" or group == "traversal" then return v.sensitiveEnabled ~= false
    elseif group == "upload" then return v.uploadEnabled ~= false
    elseif group == "scanner" then return v.scannerEnabled ~= false
    end
    return true
end

local function vuln_group_action(cfg, group, default_action)
    local v = cfg.vuln or {}
    if group == "sqli" and v.sqliAction then return v.sqliAction
    elseif group == "xss" and v.xssAction then return v.xssAction
    elseif group == "rce" and v.rceAction then return v.rceAction
    elseif (group == "sensitive" or group == "traversal") and v.sensitiveAction then return v.sensitiveAction
    elseif group == "upload" and v.uploadAction then return v.uploadAction
    elseif group == "scanner" and v.scannerAction then return v.scannerAction
    end
    return default_action
end

local webdav_site_id = "__ezpanel_webdav__"

local function request_site_id(cfg)
    local id = ngx.var.ezwaf_site_id
    if id and id ~= "" then return id end
    local host = string.lower(ngx.var.host or "")
    local port = ngx.var.server_port or ""
    return cfg.host_to_site[string.lower(ngx.var.http_host or "")] or
        cfg.host_to_site[host .. ":" .. port] or cfg.host_to_site[host] or ""
end

local function protection_mode(cfg, site)
    if site and site.effective_mode then return site.effective_mode end
    if site and not site.inherit then return site.mode end
    if cfg.enabled then return cfg.mode end
    return "off"
end

function _M.handle()
    if ngx.req.is_internal() or ngx.is_subrequest then return end
    if ngx.var.ezwaf_site_id == webdav_site_id then return end
    local cfg = _M.cfg
    if not cfg then
        _M.load(true)
        cfg = _M.cfg
    end
    if not cfg then return end

    local host = string.lower(ngx.var.host or "")
    local raw_http_host = string.lower(ngx.var.http_host or "")
    local display_host = raw_http_host ~= "" and raw_http_host or host
    display_host = display_host:gsub(":80$", "")
    local srv_port = ngx.var.server_port or ""
    if srv_port ~= "" and srv_port ~= "80" and display_host ~= "" and not display_host:find(":", 1, true) then
        display_host = display_host .. ":" .. srv_port
    end
    local site_id = request_site_id(cfg)
    local site = site_id ~= "" and cfg.sites[site_id] or nil

    local mode = protection_mode(cfg, site)
    if mode ~= "block" and mode ~= "observe" then
        return
    end

    local eff = (site and not site.inherit and site.full) or cfg
    ngx.ctx.ezwaf_site_cfg = eff

    local hdr_cap = 120
    if eff.http_filter and eff.http_filter.enabled == true then
        local max_h = tonumber(eff.http_filter.maxHeaders)
        if max_h and max_h > 0 and max_h + 5 > hdr_cap then
            hdr_cap = max_h + 5
        end
    end
    local headers = ngx.req.get_headers(hdr_cap)
    local cdn = site and site.cdn_enabled
    local ip = ngx.var.remote_addr or ""
    local ip_u32 = parse_ipv4_u32(ip)
    local ip_verified = true
    if cdn then
        local visitor_ip, visitor_u32 = waf_cdn_visitor(cfg)
        if visitor_ip then
            ip, ip_u32 = visitor_ip, visitor_u32
        else
            ip_verified = false
            ngx.ctx.ezwaf_unverified_ip = true
            ngx.ctx.ezwaf_reported_ip = cfg.cdn_reported_ip
            ip = ngx.var.realip_remote_addr or ip
            ip_u32 = parse_ipv4_u32(ip)
        end
    end
    ngx.ctx.ezwaf_ip = ip
    ngx.ctx.ezwaf_site_id = site_id
    ngx.ctx.ezwaf_host = host
    ngx.ctx.ezwaf_mode = mode

    local uri = ngx.var.uri or "/"
    -- 跳过内部错误页跳转与本机回环请求（保留宿主机网卡 IP 自测与模拟攻击能力）
    if uri == "/not_found.html" or uri == "/_ezpanel_404.html" then
        return
    end
    if not cdn and (ip == "127.0.0.1" or ip == "::1") then
        return
    end
    local qs = ngx.var.args or ""
    local ua = ngx.var.http_user_agent or ""
    local method = string.upper(ngx.req.get_method() or "GET")
    local uri_ext = get_uri_ext(uri)

    -- 1. 高可信白名单优先放行（IP/CIDR/段、URL 前缀）
    if (ip_verified and match_ip_set(cfg.allow_ips, ip, ip_u32)) or match_prefix_list(cfg.allow_paths, uri) then
        return
    end
    if eff ~= cfg and ((ip_verified and match_ip_set(eff.allow_ips, ip, ip_u32)) or match_prefix_list(eff.allow_paths, uri)) then
        return
    end
    if site and ((ip_verified and match_ip_set(site.allow_ips, ip, ip_u32)) or match_prefix_list(site.allow_paths, uri)) then
        return
    end

    local function trigger(group, rule_id, rule_name, rule_action, matched, custom_st, custom_html)
        if is_exempt(cfg, site_id, rule_id, uri) then
            return false
        end
        local effective = rule_action or mode
        if mode == "observe" then
            effective = "observe"
        end
        if effective == "challenge" or effective == "js" or effective == "browser" or effective == "human" then
            -- 人机验证白名单检查
            if eff.challenge_wl and eff.challenge_wl.enabled ~= false then
                if (ip_verified and match_ip_set(eff.challenge_wl_ips, ip, ip_u32)) or match_prefix_list(eff.challenge_wl.paths, uri) then
                    return false
                end
                if eff.challenge_wl.allowSearchBots and eff.spider_pool and match_substring_list(eff.spider_pool.allowedBots, ua) then
                    return false
                end
            end
            if effective == "browser" then
                if trim(ua) == "" or ngx.re.match(ua, "(?:curl/|wget/|python-requests|python-urllib|go-http-client|java/|httpclient|scrapy|libwww-perl|axios/|node-fetch|postmanruntime)", "ijo") then
                    log_event(eff, site_id, display_host, ip, method, uri, ua, group, rule_id, rule_name, "block", "non-browser", 444)
                    respond_close()
                    return true
                end
            end
            if verify_challenge(eff, cfg.secret, ip, ua) then
                return false
            end
            local cmode = effective == "human" and "human" or "js"
            log_event(eff, site_id, display_host, ip, method, uri, ua, group, rule_id, rule_name, "challenge", matched, 503)
            respond_challenge(eff, cfg.secret, ip, ua, cmode)
            return true
        end
        if effective == "close" then
            log_event(eff, site_id, display_host, ip, method, uri, ua, group, rule_id, rule_name, "block", matched, 444)
            respond_close()
            return true
        end
        if type(effective) == "number" then
            log_event(eff, site_id, display_host, ip, method, uri, ua, group, rule_id, rule_name, "block", matched, effective)
            respond_status(eff, effective, custom_html, rule_id)
            return true
        end
        local st = tonumber(custom_st) or 403
        local status = effective == "block" and st or 200
        log_event(eff, site_id, display_host, ip, method, uri, ua, group, rule_id, rule_name, effective, matched, status)
        if effective == "block" then
            respond_status(eff, st, custom_html, rule_id)
            return true
        end
        return false
    end

    local limit_dict = ngx.shared.ezwaf_limit

    -- 2. 黑名单与封禁池秒断层（IP 黑名单 → 动态封禁池 → CC 封锁期 → UA 黑名单 → URL 黑名单，均 444 直接断连）
    if ip_verified and (match_ip_set(cfg.deny_ips, ip, ip_u32) or (eff ~= cfg and match_ip_set(eff.deny_ips, ip, ip_u32)) or (site and match_ip_set(site.deny_ips, ip, ip_u32))) then
        if trigger("ip_deny", "ip-deny", "IP 黑名单", "close", ip) then return end
    end
    local now = ngx.time()
    local global_ban = cfg.bans["|" .. ip]
    local site_ban = cfg.bans[site_id .. "|" .. ip]
    local dyn_banned = (global_ban and (global_ban == 0 or global_ban > now)) or
                       (site_ban and (site_ban == 0 or site_ban > now))
    if ip_verified and not dyn_banned and ip_u32 and #cfg.ban_cidrs > 0 then
        local i32 = u32_to_i32(ip_u32)
        for _, bc in ipairs(cfg.ban_cidrs) do
            if (bc.siteId == "" or bc.siteId == site_id) and (bc.expiresAt == 0 or bc.expiresAt > now) and bit.band(i32, bc.mask) == bc.net then
                dyn_banned = true
                break
            end
        end
    end
    if ip_verified and not dyn_banned and not ip_u32 and #cfg.ban_v6_prefixes > 0 then
        local lower_ip = string.lower(ip)
        for _, bc in ipairs(cfg.ban_v6_prefixes) do
            if (bc.siteId == "" or bc.siteId == site_id) and (bc.expiresAt == 0 or bc.expiresAt > now) and lower_ip:sub(1, #bc.prefix) == bc.prefix then
                dyn_banned = true
                break
            end
        end
    end
    if ip_verified and dyn_banned then
        if trigger("ban", "dynamic-ban", "攻击次数拦截封禁", "close", ip) then return end
    end
    local ban_key = "ccban:" .. site_id .. ":" .. ip
    if ip_verified and limit_dict then
        local cc_ts = tonumber(limit_dict:get(ban_key))
        if cc_ts then
            local unban_ts = tonumber(cfg.unbanned[ip])
            if unban_ts and unban_ts >= cc_ts then
                limit_dict:delete(ban_key)
                limit_dict:delete(site_id .. ":" .. ip)
                limit_dict:delete(site_id .. ":" .. ip .. ":" .. uri)
            else
                if trigger("cc", "cc-limit", "CC 防御封锁期内", "close", ip) then return end
            end
        end
        if eff.vuln and eff.vuln.dirScanEnabled == true then
            local dir_scope = (site_id ~= "" and site_id or host)
            local dir_ban_key = "dirban:" .. dir_scope .. ":" .. ip
            local dir_ts = tonumber(limit_dict:get(dir_ban_key))
            if dir_ts then
                local unban_ts = tonumber(cfg.unbanned[ip])
                if unban_ts and unban_ts >= dir_ts then
                    limit_dict:delete(dir_ban_key)
                    limit_dict:delete("dir404:" .. dir_scope .. "|" .. ip)
                else
                    local dir_act = eff.vuln.dirScanAction == "observe" and "observe" or (tonumber(eff.vuln.dirScanStatus) or 444)
                    if trigger("scanner", "dir-scan-404", "目录扫描行为封禁", dir_act, ip) then return end
                end
            end
        end
    end
    local ua_deny = match_substring_list(cfg.deny_uas, ua) or (eff ~= cfg and match_substring_list(eff.deny_uas, ua))
    if ua_deny then
        if trigger("ua_deny", "ua-deny", "UA 黑名单", "close", ua_deny) then return end
    end
    if match_prefix_list(cfg.deny_paths, uri) or (eff ~= cfg and match_prefix_list(eff.deny_paths, uri)) or (site and match_prefix_list(site.deny_paths, uri)) then
        if trigger("path", "deny-path", "URL 黑名单", "close", uri) then return end
    end

    local decoded_uri = ngx.unescape_uri(uri)
    local decoded_qs = qs ~= "" and ngx.unescape_uri(qs) or ""
    local args_str = decoded_qs ~= "" and (decoded_uri .. "?" .. decoded_qs) or decoded_uri

    -- 3. 自定义规则（用户最高可控层：支持放行或拦截，多站点逗号分隔）
    if eff.vuln.customRulesEnabled ~= false then
        for _, r in ipairs(cfg.custom_rules) do
            local site_match = r.siteId == ""
            if not site_match and site_id ~= "" then
                for sid in string.gmatch(r.siteId, "[^,]+") do
                    if sid == site_id then
                        site_match = true
                        break
                    end
                end
            end
            if r.enabled and site_match and (ip_verified or r.matchField ~= "ip") then
                local m = check_custom_rule(r, ip, decoded_uri, decoded_qs, ua, method, headers, args_str)
                if m then
                    if r.action == "allow" then
                        return
                    end
                    if trigger("custom", r.id, r.name, r.action, m) then return end
                end
            end
        end
    end

    -- 4. 地域访问控制（跳过本机与内网 IP，直接 444 关闭连接）
    local geo_foreign = eff.geo_foreign.enabled == true
    local geo_domestic = eff.geo_domestic.enabled == true
    if site and not site.inherit and not site.full then
        geo_foreign = site.geo_foreign == true
        geo_domestic = site.geo_domestic == true
    end
    if ip_verified and (geo_foreign or geo_domestic) then
        local region = geo_region(cfg.geo_index, ip, ip_u32)
        if region == 2 and geo_foreign and not match_prefix_list(eff.geo_foreign.excludePaths, uri) then
            local gf_act = eff.geo_foreign.action == "observe" and "observe" or "close"
            if trigger("geo", "geo-foreign", "禁止国外访问", gf_act, ip) then return end
        elseif region == 1 and geo_domestic and not match_prefix_list(eff.geo_domestic.excludePaths, uri) then
            local gd_act = eff.geo_domestic.action == "observe" and "observe" or "close"
            if trigger("geo", "geo-domestic", "禁止国内访问", gd_act, ip) then return end
        end
    end

    -- 5. 蜘蛛池 & UA 白名单（UA 白名单仅豁免非浏览器/CC，不豁免漏洞检测）
    local is_allowed_bot = false
    local is_ua_whitelisted = match_substring_list(eff.allow_uas, ua) ~= nil
    local spider_enabled = eff.spider_pool and eff.spider_pool.enabled == true
    if site and not site.inherit and not site.full then
        spider_enabled = site.crawler_protect == true
    end
    if spider_enabled then
        local bad_bot = match_substring_list(eff.spider_pool.blockedBots, ua)
        if bad_bot then
            local act = eff.spider_pool.action == "observe" and "observe" or (tonumber(eff.spider_pool.responseStatus) or 403)
            if trigger("spider", "spider-block", "恶意采集蜘蛛拦截", act, bad_bot) then return end
        end
        if eff.spider_pool.allowSearchBots == true and match_substring_list(eff.spider_pool.allowedBots, ua) then
            is_allowed_bot = true
        end
    else
        if match_substring_list({ "Googlebot", "Baiduspider", "Bingbot", "Sogou", "360Spider", "Bytespider", "YisouSpider", "YandexBot", "DuckDuckBot", "Applebot", "Slurp" }, ua) then
            is_allowed_bot = true
        end
    end

    -- 6. HTTP 协议与方法过滤（HTTP 请求过滤 → URL 请求类型拦截）
    if eff.http_filter and eff.http_filter.enabled == true then
        local hf_act = eff.http_filter.action == "observe" and "observe" or (tonumber(eff.http_filter.responseStatus) or 403)
        if eff.http_filter.blockEmptyHost and host == "" then
            if trigger("http_filter", "http-empty-host", "缺少 Host 请求头", hf_act, "empty host") then return end
        end
        if eff.http_filter.blockIPHost and (parse_ipv4_u32(host) or parse_ipv6(host:match("^%[(.+)%]$") or host)) then
            if trigger("http_filter", "http-ip-host", "禁止直接 IP 访问", hf_act, host) then return end
        end
        if next(eff.http_methods) ~= nil and not eff.http_methods[method] then
            if trigger("http_filter", "http-method", "不允许的 HTTP 方法", hf_act, method) then return end
        end
        local max_uri_len = tonumber(eff.http_filter.maxURILength) or 0
        local raw_req_uri = ngx.var.request_uri or uri
        if max_uri_len > 0 and #raw_req_uri > max_uri_len then
            if trigger("http_filter", "http-uri-len", "请求 URI 长度超出限制", hf_act, tostring(#raw_req_uri)) then return end
        end
        local max_hdrs = tonumber(eff.http_filter.maxHeaders) or 0
        if max_hdrs > 0 then
            local h_cnt = 0
            for _ in pairs(headers) do
                h_cnt = h_cnt + 1
                if h_cnt > max_hdrs then
                    if trigger("http_filter", "http-hdr-count", "请求头数量超出限制", hf_act, tostring(h_cnt)) then return end
                    break
                end
            end
        end
        local max_cl = tonumber(eff.http_filter.maxContentLength) or 800000
        local cl_hdr = tonumber(headers["content-length"] or 0) or 0
        if cl_hdr > max_cl then
            if trigger("http_filter", "http-content-len", "请求内容长度超出限制", hf_act, tostring(cl_hdr)) then return end
        end
        local max_get = tonumber(eff.http_filter.maxGetParams) or 1000
        if qs ~= "" then
            local uri_args = ngx.req.get_uri_args(max_get + 5)
            local g_cnt = 0
            for _ in pairs(uri_args) do
                g_cnt = g_cnt + 1
                if g_cnt > max_get then
                    if trigger("http_filter", "http-get-params", "GET 参数数量超出限制", hf_act, tostring(g_cnt)) then return end
                    break
                end
            end
        end
        for _, hrule in ipairs(eff.http_filter.headerLimits or {}) do
            local hname = string.lower(hrule.name or "")
            local hmax = tonumber(hrule.maxLength) or 500
            if hname ~= "" then
                local hv = headers[hname]
                if type(hv) == "table" then hv = table.concat(hv, ",") end
                if type(hv) == "string" and #hv > hmax then
                    if trigger("http_filter", "http-hdr-len", "请求头长度超出限制：" .. hname, hf_act, tostring(#hv)) then return end
                end
            end
        end
    end

    if eff.url_type and eff.url_type.enabled == true then
        local ut_act = eff.url_type.action == "observe" and "observe" or (tonumber(eff.url_type.responseStatus) or 403)
        if uri_ext ~= "" and eff.url_type_exts and eff.url_type_exts[uri_ext] then
            if trigger("url_type", "url-ext-block", "禁止访问的文件扩展名", ut_act, "." .. uri_ext) then return end
        end
        if eff.url_type.blockedContentTypes and #eff.url_type.blockedContentTypes > 0 then
            local req_ct = headers["content-type"] or ""
            if type(req_ct) == "table" then req_ct = req_ct[1] or "" end
            local ct_hit = match_substring_list(eff.url_type.blockedContentTypes, req_ct)
            if ct_hit then
                if trigger("url_type", "url-ct-block", "禁止的 Content-Type", ut_act, ct_hit) then return end
            end
        end
        for _, rule in ipairs(eff.url_type.rules or {}) do
            if rule.url and rule.url ~= "" then
                local base = rule.url:gsub("/+$", "")
                if base == "" or uri == base or uri:sub(1, #base + 1) == base .. "/" then
                    local in_list = false
                    for _, rm in ipairs(rule.methods or {}) do
                        if string.upper(rm) == method then
                            in_list = true
                            break
                        end
                    end
                    if (rule.mode == "allow_only" and not in_list) or (rule.mode ~= "allow_only" and in_list) then
                        if trigger("url_type", "url-method-rule", "URL 请求类型拦截", ut_act, method .. " " .. uri) then return end
                    end
                end
            end
        end
    end

    -- 7. 静态文件分流（仅纯静态 GET/HEAD 无动态路由前缀与无查询参数时跳过动态规则，防止 PATH_INFO/后缀绕过）
    local lower_uri = string.lower(uri)
    local has_dynamic_seg = string.find(lower_uri, ".php/", 1, true) ~= nil
        or string.find(lower_uri, ".jsp/", 1, true) ~= nil
        or string.find(lower_uri, ".asp/", 1, true) ~= nil
        or string.find(lower_uri, ".aspx/", 1, true) ~= nil
        or string.find(lower_uri, ".cgi/", 1, true) ~= nil
        or string.find(lower_uri, "..", 1, true) ~= nil
    local is_static_req = (method == "GET" or method == "HEAD") and qs == "" and not has_dynamic_seg and uri_ext ~= "" and eff.static_exts[uri_ext]
    if is_static_req then
        if eff.static_protect and eff.static_protect.enabled == true then
            if eff.static_protect.hotlinkEnabled then
                local referer = headers["referer"] or ""
                if type(referer) == "table" then referer = referer[1] or "" end
                if referer == "" then
                    if not eff.static_protect.allowEmptyReferer then
                        if trigger("static", "static-hotlink", "静态资源防盗链拦截", "block", "empty referer") then return end
                    end
                else
                    local ref_host = string.lower(referer:match("^https?://([^/:]+)") or "")
                    if ref_host ~= "" and ref_host ~= host then
                        local ok_ref = false
                        for _, allowed in ipairs(eff.static_protect.allowedReferers or {}) do
                            if ref_host == string.lower(allowed) or ref_host:sub(-(#allowed + 1)) == "." .. string.lower(allowed) then
                                ok_ref = true
                                break
                            end
                        end
                        if not ok_ref then
                            if trigger("static", "static-hotlink", "静态资源防盗链拦截", "block", ref_host) then return end
                        end
                    end
                end
            end
            if ip_verified and limit_dict and not is_ua_whitelisted then
                local sw = tonumber(eff.static_protect.ccWindowSeconds) or 60
                local sm = tonumber(eff.static_protect.ccMaxRequests) or 600
                if sw > 0 and sm > 0 then
                    local sc, serr = limit_dict:incr("static:" .. site_id .. ":" .. ip, 1, 0, sw)
                    if not serr and sc and sc > sm then
                        if trigger("static", "static-cc", "静态资源高频访问限制", "close", tostring(sc) .. "/" .. tostring(sw) .. "s") then return end
                    end
                end
            end
        end
        return
    end

    -- 8. 非浏览器拦截 & CC 防护层（非静态请求；静态请求仅在开启静态防护后进入 CC）
    if not is_static_req then
        if eff.non_browser and eff.non_browser.enabled == true and not is_allowed_bot and not is_ua_whitelisted and not match_prefix_list(eff.non_browser.excludePaths, uri) then
            local non_browser_hit = nil
            if eff.non_browser.blockEmptyUA ~= false and trim(ua) == "" then
                non_browser_hit = "empty User-Agent"
            elseif eff.non_browser.blockScriptUA ~= false and trim(ua) ~= "" then
                local m = ngx.re.match(ua, "(?:curl/|wget/|python-requests|python-urllib|go-http-client|java/|httpclient|scrapy|libwww-perl|axios/|node-fetch|postmanruntime|aiohttp|http_request)", "ijo")
                if m then
                    non_browser_hit = m[0]
                elseif not ngx.re.match(ua, "(?:mozilla/|opera/|safari/|chrome/|firefox/|edg/|micromessenger|alipayclient)", "ijo") then
                    non_browser_hit = "non-browser UA"
                end
            end
            if not non_browser_hit and eff.non_browser.requireAccept ~= false and not headers["accept"] then
                non_browser_hit = "missing Accept header"
            end
            if non_browser_hit then
                if trigger("non_browser", "non-browser", "非浏览器访问拦截", eff.non_browser.action or "challenge", non_browser_hit) then return end
            end
        end

        if eff.url_enhanced and eff.url_enhanced.enabled == true and not is_ua_whitelisted then
            for _, rule in ipairs(eff.url_enhanced.rules or {}) do
                if rule.url and rule.url ~= "" then
                    local hit = false
                    if rule.matchType == "regex" then
                        if ngx.re.match(uri, rule.url, "ijo") then hit = true end
                    else
                        local base = rule.url:gsub("/+$", "")
                        if base == "" or uri == base or uri:sub(1, #base + 1) == base .. "/" then hit = true end
                    end
                    if hit and type(rule.params) == "table" and #rule.params > 0 then
                        local param_hit = false
                        for _, pv in ipairs(rule.params) do
                            if pv ~= "" and (string.find(decoded_qs, pv, 1, true) or string.find(qs, pv, 1, true)) then
                                param_hit = true
                                break
                            end
                        end
                        hit = param_hit
                    end
                    if hit then
                        if trigger("cc", "url-enhanced", "URL 增强模式", rule.verifyMode or "js", uri) then return end
                    end
                end
            end
        end

        if ip_verified and eff.single_url_cc and eff.single_url_cc.enabled == true and limit_dict and not is_ua_whitelisted then
            for _, rule in ipairs(eff.single_url_cc.rules or {}) do
                if rule.path and rule.path ~= "" then
                    local base = rule.path:gsub("/+$", "")
                    if base == "" or uri == base or uri:sub(1, #base + 1) == base .. "/" then
                        local w = tonumber(rule.windowSeconds) or 60
                        local m = tonumber(rule.maxRequests) or 60
                        local cnt, err = limit_dict:incr("surl:" .. site_id .. ":" .. rule.path .. ":" .. ip, 1, 0, w)
                        if not err and cnt and cnt > m then
                            local s_act = (rule.action == "observe" or rule.action == "challenge") and rule.action or "close"
                            if trigger("cc", "single-url-cc", "单 URL CC 防御", s_act, rule.path .. " (" .. tostring(cnt) .. ")") then return end
                        end
                    end
                end
            end
        end

        if eff.api_protect and eff.api_protect.enabled == true and match_prefix_list(eff.api_protect.paths, uri) then
            local api_st = eff.api_protect.responseStatus
            if eff.api_protect.requiredHeader and eff.api_protect.requiredHeader ~= "" then
                local hv = headers[eff.api_protect.requiredHeader] or headers[string.lower(eff.api_protect.requiredHeader)]
                if not hv or hv == "" then
                    if trigger("api", "api-header", "API 缺少必需请求头", eff.api_protect.action, eff.api_protect.requiredHeader, api_st) then return end
                end
            end
            local cl = tonumber(headers["content-length"] or 0) or 0
            if eff.api_protect.maxBodyKB and eff.api_protect.maxBodyKB > 0 and cl > eff.api_protect.maxBodyKB * 1024 then
                if trigger("api", "api-body-size", "API 请求体过大", eff.api_protect.action, tostring(cl), api_st) then return end
            end
            if eff.api_protect.requireJSON and (method == "POST" or method == "PUT" or method == "PATCH") then
                local ct = headers["content-type"] or ""
                if type(ct) == "table" then ct = ct[1] or "" end
                if not string.find(string.lower(ct), "application/json", 1, true) then
                    if trigger("api", "api-json", "API 仅允许 JSON 请求体", eff.api_protect.action, ct, api_st) then return end
                end
            end
            if ip_verified and limit_dict and not is_ua_whitelisted then
                local aw = tonumber(eff.api_protect.windowSeconds) or 60
                local am = tonumber(eff.api_protect.maxRequests) or 300
                local ac, aerr = limit_dict:incr("api:" .. site_id .. ":" .. ip, 1, 0, aw)
                if not aerr and ac and ac > am then
                    if trigger("api", "api-cc", "API 接口高频限流", eff.api_protect.action, tostring(ac) .. "/" .. tostring(aw) .. "s", api_st) then return end
                end
            end
        end
    end

    local cc_enabled = eff.cc.enabled == true
    local cc_window = tonumber(eff.cc.windowSeconds) or 60
    local cc_max = tonumber(eff.cc.maxRequests) or 120
    local cc_block = tonumber(eff.cc.blockSeconds) or 7200
    local cc_raw_act = eff.cc.action or "block"
    if site and not site.inherit and not site.full then
        cc_enabled = site.cc_enabled
        cc_window = site.cc_window
        cc_max = site.cc_max
        if site.cc_action and site.cc_action ~= "" then
            cc_raw_act = site.cc_action
        end
    end
    local cc_act = (cc_raw_act == "observe" or cc_raw_act == "challenge") and cc_raw_act or "close"
    if cc_enabled and not is_ua_whitelisted then
        local vmode = eff.cc.verifyMode or "off"
        if vmode ~= "off" then
            if trigger("cc", "cc-verify", "CC 主动访问验证", vmode, vmode) then return end
        end
        if ip_verified and limit_dict then
            if eff.cc.singleIPEnabled == true then
                local day_tag = os.date("%Y%m%d", now)
                local dmax_req = tonumber(eff.cc.dailyMaxRequests) or 5000
                local dmax_bytes = (tonumber(eff.cc.dailyMaxTrafficMB) or 1024) * 1048576
                local dreq, derr = limit_dict:incr("dayreq:" .. day_tag .. ":" .. ip, 1, 0, 86400)
                if not derr and dreq and dreq > dmax_req then
                    if trigger("cc", "cc-daily-req", "单 IP 今日访问次数超限", cc_act, tostring(dreq) .. "/" .. tostring(dmax_req)) then return end
                end
                local dbytes = tonumber(limit_dict:get("daybytes:" .. day_tag .. ":" .. ip) or 0) or 0
                if dbytes > dmax_bytes then
                    if trigger("cc", "cc-daily-traffic", "单 IP 今日流量超限", cc_act, tostring(math.floor(dbytes / 1048576)) .. "MB") then return end
                end
            end
            if cc_window > 0 and cc_max > 0 then
                local key = eff.cc.urlLevel and (site_id .. ":" .. ip .. ":" .. uri) or (site_id .. ":" .. ip)
                local count, err = limit_dict:incr(key, 1, 0, cc_window)
                if not err and count and count > cc_max then
                    if mode ~= "observe" and cc_act == "close" and not is_exempt(cfg, site_id, "cc-limit", uri) then
                        limit_dict:set(ban_key, now, cc_block)
                    end
                    if trigger("cc", "cc-limit", "CC 频率限制", cc_act, tostring(count) .. "/" .. tostring(cc_window) .. "s") then
                        return
                    end
                end
            end
        end
    end

    -- 9. 深度内容与漏洞检测层（读取请求体 → POST 参数上限 → 恶意上传 → 敏感词 → 恶意扫描器 → 内置安全规则库）
    local body_str = ""
    local body_ct = headers["content-type"] or ""
    if type(body_ct) == "table" then body_ct = body_ct[1] or "" end
    local lower_ct = string.lower(body_ct)
    local is_multipart = string.find(lower_ct, "multipart/form-data", 1, true) ~= nil
    local need_post_limit = eff.http_filter and eff.http_filter.enabled == true and (tonumber(eff.http_filter.maxPostParams) or 0) > 0 and string.find(lower_ct, "application/x-www-form-urlencoded", 1, true) ~= nil
    local need_body = eff.vuln.checkBody ~= false or eff.vuln.uploadEnabled ~= false or (eff.forbidden_words and eff.forbidden_words.checkBody) or need_post_limit
    local body_file_path = nil
    if (method == "POST" or method == "PUT" or method == "PATCH") and need_body then
        local max_bytes = (tonumber(eff.vuln.maxInspectBodyKB) or 256) * 1024
        ngx.req.read_body()
        local raw_body = ngx.req.get_body_data()
        if not raw_body or raw_body == "" then
            body_file_path = ngx.req.get_body_file()
            if body_file_path then
                local fh = io.open(body_file_path, "rb")
                if fh then
                    raw_body = fh:read(max_bytes) or ""
                    fh:close()
                end
            end
        end
        if raw_body and raw_body ~= "" then
            if #raw_body > max_bytes then
                raw_body = raw_body:sub(1, max_bytes)
            end
            body_str = raw_body
        end
    end

    if need_post_limit and body_str ~= "" then
        local hf_act = eff.http_filter.action == "observe" and "observe" or (tonumber(eff.http_filter.responseStatus) or 403)
        local max_post = tonumber(eff.http_filter.maxPostParams) or 8000
        local post_args = ngx.req.get_post_args(max_post + 5)
        if type(post_args) == "table" then
            local p_cnt = 0
            for _ in pairs(post_args) do
                p_cnt = p_cnt + 1
                if p_cnt > max_post then
                    if trigger("http_filter", "http-post-params", "POST 参数数量超出限制", hf_act, tostring(p_cnt)) then return end
                    break
                end
            end
        end
    end

    if eff.vuln.uploadEnabled ~= false and is_multipart and (body_str ~= "" or body_file_path) then
        local function check_multipart_chunk(chunk)
            local function check_fname(fname)
                if not fname or fname == "" then return false end
                local clean = ngx.unescape_uri(fname)
                local fext = clean:match("%.([A-Za-z0-9]+)$")
                if fext and eff.upload_exts[string.lower(fext)] then
                    if trigger("upload", "upload-dangerous-ext", "恶意文件上传防御", eff.vuln.uploadAction or "block", clean, eff.vuln.uploadStatus, eff.vuln.uploadHtml) then return true end
                end
                return false
            end
            for fname in chunk:gmatch('[Ff][Ii][Ll][Ee][Nn][Aa][Mm][Ee]%s*=%s*"([^"]+)"') do
                if check_fname(fname) then return true end
            end
            for fname in chunk:gmatch("[Ff][Ii][Ll][Ee][Nn][Aa][Mm][Ee]%s*=%s*'([^']+)'") do
                if check_fname(fname) then return true end
            end
            for fname in chunk:gmatch('[Ff][Ii][Ll][Ee][Nn][Aa][Mm][Ee]%s*=%s*([^"\'%s;]+)') do
                if check_fname(fname) then return true end
            end
            for fname in chunk:gmatch("[Ff][Ii][Ll][Ee][Nn][Aa][Mm][Ee]%*%s*=%s*[^'\r\n;]*'[^'\r\n;]*'([^%s;\r\n]+)") do
                if check_fname(fname) then return true end
            end
            return false
        end
        if body_file_path then
            local fh = io.open(body_file_path, "rb")
            if fh then
                local scanned = 0
                local tail = ""
                while scanned < 16 * 1024 * 1024 do
                    local chunk = fh:read(65536)
                    if not chunk or #chunk == 0 then break end
                    scanned = scanned + #chunk
                    local buf = tail .. chunk
                    if check_multipart_chunk(buf) then
                        fh:close()
                        return
                    end
                    tail = #buf > 512 and buf:sub(-512) or buf
                end
                fh:close()
            end
        elseif check_multipart_chunk(body_str) then
            return
        end
    end

    local url_kw_hit = match_keyword_cfg(eff.url_keywords, args_str)
    if url_kw_hit then
        if trigger("sensitive_word", "url-keyword", "URL 关键词拦截", eff.url_keywords.action, url_kw_hit, eff.url_keywords.responseStatus) then return end
    end
    if eff.forbidden_words and eff.forbidden_words.enabled == true then
        local fw_hit = match_keyword_cfg(eff.forbidden_words, args_str)
        if not fw_hit and eff.forbidden_words.checkBody ~= false and body_str ~= "" then
            fw_hit = match_keyword_cfg(eff.forbidden_words, body_str)
        end
        if fw_hit then
            if trigger("sensitive_word", "forbidden-word", "违禁词拦截", eff.forbidden_words.action, fw_hit, eff.forbidden_words.responseStatus) then return end
        end
    end

    if eff.vuln.scannerEnabled ~= false then
        local sc_act = eff.vuln.scannerAction == "observe" and "observe" or (tonumber(eff.vuln.scannerStatus) or 403)
        if eff.vuln.scannerExtraUAs and #eff.vuln.scannerExtraUAs > 0 then
            local extra_ua = match_substring_list(eff.vuln.scannerExtraUAs, ua)
            if extra_ua then
                if trigger("scanner", "scanner-extra-ua", "恶意扫描器自定义 UA 拦截", sc_act, extra_ua) then return end
            end
        end
        if eff.vuln.scannerArgsRegex and eff.vuln.scannerArgsRegex ~= "" then
            local m = ngx.re.match(args_str, eff.vuln.scannerArgsRegex, "ijo")
            if m then
                if trigger("scanner", "scanner-args", "恶意扫描器 Args 拦截", sc_act, m[0]) then return end
            end
        end
        if eff.vuln.scannerCookieRegex and eff.vuln.scannerCookieRegex ~= "" then
            local cookie_hdr = headers["cookie"] or ""
            if type(cookie_hdr) == "table" then cookie_hdr = table.concat(cookie_hdr, "; ") end
            if cookie_hdr ~= "" then
                local m = ngx.re.match(cookie_hdr, eff.vuln.scannerCookieRegex, "ijo")
                if m then
                    if trigger("scanner", "scanner-cookie", "恶意扫描器 Cookie 拦截", sc_act, m[0]) then return end
                end
            end
        end
        if eff.vuln.scannerHeaderRegex and eff.vuln.scannerHeaderRegex ~= "" then
            local hdr_parts = {}
            for k, v in pairs(headers) do
                if type(v) == "table" then v = table.concat(v, ",") end
                hdr_parts[#hdr_parts + 1] = tostring(k) .. ": " .. tostring(v)
            end
            local hdr_blob = table.concat(hdr_parts, "\n")
            local m = ngx.re.match(hdr_blob, eff.vuln.scannerHeaderRegex, "ijo")
            if m then
                if trigger("scanner", "scanner-header", "恶意扫描器 Header 拦截", sc_act, m[0]) then return end
            end
        end
    end

    local inspect_args = args_str
    if body_str ~= "" and eff.vuln.checkBody ~= false then
        inspect_args = args_str .. "\n" .. body_str
    end
    if eff.http_filter and eff.http_filter.enabled == true and eff.http_filter.decodeBase64 == true and inspect_args ~= "" then
        local decoded_parts = {}
        local decoded_total = 0
        for b64 in inspect_args:gmatch("[A-Za-z0-9+/][A-Za-z0-9+/][A-Za-z0-9+/][A-Za-z0-9+/][A-Za-z0-9+/][A-Za-z0-9+/][A-Za-z0-9+/][A-Za-z0-9+/][A-Za-z0-9+/][A-Za-z0-9+/][A-Za-z0-9+/][A-Za-z0-9+/][A-Za-z0-9+/][A-Za-z0-9+/][A-Za-z0-9+/][A-Za-z0-9+/]+=?=?") do
            if #b64 % 4 == 0 and #b64 <= 4096 then
                local dec = ngx.decode_base64(b64)
                if dec and #dec >= 6 and not dec:find("[\0-\8\14-\31]") then
                    decoded_parts[#decoded_parts + 1] = dec
                    decoded_total = decoded_total + #dec
                    if decoded_total >= 16384 or #decoded_parts >= 16 then
                        break
                    end
                end
            end
        end
        if #decoded_parts > 0 then
            inspect_args = inspect_args .. "\n" .. table.concat(decoded_parts, "\n")
        end
    end
    for _, r in ipairs(cfg.builtin_rules) do
        if r.enabled and is_vuln_group_enabled(eff, r.group) and not eff.disabled_groups[r.group] and not (site and site.disabled_groups[r.group]) then
            local target = decoded_uri
            if r.target == "args" then target = inspect_args
            elseif r.target == "query" then target = decoded_qs
            elseif r.target == "user_agent" then target = ua
            end
            if target ~= "" then
                local m = ngx.re.match(target, r.pattern, "ijo")
                if m then
                    local act = vuln_group_action(eff, r.group, r.action)
                    local cst, chtml
                    if r.group == "sqli" then
                        cst, chtml = eff.vuln.sqliStatus, eff.vuln.sqliHtml
                    elseif r.group == "xss" then
                        cst, chtml = eff.vuln.xssStatus, eff.vuln.xssHtml
                    elseif r.group == "scanner" then
                        cst = eff.vuln.scannerStatus
                    elseif r.group == "upload" then
                        cst, chtml = eff.vuln.uploadStatus, eff.vuln.uploadHtml
                    end
                    if trigger(r.group, r.id, r.name, act, m[0], cst, chtml) then return end
                end
            end
        end
    end
end

function _M.header_filter()
    if ngx.var.ezwaf_site_id == webdav_site_id then return end
    local cfg = _M.cfg
    if not cfg then return end
    local site_mode = ngx.ctx.ezwaf_mode or protection_mode(cfg, cfg.sites[request_site_id(cfg)])
    if site_mode ~= "block" and site_mode ~= "observe" then return end
    local eff = ngx.ctx.ezwaf_site_cfg or cfg
    local need_replace = eff.sensitive_replace and eff.sensitive_replace.enabled == true and #(eff.sensitive_replace.rules or {}) > 0
    local need_mask = eff.vuln and eff.vuln.sensitiveResponseMask == true
    if not need_replace and not need_mask then return end
    local ct = ngx.header.content_type or ""
    if type(ct) == "string" and (ct:find("text/", 1, true) or ct:find("application/json", 1, true) or ct:find("application/javascript", 1, true)) then
        ngx.ctx.ezwaf_filter_body = true
        ngx.header.content_length = nil
    end
end

function _M.body_filter()
    if not ngx.ctx.ezwaf_filter_body then return end
    local cfg = _M.cfg
    if not cfg then return end
    local eff = ngx.ctx.ezwaf_site_cfg or cfg
    local chunk = ngx.arg[1]
    local eof = ngx.arg[2]
    local chunks = ngx.ctx.ezwaf_body_chunks
    if not chunks then
        chunks = {}
        ngx.ctx.ezwaf_body_chunks = chunks
        ngx.ctx.ezwaf_body_len = 0
    end
    if chunk and chunk ~= "" then
        chunks[#chunks + 1] = chunk
        ngx.ctx.ezwaf_body_len = (ngx.ctx.ezwaf_body_len or 0) + #chunk
    end
    if (ngx.ctx.ezwaf_body_len or 0) > 1048576 then
        ngx.ctx.ezwaf_filter_body = false
        ngx.arg[1] = table.concat(chunks)
        ngx.ctx.ezwaf_body_chunks = nil
        ngx.ctx.ezwaf_body_len = nil
        return
    end
    if not eof then
        ngx.arg[1] = nil
        return
    end
    ngx.ctx.ezwaf_body_chunks = nil
    ngx.ctx.ezwaf_body_len = nil
    local buf = table.concat(chunks)
    if eff.sensitive_replace and eff.sensitive_replace.enabled == true then
        for _, rule in ipairs(eff.sensitive_replace.rules or {}) do
            if rule.find and rule.find ~= "" then
                local escaped = rule.find:gsub("([%(%)%.%%%+%-%*%?%[%]%^%$%{%}%|\\])", "\\%1")
                buf = ngx.re.gsub(buf, escaped, rule.replace or "***", "jo") or buf
            end
        end
    end
    if eff.vuln and eff.vuln.sensitiveResponseMask == true then
        -- 脱敏响应体中的中国大陆手机号及数据库/PHP/后端报错敏感信息
        buf = ngx.re.gsub(buf, "(?<!\\d)(1[3-9]\\d)\\d{4}(\\d{4})(?!\\d)", "$1****$2", "jo") or buf
        buf = ngx.re.gsub(buf, "(?:You have an error in your SQL syntax[^<\\n]*|SQLSTATE\\[[0-9A-Z]+\\][^<\\n]*|ORA-\\d{5}[^<\\n]*|PostgreSQL[^<\\n]*ERROR[^<\\n]*|SQLite3::[^<\\n]*|PDOException[^<\\n]*|Fatal error:[^<\\n]*in\\s+/[^<\\n]*\\.php[^<\\n]*|Parse error:[^<\\n]*in\\s+/[^<\\n]*\\.php[^<\\n]*|Warning:[^<\\n]*in\\s+/[^<\\n]*\\.php\\s+on\\s+line\\s+\\d+|Traceback \\(most recent call last\\):[\\s\\S]{0,600})", "[敏感报错信息已由 WAF 脱敏拦截]", "ijo") or buf
    end
    ngx.arg[1] = buf
end

function _M.log_phase()
    if ngx.var.ezwaf_site_id == webdav_site_id then return end
    local cfg = _M.cfg
    local site_id = ngx.ctx.ezwaf_site_id or (cfg and request_site_id(cfg)) or ""
    local host = ngx.ctx.ezwaf_host or string.lower(ngx.var.host or "")
    local stats = ngx.shared.ezwaf_stats
    local now = ngx.time()
    local st_code = tonumber(ngx.status) or 0
    local bytes_out = tonumber(ngx.var.bytes_sent or 0) or 0
    local bytes_in = tonumber(ngx.var.request_length or 0) or 0
    if stats then
        local bucket = math.floor(now / 10) * 10
        local bstr = tostring(bucket)
        stats:incr("qps:" .. bstr, 1, 0, 720)
        if bytes_in > 0 then
            stats:incr("in:" .. bstr, bytes_in, 0, 720)
        end
        if bytes_out > 0 then
            stats:incr("out:" .. bstr, bytes_out, 0, 720)
        end
        local day_tag = os.date("%Y%m%d", now)
        stats:incr("day_req:" .. day_tag, 1, 0, 172800)
        if st_code == 444 then
            stats:incr("st_444:" .. bstr, 1, 0, 720)
        elseif st_code >= 500 then
            stats:incr("st_5xx:" .. bstr, 1, 0, 720)
        elseif st_code >= 400 then
            stats:incr("st_4xx:" .. bstr, 1, 0, 720)
        elseif st_code >= 200 and st_code < 400 then
            stats:incr("st_2xx:" .. bstr, 1, 0, 720)
        end
    end

    local monitor_method = ngx.req.get_method()
    if _M.monitor_log and (monitor_method == "GET" or monitor_method == "POST") then
        local m_ip = ngx.var.ezpanel_access_ip or _M.access_log_ip(site_id) or ""
        local m_req_ms = math.floor((tonumber(ngx.var.request_time or 0) or 0) * 1000 + 0.5)
        local m_line = cjson.encode({
            ts = now,
            siteId = site_id,
            host = host,
            scheme = ngx.var.scheme or "",
            ip = m_ip,
            peerIP = ngx.var.realip_remote_addr or ngx.var.remote_addr or "",
            method = monitor_method,
            uri = trunc(ngx.var.uri or "/", 512),
            status = st_code,
            bytesOut = bytes_out,
            bytesIn = bytes_in,
            reqMs = m_req_ms,
            ua = trunc(ngx.var.http_user_agent or "", 256),
            referer = trunc(ngx.var.http_referer or "", 512),
        })
        if m_line then
            _M.monitor_log:write(m_line .. "\n")
        end
    end

    if not cfg or ngx.ctx.ezwaf_unverified_ip then return end
    local site = cfg.sites[site_id]
    local mode = ngx.ctx.ezwaf_mode or protection_mode(cfg, site)
    if mode ~= "block" and mode ~= "observe" then return end
    local eff = ngx.ctx.ezwaf_site_cfg or (site and not site.inherit and site.full) or cfg
    local ip = ngx.ctx.ezwaf_ip
    if not ip then
        -- 内部跳转会重建 ngx.ctx，按原站点重新核验访客地址。
        if site and site.cdn_enabled then
            ip = waf_cdn_visitor(cfg)
            if not ip then return end
        else
            ip = ngx.var.realip_remote_addr or ngx.var.remote_addr or ""
        end
    end
    local limit_dict = ngx.shared.ezwaf_limit
    if ip ~= "" and limit_dict and eff.cc and eff.cc.enabled == true and eff.cc.singleIPEnabled == true then
        if bytes_out > 0 then
            local day_tag = os.date("%Y%m%d", now)
            limit_dict:incr("daybytes:" .. day_tag .. ":" .. ip, bytes_out, 0, 86400)
        end
    end
    if not eff.vuln or eff.vuln.dirScanEnabled ~= true then
        return
    end
    if st_code ~= 404 or ip == "" or not limit_dict then return end
    local win = tonumber(eff.vuln.dirScanWindow) or 60
    local threshold = tonumber(eff.vuln.dirScanThreshold) or 30
    local dir_scope = (site_id ~= "" and site_id or host)
    local cnt, err = limit_dict:incr("dir404:" .. dir_scope .. "|" .. ip, 1, 0, win)
    if not err and cnt and cnt >= threshold then
        local uri = (ngx.var.request_uri or "/"):match("^[^?]*")
        local action = mode == "observe" and "observe" or (eff.vuln.dirScanAction or "block")
        local ban_dur = tonumber(eff.vuln.dirScanBanDuration) or 1800
        if action ~= "observe" and ban_dur > 0 and not is_exempt(cfg, site_id, "dir-scan-404", uri) then
            limit_dict:set("dirban:" .. dir_scope .. ":" .. ip, now, ban_dur)
        end
        if cnt == threshold then
            local log_st = action == "observe" and 404 or (tonumber(eff.vuln.dirScanStatus) or 444)
            log_event(eff, site_id, host, ip, ngx.req.get_method() or "GET", uri, ngx.var.http_user_agent or "", "scanner", "dir-scan-404", "目录扫描行为检测", action, "", log_st)
        end
    end
end

function _M.flush_metrics()
    local stats = ngx.shared.ezwaf_stats
    if not stats then return end
    local now = ngx.time()
    local cur_bucket = math.floor(now / 10) * 10
    local start_bucket = cur_bucket - 590
    local qps_series = {}
    local traffic_series = {}
    local s2xx, s4xx, s444, s5xx = 0, 0, 0, 0
    for ts = start_bucket, cur_bucket, 10 do
        local bstr = tostring(ts)
        local reqs = tonumber(stats:get("qps:" .. bstr) or 0) or 0
        local bin = tonumber(stats:get("in:" .. bstr) or 0) or 0
        local bout = tonumber(stats:get("out:" .. bstr) or 0) or 0
        qps_series[#qps_series + 1] = { ts = ts, qps = math.floor((reqs / 10) * 100 + 0.5) / 100 }
        traffic_series[#traffic_series + 1] = {
            ts = ts,
            inBytesPerSec = math.floor(bin / 10),
            outBytesPerSec = math.floor(bout / 10),
        }
        s2xx = s2xx + (tonumber(stats:get("st_2xx:" .. bstr) or 0) or 0)
        s4xx = s4xx + (tonumber(stats:get("st_4xx:" .. bstr) or 0) or 0)
        s444 = s444 + (tonumber(stats:get("st_444:" .. bstr) or 0) or 0)
        s5xx = s5xx + (tonumber(stats:get("st_5xx:" .. bstr) or 0) or 0)
    end
    local day_tag = os.date("%Y%m%d", now)
    local payload = cjson.encode({
        updatedAt = now,
        todayRequests = tonumber(stats:get("day_req:" .. day_tag) or 0) or 0,
        realtimeQPS = qps_series,
        realtimeTraffic = traffic_series,
        statusSummary = { s2xx = s2xx, s4xx = s4xx, s444 = s444, s5xx = s5xx },
    })
    if payload then
        local mfd = _M.metrics_fd
        if mfd and mfd >= 0 then
            ffi.C.pwrite(mfd, payload, #payload, 0)
            ffi.C.ftruncate(mfd, #payload)
        else
            local tmp = _M.metrics_path .. ".tmp"
            local f = io.open(tmp, "w")
            if f then
                f:write(payload)
                f:close()
                os.rename(tmp, _M.metrics_path)
            end
        end
    end
end

return _M
`
}

func luaInitScript(luaDir string) string {
	return `package.path = "` + luaDir + `/?.lua;" .. package.path
local ezwaf = require "core"
ezwaf.load(true)
-- 在主进程打开私有日志，降权后的工作进程沿用文件句柄。
ezwaf.open_log()
`
}

const luaWorkerScript = `local ezwaf = require "core"
local function poll(premature)
    if premature then return end
    ezwaf.load(false)
end
local function flush(premature)
    if premature then return end
    ezwaf.flush_metrics()
end
ngx.timer.every(2, poll)
if ngx.worker.id() == 0 then
    ngx.timer.every(5, flush)
end
`

const luaAccessScript = `local ezwaf = require "core"
ezwaf.handle()
`

const luaHeaderFilterScript = `local ezwaf = require "core"
ezwaf.header_filter()
`

const luaBodyFilterScript = `local ezwaf = require "core"
ezwaf.body_filter()
`

const luaLogScript = `local ezwaf = require "core"
ezwaf.log_phase()
`

func openRestyWAFConf(luaDir string) string {
	return `# 由 ezpanel WAF 模块自动管理，请通过面板修改。
lua_shared_dict ezwaf_limit 20m;
lua_shared_dict ezwaf_stats 10m;
init_by_lua_file ` + luaDir + `/init.lua;
init_worker_by_lua_file ` + luaDir + `/worker.lua;
access_by_lua_file ` + luaDir + `/access.lua;
header_filter_by_lua_file ` + luaDir + `/header_filter.lua;
body_filter_by_lua_file ` + luaDir + `/body_filter.lua;
log_by_lua_file ` + luaDir + `/log.lua;
`
}
