package certificate

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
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
	Name         string             `json:"name"`
	Value        string             `json:"value"`
	OwnershipTag string             `json:"-"`
	Untouched    *bool              `json:"-"`
	ManagedID    *string            `json:"-"`
	TrackManaged func(string) error `json:"-"`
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

const acmeDNSCleanupPrefix = "certificate.dns-cleanup."

type acmeDNSCleanup struct {
	OrderID, Provider, RecordID, Tag string
	Managed                          bool
	CreatedAt                        time.Time
	Record                           DNSRecord
}

func (m *Module) publishDNS(ctx context.Context, orderID, pluginID string, challenges []challenge, log *task.Log) (func(), error) {
	records := make([]DNSRecord, 0, len(challenges))
	keys := make([]string, 0, len(challenges))
	cleanup := func() {
		cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer cancel()
		for i, record := range records {
			if *record.Untouched || (*record.ManagedID == "" && record.TrackManaged != nil) {
				continue
			}
			err := m.dnsProviders.ChangeDNSRecord(cleanupCtx, pluginID, "remove", record)
			if err == nil {
				err = m.db.WithContext(cleanupCtx).Delete(&store.Setting{}, "key = ?", keys[i]).Error
			}
			if err != nil {
				log.Event(localize.New("task.could_not_clear_dns_validation_record", record.Name))
			} else {
				log.Event(localize.New("certificate.log.dns_record_removed", record.Name, record.Value))
			}
		}
	}
	for _, item := range challenges {
		id := store.ID()
		tag, key := "EzPanel DNS-01 "+id, acmeDNSCleanupPrefix+id
		record := DNSRecord{Name: item.RecordName, Value: item.Value, OwnershipTag: tag, ManagedID: new(string), Untouched: new(bool)}
		entry := acmeDNSCleanup{OrderID: orderID, Provider: pluginID, Tag: tag, Record: record, CreatedAt: time.Now()}
		persist := func() error {
			data, err := json.Marshal(entry)
			if err != nil {
				return err
			}
			return m.db.WithContext(context.WithoutCancel(ctx)).Save(&store.Setting{Key: key, Value: string(data)}).Error
		}
		if err := persist(); err != nil {
			return cleanup, err
		}
		record.TrackManaged = func(recordID string) error {
			entry.RecordID, entry.Managed = recordID, true
			return persist()
		}
		log.Event(localize.New("certificate.log.dns_record_submitted", pluginID, record.Name, record.Value))
		err := m.dnsProviders.ChangeDNSRecord(ctx, pluginID, "present", record)
		if err == nil && !entry.Managed {
			record.TrackManaged = nil
			record.OwnershipTag = ""
		}
		if err == nil || entry.Managed || *record.ManagedID != "" {
			records = append(records, record)
			keys = append(keys, key)
		}
		if *record.Untouched {
			err = errors.Join(err, m.db.WithContext(context.WithoutCancel(ctx)).Delete(&store.Setting{}, "key = ?", key).Error)
		}
		if err != nil {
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

func (m *Module) RunDNSCleanup(ctx context.Context) {
	ticker := time.NewTicker(5 * time.Minute)
	defer ticker.Stop()
	for {
		if err := m.retryDNSCleanup(ctx); err != nil {
			slog.Warn("ACME DNS cleanup", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (m *Module) retryDNSCleanup(ctx context.Context) error {
	var rows []store.Setting
	if err := m.db.WithContext(ctx).Where("key LIKE ?", acmeDNSCleanupPrefix+"%").Find(&rows).Error; err != nil {
		return err
	}
	var errs []error
	for _, row := range rows {
		var entry acmeDNSCleanup
		if err := json.Unmarshal([]byte(row.Value), &entry); err != nil {
			errs = append(errs, err)
			continue
		}
		var order store.CertificateOrder
		err := m.db.WithContext(ctx).Select("status").First(&order, "id = ?", entry.OrderID).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			errs = append(errs, err)
			continue
		}
		if order.Status == "creating" || order.Status == "pending" || order.Status == "issuing" {
			continue
		}
		if entry.RecordID == "" && (!entry.Managed || time.Since(entry.CreatedAt) < 5*time.Minute) {
			// 未知创建结果可能尚未列出。旧插件没有核对接口，保留供人工确认。
			continue
		}
		entry.Record.ManagedID, entry.Record.OwnershipTag = &entry.RecordID, entry.Tag
		subCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
		err = m.dnsProviders.ChangeDNSRecord(subCtx, entry.Provider, "remove", entry.Record)
		cancel()
		if err != nil {
			errs = append(errs, err)
			continue
		}
		errs = append(errs, m.db.WithContext(ctx).Delete(&store.Setting{}, "key = ?", row.Key).Error)
	}
	return errors.Join(errs...)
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
