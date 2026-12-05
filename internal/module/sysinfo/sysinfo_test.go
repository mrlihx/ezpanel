package sysinfo

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"ezpanel/internal/auth"
	"ezpanel/internal/config"
	"ezpanel/internal/localize"
	"ezpanel/internal/server"
	"ezpanel/internal/store"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"github.com/shirou/gopsutil/v3/disk"
)

func TestRate(t *testing.T) {
	if rate(100, 200, 2) == nil || *rate(100, 200, 2) != 50 {
		t.Fatal("actual interval")
	}
	if rate(200, 100, 2) != nil || rate(0, 100, 0) != nil {
		t.Fatal("reset/first must be unknown")
	}
}
func TestQuery(t *testing.T) {
	for _, q := range []string{"sort=bad", "limit=0", "limit=101", "limit=x", "sort=cpu%3Brm"} {
		if _, _, e := parseQuery(q); e == nil {
			t.Fatal(q)
		}
	}
}

func TestProcessCommandRequiresInteractiveAdmin(t *testing.T) {
	m := &Module{}
	for _, tc := range []struct {
		session auth.Session
		want    int
	}{
		{auth.Session{Token: "session", User: store.User{ID: 1, Role: "admin"}}, http.StatusBadRequest},
		{auth.Session{Token: "session", User: store.User{ID: 1, Role: "user", Permissions: "*"}}, http.StatusForbidden},
		{auth.Session{Token: "api-token", User: store.User{ID: 1, Role: "admin"}, IsAPIToken: true, TokenScopes: "*"}, http.StatusForbidden},
	} {
		r := gin.New()
		m.Routes(r.Group("", func(c *gin.Context) { c.Set("panel.session", tc.session) }))
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/sysinfo/processes/invalid", nil))
		if w.Code != tc.want {
			t.Errorf("got %d, want %d: %s", w.Code, tc.want, w.Body.String())
		}
	}
}

func TestDashboardNetworkListKeepsPIDDetailRestricted(t *testing.T) {
	m := &Module{
		networkAttempt: time.Now(),
		networkCache:   networkSnapshot{list: []NetworkProcess{{PID: 21, Name: "example"}}},
	}
	filter := dashboardNetworkFilter{Page: 1, PageSize: 20, PID: 21, Started: 10, DetailPage: 1, DetailPageSize: 20}
	got := m.dashboardNetwork(t.Context(), filter, false, localize.Chinese)
	if got.List["total"] != 1 || got.Detail != nil || got.DetailError == "" {
		t.Fatalf("restricted dashboard subscription returned an unexpected result: %+v", got)
	}
}

func TestSharedWebSocketAndAuthentication(t *testing.T) {
	cfg, _ := config.New(t.TempDir())
	cfg.Dev = true
	db, e := store.Open(filepath.Join(t.TempDir(), "panel.db"))
	if e != nil {
		t.Fatal(e)
	}
	sql, _ := db.DB()
	defer sql.Close()
	user := store.User{Username: "admin", PasswordHash: "unused", AuthVersion: 1, Role: "admin"}
	db.Create(&user)
	a, _ := auth.New(db, cfg)
	token, _ := a.Issue(user)
	m := New(context.Background(), a)
	defer m.Close()
	r, _ := server.New(server.Options{Auth: a})
	r.RegisterModule(m)
	origin := "http://127.0.0.1:" + strconv.Itoa(cfg.Port)
	entryResponse := httptest.NewRecorder()
	r.ServeHTTP(entryResponse, httptest.NewRequest(http.MethodGet, origin+"/"+cfg.Entry, nil))
	if entryResponse.Code != http.StatusFound {
		t.Fatalf("entry returned %d", entryResponse.Code)
	}
	entry := entryResponse.Result().Cookies()[0]
	srv := httptest.NewServer(r)
	defer srv.Close()
	dialer := websocket.Dialer{}
	target := "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws/sysinfo"
	headers := http.Header{"Origin": {origin}, "Host": {strings.TrimPrefix(origin, "http://")}}
	headers.Set("Cookie", entry.Name+"="+entry.Value)
	if c, response, e := dialer.Dial(target, headers); e == nil {
		c.Close()
		t.Fatal("anonymous accepted")
	} else if response.StatusCode != 401 {
		t.Fatal(response.StatusCode)
	}
	headers.Set("Cookie", entry.Name+"="+entry.Value+"; panel_token="+token)
	headers.Set("Origin", "http://evil.example")
	if c, response, e := dialer.Dial(target, headers); e == nil {
		c.Close()
		t.Fatal("bad origin accepted")
	} else if response.StatusCode != 403 {
		t.Fatal(response.StatusCode)
	}
	headers.Set("Origin", origin)
	for _, query := range []string{"sort=cpu%3Brm", "limit=101", "limit=-1"} {
		req := httptest.NewRequest("GET", origin+"/api/sysinfo/processes?"+query, nil)
		req.AddCookie(entry)
		req.AddCookie(&http.Cookie{Name: "panel_token", Value: token})
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != 400 || !strings.Contains(w.Body.String(), `"code":1001`) {
			t.Fatal(w.Code, w.Body.String())
		}
	}

	// Host must match configured public origin; the transport still dials the test listener.
	first, _, e := dialer.Dial(target, headers)
	if e != nil {
		t.Fatal(e)
	}
	defer first.Close()
	second, _, e := dialer.Dial(target, headers)
	if e != nil {
		t.Fatal(e)
	}
	defer second.Close()
	var p, q Point
	first.SetReadDeadline(time.Now().Add(5 * time.Second))
	second.SetReadDeadline(time.Now().Add(5 * time.Second))
	if e := first.ReadJSON(&p); e != nil {
		t.Fatal(e)
	}
	if e := second.ReadJSON(&q); e != nil {
		t.Fatal(e)
	}
	if !p.TS.Equal(q.TS) {
		t.Fatal("clients did not share current sample")
	}
	m.mu.RLock()
	if len(m.clients) != 2 {
		t.Fatal("missing subscriptions")
	}
	m.mu.RUnlock()
	dashboard, _, e := dialer.Dial(target+"?view=dashboard", headers)
	if e != nil {
		t.Fatal(e)
	}
	defer dashboard.Close()
	_ = dashboard.SetReadDeadline(time.Now().Add(5 * time.Second))
	var frame dashboardFrame
	if e := dashboard.ReadJSON(&frame); e != nil || frame.Point == nil || frame.Overview == nil || len(frame.Top["cpu"]) == 0 || len(frame.Top["mem"]) == 0 {
		t.Fatalf("dashboard snapshot missing: %v", e)
	}
	filter := dashboardProcessFilter{Sort: "mem", Keyword: strconv.Itoa(os.Getpid())}
	if e := dashboard.WriteJSON(dashboardSubscription{Processes: &filter}); e != nil {
		t.Fatal(e)
	}
	_ = dashboard.SetReadDeadline(time.Now().Add(10 * time.Second))
	for frame.Processes == nil {
		frame = dashboardFrame{}
		if e := dashboard.ReadJSON(&frame); e != nil {
			t.Fatal(e)
		}
	}
	if frame.Processes.Filter != filter {
		t.Fatal(frame.Processes.Filter)
	}
	var current Process
	for _, p := range frame.Processes.List {
		if p.PID == int32(os.Getpid()) && p.Name != "" && p.MemoryBytes != nil && *p.MemoryBytes > 0 {
			current = p
			break
		}
	}
	if current.Started == 0 {
		t.Fatal("dashboard process subscription omitted the current process or its memory")
	}
	req := httptest.NewRequest(http.MethodGet, origin+"/api/sysinfo/processes?sort=mem&limit=1", nil)
	req.AddCookie(entry)
	req.AddCookie(&http.Cookie{Name: "panel_token", Value: token})
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	var page struct{ Data []Process }
	if err := json.Unmarshal(w.Body.Bytes(), &page); w.Code != http.StatusOK || err != nil || len(page.Data) != 1 {
		t.Fatalf("HTTP process list returned %d: %s", w.Code, w.Body.String())
	}
	path := origin + "/api/sysinfo/processes/" + filter.Keyword + "?started=" + strconv.FormatInt(current.Started, 10)
	req = httptest.NewRequest(http.MethodGet, path, nil)
	req.AddCookie(entry)
	req.AddCookie(&http.Cookie{Name: "panel_token", Value: token})
	w = httptest.NewRecorder()
	r.ServeHTTP(w, req)
	var detail struct{ Data Process }
	if err := json.Unmarshal(w.Body.Bytes(), &detail); w.Code != http.StatusOK || err != nil || detail.Data.PID != current.PID {
		t.Fatalf("HTTP process detail returned %d for PID %d: %v", w.Code, current.PID, err)
	}
	if os.Getenv("PANEL_TEST_WS_REVOCATION") == "1" {
		db.Model(&user).Update("auth_version", 2)
		first.SetReadDeadline(time.Now().Add(65 * time.Second))
		for {
			if _, _, e := first.ReadMessage(); e != nil {
				if !websocket.IsCloseError(e, 4001) {
					t.Fatalf("expected revoked-session close: %v", e)
				}
				break
			}
		}
	}
	m.Close()
	_ = first.SetReadDeadline(time.Now().Add(5 * time.Second))
	for {
		_, _, e := first.ReadMessage()
		if e != nil {
			if timeout, ok := e.(net.Error); ok && timeout.Timeout() {
				t.Fatal("shutdown kept socket open")
			}
			break
		}
	}
}

func TestFirstSampleAndSlowSubscriber(t *testing.T) {
	ch := make(chan Point, 1)
	ch <- Point{}
	m := &Module{clients: map[chan Point]struct{}{ch: {}}}
	finished := make(chan struct{})
	go func() { m.sample(context.Background()); close(finished) }()
	select {
	case <-finished:
	case <-time.After(5 * time.Second):
		t.Fatal("slow subscriber blocked sampling")
	}
	if m.point.CPU != nil || m.point.NetUp != nil || m.point.NetDown != nil || m.point.DiskRead != nil || m.point.DiskWrite != nil {
		t.Fatal("first sample must not invent rates")
	}
	rows, err := m.sampleProcesses(t.Context())
	if err != nil || len(rows["cpu"]) == 0 {
		t.Fatal("first process sample must contain running processes")
	}
	for _, p := range rows["cpu"] {
		if p.CPU != nil {
			t.Fatal("first process CPU must be unknown")
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	m.processAt = time.Now().Add(-3 * time.Second)
	last, err := m.sampleProcesses(ctx)
	if err == nil || len(last["cpu"]) != len(rows["cpu"]) {
		t.Fatal("cancelled sampling replaced the previous process list")
	}
	if m.overview.Hostname == "" {
		t.Fatal("real host not collected")
	}
}

func TestPhysicalDisksAvoidDoubleCounting(t *testing.T) {
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "sda", "device"), 0700)
	os.MkdirAll(filepath.Join(root, "dm-0"), 0700)
	stats := map[string]disk.IOCountersStat{"sda": {ReadBytes: 100}, "sda1": {ReadBytes: 100}, "dm-0": {ReadBytes: 100}}
	result := physicalDisks(stats, root)
	if len(result) != 1 || result["sda"].ReadBytes != 100 {
		t.Fatal(result)
	}
	if physicalDisks(stats, filepath.Join(root, "missing")) != nil {
		t.Fatal("missing source must be unknown")
	}
}

func TestParseLoadProcs(t *testing.T) {
	r, tot := parseLoadProcs("0.12 0.18 0.15 2/345 12345\n")
	if r != 2 || tot != 345 {
		t.Fatalf("got %d/%d, want 2/345", r, tot)
	}
	for _, bad := range []string{"", "0.1 0.2 0.3", "0.1 0.2 0.3 bad 1", "0.1 0.2 0.3 -1/10 1", "0.1 0.2 0.3 a/b 1"} {
		if r, tot := parseLoadProcs(bad); r != 0 || tot != 0 {
			t.Fatalf("parseLoadProcs(%q) = %d/%d, want 0/0", bad, r, tot)
		}
	}
	if r, tot := readLoadProcs(filepath.Join(t.TempDir(), "missing")); r != 0 || tot != 0 {
		t.Fatalf("missing file returned %d/%d, want 0/0", r, tot)
	}
}

func TestHistoryRingBuffer(t *testing.T) {
	var h compactHistory
	base := time.Now().UTC().Truncate(time.Second)
	cpuVal := 42.5
	upVal := 1024.0
	readVal := 512.0
	for i := 0; i < historyCapacity+50; i++ {
		p := Point{
			TS:       base.Add(time.Duration(i) * historySampleInterval),
			CPU:      &cpuVal,
			Networks: []Network{{Name: "eth0", Up: &upVal, Sent: uint64(i)}},
			Disks:    []DiskIO{{Name: "vda", Read: &readVal}},
		}
		if i%2 == 0 {
			p.Load1 = &cpuVal
		}
		h.push(p)
	}
	if h.count != historyCapacity {
		t.Fatalf("expected count=%d, got %d", historyCapacity, h.count)
	}
	last := h.unpack(h.slots[(h.head+h.count-1)%historyCapacity])
	if last.CPU == nil || *last.CPU != cpuVal || len(last.Networks) != 1 || last.Networks[0].Name != "eth0" || *last.Networks[0].Up != upVal || len(last.Disks) != 1 || last.Disks[0].Name != "vda" || *last.Disks[0].Read != readVal {
		t.Fatalf("unpacked point mismatch: %+v", last)
	}
}
