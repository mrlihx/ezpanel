package security

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"ezpanel/internal/executor"
	"ezpanel/internal/geoip"
	"ezpanel/internal/localize"
	"ezpanel/internal/response"
	"ezpanel/internal/store"
	"github.com/gin-gonic/gin"
	gnet "github.com/shirou/gopsutil/v3/net"
	"github.com/shirou/gopsutil/v3/process"
)

const panelPortOrigin = "panel"
const panelPortRemark = "面板管理端口"

var countryCodePattern = regexp.MustCompile(`^[a-z]{2}$`)

type Rule struct {
	ID               string     `json:"id"`
	Kind             string     `json:"kind"`
	Protocol         string     `json:"protocol"`
	Ports            string     `json:"ports"`
	Peer             string     `json:"peer"`
	ReplicationPeers string     `json:"replicationPeers,omitempty"`
	Policy           string     `json:"policy"`
	Direction        string     `json:"direction"`
	TargetIP         string     `json:"targetIP"`
	TargetPort       int        `json:"targetPort"`
	Country          string     `json:"country"`
	Remark           string     `json:"remark"`
	Origin           string     `json:"origin"`
	Enabled          bool       `json:"enabled"`
	CreatedAt        time.Time  `json:"createdAt"`
	ExpiresAt        *time.Time `json:"expiresAt"`
}
type firewallRow struct {
	Rule
	Location         string `json:"location,omitempty"`
	ListeningProcess string `json:"listeningProcess,omitempty"`
}

type firewallState struct {
	Enabled        bool   `json:"enabled"`
	BlockPing      bool   `json:"blockPing"`
	ScanProtection bool   `json:"scanProtection"`
	TrustedIP      string `json:"trustedIP"`
	Seeded         bool   `json:"seeded,omitempty"`
	Rules          []Rule `json:"rules"`
}

func (m *Module) firewallPath() string {
	return filepath.Join(m.cfg.DataDir(), "security", "firewall.json")
}
func (m *Module) readFirewall() (firewallState, error) {
	state := firewallState{Rules: []Rule{}}
	data, err := os.ReadFile(m.firewallPath())
	if os.IsNotExist(err) {
		return state, nil
	}
	if err != nil {
		return state, err
	}
	err = json.Unmarshal(data, &state)
	for i := range state.Rules {
		row := &state.Rules[i]
		if row.Origin == "" {
			row.Origin = "manual"
			if row.Kind == "port" && row.Remark == "网站端口自动放行" {
				row.Origin, row.Remark = "website", ""
			}
		}
	}
	return state, err
}

func (m *Module) WithWebsitePorts(ctx context.Context, ports []int, commit func() error) error {
	if len(ports) == 0 {
		return commit()
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	previous, err := m.readFirewall()
	if err != nil {
		return err
	}
	next := previous
	now := time.Now().UTC()
	for _, port := range ports {
		allowed := false
		for _, row := range next.Rules {
			if row.Kind != "port" || !row.Enabled || row.Direction == "out" || row.Peer != "any" || row.Protocol == "udp" ||
				(row.ExpiresAt != nil && !row.ExpiresAt.After(now)) || !ruleCoversPort(row.Ports, port) {
				continue
			}
			if row.Policy == "deny" && previous.Enabled {
				return localize.Error("error.system_firewall_rejected_tcp_change_the_corresponding", fmt.Sprintf("%d", port))
			}
			if row.Policy == "allow" && row.ExpiresAt == nil {
				allowed = true
			}
		}
		if !allowed {
			if len(next.Rules) >= 1000 {
				return localize.Error("error.the_system_firewall_has_reached_1_000")
			}
			next.Rules = append(next.Rules, Rule{
				ID: store.ID(), Kind: "port", Protocol: "tcp", Ports: strconv.Itoa(port),
				Peer: "any", Policy: "allow", Direction: "in", Enabled: true, CreatedAt: now,
				Origin: "website",
			})
		}
	}
	if len(next.Rules) == len(previous.Rules) {
		return commit()
	}
	save := func(ctx context.Context, state firewallState) error {
		if state.Enabled {
			return m.applyFirewall(ctx, state, state.TrustedIP)
		}
		data, err := json.MarshalIndent(state, "", "  ")
		if err != nil {
			return err
		}
		return write(m.firewallPath(), data, 0600)
	}
	if err = save(ctx, next); err != nil {
		return localize.Wrap("error.failed_to_allow_the_website_port_automatically", 0, err)
	}
	if err = commit(); err != nil {
		if rollbackErr := save(context.WithoutCancel(ctx), previous); rollbackErr != nil {
			return errors.Join(err, localize.Wrap("error.failed_to_restore_the_website_port_rule", 0, rollbackErr))
		}
		return err
	}
	return nil
}

func (m *Module) RefreshPanelPort(ctx context.Context) error {
	return m.syncPanelPort(ctx, true)
}

func (m *Module) ReconcilePanelPort(ctx context.Context) error {
	return m.syncPanelPort(ctx, false)
}

func (m *Module) syncPanelPort(ctx context.Context, refresh bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	state, err := m.readFirewall()
	if err != nil {
		return err
	}
	port := strconv.Itoa(m.cfg.Current().Port)
	changed := false
	for i := range state.Rules {
		row := &state.Rules[i]
		legacy := row.Origin == "system" && row.Remark == panelPortRemark
		if row.Origin != panelPortOrigin && !legacy {
			continue
		}
		if row.Kind != "port" || row.Direction != "in" || row.Policy != "allow" ||
			(row.Protocol != "tcp" && row.Protocol != "both") {
			continue
		}
		// 只更新面板规则的端口及归属，保留来源、启停状态和有效期。
		if legacy || row.Ports != port {
			row.Origin, row.Ports = panelPortOrigin, port
			changed = true
		}
	}
	if state.Enabled && (refresh || changed) {
		return m.applyFirewall(ctx, state, state.TrustedIP)
	}
	if !changed {
		return nil
	}
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	return write(m.firewallPath(), data, 0600)
}

// EnableInitialFirewall 为新面板安装放行当前面板和 SSH 管理端口。
func (m *Module) EnableInitialFirewall(ctx context.Context) error {
	ports, err := sshPorts(ctx)
	if err != nil {
		ports = []int{22}
	}
	if connection := strings.Fields(os.Getenv("SSH_CONNECTION")); len(connection) == 4 {
		if port, err := strconv.Atoi(connection[3]); err == nil {
			ports = append(ports, port)
		}
	}
	state := firewallState{Enabled: true, Rules: []Rule{}}
	m.seedManagementRules(&state, ports)
	return m.applyFirewall(ctx, state, "")
}

func normalizeWAFPeer(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if strings.Contains(s, "/") {
		pfx, err := netip.ParsePrefix(s)
		if err != nil {
			return "", localize.Error("error.invalid_ip_session")
		}
		return pfx.Masked().String(), nil
	}
	addr, err := netip.ParseAddr(s)
	if err != nil || addr.Zone() != "" {
		return "", localize.Error("error.ip_address_invalid")
	}
	return addr.Unmap().String(), nil
}

// BlockIPFromWAF 供 WAF 模块将高频攻击或永久黑名单 IP/网段下沉至系统防火墙。
func (m *Module) BlockIPFromWAF(ctx context.Context, ip, remark string, expiresAt *time.Time) error {
	peer, err := normalizeWAFPeer(ip)
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	state, err := m.readFirewall()
	if err != nil {
		return err
	}
	if state.TrustedIP != "" && state.TrustedIP == peer {
		return localize.Error("error.trusted_panel_ip_addresses_cannot_be_blocked")
	}
	now := time.Now().UTC()
	updated := false
	for i := range state.Rules {
		r := &state.Rules[i]
		if r.Origin == "waf" && r.Kind == "ip" && r.Peer == peer && r.Policy == "deny" {
			r.Enabled = true
			r.ExpiresAt = expiresAt
			if remark != "" {
				r.Remark = remark
			}
			updated = true
			break
		}
	}
	if !updated {
		if len(state.Rules) >= 1000 {
			return localize.Error("error.the_system_firewall_rules_have_been_capped")
		}
		state.Rules = append(state.Rules, Rule{
			ID:        store.ID(),
			Kind:      "ip",
			Protocol:  "both",
			Peer:      peer,
			Policy:    "deny",
			Direction: "in",
			Remark:    remark,
			Origin:    "waf",
			Enabled:   true,
			CreatedAt: now,
			ExpiresAt: expiresAt,
		})
	}
	if state.Enabled {
		return m.applyFirewall(ctx, state, state.TrustedIP)
	}
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	return write(m.firewallPath(), data, 0600)
}

// UnblockIPFromWAF 供 WAF 模块移除由 WAF 下沉的系统防火墙封禁规则。
func (m *Module) UnblockIPFromWAF(ctx context.Context, ip string) error {
	peer, err := normalizeWAFPeer(ip)
	if err != nil {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	state, err := m.readFirewall()
	if err != nil {
		return err
	}
	filtered := make([]Rule, 0, len(state.Rules))
	removed := false
	for _, r := range state.Rules {
		if r.Kind == "ip" && r.Peer == peer && r.Policy == "deny" && r.Origin == "waf" {
			removed = true
			continue
		}
		filtered = append(filtered, r)
	}
	if !removed {
		return nil
	}
	state.Rules = filtered
	if state.Enabled {
		return m.applyFirewall(ctx, state, state.TrustedIP)
	}
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	return write(m.firewallPath(), data, 0600)
}

// SyncWAFDenyIPs 使用独立的 nftables 表 inet ezpanel_waf 实施 WAF 永久 IP 黑名单封禁：
// 1. 独立于面板主防火墙开关，始终在内核层（input + forward 链）生效，兼容 host 与 Docker bridge 网络；
// 2. 自动豁免 lo、SSH 端口与面板端口，避免误封管理员自身；
// 3. 不写入 firewall.json，不在面板防火墙列表中展示。
func (m *Module) SyncWAFDenyIPs(ctx context.Context, entries []string) error {
	nft, err := executor.LookPath("nft")
	if err != nil {
		return nil
	}
	v4Set := make(map[string]struct{})
	v6Set := make(map[string]struct{})
	var v4List, v6List []string
	for _, raw := range entries {
		peer, err := normalizeWAFPeer(raw)
		if err != nil {
			continue
		}
		if strings.Contains(peer, ":") {
			if _, ok := v6Set[peer]; !ok {
				v6Set[peer] = struct{}{}
				v6List = append(v6List, peer)
			}
		} else {
			if _, ok := v4Set[peer]; !ok {
				v4Set[peer] = struct{}{}
				v4List = append(v4List, peer)
			}
		}
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if len(v4List) == 0 && len(v6List) == 0 {
		if _, e := run(ctx, nft, "list", "table", "inet", "ezpanel_waf"); e == nil {
			_, err = run(ctx, nft, "delete", "table", "inet", "ezpanel_waf")
			return err
		}
		return nil
	}

	ports, err := sshPorts(ctx)
	if err != nil || len(ports) == 0 {
		ports = []int{22}
	}
	if panelPort := m.cfg.Current().Port; panelPort > 0 {
		ports = append(ports, panelPort)
	}
	portSet := make(map[int]struct{}, len(ports))
	allowedPorts := make([]string, 0, len(ports))
	for _, p := range ports {
		if p > 0 && p <= 65535 {
			if _, ok := portSet[p]; !ok {
				portSet[p] = struct{}{}
				allowedPorts = append(allowedPorts, strconv.Itoa(p))
			}
		}
	}

	var b strings.Builder
	b.WriteString("add table inet ezpanel_waf\ndelete table inet ezpanel_waf\ntable inet ezpanel_waf {\n")
	if len(v4List) > 0 {
		fmt.Fprintf(&b, "  set deny_v4 { type ipv4_addr; flags interval; auto-merge; elements = { %s }; }\n", strings.Join(v4List, ", "))
	}
	if len(v6List) > 0 {
		fmt.Fprintf(&b, "  set deny_v6 { type ipv6_addr; flags interval; auto-merge; elements = { %s }; }\n", strings.Join(v6List, ", "))
	}
	b.WriteString("  chain input {\n    type filter hook input priority -10; policy accept;\n    iifname lo accept\n")
	if len(allowedPorts) > 0 {
		fmt.Fprintf(&b, "    tcp dport { %s } accept\n", strings.Join(allowedPorts, ", "))
	}
	if len(v4List) > 0 {
		b.WriteString("    ip saddr @deny_v4 drop\n")
	}
	if len(v6List) > 0 {
		b.WriteString("    ip6 saddr @deny_v6 drop\n")
	}
	b.WriteString("  }\n  chain forward {\n    type filter hook forward priority -10; policy accept;\n")
	if len(v4List) > 0 {
		b.WriteString("    ip saddr @deny_v4 drop\n")
	}
	if len(v6List) > 0 {
		b.WriteString("    ip6 saddr @deny_v6 drop\n")
	}
	b.WriteString("  }\n}\n")

	tmp, err := os.CreateTemp("", "ezpanel-waf-nft-")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	if _, err = tmp.WriteString(b.String()); err != nil {
		_ = tmp.Close()
		return err
	}
	if err = tmp.Close(); err != nil {
		return err
	}
	_, err = run(ctx, nft, "-f", tmpPath)
	return err
}

func ruleCoversPort(ports string, port int) bool {
	for part := range strings.SplitSeq(ports, ",") {
		start, end, hasRange := strings.Cut(part, "-")
		first, _ := strconv.Atoi(start)
		if hasRange {
			last, _ := strconv.Atoi(end)
			if first <= port && port <= last {
				return true
			}
		} else if first == port {
			return true
		}
	}
	return false
}

type firewallListener struct {
	Protocol string `json:"protocol"`
	Address  string `json:"address"`
	Command  string `json:"command"`
	Port     uint32 `json:"port"`
	PID      int32  `json:"pid"`
}

func (m *Module) firewall(c *gin.Context) {
	page, size, valid := response.Page(c, 100, 20)
	if !valid {
		return
	}
	kind := c.Query("kind")
	listenStatus, policy := c.Query("listen"), c.Query("policy")
	if kind == "port" && (!slices.Contains([]string{"", "listening", "unused", "unknown"}, listenStatus) ||
		!slices.Contains([]string{"", "allow", "deny"}, policy)) {
		response.FailEvent(c, response.Invalid, "api.invalid_firewall_port_filter")
		return
	}
	state, err := m.readFirewall()
	if err != nil {
		fail(c, err)
		return
	}
	_, available := executor.LookPath("nft")
	var (
		active     bool
		ports      []int
		listeners  []firewallListener
		listenErr  error
		ufwActive  bool
		fwldActive bool
		wg         sync.WaitGroup
	)
	if available == nil {
		wg.Add(1)
		go func() {
			defer wg.Done()
			tables, e := run(c.Request.Context(), "nft", "list", "tables")
			active = e == nil && strings.Contains(tables, "table inet ezpanel\n")
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		var pErr error
		ports, pErr = sshPorts(c.Request.Context())
		if pErr != nil {
			ports = []int{22}
		}
	}()
	wg.Add(1)
	go func() {
		defer wg.Done()
		commands := map[int32]string{}
		var connections []gnet.ConnectionStat
		connections, listenErr = gnet.ConnectionsWithContext(c.Request.Context(), "inet")
		if listenErr == nil {
			for _, row := range connections {
				if row.Status == "LISTEN" || row.Type == 2 {
					protocol := "tcp"
					if row.Type == 2 {
						protocol = "udp"
					}
					if _, known := commands[row.Pid]; !known {
						commands[row.Pid] = ""
						if p, e := process.NewProcessWithContext(c.Request.Context(), row.Pid); e == nil {
							commands[row.Pid], _ = p.CmdlineWithContext(c.Request.Context())
						}
					}
					listeners = append(listeners, firewallListener{Protocol: protocol, Port: row.Laddr.Port, Address: row.Laddr.IP, PID: row.Pid, Command: commands[row.Pid]})
				}
			}
		}
	}()
	if _, e := executor.LookPath("ufw"); e == nil {
		wg.Add(1)
		go func() {
			defer wg.Done()
			status, _ := run(c.Request.Context(), "ufw", "status")
			ufwActive = strings.Contains(status, "Status: active")
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		if result, _ := run(c.Request.Context(), "systemctl", "is-active", "firewalld.service"); strings.TrimSpace(result) == "active" {
			fwldActive = true
		}
	}()
	wg.Wait()

	if !state.Seeded {
		m.mu.Lock()
		if fresh, rerr := m.readFirewall(); rerr == nil && !fresh.Seeded {
			m.seedManagementRules(&fresh, ports)
			if b, merr := json.MarshalIndent(fresh, "", "  "); merr == nil {
				_ = write(m.firewallPath(), b, 0600)
			}
			state = fresh
		}
		m.mu.Unlock()
	}
	external := []string{}
	if ufwActive {
		external = append(external, "UFW")
	}
	if fwldActive {
		external = append(external, "firewalld")
	}
	visibleConfig := state
	visibleConfig.Rules = []Rule{}
	counts := map[string]int{}
	for _, r := range state.Rules {
		if r.Origin != "waf" {
			visibleConfig.Rules = append(visibleConfig.Rules, r)
			counts[r.Kind]++
		}
	}
	visibleState := visibleConfig
	total := len(visibleState.Rules)
	if response.PageRequested(c) {
		keyword := strings.ToLower(strings.TrimSpace(c.Query("keyword")))
		countries, origins := c.QueryArray("country"), c.QueryArray("origin")
		matching := []Rule{}
		for _, r := range visibleState.Rules {
			if kind != "" && r.Kind != kind {
				continue
			}
			if kind == "port" {
				if policy != "" && r.Policy != policy {
					continue
				}
				if listenStatus != "" {
					status := "unknown"
					if listenErr == nil {
						status = "unused"
						if slices.ContainsFunc(listeners, func(listener firewallListener) bool {
							return (r.Protocol == "both" || listener.Protocol == r.Protocol) &&
								(r.Ports == "all" || ruleCoversPort(r.Ports, int(listener.Port)))
						}) {
							status = "listening"
						}
					}
					if status != listenStatus {
						continue
					}
				}
			}
			text := strings.ToLower(strings.Join([]string{r.Ports, r.Peer, r.Country, r.Remark, r.TargetIP, r.Origin}, " "))
			origin := r.Origin
			if strings.HasPrefix(origin, "database:") {
				origin = "database:"
			}
			if (keyword == "" || strings.Contains(text, keyword)) &&
				(len(origins) == 0 || slices.Contains(origins, origin)) &&
				(len(countries) == 0 || r.Kind == "region" && slices.ContainsFunc(strings.Split(r.Country, ","), func(code string) bool { return slices.Contains(countries, strings.ToLower(strings.TrimSpace(code))) })) {
				matching = append(matching, r)
			}
		}
		slices.Reverse(matching)
		slices.SortStableFunc(matching, func(a, b Rule) int { return b.CreatedAt.Compare(a.CreatedAt) })
		total = len(matching)
		visibleState.Rules = response.PageSlice(matching, page, size)
		visibleConfig.Rules = []Rule{}
	}
	locale := localize.FromRequest(c.Request)
	display := m.firewallRows(visibleState, listeners)
	visibleDisplay := display[:0]
	for _, r := range display {
		if r.Origin == "waf" {
			continue
		}
		if r.Kind == "ip" {
			var locations []string
			seen := map[string]bool{}
			for _, peer := range strings.Fields(r.Peer) {
				if prefix, err := netip.ParsePrefix(peer); err == nil && prefix.IsSingleIP() {
					peer = prefix.Addr().String()
				}
				if location := geoip.LocationFor(peer, locale); location != "" && !seen[location] {
					seen[location] = true
					locations = append(locations, location)
				}
			}
			sep := "、"
			if locale == localize.English {
				sep = ", "
			}
			r.Location = strings.Join(locations, sep)
		}
		visibleDisplay = append(visibleDisplay, r)
	}
	response.OK(c, gin.H{"rules": visibleDisplay, "total": total, "counts": counts, "inventoryNotice": "", "config": visibleConfig, "active": active, "available": available == nil, "panelPort": m.cfg.Current().Port, "sshPorts": ports, "listeners": listeners, "listenersKnown": listenErr == nil, "externalFirewalls": external})
}
func validateRule(row *Rule) error {
	if len(row.Remark) > 500 {
		return localize.Error("error.remarks_cannot_exceed_500_bytes")
	}
	if row.Kind != "port" && row.Kind != "ip" && row.Kind != "forward" && row.Kind != "region" {
		return localize.Error("error.rule_type_invalid")
	}
	if row.Kind == "region" {
		row.Direction = "both"
		row.Peer = "any"
		row.Protocol = "both"
	}
	if row.Direction != "in" && row.Direction != "out" && row.Direction != "both" {
		return localize.Error("error.it_has_to_be_in_or_out")
	}
	if row.Policy != "allow" && row.Policy != "deny" {
		return localize.Error("error.the_strategy_must_be_released_or_rejected")
	}
	if row.Enabled && row.ExpiresAt != nil && !row.ExpiresAt.After(time.Now()) {
		return localize.Error("error.expiry_must_be_later_than_current_time")
	}
	if row.Peer == "" || row.Peer == "any" {
		row.Peer = "any"
	} else {
		values := strings.Fields(row.Peer)
		if len(values) == 0 {
			return localize.Error("error.1_to_100_ip_or_web_segments")
		}
		normalized := []string{}
		seen := map[string]bool{}
		for _, value := range values {
			var prefix netip.Prefix
			if ip, e := netip.ParseAddr(value); e == nil {
				prefix = netip.PrefixFrom(ip, ip.BitLen())
			} else {
				var err error
				prefix, err = netip.ParsePrefix(value)
				if err != nil {
					return localize.Error("error.invalid_ip_or_web_section", fmt.Sprintf("%s", value))
				}
			}
			value = prefix.Masked().String()
			if !seen[value] {
				normalized = append(normalized, value)
				seen[value] = true
			}
		}
		if len(normalized) > 100 {
			return localize.Error("error.1_to_100_ip_or_web_segments")
		}
		row.Peer = strings.Join(normalized, "\n")
	}
	if row.Kind == "ip" && row.Peer == "any" {
		return localize.Error("error.ip_rules_must_specify_ip_or_web")
	}
	if row.Kind == "region" {
		codes := strings.Split(strings.ToLower(row.Country), ",")
		if len(codes) < 1 || len(codes) > 250 {
			return localize.Error("error.please_select_a_valid_country_area")
		}
		selected := []string{}
		seen := map[string]bool{}
		for _, code := range codes {
			code = strings.TrimSpace(code)
			if !countryCodePattern.MatchString(code) {
				return localize.Error("error.country_area_code_invalid")
			}
			if !seen[code] {
				selected = append(selected, code)
				seen[code] = true
			}
		}
		row.Country = strings.Join(selected, ",")
		if row.Ports == "" || row.Ports == "all" {
			row.Ports = "all"
			return nil
		}
	}
	if row.Kind == "ip" {
		return nil
	}
	if row.Protocol != "tcp" && row.Protocol != "udp" && row.Protocol != "both" {
		return localize.Error("error.agreements_must_be_tcp_udp_or_tcp")
	}
	parts := strings.Split(strings.ReplaceAll(row.Ports, ":", "-"), ",")
	if len(parts) > 32 {
		return localize.Error("error.up_to_32_sets_of_ports_per")
	}
	for i, part := range parts {
		ends := strings.Split(strings.TrimSpace(part), "-")
		if len(ends) > 2 {
			return localize.Error("error.port_format_invalid")
		}
		start, last := 0, 0
		for j, end := range ends {
			n, err := strconv.Atoi(end)
			if err != nil || n < 1 || n > 65535 {
				return localize.Error("error.port_must_be_between_1_and_65535")
			}
			if j == 0 {
				start = n
			}
			last = n
			ends[j] = strconv.Itoa(n)
		}
		if last < start {
			return localize.Error("error.port_range_order_invalid")
		}
		parts[i] = strings.Join(ends, "-")
	}
	row.Ports = strings.Join(parts, ",")
	if row.Kind == "forward" {
		if len(parts) != 1 || strings.Contains(row.Ports, "-") {
			return localize.Error("error.port_forwarding_only_supports_a_single_source")
		}
		if strings.TrimSpace(row.TargetIP) == "" {
			row.TargetIP = "127.0.0.1"
		}
		ip, err := netip.ParseAddr(row.TargetIP)
		if err != nil || ip.IsUnspecified() || ip.IsMulticast() || ip.IsLoopback() && row.TargetIP != "127.0.0.1" {
			return localize.Error("error.the_target_for_forwarding_must_be_valid")
		}
		if row.Peer != "any" {
			for _, peer := range strings.Fields(row.Peer) {
				prefix, _ := netip.ParsePrefix(peer)
				if prefix.Addr().Is6() != ip.Is6() {
					return localize.Error("error.forward_source_and_target_ip_must_use")
				}
			}
		}
		row.TargetIP = ip.String()
		if row.TargetPort < 1 || row.TargetPort > 65535 {
			return localize.Error("error.target_port_is_invalid")
		}
		row.Direction = "in"
		row.Policy = "allow"
	}
	return nil
}
func firewallRuleSummary(r Rule) string {
	act := r.Policy
	switch strings.ToLower(act) {
	case "accept", "allow":
		act = "放行"
	case "drop", "reject", "deny":
		act = "拒绝"
	}
	switch r.Kind {
	case "port":
		proto := strings.ToUpper(r.Protocol)
		if proto == "" {
			proto = "TCP"
		}
		if r.Peer != "" && r.Peer != "0.0.0.0/0" && r.Peer != "::/0" {
			return fmt.Sprintf("%s %s %s (%s)", act, proto, r.Ports, r.Peer)
		}
		return fmt.Sprintf("%s %s %s", act, proto, r.Ports)
	case "ip":
		return fmt.Sprintf("%s IP %s", act, r.Peer)
	case "region":
		return fmt.Sprintf("%s 地区 %s", act, strings.ToUpper(r.Country))
	case "forward":
		return fmt.Sprintf("端口转发 %s → %s:%d", r.Ports, r.TargetIP, r.TargetPort)
	default:
		if r.Remark != "" {
			return r.Remark
		}
		return strings.TrimSpace(fmt.Sprintf("%s %s %s", act, r.Ports, r.Peer))
	}
}

func (m *Module) saveRule(c *gin.Context) {
	var row Rule
	if !response.Bind(c, &row) {
		return
	}
	row.Country = strings.ToLower(row.Country)
	row.ReplicationPeers = ""
	c.Set("panel.auditName", firewallRuleSummary(row))
	if err := validateRule(&row); err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	state, err := m.readFirewall()
	if err != nil {
		fail(c, err)
		return
	}
	id := c.Param("id")
	if id == "" {
		if len(state.Rules) >= 1000 {
			response.FailEvent(c, response.Invalid, "api.up_to_1_000_rules")
			return
		}
		row.ID = store.ID()
		row.CreatedAt = time.Now().UTC()
		row.Origin = "manual"
		state.Rules = append(state.Rules, row)
	} else {
		found := false
		for i, old := range state.Rules {
			if old.ID == id {
				row.ID = id
				row.CreatedAt = old.CreatedAt
				row.Origin = old.Origin
				state.Rules[i] = row
				found = true
				break
			}
		}
		if !found {
			response.FailEvent(c, response.NotFound, "api.rules_do_not_exist")
			return
		}
	}
	if row.Kind == "region" {
		for _, code := range strings.Split(row.Country, ",") {
			if err = m.cacheCountry(c.Request.Context(), code); err != nil {
				fail(c, err)
				return
			}
		}
	}
	if err = m.applyFirewall(c.Request.Context(), state, m.auth.ClientIP(c)); err != nil {
		fail(c, err)
		return
	}
	response.OK(c, gin.H{"saved": true})
}
func (m *Module) deleteRule(c *gin.Context) {
	m.mu.Lock()
	defer m.mu.Unlock()
	state, err := m.readFirewall()
	if err != nil {
		fail(c, err)
		return
	}
	found := false
	rows := []Rule{}
	for _, row := range state.Rules {
		if row.ID == c.Param("id") {
			found = true
			c.Set("panel.auditName", firewallRuleSummary(row))
		} else {
			rows = append(rows, row)
		}
	}
	if !found {
		response.FailEvent(c, response.NotFound, "api.rules_do_not_exist")
		return
	}
	state.Rules = rows
	if err = m.applyFirewall(c.Request.Context(), state, m.auth.ClientIP(c)); err != nil {
		fail(c, err)
		return
	}
	response.OK(c, gin.H{"deleted": true})
}
func (m *Module) firewallSettings(c *gin.Context) {
	var in struct {
		Enabled        bool `json:"enabled"`
		BlockPing      bool `json:"blockPing"`
		ScanProtection bool `json:"scanProtection"`
	}
	if !response.Bind(c, &in) {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	state, err := m.readFirewall()
	if err != nil {
		fail(c, err)
		return
	}
	if in.Enabled && !state.Seeded {
		ports, perr := sshPorts(c.Request.Context())
		if perr != nil {
			ports = []int{22}
		}
		m.seedManagementRules(&state, ports)
	}
	state.Enabled = in.Enabled
	state.BlockPing = in.BlockPing
	state.ScanProtection = in.ScanProtection
	if err = m.applyFirewall(c.Request.Context(), state, m.auth.ClientIP(c)); err != nil {
		fail(c, err)
		return
	}
	response.OK(c, gin.H{"saved": true})
}
func (m *Module) importRules(c *gin.Context) {
	var in struct {
		Kind  string `json:"kind"`
		Rules []Rule `json:"rules"`
	}
	if !response.Bind(c, &in) {
		return
	}
	if len(in.Rules) == 0 || len(in.Rules) > 1000 {
		response.FailEvent(c, response.Invalid, "api.import_requires_1_to_1_000_rules")
		return
	}
	for i := range in.Rules {
		row := &in.Rules[i]
		if row.Kind != in.Kind {
			response.FailEvent(c, response.Invalid, "api.only_the_rules_of_the_current_page")
			return
		}
		row.Country = strings.ToLower(row.Country)
		if err := validateRule(row); err != nil {
			response.FailEvent(c, response.Invalid, "api.i_don_t_think_so_article", fmt.Sprintf("%d", i+1), fmt.Sprintf("%s", err.Error()))
			return
		}
		row.ID = store.ID()
		row.CreatedAt = time.Now().UTC()
		row.Origin = "imported"
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	state, err := m.readFirewall()
	if err != nil {
		fail(c, err)
		return
	}
	if len(state.Rules)+len(in.Rules) > 1000 {
		response.FailEvent(c, response.Invalid, "api.more_than_1_000_rules_after_import")
		return
	}
	for _, row := range in.Rules {
		if row.Kind == "region" {
			for _, code := range strings.Split(row.Country, ",") {
				if err = m.cacheCountry(c.Request.Context(), code); err != nil {
					fail(c, err)
					return
				}
			}
		}
	}
	state.Rules = append(state.Rules, in.Rules...)
	if err = m.applyFirewall(c.Request.Context(), state, m.auth.ClientIP(c)); err != nil {
		fail(c, err)
		return
	}
	response.OK(c, gin.H{"count": len(in.Rules)})
}

func (m *Module) batchRules(c *gin.Context) {
	var in struct {
		IDs    []string `json:"ids"`
		Action string   `json:"action"`
	}
	if !response.Bind(c, &in) {
		return
	}
	if len(in.IDs) < 1 || len(in.IDs) > 1000 || (in.Action != "delete" && in.Action != "enable" && in.Action != "disable") {
		response.FailEvent(c, response.Invalid, "api.batch_arguments_invalid")
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	state, err := m.readFirewall()
	if err != nil {
		fail(c, err)
		return
	}
	ids := map[string]bool{}
	for _, id := range in.IDs {
		ids[id] = true
	}
	count := 0
	rows := []Rule{}
	for _, row := range state.Rules {
		if !ids[row.ID] {
			rows = append(rows, row)
			continue
		}
		count++
		if in.Action == "delete" {
			continue
		}
		if in.Action == "enable" && row.ExpiresAt != nil && !row.ExpiresAt.After(time.Now()) {
			response.FailEvent(c, response.Invalid, "api.the_selection_rule_has_expired_please_change")
			return
		}
		row.Enabled = in.Action == "enable"
		rows = append(rows, row)
	}
	if count != len(ids) {
		response.FailEvent(c, response.NotFound, "api.some_rules_no_longer_exist_please_refresh")
		return
	}
	state.Rules = rows
	if err = m.applyFirewall(c.Request.Context(), state, m.auth.ClientIP(c)); err != nil {
		fail(c, err)
		return
	}
	response.OK(c, gin.H{"count": count})
}

func (m *Module) updateIPPools(c *gin.Context) {
	m.mu.Lock()
	defer m.mu.Unlock()
	state, err := m.readFirewall()
	if err != nil {
		fail(c, err)
		return
	}
	codes := map[string]bool{}
	for _, row := range state.Rules {
		if row.Kind == "region" {
			for _, code := range strings.Split(row.Country, ",") {
				codes[code] = true
			}
		}
	}
	if len(codes) == 0 {
		response.OK(c, gin.H{"count": 0})
		return
	}
	previous := map[string][]byte{}
	for code := range codes {
		data, e := os.ReadFile(m.countryPath(code))
		if e != nil && !os.IsNotExist(e) {
			fail(c, e)
			return
		}
		previous[code] = data
	}
	restore := func() {
		for code, data := range previous {
			if data == nil {
				_ = os.Remove(m.countryPath(code))
			} else {
				_ = write(m.countryPath(code), data, 0600)
			}
		}
	}
	for code := range codes {
		if err = m.cacheCountry(c.Request.Context(), code, true); err != nil {
			restore()
			fail(c, err)
			return
		}
	}
	if state.Enabled {
		if err = m.applyFirewall(c.Request.Context(), state, m.auth.ClientIP(c)); err != nil {
			restore()
			fail(c, err)
			return
		}
	}
	response.OK(c, gin.H{"count": len(codes)})
}

func (m *Module) seedManagementRules(state *firewallState, ssh []int) {
	now := time.Now().UTC()
	addIfMissing := func(port int, remark, origin string) {
		if port < 1 || port > 65535 {
			return
		}
		for _, row := range state.Rules {
			if row.Kind == "port" && row.Direction == "in" && (row.Protocol == "tcp" || row.Protocol == "both") && ruleCoversPort(row.Ports, port) {
				return
			}
		}
		state.Rules = append(state.Rules, Rule{
			ID:        store.ID(),
			Kind:      "port",
			Protocol:  "tcp",
			Ports:     strconv.Itoa(port),
			Peer:      "any",
			Policy:    "allow",
			Direction: "in",
			Remark:    remark,
			Origin:    origin,
			Enabled:   true,
			CreatedAt: now,
		})
	}
	seen := map[int]bool{}
	for _, port := range ssh {
		if !seen[port] {
			addIfMissing(port, "SSH管理端口", "system")
			seen[port] = true
		}
	}
	addIfMissing(m.cfg.Current().Port, panelPortRemark, panelPortOrigin)
	state.Seeded = true
}

// SyncMCPPort 只同步 MCP 自己创建的规则。port 为 0 时移除该规则。
func (m *Module) SyncMCPPort(ctx context.Context, port int) error {
	return m.syncServicePort(ctx, "mcp", "MCP 服务端口", port)
}

func (m *Module) SyncWebDAVPort(ctx context.Context, id string, port int) error {
	return m.syncServicePort(ctx, "webdav:"+id, "WebDAV 服务端口", port)
}

func (m *Module) SyncProjectPort(ctx context.Context, id string, port int) error {
	return m.syncServicePort(ctx, "project:"+id, "项目服务端口", port)
}

func (m *Module) syncServicePort(ctx context.Context, origin, remark string, port int) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	state, err := m.readFirewall()
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	var managed Rule
	rules := make([]Rule, 0, len(state.Rules)+1)
	covered := false
	for _, row := range state.Rules {
		if row.Origin == origin {
			managed = row
			continue
		}
		rules = append(rules, row)
		if port == 0 || row.Kind != "port" || !row.Enabled || row.Direction == "out" || row.Protocol == "udp" ||
			(row.ExpiresAt != nil && !row.ExpiresAt.After(now)) || !ruleCoversPort(row.Ports, port) {
			continue
		}
		if state.Enabled && row.Policy == "deny" && row.Peer == "any" {
			return localize.Error("error.system_firewall_rejected_tcp_change_the_corresponding", fmt.Sprintf("%d", port))
		}
		// 已有放行时沿用其来源范围，避免新增更宽的规则。
		if row.Policy == "allow" &&
			!(strings.HasPrefix(origin, "webdav:") && strings.HasPrefix(row.Origin, "webdav:")) &&
			!(strings.HasPrefix(origin, "project:") && strings.HasPrefix(row.Origin, "project:")) {
			covered = true
		}
	}
	if port != 0 && !covered {
		if len(rules) >= 1000 {
			return localize.Error("error.the_system_firewall_has_reached_1_000_2")
		}
		if managed.ID == "" {
			managed = Rule{ID: store.ID(), Kind: "port", Protocol: "tcp", Peer: "any", Policy: "allow", Direction: "in",
				Remark: remark, Origin: origin, CreatedAt: now, Enabled: true}
		}
		managed.Ports = strconv.Itoa(port)
		rules = append(rules, managed)
	}
	if slices.Equal(state.Rules, rules) {
		return nil
	}
	state.Rules = rules
	if state.Enabled {
		return m.applyFirewall(ctx, state, state.TrustedIP)
	}
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	return write(m.firewallPath(), data, 0600)
}

var errRedisWhitelistRequired = errors.New("Redis 已启用远程访问，请先在防火墙中为现有客户端设置来源白名单，再添加复制节点")

// SyncDatabasePort 在数据库实例切换“允许远程访问”或变更端口/删除时自动联动防火墙规则。
func (m *Module) SyncDatabasePort(ctx context.Context, app, instance string, port int, enabled bool, peers string, alreadyRemote bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	state, err := m.readFirewall()
	if err != nil {
		return err
	}
	if peers != "" && !state.Enabled {
		return errors.New("请先启用面板防火墙，再应用数据库来源白名单")
	}
	if !state.Seeded {
		ssh, serr := sshPorts(ctx)
		if serr != nil {
			ssh = []int{22}
		}
		m.seedManagementRules(&state, ssh)
	}
	if app == "memcached" && enabled {
		return localize.Error("error.memcached_only_supports_access_to_this_machine")
	}
	origin := "database:" + app + ":" + instance
	label := strings.ToUpper(app)
	switch app {
	case "mysql":
		label = "MySQL"
	case "postgresql":
		label = "PostgreSQL"
	case "mongodb":
		label = "MongoDB"
	case "redis":
		label = "Redis"
	case "memcached":
		label = "Memcached"
	}
	remark := label + " (" + instance + ") 远程访问"

	found := false
	previousPeers := ""
	nextRules := make([]Rule, 0, len(state.Rules)+1)
	for _, row := range state.Rules {
		if row.Origin != origin {
			nextRules = append(nextRules, row)
			continue
		}
		found = true
		if !enabled {
			// 关闭远程访问或删除实例时，自动移除对应的端口放行规则
			continue
		}
		if port > 0 {
			row.Ports = strconv.Itoa(port)
		}
		if peers != "" {
			previousPeers = row.Peer
			if row.Kind != "port" || row.Policy != "allow" || row.Direction != "in" ||
				(row.Protocol != "tcp" && row.Protocol != "both") {
				return errRedisWhitelistRequired
			}
			if alreadyRemote && (row.Peer == "" || row.Peer == "any" || !row.Enabled) {
				return errRedisWhitelistRequired
			}
			if row.Peer == "" || row.Peer == "any" {
				row.Peer = peers
			} else {
				row.Peer += "\n" + peers
			}
		}
		row.Enabled = enabled
		if row.Remark == "" {
			row.Remark = remark
		}
		nextRules = append(nextRules, row)
	}
	if !found && enabled && port > 0 {
		if peers != "" && alreadyRemote {
			return errRedisWhitelistRequired
		}
		peer := peers
		if peer == "" {
			peer = "any"
		}
		nextRules = append(nextRules, Rule{
			ID:        store.ID(),
			Kind:      "port",
			Protocol:  "tcp",
			Ports:     strconv.Itoa(port),
			Peer:      peer,
			Policy:    "allow",
			Direction: "in",
			Remark:    remark,
			Origin:    origin,
			Enabled:   true,
			CreatedAt: time.Now().UTC(),
		})
	}
	if peers != "" {
		for i := range nextRules {
			if nextRules[i].Origin == origin {
				row := &nextRules[i]
				if err := validateRule(row); err != nil {
					return err
				}
				owned := strings.Fields(row.ReplicationPeers)
				existing := strings.Fields(previousPeers)
				for _, peer := range strings.Fields(row.Peer) {
					if !slices.Contains(existing, peer) {
						owned = append(owned, peer)
					}
				}
				row.ReplicationPeers = strings.Join(owned, "\n")
			}
		}
	}
	if slices.Equal(state.Rules, nextRules) {
		return nil
	}
	state.Rules = nextRules
	if state.Enabled {
		return m.applyFirewall(ctx, state, state.TrustedIP)
	}
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	return write(m.firewallPath(), data, 0600)
}

// RedisReplicationAllowlist 读取该实例由面板管理的入站来源。
func (m *Module) RedisReplicationAllowlist(instance string) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	state, err := m.readFirewall()
	if err != nil {
		return nil, err
	}
	peers := []string{}
	for _, row := range state.Rules {
		if row.Origin == "database:redis:"+instance && row.Enabled && row.Kind == "port" && row.Policy == "allow" && row.Direction == "in" {
			peers = append(peers, strings.Fields(row.Peer)...)
		}
	}
	slices.Sort(peers)
	return slices.Compact(peers), nil
}

// 只撤销编排添加的来源，用户原先配置的白名单仍由用户管理。
func (m *Module) RemoveRedisReplicationPeers(ctx context.Context, instance, peers string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	state, err := m.readFirewall()
	if err != nil {
		return err
	}
	remove := map[string]bool{}
	for _, raw := range strings.Fields(peers) {
		ip, err := netip.ParseAddr(raw)
		if err != nil {
			return err
		}
		remove[netip.PrefixFrom(ip, ip.BitLen()).String()] = true
	}
	origin := "database:redis:" + instance
	for i, row := range state.Rules {
		if row.Origin != origin || row.ReplicationPeers == "" {
			continue
		}
		owned := strings.Fields(row.ReplicationPeers)
		remaining := slices.DeleteFunc(strings.Fields(row.Peer), func(peer string) bool {
			return remove[peer] && slices.Contains(owned, peer)
		})
		if len(remaining) == 0 {
			state.Rules = slices.Delete(state.Rules, i, i+1)
		} else {
			row.Peer = strings.Join(remaining, "\n")
			row.ReplicationPeers = strings.Join(slices.DeleteFunc(owned, func(peer string) bool { return remove[peer] }), "\n")
			state.Rules[i] = row
		}
		if state.Enabled {
			return m.applyFirewall(ctx, state, state.TrustedIP)
		}
		data, err := json.MarshalIndent(state, "", "  ")
		if err != nil {
			return err
		}
		return write(m.firewallPath(), data, 0600)
	}
	return nil
}
