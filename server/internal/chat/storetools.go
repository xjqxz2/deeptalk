package chat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"deeptalk/internal/provider"
	"deeptalk/internal/store"
)

// 用户私有存储工具的四个动作。
const (
	storeActionList   = "list"   // 列键名与用量
	storeActionGet    = "get"    // 读明文值
	storeActionSet    = "set"    // 写入或覆盖
	storeActionDelete = "delete" // 删除
)

// storeTool 让模型读写用户的私有存储（1MB），用于保存 MCP 的 Cookie、Token 等。
// 用一个工具带 action，而不是四个独立工具：动作语义一致，模型不容易选错。
var storeTool = provider.Tool{
	Type: "function",
	Function: provider.ToolFunction{
		Name: "user_store",
		Description: `读写当前用户的私有存储（上限 1MB）。用于保存 MCP 的 Cookie / Token、API Key、以及需要跨对话记住的小段数据。
每次对话开始时如果任务可能依赖登录态，先用 action=list 看有哪些键，再按需 get。
规则：
1. key 只能用字母数字与 . _ : - /，建议按用途加前缀，如 mcp.github.cookie、token.jira；
2. value 是字符串，原样保存；结构化数据请自己转成 JSON 字符串；
3. note 写一句用途说明，方便以后识别（可为空）；
4. 单条最大 64KB，总量超过 1MB 会写入失败，需要先删掉不用的键；
5. 不要把这个存储当文件网盘用。`,
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"action": map[string]any{
					"type": "string", "enum": []string{"list", "get", "set", "delete"},
					"description": "list=列出键名与用量；get=读一条；set=写入或覆盖；delete=删除",
				},
				"key":    map[string]any{"type": "string", "description": "键名；list 时可省略，get/set/delete 必填"},
				"value":  map[string]any{"type": "string", "description": "要保存的内容；仅 set 使用"},
				"note":   map[string]any{"type": "string", "description": "用途说明；仅 set 使用，可为空"},
				"prefix": map[string]any{"type": "string", "description": "按前缀过滤；仅 list 使用"},
			},
			"required": []string{"action"},
		},
	},
}

// runStoreTool 执行一次 user_store 调用。
func (s *Service) runStoreTool(ctx context.Context, userID uint, call provider.ToolCall) (string, error) {
	if s.store == nil {
		return "用户存储未启用", nil
	}
	var args struct {
		Action string `json:"action"`
		Key    string `json:"key"`
		Value  string `json:"value"`
		Note   string `json:"note"`
		Prefix string `json:"prefix"`
	}
	if err := json.Unmarshal([]byte(call.Arguments), &args); err != nil {
		return "", fmt.Errorf("invalid user_store arguments: %w", err)
	}
	switch args.Action {
	case storeActionList:
		items, err := s.store.List(ctx, userID, args.Prefix)
		if err != nil {
			return "读取失败：" + err.Error(), nil
		}
		usage, err := s.store.Usage(ctx, userID)
		if err != nil {
			return "读取失败：" + err.Error(), nil
		}
		if len(items) == 0 {
			return fmt.Sprintf("存储为空。已用 %d / %d 字节。", usage.Used, usage.Quota), nil
		}
		detail, _ := json.Marshal(items)
		return fmt.Sprintf("已用 %d / %d 字节，共 %d 项：%s", usage.Used, usage.Quota, len(items), detail), nil
	case storeActionGet:
		value, note, err := s.store.Get(ctx, userID, args.Key)
		if errors.Is(err, store.ErrNotFound) {
			return fmt.Sprintf("键 %q 不存在", args.Key), nil
		}
		if err != nil {
			return "读取失败：" + err.Error(), nil
		}
		if note != "" {
			return fmt.Sprintf("【%s】%s\n%s", args.Key, note, value), nil
		}
		return value, nil
	case storeActionSet:
		info, err := s.store.Set(ctx, userID, args.Key, args.Value, args.Note)
		if errors.Is(err, store.ErrQuota) {
			return "保存失败：" + err.Error() + "。请先删除不用的键再试。", nil
		}
		if err != nil {
			return "保存失败：" + err.Error(), nil
		}
		return fmt.Sprintf("已保存 %q（%d 字节）。", info.Key, info.Size), nil
	case storeActionDelete:
		if err := s.store.Delete(ctx, userID, args.Key); errors.Is(err, store.ErrNotFound) {
			return fmt.Sprintf("键 %q 不存在", args.Key), nil
		} else if err != nil {
			return "删除失败：" + err.Error(), nil
		}
		return fmt.Sprintf("已删除 %q。", args.Key), nil
	default:
		return "", fmt.Errorf("unknown user_store action %q", args.Action)
	}
}
