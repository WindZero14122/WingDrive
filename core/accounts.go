package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/gowsp/cloud189/pkg/app"
)

var errStale = errors.New("account store changed")
var errIdentity = errors.New("account cannot be identified")
var errAccountLimit = errors.New("account limit")
var errCleanup = errors.New("account switched but local history cleanup failed")

// The inactive records live inside the same atomic DPAPI envelope as the active login.
type accountRecord struct {
	Alias   string
	Session json.RawMessage
	Pins    []location
	Queue   string
}

type accountView struct {
	Alias     string
	ID, Label string
	Current   bool
}

func identity(data []byte) string {
	var value struct{ LoginName string }
	if json.Unmarshal(data, &value) != nil || strings.Contains(value.LoginName, "*") {
		return ""
	}
	return strings.ToLower(strings.TrimSpace(value.LoginName))
}

func masked(name string) string {
	r := []rune(name)
	if len(r) < 7 {
		return "云盘账号"
	}
	return string(r[:3]) + "****" + string(r[len(r)-4:])
}

// Some accounts expose their phone number or email as the default nickname.
func safeNickname(name string) bool {
	if strings.Contains(name, "@") || utf8.RuneCountInString(name) > 32 {
		return false
	}
	digits := 0
	for _, r := range name {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return false
		}
		if unicode.IsDigit(r) {
			digits++
		}
	}
	return digits < 7
}

func (v *vault) accounts(client *app.Client) ([]accountView, error) {
	data, err := client.MarshalSession()
	if err != nil {
		return nil, errStorage
	}
	defer clear(data)
	name := identity(data)
	views := []accountView{{v.alias, v.queueID, masked(name), true}}
	seen := map[string]bool{name: true}
	ids := map[string]bool{v.queueID: true}
	for _, other := range v.others {
		key := identity(other.Session)
		if _, err := app.FromSession(other.Session); err != nil || key == "" || name == "" || seen[key] || !validToken(other.Queue) || ids[other.Queue] {
			return nil, errStorage
		}
		seen[key] = true
		ids[other.Queue] = true
		views = append(views, accountView{other.Alias, other.Queue, masked(key), false})
	}
	return views, nil
}

func (s *session) setAlias(id, label string) ([]accountView, error) {
	label = strings.TrimSpace(label)
	if utf8.RuneCountInString(label) > 24 || strings.IndexFunc(label, unicode.IsControl) >= 0 {
		return nil, fs.ErrInvalid
	}
	next := s.store
	next.others = append([]accountRecord(nil), next.others...)
	found := id == next.queueID
	if found {
		next.alias = label
	}
	for i, other := range next.others {
		if other.Queue == id {
			next.others[i].Alias = label
			found = true
			break
		}
	}
	if !found {
		return nil, fs.ErrInvalid
	}
	if err := next.save(s.client); err != nil {
		return nil, err
	}
	s.store = next
	return next.accounts(s.client)
}

func (s *session) canLeave(parent context.Context, forget bool) error {
	if _, err := s.transfers(parent, request{Op: "jobs"}); err != nil {
		return err
	}
	q := s.queue
	q.mu.Lock()
	defer q.mu.Unlock()
	if forget && q.bulkErr != nil {
		return errBulkStorage
	}
	if q.bulk != nil {
		if err := q.bulk.canLeave(forget); err != nil {
			return err
		}
	}
	for _, job := range q.items {
		if !forget && q.bulkErr != nil && job.BulkID != "" && job.cancel == nil {
			continue
		}
		if job.cancel != nil || job.State == "running" || job.State == "queued" || job.State == "pausing" || forget && !job.finished() {
			return errRunning
		}
	}
	return nil
}

// A freshly scanned account can refresh an existing login without changing its queue.
func (s *session) activate(parent context.Context, id string, fresh *app.Client, forget bool) error {
	if err := s.canLeave(parent, forget); err != nil {
		return err
	}
	current, err := s.client.MarshalSession()
	if err != nil {
		return errStorage
	}
	if fresh != nil {
		data, err := fresh.MarshalSession()
		if err != nil {
			return errStorage
		}
		defer clear(data)
		name := identity(data)
		if name == "" || identity(current) == "" {
			return errIdentity
		}
		if name == identity(current) {
			if err := s.store.save(fresh); err != nil {
				return err
			}
			s.attach(fresh)
			return nil
		}
		for _, other := range s.store.others {
			if identity(other.Session) == name {
				id = other.Queue
				break
			}
		}
	}
	next := vault{file: s.store.file, previous: s.store.previous}
	client := fresh
	for _, other := range s.store.others {
		if other.Queue != id {
			next.others = append(next.others, other)
			continue
		}
		next.pins, next.queueID = other.Pins, other.Queue
		next.alias = other.Alias
		if client == nil {
			client, err = app.FromSession(other.Session)
			if err != nil {
				return errStorage
			}
		}
	}
	if client == nil {
		return fs.ErrInvalid
	}
	if next.queueID == "" {
		if len(next.others) >= 7 {
			return errAccountLimit
		}
		var key [16]byte
		rand.Read(key[:])
		next.queueID = hex.EncodeToString(key[:])
	}
	if !forget {
		next.others = append([]accountRecord{{s.store.alias, current, s.store.pins, s.store.queueID}}, next.others...)
	}
	if _, err := next.accounts(client); err != nil {
		return err
	}
	// Lock and read the target queue before committing the change of active account.
	candidate := session{store: next, client: client}
	if _, err = candidate.transfers(parent, request{Op: "jobs"}); err != nil {
		return err
	}
	if err = next.save(client); err != nil {
		if candidate.queue.bulk != nil {
			_ = candidate.queue.bulk.leave(false)
		}
		candidate.queue.lock.Close()
		return err
	}
	old := s.queue
	s.store = next
	s.queue = candidate.queue
	s.attach(client)
	if old.release(forget) != nil {
		return errCleanup
	}
	return nil
}
