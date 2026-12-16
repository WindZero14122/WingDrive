package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/gowsp/cloud189/pkg/app"
	"io/fs"
	"os"
	"path/filepath"
)

var errStorage = errors.New("session storage unavailable")

type vault struct {
	alias    string
	others   []accountRecord
	file     string
	previous []byte
	pins     []location
	queueID  string
}

type location struct{ Family, Path string }

var errPins = errors.New("cannot save favorites")

func (s *session) savePins(pins []location) error {
	if len(pins) > 256 {
		return fs.ErrInvalid
	}
	for _, p := range pins {
		if !fs.ValidPath(p.Path) || p.Path == "." {
			return fs.ErrInvalid
		}
	}
	v := &s.store
	current, err := os.ReadFile(v.file)
	if err != nil || !bytes.Equal(current, v.previous) {
		return errPins
	}
	old := v.pins
	v.pins = pins
	if v.save(s.client) != nil {
		v.pins = old
		return errPins
	}
	return nil
}

func defaultVault() vault {
	root, err := os.UserCacheDir()
	if err != nil || !filepath.IsAbs(root) {
		return vault{}
	}
	return vault{file: filepath.Join(root, "WingDrive", "session.v1.dpapi")}
}

func (s *session) attach(c *app.Client) {
	s.client = c
	c.OnRefresh(func() error {
		// Do not revive a session cleared or replaced by another running client.
		current, err := os.ReadFile(s.store.file)
		if errors.Is(err, fs.ErrNotExist) || err == nil && !bytes.Equal(current, s.store.previous) {
			return nil
		}
		if err != nil || s.store.save(c) != nil {
			return errStorage
		}
		return nil
	})
}

func (v *vault) load() (*app.Client, error) {
	if v.file == "" {
		return nil, errStorage
	}
	encrypted, err := os.ReadFile(v.file)
	if err != nil {
		return nil, err
	}
	data, err := cryptSession(encrypted, false)
	if err != nil {
		return nil, errStorage
	}
	defer clear(data)
	c, err := app.FromSession(data)
	if err != nil {
		return nil, errStorage
	}
	v.previous = encrypted
	var extra struct {
		WingDriveAlias    string
		WingDriveAccounts []accountRecord
		WingDrivePins     []location
		WingDriveQueue    string
	}
	if json.Unmarshal(data, &extra) != nil {
		return nil, errStorage
	}
	v.others = extra.WingDriveAccounts
	v.alias = extra.WingDriveAlias
	v.pins = extra.WingDrivePins
	v.queueID = extra.WingDriveQueue
	if !validToken(v.queueID) {
		v.queueID = fmt.Sprintf("%x", sha256.Sum256(encrypted))[:32]
	}
	if _, err := v.accounts(c); err != nil {
		return nil, err
	}
	return c, nil
}

func (v *vault) save(c *app.Client) error {
	if v.file == "" {
		return errStorage
	}
	data, err := c.MarshalSession()
	if err != nil {
		return err
	}
	defer clear(data)
	// Keep the original session JSON readable by earlier WingDrive builds.
	if len(v.pins) > 0 || v.queueID != "" || len(v.others) > 0 || v.alias != "" {
		var fields map[string]json.RawMessage
		if err = json.Unmarshal(data, &fields); err != nil {
			return err
		}
		fields["WingDrivePins"], err = json.Marshal(v.pins)
		if err != nil {
			return err
		}
		fields["WingDriveQueue"], _ = json.Marshal(v.queueID)
		if v.alias != "" {
			fields["WingDriveAlias"], _ = json.Marshal(v.alias)
		}
		if len(v.others) > 0 {
			fields["WingDriveAccounts"], err = json.Marshal(v.others)
			if err != nil {
				return errStorage
			}
		}
		data, err = json.Marshal(fields)
		if err != nil {
			return err
		}
		defer clear(data)
	}
	if len(data) > 900<<10 {
		return errStorage
	}
	encrypted, err := cryptSession(data, true)
	if err != nil {
		return err
	}
	if err = v.replace(encrypted); err != nil {
		return err
	}
	v.previous = encrypted
	if v.queueID == "" {
		v.queueID = fmt.Sprintf("%x", sha256.Sum256(encrypted))[:32]
	}
	return nil
}

func writeAtomic(file string, encrypted []byte) error {
	dir := filepath.Dir(file)
	var err error
	if err = os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".session-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err = tmp.Write(encrypted); err == nil {
		err = tmp.Sync()
	}
	closeErr := tmp.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if err = os.Rename(tmp.Name(), file); err != nil {
		return err
	}
	return nil
}

func (v *vault) replace(data []byte) error {
	if v.file == "" || os.MkdirAll(filepath.Dir(v.file), 0700) != nil {
		return errStorage
	}
	lock, err := queueLock(v.file + ".lock")
	if err != nil {
		return errStorage
	}
	defer lock.Close()
	current, err := os.ReadFile(v.file)
	if errors.Is(err, fs.ErrNotExist) {
		if v.previous != nil {
			return errStale
		}
	} else if err != nil {
		return errStorage
	} else if v.previous == nil || !bytes.Equal(current, v.previous) {
		return errStale
	}
	if data == nil {
		return os.Remove(v.file)
	}
	return writeAtomic(v.file, data)
}

func (v *vault) clear() error {
	if v.file == "" {
		return errStorage
	}
	err := v.replace(nil)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	v.previous = nil
	v.pins = nil
	v.queueID = ""
	v.others = nil
	v.alias = ""
	return nil
}
