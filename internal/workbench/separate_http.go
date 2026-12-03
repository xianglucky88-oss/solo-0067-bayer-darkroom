package workbench

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
)

// sepDemoHTTP 返回完整的合成双面样例任务（参考片 + 标定/验收样片 + 目标片）。
func sepDemoHTTP(w http.ResponseWriter, r *http.Request) {
	reply(w, http.StatusOK, sepDemoJob())
}

// sepRunHTTP 执行双面透色分离：标定 → 目标分离与可还原门控 → 独立样片验收。
func sepRunHTTP(w http.ResponseWriter, r *http.Request) {
	var job SepJob
	body := http.MaxBytesReader(w, r.Body, 192<<20)
	decoder := json.NewDecoder(body)
	if err := decoder.Decode(&job); err != nil {
		var sizeError *http.MaxBytesError
		if errors.As(err, &sizeError) {
			reply(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "JSON 超过 192 MiB"})
			return
		}
		reply(w, http.StatusBadRequest, map[string]string{"error": "无效任务 JSON：" + err.Error()})
		return
	}
	if decoder.Decode(new(any)) != io.EOF {
		reply(w, http.StatusBadRequest, map[string]string{"error": "请求必须只有一个 JSON 对象"})
		return
	}
	out, err := runSeparateJob(&job)
	if err != nil {
		reply(w, http.StatusUnprocessableEntity, map[string]string{"error": err.Error()})
		return
	}
	reply(w, http.StatusOK, out)
}
