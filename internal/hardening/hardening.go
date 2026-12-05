package hardening

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"ezpanel/internal/hardening/dirguard"
	"ezpanel/internal/localize"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

var errSnapshotLimit = localize.Error("error.monitoring_beyond_limits")

type RuleInput struct {
	Path       string `json:"path"`
	Category   string `json:"category"`
	Mode       string `json:"mode"`
	Enabled    bool   `json:"enabled"`
	Recursive  bool   `json:"recursive"`
	Permission string `json:"permission"`
	Remark     string `json:"remark"`
	Exclusions string `json:"exclusions"`
}
type Snapshot struct {
	Digest        string `json:"digest"`
	ContentDigest string `json:"contentDigest,omitempty"`
	Size          int64  `json:"size"`
	Permission    string `json:"permission"`
	UID           uint32 `json:"uid"`
	GID           uint32 `json:"gid"`
	Entries       int    `json:"entries"`
}
type Rule struct {
	RuleInput
	ID          string     `json:"id"`
	Directory   bool       `json:"directory"`
	Status      string     `json:"status"`
	Message     string     `json:"message"`
	Baseline    *Snapshot  `json:"baseline,omitempty"`
	Current     *Snapshot  `json:"current,omitempty"`
	CheckedAt   *time.Time `json:"checkedAt,omitempty"`
	PausedUntil *time.Time `json:"pausedUntil,omitempty"`
	AddedFlags  uint32     `json:"addedFlags,omitempty"`
	Identity    string     `json:"identity,omitempty"`
}
type Event struct {
	ID      string    `json:"id"`
	Time    time.Time `json:"time"`
	RuleID  string    `json:"ruleId"`
	Path    string    `json:"path"`
	Action  string    `json:"action"`
	Message string    `json:"message"`
}
type State struct {
	Enabled            bool       `json:"enabled"`
	Rules              []Rule     `json:"rules"`
	Events             []Event    `json:"events"`
	CheckedAt          *time.Time `json:"checkedAt,omitempty"`
	IntervalSeconds    int        `json:"intervalSeconds"`
	Supported          bool       `json:"supported"`
	Notice             string     `json:"notice"`
	DirectorySupported bool       `json:"directorySupported"`
	DirectoryNotice    string     `json:"directoryNotice"`
}
type Manager struct {
	mu        sync.Mutex
	path      string
	state     State
	published atomic.Pointer[State]
	flags     func(string, *uint32) (uint32, string, error)
	directory DirectoryBackend
}

func New(dataDir string) (*Manager, error) {
	m := &Manager{path: filepath.Join(dataDir, "hardening.json"), flags: fileFlags, directory: newDirectoryBackend(dataDir)}
	m.state = State{Rules: []Rule{}, Events: []Event{}, IntervalSeconds: 60, Supported: runtime.GOOS == "linux", Notice: localize.Encode(localize.New("hardening.checks_run_every_60_seconds_directory_monitoring"))}
	defaults := m.state
	fresh := false
	b, e := os.ReadFile(m.path)
	if e == nil {
		e = json.Unmarshal(b, &m.state)
	} else if os.IsNotExist(e) {
		e = nil
		fresh = true
		for _, v := range []struct{ p, c string }{{"/etc/passwd", "account"}, {"/etc/group", "account"}, {"/etc/shadow", "account"}, {"/etc/sudoers", "account"}, {"/etc/profile", "environment"}, {"/etc/ssh/sshd_config", "environment"}, {"/etc/systemd/system", "service"}, {"/etc/crontab", "schedule"}, {"/etc/cron.d", "schedule"}} {
			if _, err := os.Lstat(v.p); err == nil {
				m.state.Rules = append(m.state.Rules, Rule{ID: rand.Text(), RuleInput: RuleInput{Path: v.p, Category: v.c, Mode: "monitor", Enabled: true}, Status: "off"})
			}
		}
	}
	m.state.DirectorySupported, m.state.DirectoryNotice = m.directory.Supported()
	m.state.Supported = defaults.Supported
	m.state.IntervalSeconds = defaults.IntervalSeconds
	m.state.Notice = defaults.Notice
	if e == nil && fresh {
		e = m.save()
	}
	m.publishState()
	return m, e
}

// 读取上次完成的状态，扫描或更新内核策略期间继续使用这份快照。
func (m *Manager) State() State {
	if state := m.published.Load(); state != nil {
		return state.clone()
	}
	return State{}
}

func (s State) clone() State {
	s.Rules = slices.Clone(s.Rules)
	s.Events = slices.Clone(s.Events)
	s.CheckedAt = copyValue(s.CheckedAt)
	for i := range s.Rules {
		r := &s.Rules[i]
		r.Baseline = copyValue(r.Baseline)
		r.Current = copyValue(r.Current)
		r.CheckedAt = copyValue(r.CheckedAt)
		r.PausedUntil = copyValue(r.PausedUntil)
	}
	return s
}

func copyValue[T any](value *T) *T {
	if value == nil {
		return nil
	}
	copy := *value
	return &copy
}

func (m *Manager) publishState() {
	s := m.state.clone()
	m.published.Store(&s)
}

func (m *Manager) publishAndUnlock() {
	m.publishState()
	m.mu.Unlock()
}
func (m *Manager) save() error {
	if e := os.MkdirAll(filepath.Dir(m.path), 0700); e != nil {
		return e
	}
	b, e := json.MarshalIndent(m.state, "", "  ")
	if e != nil {
		return e
	}
	f, e := os.CreateTemp(filepath.Dir(m.path), ".hardening-")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	if _, e = f.Write(b); e != nil {
		f.Close()
		return e
	}
	if e = f.Sync(); e != nil {
		f.Close()
		return e
	}
	if e = f.Close(); e != nil {
		return e
	}
	return os.Rename(f.Name(), m.path)
}
func (m *Manager) event(r *Rule, a, msg string) {
	v := Event{ID: rand.Text(), Time: time.Now().UTC(), Action: a, Message: msg}
	if r != nil {
		v.RuleID = r.ID
		v.Path = r.Path
	}
	m.state.Events = append([]Event{v}, m.state.Events...)
	if len(m.state.Events) > 500 {
		m.state.Events = m.state.Events[:500]
	}
}
func (m *Manager) restore(r *Rule) error {
	if r.AddedFlags == 0 {
		return nil
	}
	flags, id, e := m.flags(r.Path, nil)
	if e != nil {
		return e
	}
	if id != r.Identity {
		return localize.Error("error.the_file_has_been_replaced_the_original")
	}
	if flags&r.AddedFlags == 0 {
		r.AddedFlags = 0
		r.Identity = ""
		return nil
	}
	v := flags &^ r.AddedFlags
	if _, _, e = m.flags(r.Path, &v); e != nil {
		return e
	}
	r.AddedFlags = 0
	r.Identity = ""
	return nil
}
func (m *Manager) apply(r *Rule) error {
	bit := uint32(0x10)
	if r.Mode == "append" {
		bit = 0x20
	}
	f, id, e := m.flags(r.Path, nil)
	if e != nil {
		return e
	}
	if r.AddedFlags != 0 && id != r.Identity {
		return localize.Error("error.protect_files_have_been_replaced_check_first")
	}
	if f&bit != 0 {
		return nil
	}
	previousFlags, previousIdentity := r.AddedFlags, r.Identity
	r.AddedFlags |= bit
	r.Identity = id
	// 先保存恢复依据，再改变内核属性，避免异常退出后无法解除。
	if e = m.save(); e != nil {
		r.AddedFlags, r.Identity = previousFlags, previousIdentity
		return e
	}
	v := f | bit
	if _, _, e = m.flags(r.Path, &v); e != nil {
		if flags, identity, readErr := m.flags(r.Path, nil); readErr == nil && identity == id && flags&bit == 0 {
			r.AddedFlags, r.Identity = previousFlags, previousIdentity
			if saveErr := m.save(); saveErr != nil {
				r.AddedFlags, r.Identity = previousFlags|bit, id
				return errors.Join(e, saveErr)
			}
		}
	}
	return e
}
func (m *Manager) SetEnabled(enabled bool) error {
	m.mu.Lock()
	defer m.publishAndUnlock()
	if enabled {
		m.state.Enabled = true
		m.event(nil, "enable", localize.Encode(localize.New("hardening.rendered_system")))
		return m.scan()
	}
	m.state.Enabled = false
	directoryErr := m.syncDirectories()
	var errs []error
	if directoryErr != nil {
		errs = append(errs, directoryErr)
	}
	for i := range m.state.Rules {
		r := &m.state.Rules[i]
		if e := m.restore(r); e != nil {
			r.Status = "error"
			r.Message = localize.StoreError(e)
			errs = append(errs, fmt.Errorf("%s: %w", r.Path, e))
		} else if r.Directory && r.Mode == "immutable" && directoryErr != nil {
			r.Status = "error"
			r.Message = localize.StoreError(directoryErr)
		} else {
			r.Status = "off"
			r.Message = localize.Encode(localize.New("hardening.the_total_switch_is_off"))
			r.PausedUntil = nil
		}
	}
	m.state.Enabled = false
	m.event(nil, "disable", localize.Encode(localize.New("hardening.closed_monitoring_and_attempted_release_of_protections")))
	return errors.Join(append(errs, m.save())...)
}
func (m *Manager) Recover() error { return m.SetEnabled(false) }
func (m *Manager) SaveRule(id string, in RuleInput) (Rule, error) {
	m.mu.Lock()
	defer m.publishAndUnlock()
	if !filepath.IsAbs(in.Path) || strings.ContainsAny(in.Path, "\x00\n\r") {
		return Rule{}, localize.Error("error.please_fill_in_a_valid_absolute_path")
	}
	in.Path = filepath.Clean(in.Path)
	if !strings.Contains("|service|environment|account|critical|schedule|", "|"+in.Category+"|") || in.Category == "" {
		return Rule{}, localize.Error("error.the_rule_classification_is_invalid")
	}
	if in.Mode != "monitor" && in.Mode != "immutable" && in.Mode != "append" {
		return Rule{}, localize.Error("error.protection_mode_is_invalid")
	}
	if in.Permission != "" {
		v, e := strconv.ParseUint(in.Permission, 8, 32)
		if e != nil || v > 07777 {
			return Rule{}, localize.Error("error.permissions_must_be_valid_octal_privileges")
		}
		in.Permission = fmt.Sprintf("%04o", v)
	}
	index := -1
	for i, r := range m.state.Rules {
		if r.ID == id {
			index = i
		} else if r.Path == in.Path {
			return Rule{}, localize.Error("error.the_path_has_protection_rules")
		}
	}
	fi, e := os.Lstat(in.Path)
	if e != nil && !(os.IsNotExist(e) && index >= 0 && m.state.Rules[index].Path == in.Path && (!in.Enabled || in.Mode == "monitor")) {
		return Rule{}, e
	}
	if fi != nil && fi.Mode()&os.ModeSymlink != 0 {
		return Rule{}, localize.Error("error.please_fill_in_the_true_path_and")
	}
	if fi != nil && !fi.IsDir() && !fi.Mode().IsRegular() {
		return Rule{}, localize.Error("error.only_normal_files_and_directories_are_supported")
	}
	patterns := exclusionPatterns(in.Exclusions)
	if err := dirguard.Validate(patterns); err != nil {
		return Rule{}, err
	}
	in.Exclusions = strings.Join(patterns, "\n")
	isDirectory := fi != nil && fi.IsDir()
	if fi == nil && index >= 0 {
		isDirectory = m.state.Rules[index].Directory
	}
	if !isDirectory && (in.Exclusions != "" || in.Recursive) {
		return Rule{}, localize.Error("error.exclude_mode_and_recursion_for_directory_only")
	}
	if isDirectory && in.Mode == "append" {
		return Rule{}, localize.Error("error.directory_does_not_support_only_adding_mode")
	}
	if isDirectory && in.Mode == "immutable" {
		in.Recursive = true
	}
	inside, _ := filepath.Rel(filepath.Dir(m.path), in.Path)
	ancestor, _ := filepath.Rel(in.Path, filepath.Dir(m.path))
	if in.Mode != "monitor" && (inside != ".." && !strings.HasPrefix(inside, ".."+string(os.PathSeparator)) || ancestor != ".." && !strings.HasPrefix(ancestor, ".."+string(os.PathSeparator))) {
		return Rule{}, localize.Error("error.cannot_protect_the_enhanced_status_directory_or")
	}

	previousRules := append([]Rule(nil), m.state.Rules...)
	r := Rule{ID: id, RuleInput: in, Directory: isDirectory, Status: "off"}
	changesDirectoryPolicy := r.Directory && r.Mode == "immutable"
	if id != "" {
		if index < 0 {
			return Rule{}, localize.Error("error.rules_do_not_exist")
		}
		old := &m.state.Rules[index]
		changesDirectoryPolicy = changesDirectoryPolicy || old.Directory && old.Mode == "immutable"
		if e = m.restore(old); e != nil {
			return Rule{}, e
		}
		previousRules[index] = *old
		if old.Path == in.Path && old.Recursive == in.Recursive && old.Exclusions == in.Exclusions {
			r.Baseline = old.Baseline
		}
	} else {
		r.ID = rand.Text()
		index = 0
		m.state.Rules = append([]Rule{r}, m.state.Rules...)
	}
	m.state.Rules[index] = r
	if m.state.Enabled {
		// 先确认目录策略，再扫描本次提交的规则，避免回退时丢失文件属性的恢复依据。
		directoryErr := m.syncDirectories()
		if directoryErr != nil && changesDirectoryPolicy {
			m.state.Rules = previousRules
			m.event(nil, "error", localize.Encode(localize.New("hardening.rule_saved_failed_original_rule_configuration_restored")))
			return Rule{}, errors.Join(directoryErr, m.scanRules(directoryErr))
		}
		m.event(&r, "save", localize.Encode(localize.New("hardening.saved_protection_rules")))
		e = m.scanRules(directoryErr)
	} else {
		m.event(&r, "save", localize.Encode(localize.New("hardening.saved_protection_rules")))
		e = m.save()
	}
	return m.state.Rules[index], e
}
func (m *Manager) DeleteRule(id string) error {
	m.mu.Lock()
	defer m.publishAndUnlock()
	for i := range m.state.Rules {
		r := &m.state.Rules[i]
		if r.ID != id {
			continue
		}
		if e := m.restore(r); e != nil {
			return e
		}
		previous := append([]Rule(nil), m.state.Rules...)
		removed := *r
		m.state.Rules = append(m.state.Rules[:i], m.state.Rules[i+1:]...)
		directoryErr := m.syncDirectories()
		if directoryErr != nil && removed.Directory && removed.Mode == "immutable" {
			m.state.Rules = previous
			m.event(&m.state.Rules[i], "error", localize.Encode(localize.New("hardening.remove_rule_failed_restoration_basis_retained")))
			return errors.Join(directoryErr, m.scanRules(directoryErr))
		}
		m.event(&removed, "delete", localize.Encode(localize.New("hardening.removed_rule_file_not_deleted")))
		return m.scanRules(directoryErr)
	}
	return localize.Error("error.rules_do_not_exist")
}
func (m *Manager) Action(id, action string, minutes int) error {
	m.mu.Lock()
	defer m.publishAndUnlock()
	for i := range m.state.Rules {
		r := &m.state.Rules[i]
		if r.ID != id {
			continue
		}
		switch action {
		case "baseline":
			s, e := snapshot(r.Path, r.Recursive, r.Exclusions)
			if e != nil {
				return e
			}
			r.Baseline = &s
		case "pause":
			if minutes < 1 || minutes > 1440 {
				return localize.Error("error.the_pause_should_be_1_to_1440")
			}
			if e := m.restore(r); e != nil {
				return e
			}
			until := time.Now().UTC().Add(time.Duration(minutes) * time.Minute)
			r.PausedUntil = &until
		case "resume":
			r.PausedUntil = nil
		default:
			return localize.Error("error.operation_invalid")
		}
		m.event(r, action, localize.Encode(localize.New("hardening.implemented_rule_operation")))
		return m.scan()
	}
	return localize.Error("error.rules_do_not_exist")
}
type snapResult struct {
	snap Snapshot
	err  error
}

func (m *Manager) Scan() error {
	m.mu.Lock()
	enabled := m.state.Enabled
	targets := make([]Rule, len(m.state.Rules))
	copy(targets, m.state.Rules)
	m.mu.Unlock()

	now := time.Now().UTC()
	results := make(map[string]snapResult, len(targets))
	for _, r := range targets {
		if (!enabled && r.AddedFlags != 0) ||
			(enabled && (!r.Enabled || (r.PausedUntil != nil && now.Before(*r.PausedUntil)))) {
			continue
		}
		s, e := snapshot(r.Path, r.Recursive, r.Exclusions)
		results[r.ID] = snapResult{snap: s, err: e}
	}

	m.mu.Lock()
	defer m.publishAndUnlock()
	directoryErr := m.syncDirectories()
	return errors.Join(directoryErr, m.scanRulesWithSnapshots(directoryErr, results))
}

func (m *Manager) scan() error {
	directoryErr := m.syncDirectories()
	return errors.Join(directoryErr, m.scanRules(directoryErr))
}

func (m *Manager) scanRules(directoryErr error) error {
	return m.scanRulesWithSnapshots(directoryErr, nil)
}

func (m *Manager) scanRulesWithSnapshots(directoryErr error, precomputed map[string]snapResult) error {
	now := time.Now().UTC()
	for i := range m.state.Rules {
		r := &m.state.Rules[i]
		before := r.Status
		previousMessage := r.Message
		previous := r.Current
		if directoryErr != nil && r.Directory && r.Mode == "immutable" {
			r.CheckedAt = &now
			r.Status = "error"
			if !m.state.DirectorySupported {
				r.Status = "unsupported"
			}
			r.Message = localize.StoreError(directoryErr)
			if before != r.Status || previousMessage != r.Message {
				m.event(r, "check", r.Message)
			}
			continue
		}
		if !m.state.Enabled && r.AddedFlags != 0 {
			r.Status = "error"
			if r.Message == "" {
				r.Message = localize.Encode(localize.New("hardening.there_are_still_undeposited_document_protections_please"))
			}
			continue
		}
		switch {
		case m.state.Enabled && !r.Enabled:
			r.Status = "disabled"
			r.Message = localize.Encode(localize.New("hardening.rule_closed"))
			continue
		case m.state.Enabled && r.PausedUntil != nil && now.Before(*r.PausedUntil):
			r.Status = "paused"
			r.Message = localize.Encode(localize.New("hardening.protection_has_been_temporarily_released"))
			continue
		}
		r.PausedUntil = nil
		r.CheckedAt = &now
		var s Snapshot
		var e error
		if cached, ok := precomputed[r.ID]; ok {
			s, e = cached.snap, cached.err
		} else {
			s, e = snapshot(r.Path, r.Recursive, r.Exclusions)
		}
		if e != nil {
			r.Status = "error"
			if os.IsNotExist(e) {
				r.Status = "missing"
			}
			r.Message = localize.StoreError(e)
		} else {
			r.Current = &s
			if r.Baseline == nil {
				r.Baseline = &s
			}
			r.Status = "monitoring"
			r.Message = localize.Encode(localize.New("hardening.matches_baseline"))
			changed := *r.Baseline != s
			if r.Mode == "append" && r.Baseline.ContentDigest != "" && s.Size >= r.Baseline.Size && r.Baseline.Permission == s.Permission && r.Baseline.UID == s.UID && r.Baseline.GID == s.GID {
				f, err := os.Open(r.Path)
				if err == nil {
					h := sha256.New()
					_, err = io.CopyN(h, f, r.Baseline.Size)
					f.Close()
					changed = err != nil || hex.EncodeToString(h.Sum(nil)) != r.Baseline.ContentDigest
				}
			}
			if changed || r.Permission != "" && r.Permission != s.Permission {
				r.Status = "changed"
				r.Message = localize.Encode(localize.New("hardening.content_permissions_ownership_or_directory_entries_differ"))
			}
			if !m.state.Enabled && r.Status != "changed" {
				r.Status = "off"
				r.Message = localize.Encode(localize.New("hardening.the_total_switch_has_been_closed_and"))
			}
		}
		if m.state.Enabled && r.Mode != "monitor" && (e == nil || errors.Is(e, errSnapshotLimit)) {
			var applyErr error
			if !r.Directory {
				applyErr = m.apply(r)
			}
			switch {
			case applyErr != nil:
				r.Status = "error"
				if !m.state.Supported {
					r.Status = "unsupported"
				}
				r.Message = localize.StoreError(applyErr)
			case e != nil:
				r.Status = "protected"
				r.Message = localize.Encode(localize.New("hardening.0", e))
			case r.Status != "changed":
				r.Status = "protected"
				r.Message = localize.Encode(localize.New("hardening.file_properties_protection_effective"))
				if r.Directory {
					r.Message = localize.Encode(localize.New("hardening.the_kernel_directory_protection_is_in_effect"))
				}
			}
		}
		if (before != r.Status || previousMessage != r.Message || previous != nil && r.Current != nil && *previous != *r.Current) &&
			(r.Status == "changed" || r.Status == "error" || r.Status == "missing" || r.Status == "unsupported" || e != nil && r.Status == "protected") {
			m.event(r, "check", r.Message)
		}
	}
	m.state.CheckedAt = &now
	return m.save()
}
func (m *Manager) isEnabled() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.state.Enabled
}

func (m *Manager) Start(ctx context.Context) {
	if m.isEnabled() {
		m.Scan()
	} else {
		m.mu.Lock()
		m.syncDirectories()
		m.mu.Unlock()
	}
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if m.isEnabled() {
				m.Scan()
			}
		}
	}
}
func snapshot(path string, recursive bool, exclusions ...string) (Snapshot, error) {
	var matcher *dirguard.Matcher
	if len(exclusions) > 0 && exclusions[0] != "" {
		var err error
		matcher, err = dirguard.Compile(exclusionPatterns(exclusions[0]))
		if err != nil {
			return Snapshot{}, err
		}
	}
	h := sha256.New()
	s := Snapshot{}
	total := int64(0)
	e := filepath.WalkDir(path, func(p string, d os.DirEntry, e error) error {
		if e != nil {
			return e
		}
		if p != path && matcher != nil {
			relative, err := filepath.Rel(path, p)
			if err != nil {
				return err
			}
			if matcher.Match(filepath.ToSlash(relative)) {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
		}
		fi, e := d.Info()
		if e != nil {
			return e
		}
		if p == path && fi.Mode()&os.ModeSymlink != 0 {
			return localize.Error("error.path_has_become_a_symbol_link")
		}
		uid, gid, _ := identity(fi)
		if p == path {
			s.Permission = fmt.Sprintf("%04o", fi.Mode().Perm()|specialMode(fi.Mode()))
			s.UID = uid
			s.GID = gid
		}
		s.Entries++
		if s.Entries > 10000 {
			return localize.Wrap("error.10_000_entries_please_narrow_the_directory", 0, errSnapshotLimit)
		}
		fmt.Fprintf(h, "%s|%v|%d|%d|", p, fi.Mode(), uid, gid)
		if fi.Mode()&os.ModeSymlink != 0 {
			target, err := os.Readlink(p)
			if err != nil {
				return err
			}
			fmt.Fprint(h, target)
		}
		if fi.Mode().IsRegular() {
			if fi.Size() > 32<<20 || total+fi.Size() > 64<<20 {
				return localize.Wrap("error.single_file_32_mib_total_64_mib", 0, errSnapshotLimit)
			}
			f, e := os.Open(p)
			if e != nil {
				return e
			}
			content := sha256.New()
			n, e := io.Copy(io.MultiWriter(h, content), io.LimitReader(f, 32<<20+1))
			if p == path {
				s.Size = n
				s.ContentDigest = hex.EncodeToString(content.Sum(nil))
			}
			f.Close()
			if e != nil {
				return e
			}
			total += n
		}
		if d.IsDir() && p != path && !recursive {
			return filepath.SkipDir
		}
		return nil
	})
	s.Digest = hex.EncodeToString(h.Sum(nil))
	return s, e
}
func specialMode(m os.FileMode) os.FileMode {
	var v os.FileMode
	if m&os.ModeSetuid != 0 {
		v |= 04000
	}
	if m&os.ModeSetgid != 0 {
		v |= 02000
	}
	if m&os.ModeSticky != 0 {
		v |= 01000
	}
	return v
}
