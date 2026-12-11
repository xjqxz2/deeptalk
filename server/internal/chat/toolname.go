package chat

// 工具命名空间。
//
// 模型看到的工具来自四个来源，名字必须互不重叠：
//   1. 内置工具（web_search / browser / memo_* / schedule_task / user_store / render_ui）
//   2. 应用容器管理工具（deepapps 提供的 app_create / app_deploy 等）
//   3. 外部 MCP（SSH 运维）
//   4. 用户自己的 MCP，以及将来「应用对外暴露的 MCP」
//
// 第 4 类里如果出现和 1~3 同名的工具，模型会调错人：本该建应用的 app_create
// 被应用自己的实现顶掉，等于让应用接管平台能力。所以应用侧的工具必须
// 带自己的命名空间前缀，且永远不能占用系统名。

import (
	"fmt"
	"regexp"
	"strings"
)

// systemToolNames 是所有已被系统占用的工具名，应用与用户 MCP 都不许重名。
//
// app_* 这一段是 deepapps 的管理工具名：它们虽然也带 app_ 前缀，
// 但属于平台能力，应用只能用自己的三段名（app_<应用>_<动作>）避让。
var systemToolNames = map[string]struct{}{
	// 内置
	"web_search":    {},
	"browser":       {},
	"render_ui":     {},
	"memo_save":     {},
	"memo_search":   {},
	"schedule_task": {},
	"user_store":    {},
	// 应用容器管理（deepapps）
	"app_build_status": {},
	"app_create":       {},
	"app_delete":       {},
	"app_deploy":       {},
	"app_get":          {},
	"app_list":         {},
	"app_logs":         {},
	"app_put_files":    {},
	"app_reconcile":    {},
	"app_request":      {},
	"app_restart":      {},
	"app_rollback":     {},
	"app_start":        {},
	"app_stop":         {},
}

// appToolNamePattern 是应用对外工具名的合法形状：`app_<应用短名>_<动作>`。
//
// 要求三段而不是两段，是为了和 deepapps 的两段管理名（app_create）在形状上就分得开：
// 应用名与动作都只允许小写字母、数字与下划线，避免大小写差异在不同上游被规范化后撞名。
var appToolNamePattern = regexp.MustCompile(`^app_[a-z0-9][a-z0-9_]*_[a-z0-9][a-z0-9_]*$`)

// IsSystemToolName 判断某个工具名是否已被系统占用。
func IsSystemToolName(name string) bool {
	_, ok := systemToolNames[strings.TrimSpace(name)]
	return ok
}

// ValidateAppToolName 校验应用对外暴露的 MCP 工具名。
//
// 返回错误时调用方应当拒绝注册该工具，而不是只打日志：
// 一个非法名字的工具被静默丢掉，模型会以为「这个能力不存在」，
// 而用户看到的是「应用里明明有这个功能，小橘却说没有」。
func ValidateAppToolName(name string) error {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return fmt.Errorf("工具名不能为空")
	}
	if IsSystemToolName(trimmed) {
		return fmt.Errorf("工具名 %q 与系统工具重名，应用必须换一个带自己命名空间的名字", trimmed)
	}
	if !strings.HasPrefix(trimmed, "app_") {
		return fmt.Errorf("应用的工具名 %q 必须以 app_ 开头，形如 app_<应用>_<动作>", trimmed)
	}
	if !appToolNamePattern.MatchString(trimmed) {
		return fmt.Errorf("应用的工具名 %q 必须是三段 app_<应用>_<动作>，且只能用小写字母、数字与下划线", trimmed)
	}
	return nil
}
