package api

import (
	"bytes"
	"io/fs"
	"net"
	"net/http"
	"strings"
)

// tokenPlaceholder 是 index.html 里留给 token 的占位符。
const tokenPlaceholder = "__TALLY_TOKEN__"

// newWeb 托管界面的静态文件。files 为 nil（无界面构建）时返回 nil。
//
// token 是在这里写进首页的，界面不用登录。这安全的前提有两个，少一个都不行：
// 一是服务只听环回地址；二是下面的 Host 检查。没有 Host 检查的话，
// 恶意网页可以把自己的域名解析到 127.0.0.1（DNS rebinding），
// 那时浏览器认为它和本服务同源，它就能读到首页、拿走 token。
func newWeb(files fs.FS, token string) http.Handler {
	if files == nil {
		return nil
	}
	index, err := fs.ReadFile(files, "index.html")
	if err != nil {
		// 界面没构建（dist 里没有 index.html）。说清楚怎么办，别回一个光秃秃的 404
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte("界面还没有构建。在 frontend 目录下运行 npm install 和 npm run build，再重新编译 tally。\n"))
		})
	}
	page := bytes.ReplaceAll(index, []byte(tokenPlaceholder), []byte(token))
	static := http.FileServerFS(files)

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !loopbackHost(r.Host) {
			http.Error(w, "只能通过 127.0.0.1 或 localhost 访问。", http.StatusForbidden)
			return
		}
		switch {
		case r.URL.Path == "/" || r.URL.Path == "/index.html":
			h := w.Header()
			h.Set("Content-Type", "text/html; charset=utf-8")
			// 首页里有 token，而且升级后要立刻指向新的资源文件名，两个理由都不许缓存
			h.Set("Cache-Control", "no-store")
			_, _ = w.Write(page)
		case strings.HasPrefix(r.URL.Path, "/assets/"):
			// 文件名带内容哈希，内容变了名字就变，可以放心缓存到底
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			static.ServeHTTP(w, r)
		default:
			static.ServeHTTP(w, r)
		}
	})
}

// loopbackHost 判断请求头里的 Host 是不是环回地址的名字。
func loopbackHost(hostport string) bool {
	host, _, err := net.SplitHostPort(hostport)
	if err != nil {
		host = hostport
	}
	return host == "127.0.0.1" || host == "localhost" || host == "::1"
}
