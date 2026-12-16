package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/gowsp/cloud189/pkg/app"
	"github.com/gowsp/cloud189/pkg/drive"
)

type request struct {
	Limits                          limits
	Tasks                           []transferSpec
	ID                              string
	Op, Family, Path, Local, Target string
	TargetFamily                    *string
	Selected                        []drive.Selection
	Pins                            []location
}
type item struct {
	ID       string
	Name     string
	Dir      bool
	Size     int64
	Modified string
}
type session struct {
	queue  *transferQueue
	store  vault
	client *app.Client
	emit   func(any)
}

func main() {
	os.Unsetenv("189_MODE")
	log.SetOutput(io.Discard)
	out := json.NewEncoder(os.Stdout)
	s := session{store: defaultVault(), emit: func(v any) { _ = out.Encode(v) }}
	serve(os.Stdin, s.run, s.emit)
}

// Read ahead so closing the desktop pipe cancels an in-flight QR poll or transfer.
func serve(in io.Reader, run func(context.Context, request) (any, error), emit func(any)) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	commands := make(chan string)
	go func() {
		defer close(commands)
		defer cancel()
		lines := bufio.NewScanner(in)
		lines.Buffer(make([]byte, 4096), 4<<20)
		for lines.Scan() {
			commands <- lines.Text()
		}
	}()
	for line := range commands {
		var r request
		if json.Unmarshal([]byte(line), &r) != nil {
			emit(map[string]string{"error": "请求格式错误"})
			continue
		}
		result, err := run(ctx, r)
		if err != nil {
			message := "云盘请求失败，请检查网络或重新登录"
			switch {
			case errors.Is(err, errFull):
				message = "传输记录最多 500 项，请清除已完成记录或分批添加"
			case errors.Is(err, errUnsafeTree):
				message = "目录包含链接、重名或 Windows 不支持的名称，未添加本批任务"
			case errors.Is(err, errQueue):
				message = "传输记录无法读取或保存，请检查磁盘和其他客户端窗口"
			case errors.Is(err, errRunning):
				message = "请先暂停正在传输的任务"
			case errors.Is(err, errDuplicate):
				message = "已有相同目标的未完成任务"
			case errors.Is(err, errPreview):
				message = "文件过大或格式不支持，请下载后打开"
			case errors.Is(err, errPins):
				message = "收藏未保存，请检查是否在其他窗口更改了登录状态或收藏，并重启客户端"
			case errors.Is(err, drive.ErrChanged):
				message = "文件已变化，请刷新后重新选择"
			case errors.Is(err, fs.ErrInvalid):
				message = "名称或目标目录无效，不能操作原目录或其子目录"
			case errors.Is(err, fs.ErrNotExist):
				message = "文件或文件夹不存在，请刷新"
			case errors.Is(err, errStorage):
				message = "无法保存登录状态，请检查本机存储权限后重新扫码"
			case r.Op == "logout":
				message = "未能清除本机登录状态，请重试"
			case r.Op == "restore":
				message = "无法读取本机登录状态，请重试或重新扫码"
			case errors.Is(err, fs.ErrExist):
				message = "已有同名文件，请换一个名称"
			case errors.Is(err, fs.ErrPermission):
				message = "没有文件访问权限"
			case errors.Is(err, io.ErrUnexpectedEOF):
				message = "传输大小不符，请重试"
			case r.Op == "login":
				message = "二维码已失效或登录服务不可用，请刷新"
			}
			emit(map[string]string{"error": message})
		} else {
			emit(map[string]any{"result": result})
		}
	}
}

func (s *session) run(parent context.Context, r request) (any, error) {
	timeout := 45 * time.Second
	if r.Op == "login" {
		s.store.pins = nil
		s.store.queueID = ""
		timeout = 2 * time.Minute
	}
	if r.Op == "upload" || r.Op == "download" {
		timeout = 6 * time.Hour
	}
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	switch r.Op {
	case "restore":
		c, err := s.store.load()
		if errors.Is(err, fs.ErrNotExist) {
			s.client = nil
			return false, nil
		}
		if err != nil {
			return nil, err
		}
		s.attach(c)
		return true, nil
	case "logout":
		if s.queue == nil && s.client != nil {
			if _, err := s.transfers(parent, request{Op: "jobs"}); err != nil {
				return nil, err
			}
		}
		if s.queue != nil {
			if err := s.queue.logout(); err != nil {
				return nil, err
			}
			s.queue = nil
		}
		if err := s.store.clear(); err != nil {
			return nil, err
		}
		s.client = nil
		return true, nil
	}
	if r.Op == "login" {
		s.client = nil
		c := app.New("", "")
		if err := c.LoginWithQR(ctx, func(url string) { s.emit(map[string]string{"qr": url}) }); err != nil {
			return nil, err
		}
		if err := s.store.save(c); err != nil {
			return nil, errStorage
		}
		s.attach(c)
		return true, nil
	}
	if s.client == nil {
		return nil, fs.ErrPermission
	}
	switch r.Op {
	case "openLocal", "revealLocal":
		if s.queue == nil {
			return nil, fs.ErrPermission
		}
		reveal := r.Op == "revealLocal"
		name, err := s.queue.localTarget(r.ID, reveal)
		if err != nil {
			return nil, err
		}
		return nil, openLocal(name, reveal)
	case "jobs", "enqueue", "pause", "resume", "discard", "clearDone", "restart", "pauseAll", "resumeAll", "limits", "setLimits", "keepBoth", "skip", "replace":
		return s.transfers(parent, r)
	}
	if r.Op == "pins" {
		return s.store.pins, nil
	}
	if r.Op == "savePins" {
		return nil, s.savePins(r.Pins)
	}
	if r.Op == "families" {
		return s.client.Families(ctx)
	}
	if !fs.ValidPath(r.Path) || strings.ContainsAny(r.Path, "\\\x00") {
		return nil, fs.ErrInvalid
	}
	d := s.client.Personal()
	if r.Family != "" {
		var err error
		d, err = s.client.Family(ctx, r.Family)
		if err != nil {
			return nil, err
		}
	}
	switch r.Op {
	case "space":
		return d.Space(ctx)
	case "image", "text", "thumb", "pdf":
		return s.preview(ctx, d, r)
	case "stream":
		if r.ID == "" {
			return nil, drive.ErrChanged
		}
		u, err := d.CheckedURL(ctx, r.Path, r.ID)
		if err != nil {
			return nil, err
		}
		if u == nil || u.Hostname() == "" || u.User != nil || (u.Scheme != "https" && u.Scheme != "http") {
			return nil, errPreview
		}
		return u.String(), nil
	case "copy", "move", "delete", "rename":
		target := d
		if r.Op == "copy" || r.Op == "move" {
			if r.TargetFamily == nil {
				return nil, fs.ErrInvalid
			}
			if *r.TargetFamily != r.Family {
				if r.Op == "move" || r.Family != "" && *r.TargetFamily != "" {
					return nil, fs.ErrInvalid
				}
				target = s.client.Personal()
				if *r.TargetFamily != "" {
					var err error
					target, err = s.client.Family(ctx, *r.TargetFamily)
					if err != nil {
						return nil, err
					}
				}
			}
		}
		return nil, d.ApplySelection(ctx, r.Op, r.Path, r.Selected, target, r.Target)
	case "list":
		entries, err := d.ReadDirContext(ctx, r.Path)
		if err != nil {
			return nil, err
		}
		items := make([]item, 0, len(entries))
		for _, e := range entries {
			info, err := e.Info()
			if err != nil {
				return nil, err
			}
			if !validLeaf(e.Name()) {
				return nil, fs.ErrInvalid
			}
			entry, ok := e.(drive.Entry)
			if !ok {
				return nil, fs.ErrInvalid
			}
			items = append(items, item{entry.ID(), e.Name(), e.IsDir(), info.Size(), info.ModTime().Local().Format("2006-01-02 15:04")})
		}
		return items, nil
	case "mkdir":
		return nil, d.Mkdir(ctx, r.Path, 0755)
	case "upload":
		name := filepath.Base(r.Local)
		if !validLeaf(name) {
			return nil, fs.ErrInvalid
		}
		target := path.Join(r.Path, name)
		if _, err := d.StatContext(ctx, target); err == nil {
			return nil, fs.ErrExist
		} else if !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
		info, err := os.Stat(r.Local)
		if err != nil {
			return nil, err
		}
		entry, err := d.PutFile(ctx, target, r.Local, drive.PutOptions{})
		if err != nil {
			return nil, err
		}
		if entry.Size() != info.Size() {
			return nil, io.ErrUnexpectedEOF
		}
		return true, nil
	case "download":
		return nil, save(r.Local, func(w io.Writer) (int64, error) {
			e, err := d.Download(ctx, r.Path, w)
			if err != nil {
				return 0, err
			}
			return e.Size(), nil
		})
	}
	return nil, fs.ErrInvalid
}

func validLeaf(name string) bool {
	return name != "." && fs.ValidPath(name) && !strings.ContainsAny(name, "/\\\x00")
}

func save(dest string, write func(io.Writer) (int64, error)) error {
	if _, err := os.Lstat(dest); err == nil {
		return fs.ErrExist
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(dest), ".wing-*.part")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	size, err := write(tmp)
	if err != nil {
		return err
	}
	info, err := tmp.Stat()
	if err != nil {
		return err
	}
	if info.Size() != size {
		return io.ErrUnexpectedEOF
	}
	if err = tmp.Close(); err != nil {
		return err
	}
	return publish(tmp.Name(), dest)
}
