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

func TestTencentCloudTC3Sign(t *testing.T) {
	client := newTencentCloudClient(http.DefaultClient, "AKIDexample1234", "SecretKeyExample5678")
	ts := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	auth, timestamp := client.signTC3([]byte(`{"Limit":1}`), ts)

	if timestamp != "1797595200" {
		t.Fatalf("unexpected timestamp: %s", timestamp)
	}
	if !strings.HasPrefix(auth, "TC3-HMAC-SHA256 Credential=AKIDexample1234/2026-12-18/dnspod/tc3_request, SignedHeaders=content-type;host, Signature=") {
		t.Fatalf("unexpected Authorization header: %s", auth)
	}
	parts := strings.Split(auth, "Signature=")
	if len(parts) != 2 || len(parts[1]) != 64 {
		t.Fatalf("expected 64-char hex signature, got %q", auth)
	}
}

func TestTencentCloudClientOperations(t *testing.T) {
	var seenActions []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		action := r.Header.Get("X-TC-Action")
		seenActions = append(seenActions, action)
		if r.Header.Get("X-TC-Version") != tcDNSPodVersion {
			t.Errorf("missing X-TC-Version header")
		}
		if !strings.HasPrefix(r.Header.Get("Authorization"), "TC3-HMAC-SHA256 ") {
			t.Errorf("missing TC3 Authorization header")
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		w.Header().Set("Content-Type", "application/json")
		switch action {
		case "DescribeDomainList":
			_, _ = w.Write([]byte(`{"Response":{"DomainCountInfo":{"AllTotal":1},"DomainList":[{"DomainId":1001,"Name":"example.com","Status":"ENABLE","RecordCount":2}]}}`))
		case "DescribeRecordList":
			_, _ = w.Write([]byte(`{"Response":{"RecordCountInfo":{"TotalCount":1},"RecordList":[{"RecordId":2001,"Name":"www","Type":"A","Line":"默认","Value":"1.2.3.4","TTL":600,"Status":"ENABLE","UpdatedOn":"2026-12-18 12:00:00"}]}}`))
		case "CreateRecord":
			if _, hasRemark := body["Remark"]; hasRemark {
				t.Errorf("CreateRecord must not include Remark field")
			}
			_, _ = w.Write([]byte(`{"Response":{"RecordId":2002}}`))
		case "ModifyRecord":
			if _, hasRemark := body["Remark"]; hasRemark {
				t.Errorf("ModifyRecord must not include Remark field")
			}
			_, _ = w.Write([]byte(`{"Response":{"RecordId":2002}}`))
		case "ModifyRecordRemark", "DeleteRecord", "ModifyRecordStatus":
			_, _ = w.Write([]byte(`{"Response":{"RecordId":2002}}`))
		default:
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer srv.Close()

	client := newTencentCloudClient(srv.Client(), "AKIDtest", "SecretTest")
	client.endpoint = srv.URL

	ctx := context.Background()
	if err := client.Test(ctx); err != nil {
		t.Fatalf("Test failed: %v", err)
	}
	zones, err := client.ListZones(ctx)
	if err != nil || len(zones) != 1 || zones[0].Domain != "example.com" || zones[0].RemoteID != "1001" {
		t.Fatalf("unexpected zones: %+v, err=%v", zones, err)
	}
	zone := HostedDomain{Domain: "example.com", RemoteID: "1001"}
	records, err := client.ListRecords(ctx, zone)
	if err != nil || len(records) != 1 || records[0].Host != "www" || records[0].Value != "1.2.3.4" {
		t.Fatalf("unexpected records: %+v, err=%v", records, err)
	}
	created, err := client.CreateRecord(ctx, zone, DNSRecordInput{Host: "api", Type: "A", Value: "5.6.7.8", TTL: 600, Remark: "prod"})
	if err != nil || created.ID != "2002" {
		t.Fatalf("CreateRecord failed: %+v, err=%v", created, err)
	}
	if _, err := client.UpdateRecord(ctx, zone, "2002", DNSRecordInput{Host: "api", Type: "A", Value: "9.9.9.9", TTL: 600, Remark: "updated"}); err != nil {
		t.Fatalf("UpdateRecord failed: %v", err)
	}
	if err := client.SetRecordStatus(ctx, zone, "2002", false); err != nil {
		t.Fatalf("SetRecordStatus failed: %v", err)
	}
	if err := client.DeleteRecord(ctx, zone, "2002"); err != nil {
		t.Fatalf("DeleteRecord failed: %v", err)
	}
	if len(seenActions) != 9 {
		t.Fatalf("expected 9 API calls (including 2 ModifyRecordRemark), got %d: %v", len(seenActions), seenActions)
	}
}

func TestTencentCloudClientNoDataNotError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		action := r.Header.Get("X-TC-Action")
		if action == "DescribeDomainList" {
			_, _ = w.Write([]byte(`{"Response":{"Error":{"Code":"ResourceNotFound.NoDataOfDomain","Message":"no domain"}}}`))
			return
		}
		_, _ = w.Write([]byte(`{"Response":{"Error":{"Code":"ResourceNotFound.NoDataOfRecord","Message":"no record"}}}`))
	}))
	defer srv.Close()

	client := newTencentCloudClient(srv.Client(), "AKIDtest", "SecretTest")
	client.endpoint = srv.URL

	if err := client.Test(context.Background()); err != nil {
		t.Fatalf("expected Test to succeed on NoDataOfDomain, got %v", err)
	}
	zones, err := client.ListZones(context.Background())
	if err != nil || len(zones) != 0 {
		t.Fatalf("expected empty zones, got %+v, err=%v", zones, err)
	}
	records, err := client.ListRecords(context.Background(), HostedDomain{Domain: "empty.com"})
	if err != nil || len(records) != 0 {
		t.Fatalf("expected empty records, got %+v, err=%v", records, err)
	}
}
