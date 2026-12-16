package main

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
)

const maxQueueRow = 16 << 20
const maxQueueBytes = 128 << 20
const sqliteHeader = "SQLite format 3\x00"

type queueIndex struct {
	Version int
	Limits  limits
	Order   []string
	Digest  [32]byte
}
type rowStamp struct {
	hash [32]byte
	size int
}
type queueStore struct {
	index []byte
	aead  cipher.AEAD
	rows  map[string]rowStamp
}

func newStore(key []byte) (*queueStore, error) {
	defer clear(key)
	if len(key) != 32 {
		return nil, errQueue
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		return nil, err
	}
	return &queueStore{aead: aead, rows: map[string]rowStamp{}}, nil
}

func (q *transferQueue) readSnapshot() (queueSnapshot, bool, error) {
	var saved queueSnapshot
	f, err := os.Open(q.file)
	if errors.Is(err, os.ErrNotExist) {
		saved.Limits.Parallel = 3
		return saved, false, nil
	}
	if err != nil {
		return saved, false, errQueue
	}
	defer f.Close()
	var header [16]byte
	if _, err = io.ReadFull(f, header[:]); err != nil {
		return saved, false, errQueue
	}
	if string(header[:]) == sqliteHeader {
		var store *queueStore
		saved, store, err = readDatabase(q.file, filepath.Base(q.file))
		if err == nil {
			q.store = store
		}
		return saved, false, err
	}
	raw, err := io.ReadAll(io.LimitReader(f, 1<<20))
	if err != nil {
		return saved, false, errQueue
	}
	original := append(header[:], raw...)
	data, err := cryptSession(original, false)
	if err != nil {
		return saved, false, errQueue
	}
	defer clear(data)
	switch {
	case len(data) > 0 && data[0] == '{':
		err = json.Unmarshal(data, &saved)
	case len(data) > 0 && data[0] == '[':
		saved.Limits.Parallel = 3
		err = json.Unmarshal(data, &saved.Items)
	default:
		err = errQueue
	}
	if err == nil {
		q.legacyData = original
	}
	return saved, true, err
}

func readDatabase(file, owner string) (queueSnapshot, *queueStore, error) {
	var saved queueSnapshot
	db, err := openQueueDB(file)
	if err != nil {
		return saved, nil, err
	}
	defer db.close()
	rows, err := db.readRows()
	if err != nil {
		return saved, nil, err
	}
	key, err := cryptSession(rows["key"], false)
	if err != nil {
		return saved, nil, errQueue
	}
	store, err := newStore(key)
	if err != nil {
		return saved, nil, err
	}
	store.index = rows["index"]
	data, err := store.aead.Open(nil, nil, store.index, []byte(owner))
	if err != nil {
		return saved, nil, errQueue
	}
	defer clear(data)
	var index queueIndex
	if json.Unmarshal(data, &index) != nil || index.Version != 1 || len(index.Order)+2 != len(rows) {
		return saved, nil, errQueue
	}
	saved.Limits = index.Limits
	sum := sha256.New()
	for _, id := range index.Order {
		if len(id) != 33 || !validToken(id[1:]) || store.rows[id].size != 0 {
			return saved, nil, errQueue
		}
		raw, err := store.aead.Open(nil, nil, rows[id], []byte(id))
		if err != nil {
			return saved, nil, errQueue
		}
		stamp := rowStamp{sha256.Sum256(raw), len(rows[id])}
		store.rows[id] = stamp
		sum.Write(stamp.hash[:])
		switch id[0] {
		case 't':
			var t transfer
			err = json.Unmarshal(raw, &t)
			if t.Key != id[1:] {
				err = errQueue
			}
			saved.Items = append(saved.Items, &t)
		case 'b':
			var b backupRule
			err = json.Unmarshal(raw, &b)
			if b.ID != id[1:] {
				err = errQueue
			}
			saved.Backups = append(saved.Backups, &b)
		default:
			err = errQueue
		}
		clear(raw)
		if err != nil {
			return saved, nil, errQueue
		}
	}
	if !bytes.Equal(sum.Sum(nil), index.Digest[:]) {
		return saved, nil, errQueue
	}
	return saved, store, nil
}

func (q *transferQueue) writeSnapshot(saved queueSnapshot) error {
	owner := filepath.Base(q.file)
	if q.store != nil {
		return q.store.commit(q.file, owner, saved, nil)
	}
	// Build and verify the entire first database beside the old DPAPI file. The
	// original remains authoritative until the final same-directory rename.
	tmp, err := os.CreateTemp(filepath.Dir(q.file), ".wing-queue-*.db")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err = tmp.Close(); err != nil {
		return err
	}
	key := make([]byte, 32)
	rand.Read(key)
	wrapped, err := cryptSession(key, true)
	if err != nil {
		clear(key)
		return err
	}
	store, err := newStore(key)
	if err != nil {
		return err
	}
	if err = store.commit(tmp.Name(), owner, saved, wrapped); err != nil {
		return err
	}
	got, verified, err := readDatabase(tmp.Name(), owner)
	if err != nil {
		return err
	}
	want, err := json.Marshal(saved)
	if err != nil {
		return err
	}
	defer clear(want)
	actual, err := json.Marshal(got)
	if err != nil {
		return err
	}
	defer clear(actual)
	if !bytes.Equal(want, actual) {
		return errQueue
	}
	if q.legacyData != nil {
		current, readErr := os.ReadFile(q.file)
		if readErr != nil || !bytes.Equal(current, q.legacyData) {
			return errQueue
		}
		err = os.Rename(tmp.Name(), q.file)
	} else {
		err = publish(tmp.Name(), q.file)
	}
	if err != nil {
		return err
	}
	q.legacyData = nil
	q.store = verified
	return nil
}

func (store *queueStore) commit(file, owner string, saved queueSnapshot, wrapped []byte) error {
	db, err := openQueueDB(file)
	if err != nil {
		return err
	}
	defer db.close()
	if err = db.exec("BEGIN IMMEDIATE"); err != nil {
		return err
	}
	// Closing an uncommitted connection rolls back all changes, including deletes.
	if wrapped != nil {
		if db.exec("CREATE TABLE records (id BLOB PRIMARY KEY, value BLOB NOT NULL) WITHOUT ROWID") != nil || db.exec("INSERT INTO records VALUES (?,?)", []byte("key"), wrapped) != nil {
			return errQueue
		}
	} else {
		// Refuse a stale writer even if another process replaced the database file.
		if db.exec("DELETE FROM records WHERE id=? AND value=?", []byte("index"), store.index) != nil || !db.changedOne() {
			return errQueue
		}
	}
	put, err := db.prepare("INSERT OR REPLACE INTO records VALUES (?,?)")
	if err != nil {
		return err
	}
	defer put.close()
	next := make(map[string]rowStamp, len(saved.Items)+len(saved.Backups))
	index := queueIndex{Version: 1, Limits: saved.Limits}
	sum := sha256.New()
	total := 0
	add := func(id string, value any) error {
		if len(id) != 33 || !validToken(id[1:]) || next[id].size != 0 {
			return errQueue
		}
		raw, err := json.Marshal(value)
		if err != nil {
			return err
		}
		defer clear(raw)
		stamp := rowStamp{sha256.Sum256(raw), len(raw) + store.aead.Overhead()}
		total += stamp.size
		if total > maxQueueBytes-(1<<20) {
			return errQueue
		}
		if stamp != store.rows[id] {
			if err = put.run([]byte(id), store.aead.Seal(nil, nil, raw, []byte(id))); err != nil {
				return err
			}
		}
		next[id] = stamp
		index.Order = append(index.Order, id)
		sum.Write(stamp.hash[:])
		return nil
	}
	for _, t := range saved.Items {
		if err = add("t"+t.Key, t); err != nil {
			return err
		}
	}
	for _, b := range saved.Backups {
		if err = add("b"+b.ID, b); err != nil {
			return err
		}
	}
	for id := range store.rows {
		if next[id].size == 0 {
			if err = db.exec("DELETE FROM records WHERE id=?", []byte(id)); err != nil {
				return err
			}
		}
	}
	copy(index.Digest[:], sum.Sum(nil))
	raw, err := json.Marshal(index)
	if err != nil {
		return err
	}
	defer clear(raw)
	sealed := store.aead.Seal(nil, nil, raw, []byte(owner))
	if err = put.run([]byte("index"), sealed); err != nil {
		return err
	}
	if err = db.exec("COMMIT"); err != nil {
		return err
	}
	store.rows = next
	store.index = sealed
	return nil
}
