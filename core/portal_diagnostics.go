package main

import (
	"errors"
	"github.com/gowsp/cloud189/pkg/app"
)

func portalDiagnostic(op string, err error) (string, string) {
	if op == "recycle" && errors.Is(err, app.ErrRecycle) {
		return "portal_recycle_list", "网页授权已完成，但个人云回收站列表读取失败。可刷新列表或使用官网，无需立即重新扫码。"
	}
	if op != "authorizePortal" {
		return "", ""
	}
	for _, row := range []struct {
		err       error
		code, msg string
	}{
		{app.ErrPortalQRInit, "portal_qr_init", "未能获取授权二维码。"},
		{app.ErrPortalQRPoll, "portal_qr_poll", "未能确认扫码结果；尚未建立网页授权。"},
		{app.ErrPortalCancelled, "portal_cancelled", "网页授权已取消。"},
		{app.ErrPortalTimeout, "portal_timeout", "等待网页授权超时。"},
		{app.ErrPortalRedirect, "portal_redirect", "网页登录跳转不符合允许的地址或次数，已停止授权。"},
		{app.ErrPortalHTTP, "portal_http", "扫码后未能完成网页登录请求。"},
		{app.ErrPortalProfile, "portal_profile", "扫码后未能读取网页账号资料，尚未建立客户端授权。"},
		{app.ErrPortalIdentityUnavailable, "portal_identity_unavailable", "没有取得可核对的完整账号标识，无法确认是同一账号。重复扫码通常无效。"},
		{app.ErrMismatch, "portal_account_mismatch", "扫码账号与当前个人云账号不一致，请使用同一账号。"},
	} {
		if errors.Is(err, row.err) {
			return row.code, row.msg
		}
	}
	return "", ""
}
