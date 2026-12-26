package sitemonitor

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"ezpanel/internal/auth"
	"ezpanel/internal/pkgmgr"
	"ezpanel/internal/response"
	"ezpanel/internal/store"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"golang.org/x/sync/errgroup"
	"gorm.io/gorm"
)

func readTailLines(path string, maxBytes int64, maxLines int) []string {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || info.Size() == 0 {
		return nil
	}
	startOffset := int64(0)
	if info.Size() > maxBytes {
		startOffset = info.Size() - maxBytes
	}
	if startOffset > 0 {
		if _, err := f.Seek(startOffset, io.SeekStart); err != nil {
			return nil
		}
	}
	reader := bufio.NewReaderSize(f, 32*1024)
	if startOffset > 0 {
		_, _ = reader.ReadString('\n') // 丢弃可能被截断的首行
	}
	var lines []string
	for {
		line, err := reader.ReadString('\n')
		trimmed := strings.TrimRight(line, "\r\n")
		if trimmed != "" {
			lines = append(lines, trimmed)
		}
		if err != nil {
			break
		}
	}
	if maxLines > 0 && len(lines) > maxLines {
		lines = lines[len(lines)-maxLines:]
	}
	return lines
}

func (m *Module) listSiteOptions(c *gin.Context) {
	var sites []store.Website
	_ = m.db.WithContext(c.Request.Context()).Select("id, name, domains").Order("created_at desc").Find(&sites).Error
	type siteOpt struct {
		SiteID  string `json:"siteId"`
		Name    string `json:"name"`
		Domains string `json:"domains"`
	}
	out := make([]siteOpt, 0, len(sites))
	for _, s := range sites {
		out = append(out, siteOpt{SiteID: s.ID, Name: s.Name, Domains: s.Domains})
	}
	response.OK(c, out)
}

func randomID(prefix string) string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return prefix + "-" + hex.EncodeToString(b)
}

func parseTimeRange(c *gin.Context) (int64, int64, int64, int64, string) {
	now := time.Now()
	todayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()).Unix()
	rangeParam := strings.TrimSpace(c.DefaultQuery("range", "today"))
	dateParam := strings.TrimSpace(c.Query("date"))
	startParam := strings.TrimSpace(c.Query("startDate"))
	endParam := strings.TrimSpace(c.Query("endDate"))

	if startParam != "" && endParam != "" {
		if st, err1 := time.ParseInLocation("2006-01-02", startParam, now.Location()); err1 == nil {
			if et, err2 := time.ParseInLocation("2006-01-02", endParam, now.Location()); err2 == nil {
				s := st.Unix()
				e := et.Add(24 * time.Hour).Unix()
				dur := e - s
				return s, e, s - dur, s, "custom"
			}
		}
	}
	if dateParam != "" {
		if dt, err := time.ParseInLocation("2006-01-02", dateParam, now.Location()); err == nil {
			s := dt.Unix()
			e := s + 86400
			return s, e, s - 86400, s, "date"
		}
	}
	switch rangeParam {
	case "yesterday":
		return todayStart - 86400, todayStart, todayStart - 2*86400, todayStart - 86400, "yesterday"
	case "7d":
		s := todayStart - 6*86400
		return s, todayStart + 86400, s - 7*86400, s, "7d"
	case "30d":
		s := todayStart - 29*86400
		return s, todayStart + 86400, s - 30*86400, s, "30d"
	default:
		return todayStart, todayStart + 86400, todayStart - 86400, todayStart, "today"
	}
}

type summaryCounts struct {
	PV       int64 `json:"pv"`
	UV       int64 `json:"uv"`
	IPs      int64 `json:"ips"`
	Requests int64 `json:"requests"`
	Traffic  int64 `json:"traffic"`
	Spiders  int64 `json:"spiders"`
	Slow     int64 `json:"slow"`
	Errors   int64 `json:"errors"`
}

const summaryColumns = `
		COUNT(*) AS requests,
		COALESCE(SUM(CASE WHEN is_pv = 1 THEN 1 ELSE 0 END), 0) AS pv,
		COUNT(DISTINCT CASE WHEN is_pv = 1 THEN ip END) AS uv,
		COUNT(DISTINCT ip) AS ips,
		COALESCE(SUM(bytes_out), 0) AS traffic,
		COALESCE(SUM(CASE WHEN spider_type != '' THEN 1 ELSE 0 END), 0) AS spiders,
		COALESCE(SUM(CASE WHEN is_slow = 1 THEN 1 ELSE 0 END), 0) AS slow,
		COALESCE(SUM(CASE WHEN status >= 400 THEN 1 ELSE 0 END), 0) AS errors`

func (m *Module) querySummary(ctx context.Context, siteID string, startTS, endTS int64) (summaryCounts, error) {
	var out summaryCounts
	q := m.queryDB().WithContext(ctx).Model(&AccessLogRow{}).Where("occurred_at >= ? AND occurred_at < ?", startTS, endTS)
	if siteID != "" {
		q = q.Where("site_id = ?", siteID)
	}
	err := q.Select(summaryColumns).Scan(&out).Error
	return out, err
}

func (m *Module) querySiteSummaries(ctx context.Context, startTS, endTS int64) (map[string]summaryCounts, error) {
	var rows []struct {
		SiteID string
		Counts summaryCounts `gorm:"embedded"`
	}
	if err := m.queryDB().WithContext(ctx).Model(&AccessLogRow{}).
		Select("site_id, "+summaryColumns).Where("occurred_at >= ? AND occurred_at < ?", startTS, endTS).
		Group("site_id").Scan(&rows).Error; err != nil {
		return nil, err
	}
	bySite := make(map[string]summaryCounts, len(rows))
	for _, row := range rows {
		bySite[row.SiteID] = row.Counts
	}
	return bySite, nil
}

func (m *Module) overview(c *gin.Context) {
	siteID := strings.TrimSpace(c.Query("siteId"))
	startTS, endTS, prevStart, prevEnd, rangeKey := parseTimeRange(c)
	granularity := strings.TrimSpace(c.DefaultQuery("granularity", "hour")) // hour | minute
	compare := strings.TrimSpace(c.DefaultQuery("compare", "prev"))         // prev | lastweek | none

	ctx := c.Request.Context()
	now := time.Now().Unix()
	activeUsers, curQPS, curAvgMs, curTraffic, rtPoints := m.realtime.snapshot(siteID, now)

	// 趋势分析序列
	trendStartTS := startTS
	stepSec := int64(3600)
	if granularity == "minute" {
		stepSec = 60
		// 分钟粒度若范围大于 1 天则只取最近 24 小时，避免点数过多
		if endTS-trendStartTS > 86400 {
			trendStartTS = endTS - 86400
		}
	} else if rangeKey == "7d" || rangeKey == "30d" || (endTS-trendStartTS) > 86400 {
		stepSec = 86400
	}

	type trendBucket struct {
		TS          int64  `json:"ts"`
		Label       string `json:"label"`
		PV          int64  `json:"pv"`
		UV          int64  `json:"uv"`
		IPs         int64  `json:"ips"`
		Traffic     int64  `json:"traffic"`
		Requests    int64  `json:"requests"`
		PC          int64  `json:"pc"`
		Mobile      int64  `json:"mobile"`
		GetCount    int64  `json:"getCount"`
		PostCount   int64  `json:"postCount"`
		SlowCount   int64  `json:"slowCount"`
		SpiderCount int64  `json:"spiderCount"`
	}
	buildSeries := func(gctx context.Context, s, e int64) ([]trendBucket, error) {
		var aggregates []trendBucket
		q := m.queryDB().WithContext(gctx).Model(&AccessLogRow{}).
			Select(`((occurred_at - ?) / ?) * ? + ? AS ts,
				SUM(CASE WHEN is_pv THEN 1 ELSE 0 END) AS pv,
				COUNT(DISTINCT CASE WHEN is_pv THEN NULLIF(ip, '') END) AS uv,
				COUNT(DISTINCT NULLIF(ip, '')) AS ips, SUM(bytes_out) AS traffic, COUNT(*) AS requests,
				SUM(CASE WHEN spider_type = '' AND instr(lower(ua), 'mobile') = 0 AND instr(lower(ua), 'android') = 0 AND instr(lower(ua), 'iphone') = 0 AND instr(lower(ua), 'ipad') = 0 THEN 1 ELSE 0 END) AS pc,
				SUM(CASE WHEN instr(lower(ua), 'mobile') > 0 OR instr(lower(ua), 'android') > 0 OR instr(lower(ua), 'iphone') > 0 OR instr(lower(ua), 'ipad') > 0 THEN 1 ELSE 0 END) AS mobile,
				SUM(CASE WHEN upper(method) = 'GET' THEN 1 ELSE 0 END) AS get_count,
				SUM(CASE WHEN upper(method) = 'POST' THEN 1 ELSE 0 END) AS post_count,
				SUM(CASE WHEN is_slow THEN 1 ELSE 0 END) AS slow_count,
				SUM(CASE WHEN spider_type != '' THEN 1 ELSE 0 END) AS spider_count`, s, stepSec, stepSec, s).
			Where("occurred_at >= ? AND occurred_at < ?", s, e)
		if siteID != "" {
			q = q.Where("site_id = ?", siteID)
		}
		if err := q.Group("ts").Scan(&aggregates).Error; err != nil {
			return nil, err
		}
		buckets := make(map[int64]trendBucket, len(aggregates))
		for _, aggregate := range aggregates {
			buckets[aggregate.TS] = aggregate
		}
		var out []trendBucket
		layout := "15:04"
		if stepSec >= 86400 {
			layout = "01-02"
		}
		for ts := s; ts < e; ts += stepSec {
			item := buckets[ts]
			item.TS = ts
			item.Label = time.Unix(ts, 0).Format(layout)
			out = append(out, item)
		}
		return out, nil
	}

	type spiderSeries struct {
		Labels []string           `json:"labels"`
		Series map[string][]int64 `json:"series"`
	}
	type spiderHourAgg struct {
		Hour       int
		SpiderType string
		Cnt        int64
	}
	type uriTop struct {
		URI      string `json:"uri"`
		Requests int64  `json:"requests"`
		PV       int64  `json:"pv"`
		UV       int64  `json:"uv"`
	}
	type sourceTop struct {
		Source   string `json:"source"`
		Requests int64  `json:"requests"`
	}

	var (
		cur, prev    summaryCounts
		summaryErr   error
		trendMain    []trendBucket
		trendCompare []trendBucket
		seriesErr    error
		spAggs       []spiderHourAgg
		topURIs      []uriTop
		topSources   []sourceTop
		topIPs       []sourceTop
	)

	// 利用 WAL 只读连接池并发执行独立的统计查询，避免大时间跨度下串行排队。
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(4)

	g.Go(func() error {
		v, err := m.querySummary(gctx, siteID, startTS, endTS)
		if err != nil {
			summaryErr = err
			return err
		}
		cur = v
		return nil
	})
	g.Go(func() error {
		v, err := m.querySummary(gctx, siteID, prevStart, prevEnd)
		if err != nil {
			summaryErr = err
			return err
		}
		prev = v
		return nil
	})
	g.Go(func() error {
		v, err := buildSeries(gctx, trendStartTS, endTS)
		if err != nil {
			seriesErr = err
			return err
		}
		trendMain = v
		return nil
	})
	if compare == "prev" || compare == "lastweek" {
		cs, ce := trendStartTS-(endTS-trendStartTS), trendStartTS
		if compare == "lastweek" {
			cs, ce = trendStartTS-7*86400, endTS-7*86400
		}
		g.Go(func() error {
			v, err := buildSeries(gctx, cs, ce)
			if err != nil {
				seriesErr = err
				return err
			}
			trendCompare = v
			return nil
		})
	}
	g.Go(func() error {
		sq := m.queryDB().WithContext(gctx).Model(&AccessLogRow{}).
			Select("CAST(strftime('%H', occurred_at, 'unixepoch', 'localtime') AS INTEGER) AS hour, spider_type, COUNT(*) AS cnt").
			Where("occurred_at >= ? AND occurred_at < ? AND spider_type != ''", startTS, endTS)
		if siteID != "" {
			sq = sq.Where("site_id = ?", siteID)
		}
		_ = sq.Group("hour, spider_type").Scan(&spAggs).Error
		return nil
	})
	g.Go(func() error {
		uq := m.queryDB().WithContext(gctx).Model(&AccessLogRow{}).
			Select("uri, COUNT(*) AS requests, COALESCE(SUM(CASE WHEN is_pv=1 THEN 1 ELSE 0 END),0) AS pv, COUNT(DISTINCT CASE WHEN is_pv=1 THEN ip END) AS uv").
			Where("occurred_at >= ? AND occurred_at < ?", startTS, endTS)
		if siteID != "" {
			uq = uq.Where("site_id = ?", siteID)
		}
		_ = uq.Group("uri").Order("requests DESC").Limit(100).Scan(&topURIs).Error
		return nil
	})
	g.Go(func() error {
		rq := m.queryDB().WithContext(gctx).Model(&AccessLogRow{}).
			Select("CASE WHEN referer = '' THEN '直接访问' ELSE referer END AS source, COUNT(*) AS requests").
			Where("occurred_at >= ? AND occurred_at < ?", startTS, endTS)
		if siteID != "" {
			rq = rq.Where("site_id = ?", siteID)
		}
		_ = rq.Group("source").Order("requests DESC").Limit(100).Scan(&topSources).Error
		return nil
	})
	g.Go(func() error {
		iq := m.queryDB().WithContext(gctx).Model(&AccessLogRow{}).
			Select("ip AS source, COUNT(*) AS requests").
			Where("occurred_at >= ? AND occurred_at < ?", startTS, endTS)
		if siteID != "" {
			iq = iq.Where("site_id = ?", siteID)
		}
		_ = iq.Group("ip").Order("requests DESC").Limit(100).Scan(&topIPs).Error
		return nil
	})

	_ = g.Wait()
	if summaryErr != nil {
		response.FailEvent(c, response.System, "api.failed_to_read_website_log")
		return
	}
	if seriesErr != nil {
		response.Fail(c, response.Internal, "")
		return
	}

	// 组装蜘蛛按小时统计序列
	spLabels := make([]string, 24)
	for h := 0; h < 24; h++ {
		spLabels[h] = strconv.Itoa(h)
		if h < 10 {
			spLabels[h] = "0" + spLabels[h]
		}
		spLabels[h] += ":00"
	}
	spMap := make(map[string][]int64, len(AllSpiderTypes)+4)
	for _, st := range AllSpiderTypes {
		spMap[st] = make([]int64, 24)
	}
	for _, cr := range m.loadSpiderRules(ctx) {
		if cr.Enabled && cr.Name != "" {
			if _, ok := spMap[cr.Name]; !ok {
				spMap[cr.Name] = make([]int64, 24)
			}
		}
	}
	for _, row := range spAggs {
		if row.Hour >= 0 && row.Hour < 24 {
			arr, ok := spMap[row.SpiderType]
			if !ok {
				arr = make([]int64, 24)
				spMap[row.SpiderType] = arr
			}
			arr[row.Hour] += row.Cnt
		}
	}

	if topURIs == nil {
		topURIs = []uriTop{}
	}
	if topSources == nil {
		topSources = []sourceTop{}
	}
	if topIPs == nil {
		topIPs = []sourceTop{}
	}

	response.OK(c, gin.H{
		"activeUsers":  activeUsers,
		"summary":      cur,
		"prevSummary":  prev,
		"trend":        trendMain,
		"trendCompare": trendCompare,
		"spiderChart":  spiderSeries{Labels: spLabels, Series: spMap},
		"realtime":     rtPoints,
		"curQPS":       curQPS,
		"curAvgMs":     curAvgMs,
		"curTraffic":   curTraffic,
		"topUris":      topURIs,
		"topSources":   topSources,
		"topIps":       topIPs,
	})
}

func monitorList(c *gin.Context, rows any, total int64, fields gin.H) {
	if fields == nil {
		fields = gin.H{}
	}
	fields["total"] = total
	key := "items"
	if response.IsV2(c) {
		key = "list"
	}
	fields[key] = rows
	response.OK(c, fields)
}

// 旧接口保留 pageSize 以及无效参数时的默认值。
func monitorPage(c *gin.Context, defaultSize int) (page, size int, ok bool) {
	const maxSize = 100
	if response.IsV2(c) {
		return response.Page(c, maxSize, defaultSize)
	}
	page, _ = strconv.Atoi(c.DefaultQuery("page", "1"))
	size, _ = strconv.Atoi(c.Query("pageSize"))
	if size < 1 || size > maxSize {
		size = defaultSize
	}
	return max(page, 1), size, true
}

func (m *Module) listSites(c *gin.Context) {
	paged := response.IsV2(c) || response.PageRequested(c)
	page, size, ok := response.Page(c, 100, 10)
	if !ok {
		return
	}
	startTS, endTS, _, _, _ := parseTimeRange(c)
	ctx := c.Request.Context()
	var sites []struct {
		ID, Name, Domains         string
		CDNEnabled, CDNConfigured bool
	}
	if err := m.db.WithContext(ctx).Model(&store.Website{}).
		Select(`websites.id, websites.name, websites.domains,
			COALESCE(website_cdn.enabled, 0) AS cdn_enabled,
			COALESCE(website_cdn.header, '') <> '' AS cdn_configured`).
		Joins("LEFT JOIN website_cdn ON website_cdn.site_id = websites.id").
		Order("websites.created_at DESC").Scan(&sites).Error; err != nil {
		response.FailEvent(c, response.System, "api.failed_to_read_site_monitor_list")
		return
	}
	cfgMap := m.loadSiteConfigMap(ctx)
	now := time.Now().Unix()

	type siteStat struct {
		SiteID          string  `json:"siteId"`
		Name            string  `json:"name"`
		Domains         string  `json:"domains"`
		PV              int64   `json:"pv"`
		UV              int64   `json:"uv"`
		IPs             int64   `json:"ips"`
		Traffic         int64   `json:"traffic"`
		RealtimeTraffic int64   `json:"realtimeTraffic"`
		QPS             float64 `json:"qps"`
		Requests        int64   `json:"requests"`
		SlowRequests    int64   `json:"slowRequests"`
		Errors          int64   `json:"errors"`
		Spiders         int64   `json:"spiders"`
		Enabled         bool    `json:"enabled"`
		CDNEnabled      bool    `json:"cdnEnabled"`
		CDNConfigured   bool    `json:"cdnConfigured"`
		SlowThresholdMs int     `json:"slowThresholdMs"`
	}

	total, err := m.querySummary(ctx, "", startTS, endTS)
	if err != nil {
		response.FailEvent(c, response.System, "api.failed_to_read_site_monitor_list")
		return
	}
	aggBySite, err := m.querySiteSummaries(ctx, startTS, endTS)
	if err != nil {
		response.FailEvent(c, response.System, "api.failed_to_read_site_monitor_list")
		return
	}

	var totalQPS float64
	var list []siteStat
	for _, s := range sites {
		sum := aggBySite[s.ID]
		_, qps, _, rtTraffic, _ := m.realtime.snapshot(s.ID, now)
		enabled := true
		slowMs := 0
		if sc, ok := cfgMap[s.ID]; ok {
			enabled = sc.Enabled
			slowMs = sc.SlowThresholdMs
		}
		totalQPS += qps

		list = append(list, siteStat{
			SiteID:          s.ID,
			Name:            s.Name,
			Domains:         s.Domains,
			PV:              sum.PV,
			UV:              sum.UV,
			IPs:             sum.IPs,
			Traffic:         sum.Traffic,
			RealtimeTraffic: rtTraffic,
			QPS:             qps,
			Requests:        sum.Requests,
			SlowRequests:    sum.Slow,
			Errors:          sum.Errors,
			Spiders:         sum.Spiders,
			Enabled:         enabled,
			CDNEnabled:      s.CDNEnabled,
			CDNConfigured:   s.CDNConfigured,
			SlowThresholdMs: slowMs,
		})
	}
	if list == nil {
		list = []siteStat{}
	}
	siteCount := len(list)
	if paged {
		switch c.Query("pvOrder") {
		case "asc":
			sort.SliceStable(list, func(i, j int) bool { return list[i].PV < list[j].PV })
		case "desc":
			sort.SliceStable(list, func(i, j int) bool { return list[i].PV > list[j].PV })
		}
		list = response.PageSlice(list, page, size)
	}
	monitorList(c, list, int64(siteCount), gin.H{
		"summary": gin.H{
			"pv":       total.PV,
			"uv":       total.UV,
			"ips":      total.IPs,
			"requests": total.Requests,
			"traffic":  total.Traffic,
			"spiders":  total.Spiders,
			"qps":      float64(int64(totalQPS*100+0.5)) / 100,
		},
	})
}

func (m *Module) updateSite(c *gin.Context) {
	siteID := c.Param("id")
	var req struct {
		Enabled         *bool `json:"enabled"`
		SlowThresholdMs *int  `json:"slowThresholdMs"`
	}
	if !response.Bind(c, &req) {
		return
	}
	var row siteMonitorSiteRow
	err := m.db.WithContext(c.Request.Context()).First(&row, "site_id = ?", siteID).Error
	if err != nil {
		row = siteMonitorSiteRow{SiteID: siteID, Enabled: true}
	}
	if req.Enabled != nil {
		row.Enabled = *req.Enabled
	}
	if req.SlowThresholdMs != nil && *req.SlowThresholdMs >= 0 {
		row.SlowThresholdMs = *req.SlowThresholdMs
	}
	row.UpdatedAt = time.Now().Unix()
	if err := m.db.WithContext(c.Request.Context()).Save(&row).Error; err != nil {
		response.FailEvent(c, response.Internal, "api.save_failed")
		return
	}
	response.OK(c, row)
}

func (m *Module) repairCollection(c *gin.Context) {
	if m.syncWAF != nil {
		if err := m.syncWAF(c.Request.Context(), true); err != nil {
			response.FailEvent(c, response.Internal, "api.failed_to_load_the_recovery_engine", err.Error())
			return
		}
	}
	_ = m.collectOnce(c.Request.Context())
	response.OK(c, gin.H{"repaired": true})
}

func (m *Module) regionStats(c *gin.Context) {
	siteID := strings.TrimSpace(c.Query("siteId"))
	startTS, endTS, _, _, _ := parseTimeRange(c)

	type regionAggRow struct {
		IP       string
		Country  string
		Province string
		City     string
		ISP      string
		Requests int64
		Traffic  int64
		UA       string
	}
	var rows []regionAggRow
	q := m.monDB.Model(&AccessLogRow{}).
		Select("ip, country, province, city, isp, COUNT(*) AS requests, COALESCE(SUM(bytes_out),0) AS traffic, MAX(ua) AS ua").
		Where("occurred_at >= ? AND occurred_at < ?", startTS, endTS)
	if siteID != "" {
		q = q.Where("site_id = ?", siteID)
	}
	_ = q.Group("ip, country, province, city, isp").Scan(&rows).Error

	type geoAcc struct {
		Name     string `json:"name"`
		Requests int64  `json:"requests"`
		IPs      int64  `json:"ips"`
		Traffic  int64  `json:"traffic"`
		ipSet    map[string]struct{}
	}
	type ipAcc struct {
		IP       string `json:"ip"`
		Traffic  int64  `json:"traffic"`
		Region   string `json:"region"`
		Requests int64  `json:"requests"`
		UA       string `json:"ua"`
	}

	provMap := make(map[string]*geoAcc)
	countryMap := make(map[string]*geoAcc)
	ispMap := make(map[string]*geoAcc)
	cityMap := make(map[string]*geoAcc)
	ipMap := make(map[string]*ipAcc)

	addAcc := func(mp map[string]*geoAcc, key, ip string, reqs, traffic int64) {
		if key == "" {
			key = "未知"
		}
		a := mp[key]
		if a == nil {
			a = &geoAcc{Name: key, ipSet: make(map[string]struct{})}
			mp[key] = a
		}
		a.Requests += reqs
		a.Traffic += traffic
		if ip != "" {
			a.ipSet[ip] = struct{}{}
		}
	}

	for _, r := range rows {
		country := r.Country
		if country == "" {
			country = "未知"
		}
		addAcc(countryMap, country, r.IP, r.Requests, r.Traffic)
		if country == "中国" && r.Province != "" {
			addAcc(provMap, r.Province, r.IP, r.Requests, r.Traffic)
		}
		addAcc(ispMap, r.ISP, r.IP, r.Requests, r.Traffic)
		loc := strings.TrimSpace(strings.Join([]string{r.Country, r.Province, r.City}, " "))
		if loc == "" {
			loc = "未知"
		}
		addAcc(cityMap, loc, r.IP, r.Requests, r.Traffic)

		ia := ipMap[r.IP]
		if ia == nil {
			ia = &ipAcc{IP: r.IP, Region: loc, UA: r.UA}
			ipMap[r.IP] = ia
		}
		ia.Requests += r.Requests
		ia.Traffic += r.Traffic
		if r.UA != "" {
			ia.UA = r.UA
		}
	}

	toList := func(mp map[string]*geoAcc) []geoAcc {
		out := make([]geoAcc, 0, len(mp))
		for _, v := range mp {
			v.IPs = int64(len(v.ipSet))
			out = append(out, *v)
		}
		sort.Slice(out, func(i, j int) bool { return out[i].Requests > out[j].Requests })
		return out
	}

	ipList := make([]ipAcc, 0, len(ipMap))
	for _, v := range ipMap {
		ipList = append(ipList, *v)
	}
	sort.Slice(ipList, func(i, j int) bool { return ipList[i].Requests > ipList[j].Requests })
	if len(ipList) > 100 {
		ipList = ipList[:100]
	}

	response.OK(c, gin.H{
		"provinces": toList(provMap),
		"countries": toList(countryMap),
		"isps":      toList(ispMap),
		"areas":     toList(cityMap),
		"ips":       ipList,
	})
}

func (m *Module) listVisitors(c *gin.Context) {
	siteID := strings.TrimSpace(c.Query("siteId"))
	dateStr := strings.TrimSpace(c.DefaultQuery("date", time.Now().Format("2006-01-02")))
	entryURL := strings.TrimSpace(c.Query("entryUrl"))
	exitURL := strings.TrimSpace(c.Query("exitUrl"))
	browseURL := strings.TrimSpace(c.Query("browseUrl"))
	ip := strings.TrimSpace(c.Query("ip"))
	region := strings.TrimSpace(c.Query("region"))
	referer := strings.TrimSpace(c.Query("referer"))
	minViews, _ := strconv.Atoi(strings.TrimSpace(c.Query("minViews")))
	page, pageSize, ok := monitorPage(c, 13)
	if !ok {
		return
	}

	q := m.monDB.WithContext(c.Request.Context()).Model(&VisitorSessionRow{}).Where("date_str = ?", dateStr)
	if siteID != "" {
		q = q.Where("site_id = ?", siteID)
	}
	if entryURL != "" {
		q = q.Where("instr(lower(entry_url), lower(?)) > 0", entryURL)
	}
	if exitURL != "" {
		q = q.Where("instr(lower(last_url), lower(?)) > 0", exitURL)
	}
	if browseURL != "" {
		q = q.Where("(instr(lower(entry_url), lower(?)) > 0 OR instr(lower(last_url), lower(?)) > 0)", browseURL, browseURL)
	}
	if ip != "" {
		q = q.Where("instr(lower(ip), lower(?)) > 0", ip)
	}
	if region != "" {
		q = q.Where("instr(lower(region), lower(?)) > 0", region)
	}
	if referer != "" {
		q = q.Where("instr(lower(referer), lower(?)) > 0", referer)
	}
	if minViews > 0 {
		q = q.Where("page_views >= ?", minViews)
	}
	var total int64
	items := []VisitorSessionRow{}
	if q.Count(&total).Error != nil || q.Order("last_seen_at DESC, session_key DESC").Offset((page-1)*pageSize).Limit(pageSize).Find(&items).Error != nil {
		response.FailEvent(c, response.System, "api.site_monitor_visitors_unavailable")
		return
	}
	monitorList(c, items, total, nil)
}

func (m *Module) spiderOverview(c *gin.Context) {
	siteID := strings.TrimSpace(c.Query("siteId"))
	startTS, endTS, prevStart, prevEnd, _ := parseTimeRange(c)
	by := strings.TrimSpace(c.DefaultQuery("by", "hour")) // hour | day

	type spiderBucket struct {
		SpiderType string
		Bucket     int
		Count      int64
	}
	group := "CAST(strftime('%H', occurred_at, 'unixepoch', 'localtime') AS INTEGER)"
	if by == "day" {
		group = "(occurred_at - ?) / 86400"
	}
	query := func(start, end int64) *gorm.DB {
		q := m.monDB.WithContext(c.Request.Context()).Model(&AccessLogRow{}).
			Where("occurred_at >= ? AND occurred_at < ? AND spider_type != ''", start, end)
		if siteID != "" {
			q = q.Where("site_id = ?", siteID)
		}
		return q
	}
	q := query(startTS, endTS)
	if by == "day" {
		q = q.Select("spider_type, "+group+" AS bucket, COUNT(*) AS count", startTS)
	} else {
		q = q.Select("spider_type, " + group + " AS bucket, COUNT(*) AS count")
	}
	var rows, prevRows []spiderBucket
	if err := q.Group("spider_type, bucket").Scan(&rows).Error; err != nil {
		response.Fail(c, response.Internal, "")
		return
	}
	if err := query(prevStart, prevEnd).Select("spider_type, COUNT(*) AS count").Group("spider_type").Scan(&prevRows).Error; err != nil {
		response.Fail(c, response.Internal, "")
		return
	}
	todayCounts := make(map[string]int64)
	prevCounts := make(map[string]int64)
	var todayTotal, prevTotal int64
	for _, r := range rows {
		todayCounts[r.SpiderType] += r.Count
		todayTotal += r.Count
	}
	for _, r := range prevRows {
		prevCounts[r.SpiderType] += r.Count
		prevTotal += r.Count
	}

	allTypes := make([]string, 0, len(AllSpiderTypes)+4)
	seenType := make(map[string]bool, len(AllSpiderTypes)+4)
	for _, st := range AllSpiderTypes {
		allTypes = append(allTypes, st)
		seenType[st] = true
	}
	for _, cr := range m.loadSpiderRules(c.Request.Context()) {
		if cr.Enabled && cr.Name != "" && !seenType[cr.Name] {
			allTypes = append(allTypes, cr.Name)
			seenType[cr.Name] = true
		}
	}
	for st := range todayCounts {
		if st != "" && !seenType[st] {
			allTypes = append(allTypes, st)
			seenType[st] = true
		}
	}

	var labels []string
	series := make(map[string][]int64)
	if by == "day" {
		dayStart := time.Unix(startTS, 0)
		numDays := int((endTS - startTS) / 86400)
		if numDays < 1 {
			numDays = 1
		}
		for i := 0; i < numDays; i++ {
			labels = append(labels, dayStart.AddDate(0, 0, i).Format("2006-01-02"))
		}
		for _, st := range allTypes {
			series[st] = make([]int64, numDays)
		}
		for _, r := range rows {
			idx := r.Bucket
			if arr, ok := series[r.SpiderType]; ok && idx >= 0 && idx < numDays {
				arr[idx] += r.Count
			}
		}
	} else {
		for h := 0; h < 24; h++ {
			labels = append(labels, strconv.Itoa(h))
		}
		for _, st := range allTypes {
			series[st] = make([]int64, 24)
		}
		for _, r := range rows {
			h := r.Bucket
			if arr, ok := series[r.SpiderType]; ok && h >= 0 && h < 24 {
				arr[h] += r.Count
			}
		}
	}

	response.OK(c, gin.H{
		"types":       allTypes,
		"todayTotal":  todayTotal,
		"prevTotal":   prevTotal,
		"todayCounts": todayCounts,
		"prevCounts":  prevCounts,
		"labels":      labels,
		"series":      series,
	})
}

func (m *Module) spiderLogs(c *gin.Context) {
	siteID := strings.TrimSpace(c.Query("siteId"))
	spiderTypesParam := strings.TrimSpace(c.Query("spiderTypes"))
	spiderType := strings.TrimSpace(c.Query("spiderType"))
	keyword := strings.TrimSpace(c.Query("keyword"))
	startTS, endTS, _, _, _ := parseTimeRange(c)
	page, pageSize, ok := monitorPage(c, 20)
	if !ok {
		return
	}
	q := m.monDB.WithContext(c.Request.Context()).Model(&AccessLogRow{}).Where("occurred_at >= ? AND occurred_at < ? AND spider_type != ''", startTS, endTS)
	if siteID != "" {
		q = q.Where("site_id = ?", siteID)
	}
	if spiderTypesParam != "" {
		var list []string
		for _, s := range strings.Split(spiderTypesParam, ",") {
			s = strings.TrimSpace(s)
			if s != "" {
				list = append(list, s)
			}
		}
		if len(list) > 0 {
			q = q.Where("spider_type IN ?", list)
		}
	} else if spiderType != "" {
		q = q.Where("spider_type = ?", spiderType)
	}
	if keyword != "" {
		q = q.Where("(instr(lower(uri), lower(?)) > 0 OR instr(lower(ip), lower(?)) > 0)", keyword, keyword)
	}
	var total int64
	items := []AccessLogRow{}
	if q.Count(&total).Error != nil || q.Order("occurred_at DESC, id DESC").Offset((page-1)*pageSize).Limit(pageSize).Find(&items).Error != nil {
		response.FailEvent(c, response.System, "api.site_monitor_spider_logs_unavailable")
		return
	}
	monitorList(c, items, total, nil)
}

func (m *Module) spiderURLs(c *gin.Context) {
	siteID := strings.TrimSpace(c.Query("siteId"))
	spiderTypesParam := strings.TrimSpace(c.Query("spiderTypes"))
	startTS, endTS, _, _, _ := parseTimeRange(c)
	type urlRank struct {
		Host       string `json:"host"`
		Scheme     string `json:"scheme,omitempty"`
		URI        string `json:"uri"`
		SpiderType string `json:"spiderType"`
		Count      int64  `json:"count"`
	}
	db := m.monDB.WithContext(c.Request.Context())
	q := db.Model(&AccessLogRow{}).Select(`host, uri, spider_type, COUNT(*) AS count,
		CASE WHEN MIN(NULLIF(scheme, '')) = MAX(NULLIF(scheme, '')) THEN MAX(scheme) ELSE '' END AS scheme`).
		Where("occurred_at >= ? AND occurred_at < ? AND spider_type != ''", startTS, endTS)
	if siteID != "" {
		q = q.Where("site_id = ?", siteID)
	}
	if spiderTypesParam != "" {
		var list []string
		for _, s := range strings.Split(spiderTypesParam, ",") {
			s = strings.TrimSpace(s)
			if s != "" {
				list = append(list, s)
			}
		}
		if len(list) > 0 {
			q = q.Where("spider_type IN ?", list)
		}
	}
	const rankLimit = 100
	q = q.Group("host, uri, spider_type").Order("count DESC, host, uri, spider_type")
	items := []urlRank{}
	if response.IsV2(c) || response.PageRequested(c) {
		page, size, ok := response.Page(c, rankLimit, 15)
		if !ok {
			return
		}
		var total int64
		if db.Table("(?) AS ranked", q.Limit(rankLimit)).Count(&total).Error != nil {
			response.FailEvent(c, response.Internal, "api.failed_to_read_spider_url_row")
			return
		}
		offset := (page - 1) * size
		if offset < int(total) && q.Offset(offset).Limit(min(size, int(total)-offset)).Scan(&items).Error != nil {
			response.FailEvent(c, response.Internal, "api.failed_to_read_spider_url_row")
			return
		}
		monitorList(c, items, total, nil)
		return
	}
	if q.Limit(rankLimit).Scan(&items).Error != nil {
		response.FailEvent(c, response.Internal, "api.failed_to_read_spider_url_row")
		return
	}
	response.OK(c, items)
}

func (m *Module) listSpiderConfig(c *gin.Context) {
	items := m.loadSpiderRules(c.Request.Context())
	response.OK(c, items)
}

func (m *Module) createSpiderConfig(c *gin.Context) {
	var req struct {
		Name    string `json:"name"`
		Pattern string `json:"pattern"`
	}
	if !response.Bind(c, &req) {
		return
	}
	if strings.TrimSpace(req.Name) == "" || strings.TrimSpace(req.Pattern) == "" {
		response.FailEvent(c, response.Invalid, "api.please_fill_in_the_spider_name_and")
		return
	}
	pat := strings.TrimSpace(req.Pattern)
	if _, err := regexp.Compile("(?i)" + pat); err != nil {
		response.FailEvent(c, response.Invalid, "api.matching_is_invalid", err.Error())
		return
	}
	row := siteMonitorSpiderRow{
		ID:      randomID("sp"),
		Name:    strings.TrimSpace(req.Name),
		Pattern: pat,
		Enabled: true,
	}
	if err := m.db.WithContext(c.Request.Context()).Create(&row).Error; err != nil {
		response.FailEvent(c, response.Internal, "api.failed_to_create")
		return
	}
	response.OK(c, row)
}

func (m *Module) updateSpiderConfig(c *gin.Context) {
	id := c.Param("id")
	var req struct {
		Enabled *bool   `json:"enabled"`
		Name    *string `json:"name"`
		Pattern *string `json:"pattern"`
	}
	if !response.Bind(c, &req) {
		return
	}
	var row siteMonitorSpiderRow
	if err := m.db.WithContext(c.Request.Context()).First(&row, "id = ?", id).Error; err != nil {
		response.FailEvent(c, response.NotFound, "api.rules_do_not_exist")
		return
	}
	if req.Enabled != nil {
		row.Enabled = *req.Enabled
	}
	if req.Name != nil {
		row.Name = strings.TrimSpace(*req.Name)
		if row.Name == "" {
			response.FailEvent(c, response.Invalid, "api.please_fill_in_the_spider_name_and")
			return
		}
	}
	if req.Pattern != nil {
		pat := strings.TrimSpace(*req.Pattern)
		if pat == "" {
			response.FailEvent(c, response.Invalid, "api.please_fill_in_the_spider_name_and")
			return
		}
		if _, err := regexp.Compile("(?i)" + pat); err != nil {
			response.FailEvent(c, response.Invalid, "api.matching_is_invalid", err.Error())
			return
		}
		row.Pattern = pat
	}
	if err := m.db.WithContext(c.Request.Context()).Save(&row).Error; err != nil {
		response.Fail(c, response.Internal, "")
		return
	}
	response.OK(c, row)
}

func (m *Module) deleteSpiderConfig(c *gin.Context) {
	id := c.Param("id")
	if err := m.db.WithContext(c.Request.Context()).Delete(&siteMonitorSpiderRow{}, "id = ?", id).Error; err != nil {
		response.Fail(c, response.Internal, "")
		return
	}
	response.OK(c, gin.H{"deleted": true})
}

func (m *Module) clientStats(c *gin.Context) {
	siteID := strings.TrimSpace(c.Query("siteId"))
	days, _ := strconv.Atoi(c.DefaultQuery("days", "8"))
	if days < 1 || days > 30 {
		days = 8
	}
	now := time.Now()
	todayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	startDate := todayStart.AddDate(0, 0, -(days - 1))

	type clientAggRow struct {
		Day        string
		ClientType string
		Count      int64
	}
	var aggRows []clientAggRow
	q := m.monDB.Model(&AccessLogRow{}).
		Select("date(occurred_at, 'unixepoch', 'localtime') AS day, CASE WHEN client_type = '' THEN '机器' ELSE client_type END AS client_type, COUNT(*) AS count").
		Where("occurred_at >= ?", startDate.Unix())
	if siteID != "" {
		q = q.Where("site_id = ?", siteID)
	}
	_ = q.Group("day, client_type").Scan(&aggRows).Error

	totals := make(map[string]int64, len(AllClientTypes))
	byDay := make(map[string]map[string]int64)
	var dates []string
	for i := days - 1; i >= 0; i-- {
		d := todayStart.AddDate(0, 0, -i).Format("2006-01-02")
		dates = append(dates, d)
		byDay[d] = make(map[string]int64, len(AllClientTypes))
	}
	var totalReq int64
	for _, r := range aggRows {
		totalReq += r.Count
		totals[r.ClientType] += r.Count
		if mDay, ok := byDay[r.Day]; ok {
			mDay[r.ClientType] += r.Count
		}
	}

	tableRows := make([]map[string]any, 0, len(dates))
	for i := len(dates) - 1; i >= 0; i-- {
		d := dates[i]
		row := map[string]any{"date": d}
		for _, ct := range AllClientTypes {
			row[ct] = byDay[d][ct]
		}
		tableRows = append(tableRows, row)
	}

	series := make(map[string][]int64, len(AllClientTypes))
	for _, ct := range AllClientTypes {
		arr := make([]int64, len(dates))
		for i, d := range dates {
			arr[i] = byDay[d][ct]
		}
		series[ct] = arr
	}

	response.OK(c, gin.H{
		"clientTypes": AllClientTypes,
		"total":       totalReq,
		"totals":      totals,
		"dates":       dates,
		"series":      series,
		"rows":        tableRows,
	})
}

func (m *Module) uriSourceStats(c *gin.Context) {
	page, size, ok := response.Page(c, 100, 12)
	if !ok {
		return
	}
	section := c.Query("section")
	siteID := strings.TrimSpace(c.Query("siteId"))
	startTS, endTS, _, _, _ := parseTimeRange(c)
	customOnly := c.Query("custom") == "1"

	type uriItem struct {
		URI      string `json:"uri"`
		Requests int64  `json:"requests"`
		PV       int64  `json:"pv"`
		UV       int64  `json:"uv"`
		Traffic  int64  `json:"traffic"`
	}
	var uris []uriItem
	if customOnly {
		var rules []siteMonitorCustomURIRow
		rq := m.db.WithContext(c.Request.Context()).Model(&siteMonitorCustomURIRow{})
		if siteID != "" {
			rq = rq.Where("site_id = '' OR site_id = ?", siteID)
		}
		_ = rq.Find(&rules).Error
		for _, rule := range rules {
			stats, err := m.readCustomURIStats(c.Request.Context(), rule, siteID, startTS, endTS)
			if err != nil {
				response.FailEvent(c, response.Internal, "api.reading_from_defined_uri_statistics_failed")
				return
			}
			uris = append(uris, uriItem{rule.URI, stats.Requests, stats.PV, stats.UV, stats.Traffic})
		}
	} else if section != "source" {
		q := m.monDB.Model(&AccessLogRow{}).
			Select("uri, COUNT(*) AS requests, COALESCE(SUM(CASE WHEN is_pv=1 THEN 1 ELSE 0 END),0) AS pv, COUNT(DISTINCT CASE WHEN is_pv=1 THEN ip END) AS uv, COALESCE(SUM(bytes_out),0) AS traffic").
			Where("occurred_at >= ? AND occurred_at < ?", startTS, endTS)
		if siteID != "" {
			q = q.Where("site_id = ?", siteID)
		}
		if q.Group("uri").Order("requests DESC, uri").Limit(100).Scan(&uris).Error != nil {
			response.FailEvent(c, response.Internal, "api.reading_uri_statistics_failed")
			return
		}
	}

	type srcItem struct {
		Source   string `json:"source"`
		Requests int64  `json:"requests"`
	}
	var sources []srcItem
	if section != "uri" {
		sq := m.monDB.Model(&AccessLogRow{}).
			Select("CASE WHEN referer = '' THEN '直接访问' ELSE referer END AS source, COUNT(*) AS requests").
			Where("occurred_at >= ? AND occurred_at < ?", startTS, endTS)
		if siteID != "" {
			sq = sq.Where("site_id = ?", siteID)
		}
		if sq.Group("source").Order("requests DESC, source").Limit(100).Scan(&sources).Error != nil {
			response.FailEvent(c, response.Internal, "api.failed_to_read_source_statistics")
			return
		}
	}

	if uris == nil {
		uris = []uriItem{}
	}
	if sources == nil {
		sources = []srcItem{}
	}
	uriTotal, sourceTotal := len(uris), len(sources)
	if response.PageRequested(c) {
		var value func(uriItem) int64
		switch c.Query("sort") {
		case "pv":
			value = func(row uriItem) int64 { return row.PV }
		case "uv":
			value = func(row uriItem) int64 { return row.UV }
		case "traffic":
			value = func(row uriItem) int64 { return row.Traffic }
		}
		order := c.Query("order")
		if value != nil && (order == "ascend" || order == "descend") {
			sort.SliceStable(uris, func(i, j int) bool {
				if order == "ascend" {
					return value(uris[i]) < value(uris[j])
				}
				return value(uris[i]) > value(uris[j])
			})
		}
		uris = response.PageSlice(uris, page, size)
		sources = response.PageSlice(sources, page, size)
	}
	response.OK(c, gin.H{"uris": uris, "sources": sources, "uriTotal": uriTotal, "sourceTotal": sourceTotal})
}

func (m *Module) listCustomURIs(c *gin.Context) {
	ctx := c.Request.Context()
	q := m.db.WithContext(ctx).Model(&siteMonitorCustomURIRow{})
	siteID := strings.TrimSpace(c.Query("siteId"))
	if siteID != "" {
		q = q.Where("site_id IN ?", []string{"", siteID})
	}
	rows := []siteMonitorCustomURIRow{}
	if !response.PageRequested(c) {
		if q.Order("created_at DESC, id DESC").Find(&rows).Error != nil {
			response.FailEvent(c, response.Internal, "api.failed_to_read_custom_uri_rules")
			return
		}
		response.OK(c, rows)
		return
	}
	page, size, ok := response.Page(c, 100, 15)
	if !ok {
		return
	}
	var total int64
	if q.Count(&total).Error != nil || q.Order("created_at DESC, id DESC").Offset((page-1)*size).Limit(size).Find(&rows).Error != nil {
		response.FailEvent(c, response.Internal, "api.failed_to_read_custom_uri_rules")
		return
	}
	start, end, _, _, _ := parseTimeRange(c)
	type item struct {
		siteMonitorCustomURIRow
		Stats customURIStats `json:"stats"`
	}
	items := make([]item, 0, len(rows))
	for _, row := range rows {
		stats, err := m.readCustomURIStats(ctx, row, siteID, start, end)
		if err != nil {
			response.FailEvent(c, response.Internal, "api.reading_from_defined_uri_statistics_failed")
			return
		}
		items = append(items, item{row, stats})
	}
	response.OK(c, gin.H{"list": items, "total": total})
}

type customURIStats struct {
	Requests int64 `json:"requests"`
	PV       int64 `json:"pv"`
	UV       int64 `json:"uv"`
	Traffic  int64 `json:"traffic"`
}

func (m *Module) readCustomURIStats(ctx context.Context, rule siteMonitorCustomURIRow, siteID string, start, end int64) (customURIStats, error) {
	q := m.monDB.WithContext(ctx).Model(&AccessLogRow{}).
		Select("COUNT(*) AS requests, COALESCE(SUM(CASE WHEN is_pv=1 THEN 1 ELSE 0 END),0) AS pv, COUNT(DISTINCT CASE WHEN is_pv=1 THEN ip END) AS uv, COALESCE(SUM(bytes_out),0) AS traffic").
		Where("occurred_at >= ? AND occurred_at < ?", start, end)
	if rule.SiteID != "" {
		siteID = rule.SiteID
	}
	if siteID != "" {
		q = q.Where("site_id = ?", siteID)
	}
	switch rule.MatchType {
	case "exact":
		q = q.Where("uri = ?", rule.URI)
	case "contains":
		q = q.Where("instr(lower(uri), lower(?)) > 0", rule.URI)
	default:
		q = q.Where("instr(lower(uri), lower(?)) = 1", rule.URI)
	}
	var stats customURIStats
	err := q.Scan(&stats).Error
	return stats, err
}

func (m *Module) createCustomURI(c *gin.Context) { m.saveCustomURI(c, "") }

func (m *Module) updateCustomURI(c *gin.Context) { m.saveCustomURI(c, c.Param("id")) }

func (m *Module) saveCustomURI(c *gin.Context, id string) {
	var row siteMonitorCustomURIRow
	if !response.Bind(c, &row) {
		return
	}
	row.URI, row.Name, row.SiteID = strings.TrimSpace(row.URI), strings.TrimSpace(row.Name), strings.TrimSpace(row.SiteID)
	if row.URI == "" || len(row.URI) > 512 || len(row.Name) > 128 {
		response.FailEvent(c, response.Invalid, "api.please_enter_a_valid_name_and_uri")
		return
	}
	if row.Name == "" && len(row.URI) <= 128 {
		row.Name = row.URI
	}
	switch row.MatchType {
	case "":
		row.MatchType = "prefix"
	case "exact", "contains", "prefix":
	default:
		response.FailEvent(c, response.Invalid, "api.invalid_match_type")
		return
	}
	db := m.db.WithContext(c.Request.Context())
	if row.SiteID != "" {
		var site store.Website
		if err := db.Select("id").First(&site, "id = ?", row.SiteID).Error; err != nil {
			response.FailEvent(c, response.NotFound, "api.site_does_not_exist")
			return
		}
	}
	if id == "" {
		row.ID, row.CreatedAt = randomID("uri"), time.Now().Unix()
		if db.Create(&row).Error != nil {
			response.FailEvent(c, response.Internal, "api.failed_to_add_custom_uri_rules")
			return
		}
	} else {
		var existing siteMonitorCustomURIRow
		if db.First(&existing, "id = ?", id).Error != nil {
			response.FailEvent(c, response.NotFound, "api.custom_uri_rules_do_not_exist")
			return
		}
		row.ID, row.CreatedAt = existing.ID, existing.CreatedAt
		result := db.Model(&existing).Select("site_id", "name", "uri", "match_type").Updates(row)
		if result.Error != nil || result.RowsAffected == 0 {
			response.FailEvent(c, response.Internal, "api.failed_to_update_custom_uri_rules")
			return
		}
	}
	response.OK(c, row)
}

func (m *Module) deleteCustomURI(c *gin.Context) {
	id := c.Param("id")
	result := m.db.WithContext(c.Request.Context()).Delete(&siteMonitorCustomURIRow{}, "id = ?", id)
	if result.Error != nil {
		response.FailEvent(c, response.Internal, "api.failed_to_remove_custom_uri_rules")
		return
	}
	if result.RowsAffected == 0 {
		response.FailEvent(c, response.NotFound, "api.custom_uri_rules_do_not_exist")
		return
	}
	response.OK(c, gin.H{"deleted": true})
}

func (m *Module) statusCodeStats(c *gin.Context) {
	siteID := strings.TrimSpace(c.Query("siteId"))
	days, _ := strconv.Atoi(c.DefaultQuery("days", "30"))
	if days < 1 || days > 90 {
		days = 30
	}
	now := time.Now()
	todayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	startDate := todayStart.AddDate(0, 0, -(days - 1))

	type statusAggRow struct {
		Day    string
		Status int
		Count  int64
	}
	var aggRows []statusAggRow
	q := m.monDB.Model(&AccessLogRow{}).
		Select("date(occurred_at, 'unixepoch', 'localtime') AS day, status, COUNT(*) AS count").
		Where("occurred_at >= ?", startDate.Unix())
	if siteID != "" {
		q = q.Where("site_id = ?", siteID)
	}
	_ = q.Group("day, status").Scan(&aggRows).Error

	dates := make([]string, 0, days)
	byDay := make(map[string]map[int]int64, days)
	codeSet := map[int]bool{200: true, 304: true}
	errorCodes := []int{499, 500, 502, 504}
	for i := days - 1; i >= 0; i-- {
		d := todayStart.AddDate(0, 0, -i).Format("2006-01-02")
		dates = append(dates, d)
		byDay[d] = make(map[int]int64)
	}
	totalPerDay := make([]int64, len(dates))
	dateIdx := make(map[string]int, len(dates))
	for i, d := range dates {
		dateIdx[d] = i
	}
	for _, r := range aggRows {
		if idx, ok := dateIdx[r.Day]; ok {
			totalPerDay[idx] += r.Count
			byDay[r.Day][r.Status] += r.Count
			if r.Status > 0 {
				codeSet[r.Status] = true
			}
		}
	}

	codes := make([]int, 0, len(codeSet))
	for code := range codeSet {
		codes = append(codes, code)
	}
	sort.Ints(codes)

	errSeries := make(map[string][]int64, len(errorCodes))
	for _, ec := range errorCodes {
		arr := make([]int64, len(dates))
		for i, d := range dates {
			arr[i] = byDay[d][ec]
		}
		errSeries[strconv.Itoa(ec)] = arr
	}

	tableRows := make([]map[string]any, 0, len(dates))
	for i := len(dates) - 1; i >= 0; i-- {
		d := dates[i]
		item := map[string]any{"date": d}
		for _, code := range codes {
			item[strconv.Itoa(code)] = byDay[d][code]
		}
		tableRows = append(tableRows, item)
	}

	response.OK(c, gin.H{
		"dates":       dates,
		"totalSeries": totalPerDay,
		"errorCodes":  []string{"499", "500", "502", "504"},
		"errorSeries": errSeries,
		"codes":       codes,
		"rows":        tableRows,
	})
}

func classifyErrorLine(line string) string {
	lower := strings.ToLower(line)
	switch {
	case strings.Contains(lower, "no such file or directory") || strings.Contains(lower, "is not found") || strings.Contains(lower, "404"):
		return "notFound"
	case strings.Contains(lower, "permission denied"):
		return "perm"
	case strings.Contains(lower, "upstream") || strings.Contains(lower, "connect() failed") || strings.Contains(lower, "bad gateway") || strings.Contains(lower, "timed out"):
		return "proxy"
	case strings.Contains(lower, "fastcgi") || strings.Contains(lower, "php"):
		return "php"
	case strings.Contains(lower, "lua"):
		return "lua"
	default:
		return "other"
	}
}

func (m *Module) errorLogs(c *gin.Context) {
	page, size, ok := response.Page(c, 100, 20)
	if !ok {
		return
	}
	siteID := strings.TrimSpace(c.Query("siteId"))
	keyword := strings.ToLower(strings.TrimSpace(c.Query("keyword")))
	category := strings.TrimSpace(c.Query("category"))
	startTS, endTS, _, _, _ := parseTimeRange(c)
	hasTimeFilter := strings.TrimSpace(c.Query("range")) != "" || strings.TrimSpace(c.Query("startDate")) != "" || strings.TrimSpace(c.Query("date")) != ""

	var sites []store.Website
	q := m.db.WithContext(c.Request.Context()).Model(&store.Website{})
	if siteID != "" {
		q = q.Where("id = ?", siteID)
	}
	_ = q.Find(&sites).Error

	type errLine struct {
		SiteName string `json:"siteName"`
		Time     string `json:"time"`
		Category string `json:"category"`
		File     string `json:"file"`
		Content  string `json:"content"`
	}
	stats := map[string]int{
		"total":    0,
		"notFound": 0,
		"perm":     0,
		"proxy":    0,
		"php":      0,
		"lua":      0,
		"other":    0,
	}
	lines := []errLine{}
	for _, s := range sites {
		dirName := strings.TrimSpace(s.LogDirectory)
		if dirName == "" {
			dirName = strings.TrimSpace(s.ID)
		}
		if dirName == "" {
			continue
		}
		logFile := filepath.Join(pkgmgr.WebsiteLogRoot, dirName, "error.log")
		rawLines := readTailLines(logFile, 256*1024, 300)
		var fileLines []string
		for _, t := range rawLines {
			if hasTimeFilter {
				if len(t) < 19 {
					continue
				}
				ts, err := time.ParseInLocation("2006/01/02 15:04:05", t[:19], time.Local)
				if err != nil {
					continue
				}
				u := ts.Unix()
				if u < startTS || u >= endTS {
					continue
				}
			}
			if keyword != "" && !strings.Contains(strings.ToLower(t), keyword) {
				continue
			}
			fileLines = append(fileLines, t)
		}
		start := 0
		if len(fileLines) > 300 {
			start = len(fileLines) - 300
		}
		for i := len(fileLines) - 1; i >= start; i-- {
			t := fileLines[i]
			cat := classifyErrorLine(t)
			stats["total"]++
			stats[cat]++
			if category != "" && cat != category {
				continue
			}
			tsStr := ""
			if len(t) >= 19 && t[4] == '/' && t[7] == '/' {
				tsStr = t[:19]
			}
			if len(lines) < 300 {
				lines = append(lines, errLine{SiteName: s.Name, Time: tsStr, Category: cat, File: logFile, Content: t})
			}
		}
	}
	total := len(lines)
	if response.IsV2(c) || response.PageRequested(c) {
		lines = response.PageSlice(lines, page, size)
	}
	monitorList(c, lines, int64(total), gin.H{"stats": stats})
}

func (m *Module) accessLogs(c *gin.Context) {
	m.queryAccessLogs(c, false)
}

func (m *Module) slowLogs(c *gin.Context) {
	m.queryAccessLogs(c, true)
}

func (m *Module) queryAccessLogs(c *gin.Context, slowOnly bool) {
	startTS, endTS, _, _, _ := parseTimeRange(c)
	page, pageSize, ok := monitorPage(c, 20)
	if !ok {
		return
	}

	q := m.filteredAccessLogs(c, slowOnly, startTS, endTS)
	var total int64
	items := []AccessLogRow{}
	if q.Count(&total).Error != nil || q.Order("occurred_at DESC, id DESC").Offset((page-1)*pageSize).Limit(pageSize).Find(&items).Error != nil {
		response.FailEvent(c, response.Internal, "api.failed_to_read_website_log")
		return
	}
	monitorList(c, items, total, gin.H{"startAt": startTS, "endAt": endTS})
}

func (m *Module) filteredAccessLogs(c *gin.Context, slowOnly bool, startTS, endTS int64) *gorm.DB {
	q := m.monDB.WithContext(c.Request.Context()).Model(&AccessLogRow{}).Where("occurred_at >= ? AND occurred_at < ?", startTS, endTS)
	if slowOnly {
		q = q.Where("is_slow = 1")
	}
	if siteID := strings.TrimSpace(c.Query("siteId")); siteID != "" {
		q = q.Where("site_id = ?", siteID)
	}
	if ip := strings.TrimSpace(c.Query("ip")); ip != "" {
		q = q.Where("instr(lower(ip), lower(?)) > 0", ip)
	}
	if keyword := strings.TrimSpace(c.Query("keyword")); keyword != "" {
		q = q.Where("(instr(lower(uri), lower(?)) > 0 OR instr(lower(ua), lower(?)) > 0 OR instr(lower(host), lower(?)) > 0)", keyword, keyword, keyword)
	}
	return q
}

func (m *Module) clearLogs(c *gin.Context) {
	kind := c.Param("kind")
	if kind != "access" && kind != "slow" {
		response.FailEvent(c, response.Invalid, "api.unsupported_log_type")
		return
	}
	// 使用列表返回的实际起止时间，避免跨午夜时相对时间指向另一批日志。
	start, startErr := strconv.ParseInt(c.Query("startAt"), 10, 64)
	end, endErr := strconv.ParseInt(c.Query("endAt"), 10, 64)
	if startErr != nil || endErr != nil || start <= 0 || end <= start {
		response.FailEvent(c, response.Invalid, "api.the_cleanup_log_requires_a_valid_time")
		return
	}
	result := m.filteredAccessLogs(c, kind == "slow", start, end).Delete(&AccessLogRow{})
	if result.Error != nil {
		response.FailEvent(c, response.Internal, "api.failed_to_clean_website_log")
		return
	}
	response.OK(c, gin.H{"cleared": true, "deleted": result.RowsAffected})
}

func (m *Module) getSettings(c *gin.Context) {
	cfg, err := m.loadSettings(c.Request.Context())
	if err != nil {
		response.FailEvent(c, response.Internal, "api.reading_global_settings_failed")
		return
	}
	response.OK(c, cfg)
}

func (m *Module) saveSettings(c *gin.Context) {
	var req GlobalSettings
	if !response.Bind(c, &req) {
		return
	}
	if req.LogSettings.AccessRetentionDays <= 0 {
		req.LogSettings.AccessRetentionDays = 30
	}
	if req.LogSettings.AccessMaxSizeGB <= 0 {
		req.LogSettings.AccessMaxSizeGB = 5
	}
	if req.LogSettings.SlowRetentionDays <= 0 {
		req.LogSettings.SlowRetentionDays = 30
	}
	if req.LogSettings.SlowMaxSizeMB <= 0 {
		req.LogSettings.SlowMaxSizeMB = 200
	}
	if req.LogSettings.SlowThresholdMs <= 0 {
		req.LogSettings.SlowThresholdMs = 1000
	}
	if req.LogSettings.SessionRetentionDays <= 0 {
		req.LogSettings.SessionRetentionDays = 30
	}
	if req.LogSettings.SessionMaxSizeMB <= 0 {
		req.LogSettings.SessionMaxSizeMB = 1024
	}
	if req.LogSettings.ErrorRetentionDays <= 0 {
		req.LogSettings.ErrorRetentionDays = 30
	}
	if req.LogSettings.ErrorMaxSizeMB <= 0 {
		req.LogSettings.ErrorMaxSizeMB = 100
	}
	if err := m.saveSettingsToDB(c.Request.Context(), req); err != nil {
		response.FailEvent(c, response.Internal, "api.saving_settings_failed")
		return
	}
	response.OK(c, req)
}

func (m *Module) summaryAll(c *gin.Context) {
	nowTime := time.Now()
	todayStart := time.Date(nowTime.Year(), nowTime.Month(), nowTime.Day(), 0, 0, 0, 0, nowTime.Location()).Unix()
	todayEnd := todayStart + 86400
	yesterdayStart := todayStart - 86400
	last7dStart := todayStart - 6*86400

	ctx := c.Request.Context()
	var sums [3]summaryCounts
	for i, interval := range [][2]int64{{todayStart, todayEnd}, {yesterdayStart, todayStart}, {last7dStart, todayEnd}} {
		sum, err := m.querySummary(ctx, "", interval[0], interval[1])
		if err != nil {
			response.FailEvent(c, response.System, "api.failed_to_read_website_log")
			return
		}
		sums[i] = sum
	}
	todaySum, yesterdaySum, last7dSum := sums[0], sums[1], sums[2]

	_, curQPS, curAvgMs, _, rtPoints := m.realtime.snapshot("", nowTime.Unix())

	var sites []store.Website
	if err := m.db.WithContext(ctx).Select("id, name, domains").Find(&sites).Error; err != nil {
		response.FailEvent(c, response.System, "api.failed_to_read_site_monitor_list")
		return
	}
	siteNameByID := make(map[string]string, len(sites))
	for _, s := range sites {
		label := s.Name
		if label == "" {
			label = s.Domains
		}
		siteNameByID[s.ID] = label
	}

	type siteRankItem struct {
		SiteID   string `json:"siteId"`
		Name     string `json:"name"`
		PV       int64  `json:"pv"`
		UV       int64  `json:"uv"`
		IPs      int64  `json:"ips"`
		Requests int64  `json:"requests"`
		Traffic  int64  `json:"traffic"`
		Spiders  int64  `json:"spiders"`
	}
	siteRanks := make([]siteRankItem, 0, len(sites))
	bySite, err := m.querySiteSummaries(ctx, todayStart, todayEnd)
	if err != nil {
		response.FailEvent(c, response.System, "api.failed_to_read_site_monitor_list")
		return
	}
	for _, s := range sites {
		ss := bySite[s.ID]
		siteRanks = append(siteRanks, siteRankItem{
			SiteID:   s.ID,
			Name:     siteNameByID[s.ID],
			PV:       ss.PV,
			UV:       ss.UV,
			IPs:      ss.IPs,
			Requests: ss.Requests,
			Traffic:  ss.Traffic,
			Spiders:  ss.Spiders,
		})
	}

	type geoCount struct {
		Name     string `json:"name"`
		Requests int64  `json:"requests"`
		IPs      int64  `json:"ips"`
	}
	var countries []geoCount
	if err := m.monDB.WithContext(ctx).Model(&AccessLogRow{}).
		Select("CASE WHEN country = '' THEN '未知' ELSE country END AS name, COUNT(*) AS requests, COUNT(DISTINCT NULLIF(ip, '')) AS ips").
		Where("occurred_at >= ? AND occurred_at < ?", todayStart, todayEnd).
		Group("name").Order("requests DESC").Scan(&countries).Error; err != nil {
		response.Fail(c, response.Internal, "")
		return
	}

	var provinces []geoCount
	if err := m.monDB.WithContext(ctx).Model(&AccessLogRow{}).
		Select("province AS name, COUNT(*) AS requests, COUNT(DISTINCT NULLIF(ip, '')) AS ips").
		Where("occurred_at >= ? AND occurred_at < ? AND country = '中国' AND province <> ''", todayStart, todayEnd).
		Group("province").Order("requests DESC").Scan(&provinces).Error; err != nil {
		response.Fail(c, response.Internal, "")
		return
	}

	var spiderRows []struct {
		SpiderType string `gorm:"column:spider_type"`
		Cnt        int64  `gorm:"column:cnt"`
	}
	if err := m.monDB.WithContext(ctx).Model(&AccessLogRow{}).
		Select("spider_type, COUNT(*) AS cnt").
		Where("occurred_at >= ? AND occurred_at < ? AND spider_type <> ''", todayStart, todayEnd).
		Group("spider_type").Scan(&spiderRows).Error; err != nil {
		response.Fail(c, response.Internal, "")
		return
	}
	spiderCounts := make(map[string]int64, len(spiderRows))
	for _, r := range spiderRows {
		spiderCounts[r.SpiderType] = r.Cnt
	}

	var clientRows []struct {
		ClientType string `gorm:"column:client_type"`
		Cnt        int64  `gorm:"column:cnt"`
	}
	if err := m.monDB.WithContext(ctx).Model(&AccessLogRow{}).
		Select("CASE WHEN client_type = '' THEN '机器' ELSE client_type END AS client_type, COUNT(*) AS cnt").
		Where("occurred_at >= ? AND occurred_at < ?", todayStart, todayEnd).
		Group("CASE WHEN client_type = '' THEN '机器' ELSE client_type END").Scan(&clientRows).Error; err != nil {
		response.Fail(c, response.Internal, "")
		return
	}
	clientCounts := make(map[string]int64, len(clientRows))
	for _, r := range clientRows {
		clientCounts[r.ClientType] = r.Cnt
	}

	type ipTopAcc struct {
		IP       string `json:"ip"`
		Region   string `json:"region"`
		Requests int64  `json:"requests"`
		UV       int64  `json:"uv"`
		Traffic  int64  `json:"traffic"`
	}
	var topIps []ipTopAcc
	if err := m.monDB.WithContext(ctx).Model(&AccessLogRow{}).
		Select("ip, MAX(CASE WHEN TRIM(country || ' ' || province || ' ' || city) = '' THEN '未知' ELSE TRIM(country || ' ' || province || ' ' || city) END) AS region, COUNT(*) AS requests, MAX(CASE WHEN is_pv THEN 1 ELSE 0 END) AS uv, COALESCE(SUM(bytes_out), 0) AS traffic").
		Where("occurred_at >= ? AND occurred_at < ?", todayStart, todayEnd).
		Group("ip").Order("requests DESC").Limit(5).Scan(&topIps).Error; err != nil {
		response.Fail(c, response.Internal, "")
		return
	}

	type uriTopAcc struct {
		URI      string `json:"uri"`
		SiteID   string `json:"-"`
		Host     string `json:"-"`
		SiteName string `json:"siteName"`
		Requests int64  `json:"requests"`
		PV       int64  `json:"pv"`
		UV       int64  `json:"uv"`
		Traffic  int64  `json:"traffic"`
	}
	var topUris []uriTopAcc
	if err := m.monDB.WithContext(ctx).Model(&AccessLogRow{}).
		Select("uri, site_id, MAX(host) AS host, COUNT(*) AS requests, COALESCE(SUM(CASE WHEN is_pv THEN 1 ELSE 0 END), 0) AS pv, COUNT(DISTINCT CASE WHEN is_pv AND ip <> '' THEN ip END) AS uv, COALESCE(SUM(bytes_out), 0) AS traffic").
		Where("occurred_at >= ? AND occurred_at < ?", todayStart, todayEnd).
		Group("site_id, uri").Order("requests DESC").Limit(5).Scan(&topUris).Error; err != nil {
		response.Fail(c, response.Internal, "")
		return
	}
	for i := range topUris {
		if name := siteNameByID[topUris[i].SiteID]; name != "" {
			topUris[i].SiteName = name
		} else {
			topUris[i].SiteName = topUris[i].Host
		}
	}

	type spURIAcc struct {
		Spider   string `json:"spider"`
		SiteID   string `json:"-"`
		Host     string `json:"-"`
		SiteName string `json:"siteName"`
		URI      string `json:"uri"`
		Count    int64  `json:"count"`
	}
	var topSpiderUris []spURIAcc
	if err := m.monDB.WithContext(ctx).Model(&AccessLogRow{}).
		Select("spider_type AS spider, site_id, MAX(host) AS host, uri, COUNT(*) AS count").
		Where("occurred_at >= ? AND occurred_at < ? AND spider_type <> ''", todayStart, todayEnd).
		Group("spider_type, site_id, uri").Order("count DESC").Limit(5).Scan(&topSpiderUris).Error; err != nil {
		response.Fail(c, response.Internal, "")
		return
	}
	for i := range topSpiderUris {
		if name := siteNameByID[topSpiderUris[i].SiteID]; name != "" {
			topSpiderUris[i].SiteName = name
		} else {
			topSpiderUris[i].SiteName = topSpiderUris[i].Host
		}
	}

	type siteErrItem struct {
		SiteName string `json:"siteName"`
		Count    int64  `json:"count"`
	}
	querySiteErrTop5 := func(minStatus, maxStatus int) ([]siteErrItem, error) {
		var rows []struct {
			SiteID string `gorm:"column:site_id"`
			Host   string `gorm:"column:host"`
			Cnt    int64  `gorm:"column:cnt"`
		}
		q := m.monDB.WithContext(ctx).Model(&AccessLogRow{}).
			Select("site_id, MAX(host) AS host, COUNT(*) AS cnt").
			Where("occurred_at >= ? AND occurred_at < ? AND status >= ?", todayStart, todayEnd, minStatus)
		if maxStatus > 0 {
			q = q.Where("status < ?", maxStatus)
		}
		if err := q.Group("site_id").Order("cnt DESC").Scan(&rows).Error; err != nil {
			return nil, err
		}
		merged := make(map[string]int64, len(rows))
		for _, r := range rows {
			sname := siteNameByID[r.SiteID]
			if sname == "" {
				sname = r.Host
			}
			merged[sname] += r.Cnt
		}
		out := make([]siteErrItem, 0, len(merged))
		for k, v := range merged {
			out = append(out, siteErrItem{SiteName: k, Count: v})
		}
		sort.Slice(out, func(i, j int) bool { return out[i].Count > out[j].Count })
		if len(out) > 5 {
			out = out[:5]
		}
		return out, nil
	}
	top50xSites, err := querySiteErrTop5(500, 0)
	if err != nil {
		response.Fail(c, response.Internal, "")
		return
	}
	top40xSites, err := querySiteErrTop5(400, 500)
	if err != nil {
		response.Fail(c, response.Internal, "")
		return
	}

	type slowAcc struct {
		SiteID   string `json:"-"`
		Host     string `json:"-"`
		SiteName string `json:"siteName"`
		URI      string `json:"uri"`
		AvgMs    int64  `json:"avgMs"`
	}
	var topSlow []slowAcc
	if err := m.monDB.WithContext(ctx).Model(&AccessLogRow{}).
		Select("site_id, MAX(host) AS host, uri, CAST(SUM(req_ms) / COUNT(*) AS INTEGER) AS avg_ms").
		Where("occurred_at >= ? AND occurred_at < ? AND is_slow = 1", todayStart, todayEnd).
		Group("site_id, uri").Order("avg_ms DESC").Limit(5).Scan(&topSlow).Error; err != nil {
		response.Fail(c, response.Internal, "")
		return
	}
	for i := range topSlow {
		if name := siteNameByID[topSlow[i].SiteID]; name != "" {
			topSlow[i].SiteName = name
		} else {
			topSlow[i].SiteName = topSlow[i].Host
		}
	}

	if countries == nil {
		countries = []geoCount{}
	}
	if provinces == nil {
		provinces = []geoCount{}
	}
	if topIps == nil {
		topIps = []ipTopAcc{}
	}
	if topUris == nil {
		topUris = []uriTopAcc{}
	}
	if topSpiderUris == nil {
		topSpiderUris = []spURIAcc{}
	}
	if topSlow == nil {
		topSlow = []slowAcc{}
	}

	var latestVisitors []VisitorSessionRow
	_ = m.monDB.Order("last_seen_at DESC").Limit(10).Find(&latestVisitors).Error
	if latestVisitors == nil {
		latestVisitors = []VisitorSessionRow{}
	}

	// 最新错误日志分类（最多各取 5 条）
	type errEntry struct {
		SiteName string `json:"siteName"`
		Time     string `json:"time"`
		Message  string `json:"message"`
	}
	errorGroups := map[string][]errEntry{
		"notFound": {},
		"perm":     {},
		"proxy":    {},
		"php":      {},
		"lua":      {},
		"other":    {},
	}
	for _, s := range sites {
		dirName := strings.TrimSpace(s.LogDirectory)
		if dirName == "" {
			dirName = strings.TrimSpace(s.ID)
		}
		if dirName == "" {
			continue
		}
		fl := readTailLines(filepath.Join(pkgmgr.WebsiteLogRoot, dirName, "error.log"), 256*1024, 100)
		for i := len(fl) - 1; i >= 0; i-- {
			t := fl[i]
			cat := classifyErrorLine(t)
			if len(errorGroups[cat]) < 5 {
				tsStr := ""
				if len(t) >= 19 && t[4] == '/' && t[7] == '/' {
					tsStr = t[:19]
				}
				errorGroups[cat] = append(errorGroups[cat], errEntry{
					SiteName: siteNameByID[s.ID],
					Time:     tsStr,
					Message:  t,
				})
			}
		}
	}

	response.OK(c, gin.H{
		"today":          todaySum,
		"yesterday":      yesterdaySum,
		"last7d":         last7dSum,
		"curQPS":         curQPS,
		"curAvgMs":       curAvgMs,
		"realtime":       rtPoints,
		"siteRanks":      siteRanks,
		"provinces":      provinces,
		"countries":      countries,
		"spiderCounts":   spiderCounts,
		"clientCounts":   clientCounts,
		"topIps":         topIps,
		"topUris":        topUris,
		"topSpiderUris":  topSpiderUris,
		"top50xSites":    top50xSites,
		"top40xSites":    top40xSites,
		"errorGroups":    errorGroups,
		"latestVisitors": latestVisitors,
		"topSlowUris":    topSlow,
	})
}

var monitorWSUpgrader = websocket.Upgrader{
	CheckOrigin: func(*http.Request) bool { return true },
}

func (m *Module) wsRealtime(c *gin.Context) {
	siteID := strings.TrimSpace(c.Query("siteId"))
	conn, err := monitorWSUpgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		return
	}
	defer conn.Close()
	conn.SetReadLimit(4096)
	session := auth.Current(c)

	// 监听客户端关闭帧，确保离开页面立即退出推送循环
	closed := make(chan struct{})
	go func() {
		defer close(closed)
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				return
			}
		}
	}()

	push := func() error {
		activeUsers, curQPS, curAvgMs, curTraffic, rtPoints := m.realtime.snapshot(siteID, time.Now().Unix())
		_ = conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
		return conn.WriteJSON(gin.H{
			"activeUsers": activeUsers,
			"curQPS":      curQPS,
			"curAvgMs":    curAvgMs,
			"curTraffic":  curTraffic,
			"realtime":    rtPoints,
		})
	}

	if err := push(); err != nil {
		return
	}
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	recheck := time.NewTicker(auth.SessionRecheckInterval)
	defer recheck.Stop()

	for {
		select {
		case <-c.Request.Context().Done():
			return
		case <-closed:
			return
		case <-recheck.C:
			if m.auth != nil {
				fresh, err := m.auth.RecheckSession(session)
				if err != nil || !fresh.CanAccessModule(m.Name()) {
					return
				}
			}
		case <-ticker.C:
			if err := push(); err != nil {
				return
			}
		}
	}
}
