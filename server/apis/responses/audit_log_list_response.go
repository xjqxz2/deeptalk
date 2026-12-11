package responses

import "deeptalk/internal/audit"

// AuditLogListResponse 是后台「最近变更」列表的响应。
//
// 对应 GET /b/audit-logs?limit=N；外层键名 items 是既有契约。
type AuditLogListResponse struct {
	// Items 是审计条目，按时间倒序（最新在前）；没有记录时返回空数组而不是 null，
	// 避免前端直接遍历时炸掉。
	Items []AuditResponse `json:"items"`
}

// NewAuditLogListResponse 把审计记录批量转成响应。
func NewAuditLogListResponse(logs []audit.Log) AuditLogListResponse {
	out := AuditLogListResponse{Items: make([]AuditResponse, 0, len(logs))}
	for i := range logs {
		out.Items = append(out.Items, NewAudit(&logs[i]))
	}
	return out
}
