package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
)

func (m *agentJobManager) requireBrowserAdmin(q AgentJob) error {
	var allowed bool
	_ = m.app.store.view(func(st *State) error {
		u, ok := st.Users[q.OwnerID]
		if ok && !u.Disabled && (u.Role == roleAdmin || u.Role == roleSuperadmin) {
			allowed = true
		}
		return nil
	})
	if !allowed {
		return forbidden()
	}
	return nil
}

func formatBrowserToolOutput(out bridgeBrowserResponse) string {
	data := map[string]any{
		"running": out.Running,
	}
	if out.BrowserName != "" {
		data["browser_name"] = out.BrowserName
	}
	if len(out.Tabs) > 0 {
		data["tabs"] = out.Tabs
	}
	if out.TabID != "" {
		data["tab_id"] = out.TabID
	}
	if out.URL != "" {
		data["url"] = out.URL
	}
	if out.Title != "" {
		data["title"] = out.Title
	}
	if out.Text != "" {
		data["text"] = limitAgentOutput(out.Text, 8000)
	}
	if len(out.Elements) > 0 {
		data["elements"] = out.Elements
	}
	if out.ScreenshotAttached {
		data["screenshot_attached"] = true
	}
	if out.Message != "" {
		data["message"] = out.Message
	}
	raw, _ := json.Marshal(data)
	return string(raw)
}

func (m *agentJobManager) runBrowserTool(ctx context.Context, q AgentJob, call AgentToolCall, req bridgeBrowserRequest) AgentToolResult {
	res := AgentToolResult{ID: call.ID, Name: call.Name}
	if err := m.requireBrowserAdmin(q); err != nil {
		res.Summary = "AI 전용 브라우저 제어는 관리자(admin/superadmin) 계정만 사용할 수 있습니다."
		return res
	}
	out, err := callCLIBridgeBrowser(ctx, req)
	if err != nil {
		res.Summary = err.Error()
		return res
	}
	if !out.OK {
		msg := strings.TrimSpace(out.Error)
		if msg == "" {
			msg = "AI 전용 브라우저 작업에 실패했습니다."
		}
		res.Summary = msg
		return res
	}
	res.OK = true
	if out.Message != "" {
		res.Summary = out.Message
	} else {
		res.Summary = fmt.Sprintf("%s 완료", call.Name)
	}
	res.Output = formatBrowserToolOutput(out)
	return res
}

func (m *agentJobManager) toolBrowserStatus(ctx context.Context, q AgentJob, call AgentToolCall) AgentToolResult {
	return m.runBrowserTool(ctx, q, call, bridgeBrowserRequest{Action: "status"})
}

func (m *agentJobManager) toolBrowserOpen(ctx context.Context, q AgentJob, call AgentToolCall) AgentToolResult {
	raw := strings.TrimSpace(call.Target)
	u, err := url.Parse(raw)
	if err != nil || u == nil || (u.Scheme != "http" && u.Scheme != "https") || strings.TrimSpace(u.Host) == "" {
		return AgentToolResult{ID: call.ID, Name: call.Name, Summary: "http:// 또는 https:// 형식의 올바른 웹 주소를 지정하세요."}
	}
	return m.runBrowserTool(ctx, q, call, bridgeBrowserRequest{
		Action: "open",
		URL:    u.String(),
		TabID:  strings.TrimSpace(call.Action),
	})
}

func (m *agentJobManager) toolBrowserRead(ctx context.Context, q AgentJob, call AgentToolCall) AgentToolResult {
	return m.runBrowserTool(ctx, q, call, bridgeBrowserRequest{
		Action: "read",
		TabID:  strings.TrimSpace(call.Target),
	})
}

func (m *agentJobManager) toolBrowserClick(ctx context.Context, q AgentJob, call AgentToolCall) AgentToolResult {
	return m.runBrowserTool(ctx, q, call, bridgeBrowserRequest{
		Action: "click",
		Target: strings.TrimSpace(call.Target),
		TabID:  strings.TrimSpace(call.Action),
	})
}

func (m *agentJobManager) toolBrowserType(ctx context.Context, q AgentJob, call AgentToolCall) AgentToolResult {
	act := strings.TrimSpace(call.Action)
	submit := strings.EqualFold(act, "submit") || strings.EqualFold(act, "enter")
	tabID := ""
	if !submit && !strings.EqualFold(act, "none") {
		tabID = act
	}
	return m.runBrowserTool(ctx, q, call, bridgeBrowserRequest{
		Action:  "type",
		Target:  strings.TrimSpace(call.Target),
		Content: call.Content,
		Submit:  submit,
		TabID:   tabID,
	})
}

func (m *agentJobManager) toolBrowserScroll(ctx context.Context, q AgentJob, call AgentToolCall) AgentToolResult {
	dir := strings.ToLower(strings.TrimSpace(call.Target))
	if dir == "" {
		dir = "down"
	}
	return m.runBrowserTool(ctx, q, call, bridgeBrowserRequest{
		Action: "scroll",
		Target: dir,
		TabID:  strings.TrimSpace(call.Action),
	})
}

func (m *agentJobManager) toolBrowserScreenshot(ctx context.Context, q AgentJob, call AgentToolCall) AgentToolResult {
	return m.runBrowserTool(ctx, q, call, bridgeBrowserRequest{
		Action: "screenshot",
		TabID:  strings.TrimSpace(call.Target),
	})
}
