package admin

import "encoding/json"

// toJSONB chuyển map thành chuỗi JSON text để bind vào cột JSONB qua cast "$n::jsonb".
func toJSONB(v interface{}) string {
	if v == nil {
		return "{}"
	}
	b, err := json.Marshal(v)
	if err != nil {
		return "{}"
	}
	return string(b)
}
