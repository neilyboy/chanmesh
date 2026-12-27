package main

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

type deviceCredentials struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

type createDeviceForm struct {
	CopyAccessFrom                      string
	Name, Username, Password, RequestID string
	deviceSubscription
	MaxStreams, Months int
}

type deviceReceipt struct {
	fingerprint [32]byte
	credentials deviceCredentials
	expires     time.Time
}

type deviceReceipts struct {
	mu    sync.Mutex
	items map[string]deviceReceipt
}

func validateDevicePassword(password string) error {
	if password != "" && (utf8.RuneCountInString(password) < 8 || len(password) > 256) {
		return errors.New("Enter a password of at least 8 characters and at most 256 bytes, or leave it blank to generate one.")
	}
	return nil
}

func (a *App) createDevice(f createDeviceForm) (deviceCredentials, error) {
	f.Name = strings.TrimSpace(f.Name)
	if !deviceName.MatchString(f.Username) || f.Username == "admin" || f.Name == "" {
		return deviceCredentials{}, errors.New("enter a device label and a unique username (letters, digits, dash, underscore)")
	}
	if err := validateDevicePassword(f.Password); err != nil {
		return deviceCredentials{}, err
	}
	if len(f.RequestID) > 64 {
		return deviceCredentials{}, errors.New("invalid request ID")
	}
	if f.MaxStreams < 0 || f.MaxStreams > 100 {
		return deviceCredentials{}, errors.New("enter a stream limit between 0 and 100")
	}
	now := time.Now().UTC()
	if !validSubscriptionMonths(f.Months) || f.Months != 0 && f.Expiry != "" {
		return deviceCredentials{}, errors.New("choose a subscription preset or a custom expiry date")
	}
	if err := f.deviceSubscription.validate(); err != nil {
		return deviceCredentials{}, err
	}
	body, _ := json.Marshal(f)
	fingerprint := sha256.Sum256(body)
	if f.Start == "" {
		f.Start = now.Format(time.DateOnly)
	}
	if f.Months != 0 {
		f.Expiry = subscriptionExpiry(deviceDate(f.Start), f.Months)
	}
	if err := f.deviceSubscription.validate(); err != nil {
		return deviceCredentials{}, err
	}
	a.deviceReceipts.mu.Lock()
	defer a.deviceReceipts.mu.Unlock()
	for key, receipt := range a.deviceReceipts.items {
		if !now.Before(receipt.expires) {
			delete(a.deviceReceipts.items, key)
		}
	}
	if receipt, ok := a.deviceReceipts.items[f.RequestID]; ok {
		if receipt.fingerprint != fingerprint {
			return deviceCredentials{}, errors.New("request ID was already used for a different device submission")
		}
		s, _ := a.store.snapshot()
		if s.Devices[f.Username] == sha256.Sum256([]byte(receipt.credentials.Password)) {
			return receipt.credentials, nil
		}
		return deviceCredentials{}, errors.New("this device creation request has already completed")
	}
	pass := f.Password
	if pass == "" {
		pass = randomID(18)
	}
	err := a.store.updateDevices(func(s *State) error {
		if _, ok := s.Devices[f.Username]; ok {
			return errors.New("device username already exists")
		}
		if from := f.CopyAccessFrom; from != "" {
			if _, ok := s.Devices[from]; !ok {
				return errors.New("access template no longer exists")
			}
			s.DeviceProfiles[f.Username] = slices.Clone(s.DeviceProfiles[from])
			s.DeviceHideIdleSlots[f.Username] = s.DeviceHideIdleSlots[from]
			vod := s.DeviceVOD[from]
			vod.Hidden = slices.Clone(vod.Hidden)
			s.DeviceVOD[f.Username] = vod
		}
		s.Devices[f.Username] = sha256.Sum256([]byte(pass))
		s.DeviceNames[f.Username] = f.Name
		s.DeviceSubscriptions[f.Username] = f.deviceSubscription
		s.DevicePlayback[f.Username] = devicePlayback{MaxStreams: f.MaxStreams}
		return nil
	})
	if err != nil {
		return deviceCredentials{}, err
	}
	credentials := deviceCredentials{f.Username, pass}
	if f.RequestID != "" {
		if a.deviceReceipts.items == nil {
			a.deviceReceipts.items = make(map[string]deviceReceipt)
		}
		if len(a.deviceReceipts.items) >= 128 {
			for key := range a.deviceReceipts.items {
				delete(a.deviceReceipts.items, key)
				break
			}
		}
		const retryWindow = 2 * time.Minute
		expires := now.Add(retryWindow)
		a.deviceReceipts.items[f.RequestID] = deviceReceipt{fingerprint, credentials, expires}
		time.AfterFunc(retryWindow, func() {
			a.deviceReceipts.mu.Lock()
			defer a.deviceReceipts.mu.Unlock()
			if a.deviceReceipts.items[f.RequestID].expires.Equal(expires) {
				delete(a.deviceReceipts.items, f.RequestID)
			}
		})
	}
	return credentials, nil
}

func (a *App) changeDeviceSubscription(r *http.Request, w http.ResponseWriter, user, action string) (any, error) {
	var form struct {
		deviceSubscription
		Months   int
		Password string
	}
	if err := decode(w, r, &form); err != nil {
		return nil, err
	}
	var result any = map[string]bool{"ok": true}
	now := time.Now().UTC()
	blocked := false
	err := a.store.updateDevices(func(s *State) error {
		if _, ok := s.Devices[user]; !ok {
			return errors.New("unknown device")
		}
		sub := s.DeviceSubscriptions[user]
		switch action {
		case "subscription":
			if err := form.deviceSubscription.validate(); err != nil {
				return err
			}
			sub = form.deviceSubscription
		case "extend":
			if !validSubscriptionMonths(form.Months) || form.Months != 0 && form.Expiry != "" {
				return errors.New("choose a subscription preset or a custom expiry date")
			}
			sub.Expiry = form.Expiry
			if form.Months > 0 {
				base := now
				for _, value := range []string{s.DeviceSubscriptions[user].Expiry, sub.Start} {
					if date := deviceDate(value); date.After(base) {
						base = date
					}
				}
				sub.Expiry = subscriptionExpiry(base, form.Months)
			}
			if err := sub.validate(); err != nil {
				return err
			}
		case "reset-password":
			if err := validateDevicePassword(form.Password); err != nil {
				return err
			}
			if form.Password == "" {
				form.Password = randomID(18)
			}
			s.Devices[user] = sha256.Sum256([]byte(form.Password))
			result = deviceCredentials{user, form.Password}
		}
		s.DeviceSubscriptions[user] = sub
		blocked = sub.status(now) != "Active"
		return nil
	})
	if err == nil {
		if action == "reset-password" || blocked {
			a.kickDevice(user)
		} else {
			a.refreshDeviceExpiry(user)
		}
	}
	return result, err
}

type deviceSubscription struct {
	Start, Expiry string
	Suspended     bool
	Notes         string
}

func deviceDate(value string) time.Time {
	date, _ := time.Parse(time.DateOnly, value)
	return date
}

func (d deviceSubscription) ends() time.Time {
	if d.Expiry == "" {
		return time.Time{}
	}
	return deviceDate(d.Expiry).AddDate(0, 0, 1)
}

func (d deviceSubscription) status(now time.Time) string {
	switch {
	case d.Suspended:
		return "Suspended"
	case d.Expiry != "" && !now.Before(d.ends()):
		return "Expired"
	case now.Before(deviceDate(d.Start)):
		return "Pending"
	default:
		return "Active"
	}
}

func (d deviceSubscription) xtreamExpiry() any {
	if d.Expiry == "" {
		return nil
	}
	return strconv.FormatInt(d.ends().Unix(), 10)
}

func (d deviceSubscription) validate() error {
	if d.Start != "" && deviceDate(d.Start).IsZero() || d.Expiry != "" && deviceDate(d.Expiry).IsZero() ||
		d.Start != "" && d.Expiry != "" && d.Expiry < d.Start || len(d.Notes) > 4096 {
		return errors.New("enter valid subscription dates and up to 4096 bytes of notes")
	}
	return nil
}

func subscriptionExpiry(start time.Time, months int) string {
	target := time.Date(start.Year(), start.Month()+time.Month(months), 1, 0, 0, 0, 0, time.UTC)
	day := min(start.Day(), target.AddDate(0, 1, -1).Day())
	return target.AddDate(0, 0, day-1).Format(time.DateOnly)
}

func validSubscriptionMonths(months int) bool {
	switch months {
	case 0, 1, 3, 6, 12, 24:
		return true
	}
	return false
}
