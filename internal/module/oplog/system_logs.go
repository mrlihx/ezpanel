package oplog

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"ezpanel/internal/auth"
	"ezpanel/internal/executor"
	"ezpanel/internal/geoip"
	"ezpanel/internal/localize"
	"ezpanel/internal/logview"
	"ezpanel/internal/pkgmgr"
	"ezpanel/internal/response"
	"ezpanel/internal/store"
	"ezpanel/internal/task"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func (m *Module) logRoutes(g *gin.RouterGroup) {
	r := g.Group("/api/logs")
	r.GET("/sites", m.sites)
	r.GET("/runtime", m.runtimeLog)
	r.DELETE("/runtime", m.clearRuntime)
	r.GET("/ssh", m.sshLog)
	r.GET("/crons/:id", m.cronLog)
	r.GET("/apps/:app", m.appSources)
	r.GET("/apps/:app/targets", m.appLogTargets)
	r.GET("/apps/:app/:source", m.appLog)
	r.DELETE("/apps/:app/:source", m.appLog)
	r.GET("/apps/:app/:source/download", m.appLog)
}
func (m *Module) runtimeLog(c *gin.Context) {
	text, err := logview.ReadRecent(filepath.Join(m.cfg.DataDir(), "logs/runtime.log"), logview.DefaultRecentAge, logview.DefaultRecentMaxBytes)
	if err != nil {
		response.FailEvent(c, response.System, "api.panel_run_log_reading_failed")
		return
	}
	text.Content = localize.FromRequest(c.Request).RuntimeLog(text.Content)
	response.OK(c, text)
}
func (m *Module) clearRuntime(c *gin.Context) {
	if !auth.RequireAdminSession(c) {
		return
	}
	if err := m.runtime.Clear(); err != nil {
		response.FailEvent(c, response.System, "api.panel_run_log_cleanup_failed")
		return
	}
	response.OK(c, nil)
}
func (m *Module) appSources(c *gin.Context) {
	sources, err := m.appLogSources(c)
	if err != nil {
		response.FailError(c, response.System, err)
		return
	}
	locale := localize.FromRequest(c.Request)
	for i := range sources {
		sources[i].Name = locale.Record(sources[i].Name)
		sources[i].Path = locale.Record(sources[i].Path)
	}
	response.OK(c, sources)
}
func (m *Module) appLog(c *gin.Context) {
	sources, err := m.appLogSources(c)
	if err != nil {
		response.FailError(c, response.System, err)
		return
	}
	var source *pkgmgr.LogSource
	for i := range sources {
		if sources[i].ID == c.Param("source") {
			source = &sources[i]
			break
		}
	}
	if source == nil {
		response.FailEvent(c, response.NotFound, "api.apply_uninstalled_or_log_type_not_available")
		return
	}
	if c.Request.Method == "DELETE" {
		if !auth.RequireAdminSession(c) {
			return
		}
		if !source.Clearable {
			response.FailEvent(c, response.Invalid, "api.the_running_log_is_managed_by_the")
			return
		}
		if err := logview.Clear(source.Path); err != nil {
			response.FailEvent(c, response.System, "api.application_log_cleanup_failed")
			return
		}
		response.OK(c, nil)
		return
	}
	text := logview.Text{Path: localize.FromRequest(c.Request).Record(source.Path), Clearable: source.Clearable}
	if source.Container != "" {
		result, e := m.packages.ReadServiceOutput(c.Request.Context(), *source)
		if e != nil {
			response.FailEvent(c, response.System, "api.packaging_log_reading_failed")
			return
		}
		text.Content = result.Stdout + result.Stderr
		text.Truncated = result.Truncated
		text.Size = int64(len(text.Content))
	} else if source.Unit != "" {
		journalctl, e := executor.LookPath("journalctl")
		if e != nil {
			response.FailEvent(c, response.System, "api.service_log_reading_failed")
			return
		}
		result, e := executor.Run(c.Request.Context(), 15*time.Second, journalctl, "--unit", source.Unit, "--since", "24 hours ago", "--lines=500", "--no-pager", "--output=short-iso")
		if e != nil {
			response.FailEvent(c, response.System, "api.service_log_reading_failed")
			return
		}
		text.Content = result.Stdout
		text.Truncated = result.Truncated
		text.Size = int64(len(result.Stdout))
	} else if !strings.HasSuffix(c.FullPath(), "/download") {
		text, err = logview.ReadRecent(source.Path, logview.DefaultRecentAge, logview.DefaultRecentMaxBytes)
		if err != nil {
			response.FailEvent(c, response.System, "api.failed_to_apply_log_reading")
			return
		}
	}
	if strings.HasSuffix(c.FullPath(), "/download") {
		name := c.Param("app") + "-" + source.ID + ".log"
		if source.Unit != "" || source.Container != "" {
			c.Header("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
			c.Header("Content-Type", "text/plain; charset=utf-8")
			c.String(http.StatusOK, "%s", text.Content)
			return
		}
		f, e := logview.Open(source.Path, false)
		if e != nil {
			response.FailEvent(c, response.NotFound, "api.log_not_generated")
			return
		}
		defer f.Close()
		c.Header("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
		c.Header("Content-Type", "text/plain; charset=utf-8")
		c.Status(http.StatusOK)
		_, _ = io.Copy(c.Writer, f)
		return
	}
	response.OK(c, text)
}

type sshEntry struct {
	ID        int       `json:"id"`
	IP        string    `json:"ip"`
	Address   string    `json:"address"`
	Location  string    `json:"location"`
	Username  string    `json:"username"`
	Success   bool      `json:"success"`
	CreatedAt time.Time `json:"createdAt"`
}

var sshPattern = regexp.MustCompile(`(?:^|\s)(Accepted|Failed) \S+ for (?:invalid user )?(\S+) from (\S+) port (\d+)`)

func (m *Module) sshLog(c *gin.Context) {
	page, size, ok := response.Page(c, 100, 20)
	if !ok {
		return
	}
	status, keyword := c.Query("status"), strings.TrimSpace(c.Query("keyword"))
	// 只读取sshd相关记录，最多5000条；不查询外部IP归属服务。
	journalctl, err := executor.LookPath("journalctl")
	if err != nil {
		response.FailEvent(c, response.System, "api.ssh_log_reading_failed")
		return
	}
	result, err := executor.Run(c.Request.Context(), 15*time.Second, journalctl, "--identifier=sshd", "--identifier=sshd-session", "--since", "7 days ago", "--lines=2000", "--reverse", "--no-pager", "--output=json", "--output-fields=MESSAGE,__REALTIME_TIMESTAMP")
	if err != nil {
		response.FailEvent(c, response.System, "api.ssh_loglog_failed_to_read_check_systemmd")
		return
	}
	rows := []sshEntry{}
	decoder := json.NewDecoder(strings.NewReader(result.Stdout))
	for {
		var item struct {
			Message json.RawMessage `json:"MESSAGE"`
			Stamp   string          `json:"__REALTIME_TIMESTAMP"`
		}
		if err := decoder.Decode(&item); err != nil {
			if !errors.Is(err, io.EOF) && !result.Truncated {
				response.FailEvent(c, response.System, "api.ssh_log_format_not_readable")
				return
			}
			break
		}
		var message string
		if len(item.Message) > 0 {
			if err := json.Unmarshal(item.Message, &message); err != nil {
				var rawBytes []byte
				if json.Unmarshal(item.Message, &rawBytes) == nil {
					message = string(rawBytes)
				}
			}
		}
		match := sshPattern.FindStringSubmatch(message)
		if match == nil {
			continue
		}
		stamp, err := strconv.ParseInt(item.Stamp, 10, 64)
		if err != nil {
			continue
		}
		rows = append(rows, sshEntry{ID: len(rows), IP: match[3], Address: net.JoinHostPort(match[3], match[4]), Username: match[2], Success: match[1] == "Accepted", CreatedAt: time.UnixMicro(stamp).UTC()})
	}
	locale := localize.FromRequest(c.Request)
	out := gin.H{"truncated": result.Truncated, "scope": locale.Render(localize.New("panel.sign_in_events_in_the_last_5"))}
	if c.Query("summary") == "1" {
		loc, err := time.LoadLocation(m.cfg.Current().Timezone)
		if err != nil {
			loc = time.Local
		}
		now := time.Now().In(loc)
		today, yesterday := now.Format(time.DateOnly), now.AddDate(0, 0, -1).Format(time.DateOnly)
		type count struct {
			Success int `json:"success"`
			Failed  int `json:"failed"`
		}
		all, current, previous, week := count{}, count{}, count{}, count{}
		add := func(total *count, row sshEntry) {
			if row.Success {
				total.Success++
			} else {
				total.Failed++
			}
		}
		for _, row := range rows {
			add(&all, row)
			switch row.CreatedAt.In(loc).Format(time.DateOnly) {
			case today:
				add(&current, row)
			case yesterday:
				add(&previous, row)
			}
			if !row.CreatedAt.Before(now.Add(-7 * 24 * time.Hour)) {
				add(&week, row)
			}
		}
		out["summary"] = gin.H{"all": all, "today": current, "yesterday": previous, "last7d": week}
		response.OK(c, out)
		return
	}
	filtered := rows[:0]
	for _, row := range rows {
		if (status == "true" && !row.Success) || (status == "false" && row.Success) || !strings.Contains(row.Address+" "+row.Username, keyword) {
			continue
		}
		filtered = append(filtered, row)
	}
	out["total"] = len(filtered)
	rows = filtered
	if response.PageRequested(c) {
		rows = response.PageSlice(rows, page, size)
	}
	for i := range rows {
		rows[i].Location = geoip.LocationFor(rows[i].IP, locale)
		if rows[i].Location == "" {
			rows[i].Location = "—"
		}
	}
	out["list"] = rows
	response.OK(c, out)
}

func (m *Module) cronLog(c *gin.Context) {
	jobID := c.Param("id")
	if !auth.Current(c).IsAdminSession() {
		var job store.CronJob
		if err := m.db.Select("id", "type").First(&job, "id = ?", jobID).Error; err == nil && auth.CronRequiresAdmin(job.Type) {
			auth.RequireAdminSession(c)
			return
		}
	}
	var row store.Task
	q := m.db.Where("cron_job_id = ?", jobID)
	if run := c.Query("runId"); run != "" {
		q = q.Where("id = ?", run)
	}
	err := q.Order("started_at DESC,id DESC").First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		response.OK(c, nil)
		return
	}
	if err != nil {
		response.Fail(c, response.Internal, "")
		return
	}
	if !auth.Current(c).IsAdminSession() && auth.CronRequiresAdmin(row.Action) {
		auth.RequireAdminSession(c)
		return
	}
	text, err := task.ReadLogTail(row, 1<<20)
	if errors.Is(err, task.ErrLogTrimmed) {
		text.Truncated = true
		err = nil
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		response.FailEvent(c, response.System, "api.failed_to_read_task_logs")
		return
	}
	text.Truncated = text.Truncated || row.LogTruncated
	locale := localize.FromRequest(c.Request)
	text.Content = locale.ReadLog(text.Content)
	response.OK(c, gin.H{"text": text, "run": task.Summary(row, locale)})
}

func (m *Module) sites(c *gin.Context) {
	var rows []struct {
		ID           string `json:"id"`
		Name         string `json:"name"`
		LogDirectory string `json:"logDirectory"`
	}
	if err := m.db.Model(&store.Website{}).Select("id,name,log_directory").Order("name,id").Scan(&rows).Error; err != nil {
		response.Fail(c, response.Internal, "")
		return
	}
	for i := range rows {
		if rows[i].LogDirectory == "" {
			rows[i].LogDirectory = rows[i].ID
		}
		rows[i].LogDirectory = filepath.Join(pkgmgr.WebsiteLogRoot, rows[i].LogDirectory)
	}
	response.OK(c, rows)
}
