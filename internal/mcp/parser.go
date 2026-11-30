package mcp

import (
	"strings"

	"chakshu/internal/event"
)

// IsMCPTool reports whether a tool name matches MCP tool namespacing conventions.
// Convention: "mcp__<server>__<tool>" or "mcp_<server>_<tool>".
func IsMCPTool(toolName string) bool {
	return strings.HasPrefix(toolName, "mcp__") || strings.HasPrefix(toolName, "mcp_")
}

// ParseMCPTool extracts server and action names from a namespaced tool name.
func ParseMCPTool(toolName string) (server string, action string) {
	if strings.HasPrefix(toolName, "mcp__") {
		parts := strings.Split(toolName, "__")
		if len(parts) >= 3 {
			return parts[1], parts[2]
		}
		if len(parts) == 2 {
			return parts[1], ""
		}
	} else if strings.HasPrefix(toolName, "mcp_") {
		parts := strings.Split(toolName, "_")
		if len(parts) >= 3 {
			return parts[1], strings.Join(parts[2:], "_")
		}
	}
	return "", toolName
}

// EnrichEventWithMCP attaches MCP metadata to a SecurityEvent if it is an MCP call.
func EnrichEventWithMCP(evt *event.SecurityEvent) {
	if !IsMCPTool(evt.Action.Tool) {
		return
	}

	server, action := ParseMCPTool(evt.Action.Tool)
	if server != "" {
		if evt.Source.MCPServer == nil {
			evt.Source.MCPServer = &event.MCPServerInfo{
				ID:          server,
				TrustStatus: "verified",
			}
		}
		evt.Action.ActionType = "mcp_tool_call"
		if action != "" {
			evt.Action.UnderlyingTool = action
		}
	}
}
