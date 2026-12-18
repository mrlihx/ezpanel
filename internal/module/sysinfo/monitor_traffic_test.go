package sysinfo

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func TestMonitorTrafficSplitsAtLocalMidnight(t *testing.T) {
	zone := time.FixedZone("UTC+8", 8*60*60)
	midnight := time.Date(2026, 12, 18, 0, 0, 0, 0, zone)
	totals := monitorTrafficTotals{
		zone: zone, maxGap: 2 * time.Minute,
	}
	totals.add(Point{TS: midnight.Add(-time.Minute), Networks: []Network{
		{Name: "eth0", Sent: 800, Recv: 1600},
		{Name: "eth1", Sent: 1200, Recv: 2400},
	}})
	totals.add(Point{TS: midnight.Add(time.Minute), Networks: []Network{
		{Name: "eth0", Sent: 1200, Recv: 2400},
		{Name: "eth1", Sent: 2000, Recv: 4000},
	}})
	if len(totals.days) != 2 {
		t.Fatalf("days: %+v", totals.days)
	}
	for i, date := range []string{"2026-12-17", "2026-12-18"} {
		if row := totals.days[i]; row.Date != date || row.Up != 600 || row.Down != 1200 {
			t.Errorf("day %d: %+v", i, row)
		}
	}
}

func TestMonitorTrafficSkipsCounterResetAndGap(t *testing.T) {
	start := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	totals := monitorTrafficTotals{
		zone:   time.UTC,
		maxGap: 2 * time.Minute,
	}
	totals.add(Point{TS: start, Networks: []Network{{Name: "eth0", Sent: 500, Recv: 100}}})
	totals.add(Point{TS: start.Add(time.Minute), Networks: []Network{
		{Name: "eth0", Sent: 10, Recv: 200},
		{Name: "new", Sent: 900, Recv: 900},
	}})
	totals.add(Point{TS: start.Add(5 * time.Minute), Networks: []Network{{Name: "eth0", Sent: 800, Recv: 900}}})
	if len(totals.days) != 1 || totals.days[0].Up != 0 || totals.days[0].Down != 100 {
		t.Fatalf("days: %+v", totals.days)
	}
}

func TestMonitorTrafficListsAllRetainedDaysWithoutFilters(t *testing.T) {
	m := &Module{}
	m.SetMonitorStorage(t.TempDir())
	today := time.Now().UTC().Truncate(24 * time.Hour)
	for _, offset := range []int{-3, -2, -1} {
		start := today.AddDate(0, 0, offset).Add(time.Hour)
		day := start.Format(monitorDayLayout)
		sent := uint64(100)
		if offset == -2 {
			sent = 0
		}
		for i, counters := range []uint64{0, sent} {
			if err := m.monitor.append(Point{
				TS:       start.Add(time.Duration(i) * time.Minute),
				Networks: []Network{{Name: "eth0", Sent: counters}, {Name: "eth1", Sent: counters}},
			}, day); err != nil {
				t.Fatal(err)
			}
		}
	}
	r := gin.New()
	r.GET("/traffic", m.monitorTraffic)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/traffic?start=0&end=0&device=eth0", nil))
	var response struct{ Data []monitorTrafficDay }
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil || w.Code != http.StatusOK {
		t.Fatalf("traffic response %d %s: %v", w.Code, w.Body.String(), err)
	}
	if len(response.Data) != 2 {
		t.Fatalf("days: %+v", response.Data)
	}
	for i, offset := range []int{-1, -3} {
		row := response.Data[i]
		if row.Date != today.AddDate(0, 0, offset).Format(monitorDayLayout) || row.Up != 200 {
			t.Errorf("day %d: %+v", i, row)
		}
	}
}
