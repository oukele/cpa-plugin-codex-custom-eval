package plugin

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
)

const batchLimit = 500

type account struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Disabled    bool     `json:"disabled"`
	Unavailable bool     `json:"unavailable"`
	Models      []string `json:"models"`
}
type job struct {
	Batch            string   `json:"batch"`
	Total            int      `json:"total"`
	Done             int      `json:"done"`
	Running          bool     `json:"running"`
	Stopping         bool     `json:"stopping"`
	Error            string   `json:"error"`
	AccountID        string   `json:"account_id"`
	ActiveAccountIDs []string `json:"active_account_ids"`
}

// 锁内复制活动账号，避免解锁后编码进度时读到下一轮变更。旧页面仍能看到一个在测账号。
func progressLocked() job {
	progress := current
	progress.ActiveAccountIDs = append([]string{}, current.ActiveAccountIDs...)
	if len(progress.ActiveAccountIDs) > 0 {
		progress.AccountID = progress.ActiveAccountIDs[0]
	}
	return progress
}

// 只从宿主读取账号标识、状态和模型目录。模型目录按账号关联，避免把其他账号支持的模型用于当前账号。
func catalog() ([]account, []string, error) {
	var list struct {
		Files []struct {
			account
			Provider       string    `json:"provider"`
			NextRetryAfter time.Time `json:"next_retry_after"`
		} `json:"files"`
	}
	raw, err := hostCall("host.auth.list", struct{}{})
	if err != nil || json.Unmarshal(raw, &list) != nil || list.Files == nil {
		return nil, nil, errors.New("无法读取 CPA 账号列表")
	}
	var directory struct {
		Credentials []struct {
			ID       string   `json:"id"`
			Provider string   `json:"provider"`
			Models   []string `json:"models"`
		} `json:"credentials"`
	}
	raw, err = hostCall("host.auth.models", struct{}{})
	if err != nil || json.Unmarshal(raw, &directory) != nil || directory.Credentials == nil {
		return nil, nil, errors.New("无法读取 CPA 模型目录")
	}
	byID := map[string][]string{}
	for _, entry := range directory.Credentials {
		if strings.EqualFold(entry.Provider, "codex") {
			// 文本检测沿用糖果插件的过滤规则，列表和提交校验共用过滤后的账号模型目录。
			byID[entry.ID] = slices.DeleteFunc(entry.Models, func(id string) bool {
				return strings.Contains(strings.ToLower(id), "image")
			})
		}
	}
	accounts := []account{}
	models := []string{}
	for _, f := range list.Files {
		if !strings.EqualFold(f.Provider, "codex") {
			continue
		}
		if strings.TrimSpace(f.ID) == "" {
			return nil, nil, errors.New("CPA 返回了缺少标识的 Codex 账号")
		}
		a := f.account
		if a.Name == "" {
			a.Name = a.ID
		}
		if !f.NextRetryAfter.IsZero() && time.Now().After(f.NextRetryAfter) {
			a.Unavailable = false
		}
		// 空数组表示该账号当前没有可用于文本检测的模型。
		a.Models = byID[a.ID]
		if a.Models == nil {
			a.Models = []string{}
		}
		accounts = append(accounts, a)
		if !a.Disabled && !a.Unavailable {
			models = append(models, a.Models...)
		}
	}
	slices.Sort(models)
	return accounts, slices.Compact(models), nil
}

// 常规刷新只返回进度。回复单独按批次拉取，避免刷新页面时重新显示已读内容。
func viewState(_ []byte) managementResponse {
	accounts, models, err := catalog()
	if err != nil {
		return jsonError(502, err.Error())
	}
	mu.Lock()
	snapshot, progress, issue := db, progressLocked(), loadErr
	mu.Unlock()
	if issue != nil {
		return jsonError(500, "检测数据加载失败："+issue.Error())
	}
	return jsonResponse(200, struct {
		state
		Accounts []account `json:"accounts"`
		Models   []string  `json:"models"`
		Job      job       `json:"job"`
	}{snapshot, accounts, models, progress})
}

type runRequest struct {
	Revision    int      `json:"revision"`
	QuestionID  string   `json:"question_id"`
	AccountIDs  []string `json:"account_ids"`
	Model       string   `json:"model"`
	Effort      string   `json:"effort"`
	Mode        string   `json:"mode"`
	Repeat      *int     `json:"repeat"`
	Concurrency *int     `json:"concurrency"`
}

// 全批校验通过后才开始计费请求。空选择、重复账号和不支持的模型均明确拒绝。
func startBatch(body []byte) managementResponse {
	// 旧页面未传并发数时沿用串行检测。显式传入 null 或超出范围的值均拒绝。
	serial := 1
	req := runRequest{Concurrency: &serial}
	if json.Unmarshal(body, &req) != nil {
		return jsonError(400, "检测参数格式无效，每账号次数和并发账号数须为整数")
	}
	if req.Concurrency == nil || *req.Concurrency < 1 || *req.Concurrency > 10 {
		return jsonError(400, "并发账号数须为 1–10 的整数")
	}
	if len(req.AccountIDs) == 0 {
		return jsonError(400, "请选择要检测的账号")
	}
	// 旧版页面的请求没有 mode，继续按原来的轻量模式处理。
	if req.Mode == "" {
		req.Mode = modeLight
	}
	if req.Mode != modeLight && req.Mode != modeCodex {
		return jsonError(400, "请选择有效的请求模式")
	}
	req.Model = strings.TrimSpace(req.Model)
	// 与糖果插件一致，none 表示由 CPA 决定推理强度。原有空值请求也不指定强度。
	req.Effort = strings.TrimSpace(req.Effort)
	if req.Effort == "none" {
		req.Effort = ""
	}
	if req.Model == "" || !slices.Contains([]string{"", "low", "medium", "high", "xhigh", "max"}, req.Effort) {
		return jsonError(400, "请选择有效的模型和推理强度")
	}
	accounts, _, err := catalog()
	if err != nil {
		return jsonError(502, err.Error())
	}
	indexed := map[string]account{}
	for _, a := range accounts {
		indexed[a.ID] = a
	}
	selected := make([]account, 0, len(req.AccountIDs))
	for _, id := range req.AccountIDs {
		a, ok := indexed[id]
		if !ok || a.Disabled || a.Unavailable {
			return jsonError(409, "所选账号已不可用或重复，请刷新后重新选择")
		}
		if !slices.Contains(a.Models, req.Model) {
			return jsonError(400, fmt.Sprintf("账号 %s 的模型目录中没有 %s", a.Name, req.Model))
		}
		selected = append(selected, a)
		delete(indexed, id)
	}
	mu.Lock()
	defer mu.Unlock()
	if fail := readyLocked(req.Revision); fail != nil {
		return *fail
	}
	i := indexOf(req.QuestionID)
	if i < 0 {
		return jsonError(404, "请选择有效题目")
	}
	q := db.Questions[i]
	// 仅覆盖本批次的题目副本。旧页面未传次数时沿用题库设置，显式传入的次数仍须通过校验。
	if req.Repeat != nil {
		q.Repeat = *req.Repeat
	}
	if err := q.validate(); err != nil {
		return jsonError(400, err.Error())
	}
	total := len(selected) * q.Repeat
	if total > batchLimit {
		return jsonError(400, "单批次最多 500 次，请减少账号或次数后分批运行")
	}
	clearBatchLocked()
	current = job{Batch: rand.Text(), Total: total, Running: true}
	ctx, cancel := context.WithCancel(context.Background())
	cancelRun = cancel
	workers.Add(1)
	go runBatch(ctx, selected, req, q)
	return jsonResponse(202, map[string]any{"ok": true, "batch": current.Batch})
}

// 每个工作协程领完一个账号的全部轮次后立即补位。所有请求退出后才允许新批次或卸载。
func runBatch(ctx context.Context, accounts []account, req runRequest, q question) {
	defer workers.Done()
	var group sync.WaitGroup
	for range min(*req.Concurrency, len(accounts)) {
		group.Add(1)
		go func() {
			defer group.Done()
			for {
				// 领取账号和停止批次共用同一把锁，发起请求时不持锁。
				mu.Lock()
				if ctx.Err() != nil || len(accounts) == 0 {
					mu.Unlock()
					return
				}
				a := accounts[0]
				accounts = accounts[1:]
				current.ActiveAccountIDs = append(current.ActiveAccountIDs, a.ID)
				mu.Unlock()
				runAccount(ctx, a, req, q)
			}
		}()
	}
	group.Wait()
	mu.Lock()
	defer mu.Unlock()
	current.Running = false
	current.Stopping = false
	cancelRun()
	cancelRun = nil
	scheduleCleanupLocked(current.Batch)
}

// 同一账号依次执行。异常只在当前协程内捕获，并通知整个批次取消其余请求。
func runAccount(ctx context.Context, a account, req runRequest, q question) {
	defer func() {
		mu.Lock()
		defer mu.Unlock()
		current.ActiveAccountIDs = slices.DeleteFunc(current.ActiveAccountIDs, func(id string) bool { return id == a.ID })
		if recover() != nil {
			current.Error = "批次发生异常，已停止后续请求"
			current.Stopping = true
			cancelRun()
		}
	}()
	for attempt := 1; attempt <= q.Repeat && ctx.Err() == nil; attempt++ {
		r := runAttempt(ctx, a, req, q, attempt)
		// 按完成顺序追加，回复和接收偏移量在同一临界区内更新。
		mu.Lock()
		pending = append(pending, r)
		current.Done++
		mu.Unlock()
	}
}

// 每轮独立计时。批次取消会同时关闭所有在途响应流，单次超时只影响当前请求。
func runAttempt(ctx context.Context, a account, req runRequest, q question, attempt int) reply {
	started := time.Now()
	r := reply{AccountID: a.ID, AccountName: a.Name, Attempt: attempt}
	turn, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	answer, in, out, err := ask(turn, a.ID, req.Mode, req.Model, req.Effort, q.Prompt)
	cause := turn.Err()
	r.DurationMS = time.Since(started).Milliseconds()
	r.Answer, r.Input, r.Output = answer, in, out
	switch {
	case errors.Is(cause, context.Canceled):
		r.Status = "cancelled"
	case errors.Is(cause, context.DeadlineExceeded):
		r.Status, r.Error = "error", "检测超时"
	case err != nil:
		r.Status, r.Error = "error", err.Error()
	default:
		r.Status = "ok"
	}
	return r
}

// 用批次编号校验停止请求，避免旧页面误停另一个批次。
func stopBatch(body []byte) managementResponse {
	var req struct {
		Batch string `json:"batch"`
	}
	if json.Unmarshal(body, &req) != nil {
		return jsonError(400, "批次编号无效")
	}
	mu.Lock()
	defer mu.Unlock()
	if !current.Running || current.Batch != req.Batch {
		return jsonError(409, "批次已结束，请刷新")
	}
	current.Stopping = true
	cancelRun()
	return jsonResponse(200, map[string]bool{"ok": true})
}
