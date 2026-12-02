package alerts

import (
	"testing"
	"time"

	"ezpanel/internal/store"
)

func TestCertificateReminderUsesSelectedBinding(t *testing.T) {
	db, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	conn, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })

	first := time.Now().UTC().Add(15 * 24 * time.Hour).Truncate(time.Second)
	second := first.Add(60 * 24 * time.Hour)
	cert := store.Certificate{ID: "main", Fingerprint: "main-fingerprint", NotAfter: first}
	if err := db.Create(&cert).Error; err != nil {
		t.Fatal(err)
	}
	other := store.Certificate{ID: "other", Fingerprint: "other-fingerprint", NotAfter: second}
	if err := db.Create(&other).Error; err != nil {
		t.Fatal(err)
	}
	site := store.Website{
		ID: "site", Name: "网站", SSLEnabled: true, CertificateID: cert.ID,
		SSLBindings: []store.SSLBinding{
			{ID: "main-binding", CertificateID: cert.ID, Domains: []string{"example.com"}, ExpireAt: first},
			{ID: "other-binding", CertificateID: other.ID, Domains: []string{"example.net"}, ExpireAt: second},
		},
	}
	if err := db.Create(&site).Error; err != nil {
		t.Fatal(err)
	}
	for target, expected := range map[string]time.Time{"site": first, "site/other-binding": second} {
		_, expires, err := certificateAlertTarget(db, target)
		if err != nil || !expires.Equal(expected) {
			t.Fatalf("%s: 到期时间 %v, err=%v", target, expires, err)
		}
	}
	renewed := second.Add(90 * 24 * time.Hour)
	other.NotAfter = renewed
	if err := db.Save(&other).Error; err != nil {
		t.Fatal(err)
	}
	_, expires, err := certificateAlertTarget(db, "site/other-binding")
	if err != nil || !expires.Equal(renewed) {
		t.Fatalf("同一绑定更换证书后提醒未跟随: %v, %v", expires, err)
	}
}
