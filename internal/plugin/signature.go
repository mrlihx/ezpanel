package plugin

import (
	"crypto/ed25519"
	"crypto/x509"
	"encoding/pem"
	"os"
	"path/filepath"

	"ezpanel/internal/localize"
)

// 管理员单独部署可信公钥。ZIP 和签名均不能自行登记公钥。
func (m *Module) verifySignature(id string, digest, signature []byte) (bool, error) {
	data, err := os.ReadFile(filepath.Join(m.packages(), ".trusted-keys", id+".pub"))
	if os.IsNotExist(err) {
		if len(signature) != 0 {
			return false, localize.Error("error.this_plugin_has_not_registered_a_trusted")
		}
		return false, nil
	}
	if err != nil {
		return false, localize.Error("error.failed_to_read_trusted_public_key_for")
	}
	if len(signature) != ed25519.SignatureSize {
		return false, localize.Error("error.this_plugin_requests_an_ed25519_signature_file")
	}
	block, _ := pem.Decode(data)
	if block == nil || block.Type != "PUBLIC KEY" {
		return false, localize.Error("error.a_trusted_public_key_must_be_an")
	}
	key, err := x509.ParsePKIXPublicKey(block.Bytes)
	public, ok := key.(ed25519.PublicKey)
	if err != nil || !ok {
		return false, localize.Error("error.a_trusted_public_key_must_be_an")
	}
	if !ed25519.Verify(public, digest, signature) {
		return false, localize.Error("error.plugin_signature_mismatch_check_release_package")
	}
	return true, nil
}
