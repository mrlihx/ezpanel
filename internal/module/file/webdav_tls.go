package file

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"ezpanel/internal/pathsafe"
	"ezpanel/internal/store"
)

const webDAVCertificateMarker = "# ezpanel-webdav-certificate "

var webDAVTLSConfig = regexp.MustCompile(`(?m)^    (?:# ezpanel-webdav-certificate ([^\s]+)\n    )?ssl_certificate ("(?:[^"\\]|\\.)+");\n[ \t]*ssl_certificate_key ("(?:[^"\\]|\\.)+");$`)

func (m *Module) ApplyRenewedWebDAVCertificate(ctx context.Context, id string) error {
	r := m.webDAV
	if r == nil {
		return nil
	}
	var origins []string
	db := r.db.WithContext(ctx)
	if err := db.Model(&webDAVShare{}).Distinct().Where("origin LIKE ?", "https://%").Pluck("origin", &origins).Error; err != nil || len(origins) == 0 {
		return err
	}
	return r.packages.ApplicationChange("openresty", func() (err error) {
		var row store.Certificate
		if err := db.First(&row, "id = ?", id).Error; err != nil {
			return err
		}
		key, err := store.Decrypt(r.cfg.Current().AESKey, row.KeyEnc)
		if err != nil {
			return err
		}
		pair, err := tls.X509KeyPair([]byte(row.Certificate), []byte(key))
		if err != nil {
			return err
		}
		leaf, err := x509.ParseCertificate(pair.Certificate[0])
		if err != nil {
			return err
		}
		root := filepath.Join(r.cfg.Layout().OpenRestyDir(), "panel-webdav")
		previous := make(map[string][]byte)
		replace := func(path string, before, after []byte) error {
			if bytes.Equal(before, after) {
				return nil
			}
			previous[path] = before
			return os.WriteFile(path, after, 0600)
		}
		defer func() {
			if err == nil || len(previous) == 0 {
				return
			}
			for path, data := range previous {
				err = errors.Join(err, os.WriteFile(path, data, 0600))
			}
			err = errors.Join(err, r.reload(context.WithoutCancel(ctx)))
		}()
		for _, address := range origins {
			origin, parseErr := url.Parse(address)
			if parseErr != nil || leaf.VerifyHostname(origin.Hostname()) != nil {
				continue
			}
			conf := r.originConfig(webDAVOriginID(address))
			config, err := os.ReadFile(conf)
			if err != nil {
				if errors.Is(err, os.ErrNotExist) {
					continue
				}
				return err
			}
			binding := webDAVTLSConfig.FindSubmatch(config)
			if binding == nil || (len(binding[1]) != 0 && string(binding[1]) != id) {
				continue
			}
			certPath, certErr := strconv.Unquote(string(binding[2]))
			keyPath, keyErr := strconv.Unquote(string(binding[3]))
			if certErr != nil || keyErr != nil || !pathsafe.Contains(root, certPath) ||
				filepath.Base(certPath) != "fullchain.pem" || keyPath != filepath.Join(filepath.Dir(certPath), "private.key") {
				continue
			}
			current, err := os.ReadFile(certPath)
			if err != nil {
				return err
			}
			if len(binding[1]) == 0 {
				// 旧入口没有证书 ID，只接管同一组域名的现有证书。
				block, _ := pem.Decode(current)
				if block == nil {
					continue
				}
				old, err := x509.ParseCertificate(block.Bytes)
				if err != nil || len(old.IPAddresses) != len(leaf.IPAddresses) ||
					!slices.Equal(slices.Sorted(slices.Values(old.DNSNames)), slices.Sorted(slices.Values(leaf.DNSNames))) {
					continue
				}
				for _, ip := range old.IPAddresses {
					if !slices.ContainsFunc(leaf.IPAddresses, ip.Equal) {
						old = nil
						break
					}
				}
				if old == nil || old.NotAfter.After(leaf.NotAfter) {
					continue
				}
				marker := "    " + webDAVCertificateMarker + id + "\n"
				content := strings.Replace(string(config), string(binding[0]), marker+string(binding[0]), 1)
				if err := replace(conf, config, []byte(content)); err != nil {
					return err
				}
			}
			currentKey, err := os.ReadFile(keyPath)
			if err != nil {
				return err
			}
			if err := replace(certPath, current, []byte(row.Certificate)); err != nil {
				return err
			}
			if err := replace(keyPath, currentKey, []byte(key)); err != nil {
				return err
			}
		}
		if len(previous) > 0 {
			return r.reload(ctx)
		}
		return nil
	})
}
