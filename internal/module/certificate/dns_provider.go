package certificate

import (
	"context"

	"net"
	"slices"
	"strings"
	"time"

	"ezpanel/internal/localize"
	"ezpanel/internal/store"
	"ezpanel/internal/task"
	"gorm.io/gorm"
)

type DNSRecord struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

type DNSProviders interface {
	DNSProviderReady(id string) bool
	ChangeDNSRecord(ctx context.Context, pluginID, action string, record DNSRecord) error
}

func (m *Module) SetDNSProviders(providers DNSProviders) { m.dnsProviders = providers }

func (m *Module) dnsProvider(ctx context.Context, orderID string) (string, error) {
	var id string
	err := m.db.WithContext(ctx).Table("certificate_order_dns_providers").Select("plugin_id").Where("order_id = ?", orderID).Scan(&id).Error
	return id, err
}

func (m *Module) latestDNSProvider(ctx context.Context, certificateID string) (string, error) {
	var id string
	err := m.db.WithContext(ctx).Table("certificate_orders AS o").
		Select("COALESCE(p.plugin_id, '')").
		Joins("LEFT JOIN certificate_order_dns_providers AS p ON p.order_id = o.id").
		Where("o.certificate_id = ?", certificateID).
		Order("o.created_at DESC, o.id DESC").Limit(1).Scan(&id).Error
	return id, err
}

func (m *Module) createOrderRecord(row store.CertificateOrder, pluginID string) error {
	return m.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&row).Error; err != nil {
			return err
		}
		if pluginID != "" {
			return tx.Exec("INSERT INTO certificate_order_dns_providers (order_id, plugin_id) VALUES (?, ?)", row.ID, pluginID).Error
		}
		return nil
	})
}

func (m *Module) DNSProviderInUse(id string) error {
	var count int64
	err := m.db.Table("certificate_order_dns_providers AS p").Joins("JOIN certificate_orders AS o ON o.id = p.order_id").
		Where(`p.plugin_id = ? AND (o.status IN ? OR EXISTS (
			SELECT 1 FROM certificates c WHERE c.id = o.certificate_id AND c.source = 'letsencrypt'
			AND o.id = (SELECT latest.id FROM certificate_orders latest WHERE latest.certificate_id = c.id ORDER BY latest.created_at DESC, latest.id DESC LIMIT 1)
		))`, id, []string{"creating", "pending", "issuing"}).Count(&count).Error
	if err != nil {
		return err
	}
	if count > 0 {
		return localize.Error("error.there_are_still_acme_certificates_or_applications")
	}
	return nil
}

type acmeChallengeValuesKey struct{}

func withACMEOrderChallenges(ctx context.Context, challenges []challenge) context.Context {
	values := make(map[string]bool, len(challenges))
	for _, item := range challenges {
		if v := strings.Trim(item.Value, `"`); v != "" {
			values[v] = true
		}
	}
	return context.WithValue(ctx, acmeChallengeValuesKey{}, values)
}

// ChallengeValuesFromContext 返回当前 ACME 订单中所有待校验的 TXT 记录值集合。
func ChallengeValuesFromContext(ctx context.Context) map[string]bool {
	if ctx == nil {
		return nil
	}
	values, _ := ctx.Value(acmeChallengeValuesKey{}).(map[string]bool)
	return values
}

func (m *Module) publishDNS(ctx context.Context, pluginID string, challenges []challenge, log *task.Log) (func(), error) {
	ctx = withACMEOrderChallenges(ctx, challenges)
	records := make([]DNSRecord, 0, len(challenges))
	cleanup := func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer cancel()
		for _, record := range records {
			if err := m.dnsProviders.ChangeDNSRecord(ctx, pluginID, "remove", record); err != nil {
				log.Event(localize.New("task.could_not_clear_dns_validation_record", record.Name))
			} else {
				log.Event(localize.New("certificate.log.dns_record_removed", record.Name, record.Value))
			}
		}
	}
	for _, item := range challenges {
		record := DNSRecord{Name: item.RecordName, Value: item.Value}
		records = append(records, record)
		log.Event(localize.New("certificate.log.dns_record_submitted", pluginID, record.Name, record.Value))
		if err := m.dnsProviders.ChangeDNSRecord(ctx, pluginID, "present", record); err != nil {
			return cleanup, err
		}
	}
	if len(records) == 0 {
		return cleanup, nil
	}
	log.Event(localize.New("certificate.log.dns_records_waiting", len(records)))
	wait, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()
	for _, record := range records {
		authServers := findAuthoritativeNS(wait, record.Name)
		for {
			if lookupTXTMatched(wait, record.Name, record.Value, authServers) {
				log.Event(localize.New("certificate.log.dns_record_active", record.Name, record.Value))
				break
			}
			select {
			case <-wait.Done():
				return cleanup, localize.Error("error.dns_validation_pending", record.Name)
			case <-tick.C:
			}
		}
	}
	return cleanup, nil
}

func findAuthoritativeNS(ctx context.Context, fqdn string) []string {
	name := strings.TrimSuffix(strings.TrimSpace(fqdn), ".")
	parts := strings.Split(name, ".")
	for i := 0; i < len(parts)-1; i++ {
		zone := strings.Join(parts[i:], ".")
		subCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
		nss, err := net.DefaultResolver.LookupNS(subCtx, zone+".")
		cancel()
		if err == nil && len(nss) > 0 {
			out := make([]string, 0, len(nss))
			for _, ns := range nss {
				if host := strings.TrimSuffix(strings.TrimSpace(ns.Host), "."); host != "" {
					out = append(out, net.JoinHostPort(host, "53"))
				}
			}
			if len(out) > 0 {
				return out
			}
		}
	}
	return nil
}

func lookupTXTOnServer(ctx context.Context, addr, fqdn string) ([]string, error) {
	subCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	r := &net.Resolver{
		PreferGo: true,
		Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{Timeout: 4 * time.Second}).DialContext(ctx, network, addr)
		},
	}
	return r.LookupTXT(subCtx, strings.TrimSuffix(fqdn, ".")+".")
}

func lookupTXTMatched(ctx context.Context, fqdn, expected string, authServers []string) bool {
	servers := make([]string, 0, len(authServers)+4)
	for _, addr := range authServers {
		if !slices.Contains(servers, addr) {
			servers = append(servers, addr)
		}
	}
	for _, addr := range []string{"223.5.5.5:53", "1.1.1.1:53", "8.8.8.8:53"} {
		if !slices.Contains(servers, addr) {
			servers = append(servers, addr)
		}
	}
	queryCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	found := make(chan bool, len(servers)+1)
	for _, addr := range servers {
		go func(server string) {
			values, err := lookupTXTOnServer(queryCtx, server, fqdn)
			found <- (err == nil && slices.Contains(values, expected))
		}(addr)
	}
	go func() {
		values, err := net.DefaultResolver.LookupTXT(queryCtx, strings.TrimSuffix(fqdn, ".")+".")
		found <- (err == nil && slices.Contains(values, expected))
	}()
	for range len(servers) + 1 {
		if <-found {
			cancel()
			return true
		}
	}
	return false
}
