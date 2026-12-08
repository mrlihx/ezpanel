package node

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"ezpanel/internal/localize"
)

const (
	TLSModeSystem   = "system"
	TLSModePin      = "pin"
	TLSModeInsecure = "insecure"
)

type transportPool struct {
	system   *http.Transport
	insecure *http.Transport

	mu     sync.Mutex
	pinned map[string]*http.Transport
}

func newBaseTransport(tlsCfg *tls.Config) *http.Transport {
	return &http.Transport{
		Proxy:                 nil,
		DialContext:           (&net.Dialer{Timeout: 8 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		MaxIdleConns:          16,
		MaxIdleConnsPerHost:   4,
		IdleConnTimeout:       10 * time.Second,
		TLSHandshakeTimeout:   8 * time.Second,
		ResponseHeaderTimeout: 10 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
		ForceAttemptHTTP2:     false,
		TLSClientConfig:       tlsCfg,
	}
}

func newTransportPool() *transportPool {
	return &transportPool{
		system:   newBaseTransport(&tls.Config{MinVersion: tls.VersionTLS12}),
		insecure: newBaseTransport(&tls.Config{MinVersion: tls.VersionTLS12, InsecureSkipVerify: true}),
		pinned:   make(map[string]*http.Transport),
	}
}

func (p *transportPool) get(tlsMode, fingerprint string) (*http.Transport, *tls.Config, error) {
	switch tlsMode {
	case "", TLSModeSystem:
		cfg := &tls.Config{MinVersion: tls.VersionTLS12}
		return p.system, cfg, nil
	case TLSModeInsecure:
		cfg := &tls.Config{MinVersion: tls.VersionTLS12, InsecureSkipVerify: true}
		return p.insecure, cfg, nil
	case TLSModePin:
		fp, err := NormalizeFingerprint(fingerprint)
		if err != nil {
			return nil, nil, err
		}
		tlsCfg := pinnedTLSConfig(fp)
		p.mu.Lock()
		tr, ok := p.pinned[fp]
		if !ok {
			// Cap map size to avoid unbounded growth if many fingerprints are rotated.
			if len(p.pinned) >= 64 {
				for k, old := range p.pinned {
					old.CloseIdleConnections()
					delete(p.pinned, k)
					break
				}
			}
			tr = newBaseTransport(tlsCfg)
			p.pinned[fp] = tr
		}
		p.mu.Unlock()
		return tr, tlsCfg, nil
	default:
		return nil, nil, localize.Error("error.node_tls_mode_invalid")
	}
}

func (p *transportPool) evictPin(fingerprint string) {
	fp, err := NormalizeFingerprint(fingerprint)
	if err != nil {
		return
	}
	p.mu.Lock()
	if tr, ok := p.pinned[fp]; ok {
		tr.CloseIdleConnections()
		delete(p.pinned, fp)
	}
	p.mu.Unlock()
}

func (p *transportPool) closeAll() {
	p.system.CloseIdleConnections()
	p.insecure.CloseIdleConnections()
	p.mu.Lock()
	for k, tr := range p.pinned {
		tr.CloseIdleConnections()
		delete(p.pinned, k)
	}
	p.mu.Unlock()
}

func FormatCertFingerprint(cert *x509.Certificate) string {
	if cert == nil {
		return ""
	}
	sum := sha256.Sum256(cert.Raw)
	return formatFingerprintBytes(sum[:])
}

func formatFingerprintBytes(sum []byte) string {
	hexStr := strings.ToUpper(hex.EncodeToString(sum))
	parts := make([]string, 0, len(sum))
	for i := 0; i < len(hexStr); i += 2 {
		parts = append(parts, hexStr[i:i+2])
	}
	return "sha256:" + strings.Join(parts, ":")
}

func NormalizeFingerprint(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", localize.Error("error.node_cert_fingerprint_required")
	}
	if strings.HasPrefix(strings.ToLower(s), "sha256:") {
		s = s[len("sha256:"):]
	}
	s = strings.NewReplacer(":", "", " ", "", "-", "").Replace(s)
	if len(s) != 64 {
		return "", localize.Error("error.node_cert_fingerprint_invalid")
	}
	decoded, err := hex.DecodeString(s)
	if err != nil || len(decoded) != 32 {
		return "", localize.Error("error.node_cert_fingerprint_invalid")
	}
	return formatFingerprintBytes(decoded), nil
}

func pinnedTLSConfig(expectedFP string) *tls.Config {
	return &tls.Config{
		MinVersion:         tls.VersionTLS12,
		InsecureSkipVerify: true, // Verified strictly via leaf cert SHA-256 fingerprint below.
		VerifyPeerCertificate: func(rawCerts [][]byte, _ [][]*x509.Certificate) error {
			if len(rawCerts) == 0 {
				return localize.Error("error.node_tls_no_peer_certificate")
			}
			sum := sha256.Sum256(rawCerts[0])
			actualFP := formatFingerprintBytes(sum[:])
			if subtle.ConstantTimeCompare([]byte(actualFP), []byte(expectedFP)) != 1 {
				return localize.Error("error.node_tls_fingerprint_mismatch", expectedFP, actualFP)
			}
			return nil
		},
	}
}

// probeEndpointCert connects briefly over TLS to read the leaf certificate SHA-256 fingerprint for TOFU confirmation.
func probeEndpointCert(ctx context.Context, endpoint string) (string, error) {
	u, err := url.Parse(endpoint)
	if err != nil || !strings.EqualFold(u.Scheme, "https") {
		return "", nil
	}
	host := u.Host
	if u.Port() == "" {
		host = net.JoinHostPort(u.Hostname(), "443")
	}
	dialer := &tls.Dialer{
		NetDialer: &net.Dialer{Timeout: 5 * time.Second},
		Config: &tls.Config{
			MinVersion:         tls.VersionTLS12,
			InsecureSkipVerify: true,
			ServerName:         u.Hostname(),
		},
	}
	conn, err := dialer.DialContext(ctx, "tcp", host)
	if err != nil {
		return "", err
	}
	defer conn.Close()
	tlsConn, ok := conn.(*tls.Conn)
	if !ok {
		return "", errors.New("not a TLS connection")
	}
	state := tlsConn.ConnectionState()
	if len(state.PeerCertificates) == 0 {
		return "", localize.Error("error.node_tls_no_peer_certificate")
	}
	return FormatCertFingerprint(state.PeerCertificates[0]), nil
}
