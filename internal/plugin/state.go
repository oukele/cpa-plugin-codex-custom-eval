package plugin

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
)

type question struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Prompt string `json:"prompt"`
	Repeat int    `json:"repeat"`
}

type state struct {
	Revision  int        `json:"revision"`
	Questions []question `json:"questions"`
}

var (
	mu        sync.Mutex
	db        state
	dataFile  string
	loadErr   error
	active    bool
	current   job
	cancelRun context.CancelFunc
	workers   sync.WaitGroup
)

// 题库只保存用户要发给模型的文本及每账号请求次数。
func (q question) validate() error {
	if strings.TrimSpace(q.Name) == "" || len(q.Name) > 256 || strings.TrimSpace(q.Prompt) == "" || len(q.Prompt) > 16384 {
		return errors.New("题名和题目不能为空，分别最多 256 字节和 16 KiB")
	}
	if q.Repeat < 1 || q.Repeat > 10 {
		return errors.New("每账号需检测 1–10 次")
	}
	return nil
}

// CPA 将动态库复制到安装目录下的 .shadow，也可能改用无法反推安装位置的系统缓存。
func questionFile(library string) (string, error) {
	if dir, configured := os.LookupEnv("CPA_CODEX_CUSTOM_EVAL_DATA_DIR"); configured {
		if !filepath.IsAbs(dir) {
			return "", errors.New("CPA_CODEX_CUSTOM_EVAL_DATA_DIR 必须为绝对路径")
		}
		return filepath.Join(dir, "questions.json"), nil
	}

	shadow := filepath.Dir(library)
	if filepath.Base(shadow) != ".shadow" {
		return "", errors.New("无法从加载路径确定插件目录，请将 CPA_CODEX_CUSTOM_EVAL_DATA_DIR 设为可写的绝对目录")
	}
	// CPA 支持直接放在插件根目录，也支持按系统和架构分目录安装。
	root, err := filepath.Abs(filepath.Dir(shadow))
	if err != nil {
		return "", err
	}
	if filepath.Base(root) == runtime.GOARCH && filepath.Base(filepath.Dir(root)) == runtime.GOOS {
		root = filepath.Dir(filepath.Dir(root))
	}
	return filepath.Join(root, "data", pluginID, "questions.json"), nil
}

// 首次安装才初始化 Ciallo。题目被主动删除后，即使题库为空也保留用户的选择。
func readState() error {
	path, err := questionFile(modulePath)
	if err != nil {
		return err
	}
	dataFile = path
	data, err := os.ReadFile(dataFile)
	if errors.Is(err, os.ErrNotExist) {
		return commitLocked(state{Revision: 1, Questions: []question{{
			ID: "ciallo", Name: "Ciallo 问候", Prompt: "cialllo", Repeat: 3,
		}}})
	}
	if err != nil {
		return err
	}
	var next state
	if json.Unmarshal(data, &next) != nil || next.Revision < 1 || next.Questions == nil {
		return errors.New("数据文件格式异常，已禁止写入")
	}
	seen := map[string]bool{}
	for _, q := range next.Questions {
		if err := q.validate(); err != nil || q.ID == "" || seen[q.ID] {
			return errors.New("题库内容无效，已禁止写入")
		}
		seen[q.ID] = true
	}
	db = next
	return nil
}

// 先在同目录写完权限为 0600 的文件，再原子替换。落盘失败时不更新内存快照。
func commitLocked(next state) error {
	dir := filepath.Dir(dataFile)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".custom-eval-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = json.NewEncoder(f).Encode(next)
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if err = os.Rename(f.Name(), dataFile); err != nil {
		return err
	}
	db = next
	return nil
}

// 配置热更新不能重置正在执行的批次。插件卸载时等待流关闭并释放临时回复。
func register() {
	mu.Lock()
	defer mu.Unlock()
	if !active {
		loadErr = readState()
		active = true
	}
}

func Quiesce() {
	mu.Lock()
	active = false
	if cancelRun != nil {
		cancelRun()
	}
	mu.Unlock()
	workers.Wait()
	mu.Lock()
	clearBatchLocked()
	mu.Unlock()
}

func readyLocked(rev int) *managementResponse {
	var resp managementResponse
	switch {
	case !active:
		resp = jsonError(503, "插件已停止")
	case loadErr != nil:
		resp = jsonError(500, "无法读取检测数据："+loadErr.Error())
	case current.Running:
		resp = jsonError(409, "请等待当前批次结束")
	case rev != db.Revision:
		resp = jsonError(409, "题库已变更，请刷新后重试")
	default:
		return nil
	}
	return &resp
}

func indexOf(id string) int {
	return slices.IndexFunc(db.Questions, func(q question) bool { return q.ID == id })
}

func saveQuestion(body []byte) managementResponse {
	var req struct {
		Revision int      `json:"revision"`
		Question question `json:"question"`
	}
	if json.Unmarshal(body, &req) != nil {
		return jsonError(400, "题目格式无效")
	}
	q := req.Question
	q.Name = strings.TrimSpace(q.Name)
	if err := q.validate(); err != nil {
		return jsonError(400, err.Error())
	}
	mu.Lock()
	defer mu.Unlock()
	if fail := readyLocked(req.Revision); fail != nil {
		return *fail
	}
	next := db
	next.Questions = slices.Clone(db.Questions)
	next.Revision++
	if q.ID == "" {
		q.ID = rand.Text()
		next.Questions = append(next.Questions, q)
	} else {
		i := indexOf(q.ID)
		if i < 0 {
			return jsonError(404, "题目不存在")
		}
		next.Questions[i] = q
	}
	if err := commitLocked(next); err != nil {
		return jsonError(500, "题目保存失败："+err.Error())
	}
	return jsonResponse(200, map[string]string{"id": q.ID})
}

// 版本校验通过后才删除题目，避免覆盖其他页面刚保存的改动。
func deleteQuestion(body []byte) managementResponse {
	var req struct {
		Revision int    `json:"revision"`
		ID       string `json:"id"`
	}
	if json.Unmarshal(body, &req) != nil {
		return jsonError(400, "请求格式无效")
	}
	mu.Lock()
	defer mu.Unlock()
	if fail := readyLocked(req.Revision); fail != nil {
		return *fail
	}
	i := indexOf(req.ID)
	if i < 0 {
		return jsonError(404, "题目不存在")
	}
	next := db
	next.Revision++
	next.Questions = slices.Delete(slices.Clone(db.Questions), i, i+1)
	if err := commitLocked(next); err != nil {
		return jsonError(500, "删除题目失败："+err.Error())
	}
	return jsonResponse(200, map[string]bool{"ok": true})
}
