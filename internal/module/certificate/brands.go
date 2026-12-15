package certificate

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"ezpanel/internal/auth"
	"ezpanel/internal/response"
	"ezpanel/internal/store"
	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/acme"
	"gorm.io/gorm"
)

const (
	BrandLetsEncrypt = "letsencrypt"
	BrandZeroSSL     = "zerossl"
	BrandLiteSSL     = "litessl"
	BrandGoogle      = "google"
)

type brandSpec struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	DirectoryURL string `json:"directoryUrl"`
	RequiresEAB  bool   `json:"requiresEab"`
	GuideURL     string `json:"guideUrl"`
	Description  string `json:"description"`
}

var supportedBrands = []brandSpec{
	{
		ID:           BrandLetsEncrypt,
		Name:         "Let's Encrypt",
		DirectoryURL: acme.LetsEncryptURL,
		RequiresEAB:  false,
		GuideURL:     "https://letsencrypt.org/docs/",
		Description:  "免费公共 CA，无需配置 EAB 凭据，默认即可使用。",
	},
	{
		ID:           BrandZeroSSL,
		Name:         "ZeroSSL",
		DirectoryURL: "https://acme.zerossl.com/v2/DV90",
		RequiresEAB:  true,
		GuideURL:     "https://app.zerossl.com/developer",
		Description:  "ZeroSSL ACME 服务，需在 ZeroSSL 开发者后台生成 EAB KID 与 HMAC Key。",
	},
	{
		ID:           BrandLiteSSL,
		Name:         "LiteSSL",
		DirectoryURL: "https://acme.litessl.com/acme/v2/directory",
		RequiresEAB:  true,
		GuideURL:     "https://freessl.cn/acme-deploy",
		Description:  "LiteSSL（FreeSSL）ACME 服务，需在控制台获取 EAB KID 与 HMAC Key。",
	},
	{
		ID:           BrandGoogle,
		Name:         "Google Trust Services",
		DirectoryURL: "https://dv.acme-v02.api.pki.goog/directory",
		RequiresEAB:  true,
		GuideURL:     "https://cloud.google.com/certificate-manager/docs/public-ca-tutorial",
		Description:  "Google Trust Services（Public CA）ACME 服务，需通过 Google Cloud 获取 EAB KID 与 HMAC Key。",
	},
}

type CertificateBrandConfig struct {
	Brand      string    `gorm:"primaryKey;size:32" json:"brand"`
	EabKID     string    `gorm:"size:256" json:"eabKid"`
	EabHMACEnc string    `gorm:"type:text" json:"-"`
	UpdatedAt  time.Time `json:"updatedAt"`
}

func (CertificateBrandConfig) TableName() string { return "certificate_brands" }

type CertificateOrderBrand struct {
	OrderID string `gorm:"primaryKey;size:64"`
	Brand   string `gorm:"size:32;not null"`
}

func (CertificateOrderBrand) TableName() string { return "certificate_order_brands" }

type brandView struct {
	brandSpec
	Configured bool   `json:"configured"`
	EabKID     string `json:"eabKid"`
	EabHMAC    string `json:"eabHmac"`
	UpdatedAt  string `json:"updatedAt,omitempty"`
}

func findBrandSpec(id string) (brandSpec, bool) {
	id = strings.ToLower(strings.TrimSpace(id))
	if id == "" {
		id = BrandLetsEncrypt
	}
	for _, b := range supportedBrands {
		if b.ID == id {
			return b, true
		}
	}
	return brandSpec{}, false
}

func decodeEABKey(raw string) ([]byte, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil, errors.New("EAB HMAC Key 不能为空")
	}
	if b, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(s, "=")); err == nil && len(b) > 0 {
		return b, nil
	}
	if b, err := base64.URLEncoding.DecodeString(s); err == nil && len(b) > 0 {
		return b, nil
	}
	if b, err := base64.StdEncoding.DecodeString(s); err == nil && len(b) > 0 {
		return b, nil
	}
	return nil, errors.New("EAB HMAC Key 格式无效（需为 Base64 / Base64URL 编码）")
}

func randomACMEEmail(domains []string) string {
	var b [4]byte
	_, _ = rand.Read(b[:])
	tag := hex.EncodeToString(b[:])
	host := "ezpanel.local"
	for _, d := range domains {
		d = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(d)), "*.")
		if d != "" && strings.Contains(d, ".") {
			host = d
			break
		}
	}
	return "ssl-" + tag + "@" + host
}

func (m *Module) ensureBrandTables() {
	if m.db != nil {
		_ = m.db.AutoMigrate(&CertificateBrandConfig{}, &CertificateOrderBrand{})
	}
}

func (m *Module) loadBrandEAB(ctx context.Context, brandID string) (kid string, hmacKey []byte, err error) {
	var cfg CertificateBrandConfig
	if err := m.db.WithContext(ctx).First(&cfg, "brand = ?", brandID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return "", nil, errors.New("请先在「安全 → SSL 证书 → 证书品牌」中配置该品牌的 EAB 凭据")
		}
		return "", nil, err
	}
	kid = strings.TrimSpace(cfg.EabKID)
	if kid == "" || strings.TrimSpace(cfg.EabHMACEnc) == "" {
		return "", nil, errors.New("请先在「安全 → SSL 证书 → 证书品牌」中配置完整的 EAB KID 与 HMAC Key")
	}
	plainHMAC, err := store.Decrypt(m.cfg.Current().AESKey, cfg.EabHMACEnc)
	if err != nil {
		return "", nil, errors.New("读取证书品牌 EAB 凭据失败")
	}
	keyBytes, err := decodeEABKey(plainHMAC)
	if err != nil {
		return "", nil, err
	}
	return kid, keyBytes, nil
}

func (m *Module) saveOrderBrand(orderID, brand string) error {
	if brand == "" || brand == BrandLetsEncrypt {
		return nil
	}
	return m.db.Save(&CertificateOrderBrand{OrderID: orderID, Brand: brand}).Error
}

func (m *Module) orderBrand(ctx context.Context, orderID string) string {
	var row CertificateOrderBrand
	if err := m.db.WithContext(ctx).First(&row, "order_id = ?", orderID).Error; err == nil && row.Brand != "" {
		return row.Brand
	}
	return BrandLetsEncrypt
}

func (m *Module) latestOrderBrand(ctx context.Context, certificateID string) string {
	var brand string
	err := m.db.WithContext(ctx).Table("certificate_orders AS o").
		Select("COALESCE(b.brand, '')").
		Joins("LEFT JOIN certificate_order_brands AS b ON b.order_id = o.id").
		Where("o.certificate_id = ?", certificateID).
		Order("o.created_at DESC, o.id DESC").Limit(1).Scan(&brand).Error
	if err == nil && brand != "" {
		return brand
	}
	return BrandLetsEncrypt
}

func (m *Module) listBrands(c *gin.Context) {
	var rows []CertificateBrandConfig
	_ = m.db.WithContext(c.Request.Context()).Find(&rows).Error
	byID := make(map[string]CertificateBrandConfig, len(rows))
	for _, r := range rows {
		byID[r.Brand] = r
	}
	isAdmin := auth.Current(c).IsAdminSession()
	out := make([]brandView, 0, len(supportedBrands))
	for _, spec := range supportedBrands {
		v := brandView{
			brandSpec:  spec,
			Configured: !spec.RequiresEAB,
		}
		if cfg, ok := byID[spec.ID]; ok {
			v.EabKID = cfg.EabKID
			if cfg.EabKID != "" && cfg.EabHMACEnc != "" {
				v.Configured = true
				if isAdmin {
					if plain, err := store.Decrypt(m.cfg.Current().AESKey, cfg.EabHMACEnc); err == nil {
						v.EabHMAC = plain
					}
				}
			}
			if !cfg.UpdatedAt.IsZero() {
				v.UpdatedAt = cfg.UpdatedAt.UTC().Format(time.RFC3339)
			}
		}
		out = append(out, v)
	}
	response.OK(c, out)
}

func (m *Module) saveBrand(c *gin.Context) {
	if !auth.RequireAdminSession(c) {
		return
	}
	spec, ok := findBrandSpec(c.Param("brand"))
	if !ok || !spec.RequiresEAB {
		response.Fail(c, response.Invalid, "该证书品牌无需或不支持配置 EAB 凭据")
		return
	}
	var in struct {
		EabKID  string `json:"eabKid"`
		EabHMAC string `json:"eabHmac"`
	}
	if !response.Bind(c, &in) {
		return
	}
	kid := strings.TrimSpace(in.EabKID)
	hmacRaw := strings.TrimSpace(in.EabHMAC)
	if kid == "" && hmacRaw == "" {
		// 允许清空已保存的 EAB 配置。
		_ = m.db.WithContext(c.Request.Context()).Delete(&CertificateBrandConfig{}, "brand = ?", spec.ID).Error
		response.OK(c, gin.H{"brand": spec.ID, "configured": false})
		return
	}
	if kid == "" || hmacRaw == "" {
		response.Fail(c, response.Invalid, "请同时填写 EAB KID 与 EAB HMAC Key")
		return
	}
	if _, err := decodeEABKey(hmacRaw); err != nil {
		response.Fail(c, response.Invalid, err.Error())
		return
	}
	enc, err := store.Encrypt(m.cfg.Current().AESKey, hmacRaw)
	if err != nil {
		response.Fail(c, response.Internal, "加密保存 EAB 凭据失败")
		return
	}
	row := CertificateBrandConfig{
		Brand:      spec.ID,
		EabKID:     kid,
		EabHMACEnc: enc,
		UpdatedAt:  time.Now().UTC(),
	}
	if err := m.db.WithContext(c.Request.Context()).Save(&row).Error; err != nil {
		response.Fail(c, response.Internal, "保存证书品牌配置失败")
		return
	}
	// 清空旧品牌 ACME 账号缓存 URI，确保新 EAB 凭据在下次申请时重新注册。
	_ = m.db.WithContext(c.Request.Context()).Where("email LIKE ?", spec.ID+":%").Delete(&store.ACMEAccount{}).Error
	response.OK(c, gin.H{"brand": spec.ID, "configured": true})
}
