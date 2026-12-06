package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"
)

// handleStream 是 GET /v1/stream：SSE，状态变化时推一条完整的聚合状态。
//
// 推完整状态而不是增量：聚合器的通知本来就会合并（容量 1 的通道），
// 中间丢掉的变化补不回来，客户端拿增量反而会拼出错的状态。
func (s *Server) handleStream(w http.ResponseWriter, r *http.Request) {
	rc := http.NewResponseController(w)

	notify, cancel := s.agg.Subscribe()
	defer cancel()

	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache")
	// 关掉 nginx 一类反代的缓冲，否则事件会攒成一坨才到客户端。
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	// 先推一条当前状态：客户端刚连上时不该干等到下一次变化才知道现在是什么样。
	if err := s.writeState(w, rc); err != nil {
		return
	}

	ping := time.NewTicker(s.pingInterval)
	defer ping.Stop()

	for {
		select {
		case <-r.Context().Done():
			// 客户端断开。defer 里的 cancel 负责退订，不然聚合器会一直往死通道里塞通知。
			return
		case _, ok := <-notify:
			if !ok {
				return
			}
			if err := s.writeState(w, rc); err != nil {
				return
			}
		case <-ping.C:
			// 注释行，客户端的 EventSource 会忽略它；只是让中间的代理看到连接还活着。
			if _, err := fmt.Fprint(w, ": ping\n\n"); err != nil {
				return
			}
			if err := rc.Flush(); err != nil {
				return
			}
		}
	}
}

func (s *Server) writeState(w http.ResponseWriter, rc *http.ResponseController) error {
	b, err := json.Marshal(s.state(time.Now()))
	if err != nil {
		return err
	}
	// JSON 不含裸换行，一行 data: 就够，不用按行拆。
	if _, err := fmt.Fprintf(w, "event: state\ndata: %s\n\n", b); err != nil {
		return err
	}
	return rc.Flush()
}
