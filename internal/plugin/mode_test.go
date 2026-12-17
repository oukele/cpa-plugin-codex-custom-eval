package plugin

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// 用内存里的 CPA 回调检查两种模式实际发出的协议，避免消耗真实账号额度。
func TestRequestModes(t *testing.T) {
	original := hostCall
	t.Cleanup(func() { hostCall = original })
	const prompt = "  示例 <&>\n第二行  "
	var threads = make(map[string]bool)
	for _, tc := range []struct{ mode, effort string }{
		{modeLight, ""}, {modeLight, "low"}, {modeCodex, ""}, {modeCodex, "max"},
	} {
		t.Run(tc.mode+"-"+tc.effort, func(t *testing.T) {
			calls := 0
			hostCall = func(method string, value any) (json.RawMessage, error) {
				switch method {
				case "host.model.execute_stream":
					calls++
					args := value.(map[string]any)
					if args["auth_id"] != "fixture-account" || args["forced_provider"] != "codex" || args["model"] != "fixture-model" {
						t.Fatal("账号或模型错误")
					}
					var body struct {
						Model        string
						Instructions string
						Stream       bool
						Store        bool
						Input        []codexItem
						Reasoning    map[string]string
					}
					data := args["body"].([]byte)
					if err := json.Unmarshal(data, &body); err != nil {
						t.Fatal(err)
					}
					if !body.Stream || body.Store || body.Model != "fixture-model" || len(body.Input) == 0 || bytes.Contains(data, []byte("fixture-account")) {
						t.Fatal("请求包含错误的模型、存储设置或账号数据")
					}
					if effort, exists := body.Reasoning["effort"]; effort != tc.effort || exists != (tc.effort != "") {
						t.Fatal("推理强度设置错误")
					}
					last := body.Input[len(body.Input)-1]
					if last.Role != "user" || len(last.Content) != 1 || last.Content[0].Text != prompt {
						t.Fatal("题目原文被修改")
					}
					headers := args["headers"].(http.Header)
					thread := headers.Get("Thread-Id")
					if tc.mode == modeLight {
						if body.Instructions != "You are a helpful assistant." || len(body.Input) != 1 || thread != "" {
							t.Fatal("轻量模式出现额外上下文")
						}
					} else {
						if thread == "" || threads[thread] || headers.Get("X-OpenAI-Internal-Codex-Responses-Lite") != "true" {
							t.Fatal("Codex 请求必须使用独立线程和 Responses Lite")
						}
						threads[thread] = true
						if len(body.Input) < 5 || body.Input[0].Type != "additional_tools" || len(body.Input[0].Tools) == 0 || body.Input[1].Role != "developer" || !bytes.Contains(data, []byte("/home/user/workspace")) {
							t.Fatal("Codex 上下文不完整")
						}
					}
					return json.RawMessage(`{"stream_id":"fixture"}`), nil
				case "host.model.stream_read":
					event := `data: {"type":"response.completed","response":{"output":[{"type":"message","content":[{"type":"output_text","text":"  原文  "}]}]}}`
					return json.Marshal(map[string]any{"done": true, "payload": []byte(event)})
				case "host.model.stream_close":
					return nil, nil
				default:
					t.Fatalf("意外调用 %s", method)
					return nil, nil
				}
			}
			answer, _, _, err := ask(context.Background(), "fixture-account", tc.mode, "fixture-model", tc.effort, prompt)
			if err != nil || answer != "  原文  " || calls != 1 {
				t.Fatalf("单次检测异常 %q %v 请求数 %d", answer, err, calls)
			}
		})
	}
}

// 无效模式应在访问账号目录前被拒绝。工具请求不应触发后续执行。
func TestModeValidationAndToolReply(t *testing.T) {
	resp := startBatch([]byte(`{"account_ids":["fixture"],"mode":"unknown","model":"example"}`))
	if resp.StatusCode != 400 || !bytes.Contains(resp.Body, []byte("模式")) {
		t.Fatal("未拒绝错误的请求模式")
	}
	_, _, _, err := parseModelEvents([]byte(`data: {"type":"response.completed","response":{"output":[{"type":"function_call"}]}}`))
	if err == nil || !strings.Contains(err.Error(), "工具") {
		t.Fatal("工具请求未单独提示")
	}
}
