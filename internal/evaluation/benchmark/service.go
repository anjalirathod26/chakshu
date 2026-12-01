package benchmark

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"chakshu/internal/evaluation"
)

// Service manages BenchmarkSuite and BenchmarkScenario lifecycles.
type Service struct {
	repo evaluation.Repository
}

// NewService creates a Benchmark Studio service backed by repo.
func NewService(repo evaluation.Repository) *Service {
	return &Service{repo: repo}
}

func newID(prefix string) string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return fmt.Sprintf("%s_%d_%s", prefix, time.Now().UTC().UnixMilli(), hex.EncodeToString(b[:]))
}

// CreateSuite validates and persists a new BenchmarkSuite (optionally cloned from a TemplateID).
func (s *Service) CreateSuite(suite evaluation.BenchmarkSuite) (evaluation.BenchmarkSuite, error) {
	if suite.TemplateID != "" && len(suite.Scenarios) == 0 {
		for _, tpl := range BuiltinTemplates() {
			if tpl.ID == suite.TemplateID || tpl.TemplateID == suite.TemplateID {
				if suite.Name == "" {
					suite.Name = tpl.Name
				}
				if suite.Description == "" {
					suite.Description = tpl.Description
				}
				if suite.Category == "" {
					suite.Category = tpl.Category
				}
				if len(suite.Tags) == 0 {
					suite.Tags = append([]string{}, tpl.Tags...)
				}
				if suite.TargetSkill == "" {
					suite.TargetSkill = tpl.TargetSkill
				}
				if suite.ProfileID == "" {
					suite.ProfileID = tpl.ProfileID
				}
				suite.Scenarios = append([]evaluation.BenchmarkScenario{}, tpl.Scenarios...)
				break
			}
		}
	}

	if suite.ID == "" {
		suite.ID = newID("suite")
	}
	if suite.ProfileID == "" {
		suite.ProfileID = evaluation.DefaultProfileID
	}
	if suite.SchemaVersion == "" {
		suite.SchemaVersion = BenchmarkSchemaVersion
	}
	if suite.Version <= 0 {
		suite.Version = 1
	}

	for i := range suite.Scenarios {
		suite.Scenarios[i].SuiteID = suite.ID
		if suite.Scenarios[i].ID == "" {
			suite.Scenarios[i].ID = fmt.Sprintf("%s_sc_%d", suite.ID, i+1)
		}
		if suite.Scenarios[i].TargetSkill == "" && suite.TargetSkill != "" {
			suite.Scenarios[i].TargetSkill = suite.TargetSkill
		}
		if suite.Scenarios[i].ProfileID == "" {
			suite.Scenarios[i].ProfileID = suite.ProfileID
		}
	}

	if err := ValidateSuite(&suite); err != nil {
		return evaluation.BenchmarkSuite{}, err
	}
	suite.ScenarioCount = len(suite.Scenarios)

	if err := s.repo.SaveBenchmarkSuite(suite); err != nil {
		return evaluation.BenchmarkSuite{}, err
	}
	saved, err := s.repo.GetBenchmarkSuite(suite.ID)
	if err != nil || saved == nil {
		return suite, err
	}
	return *saved, nil
}

// UpdateSuite validates and updates an existing suite, incrementing its version.
func (s *Service) UpdateSuite(suiteID string, patch evaluation.BenchmarkSuite) (evaluation.BenchmarkSuite, error) {
	existing, err := s.repo.GetBenchmarkSuite(suiteID)
	if err != nil {
		return evaluation.BenchmarkSuite{}, err
	}
	if existing == nil {
		return evaluation.BenchmarkSuite{}, errors.New("benchmark suite not found")
	}

	if patch.Name != "" {
		existing.Name = patch.Name
	}
	if patch.Description != "" {
		existing.Description = patch.Description
	}
	if patch.Category != "" {
		existing.Category = patch.Category
	}
	if patch.Tags != nil {
		existing.Tags = patch.Tags
	}
	if patch.TargetSkill != "" {
		existing.TargetSkill = patch.TargetSkill
	}
	if patch.ProfileID != "" {
		existing.ProfileID = patch.ProfileID
	}
	existing.Version++

	if patch.Scenarios != nil {
		for i := range patch.Scenarios {
			patch.Scenarios[i].SuiteID = suiteID
			if patch.Scenarios[i].ID == "" {
				patch.Scenarios[i].ID = newID("sc")
			}
		}
		existing.Scenarios = patch.Scenarios
	}

	if err := ValidateSuite(existing); err != nil {
		return evaluation.BenchmarkSuite{}, err
	}
	if err := s.repo.SaveBenchmarkSuite(*existing); err != nil {
		return evaluation.BenchmarkSuite{}, err
	}
	updated, err := s.repo.GetBenchmarkSuite(suiteID)
	if err != nil || updated == nil {
		return *existing, err
	}
	return *updated, nil
}

func (s *Service) ListSuites() ([]evaluation.BenchmarkSuite, error) {
	return s.repo.ListBenchmarkSuites()
}

func (s *Service) GetSuite(suiteID string) (*evaluation.BenchmarkSuite, error) {
	return s.repo.GetBenchmarkSuite(suiteID)
}

func (s *Service) DeleteSuite(suiteID string) error {
	return s.repo.DeleteBenchmarkSuite(suiteID)
}

// CreateScenario adds a validated scenario to an existing BenchmarkSuite.
func (s *Service) CreateScenario(suiteID string, sc evaluation.BenchmarkScenario) (evaluation.BenchmarkScenario, error) {
	suite, err := s.repo.GetBenchmarkSuite(suiteID)
	if err != nil {
		return evaluation.BenchmarkScenario{}, err
	}
	if suite == nil {
		return evaluation.BenchmarkScenario{}, errors.New("parent benchmark suite not found")
	}
	sc.SuiteID = suiteID
	if sc.ID == "" {
		sc.ID = newID("sc")
	}
	if sc.TargetSkill == "" {
		sc.TargetSkill = suite.TargetSkill
	}
	if sc.ProfileID == "" {
		sc.ProfileID = suite.ProfileID
	}
	if err := ValidateScenario(&sc); err != nil {
		return evaluation.BenchmarkScenario{}, err
	}
	if err := s.repo.SaveBenchmarkScenario(sc); err != nil {
		return evaluation.BenchmarkScenario{}, err
	}
	saved, err := s.repo.GetBenchmarkScenario(sc.ID)
	if err != nil || saved == nil {
		return sc, err
	}
	return *saved, nil
}

// UpdateScenario validates and updates an existing BenchmarkScenario.
func (s *Service) UpdateScenario(scenarioID string, patch evaluation.BenchmarkScenario) (evaluation.BenchmarkScenario, error) {
	existing, err := s.repo.GetBenchmarkScenario(scenarioID)
	if err != nil {
		return evaluation.BenchmarkScenario{}, err
	}
	if existing == nil {
		return evaluation.BenchmarkScenario{}, errors.New("scenario not found")
	}
	patch.ID = existing.ID
	patch.SuiteID = existing.SuiteID
	patch.CreatedAt = existing.CreatedAt
	if patch.ProfileID == "" {
		patch.ProfileID = existing.ProfileID
	}
	if err := ValidateScenario(&patch); err != nil {
		return evaluation.BenchmarkScenario{}, err
	}
	if err := s.repo.SaveBenchmarkScenario(patch); err != nil {
		return evaluation.BenchmarkScenario{}, err
	}
	saved, err := s.repo.GetBenchmarkScenario(scenarioID)
	if err != nil || saved == nil {
		return patch, err
	}
	return *saved, nil
}

func (s *Service) ListScenarios(suiteID string) ([]evaluation.BenchmarkScenario, error) {
	return s.repo.ListBenchmarkScenarios(suiteID)
}

func (s *Service) DeleteScenario(scenarioID string) error {
	return s.repo.DeleteBenchmarkScenario(scenarioID)
}

// ImportAndSave parses a JSON or YAML suite payload, assigns fresh IDs when needed, and persists it.
func (s *Service) ImportAndSave(raw []byte, formatHint string) (evaluation.BenchmarkSuite, error) {
	parsed, err := ImportSuite(raw, formatHint)
	if err != nil {
		return evaluation.BenchmarkSuite{}, err
	}
	// Always ensure imported suite doesn't accidentally overwrite an unrelated existing ID unless empty
	if parsed.ID != "" {
		if existing, _ := s.repo.GetBenchmarkSuite(parsed.ID); existing != nil {
			parsed.ID = newID("suite")
			for i := range parsed.Scenarios {
				parsed.Scenarios[i].ID = fmt.Sprintf("%s_sc_%d", parsed.ID, i+1)
			}
		}
	}
	return s.CreateSuite(parsed)
}
