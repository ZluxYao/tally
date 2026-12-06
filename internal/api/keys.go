package api

import (
	"encoding/json"
	"net/http"

	"github.com/ZluxYao/tally/internal/keys"
)

// writeKeys 把绑定、可选项和实时状态一起回。
//
// 实时状态不另开端点：界面要每隔几百毫秒拉一次看「键收到没有」，
// 整份才几百字节，合在一起界面只用维护一个请求。
func (s *Server) writeKeys(w http.ResponseWriter) {
	writeJSON(w, http.StatusOK, map[string]any{
		"bindings": s.keys.Get(),
		"live":     s.keys.Live(),
		"triggers": keys.Triggers,
		"actions":  keys.Actions,
	})
}

func (s *Server) handleGetKeys(w http.ResponseWriter, r *http.Request) {
	if s.keys == nil {
		writeError(w, http.StatusServiceUnavailable, "这个进程没有加载实体按键。")
		return
	}
	s.writeKeys(w)
}

func (s *Server) handlePutKeys(w http.ResponseWriter, r *http.Request) {
	if s.keys == nil {
		writeError(w, http.StatusServiceUnavailable, "这个进程没有加载实体按键。")
		return
	}
	var in []keys.Binding
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, `请求体不是合法的 JSON，例如 [{"key":"F13","action":"hold","keys":"Ctrl+Space"}]。`)
		return
	}
	if _, err := s.keys.Put(in); err != nil {
		// 校验不过和落盘失败都不生效，界面上的绑定保持原样
		writeError(w, http.StatusBadRequest, "按键绑定没保存："+err.Error())
		return
	}
	s.writeKeys(w)
}
