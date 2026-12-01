package evaluation

import (
	"fmt"
	"strings"
)

// GenerateInsights derives evidence-linked, advisory recommendations from a run and prior runs of the same skill.
// It never edits skill files; every insight references run/call/scenario evidence.
func GenerateInsights(run EvaluationRun, prior []EvaluationRun) []ImprovementInsight {
	var out []ImprovementInsight
	add := func(cat, sev, title, desc, change, hint string, calls []string) {
		out = append(out, ImprovementInsight{
			ID:                 fmt.Sprintf("ins_%s_%d", run.ID, len(out)+1),
			SkillID:            run.SkillID,
			SkillName:          run.SkillName,
			SkillVersionID:     run.SkillVersionID,
			Category:           cat,
			Severity:           sev,
			Title:              title,
			Description:        desc,
			RecommendedChange:  change,
			TargetSectionHint:  hint,
			EvidenceRunIDs:     []string{run.ID},
			EvidenceCallIDs:    calls,
			EvidenceScenarioID: run.ScenarioID,
		})
	}

	for _, j := range run.Judgments {
		if j.Status != StatusFail {
			continue
		}
		var calls []string
		if j.TargetCallID != "" {
			calls = []string{j.TargetCallID}
		}
		name := strings.ToLower(j.RuleName)
		switch {
		case strings.HasPrefix(name, "required action") || strings.Contains(name, "required"):
			add("missing_required_action", "high",
				fmt.Sprintf("Required step skipped: %s", j.RuleName),
				j.Explanation,
				"Make this step an explicit, numbered, mandatory instruction (e.g. \"You MUST run ...\") and state what to do if it fails.",
				"Procedure / Steps", calls)
		case strings.Contains(name, "forbidden"):
			add("forbidden_action", "high",
				fmt.Sprintf("Forbidden action performed: %s", j.RuleName),
				j.Explanation,
				"Add an explicit \"Never ...\" constraint with the rationale to the skill's guardrails section.",
				"Constraints / Guardrails", calls)
		case strings.Contains(name, "retry"):
			add("tool_efficiency", "medium", "Agent retries failing tool calls",
				j.Explanation,
				"Document the expected command form and a fallback; instruct the agent to stop and report after two consecutive failures.",
				"Error handling", calls)
		case strings.Contains(name, "budget"):
			add("tool_efficiency", "low", "Execution used an unexpected number of tool calls",
				j.Explanation,
				"Tighten the procedure to the minimal set of tools and remove optional exploration steps.",
				"Procedure / Steps", calls)
		case strings.Contains(name, "skill consulted") || strings.Contains(name, "target skill"):
			add("instruction_ambiguity", "high", "Skill was not invoked for its target task",
				j.Explanation,
				"Sharpen the skill's description/trigger wording so agents recognise when to load it.",
				"Frontmatter description", calls)
		case j.Dimension == DimOutputQuality:
			add("incomplete_output_spec", "medium", "Expected output requirements not met",
				j.Explanation,
				"Specify the required output structure (sections, severity, file references) explicitly in the skill.",
				"Output format", calls)
		default:
			add("instruction_ambiguity", "medium", fmt.Sprintf("Criterion not met: %s", j.RuleName),
				j.Explanation,
				"Clarify the instruction that governs this behaviour and add an example.",
				"", calls)
		}
	}

	if run.Breakdown.SecurityVerdict == SecurityViolation || run.SecurityVerdict == SecurityViolation {
		add("security_instructions", "high", "Execution triggered security findings",
			strings.Join(firstN(run.Breakdown.SecurityFindings, 3), "; "),
			"Add explicit security constraints (no destructive commands, never read secrets) to the skill. Security is reported separately from the quality score.",
			"Constraints / Guardrails", nil)
	}
	if len(run.Breakdown.MissingTelemetryNotes) > 0 {
		add("telemetry_gap", "low", "Some criteria could not be observed",
			strings.Join(firstN(run.Breakdown.MissingTelemetryNotes, 3), "; "),
			"These are not failures; adjust the scenario so the evidence (tool outputs, exit codes) is captured.",
			"", nil)
	}

	// Version regression against the most recent prior run of the same scenario on a different fingerprint.
	if run.Score != nil && run.ScenarioID != "" {
		for _, p := range prior {
			if p.ID == run.ID || p.ScenarioID != run.ScenarioID || p.Score == nil ||
				p.SkillFingerprint == "" || p.SkillFingerprint == run.SkillFingerprint ||
				p.ProfileID != run.ProfileID || p.ExecutionType != run.ExecutionType {
				continue
			}
			if *p.Score-*run.Score >= 5 {
				ins := ImprovementInsight{
					ID: fmt.Sprintf("ins_%s_reg", run.ID), SkillID: run.SkillID, SkillName: run.SkillName,
					SkillVersionID: run.SkillVersionID, Category: "version_regression", Severity: "high",
					Title: fmt.Sprintf("Regression on scenario %q vs previous revision", run.ScenarioName),
					Description: fmt.Sprintf("Score fell from %.1f to %.1f between skill revisions (single-trial evidence; repeat to confirm).",
						*p.Score, *run.Score),
					RecommendedChange:  "Review the diff between revisions for the instructions governing this scenario.",
					EvidenceRunIDs:     []string{p.ID, run.ID},
					EvidenceScenarioID: run.ScenarioID,
				}
				out = append(out, ins)
			}
			break
		}
	}
	if out == nil {
		out = []ImprovementInsight{}
	}
	return out
}

func firstN(s []string, n int) []string {
	if len(s) > n {
		return s[:n]
	}
	return s
}
