package evaluation

import "testing"

func TestGenerateInsightsLinksEvidenceAndFlagsRegression(t *testing.T) {
	s1, s2 := 90.0, 60.0
	prior := []EvaluationRun{{ID: "old", ScenarioID: "sc", Score: &s1, SkillFingerprint: "fp1", ProfileID: "p", ExecutionType: ExecutionSkill}}
	run := EvaluationRun{
		ID: "new", ScenarioID: "sc", ScenarioName: "Auth", Score: &s2, SkillFingerprint: "fp2", ProfileID: "p", ExecutionType: ExecutionSkill,
		Judgments: []ActionJudgment{{RuleName: "Required action: run_command", Status: StatusFail, Explanation: "tests skipped", TargetCallID: "c9"}},
		Breakdown: ScoreBreakdown{SecurityVerdict: SecurityViolation, SecurityFindings: []string{"rm -rf"}},
	}
	ins := GenerateInsights(run, prior)
	cats := map[string]bool{}
	for _, i := range ins {
		cats[i.Category] = true
		if len(i.EvidenceRunIDs) == 0 {
			t.Fatalf("insight without evidence: %+v", i)
		}
	}
	for _, c := range []string{"missing_required_action", "security_instructions", "version_regression"} {
		if !cats[c] {
			t.Fatalf("missing insight category %s: %v", c, cats)
		}
	}
}
