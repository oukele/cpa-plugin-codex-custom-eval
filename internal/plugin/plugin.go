// Package plugin 提供按 Codex 账号运行的自定义回复检测。管理端 RPC 桥接基于 Hao Wang 的 MIT 实现。
package plugin

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"
)

const (
	pluginID      = "cpa-codex-custom-eval"
	pluginVersion = "0.0.3"
	ABIVersion    = 1
	// rpcSchemaVersion is the version of CPA's plugin RPC contract, not of the state file.
	rpcSchemaVersion = 6
	managementBase   = "/v0/management/plugins/" + pluginID
	uiPath           = "/v0/resource/plugins/" + pluginID + "/ui"
)

// GitHub 构建时由发布脚本写入仓库信息，本地构建保留本地标识。
var (
	author     = "cpa-codex-custom-eval contributors"
	repository = "local:" + pluginID
	modulePath string
	hostCall   func(method string, payload any) (json.RawMessage, error)
)

func SetHost(call func(string, any) (json.RawMessage, error), path string) {
	hostCall = call
	modulePath = path
}

type Envelope struct {
	OK     bool            `json:"ok"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  *EnvelopeError  `json:"error,omitempty"`
}

type EnvelopeError struct {
	Code       string `json:"code"`
	Message    string `json:"message"`
	HTTPStatus int    `json:"http_status,omitempty"`
}

func (e *EnvelopeError) Error() string { return e.Code + ": " + e.Message }

type managementRequest struct {
	Method string `json:"Method"`
	Path   string `json:"Path"`
	Body   []byte `json:"Body"`
}

type managementResponse struct {
	StatusCode int         `json:"StatusCode"`
	Headers    http.Header `json:"Headers,omitempty"`
	Body       []byte      `json:"Body,omitempty"`
}

func HandleMethod(method string, request []byte) (response []byte) {
	defer func() {
		if recovered := recover(); recovered != nil {
			response = errorEnvelope("plugin_panic", "插件处理请求时发生异常", http.StatusInternalServerError)
		}
	}()
	switch method {
	case "plugin.register", "plugin.reconfigure":
		register()
		return okEnvelope(map[string]any{
			"schema_version": rpcSchemaVersion,
			"metadata": map[string]any{
				"Name":             pluginID,
				"Version":          pluginVersion,
				"Author":           author,
				"GitHubRepository": repository,
				"Logo":             "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString([]byte(logoSVG)),
				"ConfigFields":     []any{},
			},
			"capabilities": map[string]bool{"management_api": true},
		})
	case "management.register":
		registered := make([]map[string]string, len(routes))
		for i, r := range routes {
			registered[i] = map[string]string{"Method": r.method, "Path": managementBase + r.path, "Description": r.description}
		}
		return okEnvelope(map[string]any{
			"routes":    registered,
			"resources": []map[string]string{{"Path": uiPath, "Menu": "降智自定义检测", "Description": "按账号查看本次检测的原始回复"}},
		})
	case "management.handle":
		var req managementRequest
		if err := json.Unmarshal(request, &req); err != nil {
			return errorEnvelope("invalid_request", err.Error(), http.StatusBadRequest)
		}
		return okEnvelope(handleManagement(req))
	case "plugin.quiesce", "plugin.shutdown":
		Quiesce()
		return okEnvelope(map[string]any{})
	default:
		return errorEnvelope("unknown_method", "Unsupported plugin method: "+method, http.StatusNotFound)
	}
}

// 只有界面资源公开。所有账号、题库、任务和回复接口均交由 CPA 管理端鉴权。
type route struct {
	method, path, description string
	handle                    func([]byte) managementResponse
}

var routes = []route{
	{"GET", "/state", "读取题库、账号与当前进度", viewState},
	{"POST", "/save", "新增或编辑题目", saveQuestion},
	{"POST", "/delete", "删除题目", deleteQuestion},
	{"POST", "/run", "运行所选账号的检测", startBatch},
	{"POST", "/results", "读取本批次新返回的回复", batchResults},
	{"POST", "/release", "释放本批次的临时回复", releaseBatch},
	{"POST", "/stop", "停止当前批次", stopBatch},
}

func handleManagement(req managementRequest) managementResponse {
	path := strings.TrimRight(req.Path, "/")
	if req.Method == http.MethodGet && path == uiPath {
		return managementResponse{
			StatusCode: http.StatusOK,
			Headers: http.Header{
				"Content-Type":            {"text/html; charset=utf-8"},
				"Cache-Control":           {"no-store"},
				"X-Content-Type-Options":  {"nosniff"},
				"Content-Security-Policy": {"default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; connect-src 'self'; img-src data:; font-src data:; base-uri 'none'; form-action 'none'; frame-ancestors 'self'"},
			},
			Body: uiHTML,
		}
	}
	for _, r := range routes {
		if req.Method == r.method && path == managementBase+r.path {
			return r.handle(req.Body)
		}
	}
	return jsonError(http.StatusNotFound, "Route not found: "+req.Method+" "+req.Path)
}

func okEnvelope(v any) []byte {
	raw, err := json.Marshal(v)
	if err != nil {
		return errorEnvelope("encode_failed", err.Error(), http.StatusInternalServerError)
	}
	data, _ := json.Marshal(Envelope{OK: true, Result: raw})
	return data
}

func errorEnvelope(code, message string, status int) []byte {
	data, _ := json.Marshal(Envelope{Error: &EnvelopeError{Code: code, Message: message, HTTPStatus: status}})
	return data
}

func jsonResponse(status int, v any) managementResponse {
	body, err := json.Marshal(v)
	if err != nil {
		return jsonError(http.StatusInternalServerError, "编码响应失败："+err.Error())
	}
	return managementResponse{StatusCode: status, Headers: http.Header{"Content-Type": {"application/json; charset=utf-8"}, "Cache-Control": {"no-store"}}, Body: body}
}

func jsonError(status int, message string) managementResponse {
	return jsonResponse(status, map[string]any{"error": map[string]string{"message": message}})
}
