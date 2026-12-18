package task

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"os"
	"strconv"
	"strings"

	"ezpanel/internal/auth"
	"ezpanel/internal/eventstream"
	"ezpanel/internal/localize"
	"ezpanel/internal/logview"
	"ezpanel/internal/response"
	"ezpanel/internal/store"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func (m *Manager) subscribe(key string) (<-chan struct{}, func()) {
	ch := make(chan struct{}, 1)
	m.eventMu.Lock()
	if m.listeners == nil {
		m.listeners = make(map[string]map[chan struct{}]struct{})
	}
	if m.listeners[key] == nil {
		m.listeners[key] = make(map[chan struct{}]struct{})
	}
	m.listeners[key][ch] = struct{}{}
	m.eventMu.Unlock()
	return ch, func() {
		m.eventMu.Lock()
		delete(m.listeners[key], ch)
		if len(m.listeners[key]) == 0 {
			delete(m.listeners, key)
		}
		m.eventMu.Unlock()
	}
}

func (m *Manager) notify(key string) {
	m.eventMu.Lock()
	defer m.eventMu.Unlock()
	for ch := range m.listeners[key] {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

func (m *Manager) notifyModule(module string, runningDelta int) {
	m.eventMu.Lock()
	if state, tracked := m.moduleStates[module]; tracked {
		state.Revision = store.ID()
		state.Running += runningDelta
		m.moduleStates[module] = state
	}
	m.eventMu.Unlock()
	m.notify("module:" + module)
}

func (m *Manager) WatchCron(id string) (<-chan struct{}, func()) {
	return m.subscribe("cron:" + id)
}

func (m *Manager) NotifyCron(id string) {
	if id != "" {
		m.notify("cron:" + id)
	}
}

func (m *Manager) Done() <-chan struct{} { return m.ctx.Done() }

func (m *Manager) stream(c *gin.Context, service *auth.Service) {
	id := c.Param("taskId")
	locale := localize.FromRequest(c.Request)
	withLogs := c.Query("logs") != "false"
	key := "task:" + id
	if !withLogs {
		key = "status:" + id
	}
	changes, unsubscribe := m.subscribe(key)
	defer unsubscribe()

	ctx := c.Request.Context()
	row, ok := m.taskForRequest(c)
	if !ok {
		return
	}
	var offset int64
	if cursor := c.GetHeader("Last-Event-ID"); withLogs && cursor != "" {
		var err error
		offset, err = strconv.ParseInt(cursor, 10, 64)
		if err != nil || offset < 0 {
			response.FailEvent(c, response.Invalid, "api.invalid_log_position")
			return
		}
	}
	first := true
	eventstream.ServeModule(c, service, taskOrigin(row), m.Done(), changes, func(s eventstream.Stream) bool {
		initial := first
		first = false
		if !initial {
			if err := m.db.WithContext(ctx).First(&row, "id = ?", id).Error; err != nil {
				if errors.Is(err, gorm.ErrRecordNotFound) && row.CronJobID != nil {
					if archived, findErr := m.FindCronRun(*row.CronJobID, id); findErr == nil {
						row = archived
					} else {
						s.Send("stream-error", "", localize.New("api.failed_to_read_task_status"))
						return false
					}
				} else {
					s.Send("stream-error", "", localize.New("api.failed_to_read_task_status"))
					return false
				}
			}
		}
		data := view(row, locale)
		for {
			lines := []string{}
			more := false
			if withLogs {
				var err error
				lines, offset, more, err = readLogChunk(row, offset)
				if err != nil {
					s.Send("stream-error", "", localize.New("api.could_not_read_task_logs"))
					return false
				}
			}
			locale.LogRecords(lines)
			data["logs"], data["nextOffset"] = lines, offset
			if !more && row.Status != "running" {
				s.Send("done", strconv.FormatInt(offset, 10), data)
				return false
			}
			if initial || len(lines) != 0 || row.LogTruncated {
				if !s.Send("task", strconv.FormatInt(offset, 10), data) {
					return false
				}
			}
			initial = false
			if !more || ctx.Err() != nil {
				return true
			}
		}
	})
}

func logSection(row store.Task) (*os.File, *io.SectionReader, error) {
	f, err := logview.Open(row.LogPath, false)
	if err != nil {
		return nil, nil, err
	}
	info, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, nil, err
	}
	var start int64
	size := info.Size()
	if sharedLog(row) {
		base, err := logBase(f)
		if err != nil {
			f.Close()
			return nil, nil, localize.Error("error.shared_log_position_is_invalid")
		}
		if row.LogStart < base {
			f.Close()
			return nil, nil, ErrLogTrimmed
		}
		start = row.LogStart - base + int64(logHeaderSize)
		size = max(0, size-start)
		if row.LogSize != nil {
			size = min(size, *row.LogSize)
		}
	}
	return f, io.NewSectionReader(f, start, size), nil
}

func readLogChunk(row store.Task, offset int64) ([]string, int64, bool, error) {
	file, section, err := logSection(row)
	if err != nil {
		return nil, offset, false, err
	}
	defer file.Close()
	// 已发出的游标在行边界，旧游标或损坏的游标从该行开头续读。
	if offset <= section.Size() {
		var block [4096]byte
		for offset > 0 {
			start := max(0, offset-int64(len(block)))
			buf := block[:offset-start]
			if _, err := section.ReadAt(buf, start); err != nil {
				return nil, offset, false, err
			}
			if i := bytes.LastIndexByte(buf, '\n'); i >= 0 {
				offset = start + int64(i) + 1
				break
			}
			offset = start
		}
	}
	if _, err := section.Seek(offset, io.SeekStart); err != nil {
		return nil, offset, false, err
	}
	reader := bufio.NewReader(section)
	lines := []string{}
	start := offset
	for len(lines) < 200 && offset-start < 256<<10 {
		line, err := reader.ReadString('\n')
		if err == io.EOF {
			return lines, offset, false, nil
		}
		if err != nil {
			return nil, offset, false, err
		}
		lines = append(lines, strings.TrimSuffix(line, "\n"))
		offset += int64(len(line))
	}
	return lines, offset, offset < section.Size(), nil
}
