package plugin

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// 通过临时目录模拟升级，题库与插件运行时的回复互相隔离。
func TestQuestionStoreAndReplyLifetime(t *testing.T) {
	root := filepath.Join(t.TempDir(), "插件目录")
	usePluginDirectory(t)
	previous := modulePath
	modulePath = filepath.Join(root, runtime.GOOS, runtime.GOARCH, ".shadow", "plugin-v1")
	t.Cleanup(func() {
		Quiesce()
		modulePath = previous
		db, dataFile, loadErr = state{}, "", nil
	})
	register()
	if loadErr != nil || dataFile != filepath.Join(root, "data", pluginID, "questions.json") || len(db.Questions) != 1 {
		t.Fatalf("题库初始化失败 %v", loadErr)
	}
	current = job{Batch: "example", Done: 1}
	pending = []reply{{Answer: "temporary answer"}}
	saved := saveQuestion([]byte(`{"revision":1,"question":{"name":"示例","prompt":"示例问题","repeat":2}}`))
	if saved.StatusCode != 200 {
		t.Fatal(string(saved.Body))
	}
	data, err := os.ReadFile(dataFile)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(data, &fields) != nil || len(fields) != 2 || fields["questions"] == nil || fields["revision"] == nil || bytes.Contains(data, []byte("temporary answer")) {
		t.Fatal("题库包含额外的运行数据")
	}
	request := []byte(`{"batch":"example","offset":0}`)
	if got := batchResults(request); !bytes.Contains(got.Body, []byte("temporary answer")) {
		t.Fatal("未能读取临时回复")
	}
	releaseBatch(request)
	if got := batchResults(request); got.StatusCode != 410 {
		t.Fatal("批次释放后仍可读取回复")
	}
	Quiesce()
	modulePath = filepath.Join(root, ".shadow", "plugin-v2")
	register()
	if loadErr != nil || len(db.Questions) != 2 || db.Questions[1].Prompt != "示例问题" {
		t.Fatal("重新加载插件后未保留题库")
	}
}

// 排除开发机环境变量的影响，测试结束后由 testing 恢复原值。
func usePluginDirectory(t *testing.T) {
	t.Helper()
	t.Setenv("CPA_CODEX_CUSTOM_EVAL_DATA_DIR", "")
	if err := os.Unsetenv("CPA_CODEX_CUSTOM_EVAL_DATA_DIR"); err != nil {
		t.Fatal(err)
	}
}

func TestQuestionFileLocation(t *testing.T) {
	usePluginDirectory(t)
	t.Chdir(t.TempDir())
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	path, err := questionFile(filepath.Join("plugins", ".shadow", "plugin"))
	if err != nil || path != filepath.Join(cwd, "plugins", "data", pluginID, "questions.json") {
		t.Fatalf("相对插件目录解析异常 %q %v", path, err)
	}
	cache := filepath.Join(cwd, "cliproxy-pluginhost", "cache", "digest", "plugin")
	for _, library := range []string{"", cache} {
		if _, err := questionFile(library); err == nil {
			t.Fatalf("不应使用未知目录或临时缓存 %q", library)
		}
	}

	// 显式指定目录时只使用新文件，旧版同目录的题库保持原样。
	dir := t.TempDir()
	t.Setenv("CPA_CODEX_CUSTOM_EVAL_DATA_DIR", dir)
	old := filepath.Join(dir, pluginID+".json")
	if err := os.WriteFile(old, []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db, dataFile = state{}, "" })
	if err := readState(); err != nil || dataFile != filepath.Join(dir, "questions.json") || len(db.Questions) != 1 || db.Questions[0].ID != "ciallo" {
		t.Fatalf("指定目录初始化失败 %q %v", dataFile, err)
	}
	if data, err := os.ReadFile(old); err != nil || string(data) != "old" {
		t.Fatal("旧题库被改动")
	}
}

// 显式指定路径时，错误配置必须报告给用户，避免在其他目录创建新题库。
func TestRejectRelativeDirectory(t *testing.T) {
	t.Setenv("CPA_CODEX_CUSTOM_EVAL_DATA_DIR", "relative")
	if readState() == nil {
		t.Fatal("允许使用相对路径")
	}
}

// 无需真实 CPA 登录即可核对交付的单页资源和内嵌版本。
func TestEmbeddedUI(t *testing.T) {
	resp := handleManagement(managementRequest{Method: "GET", Path: uiPath})
	if resp.StatusCode != 200 || resp.Headers.Get("Cache-Control") != "no-store" {
		t.Fatal("插件页面响应异常")
	}
	for _, text := range []string{"v" + pluginVersion, "降智自定义检测", `id="remember"`, `id="logout"`, "function startApp("} {
		if !bytes.Contains(resp.Body, []byte(text)) {
			t.Errorf("插件页面缺少 %s", text)
		}
	}
}
