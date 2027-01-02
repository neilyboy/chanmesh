package main

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	_ "modernc.org/sqlite"
)

type Provider struct {
	PendingStreams   []Source `json:",omitempty"`
	PendingVersion   string   `json:",omitempty"`
	Draining         bool
	ID               string
	Name             string
	Kind             string
	URL              string
	Username         string
	Password         string
	EPG              string
	Enabled          bool
	MaxConnections   int
	Priority         int
	RefreshMinutes   int
	LastAttempt      time.Time
	SettingsSaved    time.Time
	AwaitingCatalog  bool
	LastSuccess      time.Time
	Next             time.Time
	Error            string
	Failures         int
	Expiry           int64
	Active           int
	AccountChecked   time.Time
	AccountMax       int
	AccountStatus    string
	AccountTrial     bool
	LastGuideAttempt time.Time
	LastGuideSuccess time.Time
	GuideFailures    int
	MetadataPause    time.Time
	PauseReason      string
	GuideError       string
	Streams          []Source
	Guide            map[string][]Programme
	GuideLogos       map[string]string
}

type Source struct {
	ID, Provider, Name, Group, TVG, URL, Logo, Language string
	ArchiveDays                                         int `json:",omitempty"`
}

type Programme struct {
	Start, Stop time.Time
	Title       string
	Language    string
	Subtitle    string `json:",omitempty"`
}

type EventWindow struct {
	Programme
	FromGuide   bool
	Inferred    bool
	LocalCutoff bool
}

func (w EventWindow) covers(now time.Time) bool {
	return !w.Start.IsZero() && !w.Start.After(now) && w.Stop.After(now)
}

func (c Channel) sameEvent(other Channel) bool {
	if c.Event == nil || other.Event == nil {
		return false
	}
	if len(c.EventWindows) == 0 || len(other.EventWindows) == 0 {
		return eventKey(*c.Event) == eventKey(*other.Event)
	}
	for id, window := range c.EventWindows {
		if update, ok := other.EventWindows[id]; ok && eventKey(window.Programme) == eventKey(update.Programme) {
			return true
		}
	}
	return false
}

type Channel struct {
	pilotClock     bool
	ID             int
	Name           string
	Categories     []string
	Sources        []Source
	Guide          []Programme
	Event          *Programme
	EventFromGuide bool
	EventWindows   map[string]EventWindow
	UntimedMatchup string
	IdleSlot       *IdleEventSlot
	Matches        map[string]string `json:",omitempty"`
	Placements     map[string]string `json:",omitempty"`
}

type IdleEventSlot struct {
	Number int
	Events []Programme
}

type Category struct {
	Key, Name, Override string
	Number, Order       int
	Hidden, Dynamic     bool
	FirstSeen, LastSeen time.Time
}

type Review struct {
	ID, Provider, Group, Reason string
	Count, English, NonEnglish  int
}

type Alert struct {
	Time time.Time
	Text string
}

type Device struct {
	Name, Username string
	Hash           [32]byte `json:"-"`
}

type Settings struct {
	PublicURL, NtfyURL, ZIP, Market string
	GuideDays                       int
	IncludeSpanish, SportsSubgroups bool
	Include247                      bool
}

type State struct {
	Journal                  []activityEntry `json:",omitempty"`
	stableCatalog            bool
	clockScope               string
	clockRows                []Channel
	clockView                bool
	Edition, PreviousEdition *guideEdition       `json:",omitempty"`
	EditionNumber            uint64              `json:",omitempty"`
	CanRevert                bool                `json:",omitempty"`
	GroupMembers             map[string][]string `json:",omitempty"`
	GroupReceipts            map[string]string   `json:",omitempty"`
	GroupRoutes              map[string]string   `json:",omitempty"`
	Discoveries              []discovery         `json:",omitempty"`
	GuideConflicts           []guideConflict     `json:",omitempty"`
	LiveRouting              string
	deviceState
	AdminPasswordHash         *[32]byte
	Providers                 map[string]*Provider
	Channels                  []Channel
	Categories                map[string]*Category
	Reviews                   []Review
	Rules                     map[string]string
	RuleLabels                map[string]string
	LineupRules               []lineupRule
	CategoryAliases           []categoryAlias
	CategoryAliasExclusions   map[string]bool `json:",omitempty"`
	SourceCategories          map[string]string
	ChannelCategories         map[int]string
	ChannelOrder              map[int]int
	HiddenChannels            map[int]bool
	HiddenIdleSources         map[string]bool
	Forced                    map[string]int
	Identities                map[string]int
	Settings                  Settings
	Alerts                    []Alert
	NextChannel, NextCategory int
	Revision                  uint64
	CatalogVersion            int
}

type deviceState struct {
	DeviceJournal       []activityEntry `json:",omitempty"`
	Devices             map[string][32]byte
	DeviceNames         map[string]string
	DeviceProfiles      map[string][]string
	DeviceAdult         map[string]bool
	DeviceHideIdleSlots map[string]bool
	DeviceVOD           map[string]vodProfile
	DevicePlayback      map[string]devicePlayback
	DeviceSubscriptions map[string]deviceSubscription
}

func newDeviceState() deviceState {
	return deviceState{
		Devices: map[string][32]byte{}, DeviceNames: map[string]string{}, DeviceProfiles: map[string][]string{},
		DeviceVOD: map[string]vodProfile{}, DeviceAdult: map[string]bool{}, DeviceHideIdleSlots: map[string]bool{},
		DevicePlayback: map[string]devicePlayback{}, DeviceSubscriptions: map[string]deviceSubscription{},
	}
}

func newState() *State {
	return &State{
		deviceState: newDeviceState(),
		Providers:   map[string]*Provider{}, Categories: map[string]*Category{}, Rules: map[string]string{}, RuleLabels: map[string]string{},
		Forced: map[string]int{}, Identities: map[string]int{},
		SourceCategories:  map[string]string{},
		ChannelCategories: map[int]string{},
		ChannelOrder:      map[int]int{},
		HiddenChannels:    map[int]bool{},
		HiddenIdleSources: map[string]bool{},
		Settings:          Settings{GuideDays: 3}, NextChannel: 1, NextCategory: 1,
	}
}

type Store struct {
	metadata sync.Mutex
	writer   sync.Mutex
	commit   sync.Mutex
	mu       sync.RWMutex
	db       *sql.DB
	box      cipher.AEAD
	// sessionKey signs admin sign-in cookies. It is derived from the store key,
	// so sessions survive a restart but never leave this installation.
	sessionKey [32]byte
	state      *State
	changed    chan struct{}
}

type adminState struct {
	PasswordHash *[32]byte
}

func openStore(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	keypath := filepath.Join(dir, "key")
	key, err := os.ReadFile(keypath)
	if errors.Is(err, os.ErrNotExist) {
		if _, dbErr := os.Stat(filepath.Join(dir, "chanmesh.db")); !errors.Is(dbErr, os.ErrNotExist) {
			return nil, errors.New("database exists but its encryption key is missing")
		}
		key = make([]byte, 32)
		if _, err = rand.Read(key); err != nil {
			return nil, err
		}
		f, e := os.OpenFile(keypath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if e != nil {
			return nil, e
		}
		_, err = f.Write(key)
		closeErr := f.Close()
		if err == nil {
			err = closeErr
		}
	}
	if err != nil {
		return nil, err
	}
	box, err := storeBox(key)
	if err != nil {
		return nil, err
	}
	s, err := openWritableStore(dir, box)
	if err != nil {
		return nil, err
	}
	m := hmac.New(sha256.New, key)
	m.Write([]byte("chanmesh admin session v1"))
	copy(s.sessionKey[:], m.Sum(nil))
	return s, nil
}

func storeBox(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func openWritableStore(dir string, box cipher.AEAD) (*Store, error) {
	db, err := sql.Open("sqlite", filepath.Join(dir, "chanmesh.db"))
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	s := &Store{db: db, box: box, state: newState(), changed: make(chan struct{})}
	err = s.load()
	if err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) load() error {
	if _, err := s.db.Exec("CREATE TABLE IF NOT EXISTS vod_cache (slot BLOB NOT NULL, page INTEGER NOT NULL, payload BLOB NOT NULL, PRIMARY KEY(slot,page))"); err != nil {
		return err
	}
	if _, err := s.db.Exec("PRAGMA journal_mode=WAL; CREATE TABLE IF NOT EXISTS state (id INTEGER PRIMARY KEY CHECK(id=1), payload BLOB NOT NULL); CREATE TABLE IF NOT EXISTS device_state (id INTEGER PRIMARY KEY CHECK(id=1), payload BLOB NOT NULL); CREATE TABLE IF NOT EXISTS admin_state (id INTEGER PRIMARY KEY CHECK(id=1), payload BLOB NOT NULL)"); err != nil {
		return err
	}
	if err := s.readPayload(s.db.QueryRow("SELECT payload FROM state WHERE id=1"), s.state); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	devices := newDeviceState()
	if err := s.readPayload(s.db.QueryRow("SELECT payload FROM device_state WHERE id=1"), &devices); err == nil {
		s.state.deviceState = devices
	} else if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	admin := adminState{}
	if err := s.readPayload(s.db.QueryRow("SELECT payload FROM admin_state WHERE id=1"), &admin); err == nil {
		if admin.PasswordHash != nil {
			s.state.AdminPasswordHash = admin.PasswordHash
		}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	for _, ch := range s.state.Channels {
		if ch.IdleSlot != nil && s.state.HiddenChannels[ch.ID] {
			s.state.setChannelHidden(ch, true)
		}
	}
	return nil
}

func (s *Store) readPayload(row *sql.Row, target any) error {
	var raw []byte
	if err := row.Scan(&raw); err != nil {
		return err
	}
	n := s.box.NonceSize()
	if len(raw) < n {
		return errors.New("invalid database payload")
	}
	value, err := s.box.Open(nil, raw[:n], raw[n:], nil)
	if err != nil {
		return err
	}
	return json.Unmarshal(value, target)
}

func (s *Store) encrypt(value any) ([]byte, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, s.box.NonceSize())
	if _, err = rand.Read(nonce); err != nil {
		return nil, err
	}
	return s.box.Seal(nonce, nonce, raw, nil), nil
}

func (s *Store) updateAdminPasswordHash(hash [32]byte, matchesCurrent func(*State) bool) error {
	s.writer.Lock()
	defer s.writer.Unlock()
	current, _ := s.snapshot()
	if !matchesCurrent(current) {
		return errors.New("current password is incorrect")
	}
	payload, err := s.encrypt(adminState{PasswordHash: &hash})
	if err != nil {
		return err
	}
	s.commit.Lock()
	defer s.commit.Unlock()
	if _, err := s.db.Exec("INSERT INTO admin_state VALUES(1,?) ON CONFLICT(id) DO UPDATE SET payload=excluded.payload", payload); err != nil {
		return err
	}
	s.mu.Lock()
	next := *s.state
	next.AdminPasswordHash = &hash
	s.state = &next
	close(s.changed)
	s.changed = make(chan struct{})
	s.mu.Unlock()
	return nil
}

func (s *State) copyForUpdate() *State {
	next := *s
	next.GroupMembers = maps.Clone(s.GroupMembers)
	next.GroupReceipts = maps.Clone(s.GroupReceipts)
	next.GroupRoutes = maps.Clone(s.GroupRoutes)
	// Published inventory and channel details are immutable; writers replace them.
	next.Providers = make(map[string]*Provider, len(s.Providers))
	for id, provider := range s.Providers {
		copy := *provider
		next.Providers[id] = &copy
	}
	next.Channels = slices.Clone(s.Channels)
	next.Categories = make(map[string]*Category, len(s.Categories))
	for key, category := range s.Categories {
		copy := *category
		next.Categories[key] = &copy
	}
	next.Reviews = slices.Clone(s.Reviews)
	next.Rules = maps.Clone(s.Rules)
	next.RuleLabels = maps.Clone(s.RuleLabels)
	next.LineupRules = slices.Clone(s.LineupRules)
	next.CategoryAliases = slices.Clone(s.CategoryAliases)
	next.CategoryAliasExclusions = maps.Clone(s.CategoryAliasExclusions)
	next.SourceCategories = maps.Clone(s.SourceCategories)
	next.ChannelCategories = maps.Clone(s.ChannelCategories)
	next.ChannelOrder = maps.Clone(s.ChannelOrder)
	next.HiddenChannels = maps.Clone(s.HiddenChannels)
	next.HiddenIdleSources = maps.Clone(s.HiddenIdleSources)
	next.Forced = maps.Clone(s.Forced)
	next.Identities = maps.Clone(s.Identities)
	next.Alerts = slices.Clone(s.Alerts)
	next.deviceState = s.deviceState.copyForUpdate()
	return &next
}

func (d deviceState) copyForUpdate() deviceState {
	next := deviceState{
		DeviceJournal: slices.Clone(d.DeviceJournal),
		Devices:       maps.Clone(d.Devices), DeviceNames: maps.Clone(d.DeviceNames), DeviceProfiles: maps.Clone(d.DeviceProfiles),
		DeviceAdult: maps.Clone(d.DeviceAdult), DeviceHideIdleSlots: maps.Clone(d.DeviceHideIdleSlots),
		DeviceVOD: maps.Clone(d.DeviceVOD), DevicePlayback: maps.Clone(d.DevicePlayback), DeviceSubscriptions: maps.Clone(d.DeviceSubscriptions),
	}
	for user, keys := range next.DeviceProfiles {
		next.DeviceProfiles[user] = slices.Clone(keys)
	}
	for user, profile := range next.DeviceVOD {
		profile.Hidden = slices.Clone(profile.Hidden)
		next.DeviceVOD[user] = profile
	}
	return next
}

func (s *Store) update(fn func(*State) error) error {
	s.writer.Lock()
	defer s.writer.Unlock()
	current, _ := s.snapshot()
	next := current.copyForUpdate()
	if err := fn(next); err != nil {
		return err
	}
	next.prepareClock(time.Now())
	next.Revision++
	payload, err := s.encrypt(next)
	if err != nil {
		return err
	}
	s.commit.Lock()
	defer s.commit.Unlock()
	latest, _ := s.snapshot()
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.Exec("INSERT INTO state VALUES(1,?) ON CONFLICT(id) DO UPDATE SET payload=excluded.payload", payload); err != nil {
		return err
	}
	for id, old := range current.Providers {
		if old == nil || old.Kind != "xtream" {
			continue
		}
		if p := next.Providers[id]; p == nil || !p.Enabled || p.Kind != "xtream" || vodAccount(p) != vodAccount(old) {
			if _, err = tx.Exec("DELETE FROM vod_cache WHERE slot=?", vodSlot(id)); err != nil {
				return err
			}
		}
	}
	if latest == current {
		if _, err = tx.Exec("DELETE FROM device_state"); err != nil {
			return err
		}
	} else {
		next.deviceState, next.Revision = latest.deviceState, latest.Revision+1
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	s.publish(next)
	return nil
}

func (s *Store) updateDevices(fn func(*State) error) error {
	s.commit.Lock()
	defer s.commit.Unlock()
	current, _ := s.snapshot()
	next := *current
	next.deviceState = newDeviceState()
	raw, err := json.Marshal(current.deviceState)
	if err != nil {
		return err
	}
	if err = json.Unmarshal(raw, &next.deviceState); err != nil {
		return err
	}
	if err = fn(&next); err != nil {
		return err
	}
	next.DeviceJournal = appendBounded(next.DeviceJournal, activityEntry{At: time.Now(), Kind: "Access", Text: "User or device configuration saved"}, 100)
	payload, err := s.encrypt(next.deviceState)
	if err != nil {
		return err
	}
	if _, err = s.db.Exec("INSERT INTO device_state VALUES(1,?) ON CONFLICT(id) DO UPDATE SET payload=excluded.payload", payload); err != nil {
		return err
	}
	next.Revision++
	s.publish(&next)
	return nil
}

func (s *Store) publish(next *State) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.state = next
	close(s.changed)
	s.changed = make(chan struct{})
}

func (s *Store) snapshot() (*State, <-chan struct{}) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.state, s.changed
}

func randomID(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

func (s *State) alert(now time.Time, msg string) {
	s.Alerts = append(s.Alerts, Alert{now, msg})
	if len(s.Alerts) > 100 {
		s.Alerts = s.Alerts[len(s.Alerts)-100:]
	}
}
