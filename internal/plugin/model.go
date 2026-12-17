package plugin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
)

const (
	modeLight = "light"
	modeCodex = "codex"
)

// 两种模式共用账号、模型和流式调用，仅改变请求上下文。
func buildRequest(mode, model, effort, prompt string) (any, http.Header, error) {
	if mode == modeCodex {
		return codexTurn(model, effort, prompt)
	}
	if mode != modeLight {
		return nil, nil, errors.New("未知请求模式")
	}
	request := map[string]any{
		"model": model, "stream": true, "store": false,
		"instructions": "You are a helpful assistant.",
		"input": []any{map[string]any{
			"type": "message", "role": "user",
			"content": []any{map[string]string{"type": "input_text", "text": prompt}},
		}},
	}
	if effort != "" {
		request["reasoning"] = map[string]string{"effort": effort}
	}
	return request, http.Header{"Accept": {"text/event-stream"}, "Content-Type": {"application/json"}}, nil
}

// ask 只向选定的 Codex 凭证发送一轮独立的文本请求。回复保留原始空白和换行。
func ask(ctx context.Context, authID, mode, model, effort, prompt string) (answer string, input, output int64, err error) {
	if err := ctx.Err(); err != nil {
		return "", 0, 0, err
	}
	if strings.TrimSpace(authID) == "" || strings.TrimSpace(model) == "" || strings.TrimSpace(prompt) == "" {
		return "", 0, 0, errors.New("请指定凭证、模型和题目")
	}
	request, headers, err := buildRequest(mode, model, effort, prompt)
	if err != nil {
		return "", 0, 0, err
	}
	// 工具 ID 使用原始 JSON 字节计算，避免 HTML 转义改变工具定义。
	var encoded bytes.Buffer
	encoder := json.NewEncoder(&encoded)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(request); err != nil {
		return "", 0, 0, errors.New("无法编码检测请求")
	}
	body := bytes.TrimSuffix(encoded.Bytes(), []byte("\n"))
	// 多个账号可能同时准备 Codex 上下文，停止后不再提交已完成编码的请求。
	if err := ctx.Err(); err != nil {
		return "", 0, 0, err
	}
	raw, err := hostCall("host.model.execute_stream", map[string]any{
		"entry_protocol": "openai-response", "exit_protocol": "openai-response",
		"model": model, "stream": true, "body": body,
		"headers":         headers,
		"forced_provider": "codex", "auth_id": authID,
	})
	if err != nil {
		return "", 0, 0, modelCallError(ctx, "发起检测失败", err)
	}
	var stream struct {
		ID string `json:"stream_id"`
	}
	if json.Unmarshal(raw, &stream) != nil || stream.ID == "" {
		return "", 0, 0, errors.New("CPA 未返回有效的响应流 ID")
	}

	// 关闭流能中断阻塞中的 stream_read。退出前等待关闭操作结束，避免插件卸载时仍有回调。
	args := map[string]string{"stream_id": stream.ID}
	closeStream := sync.OnceFunc(func() { _, _ = hostCall("host.model.stream_close", args) })
	defer closeStream()
	stop := context.AfterFunc(ctx, closeStream)
	defer stop()
	events, err := readModelEvents(ctx, args)
	if err != nil {
		return "", 0, 0, err
	}
	return parseModelEvents(events)
}

// 界面错误仅展示操作和状态码。上游原始错误可能包含认证信息、请求正文或内部地址。
func modelCallError(ctx context.Context, message string, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	var rejected *EnvelopeError
	if errors.As(err, &rejected) && rejected.HTTPStatus > 0 {
		return fmt.Errorf("%s（HTTP %d）", message, rejected.HTTPStatus)
	}
	return errors.New(message)
}

// 分别限制整条流和单条回答的内存占用，超限时明确报错。
func readModelEvents(ctx context.Context, args map[string]string) ([]byte, error) {
	const limit = 4 << 20
	var events []byte
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		raw, err := hostCall("host.model.stream_read", args)
		if err != nil {
			return nil, modelCallError(ctx, "读取模型响应失败", err)
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		var chunk struct {
			Payload []byte `json:"payload"`
			Error   string `json:"error"`
			Done    bool   `json:"done"`
		}
		if len(raw) > 2*limit || json.Unmarshal(raw, &chunk) != nil {
			return nil, errors.New("CPA 响应分块过大或格式错误")
		}
		if chunk.Error != "" {
			return nil, errors.New("模型响应流中断")
		}
		// CPA 可能逐行转发没有换行符的 SSE 字段，也可能在一行 JSON 内部分块。
		if len(events) > 0 && events[len(events)-1] != '\n' && len(chunk.Payload) > 0 {
			next := bytes.TrimLeft(chunk.Payload, " \t")
			if bytes.HasPrefix(next, []byte("data:")) || bytes.HasPrefix(next, []byte("event:")) {
				prev := bytes.TrimSpace(events[bytes.LastIndexByte(events, '\n')+1:])
				if bytes.HasPrefix(prev, []byte("event:")) || bytes.HasSuffix(prev, []byte("}")) {
					events = append(events, '\n')
				}
			}
		}
		if len(events)+len(chunk.Payload) > limit {
			return nil, errors.New("响应流超过 4 MiB，已中止")
		}
		events = append(events, chunk.Payload...)
		if chunk.Done {
			return events, nil
		}
	}
}

type modelItem struct {
	Type    string `json:"type"`
	Content []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"content"`
}

// 只提取最终消息正文。部分 Codex 流将消息放在 output_item.done，完成事件只附带用量。
func parseModelEvents(events []byte) (string, int64, int64, error) {
	var items []modelItem
	for line := range bytes.Lines(events) {
		data, ok := bytes.CutPrefix(bytes.TrimSpace(line), []byte("data:"))
		if !ok || bytes.Equal(bytes.TrimSpace(data), []byte("[DONE]")) {
			continue
		}
		var event struct {
			Type     string    `json:"type"`
			Item     modelItem `json:"item"`
			Response *struct {
				Status string          `json:"status"`
				Error  json.RawMessage `json:"error"`
				Output []modelItem     `json:"output"`
				Usage  struct {
					Input  int64 `json:"input_tokens"`
					Output int64 `json:"output_tokens"`
				} `json:"usage"`
			} `json:"response"`
		}
		if json.Unmarshal(data, &event) != nil {
			return "", 0, 0, errors.New("无法解析模型响应事件")
		}
		switch event.Type {
		case "response.output_item.done":
			items = append(items, event.Item)
		case "error":
			return "", 0, 0, errors.New("模型返回错误事件")
		case "response.completed", "response.failed", "response.incomplete":
			r := event.Response
			if r == nil {
				return "", 0, 0, errors.New("模型未提供最终响应")
			}
			in, out := r.Usage.Input, r.Usage.Output
			if event.Type != "response.completed" || (r.Status != "" && r.Status != "completed") || (len(r.Error) > 0 && string(r.Error) != "null") {
				return "", in, out, errors.New("模型未完成回答")
			}
			if len(r.Output) > 0 {
				items = r.Output
			}
			var answer strings.Builder
			for _, item := range items {
				if item.Type != "message" {
					continue
				}
				for _, part := range item.Content {
					if part.Type == "output_text" || part.Type == "text" {
						if answer.Len()+len(part.Text) > 32<<10 {
							return "", in, out, errors.New("回答超过 32 KiB，无法完整展示")
						}
						answer.WriteString(part.Text)
					}
				}
			}
			if strings.TrimSpace(answer.String()) == "" {
				for _, item := range items {
					if strings.HasSuffix(item.Type, "_call") {
						return "", in, out, errors.New("模型请求调用工具，插件未执行，未收到文本回答")
					}
				}
				return "", in, out, errors.New("模型未返回文本回答")
			}
			return answer.String(), in, out, nil
		}
	}
	return "", 0, 0, errors.New("响应流缺少完成事件")
}
