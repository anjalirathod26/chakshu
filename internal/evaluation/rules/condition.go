// Package rules implements Chakshu's safe, declarative, deterministic evaluation rule engine.
package rules

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"chakshu/internal/evaluation"
	"chakshu/internal/event"
	"chakshu/internal/formatter"
)

// Supported deterministic condition types.
const (
	CondSkillInvoked    = "skill_invoked"
	CondRequiredTool    = "required_tool"
	CondForbiddenTool   = "forbidden_tool"
	CondToolStatus      = "tool_status"
	CondArgValidation   = "arg_validation"
	CondOutputCondition = "output_condition"
	CondRetryThreshold  = "retry_threshold"
	CondActionCount     = "action_count"
	CondExpectedOutcome = "expected_outcome"
)

const maxRuleRegexLength = 512

// crossAgentToolFamilies maps canonical tool intents to agent-specific tool names across Codex, Claude Code, and Gemini CLI.
var crossAgentToolFamilies = map[string][]string{
	"run_command":  {"run_command", "exec_command", "exec", "bash", "terminal", "shell"},
	"exec_command": {"run_command", "exec_command", "exec", "bash", "terminal", "shell"},
	"bash":         {"run_command", "exec_command", "exec", "bash", "terminal", "shell"},
	"read_file":    {"read_file", "view", "read", "cat"},
	"write_file":   {"write_file", "edit_file", "apply_patch", "write", "edit", "multi_edit"},
	"edit_file":    {"write_file", "edit_file", "apply_patch", "write", "edit", "multi_edit"},
}

// ValidateRule ensures an EvaluationRule is safe (no code execution, bounded regexes, non-negative points).
func ValidateRule(r *evaluation.EvaluationRule) error {
	if r == nil {
		return errors.New("rule cannot be nil")
	}
	r.Name = strings.TrimSpace(r.Name)
	if r.Name == "" {
		return errors.New("rule name is required")
	}
	if r.RewardPoints < 0 || r.PenaltyPoints < 0 {
		return fmt.Errorf("rule %q reward_points and penalty_points must be >= 0", r.Name)
	}
	if r.Method == "" {
		r.Method = evaluation.MethodDeterministic
	}
	if r.Scope == "" {
		r.Scope = evaluation.ScopeExecution
	}
	if r.Dimension == "" {
		r.Dimension = evaluation.DimInstructionAdherence
	}
	if r.Severity == "" {
		r.Severity = evaluation.SeverityMedium
	}
	if r.Method == evaluation.MethodDeterministic {
		switch r.Condition.Type {
		case CondSkillInvoked, CondRequiredTool, CondForbiddenTool, CondToolStatus,
			CondArgValidation, CondOutputCondition, CondRetryThreshold, CondActionCount, CondExpectedOutcome:
		default:
			return fmt.Errorf("rule %q has unsupported deterministic condition type %q", r.Name, r.Condition.Type)
		}
	}
	if err := compileBoundedRegex(r.Condition.ArgRegex); err != nil {
		return fmt.Errorf("rule %q invalid arg_regex: %w", r.Name, err)
	}
	if err := compileBoundedRegex(r.Condition.OutputRegex); err != nil {
		return fmt.Errorf("rule %q invalid output_regex: %w", r.Name, err)
	}
	return nil
}

func compileBoundedRegex(pattern string) error {
	if pattern == "" {
		return nil
	}
	if len(pattern) > maxRuleRegexLength {
		return fmt.Errorf("pattern length %d exceeds limit %d", len(pattern), maxRuleRegexLength)
	}
	_, err := regexp.Compile(pattern)
	return err
}

// ToolMatches checks whether call c matches any target tool name (supporting agent-agnostic tool families).
func ToolMatches(c event.ToolCall, targets []string) bool {
	if len(targets) == 0 {
		return c.Kind != "message"
	}
	actual := strings.ToLower(strings.TrimSpace(c.Tool))
	underlying := strings.ToLower(strings.TrimSpace(c.UnderlyingTool))
	for _, rawTarget := range targets {
		t := strings.ToLower(strings.TrimSpace(rawTarget))
		if t == "" {
			continue
		}
		if actual == t || underlying == t {
			return true
		}
		if fam, ok := crossAgentToolFamilies[t]; ok {
			for _, alias := range fam {
				if actual == alias || underlying == alias {
					return true
				}
			}
		}
	}
	return false
}

// ArgsMatch checks whether a ToolCall's input satisfies arg_key, arg_contains, arg_regex, and forbidden_arg constraints.
func ArgsMatch(c event.ToolCall, cond evaluation.RuleCondition) (matched bool, reason string) {
	unwrapped := formatter.UnwrapPayload(c.Input)
	combined := c.Input + "\n" + unwrapped

	if cond.ArgKey != "" {
		var parsed map[string]any
		if err := json.Unmarshal([]byte(c.Input), &parsed); err != nil {
			return false, fmt.Sprintf("input is not JSON containing key %q", cond.ArgKey)
		}
		found := false
		for k := range parsed {
			if strings.EqualFold(k, cond.ArgKey) {
				found = true
				break
			}
		}
		if !found {
			return false, fmt.Sprintf("missing required argument key %q", cond.ArgKey)
		}
	}

	if cond.ForbiddenArg != "" {
		if strings.Contains(strings.ToLower(combined), strings.ToLower(cond.ForbiddenArg)) {
			return false, fmt.Sprintf("contains forbidden argument %q", cond.ForbiddenArg)
		}
	}

	if cond.ArgContains != "" {
		if !strings.Contains(strings.ToLower(combined), strings.ToLower(cond.ArgContains)) {
			return false, fmt.Sprintf("argument does not contain %q", cond.ArgContains)
		}
	}

	if cond.ArgRegex != "" {
		re, err := regexp.Compile(cond.ArgRegex)
		if err != nil || !re.MatchString(combined) {
			return false, fmt.Sprintf("argument does not match pattern %q", cond.ArgRegex)
		}
	}

	return true, "arguments matched"
}
