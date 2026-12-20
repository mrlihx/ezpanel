package sysinfo

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"ezpanel/internal/localize"

	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"ezpanel/internal/auth"
	"ezpanel/internal/response"
	"github.com/gin-gonic/gin"
)

const monitorDayLayout = "2006-01-02"

type monitorSettings struct {
	Enabled       bool `json:"enabled"`
	RetentionDays int  `json:"retentionDays"`
}

type monitorLog struct {
	mu       sync.Mutex
	dir      string
	settings monitorSettings
	last     time.Time
	pruneDay string
	failed   bool
}

func (m *Module) SetMonitorStorage(dir string) {
	a := &m.monitor
	a.mu.Lock()
	defer a.mu.Unlock()
	a.dir = dir
	a.settings.RetentionDays = 30
	data, err := os.ReadFile(filepath.Join(dir, "settings.json"))
	if err == nil {
		var saved monitorSettings
		if err = json.Unmarshal(data, &saved); err == nil && saved.RetentionDays >= 1 && saved.RetentionDays <= 365 {
			a.settings = saved
		}
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		slog.Warn("system monitor settings", "error", err)
	}
}

func monitorCutoff(now time.Time, days int) time.Time {
	return now.UTC().Truncate(24*time.Hour).AddDate(0, 0, 1-days)
}

func monitorDay(name string) (time.Time, error) {
	day, ok := strings.CutSuffix(name, ".jsonl")
	if !ok {
		return time.Time{}, os.ErrInvalid
	}
	return time.Parse(monitorDayLayout, day)
}

// 日志按 UTC 日期轮转，读历史和清理都只处理监控日志文件。
func (a *monitorLog) files(cutoff time.Time, clear bool) (int64, error) {
	entries, err := os.ReadDir(a.dir)
	if errors.Is(err, os.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	var size int64
	for _, entry := range entries {
		day, err := monitorDay(entry.Name())
		if err != nil || !entry.Type().IsRegular() {
			continue
		}
		if clear || day.Before(cutoff) {
			if err := os.Remove(filepath.Join(a.dir, entry.Name())); err != nil && !errors.Is(err, os.ErrNotExist) {
				return size, err
			}
			continue
		}
		info, err := entry.Info()
		if err != nil {
			return size, err
		}
		size += info.Size()
	}
	return size, nil
}

func (a *monitorLog) record(p Point) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.dir == "" {
		return
	}
	now := p.TS.UTC()
	day := now.Format(monitorDayLayout)
	if day != a.pruneDay {
		a.pruneDay = day
		if _, err := a.files(monitorCutoff(now, a.settings.RetentionDays), false); err != nil {
			slog.Warn("system monitor retention", "error", err)
		}
	}
	if !a.settings.Enabled || !now.Truncate(time.Minute).After(a.last) {
		return
	}
	a.last = now.Truncate(time.Minute)
	err := a.append(p, day)
	if err != nil {
		slog.Warn("system monitor record", "error", err)
	}
	a.failed = err != nil
}

func (a *monitorLog) append(p Point, day string) error {
	path := filepath.Join(a.dir, day+".jsonl")
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0600)
	if errors.Is(err, os.ErrNotExist) {
		if mkErr := os.MkdirAll(a.dir, 0700); mkErr != nil {
			return mkErr
		}
		f, err = os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0600)
	}
	if err != nil {
		return err
	}
	err = json.NewEncoder(f).Encode(p)
	return errors.Join(err, f.Close())
}

func walkMonitorPoints(ctx context.Context, dir string, start, end time.Time, visit func(Point)) error {
	if dir == "" || start.After(end) {
		return nil
	}
	day, _ := time.Parse(monitorDayLayout, start.UTC().Format(monitorDayLayout))
	for ; !day.After(end); day = day.AddDate(0, 0, 1) {
		if err := ctx.Err(); err != nil {
			return err
		}
		f, err := os.Open(filepath.Join(dir, day.Format(monitorDayLayout)+".jsonl"))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		scanner := bufio.NewScanner(f)
		scanner.Buffer(make([]byte, 4096), 1<<20)
		for scanner.Scan() {
			if ctx.Err() != nil {
				break
			}
			var p Point
			if json.Unmarshal(scanner.Bytes(), &p) != nil || p.TS.Before(start) || p.TS.After(end) {
				continue
			}
			visit(p)
		}
		err = scanner.Err()
		f.Close()
		if err != nil {
			return err
		}
	}
	return ctx.Err()
}

func readMonitorPoints(ctx context.Context, dir string, start, end time.Time) ([]Point, error) {
	points := []Point{}
	step := max(time.Minute, end.Sub(start)/360)
	next := start
	err := walkMonitorPoints(ctx, dir, start, end, func(p Point) {
		if !p.TS.Before(next) {
			points = append(points, p)
			next = p.TS.Add(step)
		}
	})
	return points, err
}

func (m *Module) monitorRoutes(g *gin.RouterGroup) {
	r := g.Group("/api/toolbox/monitor", func(c *gin.Context) { auth.RequireModule(c, "tools") })
	r.GET("", m.monitorStatus)
	r.GET("/history", m.monitorHistory)
	r.GET("/traffic", m.monitorTraffic)
	admin := r.Group("", func(c *gin.Context) { auth.RequireAdminSession(c) })
	admin.PUT("", m.saveMonitorSettings)
	admin.DELETE("/history", m.clearMonitorHistory)
	admin.GET("/report", m.getMonitorReport)
	admin.PUT("/report", m.saveMonitorReport)
	admin.POST("/report/test", m.testMonitorReport)
}

func (m *Module) monitorStatus(c *gin.Context) {
	a := &m.monitor
	a.mu.Lock()
	defer a.mu.Unlock()
	size, err := a.files(time.Time{}, false)
	if err != nil {
		response.FailError(c, response.System, err)
		return
	}
	response.OK(c, gin.H{"enabled": a.settings.Enabled, "retentionDays": a.settings.RetentionDays, "size": size, "writeFailed": a.failed})
}

func (m *Module) saveMonitorSettings(c *gin.Context) {
	var patch struct {
		Enabled       *bool `json:"enabled"`
		RetentionDays *int  `json:"retentionDays"`
	}
	if !response.Bind(c, &patch) {
		return
	}
	if patch.Enabled == nil && patch.RetentionDays == nil {
		response.FailEvent(c, response.Invalid, "api.missing_switch_parameters")
		return
	}
	if patch.RetentionDays != nil && (*patch.RetentionDays < 1 || *patch.RetentionDays > 365) {
		response.FailEvent(c, response.Invalid, "api.invalid_number_of_days_valid")
		return
	}
	a := &m.monitor
	a.mu.Lock()
	defer a.mu.Unlock()
	// 开关和保留天数独立提交，避免保存表单草稿时覆盖另一个设置。
	next := a.settings
	if patch.Enabled != nil {
		next.Enabled = *patch.Enabled
	}
	if patch.RetentionDays != nil {
		next.RetentionDays = *patch.RetentionDays
	}
	if err := os.MkdirAll(a.dir, 0700); err != nil {
		response.FailError(c, response.System, err)
		return
	}
	data, _ := json.Marshal(next)
	tmp := filepath.Join(a.dir, "settings.tmp")
	if err := os.WriteFile(tmp, data, 0600); err != nil {
		response.FailError(c, response.System, err)
		return
	}
	if err := os.Rename(tmp, filepath.Join(a.dir, "settings.json")); err != nil {
		_ = os.Remove(tmp)
		response.FailError(c, response.System, err)
		return
	}
	if next.Enabled != a.settings.Enabled {
		a.last, a.failed = time.Time{}, false
	}
	if next.RetentionDays != a.settings.RetentionDays {
		a.pruneDay = ""
	}
	a.settings = next
	if next.Enabled {
		c.Set("panel.auditName", localize.Encode(localize.New("monitor.audit.history_enabled", next.RetentionDays)))
	} else {
		c.Set("panel.auditName", localize.Encode(localize.New("monitor.audit.history_disabled", next.RetentionDays)))
	}
	response.OK(c, next)
}

func (m *Module) clearMonitorHistory(c *gin.Context) {
	a := &m.monitor
	a.mu.Lock()
	defer a.mu.Unlock()
	if _, err := a.files(time.Time{}, true); err != nil {
		response.FailError(c, response.System, err)
		return
	}
	response.OK(c, nil)
}

func (m *Module) monitorHistory(c *gin.Context) {
	a := &m.monitor
	a.mu.Lock()
	settings, dir := a.settings, a.dir
	a.mu.Unlock()
	now := time.Now()
	if !settings.Enabled {
		response.OK(c, m.recentPoints(now.Add(-historySpan).UnixMilli(), now.UnixMilli()))
		return
	}
	from, until, ok := monitorHistoryRange(c, now, settings.RetentionDays)
	if !ok {
		return
	}
	points, err := readMonitorPoints(c.Request.Context(), dir, from, until)
	if err != nil {
		response.FailError(c, response.System, err)
		return
	}
	response.OK(c, points)
}

func monitorHistoryRange(c *gin.Context, now time.Time, days int) (time.Time, time.Time, bool) {
	start, startErr := strconv.ParseInt(c.Query("start"), 10, 64)
	end, endErr := strconv.ParseInt(c.Query("end"), 10, 64)
	if startErr != nil || endErr != nil || start > end {
		response.FailEvent(c, response.Invalid, "api.the_time_frame_is_invalid")
		return time.Time{}, time.Time{}, false
	}
	from := time.UnixMilli(max(start, monitorCutoff(now, days).UnixMilli()))
	until := time.UnixMilli(min(end, now.UnixMilli()))
	return from, until, true
}
