package logview

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestReadRecentFiltersLast24Hours(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "app.log")

	now := time.Now()
	oldTs := now.Add(-48 * time.Hour).Format("2006/01/02 15:04:05")
	recentTs := now.Add(-2 * time.Hour).Format("2006/01/02 15:04:05")

	content := fmt.Sprintf("%s [error] old error line\n  old stack trace\n%s [error] recent error line\n  recent stack trace\n", oldTs, recentTs)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	got, err := ReadRecent(path, 24*time.Hour, DefaultRecentMaxBytes)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Truncated {
		t.Errorf("expected Truncated=true when old lines were filtered")
	}
	if strings.Contains(got.Content, "old error line") || strings.Contains(got.Content, "old stack trace") {
		t.Errorf("old lines should have been filtered out, got:\n%s", got.Content)
	}
	if !strings.Contains(got.Content, "recent error line") || !strings.Contains(got.Content, "recent stack trace") {
		t.Errorf("recent line and its continuation should be kept, got:\n%s", got.Content)
	}
}

func TestReadRecentKeepsUntimestampedLogs(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "plain.log")
	content := "line one without timestamp\nline two without timestamp\n"
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := ReadRecent(path, 24*time.Hour, DefaultRecentMaxBytes)
	if err != nil {
		t.Fatal(err)
	}
	if got.Content != content {
		t.Errorf("expected untimestamped log to remain intact, got %q", got.Content)
	}
}
