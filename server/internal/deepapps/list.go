package deepapps

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// AppSummary 是应用列表里的一行，给前端展示用。
// 字段全部做容错提取：deepapps 的 app_list 返回的是 JSON 文本，键名可能随版本变化，
// 这里只取有意义的几个，取不到就留空，不因为一个字段缺失就整体失败。
type AppSummary struct {
	AppID    string `json:"app_id"`   // 应用 ID（约定是 app_ 前缀的短串）
	Name     string `json:"name"`     // 展示名
	Kind     string `json:"kind"`     // 类型：static / node / python / go
	Status   string `json:"status"`   // 状态：running / stopped / building / failed …
	Revision int    `json:"revision"` // 版本号
	URL      string `json:"url"`      // 面板里 iframe 用的相对地址
	Detail   string `json:"detail"`   // 容器信息（IP:端口），拿不到就空
}

// ErrNoAppList 表示返回里找不到数组形式的应用列表。
var ErrNoAppList = errors.New("应用列表格式无法识别")

// ParseAppList 解析 app_list 工具返回的 JSON 文本。
// 容忍三种形状： {"apps":[…]} 、 {"items":[…]} 、 顶层 […]。个别字段缺失不影响整体。
func ParseAppList(raw string) ([]AppSummary, error) {
	text := strings.TrimSpace(raw)
	if text == "" {
		return nil, ErrNoAppList
	}

	var payload any
	if err := json.Unmarshal([]byte(text), &payload); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrNoAppList, err)
	}

	rows := appRows(payload)
	if rows == nil {
		return nil, ErrNoAppList
	}

	items := make([]AppSummary, 0, len(rows))
	for _, row := range rows {
		fields, ok := row.(map[string]any)
		if !ok {
			continue
		}
		id := pickString(fields, "app_id", "appId", "id", "app")
		if id == "" {
			continue
		}
		summary := AppSummary{
			AppID:    id,
			Name:     pickString(fields, "name", "title", "display_name"),
			Kind:     pickString(fields, "kind", "type", "runtime"),
			Status:   strings.ToLower(pickString(fields, "status", "state", "phase")),
			Revision: pickInt(fields, "revision", "rev", "version"),
			URL:      "/apps/" + id + "/",
			Detail:   containerDetail(fields["container"]),
		}
		// 个别版本会直接给 ACCESS_URL，优先用它，但统一收敛成相对路径
		if given := pickString(fields, "access_url", "url", "path"); given != "" {
			summary.URL = normalizeAppURL(given, id)
		}
		if summary.Name == "" {
			summary.Name = id
		}
		items = append(items, summary)
	}
	return items, nil
}

// appRows 从任意 JSON 里找出应用数组。
func appRows(payload any) []any {
	switch value := payload.(type) {
	case []any:
		return value
	case map[string]any:
		for _, key := range []string{"apps", "items", "list", "data"} {
			if rows, ok := value[key].([]any); ok {
				return rows
			}
			// {"data":{"apps":[…]}} 这种嵌套一层
			if inner, ok := value[key].(map[string]any); ok {
				for _, innerKey := range []string{"apps", "items", "list"} {
					if rows, ok := inner[innerKey].([]any); ok {
						return rows
					}
				}
			}
		}
	}
	return nil
}

// pickString 按候选键名取第一个非空字符串。
func pickString(fields map[string]any, keys ...string) string {
	for _, key := range keys {
		if value, ok := fields[key].(string); ok && strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

// pickInt 按候选键名取一个整数；JSON 数字默认是 float64，也容忍字符串数字。
func pickInt(fields map[string]any, keys ...string) int {
	for _, key := range keys {
		switch value := fields[key].(type) {
		case float64:
			return int(value)
		case int:
			return value
		case json.Number:
			if parsed, err := value.Int64(); err == nil {
				return int(parsed)
			}
		case string:
			var parsed int
			if _, err := fmt.Sscanf(value, "%d", &parsed); err == nil {
				return parsed
			}
		}
	}
	return 0
}

// containerDetail 把 container 对象压成「ip:port」一行，前端只用来展示。
func containerDetail(raw any) string {
	fields, ok := raw.(map[string]any)
	if !ok {
		return ""
	}
	host := pickString(fields, "ip", "host", "address")
	port := pickInt(fields, "port")
	switch {
	case host != "" && port > 0:
		return fmt.Sprintf("%s:%d", host, port)
	case host != "":
		return host
	default:
		return ""
	}
}

// normalizeAppURL 把应用地址收敛成站点内的相对路径。
// 对外域名由 nginx 提供，面板里用相对地址才能在本地开发与生产同时可用。
func normalizeAppURL(given, appID string) string {
	trimmed := strings.TrimSpace(given)
	if trimmed == "" {
		return "/apps/" + appID + "/"
	}
	// 完整链接只取路径部分
	if index := strings.Index(trimmed, "/apps/"); index >= 0 {
		fragment := trimmed[index:]
		if !strings.HasSuffix(fragment, "/") {
			fragment += "/"
		}
		return fragment
	}
	if strings.HasPrefix(trimmed, "/") {
		if !strings.HasSuffix(trimmed, "/") {
			trimmed += "/"
		}
		return trimmed
	}
	return "/apps/" + appID + "/"
}
