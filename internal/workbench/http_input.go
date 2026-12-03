package workbench

import (
	"errors"
	"net/http"
)

func runHTTP(w http.ResponseWriter, r *http.Request) {
	req, err := decodeRequest(w, r)
	if err != nil {
		if errors.Is(err, errCardJSONTooLarge) {
			reply(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "JSON 超过 16 MiB"})
			return
		}
		reply(w, http.StatusBadRequest, map[string]string{"error": "无效请求：" + err.Error()})
		return
	}
	out, err := run(req)
	if err != nil {
		reply(w, http.StatusUnprocessableEntity, map[string]string{"error": err.Error()})
		return
	}
	reply(w, http.StatusOK, out)
}
