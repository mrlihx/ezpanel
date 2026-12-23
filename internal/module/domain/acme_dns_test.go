package domain

import (
	"context"
	"errors"
	"slices"
	"testing"

	"ezpanel/internal/module/certificate"
	"ezpanel/internal/store"
)

type acmeTestDNS struct {
	dnsClient
	records   []DNSRecord
	createErr error
}

func (c *acmeTestDNS) ListRecords(context.Context, HostedDomain) ([]DNSRecord, error) {
	return c.records, nil
}

func (c *acmeTestDNS) CreateRecord(_ context.Context, _ HostedDomain, in DNSRecordInput) (DNSRecord, error) {
	record := DNSRecord{ID: in.Value, Host: in.Host, Type: in.Type, Value: in.Value, Remark: in.Remark}
	c.records = append(c.records, record)
	return record, c.createErr
}

func (c *acmeTestDNS) UpdateRecord(_ context.Context, _ HostedDomain, id string, in DNSRecordInput) (DNSRecord, error) {
	for i, record := range c.records {
		if record.ID == id {
			c.records[i].Values = in.Values
			return c.records[i], nil
		}
	}
	panic("unexpected record update")
}

func (c *acmeTestDNS) DeleteRecord(_ context.Context, _ HostedDomain, id string) error {
	c.records = slices.DeleteFunc(c.records, func(r DNSRecord) bool { return r.ID == id })
	return nil
}

func TestACMECleanupKeepsUnownedRecords(t *testing.T) {
	const host = "_acme-challenge"
	for _, provider := range []string{ProviderCloudflare, ProviderHuaweiCloud} {
		t.Run(provider, func(t *testing.T) {
			original := DNSRecord{ID: "manual-id", Host: host, Type: "TXT", Value: "manual", Status: "enabled"}
			if provider == ProviderHuaweiCloud {
				original.Values = []string{`"manual"`, `"other-order"`}
			}
			client := &acmeTestDNS{records: []DNSRecord{original}}
			dom := HostedDomain{Domain: "example.com"}
			run := func(action, value string, owned *string) {
				t.Helper()
				entry := certificate.DNSRecord{Name: host + ".example.com.", Value: value, ManagedID: owned}
				if err := changeACMETXT(t.Context(), client, dom, provider, action, entry); err != nil {
					t.Fatal(err)
				}
			}
			unowned, owned := new(string), new(string)
			run("present", "manual", unowned)
			run("present", "this-order", owned)
			run("remove", "manual", unowned)
			if *unowned != "" || *owned == "" {
				t.Fatalf("incorrect ownership: %q / %q", *unowned, *owned)
			}
			if provider == ProviderHuaweiCloud && !slices.Equal(client.records[0].Values, []string{`"manual"`, `"other-order"`, `"this-order"`}) {
				t.Fatalf("ACME publish replaced another TXT value: %+v", client.records)
			}
			run("remove", "this-order", owned)
			if len(client.records) != 1 || client.records[0].ID != original.ID ||
				client.records[0].Value != original.Value || !slices.Equal(client.records[0].Values, original.Values) {
				t.Fatalf("ACME cleanup modified unrelated records: %+v", client.records)
			}
		})
	}
}

func TestACMERecoversCreateWithLostResponse(t *testing.T) {
	remoteFailure := errors.New("response lost after create")
	client := &acmeTestDNS{createErr: remoteFailure}
	dom := HostedDomain{Domain: "example.com"}
	var tracked bool
	record := certificate.DNSRecord{
		Name: "_acme-challenge.example.com", Value: "challenge", OwnershipTag: "EzPanel DNS-01 this-order",
		ManagedID: new(string),
		TrackManaged: func(id string) error {
			if id != "" || len(client.records) != 0 {
				t.Fatalf("operation intent was not recorded before creating the TXT record")
			}
			tracked = true
			return nil
		},
	}
	if err := changeACMETXT(t.Context(), client, dom, ProviderCloudflare, "present", record); !errors.Is(err, remoteFailure) || !tracked {
		t.Fatalf("lost response was not tracked: %v", err)
	}
	client.records = append(client.records, DNSRecord{ID: "manual", Host: "_acme-challenge", Type: "TXT", Value: "challenge"})
	if err := changeACMETXT(t.Context(), client, dom, ProviderCloudflare, "remove", record); err != nil {
		t.Fatal(err)
	}
	if len(client.records) != 1 || client.records[0].ID != "manual" {
		t.Fatalf("cleanup did not remove only the owned TXT record: %+v", client.records)
	}
}

func TestACMEChangeDNSRecordMarksUntouchedOnLocalPreflightError(t *testing.T) {
	db, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	m := &Module{db: db}
	untouched := false
	err = m.acmeChangeDNSRecord(t.Context(), "missing-domain-id", "present", certificate.DNSRecord{
		Name:      "_acme-challenge.example.com",
		Value:     "token",
		ManagedID: new(string),
		Untouched: &untouched,
	})
	if err == nil {
		t.Fatal("expected error for missing hosted domain")
	}
	if !untouched {
		t.Fatal("expected Untouched=true when preflight fails before contacting DNS provider")
	}
}
