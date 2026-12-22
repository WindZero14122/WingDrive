// Modified by WingDrive from gowsp/cloud189. See UPSTREAM.md and LICENSE.

package drive

import (
	"context"
	"io"
	"io/fs"
	"net/url"
)

type Entry interface {
	fs.FileInfo
	fs.DirEntry
	ID() string
	ParentID() string
}

type FileType uint8

const (
	All FileType = iota
	RegularFile
	Directory
)

type Space struct {
	MaxFileSize    uint64 `json:"maxFileSize,omitempty"`
	Nickname       string `json:"nickname,omitempty"`
	Available      uint64 `json:"available,omitempty"`
	Capacity       uint64 `json:"capacity,omitempty"`
	AvailableKnown bool   `json:"availableKnown,omitempty"`
	CapacityKnown  bool   `json:"capacityKnown,omitempty"`
}

type Usage struct {
	Files       uint64 `json:"files,omitempty"`
	Directories uint64 `json:"directories,omitempty"`
	Bytes       uint64 `json:"bytes,omitempty"`
}

type PutOptions struct {
	Overwrite bool
	Exclusive bool
	// ParentID binds an upload to an already observed canonical destination.
	// It does not replace the caller's fresh pre-commit guard.
	ParentID string
}

// ConflictPolicy controls duplicate-name resolution for copy and move.
type ConflictPolicy int

const (
	// ConflictError fails the operation when duplicates are detected.
	ConflictError ConflictPolicy = iota
	// ConflictSkip keeps the existing target file and skips the source.
	ConflictSkip
	// ConflictKeepBoth keeps both files; the incoming copy is auto-renamed.
	ConflictKeepBoth
	// ConflictOverwrite replaces the existing target file.
	ConflictOverwrite
)

type Digest struct {
	MD5      string
	SliceMD5 string
}

type Backend interface {
	Root() Entry
	Stat(context.Context, string) (Entry, error)
	List(context.Context, Entry, FileType) ([]Entry, error)
	Mkdir(context.Context, Entry, string) (Entry, error)
	Rename(context.Context, Entry, string) error
	Move(context.Context, Entry, ...Entry) error
	Copy(context.Context, Entry, ...Entry) error
	MoveWithOptions(context.Context, Entry, ConflictPolicy, ...Entry) error
	CopyWithOptions(context.Context, Entry, ConflictPolicy, ...Entry) error
	Remove(context.Context, ...Entry) error
	Space(context.Context) (Space, error)
	Usage(context.Context, Entry) (Usage, error)
	Open(context.Context, Entry, int64) (io.ReadCloser, error)
	DownloadURL(context.Context, Entry) (*url.URL, error)
	Put(context.Context, Entry, string, io.Reader, int64, PutOptions) error
	PutDigest(context.Context, Entry, string, int64, Digest, PutOptions) error
}
