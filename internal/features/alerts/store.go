package alerts

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/margetrp-hub/tomodesk/internal/core/fsutil"
)

// Settings holds user-configurable alert thresholds. Persisted in alerts.json
// (see package doc for why it does not ride core/settings).
type Settings struct {
	Enabled               bool    `json:"enabled"`
	BalanceWarnUSD        float64 `json:"balanceWarnUsd"`        // below → warning (default 5)
	BalanceCriticalUSD    float64 `json:"balanceCriticalUsd"`    // below → critical (default 1)
	KeyExpiryWarnDays     int     `json:"keyExpiryWarnDays"`     // within → warning (default 7)
	KeyExpiryCriticalDays int     `json:"keyExpiryCriticalDays"` // within → critical (default 1)
	CooldownHours         int     `json:"cooldownHours"`         // dedupe window per rule+target (default 24)
	NotifyClientUpdate    bool    `json:"notifyClientUpdate"`
}

// DefaultSettings returns the shipped thresholds.
func DefaultSettings() Settings {
	return Settings{
		Enabled:               true,
		BalanceWarnUSD:        5,
		BalanceCriticalUSD:    1,
		KeyExpiryWarnDays:     7,
		KeyExpiryCriticalDays: 1,
		CooldownHours:         24,
		NotifyClientUpdate:    true,
	}
}

// Validate rejects nonsensical threshold combinations.
func (st Settings) Validate() error {
	switch {
	case st.BalanceWarnUSD < 0 || st.BalanceCriticalUSD < 0:
		return fmt.Errorf("余额阈值不能为负数")
	case st.BalanceCriticalUSD > st.BalanceWarnUSD:
		return fmt.Errorf("严重余额阈值不能高于警告阈值")
	case st.KeyExpiryWarnDays < 0 || st.KeyExpiryCriticalDays < 0:
		return fmt.Errorf("Key 过期天数阈值不能为负数")
	case st.KeyExpiryCriticalDays > st.KeyExpiryWarnDays:
		return fmt.Errorf("Key 过期严重天数不能高于警告天数")
	case st.CooldownHours < 0 || st.CooldownHours > 24*30:
		return fmt.Errorf("冷却期须在 0–720 小时之间")
	}
	return nil
}

// Notification is one notification-center entry.
type Notification struct {
	ID          string   `json:"id"`
	Rule        string   `json:"rule"`
	Severity    string   `json:"severity"` // warning | critical | info
	PlatformID  string   `json:"platformId,omitempty"`
	PlatformIDs []string `json:"platformIds,omitempty"` // all ends sharing the target wallet/key
	Title       string   `json:"title"`
	Body        string   `json:"body"`
	Action      string   `json:"action,omitempty"` // frontend route to open on click
	CreatedAt   int64    `json:"createdAt"`        // unix seconds
	ReadAt      *int64   `json:"readAt,omitempty"` // nil = unread
	DedupeKey   string   `json:"-"`                // internal cooldown identity
}

const maxStoredNotifications = 200

type storeState struct {
	Version       int              `json:"version"`
	Settings      Settings         `json:"settings"`
	Notifications []Notification   `json:"notifications"`
	LastFired     map[string]int64 `json:"lastFired,omitempty"` // dedupeKey → unix seconds
}

// storedNotification mirrors Notification but persists DedupeKey.
type storedNotification struct {
	Notification
	DedupeKey string `json:"dedupeKey,omitempty"`
}

func (st storeState) MarshalJSON() ([]byte, error) {
	type alias storeState
	notes := make([]storedNotification, 0, len(st.Notifications))
	for _, n := range st.Notifications {
		notes = append(notes, storedNotification{Notification: n, DedupeKey: n.DedupeKey})
	}
	return json.Marshal(struct {
		alias
		Notifications []storedNotification `json:"notifications"`
	}{alias: alias(st), Notifications: notes})
}

func (st *storeState) UnmarshalJSON(raw []byte) error {
	type alias storeState
	var doc struct {
		alias
		Notifications []storedNotification `json:"notifications"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return err
	}
	*st = storeState(doc.alias)
	st.Notifications = nil
	for _, n := range doc.Notifications {
		note := n.Notification
		note.DedupeKey = n.DedupeKey
		st.Notifications = append(st.Notifications, note)
	}
	return nil
}

// ensureLoadedLocked loads alerts.json once. A corrupt file is backed up
// aside (never silently destroyed) and defaults are used; the warning is
// surfaced via LoadWarning and in handler payloads.
func (s *Service) ensureLoadedLocked() {
	if s.loaded {
		return
	}
	s.loaded = true
	s.state = storeState{Version: 1, Settings: DefaultSettings(), LastFired: map[string]int64{}}
	raw, err := os.ReadFile(s.storePath())
	if err != nil {
		if !os.IsNotExist(err) {
			s.loadWarn = "读取 alerts.json 失败，已使用默认设置：" + err.Error()
		}
		return
	}
	var st storeState
	if err := json.Unmarshal(raw, &st); err != nil {
		backup := s.storePath() + ".corrupt"
		_ = os.Rename(s.storePath(), backup)
		s.loadWarn = "alerts.json 损坏，已备份为 " + filepath.Base(backup) + " 并使用默认设置"
		return
	}
	if st.LastFired == nil {
		st.LastFired = map[string]int64{}
	}
	if err := st.Settings.Validate(); err != nil {
		s.loadWarn = "alerts.json 中阈值无效，已恢复默认阈值：" + err.Error()
		st.Settings = DefaultSettings()
	}
	s.state = st
}

// LoadWarning returns a non-empty message when persisted state had to be
// recovered (corrupt file / invalid thresholds).
func (s *Service) LoadWarning() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureLoadedLocked()
	return s.loadWarn
}

func (s *Service) saveLocked() error {
	if len(s.state.Notifications) > maxStoredNotifications {
		s.state.Notifications = s.state.Notifications[len(s.state.Notifications)-maxStoredNotifications:]
	}
	raw, err := json.MarshalIndent(s.state, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.storePath()), 0o700); err != nil {
		return err
	}
	return fsutil.AtomicWriteFile(s.storePath(), append(raw, '\n'), 0o600)
}

// Settings returns the current thresholds.
func (s *Service) Settings() Settings {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureLoadedLocked()
	return s.state.Settings
}

// UpdateSettings validates and persists new thresholds.
func (s *Service) UpdateSettings(st Settings) (Settings, error) {
	if err := st.Validate(); err != nil {
		return Settings{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureLoadedLocked()
	s.state.Settings = st
	if err := s.saveLocked(); err != nil {
		return Settings{}, err
	}
	return st, nil
}

// Notifications returns notifications newest-first. limit<=0 means all stored.
func (s *Service) Notifications(limit int, unreadOnly bool) ([]Notification, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureLoadedLocked()
	unread := 0
	out := make([]Notification, 0, len(s.state.Notifications))
	for i := len(s.state.Notifications) - 1; i >= 0; i-- {
		n := s.state.Notifications[i]
		if n.ReadAt == nil {
			unread++
		} else if unreadOnly {
			continue
		}
		if limit <= 0 || len(out) < limit {
			out = append(out, n)
		}
	}
	return out, unread
}

// UnreadCount returns the current unread notification count.
func (s *Service) UnreadCount() int {
	_, unread := s.Notifications(0, false)
	return unread
}

// MarkRead marks one notification (by ID) or all read. Returns how many
// changed and whether the ID existed (always true for all=true).
func (s *Service) MarkRead(id string, all bool) (changed int, found bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureLoadedLocked()
	now := s.now().Unix()
	for i := range s.state.Notifications {
		n := &s.state.Notifications[i]
		if !all && n.ID != id {
			continue
		}
		found = true
		if n.ReadAt == nil {
			n.ReadAt = &now
			changed++
		}
		if !all {
			break
		}
	}
	if all {
		found = true
	}
	if changed > 0 {
		err = s.saveLocked()
	}
	return changed, found, err
}

func newNotificationID() string {
	var b [6]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("al-%d", len(b))
	}
	return "al-" + hex.EncodeToString(b[:])
}

// addNotificationsLocked appends candidates whose dedupe key is outside its
// cooldown window, records fire times, persists, and returns the ones added.
// Escalation is not suppressed: warning and critical are distinct rules, so
// a balance dropping through the critical line fires even inside the warning
// cooldown.
func (s *Service) addNotificationsLocked(candidates []Notification) ([]Notification, error) {
	s.ensureLoadedLocked()
	now := s.now().Unix()
	cooldown := int64(s.state.Settings.CooldownHours) * 3600
	var added []Notification
	for _, c := range candidates {
		if last, ok := s.state.LastFired[c.DedupeKey]; ok && cooldown > 0 && now-last < cooldown {
			continue
		}
		c.ID = newNotificationID()
		c.CreatedAt = now
		s.state.Notifications = append(s.state.Notifications, c)
		s.state.LastFired[c.DedupeKey] = now
		added = append(added, c)
	}
	if len(added) == 0 {
		return nil, nil
	}
	sort.SliceStable(s.state.Notifications, func(i, j int) bool {
		return s.state.Notifications[i].CreatedAt < s.state.Notifications[j].CreatedAt
	})
	if err := s.saveLocked(); err != nil {
		return added, err
	}
	return added, nil
}

func joinNames(names []string) string { return strings.Join(names, "、") }
