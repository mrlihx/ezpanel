package certificate

import (
	"crypto/x509"
	_ "embed"
	"encoding/pem"
	"time"

	"ezpanel/internal/store"
)

// 根证书来自 https://letsencrypt.org/certificates/，用于识别外部导入的证书链。
//
//go:embed letsencrypt_roots.pem
var letsEncryptRootsPEM []byte

var letsEncryptRoots = func() *x509.CertPool {
	pool := x509.NewCertPool()
	pool.AppendCertsFromPEM(letsEncryptRootsPEM)
	return pool
}()

func certificateCanRenew(row store.Certificate) bool {
	if row.Source == "letsencrypt" {
		return true
	}
	if row.Source != "import" {
		return false
	}
	block, chain := pem.Decode([]byte(row.Certificate))
	if block == nil || block.Type != "CERTIFICATE" {
		return false
	}
	leaf, err := x509.ParseCertificate(block.Bytes)
	if err != nil || len(leaf.IPAddresses) != 0 {
		return false
	}
	switch keyAlgorithm(leaf.PublicKey) {
	case "rsa2048", "rsa4096", "ecdsa256", "ecdsa384":
	default:
		return false
	}
	if _, _, err := validateOrder(leaf.DNSNames, "", "dns-01", "", true); err != nil {
		return false
	}
	intermediates := x509.NewCertPool()
	intermediates.AppendCertsFromPEM(chain)
	_, err = leaf.Verify(x509.VerifyOptions{
		Roots: letsEncryptRoots, Intermediates: intermediates,
		// 证书过期后仍可接管，按签发时的证书链验证来源。
		CurrentTime: leaf.NotBefore.Add(time.Second),
	})
	return err == nil
}
