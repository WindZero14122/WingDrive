package main

import (
	"crypto/cipher"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"syscall"
	"unsafe"
)

type bulkDB struct {
	db    queueDB
	aead  cipher.AEAD
	owner string
}

func bulkNumber(n int) []byte { return strconv.AppendInt(nil, int64(n), 10) }

func (db queueDB) selectBulk(query string, args [][]byte, row func(queueStmt) error) error {
	s, e := db.prepare(query)
	if e != nil {
		return e
	}
	defer s.close()
	for i, p := range args {
		if len(p) == 0 || len(p) > maxQueueRow {
			return errQueue
		}
		rc, _, _ := sqlBind.Call(uintptr(s), uintptr(i+1), uintptr(unsafe.Pointer(&p[0])), uintptr(len(p)), ^uintptr(0))
		if rc != 0 {
			return errQueue
		}
	}
	for {
		rc, _, _ := sqlStep.Call(uintptr(s))
		switch rc {
		case 101:
			return nil
		case 100:
			if e := row(s); e != nil {
				return e
			}
		default:
			return errQueue
		}
	}
}

func bulkFileSafe(file string) error {
	info, e := os.Lstat(file)
	if e != nil {
		return e
	}
	if !info.Mode().IsRegular() {
		return errQueue
	}
	ptr, e := syscall.UTF16PtrFromString(file)
	if e != nil {
		return errQueue
	}
	attr, e := syscall.GetFileAttributes(ptr)
	if e != nil || attr&syscall.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		return errQueue
	}
	return nil
}

func openBulkDB(file string, create bool) (*bulkDB, error) {
	owner := filepath.Base(file)
	if e := bulkFileSafe(file); e != nil {
		if !errors.Is(e, fs.ErrNotExist) || !create {
			return nil, e
		}
		if e = createBulkDB(file, owner); e != nil {
			return nil, e
		}
	}
	db, e := openQueueDB(file)
	if e != nil {
		return nil, e
	}
	ret := &bulkDB{db: db, owner: owner}
	var wrapped, proof []byte
	e = db.selectBulk("SELECT k,v FROM header", nil, func(s queueStmt) error {
		k, e := s.blob(0, 10)
		if e != nil {
			return e
		}
		v, e := s.blob(1, 1<<20)
		if e != nil {
			return e
		}
		switch string(k) {
		case "key":
			wrapped = v
		case "owner":
			proof = v
		default:
			return errQueue
		}
		return nil
	})
	if e == nil {
		var key []byte
		key, e = cryptSession(wrapped, false)
		if e == nil {
			var st *queueStore
			st, e = newStore(key)
			if e == nil {
				ret.aead = st.aead
			}
		}
	}
	if e == nil {
		var check string
		e = ret.read("owner", proof, &check)
		if e == nil && check != owner {
			e = errQueue
		}
	}
	if e == nil {
		// Also add this index to manifests created by earlier versions.
		e = db.exec("CREATE INDEX IF NOT EXISTS items_group_seq ON items(gid,seq)")
	}
	if e != nil {
		db.close()
		return nil, errQueue
	}
	return ret, nil
}

func createBulkDB(file, owner string) error {
	tmp, e := os.CreateTemp(filepath.Dir(file), ".wing-bulk-*.db")
	if e != nil {
		return e
	}
	name := tmp.Name()
	defer os.Remove(name)
	if e = tmp.Close(); e != nil {
		return e
	}
	key := make([]byte, 32)
	rand.Read(key)
	defer clear(key)
	wrapped, e := cryptSession(key, true)
	if e != nil {
		return e
	}
	store, e := newStore(key)
	if e != nil {
		return e
	}
	db, e := openQueueDB(name)
	if e != nil {
		return e
	}
	ret := &bulkDB{db: db, owner: owner, aead: store.aead}
	e = ret.tx(func() error {
		for _, sql := range []string{
			"CREATE TABLE header (k BLOB PRIMARY KEY,v BLOB NOT NULL) WITHOUT ROWID",
			"CREATE TABLE groups (id BLOB PRIMARY KEY,data BLOB NOT NULL) WITHOUT ROWID",
			"CREATE TABLE items (seq INTEGER PRIMARY KEY,gid BLOB NOT NULL,k BLOB NOT NULL,st BLOB NOT NULL,data BLOB NOT NULL,UNIQUE(gid,k))",
			"CREATE INDEX items_state_seq ON items(gid,st,seq)",
			"CREATE INDEX items_group_seq ON items(gid,seq)",
		} {
			if e := db.exec(sql); e != nil {
				return e
			}
		}
		if e := db.exec("INSERT INTO header VALUES (?,?)", []byte("key"), wrapped); e != nil {
			return e
		}
		proof, e := ret.seal("owner", owner)
		if e != nil {
			return e
		}
		return db.exec("INSERT INTO header VALUES (?,?)", []byte("owner"), proof)
	})
	db.close()
	if e != nil {
		return e
	}
	return publish(name, file)
}

func (b *bulkDB) tx(f func() error) error {
	if e := b.db.exec("BEGIN IMMEDIATE"); e != nil {
		return e
	}
	done := false
	defer func() {
		if !done {
			_ = b.db.exec("ROLLBACK")
		}
	}()
	if e := f(); e != nil {
		return e
	}
	if e := b.db.exec("COMMIT"); e != nil {
		return e
	}
	done = true
	return nil
}

func (b *bulkDB) seal(id string, data any) ([]byte, error) {
	raw, e := json.Marshal(data)
	if e != nil {
		return nil, e
	}
	defer clear(raw)
	return b.aead.Seal(nil, nil, raw, []byte(b.owner+":"+id)), nil
}

func (b *bulkDB) read(id string, data []byte, dest any) error {
	raw, e := b.aead.Open(nil, nil, data, []byte(b.owner+":"+id))
	if e != nil {
		return errQueue
	}
	defer clear(raw)
	if json.Unmarshal(raw, dest) != nil {
		return errQueue
	}
	return nil
}
