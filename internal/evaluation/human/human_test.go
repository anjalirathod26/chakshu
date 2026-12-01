package human

import (
	"strings"
	"testing"

	"chakshu/internal/evaluation"
)

func TestValidateAndBuildHumanFeedback(t *testing.T) {
	fb, err := ValidateAndBuild("run_123", Submission{
		TargetCallID:  "call_7",
		Dimension:     evaluation.DimOutputQuality,
		Verdict:       evaluation.StatusPartial,
		RewardPoints:  8,
		PenaltyPoints: 3,
		Comment:       "Helpful review but leaked token ghp_1234567890abcdefghij123456 in example.",
		Reviewer:      "alice",
	})
	if err != nil {
		t.Fatalf("ValidateAndBuild failed: %v", err)
	}
	if fb.Verdict != evaluation.StatusPartial || fb.Reviewer != "alice" {
		t.Fatalf("unexpected feedback fields: %+v", fb)
	}
	if strings.Contains(fb.Comment, "ghp_1234567890abcdefghij123456") {
		t.Fatalf("expected secret in human comment to be redacted, got: %s", fb.Comment)
	}
	if len(fb.EvidenceRefs) != 1 || fb.EvidenceRefs[0] != "call_7" {
		t.Fatalf("expected target_call_id added to EvidenceRefs, got %v", fb.EvidenceRefs)
	}

	// Reject negative points
	if _, err := ValidateAndBuild("run_123", Submission{RewardPoints: -5, Verdict: evaluation.StatusPass}); err == nil {
		t.Fatalf("expected error on negative reward points")
	}
}
