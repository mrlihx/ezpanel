package hardening

import (
	"time"

	"ezpanel/internal/localize"
)

type DirectoryPolicy struct {
	ID         string
	Path       string
	Exclusions []string
}
type DirectoryBackend interface {
	Supported() (bool, string)
	Sync([]DirectoryPolicy) error
}

// Close 释放本进程持有的保护句柄，保留内核已固定的策略。
func (m *Manager) Close() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if backend, ok := m.directory.(interface{ Close() error }); ok {
		return backend.Close()
	}
	return nil
}

func (m *Manager) SetDirectoryBackend(backend DirectoryBackend) error {
	m.mu.Lock()
	defer m.publishAndUnlock()
	m.directory = backend
	m.state.DirectorySupported, m.state.DirectoryNotice = backend.Supported()
	return m.syncDirectories()
}
func (m *Manager) syncDirectories() error {
	policies := []DirectoryPolicy{}
	if m.state.Enabled {
		for _, rule := range m.state.Rules {
			if !rule.Directory || rule.Mode != "immutable" || !rule.Enabled || rule.PausedUntil != nil && time.Now().Before(*rule.PausedUntil) {
				continue
			}
			policies = append(policies, DirectoryPolicy{ID: rule.ID, Path: rule.Path, Exclusions: exclusionPatterns(rule.Exclusions)})
		}
	}
	if err := m.directory.Sync(policies); err != nil {
		return localize.Wrap("error.synchronising_folder_failed", 0, err)
	}
	return nil
}
