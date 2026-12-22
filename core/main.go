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
	Account, Key                      string
	StagedIdentity, ContentSha256     string
	Size                              int64
	ProofID                           string
	BackupScanDetails                 bool
	SourceOnly                        bool
	PreviewIdentity                   string
	Offset, Count                     int
	ItemID, Action, StateFilter       string
	Delta                             bool
	Cursor                            string
	TwoWay                            bool
	scan                              context.Context
	Page                              int
	ConfirmPurge                      bool
	Link, Password                    string
	Days                              int
	Limits                            limits
	Tasks                             []transferSpec
	ID                                string
	Op, Family, Path, Local, Target   string
	TargetFamily                      *string
	ExpectedAccount, ExpectedTargetID string
	Selected                          []drive.Selection
	Pins                              []location
}
type item struct {
	ID       string
	Name     string
	Dir      bool
	Size     int64
	Modified string
}
type session struct {
	update       *updatePlan
	disk         *mountedDisk
	bin          *app.RecyclePage
	pendingShare *app.SharePreview
	queue        *transferQueue
	store        vault
	client       *app.Client
	emit         func(any)
}

func main() {
	os.Unsetenv("189_MODE")
	log.SetOutput(io.Discard)
	out := json.NewEncoder(os.Stdout)
	s := session{store: defaultVault(), emit: func(v any) { _ = out.Encode(v) }}
	serve(os.Stdin, s.run, s.emit)
	s.disk.close()
}

// Read ahead so closing the desktop pipe cancels an in-flight QR poll or transfer.
func serve(in io.Reader, run func(context.Context, request) (any, error), emit func(any)) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	type command struct {
		line   string
		parent context.Context
	}
	commands := make(chan command)
	go func() {
		defer close(commands)
		defer cancel()
		lines := bufio.NewScanner(in)
		lines.Buffer(make([]byte, 4096), 4<<20)
		var stop context.CancelFunc
		defer func() {
			if stop != nil {
				stop()
			}
		}()
		for lines.Scan() {
			line := lines.Text()
			// The desktop uses a one-way control line while waiting for a QR response.
			if stop != nil {
				stop()
				stop = nil
			}
			if line == "!cancelPortal" || line == "!cancelScan" {
				continue
			}
			parent := ctx
			var header struct{ Op string }
			if json.Unmarshal(lines.Bytes(), &header) == nil && (header.Op == "authorizePortal" || header.Op == "addAccount" || header.Op == "saveUpdate" || header.Op == "checkUpdate") {
				auth, cancelAuth := context.WithCancel(ctx)
				parent, stop = auth, cancelAuth
			}
			commands <- command{line, parent}
		}
	}()
	for cmd := range commands {
		var r request
		if json.Unmarshal([]byte(cmd.line), &r) != nil {
			emit(map[string]string{"error": "请求格式错误"})
			continue
		}
		// Transfer workers must outlive the cancellable QR request.
		if r.Op == "addAccount" {
			r.scan = cmd.parent
			cmd.parent = ctx
		}
		result, err := run(cmd.parent, r)
		if err != nil {
			message := "云盘请求失败，请检查网络或重新登录"
			switch {
			case errors.Is(err, errManifest):
				message = "更新清单或签名无效，请核对发布来源"
			case errors.Is(err, errPackage):
				message = "更新包校验失败，未保存文件"
			case r.Op == "checkUpdate" || r.Op == "saveUpdate":
				message = "无法读取或保存更新，请检查来源、网络和目标文件夹"
				if errors.Is(err, fs.ErrExist) {
					message = "已有同名文件，请选择其他文件夹"
				}
			case errors.Is(err, errMount):
				message = "映射失败，请检查盘符、Windows WebClient 服务或已打开的文件"
			case errors.Is(err, errMounted):
				message = "请先断开已挂载的云盘"
			case errors.Is(err, errStale):
				message = "其他窗口已更改账号，请重新启动客户端"
			case errors.Is(err, errIdentity):
				message = "无法核对账号，已保留原登录状态"
			case errors.Is(err, errAccountLimit):
				message = "最多保存 8 个账号，请先退出一个账号"
			case errors.Is(err, app.ErrRecycle):
				message = "无法读取个人云回收站，请检查网络或重新进行网页授权"
			case errors.Is(err, app.ErrPortal):
				message = "网页授权未完成，请重新扫码"
			case errors.Is(err, app.ErrPortalIdentityUnavailable):
				message = "未取得完整账号信息，无法确认是同一账号。重复扫码通常无用，请直接在天翼云盘官网 cloud.189.cn 使用回收站或分享功能。"
			case errors.Is(err, app.ErrMismatch):
				message = "扫码账号与当前云盘账号不同，请用当前账号重新扫码。"
			case errors.Is(err, app.ErrShareCreate):
				message = "无法确认分享结果，请先在天翼云盘的我的分享中核对，避免重复创建"
			case errors.Is(err, app.ErrShareLarge):
				message = "分享超过 500 项，请分批转存"
			case errors.Is(err, app.ErrShare):
				message = "无法读取分享，请检查链接、访问码或重新授权"
			case errors.Is(err, errBackupRoot):
				message = "备份目录已变化、不可用或包含客户端数据，请重新选择本地文件夹"
			case errors.Is(err, errBackupRule):
				message = "规则无效、重复或与双向同步目录重叠，每个账号最多 8 个文件夹"
			case errors.Is(err, errFull):
				message = "传输记录最多 5000 项，请清除已完成记录或分批添加"
			case errors.Is(err, errUnsafeTree):
				message = "目录包含链接、重名或 Windows 不支持的名称，未添加本批任务"
			case errors.Is(err, errBulkUnverified):
				message = "无法确认同名文件是否仍是原对象，不会覆盖。请选择保留两份或跳过。"
			case errors.Is(err, errBulkStorage):
				message = "批量清单无法读取。普通传输仍可用；请保留清单和断点，不要删除后重试。"
			case errors.Is(err, errBulkSourcePreviewStale):
				message = "源文件夹已变化，请重新预览后再上传。"
			case errors.Is(err, errBulkSourceMode):
				message = "已有相同来源和目标的上传任务，但上传模式不同，请先处理原任务。"
			case errors.Is(err, errBulkLimit):
				message = "批量清单达到保存上限；请移除无需保留的批量记录。"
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
			case errors.Is(err, drive.ErrTransferUncertain):
				message = "未能确认操作结果。请刷新相关目录核对，不要直接重试。"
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
			case r.Op == "login" || r.Op == "addAccount":
				message = "二维码已失效或登录服务不可用，请刷新"
			}
			if code, msg := portalDiagnostic(r.Op, err); code != "" {
				emit(map[string]string{"error": msg, "errorCode": code})
			} else if r.Op == "enqueue" && errors.Is(err, errFull) {
				emit(map[string]string{"error": message, "errorCode": "queue_capacity"})
			} else if errors.Is(err, errBulkSourcePreviewStale) {
				emit(map[string]string{"error": message, "errorCode": "bulk_source_preview_stale"})
			} else if errors.Is(err, errBulkSourceMode) {
				emit(map[string]string{"error": message, "errorCode": "bulk_source_mode_conflict"})
			} else {
				emit(map[string]string{"error": message})
			}
		} else {
			emit(map[string]any{"result": result})
		}
	}
}

func (s *session) run(parent context.Context, r request) (any, error) {
	if s.disk != nil && (r.Op == "logout" || r.Op == "switchAccount" || r.Op == "addAccount" || r.Op == "restore" || r.Op == "login") {
		return nil, errMounted
	}
	if !isAndroidCompletionRPC(r.Op) && r.Op != "bulkSourcePreview" && r.Op != "restoreItem" && r.Op != "purgeItem" && r.Op != "jobs" && r.Op != "bulkList" && r.Op != "bulkDetail" {
		s.bin = nil
	}
	if !isAndroidCompletionRPC(r.Op) && r.Op != "bulkSourcePreview" && r.Op != "saveShare" && r.Op != "jobs" && r.Op != "bulkList" && r.Op != "bulkDetail" {
		s.pendingShare = nil
	}
	timeout := 45 * time.Second
	if r.Op == "bulkSourcePreview" {
		timeout = 3 * time.Minute
	}
	if r.Op == "saveUpdate" {
		timeout = 10 * time.Minute
	}
	if r.Op == "login" {
		if s.client != nil || s.queue != nil {
			return nil, fs.ErrPermission
		}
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
	case "uploadTiming":
		return currentUploadTimings(), nil
	case "updateInfo":
		return map[string]any{"Version": buildVersion, "Enabled": updateKey != "", "Online": updateURL != ""}, nil
	case "checkUpdate":
		s.update = nil
		plan, err := checkUpdate(ctx, r.Local, updateURL, updateKey, buildVersion, nil)
		if err != nil {
			return nil, err
		}
		if plan.Newer {
			s.update = plan
		}
		return plan, nil
	case "saveUpdate":
		if s.update == nil {
			return nil, errManifest
		}
		return s.update.save(ctx, r.ID, r.Local)
	case "restore":
		if s.queue != nil {
			return nil, fs.ErrPermission
		}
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
		if s.client == nil {
			return nil, fs.ErrPermission
		}
		if len(s.store.others) > 0 {
			if r.ID == "" {
				return nil, fs.ErrPermission
			}
			err := s.activate(parent, r.ID, nil, true)
			if errors.Is(err, errCleanup) {
				return "switchedCleanupFailed", nil
			}
			return "switched", err
		}
		if err := s.canLeave(parent, true); err != nil {
			return nil, err
		}
		if err := s.store.clear(); err != nil {
			return nil, err
		}
		err := s.queue.logout()
		s.queue = nil
		s.client = nil
		if err != nil {
			return "cleanupFailed", nil
		}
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
	case "bulkSourcePreview":
		return previewBulkSource(ctx, r.Local)
	case "letters":
		return freeLetters(), nil
	case "mount":
		return s.mount(ctx, r)
	case "unmount":
		if s.disk != nil {
			if err := disconnectDisk(s.disk.Letter, s.disk.remote, false); err != nil {
				return nil, err
			}
			s.disk.server.Close()
			s.disk = nil
		}
		return true, nil
	case "accounts":
		return s.store.accounts(s.client)
	case "accountAlias":
		return s.setAlias(r.ID, r.Target)
	case "switchAccount":
		return true, s.activate(parent, r.ID, nil, false)
	case "addAccount":
		if err := s.canLeave(parent, false); err != nil {
			return nil, err
		}
		if r.scan == nil {
			r.scan = parent
		}
		auth, stop := context.WithTimeout(r.scan, 2*time.Minute)
		defer stop()
		c := app.New("", "")
		if err := c.LoginWithQR(auth, func(url string) { s.emit(map[string]string{"qr": url}) }); err != nil {
			return nil, err
		}
		if err := auth.Err(); err != nil {
			return nil, err
		}
		return true, s.activate(parent, "", c, false)
	case "recycle", "restoreItem", "purgeItem":
		if r.Family != "" {
			return nil, fs.ErrPermission
		}
		if r.Op == "recycle" {
			result, err := s.client.Recycle(ctx, r.Page)
			if err != nil {
				return nil, err
			}
			s.bin = &result
			return result, nil
		}
		bin := s.bin
		s.bin = nil
		if bin == nil || r.Op == "purgeItem" && !r.ConfirmPurge {
			return nil, fs.ErrPermission
		}
		return nil, s.client.ChangeRecycled(ctx, *bin, r.ID, r.Op == "purgeItem")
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
	case "backups", "addBackup", "scanBackup", "pauseBackup", "resumeBackup", "removeBackup", "reverseSync",
		"androidUploadCompletionProof", "androidUploadCompletionAck", "jobs", "enqueue", "pause", "resume", "discard", "clearDone", "restart", "pauseAll", "resumeAll", "retryFailedUploads", "limits", "setLimits", "keepBoth", "skip", "replace", "bulkStart", "bulkSourceStart", "bulkList", "bulkDetail", "bulkPause", "bulkResume", "bulkItem", "bulkDiscard":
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
	switch r.Op {
	case "portalStatus", "authorizePortal", "share", "inspectShare", "saveShare":
		if r.Family != "" {
			return nil, fs.ErrPermission
		}
		switch r.Op {
		case "portalStatus":
			return s.client.HasPortal(), nil
		case "authorizePortal":
			auth, stop := context.WithTimeout(parent, 2*time.Minute)
			defer stop()
			return nil, s.client.AuthorizePortal(auth, func(url string) { s.emit(map[string]string{"qr": url}) })
		case "share":
			return s.client.CreatePrivateLink(ctx, r.Path, r.ID, r.Days)
		case "inspectShare":
			preview, err := s.client.InspectShare(ctx, r.Link, r.Password, r.Path)
			if err != nil {
				return nil, err
			}
			s.pendingShare = &preview
			names := make([]string, 0, len(preview.Items))
			for _, item := range preview.Items {
				names = append(names, item.Name)
			}
			return names, nil
		case "saveShare":
			preview := s.pendingShare
			s.pendingShare = nil
			if preview == nil {
				return nil, drive.ErrChanged
			}
			return nil, s.client.SaveShare(ctx, *preview, r.Path)
		}
	}
	if (r.Op == "directoryIdentity" || r.Op == "copyChecked" || r.Op == "moveChecked") &&
		(r.ExpectedAccount == "" || r.ExpectedAccount != s.store.queueID) {
		return nil, drive.ErrChanged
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
	case "directoryIdentity", "copyChecked", "moveChecked":
		if r.Op == "directoryIdentity" {
			id, entries, err := d.ReadCheckedDirectory(ctx, r.Path)
			if err != nil {
				return nil, err
			}
			items := make([]item, 0, len(entries))
			for _, entry := range entries {
				if entry == nil {
					return nil, fs.ErrInvalid
				}
				items = append(items, item{ID: entry.ID(), Name: entry.Name(), Dir: entry.IsDir()})
			}
			return struct {
				Family, Path, ID string
				Items            []item
			}{r.Family, r.Path, id, items}, nil
		}
		if r.TargetFamily == nil || r.ExpectedTargetID == "" || len(r.Selected) != 1 {
			return nil, fs.ErrInvalid
		}
		op := "copy"
		if r.Op == "moveChecked" {
			op = "move"
		}
		target := d
		if *r.TargetFamily != r.Family {
			if op == "move" || (r.Family != "" && *r.TargetFamily != "") {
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
		return nil, d.ApplyCheckedTransfer(ctx, op, r.Path, r.Selected[0], target, r.Target, r.ExpectedTargetID)
	case "space":
		space, err := d.Space(ctx)
		if r.Family != "" || !safeNickname(space.Nickname) {
			space.Nickname = ""
		}
		return space, err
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
