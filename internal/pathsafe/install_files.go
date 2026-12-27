package pathsafe

import (
	"bytes"
	"crypto/x509"
	"encoding/pem"
	"io"
	"os"
	"path/filepath"
	"strings"
)

func (p *Policy) sensitive(path string) bool {
	if !p.InInstall(path) {
		return false
	}
	relative, _ := filepath.Rel(p.install, path)
	parts := strings.Split(strings.ToLower(relative), string(filepath.Separator))
	if parts[0] == "data" && len(parts) > 1 {
		switch parts[1] {
		case "logs", "task-logs", "certs", "panel-ssl":
		default:
			return true
		}
	}
	if parts[0] == ".snapshots" || parts[0] == "trash" || parts[0] == "tmp" && len(parts) > 1 && parts[1] == "file-uploads" {
		return true
	}
	for _, part := range parts {
		switch part {
		case ".state", ".private", ".ssh", ".gnupg", ".aws", ".kube", ".docker", ".git", "credentials", "secrets":
			return true
		}
	}
	name := parts[len(parts)-1]
	if name == ".env" || strings.HasPrefix(name, ".env.") || strings.HasPrefix(name, "panel.db-") || strings.HasPrefix(name, "waf.db-") {
		return true
	}
	switch name {
	case "config.yaml", "panel.db", "waf.db", "root-password", "credentials.json", "secrets.json", "password", "authorized_keys", "id_rsa", "id_ed25519", "privkey.pem", "private.pem", "key.pem", "ca-key.pem", "server-key.pem", "client-key.pem":
		return true
	}
	if parts[0] == "data" && len(parts) > 1 && (parts[1] == "certs" || parts[1] == "panel-ssl") {
		return !publicCertificate(path)
	}
	switch filepath.Ext(name) {
	case ".key", ".p12", ".pfx", ".jks", ".keytab":
		return true
	case ".pem", ".crt", ".cer":
		return !publicCertificate(path)
	}
	return false
}

// PEM 文件可能同时包含证书和私钥，只放行纯证书。
func publicCertificate(path string) bool {
	info, err := os.Stat(path)
	if os.IsNotExist(err) || err == nil && info.IsDir() {
		return true
	}
	const maxCertificateSize = 1 << 20
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxCertificateSize {
		return false
	}
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxCertificateSize+1))
	if err != nil || len(data) > maxCertificateSize {
		return false
	}
	if _, err = x509.ParseCertificate(data); err == nil {
		return true
	}
	data = bytes.TrimSpace(data)
	if len(data) == 0 {
		return false
	}
	for len(data) > 0 {
		if !bytes.HasPrefix(data, []byte("-----BEGIN CERTIFICATE-----")) {
			return false
		}
		block, rest := pem.Decode(data)
		if block == nil || block.Type != "CERTIFICATE" {
			return false
		}
		if _, err = x509.ParseCertificate(block.Bytes); err != nil {
			return false
		}
		data = bytes.TrimSpace(rest)
	}
	return true
}
