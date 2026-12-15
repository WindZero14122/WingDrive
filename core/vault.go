package main

import (
	"bytes"
	"errors"
	"github.com/gowsp/cloud189/pkg/app"
	"io/fs"
	"os"
	"path/filepath"
)

var errStorage = errors.New("session storage unavailable")

type vault struct {
	file     string
	previous []byte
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
	encrypted, err := cryptSession(data, true)
	if err != nil {
		return err
	}
	dir := filepath.Dir(v.file)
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
	if err = os.Rename(tmp.Name(), v.file); err != nil {
		return err
	}
	v.previous = encrypted
	return nil
}

func (v *vault) clear() error {
	if v.file == "" {
		return errStorage
	}
	err := os.Remove(v.file)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	v.previous = nil
	return nil
}
