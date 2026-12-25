package node

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"time"

	"ezpanel/internal/localize"
	"ezpanel/internal/store"
	"github.com/gin-gonic/gin"
	"golang.org/x/sync/errgroup"
)

type localAuthSnapshot struct {
	Cookie         string
	CSRF           string
	Authorization  string
	AcceptLanguage string
	Host           string
	UserAgent      string
	RemoteAddr     string
	Origin         string
	Referer        string
	ForwardedFor   string
	ForwardedHost  string
	ForwardedProto string
	TLS            *tls.ConnectionState
}

func captureLocalAuth(c *gin.Context) localAuthSnapshot {
	return localAuthSnapshot{
		Cookie:         c.GetHeader("Cookie"),
		CSRF:           c.GetHeader("X-CSRF-Token"),
		Authorization:  c.GetHeader("Authorization"),
		AcceptLanguage: c.GetHeader("Accept-Language"),
		Host:           c.Request.Host,
		UserAgent:      c.GetHeader("User-Agent"),
		RemoteAddr:     c.Request.RemoteAddr,
		Origin:         c.GetHeader("Origin"),
		Referer:        c.GetHeader("Referer"),
		ForwardedFor:   c.GetHeader("X-Forwarded-For"),
		ForwardedHost:  c.GetHeader("X-Forwarded-Host"),
		ForwardedProto: c.GetHeader("X-Forwarded-Proto"),
		TLS:            c.Request.TLS,
	}
}

type apiEnvelope struct {
	Code    int             `json:"code"`
	Msg     string          `json:"msg"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data"`
}

const (
	nodeCapabilityFileTransfer       = "node-file-transfer-v2"
	nodeCapabilityRedisReplication   = "node-redis-replication-v1"
	nodeCapabilityRedisJoinPreflight = "node-redis-join-preflight-v2"
	nodeCapabilityRedisPublicTLS     = "node-redis-replication-tls-v1"
	nodeCapabilityRedisTLSMigration  = "node-redis-replication-tls-migration-v1"
	nodeCapabilityMySQLScopedControl = "node-mysql-scoped-replication-v1"
	nodeCapabilityMySQLExactControl  = "node-mysql-exact-replication-v1"
)

func (m *Module) requireNodeCapabilities(ctx context.Context, ids []string, capability, operation string, authHdr localAuthSnapshot) error {
	if len(ids) == 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	group, ctx := errgroup.WithContext(ctx)
	group.SetLimit(8)
	seen := map[string]bool{localNodeID: true}
	for _, id := range ids {
		if seen[id] {
			continue
		}
		seen[id] = true
		group.Go(func() error {
			var summary SummarySnapshot
			if err := m.callNodeJSON(ctx, id, "GET", "/api/node-agent/summary", nil, authHdr, 5*time.Second, &summary); err != nil {
				return localize.Error("error.node_capability_check_failed", id, err.Error())
			}
			if !slices.Contains(summary.Capabilities, capability) {
				name := id
				if node, _, err := m.loadRemoteNode(id); err == nil && node.Name != "" {
					name = node.Name
				}
				return localize.Error("error.node_upgrade_required_for_feature", name, summary.PanelVersion)
			}
			return nil
		})
	}
	return group.Wait()
}

type nodeAPIError struct {
	code    int
	message string
}

func (e *nodeAPIError) Error() string { return e.message }

func (m *Module) loadRemoteNode(nodeID string) (Node, string, error) {
	if m.db == nil {
		return Node{}, "", errors.New("database unavailable")
	}
	var target Node
	if err := m.db.First(&target, "id = ?", nodeID).Error; err != nil {
		return Node{}, "", err
	}
	token, err := store.Decrypt(m.cfg.Current().AESKey, target.TokenEnc)
	if err != nil {
		return Node{}, "", fmt.Errorf("decrypt node token: %w", err)
	}
	return target, token, nil
}

func (m *Module) remoteHTTPClient(target Node, timeout time.Duration) (*http.Client, error) {
	tr, _, err := m.pool.get(target.TLSMode, target.CertFingerprint)
	if err != nil {
		return nil, err
	}
	return &http.Client{
		Transport: tr,
		Timeout:   timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}, nil
}

func (m *Module) callNodeJSON(ctx context.Context, nodeID, method, path string, payload any, authHdr localAuthSnapshot, timeout time.Duration, out any) error {
	var bodyBytes []byte
	if payload != nil {
		var err error
		bodyBytes, err = json.Marshal(payload)
		if err != nil {
			return err
		}
	}
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	var respStatus int
	var respBody []byte

	if nodeID == "" || nodeID == localNodeID {
		if m.localHandler == nil {
			return errors.New("local handler unavailable")
		}
		var body io.Reader
		if len(bodyBytes) > 0 {
			body = bytes.NewReader(bodyBytes)
		}
		req, err := http.NewRequestWithContext(reqCtx, method, "http://127.0.0.1"+path, body)
		if err != nil {
			return err
		}
		if len(bodyBytes) > 0 {
			req.Header.Set("Content-Type", "application/json")
		}
		req.Header.Set("X-Panel-Request", "1")
		if authHdr.Host != "" {
			req.Host = authHdr.Host
		}
		if authHdr.UserAgent != "" {
			req.Header.Set("User-Agent", authHdr.UserAgent)
		}
		if authHdr.RemoteAddr != "" {
			req.RemoteAddr = authHdr.RemoteAddr
		}
		if authHdr.Origin != "" {
			req.Header.Set("Origin", authHdr.Origin)
		}
		if authHdr.Referer != "" {
			req.Header.Set("Referer", authHdr.Referer)
		}
		if authHdr.ForwardedFor != "" {
			req.Header.Set("X-Forwarded-For", authHdr.ForwardedFor)
		}
		if authHdr.ForwardedHost != "" {
			req.Header.Set("X-Forwarded-Host", authHdr.ForwardedHost)
		}
		if authHdr.ForwardedProto != "" {
			req.Header.Set("X-Forwarded-Proto", authHdr.ForwardedProto)
		}
		if authHdr.TLS != nil {
			req.TLS = authHdr.TLS
		}
		if authHdr.Cookie != "" {
			req.Header.Set("Cookie", authHdr.Cookie)
		}
		if authHdr.CSRF != "" {
			req.Header.Set("X-CSRF-Token", authHdr.CSRF)
		}
		if authHdr.Authorization != "" {
			req.Header.Set("Authorization", authHdr.Authorization)
		}
		if authHdr.AcceptLanguage != "" {
			req.Header.Set("Accept-Language", authHdr.AcceptLanguage)
		}
		rec := httptest.NewRecorder()
		m.localHandler.ServeHTTP(rec, req)
		respStatus = rec.Code
		respBody = rec.Body.Bytes()
	} else {
		target, token, err := m.loadRemoteNode(nodeID)
		if err != nil {
			return err
		}
		if replicationRPCRequiresTLS(method, path) {
			if err := validateReplicationTransport(target); err != nil {
				return err
			}
		}
		client, err := m.remoteHTTPClient(target, timeout)
		if err != nil {
			return err
		}
		endpoint := strings.TrimRight(strings.TrimSpace(target.Endpoint), "/") + path
		var body io.Reader
		if len(bodyBytes) > 0 {
			body = bytes.NewReader(bodyBytes)
		}
		req, err := http.NewRequestWithContext(reqCtx, method, endpoint, body)
		if err != nil {
			return err
		}
		if len(bodyBytes) > 0 {
			req.Header.Set("Content-Type", "application/json")
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("X-Panel-Node-Proxy", "1")
		req.Header.Set("X-Panel-Request", "1")
		if authHdr.AcceptLanguage != "" {
			req.Header.Set("Accept-Language", authHdr.AcceptLanguage)
		}
		resp, err := client.Do(req)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		respStatus = resp.StatusCode
		respBody, err = io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		if err != nil {
			return err
		}
	}

	var env apiEnvelope
	if err := json.Unmarshal(respBody, &env); err == nil && (env.Code != 0 || len(env.Data) > 0 || env.Msg != "" || env.Message != "") {
		if env.Code != 0 {
			msg := strings.TrimSpace(env.Msg)
			if msg == "" {
				msg = strings.TrimSpace(env.Message)
			}
			if msg == "" {
				msg = fmt.Sprintf("node API error code %d (HTTP %d)", env.Code, respStatus)
			}
			return &nodeAPIError{code: env.Code, message: msg}
		}
		if respStatus >= 400 {
			msg := strings.TrimSpace(env.Msg)
			if msg == "" {
				msg = strings.TrimSpace(env.Message)
			}
			if msg == "" {
				msg = strings.TrimSpace(string(respBody))
			}
			return fmt.Errorf("HTTP %d: %s", respStatus, msg)
		}
		if out != nil && len(env.Data) > 0 && string(env.Data) != "null" {
			return json.Unmarshal(env.Data, out)
		}
		return nil
	}
	if respStatus >= 400 {
		return fmt.Errorf("HTTP %d: %s", respStatus, strings.TrimSpace(string(respBody)))
	}
	if out != nil && len(respBody) > 0 {
		return json.Unmarshal(respBody, out)
	}
	return nil
}

func extractEndpointHost(endpoint string) string {
	u, err := url.Parse(strings.TrimSpace(endpoint))
	if err != nil || u.Hostname() == "" {
		return ""
	}
	return u.Hostname()
}
