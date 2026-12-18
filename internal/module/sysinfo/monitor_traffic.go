package sysinfo

import (
	"slices"
	"time"

	"ezpanel/internal/response"
	"github.com/gin-gonic/gin"
)

type monitorTrafficDay struct {
	Date string  `json:"date"`
	Up   float64 `json:"up"`
	Down float64 `json:"down"`
}

type monitorTrafficTotals struct {
	zone     *time.Location
	maxGap   time.Duration
	previous Point
	prevNets map[string]Network
	days     []monitorTrafficDay
}

func (totals *monitorTrafficTotals) add(point Point) {
	previous := totals.previous
	totals.previous = point
	elapsed := point.TS.Sub(previous.TS)
	if elapsed <= 0 || elapsed > totals.maxGap {
		return
	}
	from, until := previous.TS, point.TS
	var up, down uint64
	if totals.prevNets == nil {
		totals.prevNets = make(map[string]Network, len(previous.Networks))
	} else {
		clear(totals.prevNets)
	}
	for _, n := range previous.Networks {
		totals.prevNets[n.Name] = n
	}
	// 逐网卡比较累计计数，避免接口增减时把已有的累计流量重复计入。
	for _, current := range point.Networks {
		old, ok := totals.prevNets[current.Name]
		if !ok {
			continue
		}
		if current.Sent >= old.Sent {
			up += current.Sent - old.Sent
		}
		if current.Recv >= old.Recv {
			down += current.Recv - old.Recv
		}
	}
	if up == 0 && down == 0 {
		return
	}
	// 跨日的采样按相交时间比例分配。
	for from.Before(until) {
		local := from.In(totals.zone)
		date := local.Format(monitorDayLayout)
		y, m, d := local.Date()
		boundary := time.Date(y, m, d, 0, 0, 0, 0, totals.zone).AddDate(0, 0, 1)
		if !boundary.After(from) || boundary.After(until) {
			boundary = until
		}
		if len(totals.days) == 0 || totals.days[len(totals.days)-1].Date != date {
			totals.days = append(totals.days, monitorTrafficDay{Date: date})
		}
		row := &totals.days[len(totals.days)-1]
		ratio := float64(boundary.Sub(from)) / float64(elapsed)
		row.Up += float64(up) * ratio
		row.Down += float64(down) * ratio
		from = boundary
	}
}

func (m *Module) monitorTraffic(c *gin.Context) {
	zone, err := time.LoadLocation(c.DefaultQuery("zone", "UTC"))
	if err != nil {
		response.FailEvent(c, response.Invalid, "api.the_time_frame_is_invalid")
		return
	}
	a := &m.monitor
	a.mu.Lock()
	settings, dir := a.settings, a.dir
	a.mu.Unlock()
	now := time.Now()
	cutoff := monitorCutoff(now, settings.RetentionDays)
	totals := monitorTrafficTotals{
		zone: zone, days: []monitorTrafficDay{}, maxGap: 2 * time.Minute,
	}
	if err := walkMonitorPoints(c.Request.Context(), dir, cutoff, now, totals.add); err != nil {
		response.FailError(c, response.System, err)
		return
	}
	if !settings.Enabled {
		// 停止长监控后仍可查询已落盘的历史，只补计尚未落盘的实时采样。
		totals.maxGap = 2 * historySampleInterval
		start := max(now.Add(-historySpan).UnixMilli(), totals.previous.TS.UnixMilli())
		m.visitRecentPoints(start, now.UnixMilli(), false, totals.add)
	}
	slices.Reverse(totals.days)
	response.OK(c, totals.days)
}
