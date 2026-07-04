package cmd

import (
	"bytes"
	"crypto/tls"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"

	"github.com/season-studio/net-proxy/common"
	"github.com/season-studio/net-proxy/common/alog"
)

type ProxyTransport struct {
	def      http.RoundTripper
	insecure http.RoundTripper
}

func makeupSimulateResponse(req *http.Request, cfg map[any]any) (resp *http.Response, uerr error) {
	defer func() {
		if err := recover(); err != nil {
			if _, ok := err.(error); ok {
				uerr = err.(error)
			} else {
				uerr = fmt.Errorf("%v", err)
			}
			resp = nil
		}
	}()
	var bodyBuf []byte
	if pureTxt, ok := cfg["body-text"].(string); ok {
		bodyBuf = []byte(pureTxt)
	} else if base64Txt, ok := cfg["body-base64"].(string); ok {
		bodyBuf, _ = base64.StdEncoding.DecodeString(base64Txt)
	} else if bodyPath, ok := cfg["body-file"].(string); ok {
		bodyBuf, _ = os.ReadFile(common.NormalizePath(bodyPath))
	}
	var body io.ReadCloser = nil
	if bodyBuf != nil {
		body = io.NopCloser(bytes.NewReader(bodyBuf))
	}
	headers := make(http.Header)
	now := time.Now().UTC()
	loc, err := time.LoadLocation("GMT")
	if err != nil {
		loc = time.FixedZone("GMT", 0)
	}
	headers.Add("Date", now.In(loc).Format(time.RFC1123))
	if hdrs, ok := cfg["headers"].(map[string]any); ok {
		for k, v := range hdrs {
			headers.Add(k, fmt.Sprint(v))
		}
	}
	status := 200
	if statusCode, ok := cfg["status"].(int); ok {
		status = statusCode
	}
	return &http.Response{
		StatusCode: status,
		Body:       body,
		Header:     headers,
		Request:    req,
	}, nil
}

func (t *ProxyTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	alog.Info("访问目标: ", req.URL)
	if req.Context().Value("skip-ssl-verify") == true {
		// 根据请求决定是否跳过证书校验
		return t.insecure.RoundTrip(req)
	} else if simulate, ok := req.Context().Value("simulate").(map[any]any); ok {
		// 模拟固定输出的输出
		return makeupSimulateResponse(req, simulate)
	}
	return t.def.RoundTrip(req)
}

func CreateProxyTransport(t *http.Transport) *ProxyTransport {
	if t == nil {
		return nil
	}
	insec := &http.Transport{
		Proxy:                 t.Proxy,
		MaxIdleConns:          t.MaxIdleConns,
		MaxIdleConnsPerHost:   t.MaxIdleConnsPerHost,
		IdleConnTimeout:       t.IdleConnTimeout,
		DisableCompression:    t.DisableCompression,
		DisableKeepAlives:     t.DisableKeepAlives,
		TLSHandshakeTimeout:   t.TLSHandshakeTimeout,
		ExpectContinueTimeout: t.ExpectContinueTimeout,
		TLSClientConfig:       &tls.Config{InsecureSkipVerify: true},
	}
	return &ProxyTransport{
		def:      t,
		insecure: insec,
	}
}
