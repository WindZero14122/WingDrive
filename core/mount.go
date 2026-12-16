package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/gowsp/cloud189/pkg/app"
	"github.com/gowsp/cloud189/pkg/drive"
)

var errMount = errors.New("drive mapping unavailable")
var errMounted = errors.New("disconnect drive first")

type mountSource interface {
	folderSource
	OpenRange(context.Context, drive.Entry, int64) (io.ReadCloser, error)
}

type diskServer struct {
	host, prefix, root string
	source             func(context.Context) (mountSource, error)
}

type mountedDisk struct {
	Letter, Family, Path string
	remote               string
	server               *http.Server
}

func (m *mountedDisk) close() {
	if m == nil {
		return
	}
	m.server.Close()
	disconnectDisk(m.Letter, m.remote, true)
}

func (s *session) mount(ctx context.Context, r request) (*mountedDisk, error) {
	if s.disk != nil {
		return nil, errMounted
	}
	if len(r.ID) != 1 || r.ID[0] < 'D' || r.ID[0] > 'Z' || !fs.ValidPath(r.Path) || strings.ContainsAny(r.Path, "\\\x00") {
		return nil, fs.ErrInvalid
	}
	data, err := s.client.MarshalSession()
	if err != nil {
		return nil, err
	}
	handler := &diskServer{root: r.Path, source: func(ctx context.Context) (mountSource, error) {
		c, err := app.FromSession(data)
		if err != nil {
			return nil, err
		}
		c.OnRefresh(func() error { return nil })
		if r.Family != "" {
			return c.Family(ctx, r.Family)
		}
		return c.Personal(), nil
	}}
	d, err := handler.source(ctx)
	if err != nil {
		return nil, err
	}
	e, err := d.StatContext(ctx, r.Path)
	if err != nil {
		return nil, err
	}
	if !e.IsDir() {
		return nil, fs.ErrInvalid
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, errMount
	}
	var token [24]byte
	rand.Read(token[:])
	handler.host = listener.Addr().String()
	handler.prefix = "/" + hex.EncodeToString(token[:])
	m := &mountedDisk{Letter: r.ID, Family: r.Family, Path: r.Path, remote: `\\127.0.0.1@` + strconv.Itoa(listener.Addr().(*net.TCPAddr).Port) + `\DavWWWRoot\` + handler.prefix[1:], server: &http.Server{Handler: handler, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 20 * time.Second, IdleTimeout: 45 * time.Second, MaxHeaderBytes: 32 << 10}}
	go m.server.Serve(listener)
	if err = connectDisk(m.Letter, m.remote); err != nil {
		m.server.Close()
		return nil, errMount
	}
	s.disk = m
	return m, nil
}

func (h *diskServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Host != h.host || r.Header.Get("Origin") != "" || r.URL.RawQuery != "" {
		w.WriteHeader(403)
		return
	}
	w.Header().Set("DAV", "1")
	w.Header().Set("Allow", "OPTIONS, PROPFIND, GET, HEAD")
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if r.Method == "OPTIONS" {
		w.Header().Set("MS-Author-Via", "DAV")
		w.WriteHeader(200)
		return
	}
	if r.Method != "PROPFIND" && r.Method != "GET" && r.Method != "HEAD" {
		w.WriteHeader(405)
		return
	}
	if r.Method == "PROPFIND" && r.Header.Get("Depth") != "0" && r.Header.Get("Depth") != "1" {
		w.WriteHeader(403)
		return
	}
	if r.URL.Path == "/" && r.Method == "PROPFIND" {
		writeDAV(w, []davItem{{Href: "/", Name: "WingDrive", Dir: true}})
		return
	}
	p := strings.TrimSuffix(r.URL.Path, "/")
	if p != h.prefix && !strings.HasPrefix(p, h.prefix+"/") {
		w.WriteHeader(404)
		return
	}
	rel := strings.TrimPrefix(p, h.prefix)
	if rel != "" {
		for _, part := range strings.Split(rel[1:], "/") {
			if !safeComponent(part) {
				w.WriteHeader(404)
				return
			}
		}
	}
	target := path.Join(h.root, strings.TrimPrefix(rel, "/"))
	if target == "" {
		target = "."
	}
	ctx := r.Context()
	d, err := h.source(ctx)
	if err != nil {
		w.WriteHeader(503)
		return
	}
	e, err := d.StatContext(ctx, target)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			w.WriteHeader(404)
		} else {
			w.WriteHeader(502)
		}
		return
	}
	if r.Method == "PROPFIND" {
		items := []davItem{davInfo(p, e)}
		if rel == "" {
			items[0].Name = "WingDrive"
		}
		if e.IsDir() && r.Header.Get("Depth") == "1" {
			children, err := d.ReadDirContext(ctx, target)
			if err != nil {
				w.WriteHeader(502)
				return
			}
			for _, child := range children {
				obj, ok := child.(drive.Entry)
				if ok && safeComponent(child.Name()) {
					items = append(items, davInfo(p+"/"+child.Name(), obj))
				}
			}
		}
		writeDAV(w, items)
		return
	}
	if e.IsDir() {
		if r.Method == "HEAD" {
			w.WriteHeader(200)
		} else {
			w.WriteHeader(405)
		}
		return
	}
	if e.Size() < 0 {
		w.WriteHeader(502)
		return
	}
	w.Header().Set("ETag", davTag(e))
	typ := mime.TypeByExtension(path.Ext(target))
	if typ == "" {
		typ = "application/octet-stream"
	}
	w.Header().Set("Content-Type", typ)
	w.Header().Set("Content-Disposition", "attachment")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	stream := &remoteReader{ctx: ctx, src: d, entry: e}
	defer stream.close()
	http.ServeContent(w, r, e.Name(), e.ModTime(), stream)
}

// ServeContent seeks to the end to determine length. Only open the cloud
// response once a read actually starts, including for byte-range requests.
type remoteReader struct {
	ctx   context.Context
	src   mountSource
	entry drive.Entry
	pos   int64
	body  io.ReadCloser
}

func (s *remoteReader) close() {
	if s.body != nil {
		s.body.Close()
		s.body = nil
	}
}
func (s *remoteReader) Seek(offset int64, whence int) (int64, error) {
	switch whence {
	case io.SeekStart:
	case io.SeekCurrent:
		offset += s.pos
	case io.SeekEnd:
		offset += s.entry.Size()
	default:
		return 0, fs.ErrInvalid
	}
	if offset < 0 || offset > s.entry.Size() {
		return 0, fs.ErrInvalid
	}
	if offset != s.pos {
		s.close()
		s.pos = offset
	}
	return offset, nil
}
func (s *remoteReader) Read(p []byte) (int, error) {
	if s.pos >= s.entry.Size() {
		return 0, io.EOF
	}
	if s.body == nil {
		body, err := s.src.OpenRange(s.ctx, s.entry, s.pos)
		if err != nil {
			return 0, err
		}
		s.body = body
	}
	n, err := s.body.Read(p)
	s.pos += int64(n)
	return n, err
}

type davItem struct {
	Href, Name, Tag, Modified string
	Dir                       bool
	Size                      int64
}

func davTag(e drive.Entry) string {
	return fmt.Sprintf(`"%x"`, sha256.Sum256([]byte(fmt.Sprintf("%s:%d:%d:%s", e.ID(), e.Size(), e.ModTime().Unix(), contentMD5(e)))))
}
func davInfo(p string, e drive.Entry) davItem {
	if e.IsDir() {
		p += "/"
	}
	return davItem{Href: (&url.URL{Path: p}).EscapedPath(), Name: e.Name(), Dir: e.IsDir(), Size: e.Size(), Tag: davTag(e), Modified: e.ModTime().UTC().Format(http.TimeFormat)}
}
func writeDAV(w http.ResponseWriter, items []davItem) {
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(207)
	io.WriteString(w, xml.Header+`<D:multistatus xmlns:D="DAV:">`)
	for _, item := range items {
		io.WriteString(w, `<D:response><D:href>`)
		xml.EscapeText(w, []byte(item.Href))
		io.WriteString(w, `</D:href><D:propstat><D:prop><D:displayname>`)
		xml.EscapeText(w, []byte(item.Name))
		io.WriteString(w, `</D:displayname>`)
		if item.Dir {
			io.WriteString(w, `<D:resourcetype><D:collection/></D:resourcetype>`)
		} else {
			fmt.Fprintf(w, `<D:resourcetype/><D:getcontentlength>%d</D:getcontentlength>`, item.Size)
		}
		if item.Tag != "" {
			fmt.Fprintf(w, `<D:getetag>%s</D:getetag><D:getlastmodified>%s</D:getlastmodified>`, item.Tag, item.Modified)
		}
		io.WriteString(w, `</D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response>`)
	}
	io.WriteString(w, `</D:multistatus>`)
}
