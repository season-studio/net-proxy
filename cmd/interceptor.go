package cmd

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"

	"github.com/season-studio/net-proxy/common/alog"
)

func printBody(buf []byte, leadTip string, reqId string, opts *RootCmdOpts) {
	if opts.LogFlagsMap["response-body"] {
		if len(buf) > 0 {
			if utf8.Valid(buf) {
				alog.Infof("%s[%s]: \n%s", leadTip, reqId, string(buf))
			} else {
				alog.Infof("%s[%s]: 长度 = %d, 非utf-8字符串", leadTip, reqId, len(buf))
			}
		}
	}
}

func normalizeOpenChatCompletionsMessage(data []byte, _ string, _ any) []byte {
	var obj map[string]any
	if err := json.Unmarshal(data, &obj); err != nil {
		alog.Errorf("JSON 解析错误: %v", err)
	} else {
		if choices, ok := obj["choices"].([]any); ok {
			if len(choices) > 0 {
				hasMessage := false
				for _, choice := range choices {
					if chMap, ok := choice.(map[string]any); ok {
						msg, delta := chMap["delta"].(map[string]any)
						if !delta {
							msg, _ = chMap["message"].(map[string]any)
							if msg != nil {
								hasMessage = true
							}
						}
						if msg != nil {
							// 规范化思考内容的输出字段
							if msg["reasoning_content"] != nil && msg["reasoning"] == nil {
								msg["reasoning"] = msg["reasoning_content"]
							}
							// 不存在的内容不需要保留
							if delta {
								if msg["function_calls"] == nil {
									delete(msg, "function_calls")
								}
								if msg["tool_calls"] == nil {
									delete(msg, "tool_calls")
								}
							}
						}
					}
				}
				if !hasMessage {
					// delta模式中，如果有choice的时候，不应该有usage，避免有的客户端会出错
					delete(obj, "usage")
				}
			}
		}
		if newLineBuff, err := json.Marshal(obj); err != nil {
			alog.Errorf("JSON 序列化错误: %v", err)
		} else {
			return newLineBuff
		}
	}
	return data
}

type TFnModifyResponseBody = func([]byte, string, any) []byte

var MapOfModifyResponseBodyFn = map[string]TFnModifyResponseBody{
	"normalize-openai-chat-completions": normalizeOpenChatCompletionsMessage,
}

func invokeModifyBody(data []byte, uid string, items []any) []byte {
	for _, item := range items {
		if obj, ok := item.(map[any]any); ok {
			for k, v := range obj {
				if fn, ok := MapOfModifyResponseBodyFn[fmt.Sprint(k)]; ok {
					data = fn(data, uid, v)
				}
			}
		}
	}
	return data
}

// 包装器: 非SSE的响应修改器
type normalInterceptor struct {
	rc         io.ReadCloser
	opts       *RootCmdOpts
	reqId      string
	totalBytes []byte
}

func newNormalInterceptor(rc io.ReadCloser, ctx context.Context) *normalInterceptor {
	opts, _ := ctx.Value("$opts").(*RootCmdOpts)
	reqId, _ := ctx.Value("reqId").(string)
	modifyCfg, _ := ctx.Value("modify-response").(map[any]any)
	modifyBodyCfg, _ := modifyCfg["body"].([]any)
	var totalBytes []byte = nil
	if modifyBodyCfg != nil {
		// 如果有修改内容的配置，则要一次性读完所有内容
		if buf, err := io.ReadAll(rc); err != nil {
			alog.Errorf("[%s] Read response fail:\n\t%v", reqId, err)
			totalBytes = make([]byte, 0)
		} else {
			// 进行内容修改操作
			printBody(buf, "目标服务的原始应答正文", reqId, opts)
			buf = invokeModifyBody(buf, reqId, modifyBodyCfg)
			printBody(buf, "修订后的应答正文", reqId, opts)
			rc = io.NopCloser(bytes.NewReader(buf))
		}
	} else {
		totalBytes = make([]byte, 0)
	}
	return &normalInterceptor{
		rc:         rc,
		opts:       opts,
		reqId:      reqId,
		totalBytes: totalBytes,
	}
}

func (s *normalInterceptor) Read(p []byte) (int, error) {
	c, err := s.rc.Read(p)
	if c > 0 && err == nil && s.opts.LogFlagsMap["response-body"] && s.totalBytes != nil {
		s.totalBytes = append(s.totalBytes, p[:c]...)
	}
	return c, err
}

func (s *normalInterceptor) Close() error {
	if s.totalBytes != nil {
		printBody(s.totalBytes, "应答正文", s.reqId, s.opts)
	}
	return s.rc.Close()
}

// 包装器：逐行读取 SSE 响应并修改
type sseScannerInterceptor struct {
	rc            io.ReadCloser
	reader        *bufio.Scanner
	buffer        *bytes.Buffer
	opts          *RootCmdOpts
	reqId         string
	modifyBodyCfg []any
}

func newSSEInterceptor(rc io.ReadCloser, ctx context.Context) *sseScannerInterceptor {
	opts, _ := ctx.Value("$opts").(*RootCmdOpts)
	scanner := bufio.NewScanner(rc) // SSE 行通常不会太长，默认 bufio.Scanner 足够
	reqId, _ := ctx.Value("reqId").(string)
	modifyCfg, _ := ctx.Value("modify-response").(map[any]any)
	modifyBodyCfg, _ := modifyCfg["body"].([]any)
	return &sseScannerInterceptor{
		rc:            rc,
		reader:        scanner,
		buffer:        &bytes.Buffer{},
		opts:          opts,
		reqId:         reqId,
		modifyBodyCfg: modifyBodyCfg,
	}
}

func (s *sseScannerInterceptor) Read(p []byte) (int, error) {
	// 如果 buffer 已经有数据，先输出
	if s.buffer.Len() > 0 {
		return s.buffer.Read(p)
	}

	// 按行读取
	if s.reader.Scan() {
		line := s.reader.Text()

		// 示例：对 data 行做替换
		if strings.HasPrefix(line, "data:") {
			if !strings.HasSuffix(line, "[DONE]") && s.modifyBodyCfg != nil {
				buf := invokeModifyBody([]byte(line[5:]), s.reqId, s.modifyBodyCfg)
				line = "data: " + string(buf)
			}
			if s.opts.LogFlagsMap["response-body"] {
				alog.Infof("SSE Chunk[%s]: %s", s.reqId, line)
			}
		}

		// 写入 buffer，保持 SSE 格式（行+换行）
		s.buffer.WriteString(line + "\n")
		return s.buffer.Read(p)
	}

	// 检查错误或 EOF
	if err := s.reader.Err(); err != nil {
		return 0, err
	}
	return 0, io.EOF
}

func (s *sseScannerInterceptor) Close() error {
	return s.rc.Close()
}
