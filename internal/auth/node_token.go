package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"ezpanel/internal/localize"
	"ezpanel/internal/store"
	"gorm.io/gorm"
)

const (
	NodeTokenPrefix            = "eznode_"
	NodeAgentSettingKey        = "panel.node_agent"
	NodeProxyRoleHeader        = "X-Panel-Proxy-Role"
	NodeProxyPermissionsHeader = "X-Panel-Proxy-Permissions"
	NodeProxyUserHeader        = "X-Panel-Proxy-User"
	NodeProxyUserIDHeader      = "X-Panel-Proxy-User-Id"
)

func applyNodeProxyCaller(session Session, hdr http.Header) Session {
	if !session.IsNodeProxy || hdr == nil {
		return session
	}
	role := strings.ToLower(strings.TrimSpace(hdr.Get(NodeProxyRoleHeader)))
	if role == "" || role == "admin" {
		return session
	}
	session.User.Role = "user"
	session.User.IsSystem = false
	perms, err := normalizePermissions(hdr.Get(NodeProxyPermissionsHeader))
	if err != nil || perms == "*" {
		perms = ""
	}
	session.User.Permissions = perms
	if uname := strings.TrimSpace(hdr.Get(NodeProxyUserHeader)); usernamePattern.MatchString(uname) {
		session.User.Username = uname
	}
	uidRaw := strings.TrimSpace(hdr.Get(NodeProxyUserIDHeader))
	if uid, err := strconv.ParseUint(uidRaw, 10, 64); err == nil && uid > 0 {
		session.ProxyUserKey = "proxy:" + strconv.FormatUint(uid, 10)
	} else if session.User.Username != "" {
		session.ProxyUserKey = "proxy:" + session.User.Username
	} else {
		session.ProxyUserKey = "proxy:user"
	}
	return session
}

type NodeAgentConfig struct {
	Enabled     bool       `json:"enabled"`
	TokenPrefix string     `json:"tokenPrefix"`
	TokenHash   string     `json:"tokenHash"`
	CreatedAt   *time.Time `json:"createdAt"`
	LastUsedAt  *time.Time `json:"lastUsedAt"`
	AllowedIPs  string     `json:"allowedIPs"`
}

func HashToken(raw string) string { return tokenHash(raw) }

func GenerateNodeToken() (string, error) {
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return NodeTokenPrefix + hex.EncodeToString(raw[:]), nil
}

func ParseAllowedIPs(raw string) ([]*net.IPNet, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	fields := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == '\n' || r == '\r' || r == ';' || r == ' ' || r == '\t'
	})
	nets := make([]*net.IPNet, 0, len(fields))
	for _, entry := range fields {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		if ip := net.ParseIP(entry); ip != nil {
			bits := 128
			if ip.To4() != nil {
				bits = 32
			}
			nets = append(nets, &net.IPNet{IP: ip, Mask: net.CIDRMask(bits, bits)})
			continue
		}
		_, cidr, err := net.ParseCIDR(entry)
		if err != nil {
			return nil, localize.Error("error.node_allowed_ips_invalid")
		}
		nets = append(nets, cidr)
	}
	return nets, nil
}

func NormalizeAllowedIPs(raw string) (string, error) {
	nets, err := ParseAllowedIPs(raw)
	if err != nil {
		return "", err
	}
	if len(nets) == 0 {
		return "", nil
	}
	parts := make([]string, 0, len(nets))
	for _, n := range nets {
		ones, bits := n.Mask.Size()
		if ones == bits {
			parts = append(parts, n.IP.String())
		} else {
			parts = append(parts, n.String())
		}
	}
	return strings.Join(parts, ", "), nil
}

func matchAllowedIP(allowedRaw, clientIP string) bool {
	nets, err := ParseAllowedIPs(allowedRaw)
	if err != nil {
		return false
	}
	if len(nets) == 0 {
		return true
	}
	ip := net.ParseIP(strings.TrimSpace(clientIP))
	if ip == nil {
		return false
	}
	for _, n := range nets {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

func (s *Service) LoadNodeAgentConfig() (NodeAgentConfig, error) {
	if s.db == nil {
		return NodeAgentConfig{}, nil
	}
	var row store.Setting
	err := s.db.Take(&row, "key = ?", NodeAgentSettingKey).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return NodeAgentConfig{}, nil
	}
	if err != nil {
		return NodeAgentConfig{}, err
	}
	if strings.TrimSpace(row.Value) == "" {
		return NodeAgentConfig{}, nil
	}
	var cfg NodeAgentConfig
	if err := json.Unmarshal([]byte(row.Value), &cfg); err != nil {
		return NodeAgentConfig{}, err
	}
	return cfg, nil
}

func (s *Service) SaveNodeAgentConfig(cfg NodeAgentConfig) error {
	if s.db == nil {
		return localize.Error("error.database_not_initialized")
	}
	data, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	return s.db.Save(&store.Setting{Key: NodeAgentSettingKey, Value: string(data)}).Error
}

func (s *Service) CheckNodeToken(raw, clientIP string) (Session, error) {
	if s.db == nil || !strings.HasPrefix(raw, NodeTokenPrefix) || len(raw) != len(NodeTokenPrefix)+64 {
		return Session{}, ErrCredentials
	}
	cfg, err := s.LoadNodeAgentConfig()
	if err != nil || !cfg.Enabled || cfg.TokenHash == "" {
		return Session{}, ErrCredentials
	}
	if !hmac.Equal([]byte(tokenHash(raw)), []byte(cfg.TokenHash)) {
		return Session{}, ErrCredentials
	}
	if !matchAllowedIP(cfg.AllowedIPs, clientIP) {
		return Session{}, ErrCredentials
	}
	var u store.User
	if err := s.db.Where("is_system = ? AND disabled = ?", true, false).Order("id ASC").First(&u).Error; err != nil {
		if err := s.db.Where("role = ? AND disabled = ?", "admin", false).Order("id ASC").First(&u).Error; err != nil {
			return Session{}, ErrCredentials
		}
	}
	now := s.now().UTC()
	if cfg.LastUsedAt == nil || now.Sub(*cfg.LastUsedAt) >= time.Minute {
		s.nodeAgentMu.Lock()
		if latest, err := s.LoadNodeAgentConfig(); err == nil && latest.Enabled && hmac.Equal([]byte(tokenHash(raw)), []byte(latest.TokenHash)) {
			if latest.LastUsedAt == nil || now.Sub(*latest.LastUsedAt) >= time.Minute {
				latest.LastUsedAt = &now
				_ = s.SaveNodeAgentConfig(latest)
			}
		}
		s.nodeAgentMu.Unlock()
	}
	return Session{
		User:        u,
		Token:       raw,
		ExpiresAt:   now.Add(24 * time.Hour),
		IsNodeProxy: true,
		ClientIP:    clientIP,
	}, nil
}
