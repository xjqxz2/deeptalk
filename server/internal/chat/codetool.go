package chat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"deeptalk/internal/provider"
	"deeptalk/internal/sandbox"
)

// runCodeTool 让模型在隔离环境里执行代码，用于需要真正计算、验证或处理数据的场景。
var runCodeTool = provider.Tool{
	Type: "function",
	Function: provider.ToolFunction{
		Name: "run_code",
		Description: `在隔离沙箱里执行一小段代码并把输出返回给你。适用于精确计算、数据统计、验证想法、正则测试、日期换算等"需要真正跑一遍"的场景。
规则：
1. 支持 python（推荐）与 bash；
2. 单次最长 10 秒、输出最多 16KB，超出会被截断；
3. 沙箱**没有网络**，不能访问外网、不能读取用户数据或历史消息；
4. 代码要自带所需数据，直接把数据写在脚本里；
5. 只做纯计算与文本处理，不要试图访问文件系统或系统信息；
6. 用户能看见这段代码和它的输出，所以代码要整洁、可读。`,
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"language":   map[string]any{"type": "string", "enum": []string{"python", "bash"}, "description": "语言"},
				"code":       map[string]any{"type": "string", "description": "要执行的完整代码"},
				"timeout_ms": map[string]any{"type": "integer", "description": "超时毫秒，默认 5000，最大 10000"},
			},
			"required": []string{"language", "code"},
		},
	},
}

// runCode 执行模型提交的代码，并把结果作为 A2UI 卡片推到前端。
func (s *Service) runCode(ctx context.Context, call provider.ToolCall, emit Emitter) (string, error) {
	if !s.sandbox.Enabled() {
		return "代码沙箱未启用", nil
	}
	var args struct {
		Language  string `json:"language"`
		Code      string `json:"code"`
		TimeoutMS int    `json:"timeout_ms"`
	}
	if err := json.Unmarshal([]byte(call.Arguments), &args); err != nil {
		return "", fmt.Errorf("invalid run_code arguments: %w", err)
	}
	// 和其他工具一致：执行前先把调用事件推给前端，界面才能显示「正在运行代码」
	toolID := fmt.Sprintf("code-%d", time.Now().UnixNano())
	if emit != nil {
		_ = emit("tool_call", ToolCallPayload{
			ID: toolID, Name: "run_code", Kind: "code",
			Input: map[string]any{"language": args.Language, "code": args.Code},
		})
	}
	result, err := s.sandbox.Run(ctx, args.Language, args.Code, args.TimeoutMS)
	if emit != nil {
		_ = emit("tool_result", ToolResultPayload{ID: toolID, OK: err == nil})
	}
	if err != nil {
		// 失败原因要让模型知道，它才能改代码重试
		switch {
		case errors.Is(err, sandbox.ErrTooLarge):
			return "代码太长（上限 16KB），请精简后重试", nil
		case errors.Is(err, sandbox.ErrTimeout):
			return "执行超时（上限 10 秒），请缩小计算量或优化代码", nil
		case errors.Is(err, sandbox.ErrDisabled):
			return "代码沙箱未启用", nil
		}
		return fmt.Sprintf("执行失败：%v", err), nil
	}
	// 把代码与输出渲染成卡片，用户能直观看到「跑了什么、结果是什么」
	if emit != nil {
		_ = emit("a2ui", A2UIPayload{Messages: buildCodeCard(args.Code, result)})
	}
	return formatCodeResult(args.Code, result), nil
}

// buildCodeCard 生成代码执行结果的 A2UI 卡片。
// 由后端直接构造而不是让模型调 render_ui：执行结果需要稳定呈现，
// 不能因为模型忘了渲染就丢失。
func buildCodeCard(code string, result *sandbox.Result) []map[string]any {
	surfaceID := fmt.Sprintf("code-%d", time.Now().UnixNano())
	components := []map[string]any{
		{"id": "root", "component": "Card", "child": "body"},
		{"id": "body", "component": "Column", "children": []string{"title", "code", "divider", "output"}},
		{"id": "title", "component": "Text", "variant": "h4",
			"text": fmt.Sprintf("%s 执行结果 · %d ms", result.Language, result.Duration)},
		{"id": "code", "component": "Text", "variant": "caption", "text": code},
		{"id": "divider", "component": "Divider"},
	}
	output := strings.TrimSpace(result.Stdout)
	if output == "" {
		output = "（没有输出）"
	}
	components = append(components, map[string]any{
		"id": "output", "component": "Text", "text": output,
	})
	return []map[string]any{
		{"version": "v0.9.1", "createSurface": map[string]any{
			"surfaceId": surfaceID,
			"catalogId": "https://a2ui.org/specification/v0_9/catalogs/basic/catalog.json",
		}},
		{"version": "v0.9.1", "updateComponents": map[string]any{
			"surfaceId": surfaceID, "components": components,
		}},
	}
}

// formatCodeResult 生成给模型看的文本结果（含退出码与 stderr）。
func formatCodeResult(code string, result *sandbox.Result) string {
	var builder strings.Builder
	builder.WriteString(fmt.Sprintf("【%s 执行完成】退出码 %d，耗时 %d ms\n", result.Language, result.ExitCode, result.Duration))
	builder.WriteString("--- 标准输出 ---\n")
	if strings.TrimSpace(result.Stdout) == "" {
		builder.WriteString("（空）\n")
	} else {
		builder.WriteString(result.Stdout)
		if !strings.HasSuffix(result.Stdout, "\n") {
			builder.WriteString("\n")
		}
	}
	if strings.TrimSpace(result.Stderr) != "" {
		builder.WriteString("--- 错误输出 ---\n")
		builder.WriteString(result.Stderr)
	}
	if result.Truncated {
		builder.WriteString("\n（输出被截断，只保留前 16KB）")
	}
	return builder.String()
}
