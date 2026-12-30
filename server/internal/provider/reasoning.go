package provider

import "strings"

// 思考强度档位。
//
// DeepSeek V4.1 的 OpenAI Chat Completions / Responses 协议接受
// none / low / high / max：none 关闭思考，其余档位开启思考。
// 省略 reasoning_effort（或 reasoning.effort）时默认**开启思考且按 high 执行**，
// 所以“关闭思考”必须显式发送 none，不能靠省略字段。
const (
	ReasoningEffortNone = "none"
	ReasoningEffortLow  = "low"
	ReasoningEffortHigh = "high"
	ReasoningEffortMax  = "max"
)

// ResolveReasoningEffort 把调用方的「是否思考 + 强度」归一成上游可识别的档位。
//
// deepThinking=false 一律返回 none：标题、长期记忆提取、检索路由、上下文压缩、
// 思考强度路由这些辅助调用过去省略字段，在默认 high 思考的模型上会隐性走满思考，
// 既拖延首字（路由器）也浪费 token。
func ResolveReasoningEffort(deepThinking bool, effort string) string {
	if !deepThinking {
		return ReasoningEffortNone
	}
	switch strings.ToLower(strings.TrimSpace(effort)) {
	case ReasoningEffortNone:
		return ReasoningEffortNone
	case ReasoningEffortLow, "minimal":
		return ReasoningEffortLow
	case ReasoningEffortMax, "ultra":
		return ReasoningEffortMax
	case ReasoningEffortHigh, "medium", "xhigh":
		return ReasoningEffortHigh
	default:
		return ReasoningEffortHigh
	}
}
