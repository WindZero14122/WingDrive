// Modified by WingDrive from gowsp/cloud189. See UPSTREAM.md and LICENSE.

package invoker

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/gowsp/cloud189/internal/util"
)

type QrCodeReq struct {
	content    *content
	Uuid       string `json:"uuid,omitempty"`
	Encryuuid  string `json:"encryuuid,omitempty"`
	Encodeuuid string `json:"encodeuuid,omitempty"`
}

type qrCodeState struct {
	RedirectUrl string `json:"redirectUrl,omitempty"`
	Status      int32  `json:"status,omitempty"`
	SSON        string
}

func (c *QrCodeReq) query(ctx context.Context, conf *appConf) qrCodeState {
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, "https://open.e.189.cn/api/logbox/oauth2/qrcodeLoginState.do", nil)
	req.Header.Set("referer", c.content.Referer)
	params := req.URL.Query()
	params.Set("appId", conf.Data.AppKey)
	params.Set("encryuuid", c.Encryuuid)
	params.Set("date", time.Now().Format("2006-01-0215:04:059"))
	params.Set("uuid", c.Uuid)
	params.Set("returnUrl", conf.Data.ReturnURL)
	params.Set("clientType", strconv.Itoa(conf.Data.ClientType))
	params.Set("timeStamp", strconv.FormatInt(time.Now().UnixMilli(), 10))
	params.Set("cb_SaveName", "0")
	params.Set("isOauth2", strconv.FormatBool(conf.Data.IsOauth2))
	params.Set("state", "")
	params.Set("paramId", conf.Data.ParamID)
	req.URL.RawQuery = params.Encode()

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return qrCodeState{Status: -1}
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return qrCodeState{Status: -1}
	}
	var status qrCodeState

	if json.NewDecoder(resp.Body).Decode(&status) != nil {
		return qrCodeState{Status: -1}
	}

	if status.Status != 0 {
		return status
	}
	if status.RedirectUrl == "" {
		return qrCodeState{Status: -1}
	}
	status.SSON = util.FindCookieValue(resp.Cookies(), "SSON")
	return status
}

// WingDrive: private QR callback and bounded, checked polling.
func (i *Invoker) QrLogin(ctx context.Context, link string, params url.Values, show func(string)) (result *LoginResult, err error) {
	content, err := i.prepareLogin(ctx, link, params, nil)
	if err != nil {
		return nil, err
	}
	config := content.getAppConf(ctx)
	if config == nil || config.Data.AppKey == "" {
		return nil, errors.New("invalid login config")
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "https://open.e.189.cn/api/logbox/oauth2/getUUID.do", nil)
	param := req.URL.Query()
	param.Set("appId", content.AppKey)
	req.URL.RawQuery = param.Encode()
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		resp.Body.Close()
		return nil, errors.New("invalid QR response")
	}
	var qr QrCodeReq
	qr.content = content
	err = json.NewDecoder(resp.Body).Decode(&qr)
	resp.Body.Close()
	if err != nil || qr.Encodeuuid == "" || qr.Uuid == "" {
		return nil, errors.New("invalid QR response")
	}
	params = make(url.Values)
	url, _ := url.PathUnescape(qr.Encodeuuid)
	params.Set("REQID", content.ReqId)
	params.Set("uuid", url)
	show("https://open.e.189.cn/api/logbox/oauth2/image.do?" + params.Encode())
	t := time.NewTicker(3 * time.Second)
	var status qrCodeState
	for {
		status = qr.query(ctx, config)
		switch status.Status {
		case -106, -11002:
		case 0:
			t.Stop()
			return &LoginResult{ToUrl: status.RedirectUrl, SSON: status.SSON}, nil
		default:
			t.Stop()
			return nil, errors.New("unknown status")
		}
		select {
		case <-ctx.Done():
			t.Stop()
			return nil, ctx.Err()
		case <-t.C:
		}
	}
}
