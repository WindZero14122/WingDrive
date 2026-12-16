package main

import (
	"bytes"
	"os"
	"path/filepath"
	"syscall"
	"unsafe"
)

// Keep the native surface small: internal SQL only, with all values bound as blobs.
var sqliteDLL = syscall.NewLazyDLL(filepath.Join(os.Getenv("SystemRoot"), "System32", "winsqlite3.dll"))
var (
	sqlChanges  = sqliteDLL.NewProc("sqlite3_changes")
	sqlOpen     = sqliteDLL.NewProc("sqlite3_open_v2")
	sqlClose    = sqliteDLL.NewProc("sqlite3_close")
	sqlPrepare  = sqliteDLL.NewProc("sqlite3_prepare_v2")
	sqlBind     = sqliteDLL.NewProc("sqlite3_bind_blob")
	sqlStep     = sqliteDLL.NewProc("sqlite3_step")
	sqlColumn   = sqliteDLL.NewProc("sqlite3_column_blob")
	sqlBytes    = sqliteDLL.NewProc("sqlite3_column_bytes")
	sqlFinalize = sqliteDLL.NewProc("sqlite3_finalize")
	sqlReset    = sqliteDLL.NewProc("sqlite3_reset")
)

type queueDB uintptr
type queueStmt uintptr

func (db queueDB) changedOne() bool {
	if sqlChanges.Find() != nil {
		return false
	}
	n, _, _ := sqlChanges.Call(uintptr(db))
	return n == 1
}

func openQueueDB(file string) (queueDB, error) {
	if !filepath.IsAbs(sqliteDLL.Name) || !filepath.IsAbs(file) {
		return 0, errQueue
	}
	for _, fn := range []*syscall.LazyProc{sqlOpen, sqlClose, sqlPrepare, sqlBind, sqlStep, sqlColumn, sqlBytes, sqlFinalize, sqlReset} {
		if fn.Find() != nil {
			return 0, errQueue
		}
	}
	p, err := syscall.BytePtrFromString(file)
	if err != nil {
		return 0, errQueue
	}
	var db queueDB
	// Files are created separately with CreateTemp. Never recreate a missing queue.
	rc, _, _ := sqlOpen.Call(uintptr(unsafe.Pointer(p)), uintptr(unsafe.Pointer(&db)), 2, 0)
	if rc != 0 {
		if db != 0 {
			db.close()
		}
		return 0, errQueue
	}
	if db.exec("PRAGMA trusted_schema=OFF") != nil || db.exec("PRAGMA synchronous=FULL") != nil {
		db.close()
		return 0, errQueue
	}
	return db, nil
}
func (db queueDB) close() { sqlClose.Call(uintptr(db)) }
func (db queueDB) prepare(query string) (queueStmt, error) {
	p, err := syscall.BytePtrFromString(query)
	if err != nil {
		return 0, errQueue
	}
	var stmt queueStmt
	rc, _, _ := sqlPrepare.Call(uintptr(db), uintptr(unsafe.Pointer(p)), uintptr(len(query)), uintptr(unsafe.Pointer(&stmt)), 0)
	if rc != 0 || stmt == 0 {
		return 0, errQueue
	}
	return stmt, nil
}
func (s queueStmt) close() { sqlFinalize.Call(uintptr(s)) }
func (s queueStmt) run(args ...[]byte) error {
	defer sqlReset.Call(uintptr(s))
	for i, data := range args {
		if len(data) == 0 || len(data) > maxQueueRow {
			return errQueue
		}
		// SQLITE_TRANSIENT copies the input before the call returns.
		rc, _, _ := sqlBind.Call(uintptr(s), uintptr(i+1), uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)), ^uintptr(0))
		if rc != 0 {
			return errQueue
		}
	}
	if rc, _, _ := sqlStep.Call(uintptr(s)); rc != 101 {
		return errQueue
	}
	return nil
}
func (db queueDB) exec(query string, args ...[]byte) error {
	s, err := db.prepare(query)
	if err != nil {
		return err
	}
	defer s.close()
	return s.run(args...)
}

// sqlite3_column_blob owns the bytes only until the next step/reset/finalize.
func (s queueStmt) blob(col uintptr, limit int) ([]byte, error) {
	addr, _, _ := sqlColumn.Call(uintptr(s), col)
	n, _, _ := sqlBytes.Call(uintptr(s), col)
	if addr == 0 || n == 0 || n > uintptr(limit) {
		return nil, errQueue
	}
	ptr := *(*unsafe.Pointer)(unsafe.Pointer(&addr))
	return bytes.Clone(unsafe.Slice((*byte)(ptr), int(n))), nil
}
func (db queueDB) readRows() (map[string][]byte, error) {
	s, err := db.prepare("SELECT id, value FROM records")
	if err != nil {
		return nil, err
	}
	defer s.close()
	rows := map[string][]byte{}
	total := 0
	for {
		rc, _, _ := sqlStep.Call(uintptr(s))
		if rc == 101 {
			return rows, nil
		}
		if rc != 100 || len(rows) >= maxJobs+10 {
			return nil, errQueue
		}
		id, err := s.blob(0, 40)
		if err != nil || rows[string(id)] != nil {
			return nil, errQueue
		}
		data, err := s.blob(1, maxQueueRow)
		total += len(data)
		if err != nil || total > maxQueueBytes {
			return nil, errQueue
		}
		rows[string(id)] = data
	}
}
