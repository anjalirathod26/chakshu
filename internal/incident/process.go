package incident

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
)

// AgentProcess represents a verified running AI coding agent process.
type AgentProcess struct {
	PID     int    `json:"pid"`
	Agent   string `json:"agent"` // "claude", "codex", "gemini", "antigravity"
	Name    string `json:"name"`
	Command string `json:"command"`
}

type agentSignature struct {
	agent string
	name  string
	regex *regexp.Regexp
}

var agentSignatures = []agentSignature{
	{agent: "claude", name: "Claude Code", regex: regexp.MustCompile(`(?i)(?:^|/|\s)claude(?:$|\s)`)},
	{agent: "codex", name: "OpenAI Codex", regex: regexp.MustCompile(`(?i)(?:^|/|\s)codex(?:-code-mode-host|app-server)?(?:$|\s)`)},
	{agent: "gemini", name: "Gemini CLI", regex: regexp.MustCompile(`(?i)(?:^|/|\s)gemini(?:$|\s)`)},
	{agent: "antigravity", name: "Antigravity CLI", regex: regexp.MustCompile(`(?i)(?:^|/|\s)antigravity(?:$|\s)`)},
	{agent: "cursor", name: "Cursor Agent", regex: regexp.MustCompile(`(?i)(?:^|/)(?:Cursor\.app|\.cursor/|cursor-agent)(?:$|/)`)},
	{agent: "windsurf", name: "Windsurf Agent", regex: regexp.MustCompile(`(?i)(?:^|/)(?:Windsurf\.app|\.windsurf)(?:$|/)`)},
	{agent: "aider", name: "Aider", regex: regexp.MustCompile(`(?i)(?:^|/|\s)aider(?:$|\s)`)},
}

// DiscoverAgentProcesses scans OS process tables to find currently running AI agent processes.
func DiscoverAgentProcesses() ([]AgentProcess, error) {
	cmd := exec.Command("ps", "-eo", "pid,command")
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return nil, err
	}

	myPID := os.Getpid()
	lines := strings.Split(out.String(), "\n")
	var processes []AgentProcess
	seen := make(map[int]bool)

	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "PID") {
			continue
		}

		parts := strings.Fields(line)
		if len(parts) < 2 {
			continue
		}

		pid, err := strconv.Atoi(parts[0])
		if err != nil || pid == myPID || seen[pid] {
			continue
		}

		fullCmd := strings.Join(parts[1:], " ")

		// Exclude grep, system frameworks, and chakshu itself
		if strings.Contains(fullCmd, "grep") || strings.Contains(fullCmd, "chakshu") || strings.Contains(fullCmd, "/System/Library/") {
			continue
		}

		for _, sig := range agentSignatures {
			if sig.regex.MatchString(fullCmd) {
				seen[pid] = true
				processes = append(processes, AgentProcess{
					PID:     pid,
					Agent:   sig.agent,
					Name:    sig.name,
					Command: fullCmd,
				})
				break
			}
		}
	}

	return processes, nil
}

// ValidateAgentPID checks whether a given PID corresponds to a verified running agent.
func ValidateAgentPID(pid int) (*AgentProcess, error) {
	procs, err := DiscoverAgentProcesses()
	if err != nil {
		return nil, err
	}
	for _, p := range procs {
		if p.PID == pid {
			return &p, nil
		}
	}
	return nil, fmt.Errorf("PID %d is not a recognized active AI agent process", pid)
}
