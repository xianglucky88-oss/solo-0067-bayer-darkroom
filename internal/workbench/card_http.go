package workbench

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
)

var errCardJSONTooLarge = errors.New("JSON 超过 16 MiB")
var errExtraJSON = errors.New("请求必须只有一个 JSON 对象")

// decodeRequest 严格解码一个处理请求：未知字段与多余 JSON 文档均拒绝，
// 保持 /api/run 对 {"unexpected":true} 返回 400 的既有契约。
func decodeRequest(w http.ResponseWriter, r *http.Request) (request, error) {
	var req request
	body := http.MaxBytesReader(w, r.Body, 16<<20)
	decoder := json.NewDecoder(body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&req); err != nil {
		var sizeError *http.MaxBytesError
		if errors.As(err, &sizeError) {
			return request{}, errCardJSONTooLarge
		}
		return request{}, err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return request{}, errExtraJSON
	}
	return req, nil
}

// cardsHTTP 只返回卡面证据报告与字线缺证报告，供操作者圈选时即时查看。
func cardsHTTP(w http.ResponseWriter, r *http.Request) {
	req, err := decodeRequest(w, r)
	if err != nil {
		if errors.Is(err, errCardJSONTooLarge) {
			reply(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "JSON 超过 16 MiB"})
			return
		}
		reply(w, http.StatusBadRequest, map[string]string{"error": "无效请求：" + err.Error()})
		return
	}
	cal, ev, err := analyzeRequest(req)
	if err != nil {
		reply(w, http.StatusUnprocessableEntity, map[string]string{"error": err.Error()})
		return
	}
	reply(w, http.StatusOK, map[string]any{
		"calibration": cal,
		"evidence":    ev,
	})
}
