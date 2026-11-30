package memory

import (
	"io"
	"math"
	"os"

	"chakshu/internal/stats"
)

// CalculateMemoryTax aggregates total persistent memory tokens and computes the estimated
// continuous prompt tax ($ per 100 interaction turns) for a given agent or model.
func CalculateMemoryTax(items []MemoryBankItem, agent string) (totalTokens int, costPer100Turns float64) {
	for _, it := range items {
		totalTokens += it.TokenCount
	}

	// Calculate USD cost for totalTokens input across 100 turns
	// Cost per turn = stats.Cost(agent, totalTokens, 0)
	costPerTurn := stats.Cost(agent, totalTokens, 0)
	costPer100Turns = math.Round(costPerTurn*100.0*10000.0) / 10000.0

	return totalTokens, costPer100Turns
}

// readFileSnippet reads up to maxBytes from the given file path.
func readFileSnippet(path string, maxBytes int) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	buf := make([]byte, maxBytes)
	n, err := f.Read(buf)
	if err != nil && err != io.EOF {
		return nil, err
	}
	return buf[:n], nil
}
