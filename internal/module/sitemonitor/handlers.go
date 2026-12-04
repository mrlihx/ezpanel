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

	"ezpanel/internal/pkgmgr"
	"ezpanel/internal/response"
	"ezpanel/internal/store"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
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

func (m *Module) querySummary(siteID string, startTS, endTS int64) summaryCounts {
	var out summaryCounts
	q := m.monDB.Model(&AccessLogRow{}).Where("occurred_at >= ? AND occurred_at < ?", startTS, endTS)
	if siteID != "" {
		q = q.Where("site_id = ?", siteID)
	}
	type rowRes struct {
		Requests int64
		PV       int64
		UV       int64
		IPs      int64
		Traffic  int64
		Spiders  int64
		Slow     int64
		Errors   int64
	}
	var res rowRes
	_ = q.Select(`
		COUNT(*) AS requests,
		COALESCE(SUM(CASE WHEN is_pv = 1 THEN 1 ELSE 0 END), 0) AS pv,
		COUNT(DISTINCT CASE WHEN is_pv = 1 THEN ip END) AS uv,
		COUNT(DISTINCT ip) AS ips,
		COALESCE(SUM(bytes_out), 0) AS traffic,
		COALESCE(SUM(CASE WHEN spider_type != '' THEN 1 ELSE 0 END), 0) AS spiders,
		COALESCE(SUM(CASE WHEN is_slow = 1 THEN 1 ELSE 0 END), 0) AS slow,
		COALESCE(SUM(CASE WHEN status >= 400 THEN 1 ELSE 0 END), 0) AS errors
	`).Scan(&res).Error
	out.Requests = res.Requests
	out.PV = res.PV
	out.UV = res.UV
	out.IPs = res.IPs
	out.Traffic = res.Traffic
	out.Spiders = res.Spiders
	out.Slow = res.Slow
	out.Errors = res.Errors
	return out
}

func (m *Module) overview(c *gin.Context) {
	siteID := strings.TrimSpace(c.Query("siteId"))
	startTS, endTS, prevStart, prevEnd, rangeKey := parseTimeRange(c)
	granularity := strings.TrimSpace(c.DefaultQuery("granularity", "hour")) // hour | minute
	compare := strings.TrimSpace(c.DefaultQuery("compare", "prev"))         // prev | lastweek | none

	cur := m.querySummary(siteID, startTS, endTS)
	prev := m.querySummary(siteID, prevStart, prevEnd)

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
	buildSeries := func(s, e int64) []trendBucket {
		var rows []AccessLogRow
		q := m.monDB.Select("occurred_at, ip, method, ua, bytes_out, is_pv, is_slow, spider_type").Where("occurred_at >= ? AND occurred_at < ?", s, e)
		if siteID != "" {
			q = q.Where("site_id = ?", siteID)
		}
		_ = q.Find(&rows).Error
		type acc struct {
			pv, req, traffic, pc, mobile, getC, postC, slowC, spiderC int64
			uvIPs                                                     map[string]struct{}
			allIPs                                                    map[string]struct{}
		}
		buckets := make(map[int64]*acc)
		for _, r := range rows {
			b := ((r.OccurredAt-s)/stepSec)*stepSec + s
			a := buckets[b]
			if a == nil {
				a = &acc{uvIPs: make(map[string]struct{}), allIPs: make(map[string]struct{})}
				buckets[b] = a
			}
			a.req++
			a.traffic += r.BytesOut
			if r.IP != "" {
				a.allIPs[r.IP] = struct{}{}
			}
			if r.IsPV {
				a.pv++
				if r.IP != "" {
					a.uvIPs[r.IP] = struct{}{}
				}
			}
			lowerUA := strings.ToLower(r.UA)
			if strings.Contains(lowerUA, "mobile") || strings.Contains(lowerUA, "android") || strings.Contains(lowerUA, "iphone") || strings.Contains(lowerUA, "ipad") {
				a.mobile++
			} else if r.SpiderType == "" {
				a.pc++
			}
			if strings.EqualFold(r.Method, "GET") {
				a.getC++
			} else if strings.EqualFold(r.Method, "POST") {
				a.postC++
			}
			if r.IsSlow {
				a.slowC++
			}
			if r.SpiderType != "" {
				a.spiderC++
			}
		}
		var out []trendBucket
		layout := "15:04"
		if stepSec >= 86400 {
			layout = "01-02"
		}
		for ts := s; ts < e; ts += stepSec {
			a := buckets[ts]
			item := trendBucket{TS: ts, Label: time.Unix(ts, 0).Format(layout)}
			if a != nil {
				item.PV = a.pv
				item.UV = int64(len(a.uvIPs))
				item.IPs = int64(len(a.allIPs))
				item.Traffic = a.traffic
				item.Requests = a.req
				item.PC = a.pc
				item.Mobile = a.mobile
				item.GetCount = a.getC
				item.PostCount = a.postC
				item.SlowCount = a.slowC
				item.SpiderCount = a.spiderC
			}
			out = append(out, item)
		}
		return out
	}

	trendMain := buildSeries(trendStartTS, endTS)
	var trendCompare []trendBucket
	if compare == "prev" {
		trendCompare = buildSeries(trendStartTS-(endTS-trendStartTS), trendStartTS)
	} else if compare == "lastweek" {
		trendCompare = buildSeries(trendStartTS-7*86400, endTS-7*86400)
	}

	// 蜘蛛分析按小时（当日/所选范围）
	type spiderSeries struct {
		Labels []string           `json:"labels"`
		Series map[string][]int64 `json:"series"`
	}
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
	for _, cr := range m.loadSpiderRules(c.Request.Context()) {
		if cr.Enabled && cr.Name != "" {
			if _, ok := spMap[cr.Name]; !ok {
				spMap[cr.Name] = make([]int64, 24)
			}
		}
	}
	var spRows []AccessLogRow
	sq := m.monDB.Select("occurred_at, spider_type").Where("occurred_at >= ? AND occurred_at < ? AND spider_type != ''", startTS, endTS)
	if siteID != "" {
		sq = sq.Where("site_id = ?", siteID)
	}
	_ = sq.Find(&spRows).Error
	for _, r := range spRows {
		h := time.Unix(r.OccurredAt, 0).Hour()
		if h >= 0 && h < 24 {
			arr, ok := spMap[r.SpiderType]
			if !ok {
				arr = make([]int64, 24)
				spMap[r.SpiderType] = arr
			}
			arr[h]++
		}
	}

	// TOP100 URI / 来源 / IP
	type uriTop struct {
		URI      string `json:"uri"`
		Requests int64  `json:"requests"`
		PV       int64  `json:"pv"`
		UV       int64  `json:"uv"`
	}
	var topURIs []uriTop
	uq := m.monDB.Model(&AccessLogRow{}).Select("uri, COUNT(*) AS requests, COALESCE(SUM(CASE WHEN is_pv=1 THEN 1 ELSE 0 END),0) AS pv, COUNT(DISTINCT CASE WHEN is_pv=1 THEN ip END) AS uv").
		Where("occurred_at >= ? AND occurred_at < ?", startTS, endTS)
	if siteID != "" {
		uq = uq.Where("site_id = ?", siteID)
	}
	_ = uq.Group("uri").Order("requests DESC").Limit(100).Scan(&topURIs).Error

	type sourceTop struct {
		Source   string `json:"source"`
		Requests int64  `json:"requests"`
	}
	var topSources []sourceTop
	rq := m.monDB.Model(&AccessLogRow{}).Select("CASE WHEN referer = '' THEN '直接访问' ELSE referer END AS source, COUNT(*) AS requests").
		Where("occurred_at >= ? AND occurred_at < ?", startTS, endTS)
	if siteID != "" {
		rq = rq.Where("site_id = ?", siteID)
	}
	_ = rq.Group("source").Order("requests DESC").Limit(100).Scan(&topSources).Error

	var topIPs []sourceTop
	iq := m.monDB.Model(&AccessLogRow{}).Select("ip AS source, COUNT(*) AS requests").
		Where("occurred_at >= ? AND occurred_at < ?", startTS, endTS)
	if siteID != "" {
		iq = iq.Where("site_id = ?", siteID)
	}
	_ = iq.Group("ip").Order("requests DESC").Limit(100).Scan(&topIPs).Error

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

func (m *Module) listSites(c *gin.Context) {
	paged := response.PageRequested(c)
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
		response.Fail(c, response.System, "读取站点监控列表失败")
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

	total := m.querySummary("", startTS, endTS)
	type siteAggRow struct {
		SiteID   string
		Requests int64
		PV       int64
		UV       int64
		IPs      int64
		Traffic  int64
		Spiders  int64
		Slow     int64
		Errors   int64
	}
	var aggRows []siteAggRow
	_ = m.monDB.Model(&AccessLogRow{}).
		Select(`site_id,
			COUNT(*) AS requests,
			COALESCE(SUM(CASE WHEN is_pv=1 THEN 1 ELSE 0 END),0) AS pv,
			COUNT(DISTINCT CASE WHEN is_pv=1 THEN ip END) AS uv,
			COUNT(DISTINCT ip) AS ips,
			COALESCE(SUM(bytes_out),0) AS traffic,
			COALESCE(SUM(CASE WHEN spider_type!='' THEN 1 ELSE 0 END),0) AS spiders,
			COALESCE(SUM(CASE WHEN is_slow=1 THEN 1 ELSE 0 END),0) AS slow,
			COALESCE(SUM(CASE WHEN status>=400 THEN 1 ELSE 0 END),0) AS errors`).
		Where("occurred_at >= ? AND occurred_at < ?", startTS, endTS).
		Group("site_id").
		Scan(&aggRows).Error
	aggBySite := make(map[string]siteAggRow, len(aggRows))
	for _, r := range aggRows {
		aggBySite[r.SiteID] = r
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
	response.OK(c, gin.H{
		"summary": gin.H{
			"pv":       total.PV,
			"uv":       total.UV,
			"ips":      total.IPs,
			"requests": total.Requests,
			"traffic":  total.Traffic,
			"spiders":  total.Spiders,
			"qps":      float64(int64(totalQPS*100+0.5)) / 100,
		},
		"items": list,
		"total": siteCount,
	})
}

func (m *Module) updateSite(c *gin.Context) {
	siteID := c.Param("id")
	var req struct {
		Enabled         *bool `json:"enabled"`
		SlowThresholdMs *int  `json:"slowThresholdMs"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Fail(c, response.Invalid, "参数错误")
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
		response.Fail(c, response.Internal, "保存失败")
		return
	}
	response.OK(c, row)
}

func (m *Module) repairCollection(c *gin.Context) {
	if m.syncWAF != nil {
		if err := m.syncWAF(c.Request.Context(), true); err != nil {
			response.Fail(c, response.Internal, "重载采集引擎失败："+err.Error())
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
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(c.DefaultQuery("pageSize", "13"))
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 100 {
		pageSize = 13
	}

	q := m.monDB.Model(&VisitorSessionRow{}).Where("date_str = ?", dateStr)
	if siteID != "" {
		q = q.Where("site_id = ?", siteID)
	}
	if entryURL != "" {
		q = q.Where("entry_url LIKE ?", "%"+entryURL+"%")
	}
	if exitURL != "" {
		q = q.Where("last_url LIKE ?", "%"+exitURL+"%")
	}
	if browseURL != "" {
		q = q.Where("(entry_url LIKE ? OR last_url LIKE ?)", "%"+browseURL+"%", "%"+browseURL+"%")
	}
	if ip != "" {
		q = q.Where("ip LIKE ?", "%"+ip+"%")
	}
	if region != "" {
		q = q.Where("region LIKE ?", "%"+region+"%")
	}
	if referer != "" {
		q = q.Where("referer LIKE ?", "%"+referer+"%")
	}
	if minViews > 0 {
		q = q.Where("page_views >= ?", minViews)
	}
	var total int64
	_ = q.Count(&total).Error
	var items []VisitorSessionRow
	_ = q.Order("last_seen_at DESC").Offset((page - 1) * pageSize).Limit(pageSize).Find(&items).Error
	if items == nil {
		items = []VisitorSessionRow{}
	}
	response.OK(c, gin.H{"total": total, "items": items})
}

func (m *Module) spiderOverview(c *gin.Context) {
	siteID := strings.TrimSpace(c.Query("siteId"))
	startTS, endTS, prevStart, prevEnd, _ := parseTimeRange(c)
	by := strings.TrimSpace(c.DefaultQuery("by", "hour")) // hour | day

	var rows []AccessLogRow
	q := m.monDB.Select("occurred_at, spider_type").Where("occurred_at >= ? AND occurred_at < ? AND spider_type != ''", startTS, endTS)
	if siteID != "" {
		q = q.Where("site_id = ?", siteID)
	}
	_ = q.Find(&rows).Error

	var prevRows []AccessLogRow
	pq := m.monDB.Select("spider_type").Where("occurred_at >= ? AND occurred_at < ? AND spider_type != ''", prevStart, prevEnd)
	if siteID != "" {
		pq = pq.Where("site_id = ?", siteID)
	}
	_ = pq.Find(&prevRows).Error

	todayCounts := make(map[string]int64)
	prevCounts := make(map[string]int64)
	for _, r := range rows {
		todayCounts[r.SpiderType]++
	}
	for _, r := range prevRows {
		prevCounts[r.SpiderType]++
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
			idx := int((r.OccurredAt - startTS) / 86400)
			if arr, ok := series[r.SpiderType]; ok && idx >= 0 && idx < numDays {
				arr[idx]++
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
			h := time.Unix(r.OccurredAt, 0).Hour()
			if arr, ok := series[r.SpiderType]; ok && h >= 0 && h < 24 {
				arr[h]++
			}
		}
	}

	response.OK(c, gin.H{
		"types":       allTypes,
		"todayTotal":  len(rows),
		"prevTotal":   len(prevRows),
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
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(c.DefaultQuery("pageSize", "20"))
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 100 {
		pageSize = 20
	}
	q := m.monDB.Model(&AccessLogRow{}).Where("occurred_at >= ? AND occurred_at < ? AND spider_type != ''", startTS, endTS)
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
		q = q.Where("(uri LIKE ? OR ip LIKE ?)", "%"+keyword+"%", "%"+keyword+"%")
	}
	var total int64
	_ = q.Count(&total).Error
	var items []AccessLogRow
	_ = q.Order("occurred_at DESC").Offset((page - 1) * pageSize).Limit(pageSize).Find(&items).Error
	if items == nil {
		items = []AccessLogRow{}
	}
	response.OK(c, gin.H{"total": total, "items": items})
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
	if response.PageRequested(c) {
		page, size, ok := response.Page(c, rankLimit, 15)
		if !ok {
			return
		}
		var total int64
		if db.Table("(?) AS ranked", q.Limit(rankLimit)).Count(&total).Error != nil {
			response.Fail(c, response.Internal, "读取蜘蛛 URL 排行失败")
			return
		}
		offset := (page - 1) * size
		if offset < int(total) && q.Offset(offset).Limit(min(size, int(total)-offset)).Scan(&items).Error != nil {
			response.Fail(c, response.Internal, "读取蜘蛛 URL 排行失败")
			return
		}
		response.OK(c, gin.H{"items": items, "total": total})
		return
	}
	if q.Limit(rankLimit).Scan(&items).Error != nil {
		response.Fail(c, response.Internal, "读取蜘蛛 URL 排行失败")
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
	if err := c.ShouldBindJSON(&req); err != nil || strings.TrimSpace(req.Name) == "" || strings.TrimSpace(req.Pattern) == "" {
		response.Fail(c, response.Invalid, "请填写蜘蛛名称与匹配特征")
		return
	}
	pat := strings.TrimSpace(req.Pattern)
	if _, err := regexp.Compile("(?i)" + pat); err != nil {
		response.Fail(c, response.Invalid, "匹配正则无效："+err.Error())
		return
	}
	row := siteMonitorSpiderRow{
		ID:      randomID("sp"),
		Name:    strings.TrimSpace(req.Name),
		Pattern: pat,
		Enabled: true,
	}
	if err := m.db.WithContext(c.Request.Context()).Create(&row).Error; err != nil {
		response.Fail(c, response.Internal, "创建失败")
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
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Fail(c, response.Invalid, "参数错误")
		return
	}
	var row siteMonitorSpiderRow
	if err := m.db.WithContext(c.Request.Context()).First(&row, "id = ?", id).Error; err != nil {
		response.Fail(c, response.NotFound, "规则不存在")
		return
	}
	if req.Enabled != nil {
		row.Enabled = *req.Enabled
	}
	if req.Name != nil {
		row.Name = strings.TrimSpace(*req.Name)
	}
	if req.Pattern != nil {
		pat := strings.TrimSpace(*req.Pattern)
		if _, err := regexp.Compile("(?i)" + pat); err != nil {
			response.Fail(c, response.Invalid, "匹配正则无效："+err.Error())
			return
		}
		row.Pattern = pat
	}
	_ = m.db.WithContext(c.Request.Context()).Save(&row).Error
	response.OK(c, row)
}

func (m *Module) deleteSpiderConfig(c *gin.Context) {
	id := c.Param("id")
	_ = m.db.WithContext(c.Request.Context()).Delete(&siteMonitorSpiderRow{}, "id = ?", id).Error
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
				response.Fail(c, response.Internal, "读取自定义 URI 统计失败")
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
			response.Fail(c, response.Internal, "读取 URI 统计失败")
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
			response.Fail(c, response.Internal, "读取来源统计失败")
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
			response.Fail(c, response.Internal, "读取自定义 URI 规则失败")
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
		response.Fail(c, response.Internal, "读取自定义 URI 规则失败")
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
			response.Fail(c, response.Internal, "读取自定义 URI 统计失败")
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
		response.Fail(c, response.Invalid, "请输入有效的名称和 URI")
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
		response.Fail(c, response.Invalid, "匹配方式无效")
		return
	}
	db := m.db.WithContext(c.Request.Context())
	if row.SiteID != "" {
		var site store.Website
		if err := db.Select("id").First(&site, "id = ?", row.SiteID).Error; err != nil {
			response.Fail(c, response.NotFound, "站点不存在")
			return
		}
	}
	if id == "" {
		row.ID, row.CreatedAt = randomID("uri"), time.Now().Unix()
		if db.Create(&row).Error != nil {
			response.Fail(c, response.Internal, "添加自定义 URI 规则失败")
			return
		}
	} else {
		var existing siteMonitorCustomURIRow
		if db.First(&existing, "id = ?", id).Error != nil {
			response.Fail(c, response.NotFound, "自定义 URI 规则不存在")
			return
		}
		row.ID, row.CreatedAt = existing.ID, existing.CreatedAt
		result := db.Model(&existing).Select("site_id", "name", "uri", "match_type").Updates(row)
		if result.Error != nil || result.RowsAffected == 0 {
			response.Fail(c, response.Internal, "更新自定义 URI 规则失败")
			return
		}
	}
	response.OK(c, row)
}

func (m *Module) deleteCustomURI(c *gin.Context) {
	id := c.Param("id")
	result := m.db.WithContext(c.Request.Context()).Delete(&siteMonitorCustomURIRow{}, "id = ?", id)
	if result.Error != nil {
		response.Fail(c, response.Internal, "删除自定义 URI 规则失败")
		return
	}
	if result.RowsAffected == 0 {
		response.Fail(c, response.NotFound, "自定义 URI 规则不存在")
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
	if response.PageRequested(c) {
		lines = response.PageSlice(lines, page, size)
	}
	response.OK(c, gin.H{"stats": stats, "items": lines, "total": total})
}

func (m *Module) accessLogs(c *gin.Context) {
	m.queryAccessLogs(c, false)
}

func (m *Module) slowLogs(c *gin.Context) {
	m.queryAccessLogs(c, true)
}

func (m *Module) queryAccessLogs(c *gin.Context, slowOnly bool) {
	startTS, endTS, _, _, _ := parseTimeRange(c)
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(c.DefaultQuery("pageSize", "20"))
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 100 {
		pageSize = 20
	}

	q := m.filteredAccessLogs(c, slowOnly, startTS, endTS)
	var total int64
	items := []AccessLogRow{}
	if q.Count(&total).Error != nil || q.Order("occurred_at DESC, id DESC").Offset((page-1)*pageSize).Limit(pageSize).Find(&items).Error != nil {
		response.Fail(c, response.Internal, "读取网站日志失败")
		return
	}
	response.OK(c, gin.H{"total": total, "items": items, "startAt": startTS, "endAt": endTS})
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
		response.Fail(c, response.Invalid, "不支持的日志类型")
		return
	}
	// 使用列表返回的实际起止时间，避免跨午夜时相对时间指向另一批日志。
	start, startErr := strconv.ParseInt(c.Query("startAt"), 10, 64)
	end, endErr := strconv.ParseInt(c.Query("endAt"), 10, 64)
	if startErr != nil || endErr != nil || start <= 0 || end <= start {
		response.Fail(c, response.Invalid, "清理日志需要有效的时间范围")
		return
	}
	result := m.filteredAccessLogs(c, kind == "slow", start, end).Delete(&AccessLogRow{})
	if result.Error != nil {
		response.Fail(c, response.Internal, "清理网站日志失败")
		return
	}
	response.OK(c, gin.H{"cleared": true, "deleted": result.RowsAffected})
}

func (m *Module) getSettings(c *gin.Context) {
	cfg, err := m.loadSettings(c.Request.Context())
	if err != nil {
		response.Fail(c, response.Internal, "读取全局设置失败")
		return
	}
	response.OK(c, cfg)
}

func (m *Module) saveSettings(c *gin.Context) {
	var req GlobalSettings
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Fail(c, response.Invalid, "设置格式无效")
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
		response.Fail(c, response.Internal, "保存设置失败")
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

	todaySum := m.querySummary("", todayStart, todayEnd)
	yesterdaySum := m.querySummary("", yesterdayStart, todayStart)
	last7dSum := m.querySummary("", last7dStart, todayEnd)

	_, curQPS, curAvgMs, _, rtPoints := m.realtime.snapshot("", nowTime.Unix())

	var sites []store.Website
	_ = m.db.WithContext(c.Request.Context()).Find(&sites).Error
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
	for _, s := range sites {
		ss := m.querySummary(s.ID, todayStart, todayEnd)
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

	var rows []AccessLogRow
	_ = m.monDB.Select("site_id, host, ip, country, province, city, bytes_out, req_ms, status, uri, spider_type, client_type, is_pv, is_slow").
		Where("occurred_at >= ? AND occurred_at < ?", todayStart, todayEnd).Find(&rows).Error

	type geoCount struct {
		Name     string `json:"name"`
		Requests int64  `json:"requests"`
		IPs      int64  `json:"ips"`
		ipSet    map[string]struct{}
	}
	provMap := make(map[string]*geoCount)
	countryMap := make(map[string]*geoCount)
	spiderCounts := make(map[string]int64)
	clientCounts := make(map[string]int64)
	type ipTopAcc struct {
		IP       string `json:"ip"`
		Region   string `json:"region"`
		Requests int64  `json:"requests"`
		UV       int64  `json:"uv"`
		Traffic  int64  `json:"traffic"`
		hasPV    bool
	}
	ipMap := make(map[string]*ipTopAcc)
	type uriTopAcc struct {
		URI      string `json:"uri"`
		SiteName string `json:"siteName"`
		Requests int64  `json:"requests"`
		PV       int64  `json:"pv"`
		UV       int64  `json:"uv"`
		Traffic  int64  `json:"traffic"`
		uvIPs    map[string]struct{}
	}
	uriMap := make(map[string]*uriTopAcc)
	type spURIAcc struct {
		Spider   string `json:"spider"`
		SiteName string `json:"siteName"`
		URI      string `json:"uri"`
		Count    int64  `json:"count"`
	}
	spURIMap := make(map[string]*spURIAcc)
	site50x := make(map[string]int64)
	site40x := make(map[string]int64)
	type slowAcc struct {
		SiteName string `json:"siteName"`
		URI      string `json:"uri"`
		TotalMs  int64  `json:"-"`
		Count    int64  `json:"-"`
		AvgMs    int64  `json:"avgMs"`
	}
	slowMap := make(map[string]*slowAcc)

	for _, r := range rows {
		sname := siteNameByID[r.SiteID]
		if sname == "" {
			sname = r.Host
		}
		country := r.Country
		if country == "" {
			country = "未知"
		}
		gc := countryMap[country]
		if gc == nil {
			gc = &geoCount{Name: country, ipSet: make(map[string]struct{})}
			countryMap[country] = gc
		}
		gc.Requests++
		if r.IP != "" {
			gc.ipSet[r.IP] = struct{}{}
		}
		if country == "中国" && r.Province != "" {
			gp := provMap[r.Province]
			if gp == nil {
				gp = &geoCount{Name: r.Province, ipSet: make(map[string]struct{})}
				provMap[r.Province] = gp
			}
			gp.Requests++
			if r.IP != "" {
				gp.ipSet[r.IP] = struct{}{}
			}
		}
		if r.SpiderType != "" {
			spiderCounts[r.SpiderType]++
			sk := r.SpiderType + "|" + sname + "|" + r.URI
			su := spURIMap[sk]
			if su == nil {
				su = &spURIAcc{Spider: r.SpiderType, SiteName: sname, URI: r.URI}
				spURIMap[sk] = su
			}
			su.Count++
		}
		ct := r.ClientType
		if ct == "" {
			ct = "机器"
		}
		clientCounts[ct]++

		loc := strings.TrimSpace(strings.Join([]string{r.Country, r.Province, r.City}, " "))
		if loc == "" {
			loc = "未知"
		}
		ia := ipMap[r.IP]
		if ia == nil {
			ia = &ipTopAcc{IP: r.IP, Region: loc}
			ipMap[r.IP] = ia
		}
		ia.Requests++
		ia.Traffic += r.BytesOut
		if r.IsPV && !ia.hasPV {
			ia.hasPV = true
			ia.UV = 1
		}

		uk := sname + "|" + r.URI
		ua := uriMap[uk]
		if ua == nil {
			ua = &uriTopAcc{URI: r.URI, SiteName: sname, uvIPs: make(map[string]struct{})}
			uriMap[uk] = ua
		}
		ua.Requests++
		ua.Traffic += r.BytesOut
		if r.IsPV {
			ua.PV++
			if r.IP != "" {
				ua.uvIPs[r.IP] = struct{}{}
			}
		}

		if r.Status >= 500 {
			site50x[sname]++
		} else if r.Status >= 400 {
			site40x[sname]++
		}
		if r.IsSlow {
			slk := sname + "|" + r.URI
			sl := slowMap[slk]
			if sl == nil {
				sl = &slowAcc{SiteName: sname, URI: r.URI}
				slowMap[slk] = sl
			}
			sl.TotalMs += r.ReqMs
			sl.Count++
		}
	}

	toGeoList := func(mp map[string]*geoCount) []geoCount {
		out := make([]geoCount, 0, len(mp))
		for _, v := range mp {
			v.IPs = int64(len(v.ipSet))
			out = append(out, *v)
		}
		sort.Slice(out, func(i, j int) bool { return out[i].Requests > out[j].Requests })
		return out
	}

	topIps := make([]ipTopAcc, 0, len(ipMap))
	for _, v := range ipMap {
		topIps = append(topIps, *v)
	}
	sort.Slice(topIps, func(i, j int) bool { return topIps[i].Requests > topIps[j].Requests })
	if len(topIps) > 5 {
		topIps = topIps[:5]
	}

	topUris := make([]uriTopAcc, 0, len(uriMap))
	for _, v := range uriMap {
		v.UV = int64(len(v.uvIPs))
		topUris = append(topUris, *v)
	}
	sort.Slice(topUris, func(i, j int) bool { return topUris[i].Requests > topUris[j].Requests })
	if len(topUris) > 5 {
		topUris = topUris[:5]
	}

	topSpiderUris := make([]spURIAcc, 0, len(spURIMap))
	for _, v := range spURIMap {
		topSpiderUris = append(topSpiderUris, *v)
	}
	sort.Slice(topSpiderUris, func(i, j int) bool { return topSpiderUris[i].Count > topSpiderUris[j].Count })
	if len(topSpiderUris) > 5 {
		topSpiderUris = topSpiderUris[:5]
	}

	type siteErrItem struct {
		SiteName string `json:"siteName"`
		Count    int64  `json:"count"`
	}
	mapToTop5 := func(mp map[string]int64) []siteErrItem {
		out := make([]siteErrItem, 0, len(mp))
		for k, v := range mp {
			out = append(out, siteErrItem{SiteName: k, Count: v})
		}
		sort.Slice(out, func(i, j int) bool { return out[i].Count > out[j].Count })
		if len(out) > 5 {
			out = out[:5]
		}
		return out
	}

	topSlow := make([]slowAcc, 0, len(slowMap))
	for _, v := range slowMap {
		if v.Count > 0 {
			v.AvgMs = v.TotalMs / v.Count
		}
		topSlow = append(topSlow, *v)
	}
	sort.Slice(topSlow, func(i, j int) bool { return topSlow[i].AvgMs > topSlow[j].AvgMs })
	if len(topSlow) > 5 {
		topSlow = topSlow[:5]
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
		"provinces":      toGeoList(provMap),
		"countries":      toGeoList(countryMap),
		"spiderCounts":   spiderCounts,
		"clientCounts":   clientCounts,
		"topIps":         topIps,
		"topUris":        topUris,
		"topSpiderUris":  topSpiderUris,
		"top50xSites":    mapToTop5(site50x),
		"top40xSites":    mapToTop5(site40x),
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

	for {
		select {
		case <-c.Request.Context().Done():
			return
		case <-closed:
			return
		case <-ticker.C:
			if err := push(); err != nil {
				return
			}
		}
	}
}
