package personal

import "encoding/json"

// jsonMarshal 是 encoding/json 的薄封装，便于统一替换实现。
func jsonMarshal(value any) (string, error) {
	raw, err := json.Marshal(value)
	return string(raw), err
}
