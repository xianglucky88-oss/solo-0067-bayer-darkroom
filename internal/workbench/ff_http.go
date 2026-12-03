package workbench

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
)

// flatHTTP 处理 POST /api/flat：多平场可复用校正 + 裁幅一致校正 + 噪声预算 + 核验与缺证标注。
func flatHTTP(w http.ResponseWriter, r *http.Request) {
	var req FlatRequest
	body := http.MaxBytesReader(w, r.Body, 128<<20)
	decoder := json.NewDecoder(body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&req); err != nil {
		var sizeError *http.MaxBytesError
		if errors.As(err, &sizeError) {
			reply(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "JSON 超过 128 MiB"})
			return
		}
		reply(w, http.StatusBadRequest, map[string]string{"error": "无效请求：" + err.Error()})
		return
	}
	if decoder.Decode(new(any)) != io.EOF {
		reply(w, http.StatusBadRequest, map[string]string{"error": "请求必须只有一个 JSON 对象"})
		return
	}
	out, err := runFlat(req)
	if err != nil {
		reply(w, http.StatusUnprocessableEntity, map[string]string{"error": err.Error()})
		return
	}
	reply(w, http.StatusOK, out)
}

// flatDemoHTTP 返回覆盖题目全部要点的完整示例请求（合成数据，确定性生成）。
func flatDemoHTTP(w http.ResponseWriter, r *http.Request) {
	reply(w, http.StatusOK, flatDemo())
}
