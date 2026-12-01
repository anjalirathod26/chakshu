// Package human validates and processes manual developer evaluation feedback on EvaluationRuns.
package human

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"chakshu/internal/approval"
	"chakshu/internal/evaluation"
)

// Submission represents developer-submitted manual scoring or override feedback.
type Submission struct {
	TargetCallID  string                `json:"target_call_id,omitempty"`
	Dimension     string                `json:"dimension,omitempty"`
	Verdict       evaluation.EvalStatus `json:"verdict"` // PASS, FAIL, PARTIAL
	RewardPoints  float64               `json:"reward_points"`
	PenaltyPoints float64               `json:"penalty_points"`
	Comment       string                `json:"comment"`
	EvidenceRefs  []string              `json:"evidence_refs,omitempty"`
	Reviewer      string                `json:"reviewer,omitempty"`
}

// ValidateAndBuild validates human feedback and builds an immutable HumanFeedback record.
func ValidateAndBuild(runID string, sub Submission) (evaluation.HumanFeedback, error) {
	if strings.TrimSpace(runID) == "" {
		return evaluation.HumanFeedback{}, errors.New("run_id is required")
	}
	verdict := evaluation.EvalStatus(strings.ToUpper(strings.TrimSpace(string(sub.Verdict))))
	if verdict == "" {
		if sub.PenaltyPoints > sub.RewardPoints {
			verdict = evaluation.StatusFail
		} else if sub.RewardPoints > 0 {
			verdict = evaluation.StatusPass
		} else {
			verdict = evaluation.StatusPartial
		}
	}
	switch verdict {
	case evaluation.StatusPass, evaluation.StatusFail, evaluation.StatusPartial:
	default:
		return evaluation.HumanFeedback{}, fmt.Errorf("invalid human verdict %q (expected PASS, FAIL, or PARTIAL)", sub.Verdict)
	}
	if sub.RewardPoints < 0 || sub.PenaltyPoints < 0 {
		return evaluation.HumanFeedback{}, errors.New("reward_points and penalty_points must be non-negative")
	}
	if sub.RewardPoints > 100 || sub.PenaltyPoints > 100 {
		return evaluation.HumanFeedback{}, errors.New("reward_points and penalty_points cannot exceed 100")
	}

	comment := approval.RedactText(strings.TrimSpace(sub.Comment), 2000)
	if comment == "" && sub.RewardPoints == 0 && sub.PenaltyPoints == 0 && sub.Verdict == "" {
		return evaluation.HumanFeedback{}, errors.New("human feedback requires a verdict, reward/penalty adjustment, or comment")
	}

	reviewer := strings.TrimSpace(sub.Reviewer)
	if reviewer == "" {
		reviewer = "developer"
	}

	var b [5]byte
	_, _ = rand.Read(b[:])
	id := fmt.Sprintf("fb_%d_%s", time.Now().UTC().UnixMilli(), hex.EncodeToString(b[:]))

	refs := sub.EvidenceRefs
	if refs == nil {
		refs = []string{}
	}
	if sub.TargetCallID != "" {
		hasTarget := false
		for _, r := range refs {
			if r == sub.TargetCallID {
				hasTarget = true
				break
			}
		}
		if !hasTarget {
			refs = append(refs, sub.TargetCallID)
		}
	}

	return evaluation.HumanFeedback{
		ID:            id,
		RunID:         runID,
		TargetCallID:  sub.TargetCallID,
		Dimension:     sub.Dimension,
		Verdict:       verdict,
		RewardPoints:  sub.RewardPoints,
		PenaltyPoints: sub.PenaltyPoints,
		Comment:       comment,
		EvidenceRefs:  refs,
		Reviewer:      reviewer,
		CreatedAt:     time.Now().UTC(),
	}, nil
}
