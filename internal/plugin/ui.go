package plugin

import (
	"embed"
	"strings"
)

//go:embed web/logo.svg
var logoSVG string

//go:embed web/*.html web/*.js web/*.css
var assets embed.FS

// 插件以单页资源交给 CPA，静态内容随动态库一同安装。
var uiHTML = func() []byte {
	read := func(name string) string {
		b, err := assets.ReadFile("web/" + name)
		if err != nil {
			panic(err)
		}
		return string(b)
	}
	return []byte(strings.NewReplacer(
		"<!--VERSION-->", pluginVersion,
		"<!--CSS-->", "<style>"+read("style.css")+read("results.css")+read("picker.css")+read("login.css")+"</style>",
		"<!--LOGO-->", logoSVG,
		"<!--LOGIN-->", strings.ReplaceAll(read("login.html"), "<!--LOGO-->", logoSVG),
		"<!--JS-->", "<script>"+read("picker.js")+"\n"+read("results.js")+"\n"+read("app.js")+"\n"+read("login.js")+"</script>",
	).Replace(read("ui.html")))
}()
