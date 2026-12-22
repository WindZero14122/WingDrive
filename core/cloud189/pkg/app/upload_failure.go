package app

import (
	"context"
	"errors"
	"fmt"
	"net"
	"syscall"
)

// Only locally defined labels and allowlisted provider codes cross the queue boundary.
type UploadFailure struct {
	message string
	cause   error
}

func (e *UploadFailure) Error() string     { return e.message }
func (e *UploadFailure) Unwrap() error     { return e.cause }
func newFailure(s string, err error) error { return &UploadFailure{s, err} }

// FamilyFileLimitError carries only the two non-secret byte counts.
type FamilyFileLimitError struct{ Size, Limit int64 }

func (e *FamilyFileLimitError) Error() string {
	return fmt.Sprintf("文件大小 %d 字节超过家庭云单文件上限 %d 字节，未上传", e.Size, e.Limit)
}
func uploadLimit(size, limit int64) error { return &FamilyFileLimitError{size, limit} }
func sourceFailure(err error) error {
	return newFailure("读取本地上传文件失败，请检查文件是否可读", err)
}
func preparationFailure(err error) error {
	var source *UploadFailure
	if errors.As(err, &source) {
		return source
	}
	if errors.Is(err, context.Canceled) {
		return newFailure("准备上传已取消", err)
	}
	if errors.Is(err, syscall.ENOSPC) || winDiskFull(err) {
		return newFailure("本地临时目录所在磁盘空间不足，无法准备上传副本，未上传", err)
	}
	return newFailure("无法准备本地上传副本，请检查源文件读取权限、临时目录写入权限和磁盘空间", err)
}

// Only classify typed transport and provider failures at outer queue boundaries.
func UploadCheckFailure(err error, family bool) error {
	if err == nil {
		return nil
	}
	var existing *UploadFailure
	if errors.As(err, &existing) {
		return err
	}
	var hs interface{ HTTPStatus() int }
	var code interface{ Code() string }
	var ne net.Error
	if errors.As(err, &hs) || errors.As(err, &code) || errors.As(err, &ne) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		stage := "检查上传目标"
		if family {
			stage = "识别家庭云"
		}
		return stageFailure(stage, err)
	}
	return err
}
func stageFailure(stage string, err error) error {
	var existing *UploadFailure
	if errors.As(err, &existing) {
		return err
	}
	var dns *net.DNSError
	var op *net.OpError
	var ne net.Error
	var status interface{ HTTPStatus() int }
	var code interface{ Code() string }
	if errors.As(err, &status) || errors.As(err, &code) {
		var sc int
		var c string
		if errors.As(err, &status) {
			sc = status.HTTPStatus()
		}
		if errors.As(err, &code) {
			c = code.Code()
		}
		msg := providerFailure(stage, sc, c).Error()
		var refresh interface{ RefreshFailed() bool }
		if errors.As(err, &refresh) && refresh.RefreshFailed() {
			msg += "，刷新会话失败"
		}
		if errors.Is(err, context.Canceled) {
			msg += "，操作已取消"
		} else if errors.Is(err, context.DeadlineExceeded) {
			msg += "，等待超时"
		}
		return newFailure(msg, err)
	}
	switch {
	case errors.Is(err, context.Canceled):
		return newFailure(stage+"：操作已取消", err)
	case errors.Is(err, context.DeadlineExceeded):
		return newFailure(stage+"：等待超时", err)
	case errors.As(err, &dns):
		return newFailure(stage+"：域名解析失败", err)
	case errors.As(err, &ne) && ne.Timeout():
		return newFailure(stage+"：网络请求超时", err)
	case errors.As(err, &op):
		return newFailure(stage+"：网络连接失败", err)
	}
	return newFailure(stage+"失败，未取得可识别的错误原因", err)
}
func providerFailure(stage string, status int, code string) error {
	msg := stage + "：云端拒绝请求"
	if status >= 100 && status <= 599 {
		msg += fmt.Sprintf("（HTTP %d）", status)
	}
	if status == 507 {
		msg += "，云端报告可用存储不足"
	}
	switch code {
	case "FileNotFound", "InvalidArgument", "UserDayFlowOverLimited", "InvalidSignature", "InvalidSessionKey", "InvalidAccessToken":
		msg += "，错误码 " + code
	}
	return newFailure(msg, nil)
}
