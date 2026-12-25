package domain

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"ezpanel/internal/auth"
	"ezpanel/internal/config"
	"ezpanel/internal/store"
	"github.com/gin-gonic/gin"
)

func TestCloudflareClient(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer cf-secret-token" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"success":false,"errors":[{"code":9109,"message":"Invalid access token"}]}`))
			return
		}
		switch {
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/zones") && !strings.Contains(r.URL.Path, "dns_records"):
			_, _ = w.Write([]byte(`{"success":true,"result":[{"id":"z1","name":"example.com","status":"active"}],"result_info":{"page":1,"total_pages":1}}`))
		case r.Method == http.MethodGet && r.URL.Path == "/zones/z1/dns_records":
			_, _ = w.Write([]byte(`{"success":true,"result":[{"id":"r1","name":"www.example.com","type":"A","content":"1.2.3.4","proxied":true,"ttl":1,"comment":"web","modified_on":"2026-12-01T00:00:00Z"}],"result_info":{"page":1,"total_pages":1}}`))
		case r.Method == http.MethodPost && r.URL.Path == "/zones/z1/dns_records":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["name"] != "api.example.com" || body["proxied"] != true {
				t.Fatalf("unexpected cloudflare payload: %+v", body)
			}
			_, _ = w.Write([]byte(`{"success":true,"result":{"id":"r2","name":"api.example.com","type":"A","content":"5.6.7.8","proxied":true,"ttl":1,"comment":"api"}}`))
		case r.Method == http.MethodDelete && r.URL.Path == "/zones/z1/dns_records/r2":
			_, _ = w.Write([]byte(`{"success":true,"result":{"id":"r2"}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	c := newCloudflareClient(srv.Client(), "cf-secret-token")
	c.baseURL = srv.URL

	if err := c.Test(context.Background()); err != nil {
		t.Fatalf("Test failed: %v", err)
	}
	zones, err := c.ListZones(context.Background())
	if err != nil || len(zones) != 1 || zones[0].Domain != "example.com" {
		t.Fatalf("ListZones unexpected: %+v, %v", zones, err)
	}
	zone := HostedDomain{Domain: "example.com", RemoteID: "z1"}
	recs, err := c.ListRecords(context.Background(), zone)
	if err != nil || len(recs) != 1 || recs[0].Host != "www" || !recs[0].Proxied {
		t.Fatalf("ListRecords unexpected: %+v, %v", recs, err)
	}
	created, err := c.CreateRecord(context.Background(), zone, DNSRecordInput{
		Host: "api", Type: "A", Value: "5.6.7.8", Proxied: true, Remark: "api",
	})
	if err != nil || created.ID != "r2" || created.Host != "api" {
		t.Fatalf("CreateRecord unexpected: %+v, %v", created, err)
	}
	if err := c.DeleteRecord(context.Background(), zone, "r2"); err != nil {
		t.Fatalf("DeleteRecord failed: %v", err)
	}
}

func TestDNSPodTokenClient(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Fatal(err)
		}
		if r.Form.Get("login_token") != "123456,secret-tok" {
			_, _ = w.Write([]byte(`{"status":{"code":"-1","message":"Login failed"}}`))
			return
		}
		switch r.URL.Path {
		case "/Domain.List":
			_, _ = w.Write([]byte(`{"status":{"code":"1","message":"ok"},"domains":[{"id":1001,"name":"demo.cn","status":"enable","records":"3"}]}`))
		case "/Record.List":
			_, _ = w.Write([]byte(`{"status":{"code":"1","message":"ok"},"records":[{"id":"99","name":"@","type":"A","line":"默认","value":"1.1.1.1","mx":"0","ttl":"600","remark":"root","enabled":"1","updated_on":"2026-12-01 10:00:00"}]}`))
		case "/Record.Create":
			if r.Form.Get("sub_domain") != "www" || r.Form.Get("record_line") != "默认" {
				t.Fatalf("unexpected DNSPod form: %+v", r.Form)
			}
			_, _ = w.Write([]byte(`{"status":{"code":"1","message":"ok"},"record":{"id":"100"}}`))
		case "/Record.Remark", "/Record.Status", "/Record.Remove":
			_, _ = w.Write([]byte(`{"status":{"code":"1","message":"ok"}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	c := newDNSPodClient(srv.Client(), "123456", "secret-tok")
	c.baseURL = srv.URL

	if err := c.Test(context.Background()); err != nil {
		t.Fatalf("Test failed: %v", err)
	}
	zones, err := c.ListZones(context.Background())
	if err != nil || len(zones) != 1 || zones[0].RecordCount != 3 || zones[0].RemoteID != "1001" {
		t.Fatalf("ListZones unexpected: %+v, %v", zones, err)
	}
	zone := HostedDomain{Domain: "demo.cn", RemoteID: "1001"}
	recs, err := c.ListRecords(context.Background(), zone)
	if err != nil || len(recs) != 1 || recs[0].Line != "默认" || recs[0].TTL != 600 {
		t.Fatalf("ListRecords unexpected: %+v, %v", recs, err)
	}
	rec, err := c.CreateRecord(context.Background(), zone, DNSRecordInput{
		Host: "www", Type: "A", Line: "默认", Value: "2.2.2.2", TTL: 600, Remark: "web",
	})
	if err != nil || rec.ID != "100" {
		t.Fatalf("CreateRecord unexpected: %+v, %v", rec, err)
	}
	if err := c.SetRecordStatus(context.Background(), zone, "100", false); err != nil {
		t.Fatalf("SetRecordStatus failed: %v", err)
	}
	if err := c.DeleteRecord(context.Background(), zone, "100"); err != nil {
		t.Fatalf("DeleteRecord failed: %v", err)
	}
}

func TestAliyunClient(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("AccessKeyId") != "ak-id" || q.Get("Signature") == "" {
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"Code":"InvalidAccessKeyId","Message":"bad key"}`))
			return
		}
		switch q.Get("Action") {
		case "DescribeDomains":
			_, _ = w.Write([]byte(`{"TotalCount":1,"Domains":{"Domain":[{"DomainId":"d1","DomainName":"ali.example.com","RecordCount":2}]}}`))
		case "DescribeDomainRecords":
			_, _ = w.Write([]byte(`{"TotalCount":1,"DomainRecords":{"Record":[{"RecordId":"ar1","RR":"www","Type":"A","Line":"default","Value":"9.9.9.9","Priority":0,"TTL":600,"Remark":"note","Status":"ENABLE","UpdateTimestamp":1764547200000}]}}`))
		case "AddDomainRecord":
			_, _ = w.Write([]byte(`{"RecordId":"ar2"}`))
		case "UpdateDomainRecordRemark", "SetDomainRecordStatus", "DeleteDomainRecord":
			_, _ = w.Write([]byte(`{"RequestId":"req-1"}`))
		default:
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer srv.Close()

	c := newAliyunClient(srv.Client(), "ak-id", "ak-secret")
	c.baseURL = srv.URL + "/"

	if err := c.Test(context.Background()); err != nil {
		t.Fatalf("Test failed: %v", err)
	}
	zones, err := c.ListZones(context.Background())
	if err != nil || len(zones) != 1 || zones[0].Domain != "ali.example.com" {
		t.Fatalf("ListZones unexpected: %+v, %v", zones, err)
	}
	zone := HostedDomain{Domain: "ali.example.com", RemoteID: "d1"}
	recs, err := c.ListRecords(context.Background(), zone)
	if err != nil || len(recs) != 1 || recs[0].Host != "www" || recs[0].Status != "enabled" {
		t.Fatalf("ListRecords unexpected: %+v, %v", recs, err)
	}
	created, err := c.CreateRecord(context.Background(), zone, DNSRecordInput{
		Host: "blog", Type: "CNAME", Line: "default", Value: "target.example.com", TTL: 600, Remark: "blog",
	})
	if err != nil || created.ID != "ar2" {
		t.Fatalf("CreateRecord unexpected: %+v, %v", created, err)
	}
	if err := c.SetRecordStatus(context.Background(), zone, "ar2", false); err != nil {
		t.Fatalf("SetRecordStatus failed: %v", err)
	}
	if err := c.DeleteRecord(context.Background(), zone, "ar2"); err != nil {
		t.Fatalf("DeleteRecord failed: %v", err)
	}
}

func TestProviderAndDomainHandlers(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	defer sqlDB.Close()

	key := base64.StdEncoding.EncodeToString(make([]byte, 32))
	mod, err := New(db, config.Config{AESKey: key}, nil)
	if err != nil {
		t.Fatal(err)
	}
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set("panel.session", auth.Session{Token: "test-admin", User: store.User{ID: 1, Username: "admin", Role: "admin"}})
	})
	mod.Routes(r.Group(""))

	doReq := func(method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w
	}

	// Create DNSPod provider
	w := doReq(http.MethodPost, "/api/domains/providers", `{"name":"主腾讯云","provider":"dnspod","credentials":{"tokenId":"12345","token":"my-secret-token"},"remark":"生产"}`)
	if w.Code != http.StatusOK || strings.Contains(w.Body.String(), "my-secret-token") {
		t.Fatalf("createProvider failed or leaked secret: %d %s", w.Code, w.Body.String())
	}
	var createRes struct {
		Data providerView `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &createRes); err != nil || createRes.Data.ID == "" {
		t.Fatalf("unexpected createProvider body: %s", w.Body.String())
	}
	pid := createRes.Data.ID

	// Create hosted domain with expiry date
	w = doReq(http.MethodPost, "/api/domains", `{"providerId":"`+pid+`","domain":"example.org","remark":"官网","expiresAt":"2027-12-10"}`)
	if w.Code != http.StatusOK {
		t.Fatalf("createDomain failed: %d %s", w.Code, w.Body.String())
	}
	var domRes struct {
		Data domainView `json:"data"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &domRes)
	if domRes.Data.Domain != "example.org" || domRes.Data.ExpiresAt == nil || domRes.Data.ExpiresAt.Format("2006-01-02") != "2027-12-10" {
		t.Fatalf("unexpected domainView: %+v", domRes.Data)
	}

	// Deleting provider while domain exists must return 409
	w = doReq(http.MethodDelete, "/api/domains/providers/"+pid, "")
	if w.Code != http.StatusConflict {
		t.Fatalf("expected 409 deleting provider in use, got %d", w.Code)
	}

	// Delete domain, then delete provider
	if w := doReq(http.MethodDelete, "/api/domains/"+domRes.Data.ID, ""); w.Code != http.StatusOK {
		t.Fatalf("deleteDomain failed: %d %s", w.Code, w.Body.String())
	}
	if w := doReq(http.MethodDelete, "/api/domains/providers/"+pid, ""); w.Code != http.StatusOK {
		t.Fatalf("deleteProvider failed: %d %s", w.Code, w.Body.String())
	}
}

type fakePluginDNSBridge struct {
	specs []PluginProviderSpec
	calls []PluginDNSRequest
}

func (f *fakePluginDNSBridge) DomainDNSProviders(context.Context) ([]PluginProviderSpec, error) {
	return f.specs, nil
}

func (f *fakePluginDNSBridge) CallDomainDNS(_ context.Context, _ string, req PluginDNSRequest) (json.RawMessage, error) {
	f.calls = append(f.calls, req)
	switch req.Action {
	case "zones":
		return json.RawMessage(`[{"remoteId":"pz1","domain":"plugin-demo.com","status":"active","recordCount":1}]`), nil
	case "records.list":
		return json.RawMessage(`[{"id":"pr1","host":"@","type":"A","value":"1.2.3.4","ttl":600,"status":"enabled"}]`), nil
	case "records.create":
		return json.RawMessage(`{"id":"pr2","host":"www","type":"A","value":"5.6.7.8","ttl":600,"status":"enabled"}`), nil
	default:
		return json.RawMessage(`{}`), nil
	}
}

func TestPluginDNSProviderIntegration(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	defer sqlDB.Close()

	key := base64.StdEncoding.EncodeToString(make([]byte, 32))
	mod, err := New(db, config.Config{AESKey: key}, nil)
	if err != nil {
		t.Fatal(err)
	}
	bridge := &fakePluginDNSBridge{
		specs: []PluginProviderSpec{{
			Type:         "plugin:huawei-dns",
			PluginID:     "huawei-dns",
			Name:         "华为云 DNS",
			Fields:       []PluginProviderField{{Key: "ak", Label: "AccessKey", Type: "text", Required: true}},
			Capabilities: []string{"zones", "records", "status"},
		}},
	}
	mod.SetPluginDNS(bridge)

	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set("panel.session", auth.Session{Token: "test-admin", User: store.User{ID: 1, Username: "admin", Role: "admin"}})
	})
	mod.Routes(r.Group(""))

	doReq := func(method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w
	}

	w := doReq(http.MethodGet, "/api/domains/provider-types", "")
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "plugin:huawei-dns") {
		t.Fatalf("expected plugin:huawei-dns in provider-types: %d %s", w.Code, w.Body.String())
	}

	w = doReq(http.MethodPost, "/api/domains/providers", `{"name":"华为云账号","provider":"plugin:huawei-dns","credentials":{"pluginFields":{"ak":"hw-ak-secret"}}}`)
	if w.Code != http.StatusOK || strings.Contains(w.Body.String(), "hw-ak-secret") {
		t.Fatalf("create plugin provider failed or leaked secret: %d %s", w.Code, w.Body.String())
	}
	var pRes struct {
		Data providerView `json:"data"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &pRes)

	w = doReq(http.MethodGet, "/api/domains/providers/"+pRes.Data.ID+"/remote-domains", "")
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "plugin-demo.com") {
		t.Fatalf("listRemoteDomains failed for plugin: %d %s", w.Code, w.Body.String())
	}

	w = doReq(http.MethodPost, "/api/domains", `{"providerId":"`+pRes.Data.ID+`","domain":"plugin-demo.com"}`)
	if w.Code != http.StatusOK {
		t.Fatalf("createDomain for plugin failed: %d %s", w.Code, w.Body.String())
	}
	var dRes struct {
		Data domainView `json:"data"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &dRes)

	w = doReq(http.MethodGet, "/api/domains/"+dRes.Data.ID+"/records", "")
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "1.2.3.4") {
		t.Fatalf("listRecords for plugin failed: %d %s", w.Code, w.Body.String())
	}
}

func TestDomainExpiryAlertLoop(t *testing.T) {
	db, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	defer sqlDB.Close()

	key := base64.StdEncoding.EncodeToString(make([]byte, 32))
	mod, err := New(db, config.Config{AESKey: key}, nil)
	if err != nil {
		t.Fatal(err)
	}

	var sentCount int
	var lastMsg string
	mod.SetAlertSender(func(_ context.Context, ruleID string, channelIDs []string, _ string, message string) error {
		if ruleID != "domain-expiry" || len(channelIDs) != 1 || channelIDs[0] != "ch-1" {
			t.Fatalf("unexpected alert target: %s %v", ruleID, channelIDs)
		}
		sentCount++
		lastMsg = message
		return nil
	})

	_ = db.Save(&store.Setting{
		Key:   domainExpiryAlertKey,
		Value: `{"enabled":true,"days":30,"channelIds":["ch-1"]}`,
	}).Error

	now := time.Date(2026, 12, 19, 10, 0, 0, 0, time.Local)
	soon := now.Add(10 * 24 * time.Hour)
	far := now.Add(90 * 24 * time.Hour)
	_ = db.Create(&HostedDomain{ID: store.ID(), ProviderID: "p1", Domain: "soon.example.com", ExpiresAt: &soon}).Error
	_ = db.Create(&HostedDomain{ID: store.ID(), ProviderID: "p1", Domain: "far.example.com", ExpiresAt: &far}).Error

	mod.checkDomainExpiryAlertsAt(context.Background(), now)
	if sentCount != 1 || !strings.Contains(lastMsg, "soon.example.com") || strings.Contains(lastMsg, "far.example.com") {
		t.Fatalf("unexpected alert result: count=%d msg=%s", sentCount, lastMsg)
	}

	// Same day second run must deduplicate.
	mod.checkDomainExpiryAlertsAt(context.Background(), now)
	if sentCount != 1 {
		t.Fatalf("expected deduplication on same day, got count=%d", sentCount)
	}
}
