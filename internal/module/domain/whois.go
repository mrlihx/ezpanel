package domain

import (
	"bufio"
	"context"
	"encoding/json"
	"ezpanel/internal/localize"

	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// LookupDomainExpiry 优先通过 RDAP（其次 WHOIS 43 端口）查询域名到期时间。
func (m *Module) LookupDomainExpiry(ctx context.Context, domainName string) (*time.Time, error) {
	domainName = normalizeDomainName(domainName)
	if domainName == "" {
		return nil, localize.Error("domain.whois_no_domain")
	}
	lookupCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()

	if exp, err := m.lookupRDAPExpiry(lookupCtx, domainName); err == nil && exp != nil {
		return exp, nil
	}
	return lookupWHOISExpiry(lookupCtx, domainName)
}

func (m *Module) lookupRDAPExpiry(ctx context.Context, domainName string) (*time.Time, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://rdap.org/domain/"+url.PathEscape(domainName), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/rdap+json, application/json")
	client := *m.client
	client.CheckRedirect = func(r *http.Request, via []*http.Request) error {
		if len(via) >= 5 || !strings.EqualFold(r.URL.Scheme, "https") {
			return http.ErrUseLastResponse
		}
		return nil
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, localize.Error("domain.rdap_no_match")
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, err
	}
	var payload struct {
		Events []struct {
			EventAction string `json:"eventAction"`
			EventDate   string `json:"eventDate"`
		} `json:"events"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, err
	}
	for _, ev := range payload.Events {
		if strings.EqualFold(strings.TrimSpace(ev.EventAction), "expiration") && ev.EventDate != "" {
			if t, ok := parseExpiryDateString(ev.EventDate); ok {
				return &t, nil
			}
		}
	}
	return nil, localize.Error("domain.rdap_no_expiry")
}

func queryWHOISServer(ctx context.Context, server, query string) (string, error) {
	if strings.ContainsAny(query, "\r\n\x00") || strings.ContainsAny(server, "\r\n\x00") {
		return "", localize.Error("domain.invalid_domain")
	}
	dialer := &net.Dialer{Timeout: 4 * time.Second}
	conn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(server, "43"))
	if err != nil {
		return "", err
	}
	defer conn.Close()
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	} else {
		_ = conn.SetDeadline(time.Now().Add(4 * time.Second))
	}
	if _, err := conn.Write([]byte(query + "\r\n")); err != nil {
		return "", err
	}
	raw, err := io.ReadAll(io.LimitReader(conn, 256<<10))
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

func lookupWHOISExpiry(ctx context.Context, domainName string) (*time.Time, error) {
	ianaResp, err := queryWHOISServer(ctx, "whois.iana.org", domainName)
	if err != nil {
		return nil, err
	}
	refer := ""
	scanner := bufio.NewScanner(strings.NewReader(ianaResp))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		lower := strings.ToLower(line)
		if strings.HasPrefix(lower, "refer:") || strings.HasPrefix(lower, "whois:") {
			_, val, _ := strings.Cut(line, ":")
			val = strings.TrimSpace(val)
			if val != "" {
				refer = val
				break
			}
		}
	}
	if refer == "" {
		return nil, localize.Error("domain.whois_no_server")
	}
	resp, err := queryWHOISServer(ctx, refer, domainName)
	if err != nil {
		return nil, err
	}
	return parseWHOISExpiryText(resp)
}

func parseWHOISExpiryText(text string) (*time.Time, error) {
	prefixes := []string{
		"registry expiry date:",
		"registrar registration expiration date:",
		"expiration time:",
		"expiration date:",
		"expiry date:",
		"paid-till:",
		"expire:",
		"expires:",
		"domain expiration date:",
	}
	scanner := bufio.NewScanner(strings.NewReader(text))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		lower := strings.ToLower(line)
		for _, p := range prefixes {
			if strings.HasPrefix(lower, p) {
				val := strings.TrimSpace(line[len(p):])
				if t, ok := parseExpiryDateString(val); ok {
					return &t, nil
				}
			}
		}
	}
	return nil, localize.Error("domain.whois_parse_expiry")
}

func parseExpiryDateString(raw string) (time.Time, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return time.Time{}, false
	}
	layouts := []string{
		time.RFC3339,
		time.RFC3339Nano,
		"2006-01-02 15:04:05",
		"2006-01-02T15:04:05Z",
		"2006-01-02T15:04:05-0700",
		"2006-01-02",
		"2006.01.02",
		"2006/01/02",
		"02-Jan-2006",
	}
	for _, layout := range layouts {
		if t, err := time.Parse(layout, s); err == nil {
			noon := time.Date(t.Year(), t.Month(), t.Day(), 12, 0, 0, 0, time.UTC)
			return noon, true
		}
	}
	if len(s) >= 10 {
		if t, err := time.Parse("2006-01-02", s[:10]); err == nil {
			noon := time.Date(t.Year(), t.Month(), t.Day(), 12, 0, 0, 0, time.UTC)
			return noon, true
		}
	}
	return time.Time{}, false
}
