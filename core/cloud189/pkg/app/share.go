package app

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/gowsp/cloud189/pkg/drive"
)

var ErrShare = errors.New("share unavailable")
var ErrShareCreate = errors.New("share creation not confirmed")
var ErrShareLarge = errors.New("too many shared entries")
var shareCode = regexp.MustCompile(`^[a-zA-Z0-9_-]{4,64}$`)
var accessCode = regexp.MustCompile(`^[a-zA-Z0-9]{4}$`)
var cloudID = regexp.MustCompile(`^[1-9][0-9]{0,19}$`)

// Only extract an identifier. Never fetch a user-provided URL or follow its redirects.
func linkCode(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.User != nil || u.Host != "cloud.189.cn" || u.Scheme != "https" && u.Scheme != "http" {
		return ""
	}
	var code string
	switch {
	case strings.HasPrefix(u.Path, "/t/"):
		code = strings.TrimPrefix(u.Path, "/t/")
	case u.Path == "/web/share":
		code = u.Query().Get("code")
	case u.Path == "/web/share.html":
		code = u.Query().Get("code")
	}
	if !shareCode.MatchString(code) {
		return ""
	}
	return code
}

const portalURL = "https://cloud.189.cn"

type portal struct{ client *http.Client }

var ErrPortal = errors.New("web authorization required")
var ErrMismatch = errors.New("web account mismatch")
var ErrPortalIdentityUnavailable = errors.New("web account identity unavailable")

func (c *Client) HasPortal() bool { return c.web.client != nil }

// Keep the independent web authorization in memory, scoped to this desktop login.
func (c *Client) AuthorizePortal(ctx context.Context, show func(string)) error {
	shown := false
	result, err := New("", "").invoker.QrLogin(ctx, portalURL+"/api/portal/loginUrl.action", url.Values{"redirectURL": {portalURL + "/main.action"}}, func(code string) { shown = true; show(code) })
	if ctx.Err() != nil || err != nil || result == nil {
		return qrFailure(ctx, shown)
	}
	return c.finishPortal(ctx, result.ToUrl, nil)
}

var (
	ErrPortalQRInit    = errors.New("portal_qr_init")
	ErrPortalQRPoll    = errors.New("portal_qr_poll")
	ErrPortalCancelled = errors.New("portal_cancelled")
	ErrPortalTimeout   = errors.New("portal_timeout")
	ErrPortalRedirect  = errors.New("portal_redirect")
	ErrPortalHTTP      = errors.New("portal_http")
	ErrPortalProfile   = errors.New("portal_profile")
)

func qrFailure(ctx context.Context, shown bool) error {
	switch ctx.Err() {
	case context.Canceled:
		return ErrPortalCancelled
	case context.DeadlineExceeded:
		return ErrPortalTimeout
	}
	if shown {
		return ErrPortalQRPoll
	}
	return ErrPortalQRInit
}

func (c *Client) finishPortal(ctx context.Context, target string, tr http.RoundTripper) error {
	u, err := url.Parse(target)
	if err != nil || u.Scheme != "https" || u.Host != "cloud.189.cn" || u.User != nil {
		return ErrPortalRedirect
	}
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Transport: tr, Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	p := portal{client}
	req, err := http.NewRequestWithContext(ctx, "GET", u.String(), nil)
	if err != nil {
		return ErrPortalHTTP
	}
	blocked := false
	login := &http.Client{Transport: tr, Jar: jar, CheckRedirect: func(next *http.Request, via []*http.Request) error {
		if len(via) > 5 || next.URL.Scheme != "https" || next.URL.Host != "cloud.189.cn" || next.URL.User != nil {
			blocked = true
			return http.ErrUseLastResponse
		}
		next.Header.Del("Referer")
		return nil
	}}
	resp, err := login.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return qrFailure(ctx, true)
		}
		return ErrPortalHTTP
	}
	resp.Body.Close()
	if blocked {
		return ErrPortalRedirect
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return ErrPortalHTTP
	}
	return c.confirmPortalAccount(ctx, p)
}

func (c *Client) confirmPortalAccount(ctx context.Context, p portal) error {
	var user struct{ LoginName string }
	if p.get(ctx, "user/getUserInfoForPortal", nil, &user) != nil {
		if ctx.Err() != nil {
			return qrFailure(ctx, true)
		}
		return ErrPortalProfile
	}
	if c.conf.Session == nil || !verifiablePortalLoginName(user.LoginName) ||
		!verifiablePortalLoginName(c.conf.Session.LoginName) {
		return ErrPortalIdentityUnavailable
	}
	if user.LoginName != c.conf.Session.LoginName {
		return ErrMismatch
	}
	if ctx.Err() != nil {
		return qrFailure(ctx, true)
	}
	c.web = p
	return nil
}

// Never infer identity from redaction, formatting changes or a partial login name.
func verifiablePortalLoginName(name string) bool {
	return name != "" && strings.TrimSpace(name) == name &&
		!strings.ContainsAny(name, "*＊•●…�")
}

func (p portal) get(ctx context.Context, action string, q url.Values, out any) error {
	req, err := http.NewRequestWithContext(ctx, "GET", portalURL+"/api/open/"+action+".action?"+q.Encode(), nil)
	if err != nil {
		return ErrShare
	}
	req.Header.Set("Accept", "application/json;charset=UTF-8")
	req.Header.Set("Referer", portalURL+"/web/")
	resp, err := p.client.Do(req)
	if err != nil {
		return ErrShare
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return ErrShare
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	var status struct {
		Code *int `json:"res_code"`
	}
	if err != nil || json.Unmarshal(raw, &status) != nil || status.Code == nil || *status.Code != 0 || json.Unmarshal(raw, out) != nil {
		return ErrShare
	}
	return nil
}

type PrivateLink struct{ URL, Password string }

func (c *Client) CreatePrivateLink(ctx context.Context, path, id string, days int) (PrivateLink, error) {
	if days != 1 && days != 7 && days != 2099 || !cloudID.MatchString(id) || path == "." {
		return PrivateLink{}, fs.ErrInvalid
	}
	e, err := c.Personal().StatContext(ctx, path)
	if err != nil {
		return PrivateLink{}, err
	}
	if e.ID() != id {
		return PrivateLink{}, drive.ErrChanged
	}
	if !c.HasPortal() {
		return PrivateLink{}, ErrPortal
	}
	return c.web.create(ctx, id, days)
}

func (p portal) create(ctx context.Context, id string, days int) (PrivateLink, error) {
	var result struct {
		ShareLinkList []struct {
			URL, AccessCode string
			FileID          json.Number
		}
	}
	q := url.Values{"fileId": {id}, "expireTime": {strconv.Itoa(days)}, "shareType": {"3"}}
	if p.get(ctx, "share/createShareLink", q, &result) != nil || len(result.ShareLinkList) != 1 {
		return PrivateLink{}, ErrShareCreate
	}
	item := result.ShareLinkList[0]
	code := linkCode(item.URL)
	if code == "" || !accessCode.MatchString(item.AccessCode) || item.FileID.String() != id {
		return PrivateLink{}, ErrShareCreate
	}
	return PrivateLink{portalURL + "/t/" + code, item.AccessCode}, nil
}

type SharedItem struct {
	ID   json.Number `json:"id"`
	Name string
	Dir  bool `json:"-"`
}
type SharePreview struct {
	Items       []SharedItem
	shareID     string
	destination string
}

func (c *Client) InspectShare(ctx context.Context, raw, password, path string) (SharePreview, error) {
	code := linkCode(raw)
	if code == "" || password != "" && !accessCode.MatchString(password) {
		return SharePreview{}, ErrShare
	}
	target, err := c.Personal().StatContext(ctx, path)
	if err != nil || !target.IsDir() {
		return SharePreview{}, drive.ErrChanged
	}
	if !c.HasPortal() {
		return SharePreview{}, ErrPortal
	}
	return c.web.inspect(ctx, code, password, target.ID())
}

func (p portal) inspect(ctx context.Context, code, password, dest string) (SharePreview, error) {
	var info struct {
		ShareID, FileID           json.Number
		ShareMode, NeedAccessCode int
		IsFolder                  bool
	}
	if p.get(ctx, "share/getShareInfoByCode", url.Values{"shareCode": {code}}, &info) != nil || !cloudID.MatchString(info.ShareID.String()) || !cloudID.MatchString(info.FileID.String()) || info.NeedAccessCode != 0 && password == "" {
		return SharePreview{}, ErrShare
	}
	q := url.Values{"fileId": {info.FileID.String()}, "shareId": {info.ShareID.String()}, "shareMode": {strconv.Itoa(info.ShareMode)}, "isFolder": {strconv.FormatBool(info.IsFolder)}, "pageSize": {"60"}, "accessCode": {password}, "iconOption": {"5"}, "orderBy": {"lastOpTime"}, "descending": {"true"}}
	if info.IsFolder {
		q.Set("shareDirFileId", info.FileID.String())
	}
	result := SharePreview{shareID: info.ShareID.String(), destination: dest}
	seen := map[string]bool{}
	for page := 1; ; page++ {
		q.Set("pageNum", strconv.Itoa(page))
		var data struct {
			FileListAO struct {
				Count                *int
				FileList, FolderList []SharedItem
			}
		}
		if p.get(ctx, "share/listShareDir", q, &data) != nil {
			return SharePreview{}, ErrShare
		}
		list := data.FileListAO
		if list.Count == nil || *list.Count < 1 {
			return SharePreview{}, ErrShare
		}
		if *list.Count > 500 {
			return SharePreview{}, ErrShareLarge
		}
		for i := range list.FolderList {
			list.FolderList[i].Dir = true
		}
		entries := append(list.FolderList, list.FileList...)
		if len(entries) == 0 || len(entries)+len(result.Items) > *list.Count {
			return SharePreview{}, ErrShare
		}
		for _, e := range entries {
			if !cloudID.MatchString(e.ID.String()) || seen[e.ID.String()] || !fs.ValidPath(e.Name) || e.Name == "." || strings.ContainsAny(e.Name, "/\\\x00\r\n") {
				return SharePreview{}, ErrShare
			}
			seen[e.ID.String()] = true
			result.Items = append(result.Items, e)
		}
		if len(result.Items) == *list.Count {
			return result, nil
		}
	}
}

func (c *Client) SaveShare(ctx context.Context, preview SharePreview, path string) error {
	d := c.Personal()
	target, err := d.StatContext(ctx, path)
	if err != nil || !target.IsDir() || target.ID() != preview.destination || len(preview.Items) == 0 {
		return drive.ErrChanged
	}
	existing, err := d.ReadDirContext(ctx, path)
	if err != nil {
		return err
	}
	names := map[string]bool{}
	for _, e := range existing {
		names[strings.ToLower(e.Name())] = true
	}
	var tasks []batchTaskInfo
	for _, e := range preview.Items {
		name := strings.ToLower(e.Name)
		if names[name] {
			return fs.ErrExist
		}
		names[name] = true
		task := batchTaskInfo{FileID: e.ID.String(), FileName: e.Name}
		if e.Dir {
			task.IsFolder = 1
		}
		tasks = append(tasks, task)
	}
	raw, err := json.Marshal(tasks)
	if err != nil {
		return err
	}
	const kind = "SHARE_SAVE"
	batch := c.personalBatch()
	id, err := batch.create(ctx, kind, url.Values{"type": {kind}, "taskInfos": {string(raw)}, "targetFolderId": {target.ID()}, "shareId": {preview.shareID}})
	if err != nil {
		return err
	}
	return batch.wait(ctx, kind, id)
}
