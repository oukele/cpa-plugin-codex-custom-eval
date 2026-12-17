package plugin

import (
	"encoding/json"
	"slices"
	"time"
)

// 临时回复独立于题库。只保留一个批次，页面确认收到后立即放开对应文本。
type reply struct {
	AccountID   string `json:"account_id"`
	AccountName string `json:"account_name"`
	Attempt     int    `json:"attempt"`
	Status      string `json:"status"`
	Answer      string `json:"answer"`
	Error       string `json:"error"`
	Input       int64  `json:"input"`
	Output      int64  `json:"output"`
	DurationMS  int64  `json:"duration_ms"`
}

var (
	pending []reply
	cleanup *time.Timer
)

// 由下一次请求确认页面已收到的条数。网络中断后重发相同偏移量仍能补取相同回复。
func batchResults(body []byte) managementResponse {
	var req struct {
		Batch  string `json:"batch"`
		Offset int    `json:"offset"`
	}
	if json.Unmarshal(body, &req) != nil || req.Batch == "" || req.Offset < 0 {
		return jsonError(400, "批次或接收位置无效")
	}
	mu.Lock()
	first := current.Done - len(pending)
	if current.Batch != req.Batch || req.Offset < first {
		mu.Unlock()
		return jsonError(410, "该批次的临时回复已释放")
	}
	if req.Offset > current.Done {
		mu.Unlock()
		return jsonError(400, "接收位置超过当前完成数")
	}
	pending = slices.Delete(pending, 0, req.Offset-first)
	// 使用独立切片，避免发送时与下次请求清理数组并发冲突。
	items := append([]reply{}, pending...)
	progress := progressLocked()
	mu.Unlock()
	return jsonResponse(200, map[string]any{"job": progress, "results": items})
}

// 页面已收到完整批次，可以立即回收。迟到的释放请求不影响其他页面新开的批次。
func releaseBatch(body []byte) managementResponse {
	var req struct {
		Batch string `json:"batch"`
	}
	if json.Unmarshal(body, &req) != nil || req.Batch == "" {
		return jsonError(400, "批次编号无效")
	}
	mu.Lock()
	defer mu.Unlock()
	if current.Batch == req.Batch {
		if current.Running {
			return jsonError(409, "请等待批次结束再释放回复")
		}
		clearBatchLocked()
	}
	return jsonResponse(200, map[string]bool{"ok": true})
}

// 页面关闭或断网时，完成两分钟后释放无人接收的回复。旧计时器不得清理新批次。
func scheduleCleanupLocked(batch string) {
	cleanup = time.AfterFunc(2*time.Minute, func() {
		mu.Lock()
		defer mu.Unlock()
		if current.Batch == batch {
			clearBatchLocked()
		}
	})
}

func clearBatchLocked() {
	if cleanup != nil {
		cleanup.Stop()
		cleanup = nil
	}
	pending = nil
	current = job{}
}
