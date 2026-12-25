package node

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"ezpanel/internal/auth"
	"ezpanel/internal/config"
	"ezpanel/internal/localize"
	"ezpanel/internal/response"
	"ezpanel/internal/store"
	"ezpanel/internal/version"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const (
	localNodeID        = "local"
	probeConcurrency   = 6
	probeTimeout       = 10 * time.Second
	statusOnline       = "online"
	statusOffline      = "offline"
	statusAuthError    = "auth_error"
	statusUnknown      = "unknown"
)

var validEnvTags = map[string]bool{
	"prod":    true,
	"staging": true,
	"dev":     true,
	"custom":  true,
}

type nodeDTO struct {
	ID              string     `json:"id"`
	Name            string     `json:"name"`
	GroupID         string     `json:"groupId"`
	EnvTag          string     `json:"envTag"`
	Endpoint        string     `json:"endpoint"`
	TLSMode         string     `json:"tlsMode"`
	CertFingerprint string     `json:"certFingerprint"`
	Remark          string     `json:"remark"`
	Pinned          bool       `json:"pinned"`
	Provider        string     `json:"provider"`
	Region          string     `json:"region"`
	ExpiresAt       *time.Time `json:"expiresAt"`
	SortOrder       int        `json:"sortOrder"`
	IsLocal         bool       `json:"isLocal,omitempty"`
	HasToken        bool       `json:"hasToken"`
	LastStatus      string     `json:"lastStatus"`
	LastVersion     string     `json:"lastVersion"`
	LastOS          string     `json:"lastOS"`
	LastLatencyMs   int64      `json:"lastLatencyMs"`
	LastError       string     `json:"lastError"`
	LastSeenAt      *time.Time       `json:"lastSeenAt"`
	Summary         *SummarySnapshot `json:"summary,omitempty"`
	CreatedAt       time.Time        `json:"createdAt"`
	UpdatedAt       time.Time        `json:"updatedAt"`
}

type probeResult struct {
	ID         string           `json:"id"`
	Status     string           `json:"status"`
	LatencyMs  int64            `json:"latencyMs"`
	Version    string           `json:"version"`
	OS         string           `json:"os"`
	Error      string           `json:"error,omitempty"`
	LastSeenAt *time.Time       `json:"lastSeenAt,omitempty"`
	Summary    *SummarySnapshot `json:"summary,omitempty"`
}

func toNodeDTO(n Node) nodeDTO {
	return nodeDTO{
		ID:              n.ID,
		Name:            n.Name,
		GroupID:         n.GroupID,
		EnvTag:          n.EnvTag,
		Endpoint:        n.Endpoint,
		TLSMode:         n.TLSMode,
		CertFingerprint: n.CertFingerprint,
		Remark:          n.Remark,
		Pinned:          n.Pinned,
		Provider:        n.Provider,
		Region:          n.Region,
		ExpiresAt:       n.ExpiresAt,
		SortOrder:       n.SortOrder,
		HasToken:        n.TokenEnc != "",
		LastStatus:      n.LastStatus,
		LastVersion:     n.LastVersion,
		LastOS:          n.LastOS,
		LastLatencyMs:   n.LastLatencyMs,
		LastError:       n.LastError,
		LastSeenAt:      n.LastSeenAt,
		CreatedAt:       n.CreatedAt,
		UpdatedAt:       n.UpdatedAt,
	}
}

func (m *Module) localNodeDTO(c *gin.Context) nodeDTO {
	cfg := m.cfg.Current()
	endpoint := ""
	if origin := m.auth.RequestOrigin(c); origin != nil {
		endpoint = origin.String()
	}
	snap := m.collectLocalSummary(c.Request.Context())
	now := time.Now().UTC()
	return nodeDTO{
		ID:          localNodeID,
		Name:        m.suggestedNodeName(),
		GroupID:     "",
		EnvTag:      "local",
		Endpoint:    endpoint,
		TLSMode:     TLSModeSystem,
		IsLocal:     true,
		HasToken:    true,
		Pinned:      true,
		LastStatus:  statusOnline,
		LastVersion: snap.PanelVersion,
		LastOS:      snap.OS,
		LastSeenAt:  &now,
		Summary:     &snap,
		Remark:      cfg.Alias,
	}
}

func requireMasterAdmin(c *gin.Context) bool {
	if auth.Current(c).IsNodeProxy {
		response.FailEvent(c, response.Forbidden, "api.node_proxy_recursion_denied")
		return false
	}
	return auth.RequireAdminSession(c)
}

func (m *Module) userCanAccessNode(session auth.Session, nodeID string) (bool, error) {
	if session.IsNodeProxy || session.Token == "" || session.User.ID == 0 || session.User.Disabled {
		return false, nil
	}
	if nodeID == localNodeID {
		return true, nil
	}
	if session.IsAdminSession() {
		return true, nil
	}
	if m.db == nil {
		return false, nil
	}
	var count int64
	err := m.db.Model(&NodeGrant{}).Where("user_id = ? AND node_id = ?", session.User.ID, nodeID).Count(&count).Error
	return count > 0, err
}

func (m *Module) accessibleNodes(session auth.Session) ([]Node, error) {
	if m.db == nil {
		return nil, nil
	}
	query := m.db.Order("pinned DESC, sort_order ASC, created_at ASC")
	if !session.IsAdminSession() {
		var grantedIDs []string
		if err := m.db.Model(&NodeGrant{}).Where("user_id = ?", session.User.ID).Pluck("node_id", &grantedIDs).Error; err != nil {
			return nil, err
		}
		if len(grantedIDs) == 0 {
			return nil, nil
		}
		query = query.Where("id IN ?", grantedIDs)
	}
	var rows []Node
	if err := query.Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

func (m *Module) listNodes(c *gin.Context) {
	session := auth.Current(c)
	if session.IsNodeProxy {
		response.FailEvent(c, response.Forbidden, "api.node_proxy_recursion_denied")
		return
	}
	rows, err := m.accessibleNodes(session)
	if err != nil {
		response.Fail(c, response.Internal, "")
		return
	}
	var groups []NodeGroup
	if m.db != nil {
		if err := m.db.Order("sort_order ASC, created_at ASC").Find(&groups).Error; err != nil {
			response.Fail(c, response.Internal, "")
			return
		}
	}
	nodes := make([]nodeDTO, 0, len(rows)+1)
	nodes = append(nodes, m.localNodeDTO(c))
	for _, r := range rows {
		dto := toNodeDTO(r)
		dto.Summary = m.cachedSummary(r.ID)
		nodes = append(nodes, dto)
	}
	if len(rows) > 0 {
		m.wakeRefresh(c.Query("refresh") == "1")
	}
	c.Header("Cache-Control", "no-store")
	response.OK(c, gin.H{
		"masterVersion": version.Version,
		"masterTag":     version.ReleaseTag,
		"nodes":         nodes,
		"groups":        groups,
	})
}

type nodeInput struct {
	JoinString      string  `json:"joinString"`
	Name            string  `json:"name"`
	GroupID         string  `json:"groupId"`
	EnvTag          string  `json:"envTag"`
	Endpoint        string  `json:"endpoint"`
	Token           string  `json:"token"`
	TLSMode         string  `json:"tlsMode"`
	CertFingerprint string  `json:"certFingerprint"`
	Remark          string  `json:"remark"`
	Pinned          *bool   `json:"pinned"`
	Provider        string  `json:"provider"`
	Region          string  `json:"region"`
	ExpiresAt       *string `json:"expiresAt"`
	SortOrder       *int    `json:"sortOrder"`
}

func validateNodeEndpoint(raw string, cfg config.Config) (string, error) {
	trimmed := strings.TrimRight(strings.TrimSpace(raw), "/")
	if trimmed == "" || len(trimmed) > 255 {
		return "", localize.Error("error.node_endpoint_invalid")
	}
	u, err := url.Parse(trimmed)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return "", localize.Error("error.node_endpoint_invalid")
	}
	scheme := strings.ToLower(u.Scheme)
	host := strings.ToLower(u.Hostname())
	port := 80
	if scheme == "https" {
		port = 443
	}
	if p := u.Port(); p != "" {
		parsedPort, err := strconv.Atoi(p)
		if err != nil || parsedPort < 1 || parsedPort > 65535 {
			return "", localize.Error("error.node_endpoint_invalid")
		}
		port = parsedPort
	}
	// 禁止主控连接自身回环地址 + 自身端口，防止自代理死循环。
	if port == cfg.Port {
		ip := net.ParseIP(host)
		if host == "localhost" || (ip != nil && (ip.IsLoopback() || ip.IsUnspecified())) {
			return "", localize.Error("error.node_self_proxy_forbidden")
		}
	}
	normalizedHost := strings.ToLower(u.Host)
	if (scheme == "https" && u.Port() == "443") || (scheme == "http" && u.Port() == "80") {
		normalizedHost = host
		if strings.Contains(normalizedHost, ":") {
			normalizedHost = "[" + normalizedHost + "]"
		}
	}
	return scheme + "://" + normalizedHost, nil
}

func parseExpiresAtInput(raw *string) (*time.Time, error) {
	if raw == nil {
		return nil, nil
	}
	trimmed := strings.TrimSpace(*raw)
	if trimmed == "" {
		return nil, nil
	}
	if t, err := time.Parse(time.RFC3339, trimmed); err == nil {
		utc := t.UTC()
		return &utc, nil
	}
	if t, err := time.Parse("2006-01-02", trimmed); err == nil {
		utc := time.Date(t.Year(), t.Month(), t.Day(), 12, 0, 0, 0, time.UTC)
		return &utc, nil
	}
	return nil, localize.Error("error.node_expires_at_invalid")
}

func (m *Module) resolveNodeFields(in nodeInput, existing *Node) (Node, string, error) {
	if strings.TrimSpace(in.JoinString) != "" {
		jp, err := DecodeJoinString(in.JoinString)
		if err != nil {
			return Node{}, "", err
		}
		if strings.TrimSpace(in.Endpoint) == "" {
			in.Endpoint = jp.Endpoint
		}
		if strings.TrimSpace(in.Token) == "" {
			in.Token = jp.Token
		}
		if strings.TrimSpace(in.Name) == "" {
			in.Name = jp.Name
		}
		if strings.TrimSpace(in.CertFingerprint) == "" && strings.TrimSpace(jp.CertFingerprint) != "" {
			in.CertFingerprint = jp.CertFingerprint
			if strings.TrimSpace(in.TLSMode) == "" {
				in.TLSMode = TLSModePin
			}
		}
	}

	var out Node
	if existing != nil {
		out = *existing
	} else {
		out.ID = store.ID()
		out.EnvTag = "prod"
		out.TLSMode = TLSModeSystem
		out.LastStatus = statusUnknown
	}

	if name := strings.TrimSpace(in.Name); name != "" || existing == nil {
		if name == "" || utf8.RuneCountInString(name) > 64 {
			return Node{}, "", localize.Error("error.node_name_invalid")
		}
		out.Name = name
	}

	if endpoint := strings.TrimSpace(in.Endpoint); endpoint != "" || existing == nil {
		normalized, err := validateNodeEndpoint(endpoint, m.cfg.Current())
		if err != nil {
			return Node{}, "", err
		}
		out.Endpoint = normalized
	}

	if groupID := strings.TrimSpace(in.GroupID); in.GroupID != "" || existing == nil {
		if groupID != "" && m.db != nil {
			var count int64
			if err := m.db.Model(&NodeGroup{}).Where("id = ?", groupID).Count(&count).Error; err != nil || count == 0 {
				return Node{}, "", localize.Error("error.node_group_not_found")
			}
		}
		out.GroupID = groupID
	} else if existing != nil && in.GroupID == "" {
		out.GroupID = ""
	}

	if envTag := strings.TrimSpace(in.EnvTag); envTag != "" {
		if !validEnvTags[envTag] {
			return Node{}, "", localize.Error("error.node_env_tag_invalid")
		}
		out.EnvTag = envTag
	}

	if tlsMode := strings.TrimSpace(in.TLSMode); tlsMode != "" {
		if tlsMode != TLSModeSystem && tlsMode != TLSModePin && tlsMode != TLSModeInsecure {
			return Node{}, "", localize.Error("error.node_tls_mode_invalid")
		}
		out.TLSMode = tlsMode
	}

	if out.TLSMode == TLSModePin {
		fpSource := strings.TrimSpace(in.CertFingerprint)
		if fpSource == "" && existing != nil {
			fpSource = existing.CertFingerprint
		}
		fp, err := NormalizeFingerprint(fpSource)
		if err != nil {
			return Node{}, "", err
		}
		out.CertFingerprint = fp
	} else if strings.TrimSpace(in.CertFingerprint) != "" {
		fp, err := NormalizeFingerprint(in.CertFingerprint)
		if err != nil {
			return Node{}, "", err
		}
		out.CertFingerprint = fp
	} else if in.TLSMode != "" {
		out.CertFingerprint = ""
	}

	plainToken := strings.TrimSpace(in.Token)
	if plainToken == "" {
		if existing == nil || existing.TokenEnc == "" {
			return Node{}, "", localize.Error("error.node_token_required")
		}
	} else {
		if !strings.HasPrefix(plainToken, auth.NodeTokenPrefix) || len(plainToken) < len(auth.NodeTokenPrefix)+16 {
			return Node{}, "", localize.Error("error.node_token_invalid")
		}
		enc, err := store.Encrypt(m.cfg.Current().AESKey, plainToken)
		if err != nil {
			return Node{}, "", err
		}
		out.TokenEnc = enc
	}

	out.Remark = strings.TrimSpace(in.Remark)
	if utf8.RuneCountInString(out.Remark) > 255 {
		out.Remark = string([]rune(out.Remark)[:255])
	}
	out.Provider = strings.TrimSpace(in.Provider)
	if utf8.RuneCountInString(out.Provider) > 64 {
		out.Provider = string([]rune(out.Provider)[:64])
	}
	out.Region = strings.TrimSpace(in.Region)
	if utf8.RuneCountInString(out.Region) > 64 {
		out.Region = string([]rune(out.Region)[:64])
	}
	if in.Pinned != nil {
		out.Pinned = *in.Pinned
	}
	if in.SortOrder != nil {
		out.SortOrder = *in.SortOrder
	}
	if in.ExpiresAt != nil {
		exp, err := parseExpiresAtInput(in.ExpiresAt)
		if err != nil {
			return Node{}, "", err
		}
		out.ExpiresAt = exp
	}

	return out, plainToken, nil
}

func (m *Module) createNode(c *gin.Context) {
	if !requireMasterAdmin(c) {
		return
	}
	var in nodeInput
	if !response.Bind(c, &in) {
		return
	}
	node, _, err := m.resolveNodeFields(in, nil)
	if err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	if err := m.db.Create(&node).Error; err != nil {
		if strings.Contains(err.Error(), "UNIQUE") || errors.Is(err, gorm.ErrDuplicatedKey) {
			response.FailEvent(c, response.Conflict, "error.node_name_already_exists")
			return
		}
		response.Fail(c, response.Internal, "")
		return
	}
	m.wakeRefresh(true)
	c.Set("panel.auditName", node.Name)
	c.Set("panel.auditResource", node.ID)
	response.OK(c, toNodeDTO(node))
}

func (m *Module) updateNode(c *gin.Context) {
	if !requireMasterAdmin(c) {
		return
	}
	id := strings.TrimSpace(c.Param("id"))
	if id == "" || id == localNodeID {
		response.FailEvent(c, response.Invalid, "api.assign_id_invalid")
		return
	}
	var existing Node
	if err := m.db.First(&existing, "id = ?", id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			response.FailEvent(c, response.NotFound, "api.node_not_found")
		} else {
			response.Fail(c, response.Internal, "")
		}
		return
	}
	var in nodeInput
	if !response.Bind(c, &in) {
		return
	}
	oldFP := existing.CertFingerprint
	updated, plainToken, err := m.resolveNodeFields(in, &existing)
	if err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	if plainToken != "" && updated.LastStatus == statusAuthError {
		updated.LastStatus = statusUnknown
		updated.LastError = ""
	}
	if err := m.db.Save(&updated).Error; err != nil {
		if strings.Contains(err.Error(), "UNIQUE") || errors.Is(err, gorm.ErrDuplicatedKey) {
			response.FailEvent(c, response.Conflict, "error.node_name_already_exists")
			return
		}
		response.Fail(c, response.Internal, "")
		return
	}
	if oldFP != "" && oldFP != updated.CertFingerprint {
		m.pool.evictPin(oldFP)
	}
	m.wakeRefresh(true)
	c.Set("panel.auditName", updated.Name)
	c.Set("panel.auditResource", updated.ID)
	response.OK(c, toNodeDTO(updated))
}

func (m *Module) deleteNode(c *gin.Context) {
	if !requireMasterAdmin(c) {
		return
	}
	id := strings.TrimSpace(c.Param("id"))
	if id == "" || id == localNodeID {
		response.FailEvent(c, response.Invalid, "api.assign_id_invalid")
		return
	}
	var existing Node
	if err := m.db.First(&existing, "id = ?", id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			response.FailEvent(c, response.NotFound, "api.node_not_found")
		} else {
			response.Fail(c, response.Internal, "")
		}
		return
	}
	if err := m.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("node_id = ?", id).Delete(&NodeGrant{}).Error; err != nil {
			return err
		}
		return tx.Delete(&existing).Error
	}); err != nil {
		response.Fail(c, response.Internal, "")
		return
	}
	if existing.CertFingerprint != "" {
		m.pool.evictPin(existing.CertFingerprint)
	}
	m.evictSummary(id)
	c.Set("panel.auditName", existing.Name)
	c.Set("panel.auditResource", existing.ID)
	response.OK(c, nil)
}

func (m *Module) probeSummary(ctx context.Context, endpoint, token, tlsMode, certFP, acceptLang string) (SummarySnapshot, int64, int, string, error) {
	tr, _, err := m.pool.get(tlsMode, certFP)
	if err != nil {
		return SummarySnapshot{}, 0, 0, "", err
	}
	reqCtx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, endpoint+"/api/node-agent/summary", nil)
	if err != nil {
		return SummarySnapshot{}, 0, 0, "", err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("X-Panel-Node-Proxy", "1")
	req.Header.Set("X-Panel-Request", "1")
	if acceptLang != "" {
		req.Header.Set("Accept-Language", acceptLang)
	}
	client := &http.Client{
		Transport: tr,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	started := time.Now()
	resp, err := client.Do(req)
	latency := time.Since(started).Milliseconds()
	if err != nil {
		return SummarySnapshot{}, latency, 0, "", err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if err != nil {
		return SummarySnapshot{}, latency, resp.StatusCode, "", err
	}
	var env struct {
		Code int             `json:"code"`
		Msg  string          `json:"msg"`
		Data SummarySnapshot `json:"data"`
	}
	if err := json.Unmarshal(body, &env); err != nil {
		return SummarySnapshot{}, latency, resp.StatusCode, "", localize.Error("error.node_invalid_response")
	}
	if resp.StatusCode != http.StatusOK || env.Code != 0 {
		if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden || env.Code == response.Unauthorized || env.Code == response.Forbidden {
			return SummarySnapshot{}, latency, resp.StatusCode, statusAuthError, errors.New(env.Msg)
		}
		return SummarySnapshot{}, latency, resp.StatusCode, statusOffline, errors.New(env.Msg)
	}
	return env.Data, latency, resp.StatusCode, statusOnline, nil
}

func isCertTrustError(err error) bool {
	if err == nil {
		return false
	}
	var unknownAuth x509.UnknownAuthorityError
	var hostnameErr x509.HostnameError
	var certInvalid x509.CertificateInvalidError
	return errors.As(err, &unknownAuth) || errors.As(err, &hostnameErr) || errors.As(err, &certInvalid)
}

func (m *Module) testNode(c *gin.Context) {
	if !requireMasterAdmin(c) {
		return
	}
	var in struct {
		NodeID          string `json:"nodeId"`
		JoinString      string `json:"joinString"`
		Endpoint        string `json:"endpoint"`
		Token           string `json:"token"`
		TLSMode         string `json:"tlsMode"`
		CertFingerprint string `json:"certFingerprint"`
	}
	if !response.Bind(c, &in) {
		return
	}
	if strings.TrimSpace(in.JoinString) != "" {
		jp, err := DecodeJoinString(in.JoinString)
		if err != nil {
			response.FailError(c, response.Invalid, err)
			return
		}
		if strings.TrimSpace(in.Endpoint) == "" {
			in.Endpoint = jp.Endpoint
		}
		if strings.TrimSpace(in.Token) == "" {
			in.Token = jp.Token
		}
		if strings.TrimSpace(in.CertFingerprint) == "" && jp.CertFingerprint != "" {
			in.CertFingerprint = jp.CertFingerprint
			if strings.TrimSpace(in.TLSMode) == "" {
				in.TLSMode = TLSModePin
			}
		}
	}

	var savedNode *Node
	if id := strings.TrimSpace(in.NodeID); id != "" && id != localNodeID {
		var row Node
		if err := m.db.First(&row, "id = ?", id).Error; err != nil {
			response.FailEvent(c, response.NotFound, "api.node_not_found")
			return
		}
		savedNode = &row
		endpointChanged := false
		if strings.TrimSpace(in.Endpoint) == "" {
			in.Endpoint = row.Endpoint
		} else {
			normIn, normErr := validateNodeEndpoint(in.Endpoint, m.cfg.Current())
			if normErr != nil {
				response.FailError(c, response.Invalid, normErr)
				return
			}
			endpointChanged = normIn != row.Endpoint
		}
		if strings.TrimSpace(in.TLSMode) == "" {
			in.TLSMode = row.TLSMode
		}
		if strings.TrimSpace(in.CertFingerprint) == "" {
			in.CertFingerprint = row.CertFingerprint
		}
		tlsDowngraded := (row.TLSMode != TLSModeInsecure && strings.TrimSpace(in.TLSMode) == TLSModeInsecure) ||
			(row.TLSMode == TLSModePin && (strings.TrimSpace(in.TLSMode) != TLSModePin || strings.TrimSpace(in.CertFingerprint) != row.CertFingerprint))
		if strings.TrimSpace(in.Token) == "" && row.TokenEnc != "" && !endpointChanged && !tlsDowngraded {
			dec, err := store.Decrypt(m.cfg.Current().AESKey, row.TokenEnc)
			if err != nil {
				response.OK(c, gin.H{
					"reachable":     false,
					"authenticated": false,
					"status":        statusAuthError,
					"error":         localize.FromRequest(c.Request).Render(localize.New("error.node_token_decrypt_failed")),
				})
				return
			}
			in.Token = dec
		}
	}

	endpoint, err := validateNodeEndpoint(in.Endpoint, m.cfg.Current())
	if err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	token := strings.TrimSpace(in.Token)
	if token == "" {
		response.FailEvent(c, response.Invalid, "error.node_token_required")
		return
	}
	tlsMode := strings.TrimSpace(in.TLSMode)
	if tlsMode == "" {
		tlsMode = TLSModeSystem
	}
	certFP := strings.TrimSpace(in.CertFingerprint)
	if tlsMode == TLSModePin {
		certFP, err = NormalizeFingerprint(certFP)
		if err != nil {
			response.FailError(c, response.Invalid, err)
			return
		}
	}

	locale := localize.FromRequest(c.Request)
	snap, latency, _, probeStatus, probeErr := m.probeSummary(c.Request.Context(), endpoint, token, tlsMode, certFP, c.GetHeader("Accept-Language"))
	var detectedFP string
	if strings.HasPrefix(endpoint, "https://") {
		if fp, fpErr := probeEndpointCert(c.Request.Context(), endpoint); fpErr == nil {
			detectedFP = fp
		}
	}
	if probeErr != nil {
		if savedNode != nil {
			m.evictSummary(savedNode.ID)
		}
		errMsg := response.Summary(locale.RenderError(probeErr))
		if errMsg == "" {
			errMsg = response.Summary(probeErr.Error())
		}
		if probeStatus == "" {
			probeStatus = statusOffline
		}
		response.OK(c, gin.H{
			"reachable":       probeStatus == statusAuthError,
			"authenticated":   false,
			"status":          probeStatus,
			"latencyMs":       latency,
			"certFingerprint": detectedFP,
			"tlsUntrusted":    isCertTrustError(probeErr),
			"error":           errMsg,
		})
		return
	}
	if savedNode != nil && savedNode.Endpoint == endpoint {
		now := time.Now().UTC()
		m.cacheSummary(savedNode.ID, snap)
		_ = m.db.Model(savedNode).Updates(map[string]any{
			"last_status":     statusOnline,
			"last_version":    snap.PanelVersion,
			"last_os":         snap.OS,
			"last_latency_ms": latency,
			"last_error":      "",
			"last_seen_at":    &now,
		}).Error
	}
	response.OK(c, gin.H{
		"reachable":       true,
		"authenticated":   true,
		"status":          statusOnline,
		"latencyMs":       latency,
		"certFingerprint": detectedFP,
		"version":         snap.PanelVersion,
		"os":              snap.OS,
		"hostname":        snap.Hostname,
		"summary":         snap,
	})
}

func (m *Module) probeNodes(c *gin.Context) {
	session := auth.Current(c)
	if session.IsNodeProxy {
		response.FailEvent(c, response.Forbidden, "api.node_proxy_recursion_denied")
		return
	}
	var in struct {
		NodeIDs []string `json:"nodeIds"`
	}
	if c.Request.ContentLength > 0 && !response.Bind(c, &in) {
		return
	}
	rows, err := m.accessibleNodes(session)
	if err != nil {
		response.Fail(c, response.Internal, "")
		return
	}
	includeLocal := len(in.NodeIDs) == 0
	var targets []Node
	if len(in.NodeIDs) == 0 {
		targets = rows
	} else {
		wanted := make(map[string]bool, len(in.NodeIDs))
		for _, id := range in.NodeIDs {
			if id == localNodeID {
				includeLocal = true
			} else {
				wanted[id] = true
			}
		}
		for _, row := range rows {
			if wanted[row.ID] {
				targets = append(targets, row)
			}
		}
	}

	locale := localize.FromRequest(c.Request)
	acceptLang := c.GetHeader("Accept-Language")
	results := make([]probeResult, 0, len(targets)+1)
	if includeLocal {
		snap := m.collectLocalSummary(c.Request.Context())
		now := time.Now().UTC()
		results = append(results, probeResult{
			ID:         localNodeID,
			Status:     statusOnline,
			LatencyMs:  0,
			Version:    snap.PanelVersion,
			OS:         snap.OS,
			LastSeenAt: &now,
			Summary:    &snap,
		})
	}

	if len(targets) > 0 {
		remoteResults := make([]probeResult, len(targets))
		sem := make(chan struct{}, probeConcurrency)
		var wg sync.WaitGroup
		aesKey := m.cfg.Current().AESKey

		for idx, item := range targets {
			wg.Add(1)
			go func(i int, n Node) {
				defer wg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()

				token, decErr := store.Decrypt(aesKey, n.TokenEnc)
				if decErr != nil {
					m.evictSummary(n.ID)
					msg := locale.Render(localize.New("error.node_token_decrypt_failed"))
					_ = m.db.Model(&Node{}).Where("id = ?", n.ID).Updates(map[string]any{
						"last_status": statusAuthError,
						"last_error":  response.Summary(msg),
					}).Error
					remoteResults[i] = probeResult{
						ID:     n.ID,
						Status: statusAuthError,
						Error:  msg,
					}
					return
				}
				snap, latency, _, status, err := m.probeSummary(c.Request.Context(), n.Endpoint, token, n.TLSMode, n.CertFingerprint, acceptLang)
				now := time.Now().UTC()
				if err != nil {
					m.evictSummary(n.ID)
					if status == "" {
						status = statusOffline
					}
					errMsg := response.Summary(locale.RenderError(err))
					if errMsg == "" {
						errMsg = response.Summary(err.Error())
					}
					if len(errMsg) > 250 {
						errMsg = errMsg[:250]
					}
					_ = m.db.Model(&Node{}).Where("id = ?", n.ID).Updates(map[string]any{
						"last_status":     status,
						"last_latency_ms": latency,
						"last_error":      errMsg,
					}).Error
					remoteResults[i] = probeResult{
						ID:        n.ID,
						Status:    status,
						LatencyMs: latency,
						Version:   n.LastVersion,
						OS:        n.LastOS,
						Error:     errMsg,
					}
					return
				}
				m.cacheSummary(n.ID, snap)
				_ = m.db.Model(&Node{}).Where("id = ?", n.ID).Updates(map[string]any{
					"last_status":     statusOnline,
					"last_version":    snap.PanelVersion,
					"last_os":         snap.OS,
					"last_latency_ms": latency,
					"last_error":      "",
					"last_seen_at":    &now,
				}).Error
				remoteResults[i] = probeResult{
					ID:         n.ID,
					Status:     statusOnline,
					LatencyMs:  latency,
					Version:    snap.PanelVersion,
					OS:         snap.OS,
					LastSeenAt: &now,
					Summary:    &snap,
				}
			}(idx, item)
		}
		wg.Wait()
		results = append(results, remoteResults...)
	}

	c.Header("Cache-Control", "no-store")
	response.OK(c, results)
}

func (m *Module) listGroups(c *gin.Context) {
	if auth.Current(c).IsNodeProxy {
		response.FailEvent(c, response.Forbidden, "api.node_proxy_recursion_denied")
		return
	}
	var groups []NodeGroup
	if err := m.db.Order("sort_order ASC, created_at ASC").Find(&groups).Error; err != nil {
		response.Fail(c, response.Internal, "")
		return
	}
	response.OK(c, groups)
}

func (m *Module) createGroup(c *gin.Context) {
	if !requireMasterAdmin(c) {
		return
	}
	var in struct {
		Name      string `json:"name"`
		SortOrder int    `json:"sortOrder"`
	}
	if !response.Bind(c, &in) {
		return
	}
	name := strings.TrimSpace(in.Name)
	if name == "" || utf8.RuneCountInString(name) > 64 {
		response.FailEvent(c, response.Invalid, "error.node_group_name_invalid")
		return
	}
	group := NodeGroup{
		ID:        store.ID(),
		Name:      name,
		SortOrder: in.SortOrder,
	}
	if err := m.db.Create(&group).Error; err != nil {
		if strings.Contains(err.Error(), "UNIQUE") || errors.Is(err, gorm.ErrDuplicatedKey) {
			response.FailEvent(c, response.Conflict, "error.node_group_already_exists")
			return
		}
		response.Fail(c, response.Internal, "")
		return
	}
	c.Set("panel.auditName", group.Name)
	c.Set("panel.auditResource", group.ID)
	response.OK(c, group)
}

func (m *Module) updateGroup(c *gin.Context) {
	if !requireMasterAdmin(c) {
		return
	}
	id := strings.TrimSpace(c.Param("id"))
	var group NodeGroup
	if err := m.db.First(&group, "id = ?", id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			response.FailEvent(c, response.NotFound, "error.node_group_not_found")
		} else {
			response.Fail(c, response.Internal, "")
		}
		return
	}
	var in struct {
		Name      string `json:"name"`
		SortOrder *int   `json:"sortOrder"`
	}
	if !response.Bind(c, &in) {
		return
	}
	name := strings.TrimSpace(in.Name)
	if name == "" || utf8.RuneCountInString(name) > 64 {
		response.FailEvent(c, response.Invalid, "error.node_group_name_invalid")
		return
	}
	group.Name = name
	if in.SortOrder != nil {
		group.SortOrder = *in.SortOrder
	}
	if err := m.db.Save(&group).Error; err != nil {
		if strings.Contains(err.Error(), "UNIQUE") || errors.Is(err, gorm.ErrDuplicatedKey) {
			response.FailEvent(c, response.Conflict, "error.node_group_already_exists")
			return
		}
		response.Fail(c, response.Internal, "")
		return
	}
	c.Set("panel.auditName", group.Name)
	c.Set("panel.auditResource", group.ID)
	response.OK(c, group)
}

func (m *Module) deleteGroup(c *gin.Context) {
	if !requireMasterAdmin(c) {
		return
	}
	id := strings.TrimSpace(c.Param("id"))
	var group NodeGroup
	if err := m.db.First(&group, "id = ?", id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			response.FailEvent(c, response.NotFound, "error.node_group_not_found")
		} else {
			response.Fail(c, response.Internal, "")
		}
		return
	}
	if err := m.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&Node{}).Where("group_id = ?", id).Update("group_id", "").Error; err != nil {
			return err
		}
		return tx.Delete(&group).Error
	}); err != nil {
		response.Fail(c, response.Internal, "")
		return
	}
	c.Set("panel.auditName", group.Name)
	c.Set("panel.auditResource", group.ID)
	response.OK(c, nil)
}
