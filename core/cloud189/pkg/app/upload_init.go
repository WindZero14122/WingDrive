// Modified by WingDrive from gowsp/cloud189. See UPSTREAM.md and LICENSE.

package app

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"

	pkg "github.com/gowsp/cloud189/internal/app/upload"
	"github.com/gowsp/cloud189/internal/invoker"
	"github.com/gowsp/cloud189/internal/util"
	"github.com/gowsp/cloud189/pkg/drive"
)

const defaultUploadURL = "https://upload.cloud.189.cn"

type uploadProfile struct {
	scope        invoker.Scope
	prefix       string
	initMethod   string
	commitMethod string
}

var personalUpload = uploadProfile{
	scope: invoker.PersonalScope, prefix: "/person",
	initMethod: http.MethodPost, commitMethod: http.MethodPost,
}

var familyUpload = uploadProfile{
	scope: invoker.FamilyScope, prefix: "/family",
	initMethod: http.MethodPost, commitMethod: http.MethodPost,
}

type uploader struct {
	api          *Client
	family       *familyAPI
	profile      uploadProfile
	limitChecked bool
	uploadURL    string
	ctx          context.Context
}

type UploadCheckpoint struct {
	UploadID, MD5, Parent   string
	Parts                   int
	PlanVersion             int    `json:",omitempty"`
	SliceBytes, SourceBytes int64  `json:",omitempty"`
	Completed               int    `json:",omitempty"`
	Scope, SourceName       string `json:",omitempty"`
}

// Parts stays negative for versioned sessions: older clients reject these
// before requesting a part URL or committing with obsolete boundaries.
func (cp UploadCheckpoint) count() int {
	if cp.PlanVersion == 1 {
		return cp.Completed
	}
	return cp.Parts
}

func (cp UploadCheckpoint) ProgressBytes(size int64) int64 {
	width := int64(pkg.SliceSize)
	if cp.PlanVersion == 1 {
		width = cp.SliceBytes
	}
	n := int64(cp.count())
	if width <= 0 || n <= 0 || size <= 0 {
		return 0
	}
	if n > size/width {
		return size
	}
	return n * width
}

func sliceBytes(s pkg.Source) int64 {
	if v, ok := s.(interface{ SliceBytes() int64 }); ok {
		return v.SliceBytes()
	}
	return pkg.SliceSize
}

// planFor validates inexpensive checkpoint metadata before reading the source
// or checking a family quota. Unknown length is rechecked after staging.
func (cp UploadCheckpoint) planFor(p uploadProfile, parent, name string, size int64) (adaptive, valid bool) {
	if cp.UploadID == "" {
		return p.scope == invoker.PersonalScope, cp == (UploadCheckpoint{})
	}
	if cp.Parent != parent || cp.count() < 0 {
		return false, false
	}
	if _, err := hex.DecodeString(cp.MD5); len(cp.MD5) != 32 || err != nil {
		return false, false
	}
	width := int64(pkg.SliceSize)
	switch cp.PlanVersion {
	case 0:
		if cp.Completed != 0 || cp.Scope != "" || cp.SourceName != "" || cp.SourceBytes != 0 || cp.SliceBytes != 0 {
			return false, false
		}
	case 1:
		if cp.Parts != -1 || cp.Scope != personalUpload.prefix || cp.Scope != p.prefix || cp.SourceName != name ||
			cp.SourceBytes < 0 || (size >= 0 && size != cp.SourceBytes) || cp.SliceBytes != pkg.PersonalSliceBytes(cp.SourceBytes) {
			return false, false
		}
		width, size, adaptive = cp.SliceBytes, cp.SourceBytes, true
	default:
		return false, false
	}
	if size >= 0 {
		var count int64
		if size > 0 {
			count = 1 + (size-1)/width
		}
		if int64(cp.count()) > count {
			return false, false
		}
	}
	return adaptive, true
}

func (cp UploadCheckpoint) validPlan(s pkg.Source, p uploadProfile) bool {
	adaptive, valid := cp.planFor(p, s.ParentID(), s.Name(), s.Size())
	if !valid || cp.UploadID == "" {
		return valid
	}
	width := int64(pkg.SliceSize)
	if adaptive {
		width = pkg.PersonalSliceBytes(s.Size())
	}
	return cp.count() <= s.SliceCount() && sliceBytes(s) == width
}

type uploadKey struct{}
type bodyKey struct{}
type commitCheckKey struct{}
type commitIntentKey struct{}

// Before the first attempt to commit, persist the exact content digest.
// An error stops the request so callers can fail closed on a disk write error.
func OnUploadCommitIntent(ctx context.Context, save func(string) error) context.Context {
	return context.WithValue(ctx, commitIntentKey{}, save)
}

func BeforeUploadCommit(ctx context.Context, check func() error) context.Context {
	return context.WithValue(ctx, commitCheckKey{}, check)
}

func WrapUploadBody(ctx context.Context, wrap func(io.Reader) io.Reader) context.Context {
	return context.WithValue(ctx, bodyKey{}, wrap)
}

type tracking struct {
	saved UploadCheckpoint
	save  func(UploadCheckpoint) error
}

func TrackUpload(ctx context.Context, saved UploadCheckpoint, save func(UploadCheckpoint) error) context.Context {
	return context.WithValue(ctx, uploadKey{}, &tracking{saved, save})
}

func newUploader(api *Client, profile uploadProfile) *uploader {
	return &uploader{api: api, profile: profile, uploadURL: defaultUploadURL, ctx: context.Background()}
}

func (client *Client) uploader(ctx context.Context) pkg.Writer {
	uploader := newUploader(client, personalUpload)
	uploader.ctx = ctx
	return uploader
}

func (f *familyAPI) uploader(ctx context.Context) pkg.Writer {
	uploader := newUploader(f.base, familyUpload)
	uploader.family = f
	uploader.ctx = ctx
	return uploader
}

func (u *uploader) Write(source pkg.Source) error {
	if u == nil || u.api == nil || u.api.conf == nil || u.api.invoker == nil {
		return errors.New("upload client is not initialized")
	}
	if source == nil {
		return errors.New("upload source is nil")
	}
	track, _ := u.ctx.Value(uploadKey{}).(*tracking)
	if track != nil && !track.saved.validPlan(source, u.profile) {
		return ErrSourceChanged
	}
	if err := u.validateSize(source.Size()); err != nil {
		return err
	}
	if track != nil {
		cp := track.saved
		if cp.UploadID != "" {
			finishHash := drive.TimeUploadStage(u.ctx, drive.UploadHash)
			digest := source.MD5()
			finishHash()
			if src, ok := source.(pkg.ErrorSource); ok && src.Err() != nil {
				return sourceFailure(src.Err())
			}
			if digest == "" || digest != cp.MD5 {
				return ErrSourceChanged
			}
		}
	}
	if u.profile.scope == invoker.PersonalScope {
		if err := u.api.invoker.GetContext(u.ctx, "/keepUserSession.action", nil, new(any)); err != nil && !errors.Is(err, io.EOF) {
			return stageFailure("检查个人云会话", err)
		}
	}
	if track != nil && track.saved.UploadID != "" {
		cp := track.saved
		if err := u.uploadParts(source, cp.UploadID); err != nil {
			return err
		}
		return u.commitUpload(source, cp.UploadID, true)
	}
	session, err := u.initUpload(source)
	if err != nil {
		return err
	}
	if session.IsExists() {
		return u.commitUpload(source, session.UploadFileId, false)
	}
	if instant, ok := source.(pkg.InstantSource); ok && instant.InstantOnly() {
		return errors.New("服务端未命中秒传，无法在没有本地文件的情况下上传")
	}
	if track != nil {
		track.saved = UploadCheckpoint{UploadID: session.UploadFileId, MD5: source.MD5(), Parent: source.ParentID()}
		if u.profile.scope == invoker.PersonalScope {
			track.saved.Parts = -1
			track.saved.PlanVersion = 1
			track.saved.SliceBytes = sliceBytes(source)
			track.saved.SourceBytes = source.Size()
			track.saved.Scope = u.profile.prefix
			track.saved.SourceName = source.Name()
		}
		if err := track.save(track.saved); err != nil {
			return err
		}
	}
	if err := u.uploadParts(source, session.UploadFileId); err != nil {
		return err
	}
	return u.commitUpload(source, session.UploadFileId, true)
}

func (u *uploader) validateSize(size int64) error {
	if u.family == nil {
		return nil
	}
	if err := u.family.ensure(u.ctx); err != nil {
		return stageFailure("识别家庭云", err)
	}
	u.family.mu.RLock()
	maxFileSize := u.family.maxFileSize
	u.family.mu.RUnlock()
	if maxFileSize == 0 && !u.limitChecked {
		if _, err := u.family.Space(u.ctx); err != nil {
			return stageFailure("读取家庭云上传限制", err)
		}
		u.limitChecked = true
		u.family.mu.RLock()
		maxFileSize = u.family.maxFileSize
		u.family.mu.RUnlock()
	}
	if maxFileSize > 0 && size > maxFileSize {
		return uploadLimit(size, maxFileSize)
	}
	return nil
}

func (u *uploader) familyID() string {
	if u.family == nil {
		return ""
	}
	return u.family.id()
}

func (u *uploader) endpoint(name string) string {
	return u.profile.prefix + "/" + name
}

func (u *uploader) encrypt(params url.Values) (string, error) {
	session := u.api.conf.Session
	if session == nil {
		return "", errors.New("请先登录")
	}
	secret := session.Secret
	if u.profile.scope == invoker.FamilyScope {
		secret = session.FamilySecret
	}
	if len(secret) < 16 {
		return "", errors.New("登录会话无效，请重新登录")
	}
	data := util.AesEncrypt([]byte(util.EncodeParam(params)), []byte(secret[:16]))
	return hex.EncodeToString(data), nil
}

func uploadStage(endpoint string) string {
	switch {
	case strings.HasSuffix(endpoint, "/initMultiUpload"):
		return "初始化上传"
	case strings.HasSuffix(endpoint, "/getMultiUploadUrls"):
		return "获取分片地址"
	default:
		return "提交上传"
	}
}
func (u *uploader) request(method, endpoint string, params url.Values, result any) error {
	_, hasIntent := u.ctx.Value(commitIntentKey{}).(func(string) error)
	commitOnce := hasIntent && endpoint == u.endpoint("commitMultiUploadFile")
	build := func() (*http.Request, error) {
		encrypted, err := u.encrypt(params)
		if err != nil {
			return nil, err
		}
		form := url.Values{"params": {encrypted}}
		requestURL := u.uploadURL + endpoint
		var body io.Reader
		if method == http.MethodGet {
			requestURL += "?" + form.Encode()
		} else {
			body = strings.NewReader(form.Encode())
		}
		req, err := http.NewRequestWithContext(u.ctx, method, requestURL, body)
		if err != nil {
			return nil, err
		}
		if commitOnce {
			// Do not let net/http replay a protected POST through a 307/308.
			req.GetBody = nil
		}
		req.Header.Set("decodefields", "familyId,parentFolderId,fileName,fileMd5,fileSize,sliceMd5,sliceSize,albumId,extend,lazyCheck,isLog")
		req.Header.Set("accept", "application/json;charset=UTF-8")
		req.Header.Set("cache-control", "no-cache")
		if method == http.MethodPost {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		req = invoker.WithScope(req, u.profile.scope)
		req = invoker.WithSignParams(req, encrypted)
		return req, nil
	}
	attempts := 5
	if commitOnce {
		attempts = 1
	}
	if err := u.api.invoker.DoBuilt(build, result, attempts); err != nil {
		return stageFailure(uploadStage(endpoint), err)
	}
	if response, ok := result.(interface{ GetCode() string }); ok {
		code := response.GetCode()
		if code != "" && code != "SUCCESS" {
			return providerFailure(uploadStage(endpoint), 0, code)
		}
	}
	return nil
}

type uploadInfo struct {
	UploadType     int    `json:"uploadType,omitempty"`
	UploadHost     string `json:"uploadHost,omitempty"`
	UploadFileId   string `json:"uploadFileId,omitempty"`
	FileDataExists int    `json:"fileDataExists,omitempty"`
}

func (i *uploadInfo) IsExists() bool { return i.FileDataExists == 1 }

type initResp struct {
	Code string     `json:"code,omitempty"`
	Data uploadInfo `json:"data,omitempty"`
}

func (r *initResp) GetCode() string { return r.Code }

func (u *uploader) initUpload(source pkg.Source) (*uploadInfo, error) {
	params := url.Values{
		"fileName":  {source.Name()},
		"fileSize":  {strconv.FormatInt(source.Size(), 10)},
		"sliceSize": {strconv.FormatInt(sliceBytes(source), 10)},
		"extend":    {`{"opScene":"1","relativepath":"","rootfolderid":""}`},
	}
	if u.profile.scope != invoker.FamilyScope || !strings.HasPrefix(source.ParentID(), "family:") {
		params.Set("parentFolderId", source.ParentID())
	}
	if familyID := u.familyID(); familyID != "" {
		params.Set("familyId", familyID)
	}
	if source.LazyCheck() {
		params.Set("lazyCheck", "1")
	} else {
		finishHash := drive.TimeUploadStage(u.ctx, drive.UploadHash)
		params.Set("fileMd5", source.MD5())
		params.Set("sliceMd5", source.SliceMD5())
		finishHash()
		if sourceWithError, ok := source.(pkg.ErrorSource); ok {
			if err := sourceWithError.Err(); err != nil {
				return nil, sourceFailure(err)
			}
		}
	}
	var response initResp
	finishInit := drive.TimeUploadStage(u.ctx, drive.UploadInit)
	err := u.request(u.profile.initMethod, u.endpoint("initMultiUpload"), params, &response)
	finishInit()
	if err != nil {
		return nil, err
	}
	if response.Data.UploadFileId == "" {
		return nil, newFailure("初始化上传：云端响应缺少上传标识", nil)
	}
	return &response.Data, nil
}

type uploadTarget struct {
	RequestURL    string `json:"requestURL,omitempty"`
	RequestHeader string `json:"requestHeader,omitempty"`
}

type uploadURLResp struct {
	Code string                  `json:"code,omitempty"`
	Data map[string]uploadTarget `json:"uploadUrls,omitempty"`
}

func (r *uploadURLResp) GetCode() string { return r.Code }

var ErrSourceChanged = errors.New("upload source changed")

const UploadPartSize = pkg.SliceSize

func (u *uploader) uploadParts(source pkg.Source, uploadID string) error {
	if os.Getenv("EXE_MODE") == "1" {
		log.Println("start upload", source.Name())
	}
	track, _ := u.ctx.Value(uploadKey{}).(*tracking)
	start := 0
	if track != nil {
		start = track.saved.count()
	}
	for index := start; index < source.SliceCount(); index++ {
		part := source.Part(int64(index))
		if part == nil {
			return fmt.Errorf("upload part %d is nil", index+1)
		}
		if sourceWithError, ok := source.(pkg.ErrorSource); ok {
			if err := sourceWithError.Err(); err != nil {
				return sourceFailure(err)
			}
		}
		finishTarget := drive.TimeUploadStage(u.ctx, drive.UploadTarget)
		target, err := u.getUploadTarget(uploadID, fmt.Sprintf("%d-%s", index+1, part.Name()))
		finishTarget()
		if err != nil {
			return err
		}
		finishPayload := drive.TimeUploadStage(u.ctx, drive.UploadPayload)
		err = u.putPart(part, target)
		finishPayload()
		if err != nil {
			return err
		}
		if track != nil {
			if track.saved.PlanVersion == 1 {
				track.saved.Completed = index + 1
			} else {
				track.saved.Parts = index + 1
			}
			if err := track.save(track.saved); err != nil {
				return err
			}
		}
	}
	if os.Getenv("EXE_MODE") == "1" {
		log.Println("upload", source.Name(), "completed")
	}
	return nil
}

func (u *uploader) getUploadTarget(uploadID, partInfo string) (uploadTarget, error) {
	params := url.Values{"partInfo": {partInfo}, "uploadFileId": {uploadID}}
	var response uploadURLResp
	if err := u.request(http.MethodGet, u.endpoint("getMultiUploadUrls"), params, &response); err != nil {
		return uploadTarget{}, err
	}
	partNumber := strings.SplitN(partInfo, "-", 2)[0]
	target, ok := response.Data["partNumber_"+partNumber]
	if !ok || target.RequestURL == "" {
		return uploadTarget{}, newFailure("获取分片地址：云端响应缺少上传地址", nil)
	}
	return target, nil
}

func (u *uploader) putPart(part pkg.Part, target uploadTarget) error {
	body := part.Data()
	if wrap, ok := u.ctx.Value(bodyKey{}).(func(io.Reader) io.Reader); ok {
		body = wrap(body)
	}
	req, err := http.NewRequestWithContext(u.ctx, http.MethodPut, target.RequestURL, body)
	if err != nil {
		return newFailure("上传分片：云端地址无效", nil)
	}
	for _, header := range strings.Split(target.RequestHeader, "&") {
		key, value, ok := strings.Cut(header, "=")
		if !ok || key == "" {
			return newFailure("上传分片：云端返回的上传请求头无效", nil)
		}
		req.Header.Set(key, value)
	}
	resp, err := u.api.invoker.Send(req)
	if err != nil {
		return stageFailure("上传分片", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return providerFailure("上传分片", resp.StatusCode, "")
	}
	return nil
}

type uploadResult struct {
	Code string `json:"code,omitempty"`
	File struct {
		ID         string `json:"userFileId,omitempty"`
		FileSize   int64  `json:"fileSize,omitempty"`
		FileName   string `json:"fileName,omitempty"`
		FileMD5    string `json:"fileMd5,omitempty"`
		CreateDate string `json:"createDate,omitempty"`
	} `json:"file,omitempty"`
}

func (r *uploadResult) GetCode() string { return r.Code }

func (u *uploader) commitUpload(source pkg.Source, uploadID string, uploaded bool) error {
	if check, ok := u.ctx.Value(commitCheckKey{}).(func() error); ok {
		if err := check(); err != nil {
			return err
		}
	}
	if save, ok := u.ctx.Value(commitIntentKey{}).(func(string) error); ok {
		if err := save(source.MD5()); err != nil {
			return err
		}
	}
	params := url.Values{"uploadFileId": {uploadID}}
	if uploaded {
		params.Set("fileMd5", source.MD5())
		params.Set("sliceMd5", source.SliceMD5())
		params.Set("lazyCheck", "1")
	}
	if source.Overwrite() {
		params.Set("opertype", "3")
	}
	defer drive.TimeUploadStage(u.ctx, drive.UploadCommit)()
	var response uploadResult
	return u.request(u.profile.commitMethod, u.endpoint("commitMultiUploadFile"), params, &response)
}
