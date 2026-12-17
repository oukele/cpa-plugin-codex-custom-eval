package plugin

import (
	"encoding/json"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"
)

// 模拟 CPA 的独立响应流。由测试指定返回顺序，停止检测时由 stream_close 解除阻塞。
func TestBatchConcurrency(t *testing.T) {
	t.Setenv("CPA_CODEX_CUSTOM_EVAL_DATA_DIR", t.TempDir())
	register()
	original := hostCall
	quit := make(chan struct{})
	t.Cleanup(func() {
		close(quit)
		Quiesce()
		hostCall = original
		db, dataFile, loadErr = state{}, "", nil
	})

	var list []map[string]any
	for _, id := range []string{"a", "b", "c", "d"} {
		list = append(list, map[string]any{"id": id, "models": []string{"demo"}, "provider": "codex"})
	}
	type stream struct {
		id   string
		done chan struct{}
	}
	var streams sync.Map
	started := make(chan stream, 8)
	hostCall = func(method string, value any) (json.RawMessage, error) {
		switch method {
		case "host.auth.list", "host.auth.models":
			return json.Marshal(map[string]any{"files": list, "credentials": list})
		case "host.model.execute_stream":
			id := value.(map[string]any)["auth_id"].(string)
			if _, exists := streams.LoadOrStore(id, make(chan struct{})); exists {
				t.Errorf("账号 %s 出现重叠请求", id)
			}
			return json.Marshal(map[string]string{"stream_id": id})
		case "host.model.stream_read":
			id := value.(map[string]string)["stream_id"]
			closed, _ := streams.Load(id)
			s := stream{id, make(chan struct{})}
			started <- s
			select {
			case <-s.done:
			case <-closed.(chan struct{}):
			case <-quit:
			}
			event := `data: {"type":"response.completed","response":{"output":[{"type":"message","content":[{"type":"output_text","text":"ok"}]}]}}`
			return json.Marshal(map[string]any{"done": true, "payload": []byte(event)})
		case "host.model.stream_close":
			ch, ok := streams.LoadAndDelete(value.(map[string]string)["stream_id"])
			if ok {
				close(ch.(chan struct{}))
			}
			return nil, nil
		}
		return nil, fmt.Errorf("意外调用 %s", method)
	}

	const body = `{"revision":1,"question_id":"ciallo","repeat":2,"account_ids":["a","b","c","d"],"model":"demo"`
	for _, invalid := range []string{"0", "-1", "11", "1.5", "null", `"2"`} {
		if resp := startBatch([]byte(body + `,"concurrency":` + invalid + "}")); resp.StatusCode != 400 {
			t.Fatalf("未拒绝并发账号数 %s，响应 %s", invalid, resp.Body)
		}
	}

	// 旧页面只启动一个账号。并发数为 2 时，让 b 先结束，c 应立即补位，不等 a 完成。
	const allAccounts = `,"concurrency":10,"mode":"codex"`
	for _, option := range []string{"", `,"concurrency":2`, allAccounts} {
		resp := startBatch([]byte(body + option + "}"))
		if resp.StatusCode != 202 {
			t.Fatal(string(resp.Body))
		}
		var batch struct{ Batch string }
		if json.Unmarshal(resp.Body, &batch) != nil || batch.Batch == "" {
			t.Fatal("缺少检测批次")
		}
		next := func() stream {
			t.Helper()
			select {
			case s := <-started:
				return s
			case <-time.After(3 * time.Second):
				t.Fatal("等待模拟请求超时")
				return stream{}
			}
		}
		check := func(offset int, activeIDs, results []string) {
			t.Helper()
			var page struct {
				Job struct {
					IDs     []string `json:"active_account_ids"`
					Running bool
					Done    int
				}
				Results []reply
			}
			data, _ := json.Marshal(map[string]any{"batch": batch.Batch, "offset": offset})
			got := batchResults(data)
			if json.Unmarshal(got.Body, &page) != nil || got.StatusCode != 200 {
				t.Fatal(string(got.Body))
			}
			slices.Sort(page.Job.IDs)
			var actual []string
			for _, r := range page.Results {
				actual = append(actual, fmt.Sprintf("%s%d-%s", r.AccountID, r.Attempt, r.Status))
			}
			// 停止时多个流同时返回，取消结果的先后顺序不固定。
			if !page.Job.Running {
				slices.Sort(actual)
			}
			if !slices.Equal(activeIDs, page.Job.IDs) || page.Job.Running != (len(activeIDs) > 0) ||
				page.Job.Done != offset+len(results) || !slices.Equal(actual, results) {
				t.Fatalf("进度或回复与预期不符 %s", got.Body)
			}
		}
		// 并发上限大于账号数量时，四个账号各占一个位置，完成两轮后正常收尾。
		if option == allAccounts {
			for range 2 {
				round := []stream{next(), next(), next(), next()}
				for _, s := range round {
					close(s.done)
				}
			}
			workers.Wait()
			check(0, nil, []string{"a1-ok", "a2-ok", "b1-ok", "b2-ok", "c1-ok", "c2-ok", "d1-ok", "d2-ok"})
			continue
		}
		a := next()
		want := []string{"a1-cancelled"}
		offset := 0
		if option == "" {
			check(0, []string{"a"}, nil)
		} else {
			b := next()
			if a.id == "b" {
				a, b = b, a
			}
			check(0, []string{"a", "b"}, nil)
			close(b.done)
			b = next()
			close(a.done)
			if next().id != "a" {
				t.Fatal("账号 a 的第二轮未按顺序启动")
			}
			close(b.done)
			if next().id != "c" {
				t.Fatal("空闲位置未交给下一个账号")
			}
			check(0, []string{"a", "c"}, []string{"b1-ok", "a1-ok", "b2-ok"})
			offset = 3
			want = []string{"a2-cancelled", "c1-cancelled"}
		}
		// 已启动的请求全部取消，队列中剩余的账号和轮次不再发起。
		if stop := stopBatch(resp.Body); stop.StatusCode != 200 {
			t.Fatal(string(stop.Body))
		}
		finished := make(chan struct{})
		go func() {
			workers.Wait()
			close(finished)
		}()
		select {
		case <-finished:
		case <-time.After(3 * time.Second):
			t.Fatal("停止检测未关闭活动流")
		}
		check(offset, nil, want)
		if len(started) != 0 {
			t.Fatal("停止后还有新请求")
		}
	}
}
