package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/season-studio/net-proxy/common"
	"github.com/season-studio/net-proxy/common/alog"
	"github.com/spf13/cobra"
	"gopkg.in/yaml.v2"
)

type RootCmdOpts struct {
	ConfigFile   string
	ListenAddr   string
	ReadTimeout  time.Duration
	WriteTimeout time.Duration
	IdleTimeout  time.Duration
	LogFlagsMap  map[string]bool
	LogLevel     string
	Route        []any
}

var RootCmd *cobra.Command

func init() {
	opts := &RootCmdOpts{
		ListenAddr:   ":8080",
		ReadTimeout:  5 * time.Minute,
		WriteTimeout: 5 * time.Minute,
		IdleTimeout:  120 * time.Second,
		LogFlagsMap: map[string]bool{
			"request-header":  false,
			"request-body":    false,
			"response-header": false,
			"response-body":   false,
		},
		Route: []any{},
	}

	RootCmd = &cobra.Command{
		Use:   "netproxy",
		Short: "NetProxy - 轻量级HTTP 代理转发工具",
		Long:  fmt.Sprintf("NetProxy 一个轻量级 HTTP 代理转发工具，支持 SSE 流式响应转发\r\nVersion: %s - %s", common.Version, common.BuildTimeStamp),
		RunE: func(cmd *cobra.Command, args []string) error {
			return Run(cmd, args, opts)
		},
	}

	RootCmd.PersistentFlags().StringVarP(&opts.ConfigFile, "config", "c", "", "配置文件")
	RootCmd.PersistentFlags().StringVarP(&opts.LogLevel, "log-level", "l", "", "日志级别")

	RootCmd.AddCommand(GenerateConfigCmd)
}

// 解析配置文件
func parseConfigFile(filePath string, opts *RootCmdOpts) error {
	if filePath == "" {
		return fmt.Errorf("必须指定配置文件")
	}

	fileBuf, err := os.ReadFile(filePath)
	if err != nil {
		return err
	}

	var cfg map[string]any
	err = yaml.Unmarshal(fileBuf, &cfg)
	if err != nil {
		return err
	}

	if str, ok := cfg["log-level"].(string); ok {
		alog.SetLevel(str)
	}

	if str, ok := cfg["listen"].(string); ok {
		opts.ListenAddr = str
	}

	if str, ok := cfg["read-timeout"].(string); ok {
		opts.ReadTimeout = parseDuration(str, opts.ReadTimeout, "read-timeout")
	}

	if str, ok := cfg["write-timeout"].(string); ok {
		opts.WriteTimeout = parseDuration(str, opts.WriteTimeout, "write-timeout")
	}

	if str, ok := cfg["idle-timeout"].(string); ok {
		opts.IdleTimeout = parseDuration(str, opts.IdleTimeout, "idle-timeout")
	}

	if arr, ok := cfg["logs"].([]any); ok {
		for _, v := range arr {
			if str, ok := v.(string); ok {
				opts.LogFlagsMap[str] = true
			}
		}
	}

	if arr, ok := cfg["route"].([]any); ok {
		opts.Route = arr
	}

	return nil
}

// 提取请求的正文
func acquireRequestBody(r *httputil.ProxyRequest, auto bool) **[]byte {
	body := r.Out.Context().Value("reqBody")
	if ppBuf, ok := body.(**[]byte); ok {
		return ppBuf
	}
	if auto {
		var buf []byte = nil
		if r.In.Body != nil {
			if bodyBytes, err := io.ReadAll(r.In.Body); err == nil {
				buf = bodyBytes
			}
		}
		if buf == nil {
			buf = []byte{}
		}
		pbuf := &buf
		ctx := context.WithValue(r.Out.Context(), "reqBody", &pbuf)
		r.Out = r.Out.WithContext(ctx)
		return &pbuf
	}
	return nil
}

// 修改json的body
func modifyJsonRequestBody(data []byte, _ *httputil.ProxyRequest, uid string, cfg any) []byte {
	if cfgObj, ok := cfg.(map[any]any); !ok {
		alog.Errorf("[%s]: modify json body should has a map as parameter", uid)
	} else {
		var jsonObj map[string]any
		if err := json.Unmarshal(data, &jsonObj); err != nil {
			alog.Errorf("[%s]: cannot unmarshal body\n\t%v", uid, err)
			return data
		}
		common.MergeMap(jsonObj, cfgObj)
		if newBuf, err := json.Marshal(jsonObj); err != nil {
			alog.Errorf("[%s]: cannot marshal body\n\t%v", uid, err)
		} else {
			return newBuf
		}
	}
	return data
}

type TFnModifyRequestBody = func([]byte, *httputil.ProxyRequest, string, any) []byte

var MapOfModifyRequestFn = map[string]TFnModifyRequestBody{
	"json": modifyJsonRequestBody,
}

// 执行重定向
func doTo(uid string, r *httputil.ProxyRequest, cfg map[any]any) {
	if str, ok := cfg["url"].(string); !ok {
		alog.Errorf("[%s] url of \"to\" MUST be a string", uid)
	} else {
		// 如果存在对结果的修改，则登记修改标志
		if modify, ok := cfg["modify-response"].(map[any]any); ok {
			ctx := context.WithValue(r.Out.Context(), "modify-response", modify)
			r.Out = r.Out.WithContext(ctx)
		}

		// 如果存在忽略SSL证书的标志，则登记标志
		if skipSslVerify, ok := cfg["skip-ssl-verify"].(bool); ok && skipSslVerify {
			ctx := context.WithValue(r.Out.Context(), "skip-ssl-verify", true)
			r.Out = r.Out.WithContext(ctx)
		}

		// 配置代理
		proxy, ok := cfg["proxy"]
		if ok {
			alog.Debugf("[%s] 创建代理：%v", uid, proxy)
			proxy := CreateProxy(proxy)
			if proxy == nil {
				alog.Errorf("[%s] 无法创建代理: %v", uid, proxy)
				return
			}
		}

		// 设置目标地址
		targetURL, err := url.Parse(str)
		if err != nil {
			alog.Errorf("[%s] Fail in parse target URL\n\t%v", uid, err)
			return
		}
		r.SetURL(targetURL)
		r.Out.Host = targetURL.Host
		r.Out.URL.Path = targetURL.Path

		// 设置请求的HEADER
		if obj, ok := cfg["request-headers"].(map[any]any); ok {
			for k, v := range obj {
				r.Out.Header.Set(fmt.Sprint(k), fmt.Sprint(v))
			}
		}
		// r.Out.Header.Set("X-Forwarded-Host", targetURL.Host)
		// r.Out.Header.Set("X-Forwarded-Proto", "http")

		// 修改请求的body
		if list, ok := cfg["modify-body"].([]any); ok {
			for _, item := range list {
				if obj, ok := item.(map[any]any); ok {
					for k, v := range obj {
						ppBuf := acquireRequestBody(r, true)
						if fn, ok := MapOfModifyRequestFn[fmt.Sprint(k)]; ok {
							newBuf := fn(**ppBuf, r, uid, v)
							*ppBuf = &newBuf
						}
					}
				}
			}
		}

		// 如果缓存了请求的body，就要手动进行body的转发
		if ppBody := acquireRequestBody(r, false); ppBody != nil && *ppBody != nil {
			bodyLen := len(**ppBody)
			r.Out.Header.Set("Content-Type", r.In.Header.Get("Content-Type"))
			r.Out.Header.Set("Content-Length", strconv.Itoa(bodyLen))
			if bodyLen > 0 {
				r.Out.Body = io.NopCloser(bytes.NewBuffer(**ppBody))
				r.Out.ContentLength = int64(bodyLen)
			} else {
				r.Out.Body = nil
				r.Out.ContentLength = int64(0)
			}
		}
	}
}

func doSimulate(_ string, r *httputil.ProxyRequest, cfg map[any]any) {
	r.SetURL(r.In.URL)
	if r.In.Host == "" {
		r.Out.Host = "localhost"
		r.Out.URL.Host = "localhost"
	} else {
		r.Out.Host = r.In.Host
		r.Out.URL.Host = r.In.Host
	}
	r.Out.Proto = r.In.Proto
	if r.In.URL.Scheme == "" {
		r.Out.URL.Scheme = "http"
	} else {
		r.Out.URL.Scheme = r.In.URL.Scheme
	}
	r.Out.URL.Path = r.In.URL.Path
	r.Out = r.Out.WithContext(
		context.WithValue(r.Out.Context(), "simulate", cfg),
	)
}

func matchUrl(_ string, r *httputil.ProxyRequest, value any) bool {
	return (fmt.Sprint(value) == fmt.Sprint(r.In.URL.Path))
}

func matchJsonBody(uid string, r *httputil.ProxyRequest, value any) bool {
	if !strings.HasPrefix(r.In.Header.Get("Content-Type"), "application/json") {
		return false
	}
	bodyBuf := **acquireRequestBody(r, true)
	if len(bodyBuf) <= 0 {
		return false
	}
	if mapV, ok := value.(map[any]any); !ok {
		alog.Warnf("[%s]: match openai body need a map as parameter", uid)
		return false
	} else {
		var openAIobj map[string]any
		if err := json.Unmarshal(bodyBuf, &openAIobj); err != nil {
			alog.Errorf("[%s]: cannot unmarshal body\n\t%v", uid, err)
			return false
		}
		ret := common.MapSubset(openAIobj, mapV)
		return ret
	}
}

func matchHeader(uid string, r *httputil.ProxyRequest, value any) bool {
	if mapV, ok := value.(map[any]any); !ok {
		alog.Warnf("[%s]: match header need a map as parameter", uid)
		return false
	} else {
		for k, v := range mapV {
			keyStr := fmt.Sprint(k)
			if r.In.Header.Get(keyStr) != fmt.Sprint(v) {
				return false
			}
		}
		return true
	}
}

type _FnRouteAction = func(uid string, r *httputil.ProxyRequest, value any) bool

// level0 路由动作映射表
var MapOfRouteLevel0 map[string]_FnRouteAction = map[string]_FnRouteAction{
	"match-url":       matchUrl,
	"match-json-body": matchJsonBody,
	"match-header":    matchHeader,
}

// 路由处理
func doRoute(uid string, r *httputil.ProxyRequest, route []any) bool {
	itemLevel := 0
	for idx, item := range route {
		breakRoute := false
		if obj, ok := item.(map[any]any); ok {
			for key, value := range obj {
				switch key {
				case "route":
					itemLevel = 1
					if obj, ok := value.([]any); ok {
						if doRoute(uid, r, obj) {
							return true
						}
					} else {
						alog.Errorf("[%s] invalid route\n%v", uid, value)
						breakRoute = true
					}
				case "to":
					itemLevel = 2
					breakRoute = true
					if obj, ok := value.(map[any]any); ok {
						doTo(uid, r, obj)
					} else {
						alog.Errorf("[%s] configuration of \"to\" must be a map", uid)
					}
					return true
				case "simulate":
					itemLevel = 2
					breakRoute = true
					if obj, ok := value.(map[any]any); ok {
						doSimulate(uid, r, obj)
					} else {
						alog.Errorf("[%s] configuration of \"simulate\" must be a map", uid)
					}
					return true
				default:
					if itemLevel != 0 {
						breakRoute = true
						alog.Errorf("[%s]: (%d)%s is a level 0 action after level %d", uid, idx, key, itemLevel)
					} else {
						strKey := fmt.Sprint(key)
						neg := strings.HasPrefix(strKey, "not-")
						if neg {
							strKey = strKey[4:]
						}
						if fn, ok := MapOfRouteLevel0[strKey]; !ok {
							alog.Errorf("[%s] invalid route action %s", uid, strKey)
							breakRoute = true
						} else {
							breakRoute = !fn(uid, r, value)
							if neg {
								breakRoute = !breakRoute
							}
						}
					}
				}
			}
		}
		if breakRoute {
			break
		}
	}
	return false
}

func Run(cmd *cobra.Command, args []string, opts *RootCmdOpts) error {
	// 解析配置
	if err := parseConfigFile(opts.ConfigFile, opts); err != nil {
		return err
	}

	if opts.LogLevel != "" {
		alog.SetLevel(opts.LogLevel)
	}

	// 唯一顺序号
	uid := uint64(0)

	// 创建代理
	proxy := &httputil.ReverseProxy{}
	proxy.Rewrite = func(r *httputil.ProxyRequest) {
		// 得到并关联顺序号
		reqId := fmt.Sprintf("REQ-%x-%08x", atomic.AddUint64(&uid, 1), time.Now().UnixNano())
		r.Out = r.Out.WithContext(
			context.WithValue(r.Out.Context(), "$opts", opts),
		)
		r.Out = r.Out.WithContext(
			context.WithValue(r.Out.Context(), "reqId", reqId),
		)

		// 打印请求路径
		alog.Infof("收到请求[%s]: %s %s", reqId, r.In.Method, r.In.URL)

		// 打印请求的Header
		if opts.LogFlagsMap["request-header"] {
			alog.Infof("收到的请求Headers[%s]:", reqId)
			for key := range r.In.Header {
				alog.Infof("    %s: %s", key, r.In.Header.Get(key))
			}
		}

		// 打印请求的Body
		if opts.LogFlagsMap["request-body"] {
			bodyBytes := **acquireRequestBody(r, true)
			if len(bodyBytes) > 0 {
				if utf8.Valid(bodyBytes) {
					alog.Infof("收到请求正文[%s]:\n%s", reqId, string(bodyBytes))
				} else {
					alog.Infof("收到请求正文[%s] 无法按utf8字符串打印，长度%d", reqId, len(bodyBytes))
				}
			}
		}

		// 代理路由
		if !doRoute(reqId, r, opts.Route) {
			// 所有路由失败，进入兜底处理
			simulateCfg := map[any]any{
				"status": 404,
				"headers": map[any]any{
					"Content-Type":                     "application/json; charset=utf-8",
					"Transfer-Encoding":                "chunked",
					"Strict-Transport-Security":        "max-age=15724800; includeSubDomains",
					"Access-Control-Allow-Origin":      "*",
					"Access-Control-Allow-Credentials": "true",
					"Access-Control-Allow-Methods":     "OPTION,HEAD,GET,POST",
					"Access-Control-Allow-Headers":     "DNT,Keep-Alive,User-Agent,X-Requested-With,If-Modified-Since,Cache-Control,Content-Type,Range,Authorization",
					"Access-Control-Max-Age":           "1728000",
				},
				"body-text": `{"error":"unknown request path"}`,
			}
			doSimulate(reqId, r, simulateCfg)
		}
	}

	// 配置传输层，支持 SSE 和长连接
	proxy.Transport = CreateProxyTransport(&http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		MaxIdleConns:          100,
		MaxIdleConnsPerHost:   100,
		IdleConnTimeout:       90 * time.Second,
		DisableCompression:    true,
		DisableKeepAlives:     true,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
	})

	// 应该修改处理
	proxy.ModifyResponse = func(resp *http.Response) error {
		reqId := ""
		val := resp.Request.Context().Value("reqId")
		if strVal, ok := val.(string); ok {
			reqId = strVal
		}
		alog.Infof("从目标服务收到应答[%s], Content-Type: %s", reqId, resp.Header.Get("Content-Type"))
		if opts.LogFlagsMap["response-header"] {
			alog.Infof("应答的Headers[%s]:", reqId)
			for key := range resp.Header {
				alog.Infof("    %s: %s", key, resp.Header.Get(key))
			}
		}
		modifyCfg, _ := resp.Request.Context().Value("modify-response").(map[any]any)
		if modifyCfg != nil {
			if hdrs, ok := modifyCfg["headers"].(map[any]any); ok {
				for k, v := range hdrs {
					resp.Header.Set(fmt.Sprint(k), fmt.Sprint(v))
				}
			}
		}
		modifyBodyCfg, _ := modifyCfg["body"]
		if modifyBodyCfg != nil || opts.LogFlagsMap["response-body"] {
			if strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
				resp.Body = newSSEInterceptor(resp.Body, resp.Request.Context())
			} else {
				resp.Body = newNormalInterceptor(resp.Body, resp.Request.Context())
			}
		}
		return nil
	}

	proxy.ErrorHandler = func(w http.ResponseWriter, r *http.Request, err error) {
		reqId := "UNKNOWN"
		val := r.Context().Value("reqId")
		if strVal, ok := val.(string); ok {
			reqId = strVal
		}
		alog.Errorf("代理错误[%s]: %v", reqId, err)
		http.Error(w, "代理服务器错误", http.StatusBadGateway)
	}

	// 配置 HTTP Server
	srv := &http.Server{
		Addr:         opts.ListenAddr,
		Handler:      proxy,
		ReadTimeout:  opts.ReadTimeout,
		WriteTimeout: opts.WriteTimeout,
		IdleTimeout:  opts.IdleTimeout,
	}

	// 处理优雅关闭
	go func() {
		sigChan := make(chan os.Signal, 1)
		signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)
		<-sigChan
		alog.Info("正在关闭服务器...")

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		srv.Shutdown(ctx)
	}()

	alog.Infof("启动 NetProxy - Ver: %s - %s", common.Version, common.BuildTimeStamp)
	alog.Infof("监听地址: %s", opts.ListenAddr)

	if err := srv.ListenAndServe(); err != http.ErrServerClosed {
		alog.Errorf("服务运行出错: %v", err)
	}

	return nil
}

func parseDuration(s string, def time.Duration, tip string) time.Duration {
	if d, err := time.ParseDuration(s); err == nil {
		return d
	} else {
		alog.Warnf("解析 %s 失败，使用 %v 作为默认值", tip, def)
		return def
	}
}
