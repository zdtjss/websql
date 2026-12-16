package jsonutil

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"strconv"
	"websql/internal/logger"
)

// maxJSONBodyBytes JSON 请求体读取上限，避免无界 io.ReadAll 占满内存。
const maxJSONBodyBytes = 10 << 20

func ToJsonString(v any) []byte {
	str, err := json.Marshal(v)
	if err != nil {
		log.Panicln(err)
	}
	return str
}

func ToJsonString2(v any) ([]byte, error) {
	str, err := json.Marshal(v)
	if err != nil {
		log.Println(err)
		return []byte{}, err
	}
	return str, nil
}

func WriteJson(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json;charset=UTF-8")
	data, err := json.Marshal(Result{Code: 200, Data: v})
	if err != nil {
		logger.Errorf("JSON序列化失败: %v", err)
		errData := []byte(`{"code":500,"msg":"数据序列化失败"}`)
		w.Header().Set("Content-Length", strconv.Itoa(len(errData)))
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write(errData)
		return
	}
	length := len(data)
	w.Header().Set("Content-Length", strconv.Itoa(length))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func UnmarshalJson[T any](r io.Reader, v *T) error {
	if r == nil {
		return errors.New("请求体为空")
	}
	jsonData, err := io.ReadAll(io.LimitReader(r, maxJSONBodyBytes+1))
	if err != nil {
		return err
	}
	if len(jsonData) > maxJSONBodyBytes {
		return errors.New("请求体过大")
	}
	return json.Unmarshal(jsonData, v)
}

func UnmarshalJson2[T any](r io.Reader, v *T) error {
	jsonData, err := io.ReadAll(r)
	if err != nil {
		logger.Errorf("读取请求体失败: %v", err)
		return err
	}
	return json.Unmarshal(jsonData, v)
}

type Result struct {
	Code uint16 `json:"code"`
	Data any    `json:"data"`
	Msg  any    `json:"msg"`
}
