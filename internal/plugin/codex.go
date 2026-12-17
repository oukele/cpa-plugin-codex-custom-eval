package plugin

import (
	"bytes"
	"crypto/rand"
	"crypto/sha1"
	_ "embed"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"
)

// Codex 首轮上下文及消息编码改编自 Hao Wang 的 cpa-codex-candy-eval v0.4.8（MIT）。
// 使用固定示例环境，避免把 CPA 服务所在机器的工作目录、文件或凭证发给模型。
const codexEnvironment = `<environment_context>
  <cwd>/home/user/workspace</cwd>
  <shell>bash</shell>
  <current_date>%s</current_date>
  <timezone>Etc/UTC</timezone>
  <filesystem><workspace_roots><root>/home/user/workspace</root></workspace_roots></filesystem>
</environment_context>`

// 按内容类型标记基础指令、环境与用户题目。
type codexText struct {
	Kind string `json:"kind"`
	Text string `json:"text"`
}

//go:embed data/codex_context.json
var codexContextJSON []byte

type contextTemplate struct {
	Tools            json.RawMessage `json:"tools"`
	BaseInstructions string          `json:"base_instructions"`
	Messages         []struct {
		Role    string      `json:"role"`
		Content []codexText `json:"content"`
	} `json:"messages"`
}

// 仅在首次选择 Codex 模式时解码。模板异常直接报告，避免改变本轮测试所用的上下文。
var loadTemplate = sync.OnceValues(func() (contextTemplate, error) {
	var template contextTemplate
	if json.Unmarshal(codexContextJSON, &template) != nil || template.BaseInstructions == "" || len(template.Messages) == 0 || len(template.Tools) == 0 {
		return contextTemplate{}, errors.New("内嵌 Codex 上下文无效")
	}
	var tools bytes.Buffer
	if err := json.Compact(&tools, template.Tools); err != nil {
		return contextTemplate{}, err
	}
	template.Tools = tools.Bytes()
	return template, nil
})

type codexItem struct {
	Type     string             `json:"type"`
	ID       string             `json:"id"`
	Role     string             `json:"role"`
	Tools    json.RawMessage    `json:"tools,omitempty"`
	Content  []codexContent     `json:"content,omitempty"`
	Metadata *codexItemMetadata `json:"internal_chat_message_metadata_passthrough,omitempty"`
}

type codexContent struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type codexItemMetadata struct {
	TurnID           string   `json:"turn_id,omitempty"`
	CreateTime       float64  `json:"create_time,omitempty"`
	ContentItemKinds []string `json:"content_item_kinds"`
}

type codexReasoning struct {
	Effort  string `json:"effort,omitempty"`
	Context string `json:"context"`
}

// 每次测试使用独立的会话标识。工具只作为输入上下文，插件不执行工具或追加对话。
func codexTurn(model, effort, prompt string) (any, http.Header, error) {
	template, err := loadTemplate()
	if err != nil {
		return nil, nil, err
	}
	now := time.Now()
	thread, turnID := uuidV7(), uuidV7().String()
	threadID := thread.String()
	created := float64(now.UnixMicro()) / 1e6
	space := uuidV5(uuidOID, []byte(threadID))
	input := []codexItem{
		{Type: "additional_tools", ID: "at_" + uuidV5(space, template.Tools).String(), Role: "developer", Tools: template.Tools},
		codexMessage("msg_"+uuidV5(space, []byte(template.BaseInstructions)).String(), "developer", "", 0,
			codexText{"model.base_instructions", template.BaseInstructions}),
	}
	for _, message := range template.Messages {
		input = append(input, codexMessage("msg_"+uuidV7().String(), message.Role, turnID, created, message.Content...))
	}
	input = append(input,
		codexMessage("msg_"+uuidV7().String(), "user", turnID, created,
			codexText{"environments.environment_context", fmt.Sprintf(codexEnvironment, now.UTC().Format(time.DateOnly))}),
		codexMessage("msg_"+uuidV7().String(), "user", turnID, created, codexText{"user.text", prompt}),
	)
	// 保留 Responses Lite 的消息结构，由 CPA 使用本次选中的账号发起请求。
	body := map[string]any{
		"model": model, "input": input, "store": false, "stream": true,
		"reasoning": codexReasoning{effort, "all_turns"}, "text": map[string]string{"verbosity": "low"},
		"tool_choice": "auto", "parallel_tool_calls": false, "include": []string{"reasoning.encrypted_content"},
		"prompt_cache_key": threadID, "client_metadata": map[string]string{
			"thread_id": threadID, "session_id": threadID, "turn_id": turnID, "root_turn_id": turnID,
		},
	}
	headers := http.Header{
		"Accept": {"text/event-stream"}, "Content-Type": {"application/json"},
		"Session-Id": {threadID}, "Thread-Id": {threadID}, "X-Client-Request-Id": {turnID},
		"X-Openai-Internal-Codex-Responses-Lite": {"true"},
	}
	return body, headers, nil
}

func codexMessage(id, role, turnID string, created float64, parts ...codexText) codexItem {
	metadata := &codexItemMetadata{TurnID: turnID, CreateTime: created}
	item := codexItem{Type: "message", ID: id, Role: role, Metadata: metadata}
	for _, part := range parts {
		item.Content = append(item.Content, codexContent{"input_text", part.Text})
		metadata.ContentItemKinds = append(metadata.ContentItemKinds, part.Kind)
	}
	return item
}

type uuid [16]byte

// 按 RFC 9562 在当前线程内为相同的工具与指令生成稳定的消息 ID。
var uuidOID = uuid{0x6b, 0xa7, 0xb8, 0x12, 0x9d, 0xad, 0x11, 0xd1, 0x80, 0xb4, 0x00, 0xc0, 0x4f, 0xd4, 0x30, 0xc8}

func newUUID(b []byte, version byte) (id uuid) {
	copy(id[:], b)
	id[6] = id[6]&0x0f | version<<4
	id[8] = id[8]&0x3f | 0x80
	return id
}

func uuidV5(space uuid, name []byte) uuid {
	sum := sha1.Sum(append(space[:], name...))
	return newUUID(sum[:], 5)
}

func uuidV7() uuid {
	var b [16]byte
	binary.BigEndian.PutUint64(b[:], uint64(time.Now().UnixMilli())<<16)
	_, _ = rand.Read(b[6:])
	return newUUID(b[:], 7)
}

func (id uuid) String() string {
	return fmt.Sprintf("%x-%x-%x-%x-%x", id[:4], id[4:6], id[6:8], id[8:10], id[10:])
}
