package mcp

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func (m *Module) mcpLogFilePath() string {
	dir := filepath.Join(m.cfg.Layout().LogDir(), "panel")
	if m.cfg.InstallDir == "" {
		dir = filepath.Join(os.TempDir(), "ezpanel-mcp-logs")
	}
	return filepath.Join(dir, "mcp_logs.jsonl")
}

func (m *Module) loadMCPLogsLocked() []MCPLog {
	if m.logLoaded {
		return m.logMem
	}
	m.logLoaded = true
	m.logMem = nil
	path := m.mcpLogFilePath()
	f, err := os.Open(path)
	if err == nil {
		defer f.Close()
		scanner := bufio.NewScanner(f)
		scanner.Buffer(make([]byte, 0, 64<<10), 1<<20)
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if line == "" {
				continue
			}
			var item MCPLog
			if json.Unmarshal([]byte(line), &item) == nil {
				if item.ID > m.logSeq {
					m.logSeq = item.ID
				}
				m.logMem = append(m.logMem, item)
			}
		}
	}
	if len(m.logMem) > maxMCPLogRows {
		m.logMem = m.logMem[len(m.logMem)-maxMCPLogRows:]
	}
	return m.logMem
}

func (m *Module) rewriteMCPLogsLocked(rows []MCPLog) error {
	path := m.mcpLogFilePath()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".mcp-logs-")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	_ = tmp.Chmod(0600)
	w := bufio.NewWriter(tmp)
	for _, item := range rows {
		raw, err := json.Marshal(item)
		if err != nil {
			continue
		}
		_, _ = w.Write(raw)
		_ = w.WriteByte('\n')
	}
	if err := w.Flush(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}

func (m *Module) appendMCPLog(entry MCPLog) {
	m.logMu.Lock()
	defer m.logMu.Unlock()
	m.loadMCPLogsLocked()
	m.logSeq++
	entry.ID = m.logSeq
	m.logMem = append(m.logMem, entry)

	path := m.mcpLogFilePath()
	if len(m.logMem) > maxMCPLogRows+200 {
		m.logMem = append([]MCPLog(nil), m.logMem[len(m.logMem)-maxMCPLogRows:]...)
		_ = m.rewriteMCPLogsLocked(m.logMem)
		return
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return
	}
	raw, err := json.Marshal(entry)
	if err != nil {
		return
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.Write(append(raw, '\n'))
}

func (m *Module) countMCPLogsSince(since time.Time) int64 {
	m.logMu.Lock()
	defer m.logMu.Unlock()
	rows := m.loadMCPLogsLocked()
	var count int64
	for i := len(rows) - 1; i >= 0; i-- {
		if rows[i].CreatedAt.Before(since) {
			break
		}
		count++
	}
	return count
}

func (m *Module) queryMCPLogs(credID string, offset, limit int) ([]MCPLog, int64) {
	m.logMu.Lock()
	defer m.logMu.Unlock()
	rows := m.loadMCPLogsLocked()
	var matched []MCPLog
	for i := len(rows) - 1; i >= 0; i-- {
		if credID != "" && rows[i].CredentialID != credID {
			continue
		}
		matched = append(matched, rows[i])
	}
	total := int64(len(matched))
	if offset >= len(matched) {
		return []MCPLog{}, total
	}
	end := min(offset+limit, len(matched))
	out := make([]MCPLog, end-offset)
	copy(out, matched[offset:end])
	return out, total
}

func (m *Module) clearMCPLogs() error {
	m.logMu.Lock()
	defer m.logMu.Unlock()
	m.logLoaded = true
	m.logMem = nil
	return m.rewriteMCPLogsLocked(nil)
}

func (m *Module) migrateLegacyMCPLogsTable() {
	if m.db == nil || !m.db.Migrator().HasTable("mcp_logs") {
		return
	}
	var legacy []MCPLog
	if err := m.db.Order("id DESC").Limit(maxMCPLogRows).Find(&legacy).Error; err != nil {
		return
	}
	for i, j := 0, len(legacy)-1; i < j; i, j = i+1, j-1 {
		legacy[i], legacy[j] = legacy[j], legacy[i]
	}
	if len(legacy) > 0 {
		m.logMu.Lock()
		existing := m.loadMCPLogsLocked()
		var writeErr error
		if len(existing) == 0 {
			for i := range legacy {
				m.logSeq++
				legacy[i].ID = m.logSeq
			}
			m.logMem = legacy
			writeErr = m.rewriteMCPLogsLocked(m.logMem)
		}
		m.logMu.Unlock()
		if writeErr != nil {
			return
		}
	}
	_ = m.db.Migrator().DropTable("mcp_logs")
}
