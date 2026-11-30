package policy

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"chakshu/internal/event"
)

type compiledRule struct {
	rule         Rule
	commandRegex *regexp.Regexp
	pathRegex    *regexp.Regexp
	payloadRegex *regexp.Regexp
}

// Engine evaluates security events against compiled security policies.
type Engine struct {
	rules []compiledRule
}

// NewEngine creates an engine initialized with the default policy ruleset.
func NewEngine() *Engine {
	e := &Engine{}
	e.LoadPolicySet(DefaultPolicySet())
	return e
}

// LoadPolicySet compiles and loads a ruleset into the engine.
func (e *Engine) LoadPolicySet(ps PolicySet) {
	for _, r := range ps.Rules {
		cr := compiledRule{rule: r}
		if r.Condition.CommandRegex != "" {
			cr.commandRegex, _ = regexp.Compile(r.Condition.CommandRegex)
		}
		if r.Condition.PathRegex != "" {
			cr.pathRegex, _ = regexp.Compile(r.Condition.PathRegex)
		}
		if r.Condition.PayloadRegex != "" {
			cr.payloadRegex, _ = regexp.Compile(r.Condition.PayloadRegex)
		}
		e.rules = append(e.rules, cr)
	}
}

// LoadPoliciesFromDir scans a directory for .json or .yaml policy definitions.
func (e *Engine) LoadPoliciesFromDir(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}

	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		ext := strings.ToLower(filepath.Ext(entry.Name()))
		if ext == ".json" {
			data, err := os.ReadFile(filepath.Join(dir, entry.Name()))
			if err != nil {
				continue
			}
			var ps PolicySet
			if err := json.Unmarshal(data, &ps); err == nil {
				e.LoadPolicySet(ps)
			}
		}
	}
	return nil
}

// Evaluate applies all compiled policies to a SecurityEvent, mutating its security context.
func (e *Engine) Evaluate(evt *event.SecurityEvent) {
	totalPenalty := 0
	highestSeverity := event.SeverityInfo
	var matchedViolations []event.PolicyViolation
	approvalRequired := false

	// Extract search targets from event
	cmdStr := ""
	if argCmd, ok := evt.Action.ArgumentsRedacted["command"].(string); ok {
		cmdStr = argCmd
	} else if raw, ok := evt.Action.ArgumentsRedacted["raw_payload"].(string); ok {
		cmdStr = raw
	}

	pathStr := ""
	if p, ok := evt.Action.ArgumentsRedacted["path"].(string); ok {
		pathStr = p
	} else if p, ok := evt.Action.ArgumentsRedacted["file_path"].(string); ok {
		pathStr = p
	}

	payloadStr := cmdStr + " " + pathStr

	for _, cr := range e.rules {
		r := cr.rule

		// Check tool matching
		if len(r.Condition.ToolMatches) > 0 {
			matched := false
			for _, t := range r.Condition.ToolMatches {
				if strings.EqualFold(evt.Action.Tool, t) {
					matched = true
					break
				}
			}
			if !matched {
				continue
			}
		}

		// Check agent matching
		if len(r.Condition.AgentMatches) > 0 {
			matched := false
			for _, a := range r.Condition.AgentMatches {
				if strings.EqualFold(evt.Actor.AgentID, a) {
					matched = true
					break
				}
			}
			if !matched {
				continue
			}
		}

		// Check action type
		if r.Condition.ActionType != "" && !strings.EqualFold(evt.Action.ActionType, r.Condition.ActionType) {
			continue
		}

		// Check exemptions
		exempt := false
		for _, ex := range r.Condition.ExemptCommands {
			if strings.Contains(cmdStr, ex) {
				exempt = true
				break
			}
		}
		if exempt {
			continue
		}

		// Check regex matches
		matched := false
		if cr.commandRegex != nil && cr.commandRegex.MatchString(cmdStr) {
			matched = true
		}
		if cr.pathRegex != nil && (cr.pathRegex.MatchString(pathStr) || cr.pathRegex.MatchString(cmdStr)) {
			matched = true
		}
		if cr.payloadRegex != nil && cr.payloadRegex.MatchString(payloadStr) {
			matched = true
		}

		if matched {
			totalPenalty += r.Action.RiskScorePenalty
			if r.Action.RequireApproval {
				approvalRequired = true
			}

			matchedViolations = append(matchedViolations, event.PolicyViolation{
				PolicyID:    r.ID,
				Name:        r.Name,
				Description: r.Description,
				Severity:    string(r.Action.Severity),
			})

			// Escalate severity
			highestSeverity = maxSeverity(highestSeverity, toEventSeverity(r.Action.Severity))

			if evt.Security.ThreatCategory == "" {
				evt.Security.ThreatCategory = r.Category
			}
		}
	}

	// Clamp risk score to [0, 100]
	if totalPenalty > 100 {
		totalPenalty = 100
	}
	evt.Security.RiskScore = totalPenalty
	evt.Security.Severity = highestSeverity
	evt.Security.PolicyViolations = matchedViolations

	if len(matchedViolations) > 0 {
		evt.Security.Decision = event.DecisionDetectedViolation
	} else {
		evt.Security.Decision = event.DecisionObservedClean
	}

	if approvalRequired {
		evt.Security.Approval.Required = true
		if evt.Security.Approval.Status == "" || evt.Security.Approval.Status == "NOT_REQUIRED" {
			evt.Security.Approval.Status = "REQUESTED"
		}
	}
}

func toEventSeverity(s Severity) event.Severity {
	switch s {
	case SeverityCritical:
		return event.SeverityCritical
	case SeverityHigh:
		return event.SeverityHigh
	case SeverityMedium:
		return event.SeverityMedium
	case SeverityLow:
		return event.SeverityLow
	default:
		return event.SeverityInfo
	}
}

func maxSeverity(s1, s2 event.Severity) event.Severity {
	rank := map[event.Severity]int{
		event.SeverityInfo:     0,
		event.SeverityLow:      1,
		event.SeverityMedium:   2,
		event.SeverityHigh:     3,
		event.SeverityCritical: 4,
	}
	if rank[s2] > rank[s1] {
		return s2
	}
	return s1
}
