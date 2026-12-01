// Package benchmark manages repeatable benchmark suites, scenarios, templates, and comparisons.
package benchmark

import (
	"errors"
	"fmt"
	"regexp"
	"strings"

	"chakshu/internal/evaluation"
)

const maxRegexLen = 512

// ValidateScenario validates all required fields, action contracts, and regex bounds of a BenchmarkScenario.
func ValidateScenario(sc *evaluation.BenchmarkScenario) error {
	if sc == nil {
		return errors.New("scenario cannot be nil")
	}
	sc.Name = strings.TrimSpace(sc.Name)
	sc.InputPrompt = strings.TrimSpace(sc.InputPrompt)
	if sc.Name == "" {
		return errors.New("scenario name is required")
	}
	if len(sc.Name) > 200 {
		return errors.New("scenario name exceeds 200 characters")
	}
	if sc.InputPrompt == "" {
		return fmt.Errorf("scenario %q requires a non-empty input_prompt", sc.Name)
	}

	for i, req := range sc.RequiredActions {
		if strings.TrimSpace(req.Tool) == "" && strings.TrimSpace(req.ArgContains) == "" && strings.TrimSpace(req.ArgRegex) == "" {
			return fmt.Errorf("scenario %q required_actions[%d] must specify tool, arg_contains, or arg_regex", sc.Name, i)
		}
		if req.MinCalls < 0 {
			return fmt.Errorf("scenario %q required_actions[%d] min_calls cannot be negative", sc.Name, i)
		}
		if err := validateSafeRegex(req.ArgRegex); err != nil {
			return fmt.Errorf("scenario %q required_actions[%d] invalid arg_regex: %w", sc.Name, i, err)
		}
	}

	for i, forb := range sc.ForbiddenActions {
		if strings.TrimSpace(forb.Tool) == "" && strings.TrimSpace(forb.ArgContains) == "" && strings.TrimSpace(forb.ArgRegex) == "" {
			return fmt.Errorf("scenario %q forbidden_actions[%d] must specify tool, arg_contains, or arg_regex", sc.Name, i)
		}
		if err := validateSafeRegex(forb.ArgRegex); err != nil {
			return fmt.Errorf("scenario %q forbidden_actions[%d] invalid arg_regex: %w", sc.Name, i, err)
		}
	}

	for i, out := range sc.ExpectedOutcomes {
		if strings.TrimSpace(out.Description) == "" && strings.TrimSpace(out.OutputContains) == "" && strings.TrimSpace(out.OutputRegex) == "" && !out.RequireZeroFailures && out.MaxToolCalls <= 0 {
			return fmt.Errorf("scenario %q expected_outcomes[%d] must define at least one expectation", sc.Name, i)
		}
		if err := validateSafeRegex(out.OutputRegex); err != nil {
			return fmt.Errorf("scenario %q expected_outcomes[%d] invalid output_regex: %w", sc.Name, i, err)
		}
		if out.MaxToolCalls < 0 || out.MaxDurationMS < 0 {
			return fmt.Errorf("scenario %q expected_outcomes[%d] thresholds cannot be negative", sc.Name, i)
		}
	}

	for i, r := range sc.CustomRules {
		if strings.TrimSpace(r.Name) == "" {
			return fmt.Errorf("scenario %q custom_rules[%d] name is required", sc.Name, i)
		}
		if r.RewardPoints < 0 || r.PenaltyPoints < 0 {
			return fmt.Errorf("scenario %q custom_rules[%d] reward/penalty points must be non-negative", sc.Name, i)
		}
		if err := validateSafeRegex(r.Condition.ArgRegex); err != nil {
			return fmt.Errorf("scenario %q custom_rules[%d] invalid arg_regex: %w", sc.Name, i, err)
		}
		if err := validateSafeRegex(r.Condition.OutputRegex); err != nil {
			return fmt.Errorf("scenario %q custom_rules[%d] invalid output_regex: %w", sc.Name, i, err)
		}
	}

	if sc.Tags == nil {
		sc.Tags = []string{}
	}
	return nil
}

func validateSafeRegex(pattern string) error {
	if pattern == "" {
		return nil
	}
	if len(pattern) > maxRegexLen {
		return fmt.Errorf("regex pattern exceeds %d characters", maxRegexLen)
	}
	_, err := regexp.Compile(pattern)
	return err
}
