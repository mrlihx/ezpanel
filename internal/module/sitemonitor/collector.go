package sitemonitor

import (
	"bufio"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"ezpanel/internal/geoip"
	"ezpanel/internal/logview"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type rawMonitorEvent struct {
	TS       int64  `json:"ts"`
	SiteID   string `json:"siteId"`
	Host     string `json:"host"`
	Scheme   string `json:"scheme"`
	IP       string `json:"ip"`
	PeerIP   string `json:"peerIP"`
	Method   string `json:"method"`
	URI      string `json:"uri"`
	Status   int    `json:"status"`
	BytesOut int64  `json:"bytesOut"`
	BytesIn  int64  `json:"bytesIn"`
	ReqMs    int64  `json:"reqMs"`
	UA       string `json:"ua"`
	Referer  string `json:"referer"`
}

type logOffsetRow struct {
	FilePath string `gorm:"primaryKey"`
	Inode    uint64 `gorm:"not null"`
	Offset   int64  `gorm:"not null"`
}

func (logOffsetRow) TableName() string { return "monitor_log_offsets" }

type realtimeBucket struct {
	Requests int64
	TotalMs  int64
	BytesOut int64
	BytesIn  int64
	IPs      map[string]struct{}
}

type realtimeStore struct {
	mu      sync.RWMutex
	buckets map[int64]*realtimeBucket // key: (ts / 10) * 10
	bySite  map[string]map[int64]*realtimeBucket
}

func newRealtimeStore() *realtimeStore {
	return &realtimeStore{
		buckets: make(map[int64]*realtimeBucket),
		bySite:  make(map[string]map[int64]*realtimeBucket),
	}
}

func (r *realtimeStore) record(ts int64, siteID, ip string, reqMs, bytesIn, bytesOut int64) {
	bucket := (ts / 10) * 10
	r.mu.Lock()
	defer r.mu.Unlock()
	add := func(m map[int64]*realtimeBucket) {
		b := m[bucket]
		if b == nil {
			b = &realtimeBucket{IPs: make(map[string]struct{})}
			m[bucket] = b
		}
		b.Requests++
		b.TotalMs += reqMs
		b.BytesIn += bytesIn
		b.BytesOut += bytesOut
		if ip != "" && len(b.IPs) < 5000 {
			b.IPs[ip] = struct{}{}
		}
	}
	add(r.buckets)
	if siteID != "" {
		sm := r.bySite[siteID]
		if sm == nil {
			sm = make(map[int64]*realtimeBucket)
			r.bySite[siteID] = sm
		}
		add(sm)
	}
}

func (r *realtimeStore) prune(now int64) {
	cutoff := now - 900
	r.mu.Lock()
	defer r.mu.Unlock()
	for k := range r.buckets {
		if k < cutoff {
			delete(r.buckets, k)
		}
	}
	for sid, sm := range r.bySite {
		for k := range sm {
			if k < cutoff {
				delete(sm, k)
			}
		}
		if len(sm) == 0 {
			delete(r.bySite, sid)
		}
	}
}

type RealtimeSeriesPoint struct {
	TS         int64   `json:"ts"`
	QPS        float64 `json:"qps"`
	AvgMs      float64 `json:"avgMs"`
	BytesSec   int64   `json:"bytesPerSec"`
	InBytesSec int64   `json:"inBytesPerSec"`
}

func (r *realtimeStore) snapshot(siteID string, now int64) (activeUsers int, curQPS float64, curAvgMs float64, curTraffic int64, points []RealtimeSeriesPoint) {
	curBucket := (now / 10) * 10
	startBucket := curBucket - 590
	r.mu.RLock()
	defer r.mu.RUnlock()
	src := r.buckets
	if siteID != "" {
		src = r.bySite[siteID]
	}
	activeIPs := make(map[string]struct{})
	points = make([]RealtimeSeriesPoint, 0, 60)
	for ts := startBucket; ts <= curBucket; ts += 10 {
		var b *realtimeBucket
		if src != nil {
			b = src[ts]
		}
		var qps, avgMs float64
		var bytesSec, inBytesSec int64
		if b != nil && b.Requests > 0 {
			qps = float64(b.Requests) / 10.0
			avgMs = float64(b.TotalMs) / float64(b.Requests)
			bytesSec = b.BytesOut / 10
			inBytesSec = b.BytesIn / 10
			for ip := range b.IPs {
				activeIPs[ip] = struct{}{}
			}
		}
		points = append(points, RealtimeSeriesPoint{
			TS:         ts,
			QPS:        float64(int64(qps*100+0.5)) / 100,
			AvgMs:      float64(int64(avgMs*10+0.5)) / 10,
			BytesSec:   bytesSec,
			InBytesSec: inBytesSec,
		})
	}
	if len(points) > 0 {
		last := points[len(points)-1]
		curQPS = last.QPS
		curAvgMs = last.AvgMs
		curTraffic = last.BytesSec
	}
	activeUsers = len(activeIPs)
	return
}

// Run 启动后台网站监控日志采集与过期清理协程。
func (m *Module) Run(ctx context.Context) {
	tailTicker := time.NewTicker(3 * time.Second)
	cleanTicker := time.NewTicker(10 * time.Minute)
	rotateTicker := time.NewTicker(time.Minute)
	defer rotateTicker.Stop()
	defer tailTicker.Stop()
	defer cleanTicker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-tailTicker.C:
			if err := m.collectOnce(ctx); err != nil && ctx.Err() == nil {
				slog.Warn("runtime.the_website_surveillance_log_collection_failed", "error", err)
			}
			m.realtime.prune(time.Now().Unix())
		case <-rotateTicker.C:
			if m.syncWAF != nil {
				if err := logview.RotateCollectorLog(m.monitorLogPath(), 128<<20, func() error {
					return m.syncWAF(ctx, true)
				}); err != nil && ctx.Err() == nil {
					slog.Warn("runtime.site_monitor_log_rotation_failed", "error", err)
				}
			}
		case <-cleanTicker.C:
			m.cleanup(ctx)
		}
	}
}

func (m *Module) collectOnce(ctx context.Context) error {
	active := m.monitorLogPath()
	rotated, err := filepath.Glob(active + ".[0-9]*")
	if err != nil {
		return err
	}
	var failures error
	for _, path := range rotated {
		failures = errors.Join(failures, m.collectFile(ctx, active, path))
	}
	// 旧文件偏移必须先持久化，才能让新文件覆盖活动路径的偏移。
	if failures != nil {
		return failures
	}
	return m.collectFile(ctx, active, active)
}

func (m *Module) collectFile(ctx context.Context, active, logPath string) error {
	f, err := os.Open(logPath)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return nil
	}
	var inode uint64
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		inode = st.Ino
	}
	var offRow logOffsetRow
	err = m.monDB.WithContext(ctx).First(&offRow, "file_path = ?", logPath).Error
	if errors.Is(err, gorm.ErrRecordNotFound) && logPath != active {
		err = m.monDB.WithContext(ctx).First(&offRow, "file_path = ? AND inode = ?", active, inode).Error
	}
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	offset := offRow.Offset
	if errors.Is(err, gorm.ErrRecordNotFound) || offRow.FilePath == "" || offRow.Inode != inode || info.Size() < offset {
		offset = 0
	} else if info.Size() == offset && (logPath == active || offRow.FilePath == logPath) {
		if logPath != active && time.Since(info.ModTime()) > 24*time.Hour {
			if _, err := os.Stat(active + ".reload"); !errors.Is(err, os.ErrNotExist) {
				return err
			}
			if err := os.Remove(logPath); err != nil {
				return err
			}
			return m.monDB.WithContext(ctx).Delete(&offRow).Error
		}
		return nil
	}

	if offset > 0 {
		if _, err := f.Seek(offset, io.SeekStart); err != nil {
			return err
		}
	}

	settings, _ := m.loadSettings(ctx)
	siteMap := m.loadSiteConfigMap(ctx)
	hostToSite := m.loadHostToSiteMap(ctx)
	spiders := m.loadSpiderRules(ctx)

	reader := bufio.NewReaderSize(f, 64*1024)
	var rows []AccessLogRow
	type sessDelta struct {
		row      VisitorSessionRow
		lastSeen int64
	}
	sessUpdates := make(map[string]*sessDelta)
	newOffset := offset

	for lines := 0; len(rows) < 5000 && lines < 10000; lines++ {
		line, readErr := reader.ReadString('\n')
		if len(line) > 0 && strings.HasSuffix(line, "\n") {
			newOffset += int64(len(line))
			var ev rawMonitorEvent
			if json.Unmarshal([]byte(strings.TrimSpace(line)), &ev) == nil && ev.TS > 0 {
				siteID := ev.SiteID
				if siteID == "" {
					siteID = hostToSite[strings.ToLower(ev.Host)]
				}
				if sc, ok := siteMap[siteID]; ok && !sc.Enabled {
					goto nextLine
				}
				clientIP := ev.IP
				if clientIP == "" {
					clientIP = ev.PeerIP
				}
				if matchExclude(settings.ExcludeRules, ev.Host, clientIP, ev.Method, ev.URI, ev.Status, ev.UA) {
					goto nextLine
				}
				detail := geoip.LookupDetail(ev.IP)
				spider := detectSpider(ev.UA, spiders)
				client := detectClient(ev.UA, spider)
				pv := isPageView(ev.Method, ev.URI, ev.Status, spider, client)
				slowThreshold := int64(settings.LogSettings.SlowThresholdMs)
				if slowThreshold <= 0 {
					slowThreshold = 1000
				}
				if sc, ok := siteMap[siteID]; ok && sc.SlowThresholdMs > 0 {
					slowThreshold = int64(sc.SlowThresholdMs)
				}
				isSlow := ev.ReqMs >= slowThreshold

				rows = append(rows, AccessLogRow{
					OccurredAt: ev.TS,
					SiteID:     siteID,
					Host:       ev.Host,
					Scheme:     ev.Scheme,
					IP:         ev.IP,
					PeerIP:     ev.PeerIP,
					Country:    detail.Country,
					Province:   normalizeProvince(detail.Province),
					City:       detail.City,
					ISP:        detail.ISP,
					Method:     ev.Method,
					URI:        ev.URI,
					Status:     ev.Status,
					BytesOut:   ev.BytesOut,
					BytesIn:    ev.BytesIn,
					ReqMs:      ev.ReqMs,
					UA:         ev.UA,
					Referer:    ev.Referer,
					ClientType: client,
					SpiderType: spider,
					IsPV:       pv,
					IsSlow:     isSlow,
				})
				if pv && ev.IP != "" {
					dateStr := time.Unix(ev.TS, 0).Format("2006-01-02")
					sum := sha1.Sum([]byte(siteID + "|" + dateStr + "|" + ev.IP))
					skey := hex.EncodeToString(sum[:12])
					region := detail.Display
					if region == "" {
						region = detail.Country
					}
					if d, ok := sessUpdates[skey]; ok {
						d.row.LastURL = ev.URI
						d.row.LastStatus = ev.Status
						if ev.TS > d.lastSeen {
							d.lastSeen = ev.TS
							d.row.LastSeenAt = ev.TS
						}
						d.row.PageViews++
					} else {
						sessUpdates[skey] = &sessDelta{
							lastSeen: ev.TS,
							row: VisitorSessionRow{
								SessionKey:  skey,
								SiteID:      siteID,
								DateStr:     dateStr,
								IP:          ev.IP,
								Region:      region,
								EntryURL:    ev.URI,
								LastURL:     ev.URI,
								Referer:     ev.Referer,
								LastStatus:  ev.Status,
								StartedAt:   ev.TS,
								LastSeenAt:  ev.TS,
								DurationSec: 0,
								PageViews:   1,
							},
						}
					}
				}
			}
		}
	nextLine:
		if readErr != nil {
			break
		}
	}

	if err := m.monDB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if len(rows) > 0 {
			if err := tx.CreateInBatches(rows, 200).Error; err != nil {
				return err
			}
		}
		for _, delta := range sessUpdates {
			r := delta.row
			if err := tx.Exec(
				`INSERT INTO monitor_sessions (session_key, site_id, date_str, ip, region, entry_url, last_url, referer, last_status, started_at, last_seen_at, duration_sec, page_views)
					 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0, ?)
					 ON CONFLICT(session_key) DO UPDATE SET
					   last_url = excluded.last_url,
					   last_status = excluded.last_status,
					   started_at = MIN(monitor_sessions.started_at, excluded.started_at),
					   last_seen_at = MAX(monitor_sessions.last_seen_at, excluded.last_seen_at),
					   duration_sec = MAX(monitor_sessions.last_seen_at, excluded.last_seen_at) - MIN(monitor_sessions.started_at, excluded.started_at),
					   page_views = monitor_sessions.page_views + excluded.page_views`,
				r.SessionKey, r.SiteID, r.DateStr, r.IP, r.Region, r.EntryURL, r.LastURL, r.Referer, r.LastStatus, r.StartedAt, r.LastSeenAt, r.PageViews,
			).Error; err != nil {
				return err
			}
		}
		if newOffset != offset || offRow.Inode != inode || offRow.FilePath != logPath {
			return tx.Clauses(clause.OnConflict{UpdateAll: true}).Create(&logOffsetRow{
				FilePath: logPath, Inode: inode, Offset: newOffset,
			}).Error
		}
		return nil
	}); err != nil {
		return err
	}
	for _, row := range rows {
		m.realtime.record(row.OccurredAt, row.SiteID, row.IP, row.ReqMs, row.BytesIn, row.BytesOut)
	}

	return nil
}

func (m *Module) cleanup(ctx context.Context) {
	settings, err := m.loadSettings(ctx)
	if err != nil {
		return
	}
	now := time.Now().Unix()
	if days := settings.LogSettings.AccessRetentionDays; days > 0 {
		cutoff := now - int64(days)*86400
		_ = m.monDB.WithContext(ctx).Where("occurred_at < ? AND is_slow = 0", cutoff).Delete(&AccessLogRow{}).Error
	}
	if days := settings.LogSettings.SlowRetentionDays; days > 0 {
		cutoff := now - int64(days)*86400
		_ = m.monDB.WithContext(ctx).Where("occurred_at < ? AND is_slow = 1", cutoff).Delete(&AccessLogRow{}).Error
	}
	if days := settings.LogSettings.SessionRetentionDays; days > 0 {
		cutoff := now - int64(days)*86400
		_ = m.monDB.WithContext(ctx).Where("last_seen_at < ?", cutoff).Delete(&VisitorSessionRow{}).Error
	}
	// 按条数估算并执行存储上限清理（单条访问日志约 512B，单条会话约 512B）
	if settings.LogSettings.AccessMaxSizeGB > 0 {
		maxRows := int64(settings.LogSettings.AccessMaxSizeGB) * 1024 * 1024 * 1024 / 512
		var cnt int64
		if m.monDB.WithContext(ctx).Model(&AccessLogRow{}).Where("is_slow = 0").Count(&cnt).Error == nil && cnt > maxRows {
			_ = m.monDB.WithContext(ctx).Exec("DELETE FROM monitor_access_logs WHERE id IN (SELECT id FROM monitor_access_logs WHERE is_slow = 0 ORDER BY occurred_at ASC LIMIT ?)", cnt-maxRows).Error
		}
	}
	if settings.LogSettings.SlowMaxSizeMB > 0 {
		maxRows := int64(settings.LogSettings.SlowMaxSizeMB) * 1024 * 1024 / 512
		var cnt int64
		if m.monDB.WithContext(ctx).Model(&AccessLogRow{}).Where("is_slow = 1").Count(&cnt).Error == nil && cnt > maxRows {
			_ = m.monDB.WithContext(ctx).Exec("DELETE FROM monitor_access_logs WHERE id IN (SELECT id FROM monitor_access_logs WHERE is_slow = 1 ORDER BY occurred_at ASC LIMIT ?)", cnt-maxRows).Error
		}
	}
	if settings.LogSettings.SessionMaxSizeMB > 0 {
		maxRows := int64(settings.LogSettings.SessionMaxSizeMB) * 1024 * 1024 / 512
		var cnt int64
		if m.monDB.WithContext(ctx).Model(&VisitorSessionRow{}).Count(&cnt).Error == nil && cnt > maxRows {
			_ = m.monDB.WithContext(ctx).Exec("DELETE FROM monitor_sessions WHERE session_key IN (SELECT session_key FROM monitor_sessions ORDER BY last_seen_at ASC LIMIT ?)", cnt-maxRows).Error
		}
	}
	_ = m.monDB.WithContext(ctx).Exec("PRAGMA wal_checkpoint(TRUNCATE);").Error
}
