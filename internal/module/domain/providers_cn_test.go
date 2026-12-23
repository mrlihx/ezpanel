package domain

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestHuaweiCloudClientOperations(t *testing.T) {
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.Method+" "+r.URL.Path)
		if !strings.HasPrefix(r.Header.Get("Authorization"), "SDK-HMAC-SHA256 Access=HWAK, SignedHeaders=content-type;host;x-sdk-date, Signature=") {
			t.Errorf("unexpected Huawei Authorization header: %s", r.Header.Get("Authorization"))
		}
		if r.Header.Get("X-Sdk-Date") == "" {
			t.Errorf("missing X-Sdk-Date")
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v2/zones":
			_, _ = w.Write([]byte(`{"zones":[{"id":"z1","name":"example.com.","status":"ACTIVE","record_num":2}],"metadata":{"total_count":1}}`))
		case r.Method == http.MethodGet && r.URL.Path == "/v2.1/zones/z1/recordsets":
			_, _ = w.Write([]byte(`{"recordsets":[{"id":"r1","name":"www.example.com.","type":"TXT","records":["\"hello\""],"ttl":300,"status":"ACTIVE","line":"default_view","description":"note"}],"metadata":{"total_count":1}}`))
		case r.Method == http.MethodPost && r.URL.Path == "/v2.1/zones/z1/recordsets":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["name"] != "api.example.com." {
				t.Errorf("expected FQDN with trailing dot, got %v", body["name"])
			}
			recs, _ := body["records"].([]any)
			if len(recs) != 1 || recs[0] != `"verify-token"` {
				t.Errorf("expected quoted TXT record, got %v", recs)
			}
			_, _ = w.Write([]byte(`{"id":"r2"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/v2.1/zones/z1/recordsets/r2":
			_, _ = w.Write([]byte(`{"type":"A","records":["1.2.3.4","1.2.3.5"]}`))
		case r.Method == http.MethodPut && r.URL.Path == "/v2.1/zones/z1/recordsets/r2":
			var body struct {
				Records []string `json:"records"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body.Records) != 2 {
				t.Errorf("multi-value set was lost: %v, %v", body.Records, err)
			}
			_, _ = w.Write([]byte(`{"id":"r2"}`))
		case r.Method == http.MethodPut && r.URL.Path == "/v2.1/recordsets/r2/statuses/set":
			_, _ = w.Write([]byte(`{"status":"DISABLE"}`))
		case r.Method == http.MethodDelete && r.URL.Path == "/v2.1/zones/z1/recordsets/r2":
			w.WriteHeader(http.StatusAccepted)
		default:
			t.Errorf("unexpected Huawei request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer srv.Close()

	c := newHuaweiCloudClient(srv.Client(), "HWAK", "HWSK")
	c.endpoint = srv.URL
	c.now = func() time.Time { return time.Date(2026, 12, 19, 1, 0, 0, 0, time.UTC) }

	ctx := context.Background()
	if err := c.Test(ctx); err != nil {
		t.Fatalf("Test: %v", err)
	}
	zones, err := c.ListZones(ctx)
	if err != nil || len(zones) != 1 || zones[0].Domain != "example.com" {
		t.Fatalf("ListZones: %+v, %v", zones, err)
	}
	zone := HostedDomain{Domain: "example.com", RemoteID: "z1"}
	recs, err := c.ListRecords(ctx, zone)
	if err != nil || len(recs) != 1 || recs[0].Host != "www" || recs[0].Value != "hello" {
		t.Fatalf("ListRecords: %+v, %v", recs, err)
	}
	created, err := c.CreateRecord(ctx, zone, DNSRecordInput{Host: "api", Type: "TXT", Value: "verify-token", TTL: 300})
	if err != nil || created.ID != "r2" {
		t.Fatalf("CreateRecord: %+v, %v", created, err)
	}
	if _, err := c.UpdateRecord(ctx, zone, "r2", DNSRecordInput{Host: "api", Type: "A", Value: "1.2.3.4", TTL: 300}); err != nil {
		t.Fatalf("UpdateRecord: %v", err)
	}
	if err := c.SetRecordStatus(ctx, zone, "r2", false); err != nil {
		t.Fatalf("SetRecordStatus: %v", err)
	}
	if err := c.DeleteRecord(ctx, zone, "r2"); err != nil {
		t.Fatalf("DeleteRecord: %v", err)
	}
	if len(seen) != 8 {
		t.Fatalf("expected 8 calls, got %d: %v", len(seen), seen)
	}
}

func TestVolcengineClientOperations(t *testing.T) {
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		action := r.URL.Query().Get("Action")
		seen = append(seen, action)
		if !strings.HasPrefix(r.Header.Get("Authorization"), "HMAC-SHA256 Credential=VOLCAK/20261219/cn-north-1/DNS/request, ") {
			t.Errorf("unexpected Volcengine Authorization: %s", r.Header.Get("Authorization"))
		}
		w.Header().Set("Content-Type", "application/json")
		switch action {
		case "ListZones":
			_, _ = w.Write([]byte(`{"Result":{"Total":1,"Zones":[{"ZID":88,"ZoneName":"example.com","RecordCount":1}]}}`))
		case "ListRecords":
			_, _ = w.Write([]byte(`{"Result":{"TotalCount":1,"Records":[{"RecordID":"vr1","Host":"www","Type":"A","Line":"default","Value":"1.2.3.4","TTL":600,"Enable":true}]}}`))
		case "CreateRecord":
			_, _ = w.Write([]byte(`{"Result":{"RecordID":"vr2"}}`))
		case "UpdateRecord", "UpdateRecordStatus", "DeleteRecord":
			_, _ = w.Write([]byte(`{"Result":{}}`))
		default:
			t.Errorf("unexpected Volcengine action: %s", action)
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer srv.Close()

	c := newVolcengineClient(srv.Client(), "VOLCAK", "VOLCSK")
	c.endpoint = srv.URL
	c.now = func() time.Time { return time.Date(2026, 12, 19, 1, 0, 0, 0, time.UTC) }

	ctx := context.Background()
	if err := c.Test(ctx); err != nil {
		t.Fatalf("Test: %v", err)
	}
	zones, err := c.ListZones(ctx)
	if err != nil || len(zones) != 1 || zones[0].RemoteID != "88" {
		t.Fatalf("ListZones: %+v, %v", zones, err)
	}
	zone := HostedDomain{Domain: "example.com", RemoteID: "88"}
	recs, err := c.ListRecords(ctx, zone)
	if err != nil || len(recs) != 1 || recs[0].ID != "vr1" || recs[0].Line != "默认" {
		t.Fatalf("ListRecords: %+v, %v", recs, err)
	}
	created, err := c.CreateRecord(ctx, zone, DNSRecordInput{Host: "api", Type: "A", Value: "5.6.7.8", TTL: 600})
	if err != nil || created.ID != "vr2" {
		t.Fatalf("CreateRecord: %+v, %v", created, err)
	}
	if _, err := c.UpdateRecord(ctx, zone, "vr2", DNSRecordInput{Host: "api", Type: "A", Value: "9.9.9.9", TTL: 600}); err != nil {
		t.Fatalf("UpdateRecord: %v", err)
	}
	if err := c.SetRecordStatus(ctx, zone, "vr2", false); err != nil {
		t.Fatalf("SetRecordStatus: %v", err)
	}
	if err := c.DeleteRecord(ctx, zone, "vr2"); err != nil {
		t.Fatalf("DeleteRecord: %v", err)
	}
	if len(seen) != 7 {
		t.Fatalf("expected 7 calls, got %d: %v", len(seen), seen)
	}
}

func TestBaiduYunClientOperations(t *testing.T) {
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.Method+" "+r.URL.Path)
		if !strings.HasPrefix(r.Header.Get("Authorization"), "bce-auth-v1/BDUAK/2026-12-19T01:00:00Z/1800/host/") {
			t.Errorf("unexpected Baidu Authorization: %s", r.Header.Get("Authorization"))
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v1/dns/zone":
			_, _ = w.Write([]byte(`{"isTruncated":false,"zones":[{"id":"bz1","name":"example.com","status":"ACTIVE"}]}`))
		case r.Method == http.MethodGet && r.URL.Path == "/v1/dns/zone/example.com/record":
			_, _ = w.Write([]byte(`{"isTruncated":false,"records":[{"id":"br1","rr":"www","type":"A","value":"1.2.3.4","ttl":600,"line":"default","status":"running"}]}`))
		case r.Method == http.MethodPost && r.URL.Path == "/v1/dns/zone/example.com/record":
			_, _ = w.Write([]byte(`{"id":"br2"}`))
		case r.Method == http.MethodPut && r.URL.Path == "/v1/dns/zone/example.com/record/br2":
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodDelete && r.URL.Path == "/v1/dns/zone/example.com/record/br2":
			w.WriteHeader(http.StatusOK)
		default:
			t.Errorf("unexpected Baidu request: %s %s?%s", r.Method, r.URL.Path, r.URL.RawQuery)
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer srv.Close()

	c := newBaiduYunClient(srv.Client(), "BDUAK", "BDUSK")
	c.endpoint = srv.URL
	c.now = func() time.Time { return time.Date(2026, 12, 19, 1, 0, 0, 0, time.UTC) }

	ctx := context.Background()
	if err := c.Test(ctx); err != nil {
		t.Fatalf("Test: %v", err)
	}
	zones, err := c.ListZones(ctx)
	if err != nil || len(zones) != 1 || zones[0].Domain != "example.com" {
		t.Fatalf("ListZones: %+v, %v", zones, err)
	}
	zone := HostedDomain{Domain: "example.com", RemoteID: "bz1"}
	recs, err := c.ListRecords(ctx, zone)
	if err != nil || len(recs) != 1 || recs[0].ID != "br1" || recs[0].Status != "enabled" {
		t.Fatalf("ListRecords: %+v, %v", recs, err)
	}
	created, err := c.CreateRecord(ctx, zone, DNSRecordInput{Host: "api", Type: "A", Value: "5.6.7.8", TTL: 600})
	if err != nil || created.ID != "br2" {
		t.Fatalf("CreateRecord: %+v, %v", created, err)
	}
	if _, err := c.UpdateRecord(ctx, zone, "br2", DNSRecordInput{Host: "api", Type: "A", Value: "9.9.9.9", TTL: 600}); err != nil {
		t.Fatalf("UpdateRecord: %v", err)
	}
	if err := c.SetRecordStatus(ctx, zone, "br2", false); err != nil {
		t.Fatalf("SetRecordStatus: %v", err)
	}
	if err := c.DeleteRecord(ctx, zone, "br2"); err != nil {
		t.Fatalf("DeleteRecord: %v", err)
	}
	if len(seen) != 7 {
		t.Fatalf("expected 7 calls, got %d: %v", len(seen), seen)
	}
}

func TestDNSPodUnifiedAuthMode(t *testing.T) {
	if !dnspodUsesAPIKey(ProviderCredentials{AuthMode: "api_key"}) {
		t.Errorf("expected api_key mode")
	}
	if dnspodUsesAPIKey(ProviderCredentials{AuthMode: "token"}) {
		t.Errorf("expected token mode")
	}
	if !dnspodUsesAPIKey(ProviderCredentials{SecretID: "AKID123", SecretKey: "SK"}) {
		t.Errorf("expected implicit api_key when SecretID set")
	}
	if dnspodUsesAPIKey(ProviderCredentials{TokenID: "123", Token: "tok"}) {
		t.Errorf("expected implicit token when TokenID set")
	}
	if err := validateCredentials(ProviderDNSPod, ProviderCredentials{AuthMode: "api_key", SecretID: "AKID", SecretKey: "SK"}); err != nil {
		t.Errorf("expected valid api_key credentials: %v", err)
	}
	if err := validateCredentials(ProviderDNSPod, ProviderCredentials{AuthMode: "token", TokenID: "123", Token: "tok"}); err != nil {
		t.Errorf("expected valid token credentials: %v", err)
	}
}

func TestCNProvidersLineMappingAndFlexID(t *testing.T) {
	// Huawei Cloud bidirectional line mapping
	hwCases := [][2]string{
		{"默认", "default_view"},
		{"电信", "Dianxin"},
		{"联通", "Liantong"},
		{"移动", "Yidong"},
		{"教育网", "Jiaoyuwang"},
		{"境外", "Abroad"},
	}
	for _, tc := range hwCases {
		if got := hwNormalizeLine(tc[0]); got != tc[1] {
			t.Errorf("hwNormalizeLine(%q) = %q, want %q", tc[0], got, tc[1])
		}
		if got := hwDisplayLine(tc[1]); got != tc[0] {
			t.Errorf("hwDisplayLine(%q) = %q, want %q", tc[1], got, tc[0])
		}
	}

	// Volcengine bidirectional line mapping
	volcCases := [][2]string{
		{"默认", "default"},
		{"电信", "telecom"},
		{"联通", "unicom"},
		{"移动", "mobile"},
		{"教育网", "edu"},
		{"境外", "oversea"},
	}
	for _, tc := range volcCases {
		if got := volcNormalizeLine(tc[0]); got != tc[1] {
			t.Errorf("volcNormalizeLine(%q) = %q, want %q", tc[0], got, tc[1])
		}
		if got := volcDisplayLine(tc[1]); got != tc[0] {
			t.Errorf("volcDisplayLine(%q) = %q, want %q", tc[1], got, tc[0])
		}
	}

	// Baidu Cloud bidirectional line mapping
	baiduCases := [][2]string{
		{"默认", "default"},
		{"电信", "ct"},
		{"联通", "cnc"},
		{"移动", "cmnet"},
		{"教育网", "edu"},
		{"搜索引擎", "search"},
	}
	for _, tc := range baiduCases {
		if got := baiduNormalizeLine(tc[0]); got != tc[1] {
			t.Errorf("baiduNormalizeLine(%q) = %q, want %q", tc[0], got, tc[1])
		}
		if got := baiduDisplayLine(tc[1]); got != tc[0] {
			t.Errorf("baiduDisplayLine(%q) = %q, want %q", tc[1], got, tc[0])
		}
	}
	if got := baiduNormalizeLine("境外"); got != "default" {
		t.Errorf("baiduNormalizeLine(境外) = %q, want default", got)
	}

	// Baidu Cloud flexible JSON ID (string & integer)
	var rec struct {
		ID bceFlexID `json:"id"`
	}
	if err := json.Unmarshal([]byte(`{"id":987654}`), &rec); err != nil || string(rec.ID) != "987654" {
		t.Fatalf("bceFlexID int unmarshal failed: id=%q err=%v", rec.ID, err)
	}
	if err := json.Unmarshal([]byte(`{"id":"rec-abc"}`), &rec); err != nil || string(rec.ID) != "rec-abc" {
		t.Fatalf("bceFlexID string unmarshal failed: id=%q err=%v", rec.ID, err)
	}
}
