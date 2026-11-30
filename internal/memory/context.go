package memory

import (
	"math"
	"sort"
	"strings"

	"chakshu/internal/event"
	"chakshu/internal/stats"
)

// GetModelContextLimit returns the maximum context window tokens for the given model or agent.
func GetModelContextLimit(model, agent string) int {
	cleanModel := strings.ToLower(strings.TrimSpace(model))
	cleanAgent := strings.ToLower(strings.TrimSpace(agent))

	// Exact match first
	if val, ok := ModelContextLimits[cleanModel]; ok {
		return val
	}

	// Sort keys by length descending so longer/more specific prefixes (e.g. "gemini-1.5-pro", "o1-mini")
	// match before shorter generic prefixes (e.g. "gemini", "o1")
	var keys []string
	for k := range ModelContextLimits {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		return len(keys[i]) > len(keys[j])
	})

	if cleanModel != "" {
		for _, key := range keys {
			if strings.HasPrefix(cleanModel, key) || strings.Contains(cleanModel, key) {
				return ModelContextLimits[key]
			}
		}
	}

	if cleanAgent != "" {
		for _, key := range keys {
			if strings.Contains(cleanAgent, key) {
				return ModelContextLimits[key]
			}
		}
	}

	return ModelContextLimits["default"]
}

// AnalyzeSessionContext computes context saturation, trajectory points, composition breakdown,
// and memory bloat hotspots for a chronological slice of tool calls.
func AnalyzeSessionContext(calls []event.ToolCall, persistentRuleTokens int) (
	ContextSaturationReport,
	[]MemoryTrajectoryPoint,
	MemoryComposition,
	[]MemoryTrajectoryPoint,
) {
	if len(calls) == 0 {
		capTokens := ModelContextLimits["default"]
		return ContextSaturationReport{
			Model:                 "unknown",
			ContextCapacityTokens: capTokens,
			CurrentContextTokens:  persistentRuleTokens,
			PeakContextTokens:     persistentRuleTokens,
			UtilizationPercent:    0,
			Status:                "optimal",
			TurnsToExhaustion:     -1,
			EstimatedTokens:       true,
		}, []MemoryTrajectoryPoint{}, MemoryComposition{}, []MemoryTrajectoryPoint{}
	}

	// Sort calls chronologically
	sortedCalls := make([]event.ToolCall, len(calls))
	copy(sortedCalls, calls)
	sort.Slice(sortedCalls, func(i, j int) bool {
		return sortedCalls[i].Timestamp.Before(sortedCalls[j].Timestamp)
	})

	// Detect primary model and whether real token counts exist
	primaryModel := ""
	agent := ""
	hasReal := false
	for _, c := range sortedCalls {
		if c.Model != "" && primaryModel == "" {
			primaryModel = c.Model
		}
		if c.Agent != "" && agent == "" {
			agent = c.Agent
		}
		if c.InputTokens > 0 || c.OutputTokens > 0 {
			hasReal = true
		}
	}

	capacity := GetModelContextLimit(primaryModel, agent)

	trajectory := []MemoryTrajectoryPoint{}
	bloatHotspots := []MemoryTrajectoryPoint{}

	totalTurnTokens := 0
	currentCumulative := persistentRuleTokens
	peakTokens := persistentRuleTokens
	compactionEvents := 0
	lastReportedInput := 0

	toolOutputTokens := 0
	userPromptTokens := 0
	agentOutputTokens := 0

	for idx, c := range sortedCalls {
		inTok, outTok := c.InputTokens, c.OutputTokens
		if !hasReal {
			inTok = stats.EstimateTokens(c.Input)
			outTok = stats.EstimateTokens(c.Output)
		}

		turnDelta := 0
		if hasReal && c.InputTokens > 0 {
			// In transcript models that record full prompt input tokens per turn (e.g. Claude Code):
			// If input tokens decreased significantly, a context compaction / truncation event occurred.
			if lastReportedInput > 0 && c.InputTokens < (lastReportedInput*8)/10 {
				compactionEvents++
			}
			lastReportedInput = c.InputTokens
			currentCumulative = c.InputTokens + c.OutputTokens
			turnDelta = c.OutputTokens
		} else {
			// Accumulate delta tokens
			turnDelta = inTok + outTok
			currentCumulative += turnDelta
		}

		if currentCumulative > peakTokens {
			peakTokens = currentCumulative
		}
		totalTurnTokens += turnDelta

		// Categorize for composition
		if c.Tool == "user_prompt" || (c.Kind == "message" && strings.Contains(strings.ToLower(c.Tool), "user")) {
			userPromptTokens += inTok + outTok
		} else if c.Kind == "message" {
			agentOutputTokens += outTok
			if inTok > 0 && !hasReal {
				userPromptTokens += inTok
			}
		} else {
			// Tool invocation
			toolOutputTokens += inTok + outTok
		}

		// Detect memory spike: turn adding > 8,000 tokens or > 3x average
		isSpike := false
		reason := ""
		if turnDelta > 8000 {
			isSpike = true
			reason = "High payload injection (>8k tokens)"
		} else if idx > 2 && turnDelta > 4000 && turnDelta > (totalTurnTokens/(idx+1))*3 {
			isSpike = true
			reason = "Sudden memory spike (>3x turn average)"
		}

		pt := MemoryTrajectoryPoint{
			StepIndex:        idx + 1,
			CallID:           c.ID,
			Timestamp:        c.Timestamp,
			Tool:             c.Tool,
			TurnTokens:       turnDelta,
			CumulativeTokens: currentCumulative,
			IsSpike:          isSpike,
			SpikeReason:      reason,
		}
		trajectory = append(trajectory, pt)
		if isSpike {
			bloatHotspots = append(bloatHotspots, pt)
		}
	}

	// Sort hotspots by TurnTokens descending and keep top 5
	sort.Slice(bloatHotspots, func(i, j int) bool {
		return bloatHotspots[i].TurnTokens > bloatHotspots[j].TurnTokens
	})
	if len(bloatHotspots) > 5 {
		bloatHotspots = bloatHotspots[:5]
	}

	// Utilization
	utilization := (float64(currentCumulative) / float64(capacity)) * 100.0
	if utilization > 100.0 {
		utilization = 100.0
	}

	status := "optimal"
	if utilization >= 75.0 {
		status = "critical"
	} else if utilization >= 50.0 {
		status = "elevated"
	}

	// Turns to exhaustion
	turnsToExhaustion := -1
	numTurns := len(sortedCalls)
	if numTurns > 0 && currentCumulative < capacity {
		avgPerTurn := float64(totalTurnTokens) / float64(numTurns)
		if avgPerTurn > 0 {
			rem := float64(capacity - currentCumulative)
			turnsToExhaustion = int(math.Ceil(rem / avgPerTurn))
		}
	} else if currentCumulative >= capacity {
		turnsToExhaustion = 0
	}

	report := ContextSaturationReport{
		Model:                 primaryModel,
		ContextCapacityTokens: capacity,
		CurrentContextTokens:  currentCumulative,
		PeakContextTokens:     peakTokens,
		UtilizationPercent:    math.Round(utilization*10) / 10,
		Status:                status,
		TurnsToExhaustion:     turnsToExhaustion,
		CompactionEventsCount: compactionEvents,
		EstimatedTokens:       !hasReal,
	}

	// Composition percentages
	compTotal := toolOutputTokens + persistentRuleTokens + userPromptTokens + agentOutputTokens
	if compTotal == 0 {
		compTotal = 1
	}

	composition := MemoryComposition{
		ToolOutputTokens:     toolOutputTokens,
		ToolOutputPercent:    math.Round((float64(toolOutputTokens)/float64(compTotal))*1000) / 10,
		RulesAndSystemTokens: persistentRuleTokens,
		RulesSystemPercent:   math.Round((float64(persistentRuleTokens)/float64(compTotal))*1000) / 10,
		UserPromptTokens:     userPromptTokens,
		UserPromptPercent:    math.Round((float64(userPromptTokens)/float64(compTotal))*1000) / 10,
		AgentOutputTokens:    agentOutputTokens,
		AgentOutputPercent:   math.Round((float64(agentOutputTokens)/float64(compTotal))*1000) / 10,
		TotalTokens:          compTotal,
	}

	return report, trajectory, composition, bloatHotspots
}
