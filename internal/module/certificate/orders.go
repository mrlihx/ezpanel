package certificate

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/mail"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"ezpanel/internal/auth"
	"ezpanel/internal/localize"
	"ezpanel/internal/response"
	"ezpanel/internal/store"
	"ezpanel/internal/task"
	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/acme"
	"gorm.io/gorm"
)

type challenge struct {
	Domain     string `json:"domain"`
	Type       string `json:"type"`
	RecordName string `json:"recordName"`
	Value      string `json:"value"`
}

var acmeDomainLabel = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$`)
var acmeHTTPToken = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)

func orderView(row store.CertificateOrder, brand, dnsProvider string, locale localize.Locale) gin.H {
	var domains []string
	var challenges []challenge
	_ = json.Unmarshal([]byte(row.Domains), &domains)
	_ = json.Unmarshal([]byte(row.Challenges), &challenges)
	if challenges == nil {
		challenges = []challenge{}
	}
	return gin.H{"id": row.ID, "domains": domains, "email": row.Email, "method": row.Method, "algorithm": row.Algorithm, "brand": brand, "dnsProvider": dnsProvider, "autoDeploy": row.AutoDeploy, "siteId": row.SiteID, "status": row.Status, "error": locale.Record(row.Error), "certificateId": row.CertificateID, "taskId": row.TaskID, "challenges": challenges, "createdAt": row.CreatedAt}
}
func (m *Module) orders(c *gin.Context) {
	q := m.db.Model(&store.CertificateOrder{})
	if site := c.Query("siteId"); site != "" {
		q = q.Where("site_id = ?", site)
	}
	// 面板重启后任务已中断，订单同步显示失败，允许重新申请。
	if err := m.reconcileOrders(); err != nil {
		fail(c, err)
		return
	}
	var rows []store.CertificateOrder
	if err := q.Order("CASE WHEN status = 'pending' THEN 0 ELSE 1 END, created_at DESC, id DESC").Limit(100).Find(&rows).Error; err != nil {
		fail(c, err)
		return
	}
	orderIDs := make([]string, 0, len(rows))
	for _, row := range rows {
		orderIDs = append(orderIDs, row.ID)
	}
	dnsMap := make(map[string]string, len(orderIDs))
	brandMap := make(map[string]string, len(orderIDs))
	if len(orderIDs) > 0 {
		var dnsRows []struct {
			OrderID  string `gorm:"column:order_id"`
			PluginID string `gorm:"column:plugin_id"`
		}
		_ = m.db.WithContext(c.Request.Context()).Table("certificate_order_dns_providers").
			Select("order_id, plugin_id").Where("order_id IN ?", orderIDs).Find(&dnsRows).Error
		for _, r := range dnsRows {
			dnsMap[r.OrderID] = r.PluginID
		}
		var brandRows []CertificateOrderBrand
		_ = m.db.WithContext(c.Request.Context()).Where("order_id IN ?", orderIDs).Find(&brandRows).Error
		for _, r := range brandRows {
			if r.Brand != "" {
				brandMap[r.OrderID] = r.Brand
			}
		}
	}
	out := make([]gin.H, 0, len(rows))
	for _, row := range rows {
		brand := brandMap[row.ID]
		if brand == "" {
			brand = BrandLetsEncrypt
		}
		out = append(out, orderView(row, brand, dnsMap[row.ID], localize.FromRequest(c.Request)))
	}
	response.OK(c, gin.H{"list": out})
}
func (m *Module) order(c *gin.Context) {
	var row store.CertificateOrder
	if err := m.db.First(&row, "id = ?", c.Param("id")).Error; err != nil {
		fail(c, err)
		return
	}
	dnsProv, _ := m.dnsProvider(c.Request.Context(), row.ID)
	view := orderView(row, m.orderBrand(c.Request.Context(), row.ID), dnsProv, localize.FromRequest(c.Request))
	if row.Status != "creating" && row.Status != "pending" && row.Status != "issuing" {
		var pending []store.Setting
		if err := m.db.WithContext(c.Request.Context()).
			Where("key LIKE ? AND json_extract(value, '$.OrderID') = ?", acmeDNSCleanupPrefix+"%", row.ID).Find(&pending).Error; err != nil {
			fail(c, err)
			return
		}
		var records []DNSRecord
		for _, item := range pending {
			var cleanup acmeDNSCleanup
			if err := json.Unmarshal([]byte(item.Value), &cleanup); err == nil {
				records = append(records, cleanup.Record)
			}
		}
		view["dnsCleanupRecords"] = records
	}
	response.OK(c, view)
}
func validateOrder(domains []string, email, method, site string, terms bool) ([]string, string, error) {
	if !terms {
		return nil, "", localize.Error("error.please_agree_to_let_s_encrypt_service")
	}
	trimmedEmail := strings.TrimSpace(email)
	if trimmedEmail != "" {
		address, err := mail.ParseAddress(trimmedEmail)
		if err != nil || address.Address != trimmedEmail || len(trimmedEmail) > 254 {
			return nil, "", localize.Error("error.enter_a_valid_contact_email_address")
		}
		trimmedEmail = address.Address
	}
	if method != "http-01" && method != "dns-01" {
		return nil, "", localize.Error("error.authentication_method_invalid")
	}
	if len(domains) < 1 || len(domains) > 100 {
		return nil, "", localize.Error("error.1_to_100_domain_names_per_certificate")
	}
	seen := map[string]bool{}
	names := []string{}
	for _, domain := range domains {
		domain = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(domain), "."))
		host := strings.TrimPrefix(domain, "*.")
		if strings.HasPrefix(domain, "*.") && method != "dns-01" {
			return nil, "", localize.Error("error.certificate_for_a_pan_domain_name_please")
		}
		if len(host) > 253 || !strings.Contains(host, ".") || net.ParseIP(host) != nil {
			return nil, "", localize.Error("error.please_enter_a_valid_public_domain_name")
		}
		for _, label := range strings.Split(host, ".") {
			if !acmeDomainLabel.MatchString(label) {
				return nil, "", localize.Error("error.domain_name_format_is_invalid_use_the")
			}
		}
		if !seen[domain] {
			seen[domain] = true
			names = append(names, domain)
		}
	}
	return names, trimmedEmail, nil
}
func (m *Module) createOrder(c *gin.Context) {
	var in struct {
		Domains            []string `json:"domains"`
		Email              string   `json:"email"`
		Method             string   `json:"method"`
		Algorithm          string   `json:"algorithm"`
		Brand              string   `json:"brand"`
		SiteID             string   `json:"siteId"`
		RenewalID          string   `json:"renewalId"`
		AcceptTerms        bool     `json:"acceptTerms"`
		DNSProvider        string   `json:"dnsProvider"`
		InheritDNSProvider bool     `json:"inheritDNSProvider"`
	}
	if !response.Bind(c, &in) {
		return
	}
	if len(in.Domains) > 0 {
		c.Set("panel.auditName", strings.Join(in.Domains, ", "))
	}
	if in.Algorithm == "" {
		in.Algorithm = "rsa2048"
	}
	if in.RenewalID != "" && strings.TrimSpace(in.Brand) == "" {
		in.Brand = m.latestOrderBrand(c.Request.Context(), in.RenewalID)
	}
	spec, ok := findBrandSpec(in.Brand)
	if !ok {
		response.FailEvent(c, response.Invalid, "certificate.brand_unsupported")
		return
	}
	if spec.RequiresEAB {
		if _, _, err := m.loadBrandEAB(c.Request.Context(), spec.ID); err != nil {
			response.FailError(c, response.Invalid, err)
			return
		}
	}

	switch in.Algorithm {
	case "rsa2048", "rsa4096", "ecdsa256", "ecdsa384":
	default:
		response.FailEvent(c, response.Invalid, "api.certificate_algorithm_invalid")
		return
	}
	domains, email, err := validateOrder(in.Domains, in.Email, in.Method, in.SiteID, in.AcceptTerms)
	if err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	autoDeploy := false
	if in.RenewalID != "" {
		var previous store.Certificate
		if err = m.db.First(&previous, "id = ?", in.RenewalID).Error; err != nil {
			fail(c, err)
			return
		}
		if previous.Source != "letsencrypt" {
			if !auth.RequireAdminSession(c) {
				return
			}
			if !certificateCanRenew(previous) {
				response.FailEvent(c, response.Invalid, "api.imported_certificate_renewal_unsupported")
				return
			}
			autoDeploy = true
		}
		if in.Algorithm != certificateAlgorithm(previous) {
			response.FailEvent(c, response.Invalid, "api.recontinue_the_original_certificate_algorithm")
			return
		}
		var pending int64
		if err = m.db.Model(&store.CertificateOrder{}).Where("renewal_id = ? AND status IN ?", previous.ID, []string{"creating", "pending", "issuing"}).Count(&pending).Error; err != nil {
			fail(c, err)
			return
		}
		if pending > 0 {
			response.FailEvent(c, response.Conflict, "api.requests_for_renewal_are_in_progress_please")
			return
		}
		// 续签保持原域名，避免同一记录变更覆盖范围后破坏已部署站点。
		var prior []string
		_ = json.Unmarshal([]byte(previous.Domains), &prior)
		prior, _, err = validateOrder(prior, "", "dns-01", "", true)
		if err != nil || len(prior) != len(domains) {
			response.FailEvent(c, response.Invalid, "api.renewal_cannot_change_certificate_domains_create_a")
			return
		}
		allowed := map[string]bool{}
		for _, name := range prior {
			allowed[name] = true
		}
		for _, name := range domains {
			if !allowed[name] {
				response.FailEvent(c, response.Invalid, "api.renewal_cannot_change_certificate_domains_create_a")
				return
			}
		}
	}
	if in.InheritDNSProvider && in.Method == "dns-01" && in.RenewalID != "" && in.DNSProvider == "" {
		in.DNSProvider, err = m.latestDNSProvider(c.Request.Context(), in.RenewalID)
		if err != nil {
			fail(c, err)
			return
		}
	}
	if in.DNSProvider != "" && (in.Method != "dns-01" || m.dnsProviders == nil || !m.dnsProviders.DNSProviderReady(in.DNSProvider)) {
		response.FailEvent(c, response.Invalid, "api.please_select_the_running_dns_validation_plugin")
		return
	}
	encoded, _ := json.Marshal(domains)
	now := time.Now().UTC()
	row := store.CertificateOrder{ID: store.ID(), Domains: string(encoded), Email: email, Method: in.Method, Algorithm: in.Algorithm, SiteID: in.SiteID, RenewalID: in.RenewalID, AutoDeploy: autoDeploy, Status: "creating", Challenges: "[]", CreatedAt: now, UpdatedAt: now}
	if err = m.createOrderRecord(row, in.DNSProvider); err != nil {
		fail(c, err)
		return
	}
	if err = m.saveOrderBrand(row.ID, spec.ID); err != nil {
		fail(c, err)
		return
	}
	m.submitOrder(c, row, false)
}
func (m *Module) completeOrder(c *gin.Context) {
	var row store.CertificateOrder
	if err := m.db.First(&row, "id = ?", c.Param("id")).Error; err != nil {
		fail(c, err)
		return
	}
	if row.Status != "pending" || row.Method != "dns-01" {
		response.FailEvent(c, response.Invalid, "api.only_applications_awaiting_dns_records_can_be")
		return
	}
	m.submitOrder(c, row, true)
}
func orderLock(row store.CertificateOrder) string {
	if row.RenewalID != "" {
		return "certificate:" + row.RenewalID
	}
	return "certificate-order:" + row.ID
}

func (m *Module) cancelOrder(c *gin.Context) {
	var row store.CertificateOrder
	db := m.db.WithContext(c.Request.Context())
	if err := db.Take(&row, "id = ?", c.Param("id")).Error; err != nil {
		fail(c, err)
		return
	}
	release, err := m.tasks.Acquire(orderLock(row))
	if err != nil {
		fail(c, err)
		return
	}
	defer release()
	result := db.Model(&row).Where("status = ? AND method = ?", "pending", "dns-01").
		Updates(map[string]any{"status": "cancelled", "error": "", "challenges": "[]", "updated_at": time.Now().UTC()})
	if result.Error != nil {
		fail(c, result.Error)
		return
	}
	if result.RowsAffected == 0 {
		response.FailEvent(c, response.Conflict, "api.only_the_application_still_awaiting_dns_validation")
		return
	}
	response.OK(c, nil)
}

func (m *Module) submitOrder(c *gin.Context, row store.CertificateOrder, complete bool) {
	target := row.Email
	if target == "" {
		target = row.ID
	}
	id, err := m.tasks.Submit(task.Meta{Module: "certificate", Action: "issue", Target: target, ResourceID: row.ID, Username: auth.Current(c).User.Username, IP: m.auth.ClientIP(c), LockKey: orderLock(row)}, func(ctx context.Context, log *task.Log) (any, error) {
		ctx, cancel := context.WithTimeout(ctx, 15*time.Minute)
		defer cancel()
		if complete {
			var current store.CertificateOrder
			if err := m.db.WithContext(ctx).Select("status").Take(&current, "id = ?", row.ID).Error; err != nil {
				return nil, err
			}
			if current.Status != row.Status {
				return nil, localize.Error("error.certificate_application_status_changed_please_refresh_and")
			}
		}
		var err error
		if row.AutoDeploy && row.CertificateID != "" {
			err = m.deployIssued(ctx, row, log)
		} else {
			err = m.issue(ctx, row.ID, complete, log)
		}
		m.reportRenewal(row, log.TaskID(), err)
		if err != nil {
			_ = m.db.Model(&store.CertificateOrder{}).Where("id = ?", row.ID).Updates(map[string]any{"status": "failed", "error": localize.StoreError(err), "updated_at": time.Now().UTC()}).Error
			log.Error(err)
			return nil, err
		}
		return gin.H{"orderId": row.ID}, nil
	})
	if err != nil {
		if !complete {
			_ = m.db.Model(&row).Updates(map[string]any{"status": "failed", "error": localize.StoreError(err)}).Error
		}
		fail(c, err)
		return
	}
	if err = m.db.Model(&store.CertificateOrder{}).Where("id = ?", row.ID).Update("task_id", id).Error; err != nil {
		fail(c, err)
		return
	}
	c.Set("panel.taskSubmitted", true)
	response.OK(c, gin.H{"taskId": id, "orderId": row.ID})
}
func (m *Module) client(ctx context.Context, email, brand string) (*acme.Client, error) {
	m.accountMu.Lock()
	defer m.accountMu.Unlock()
	spec, ok := findBrandSpec(brand)
	if !ok {
		spec = supportedBrands[0]
	}
	accountKey := strings.TrimSpace(email)
	if accountKey == "" {
		accountKey = "__default__"
	}
	if spec.ID != BrandLetsEncrypt {
		accountKey = spec.ID + ":" + accountKey
	}
	var account store.ACMEAccount
	err := m.db.First(&account, "email = ?", accountKey).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		key, e := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if e != nil {
			return nil, e
		}
		der, e := x509.MarshalPKCS8PrivateKey(key)
		if e != nil {
			return nil, e
		}
		encrypted, e := store.Encrypt(m.cfg.AESKey, string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})))
		if e != nil {
			return nil, e
		}
		account = store.ACMEAccount{Email: accountKey, KeyEnc: encrypted}
		if e = m.db.Create(&account).Error; e != nil {
			return nil, e
		}
	} else if err != nil {
		return nil, err
	}
	secret, err := store.Decrypt(m.cfg.AESKey, account.KeyEnc)
	if err != nil {
		return nil, err
	}
	block, _ := pem.Decode([]byte(secret))
	if block == nil {
		return nil, localize.Error("error.acme_account_private_key_format_invalid")
	}
	key, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, err
	}
	signer, ok := key.(crypto.Signer)
	if !ok {
		return nil, localize.Error("error.acme_account_private_key_not_available")
	}
	client := &acme.Client{Key: signer, KID: acme.KeyID(account.URI), DirectoryURL: spec.DirectoryURL, HTTPClient: &http.Client{Timeout: 45 * time.Second}, UserAgent: "ezpanel"}
	if account.URI == "" {
		var contact []string
		if trimmed := strings.TrimSpace(email); trimmed != "" {
			contact = []string{"mailto:" + trimmed}
		}
		acct := &acme.Account{Contact: contact}
		if spec.RequiresEAB {
			kid, hmacKey, eabErr := m.loadBrandEAB(ctx, spec.ID)
			if eabErr != nil {
				return nil, eabErr
			}
			acct.ExternalAccountBinding = &acme.ExternalAccountBinding{
				KID: kid,
				Key: hmacKey,
			}
		}
		registered, e := client.Register(ctx, acct, acme.AcceptTOS)
		if e != nil {
			return nil, e
		}
		account.URI = registered.URI
		if e = m.db.Save(&account).Error; e != nil {
			return nil, e
		}
		client.KID = acme.KeyID(account.URI)
	}
	return client, nil
}
func (m *Module) issue(ctx context.Context, id string, complete bool, log *task.Log) error {
	var row store.CertificateOrder
	if err := m.db.First(&row, "id = ?", id).Error; err != nil {
		return err
	}
	if err := m.db.Model(&store.CertificateOrder{}).Where("id = ?", id).Update("task_id", log.TaskID()).Error; err != nil {
		return err
	}
	var domains []string
	_ = json.Unmarshal([]byte(row.Domains), &domains)
	provider, err := m.dnsProvider(ctx, id)
	if err != nil {
		return err
	}
	if provider != "" && (m.dnsProviders == nil || !m.dnsProviders.DNSProviderReady(provider)) {
		return localize.Error("error.dns_validation_plugin_not_running")
	}
	brandID := m.orderBrand(ctx, id)
	spec, _ := findBrandSpec(brandID)
	brandName := spec.Name
	if brandName == "" {
		brandName = "Let's Encrypt"
	}
	client, err := m.client(ctx, row.Email, brandID)
	if err != nil {
		return err
	}
	root := ""
	if row.Method == "http-01" {
		if m.prepareHTTP == nil {
			return localize.Error("error.for_http_verification_of_unconnected_website_service")
		}
		var cleanup func()
		root, cleanup, err = m.prepareHTTP(ctx, row.SiteID, domains)
		if err != nil {
			return err
		}
		if cleanup != nil {
			defer cleanup()
		}
	}
	var order *acme.Order
	log.Event(localize.New("certificate.log.application_start", brandName, strings.Join(domains, ", "), row.Method, row.Algorithm))
	if row.OrderURI == "" {
		order, err = client.AuthorizeOrder(ctx, acme.DomainIDs(domains...))
		if err != nil {
			return err
		}
		log.Event(localize.New("certificate.log.order_created", brandName, order.URI))
		var key crypto.Signer
		var e error
		switch row.Algorithm {
		case "rsa2048":
			key, e = rsa.GenerateKey(rand.Reader, 2048)
		case "rsa4096":
			key, e = rsa.GenerateKey(rand.Reader, 4096)
		case "ecdsa384":
			key, e = ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
		default:
			key, e = ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		}
		if e != nil {
			return e
		}
		der, e := x509.MarshalPKCS8PrivateKey(key)
		if e != nil {
			return e
		}
		row.KeyEnc, e = store.Encrypt(m.cfg.AESKey, string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})))
		if e != nil {
			return e
		}
		row.OrderURI = order.URI
		row.AccountURI = string(client.KID)
		if err = m.db.Model(&store.CertificateOrder{}).Where("id = ?", id).Updates(map[string]any{"order_uri": row.OrderURI, "account_uri": row.AccountURI, "key_enc": row.KeyEnc}).Error; err != nil {
			return err
		}
	} else {
		log.Event(localize.New("certificate.log.order_continued", brandName, row.OrderURI))
		order, err = client.GetOrder(ctx, row.OrderURI)
		if err != nil {
			return err
		}
	}
	type authChallenge struct {
		url      string
		selected *acme.Challenge
	}
	selected := []authChallenge{}
	records := []challenge{}
	paths := []string{}
	defer func() {
		for _, path := range paths {
			_ = os.Remove(path)
		}
	}()
	for _, address := range order.AuthzURLs {
		authorization, err := client.GetAuthorization(ctx, address)
		if err != nil {
			return err
		}
		if authorization.Status == acme.StatusValid {
			continue
		}
		if authorization.Status != acme.StatusPending {
			return localize.Error("error.domain_name_authorized_status_is_as_new", fmt.Sprintf("%s", authorization.Identifier.Value), fmt.Sprintf("%s", authorization.Status))
		}
		var selectedChallenge *acme.Challenge
		for _, candidate := range authorization.Challenges {
			if candidate.Type == row.Method {
				selectedChallenge = candidate
				break
			}
		}
		if selectedChallenge == nil {
			return localize.Error("error.domain_name_unsupported_selected_authentication", fmt.Sprintf("%s", authorization.Identifier.Value))
		}
		token := selectedChallenge.Token
		domain := authorization.Identifier.Value
		if row.Method == "dns-01" {
			value, e := client.DNS01ChallengeRecord(token)
			if e != nil {
				return e
			}
			recordName := "_acme-challenge." + strings.TrimPrefix(domain, "*.")
			log.Event(localize.New("certificate.log.dns_record_created", domain, recordName, value))
			records = append(records, challenge{Domain: domain, Type: "dns-01", RecordName: recordName, Value: value})
		} else {
			if !acmeHTTPToken.MatchString(token) {
				return localize.Error("error.ca_returned_invalid_authentication_file_name")
			}
			value, e := client.HTTP01ChallengeResponse(token)
			if e != nil {
				return e
			}
			path := filepath.Join(root, filepath.FromSlash(strings.TrimPrefix(client.HTTP01ChallengePath(token), "/")))
			if e = os.MkdirAll(filepath.Dir(path), 0755); e != nil {
				return e
			}
			if e = os.Chmod(filepath.Dir(path), 0755); e != nil {
				return e
			}
			if e = os.WriteFile(path, []byte(value), 0644); e != nil {
				return e
			}
			if e = os.Chmod(path, 0644); e != nil {
				return e
			}
			challengeURL := "http://" + domain + client.HTTP01ChallengePath(token)
			log.Event(localize.New("certificate.log.http_file_written", domain, challengeURL, path))
			paths = append(paths, path)
			records = append(records, challenge{Domain: domain, Type: "http-01", RecordName: challengeURL, Value: value})
		}
		selected = append(selected, authChallenge{address, selectedChallenge})
	}
	data, _ := json.Marshal(records)
	status := "issuing"
	if row.Method == "dns-01" && provider == "" && !complete {
		status = "pending"
	}
	if err = m.db.Model(&store.CertificateOrder{}).Where("id = ?", id).Updates(map[string]any{"challenges": string(data), "status": status, "error": "", "updated_at": time.Now().UTC()}).Error; err != nil {
		return err
	}
	if status == "pending" {
		log.Event(localize.New("task.please_add_txt_records_to_the_dns"))
		return nil
	}
	if provider != "" {
		cleanup, err := m.publishDNS(ctx, id, provider, records, log)
		defer cleanup()
		if err != nil {
			return err
		}
	}
	// 泛域名与根域可能使用同名的两条TXT记录，先统一触发所有待校验授权，再逐个等待完成。
	log.Event(localize.New("certificate.log.validation_requested", brandName))
	for _, authorization := range selected {
		if _, err = client.Accept(ctx, authorization.selected); err != nil {
			return err
		}
	}
	waitCtx, waitCancel := context.WithTimeout(ctx, 5*time.Minute)
	defer waitCancel()
	for _, authorization := range selected {
		authz, err := client.WaitAuthorization(waitCtx, authorization.url)
		if err != nil {
			return err
		}
		log.Event(localize.New("certificate.log.domain_verified", authz.Identifier.Value))
	}
	order, err = client.WaitOrder(waitCtx, order.URI)
	if err != nil {
		return err
	}
	log.Event(localize.New("certificate.log.signing"))
	private, err := store.Decrypt(m.cfg.AESKey, row.KeyEnc)
	if err != nil {
		return err
	}
	block, _ := pem.Decode([]byte(private))
	if block == nil {
		return localize.Error("error.application_for_private_key_cannot_be_read")
	}
	key, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return err
	}
	csr, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{DNSNames: domains}, key)
	if err != nil {
		return err
	}
	chain, _, err := client.CreateOrderCert(ctx, order.FinalizeURL, csr, true)
	if err != nil {
		return err
	}
	var cert strings.Builder
	for _, der := range chain {
		cert.Write(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
	}
	status = "valid"
	if row.AutoDeploy {
		status = "issuing"
	}
	// 证书版本与订单状态一起入库，以便部署失败时重试同一张证书。
	if err = m.db.Transaction(func(tx *gorm.DB) error {
		saved, err := Store(tx, m.cfg, cert.String(), private, "letsencrypt", row.Method, row.Email, row.RenewalID)
		if err != nil {
			return err
		}
		row.CertificateID = saved.ID
		return tx.Model(&store.CertificateOrder{}).Where("id = ?", id).Updates(map[string]any{"certificate_id": row.CertificateID, "status": status, "error": "", "updated_at": time.Now().UTC()}).Error
	}); err != nil {
		return err
	}
	if row.AutoDeploy {
		log.Event(localize.New("certificate.log.issued_deploying", brandName, row.CertificateID))
		return m.deployIssued(ctx, row, log)
	}
	log.Event(localize.New("certificate.log.issued", brandName, row.CertificateID))
	log.Event(localize.New("task.certificate_issued_completed_and_saved_to_certificate"))
	return nil
}
