// Package frontend 把构建好的界面嵌进二进制。
//
// dist 是提交进仓库的：这样没装 Node 的人 `go build` 也能得到带界面的程序。
// 代价是改了 src 之后必须重新 `npm run build`，并把新的 dist 和源码放在同一个提交里，
// 否则二进制里还是旧界面。
package frontend

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var dist embed.FS

// Dist 返回界面的静态文件，根目录就是 index.html 所在的目录。
func Dist() fs.FS {
	sub, err := fs.Sub(dist, "dist")
	if err != nil {
		// 只有路径写错才会走到这里，而路径是上面的常量
		panic(err)
	}
	return sub
}
