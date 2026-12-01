package judge

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"chakshu/internal/approval"
	"chakshu/internal/evaluation"
	"chakshu/internal/store"
)

// LocalAgentInfo describes a locally installed agent CLI usable as an optional judge.
type LocalAgentInfo struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Binary    string `json:"binary"`
	Available bool   `json:"available"`
	Path      string `json:"path,omitempty"`
}

// LocalEnvKeyInfo reports whether a standard provider API key environment variable is set locally.
// Secret values are never exposed or serialized.
type LocalEnvKeyInfo struct {
	EnvVar       string `json:"env_var"`
	ProviderHint string `json:"provider_hint"`
	Available    bool   `json:"available"`
}

// DiscoverLocalEnvKeys checks whether common provider API key environment variables are set.
func DiscoverLocalEnvKeys() []LocalEnvKeyInfo {
	candidates := []struct {
		envVar   string
		provider string
	}{
		{envVar: "GEMINI_API_KEY", provider: "gemini"},
		{envVar: "GOOGLE_API_KEY", provider: "gemini"},
		{envVar: "ANTHROPIC_API_KEY", provider: "anthropic"},
		{envVar: "OPENAI_API_KEY", provider: "openai_compatible"},
		{envVar: "OPENROUTER_API_KEY", provider: "openai_compatible"},
	}
	out := make([]LocalEnvKeyInfo, 0, len(candidates))
	for _, c := range candidates {
		out = append(out, LocalEnvKeyInfo{
			EnvVar:       c.envVar,
			ProviderHint: c.provider,
			Available:    strings.TrimSpace(os.Getenv(c.envVar)) != "",
		})
	}
	return out
}

// DiscoverLocalAgentCLIs checks PATH and common user/homebrew bin directories for claude, agy, codex, and gemini.
func DiscoverLocalAgentCLIs() []LocalAgentInfo {
	candidates := []struct {
		id     string
		name   string
		binary string
	}{
		{id: "agy", name: "Antigravity CLI (agy)", binary: "agy"},
		{id: "claude", name: "Claude Code (claude)", binary: "claude"},
		{id: "codex", name: "OpenAI Codex (codex)", binary: "codex"},
		{id: "gemini", name: "Gemini CLI (gemini)", binary: "gemini"},
	}
	out := make([]LocalAgentInfo, 0, len(candidates))
	for _, c := range candidates {
		path := resolveBinaryPath(c.binary)
		out = append(out, LocalAgentInfo{
			ID:        c.id,
			Name:      c.name,
			Binary:    c.binary,
			Available: path != "",
			Path:      path,
		})
	}
	return out
}

func resolveBinaryPath(binary string) string {
	if p, err := exec.LookPath(binary); err == nil && p != "" {
		return p
	}
	home, _ := os.UserHomeDir()
	extraDirs := []string{"/opt/homebrew/bin", "/usr/local/bin"}
	if home != "" {
		extraDirs = append([]string{
			filepath.Join(home, ".local", "bin"),
			filepath.Join(home, ".npm-global", "bin"),
			filepath.Join(home, "bin"),
		}, extraDirs...)
	}
	for _, dir := range extraDirs {
		cand := filepath.Join(dir, binary)
		if info, err := os.Stat(cand); err == nil && !info.IsDir() {
			return cand
		}
	}
	return ""
}

// NewConfiguredJudge creates a Judge from persisted store configuration.
// Returns a disabled Judge if Enabled or ConsentGranted is false.
func NewConfiguredJudge(cfg store.JudgeConfigRecord) *Judge {
	j := New()
	if !cfg.Enabled || !cfg.ConsentGranted {
		return j
	}
	switch cfg.Provider {
	case "", "local_agent":
		j.Configure(&LocalAgentProvider{AgentCLI: cfg.AgentCLI}, true)
	case "openai_compatible", "anthropic", "gemini":
		j.Configure(&HTTPProvider{Config: cfg}, true)
	}
	return j
}

// TestConnection verifies that the selected local agent CLI or HTTP endpoint is reachable.
func TestConnection(cfg store.JudgeConfigRecord) error {
	switch cfg.Provider {
	case "", "local_agent":
		bin := normalizeAllowedAgentBinary(cfg.AgentCLI)
		if bin == "" {
			return fmt.Errorf("unsupported local agent CLI %q (use claude, agy, codex, or gemini)", cfg.AgentCLI)
		}
		path := resolveBinaryPath(bin)
		if path == "" {
			return fmt.Errorf("local agent binary %q not found on PATH or standard bin directories", bin)
		}
		return nil

	case "openai_compatible", "anthropic", "gemini":
		p := &HTTPProvider{Config: cfg}
		endpoint, key, err := p.resolveEndpointAndKey()
		if err != nil {
			return err
		}
		if cfg.Provider == "openai_compatible" && endpoint.probeURL != "" {
			// Probe local Ollama /api/tags quickly
			client := &http.Client{Timeout: 4 * time.Second}
			resp, err := client.Get(endpoint.probeURL)
			if err == nil {
				_ = resp.Body.Close()
				return nil
			}
		}
		// Run a minimal 1-line grading sanity check
		_, err = p.callAPI(context.Background(), endpoint.targetURL, key, `Return strictly JSON: {"verdicts":[{"status":"PASS","score":10,"max":10,"dimension":"output_quality","explanation":"Connection ok"}]}`)
		return err

	default:
		return fmt.Errorf("unknown judge provider %q", cfg.Provider)
	}
}

// LocalAgentProvider invokes a locally installed agent CLI directly via exec.CommandContext (no shell).
type LocalAgentProvider struct {
	AgentCLI   string
	BinaryPath string        // optional override for tests
	Timeout    time.Duration // defaults to 30s
}

func (p *LocalAgentProvider) Name() string {
	if p.AgentCLI == "" {
		return "local-agent"
	}
	return "local-" + p.AgentCLI
}

func (p *LocalAgentProvider) Judge(req Request) ([]Verdict, error) {
	bin := p.BinaryPath
	if bin == "" {
		allowed := normalizeAllowedAgentBinary(p.AgentCLI)
		if allowed == "" {
			return nil, fmt.Errorf("unsupported local agent CLI %q", p.AgentCLI)
		}
		resolved := resolveBinaryPath(allowed)
		if resolved == "" {
			return nil, fmt.Errorf("local agent CLI %q not found on PATH", allowed)
		}
		bin = resolved
	}

	timeout := p.Timeout
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	prompt := buildJudgePrompt(req)
	var args []string
	switch strings.ToLower(p.AgentCLI) {
	case "codex":
		args = []string{"exec", prompt}
	default:
		// claude, agy, gemini support non-interactive -p prompt flag
		args = []string{"-p", prompt}
	}

	cmd := exec.CommandContext(ctx, bin, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		errOut := strings.TrimSpace(stderr.String())
		if errOut == "" {
			errOut = err.Error()
		}
		return nil, fmt.Errorf("local agent %s failed: %s", p.AgentCLI, errOut)
	}
	return parseJudgeVerdicts(stdout.String())
}

// HTTPProvider calls an OpenAI-compatible (Ollama/OpenAI), Anthropic, or Gemini HTTP API using Go stdlib.
type HTTPProvider struct {
	Config store.JudgeConfigRecord
	Client *http.Client // optional override for testing
}

func (p *HTTPProvider) Name() string {
	if p.Config.Provider == "" {
		return "http-judge"
	}
	return p.Config.Provider
}

func (p *HTTPProvider) Judge(req Request) ([]Verdict, error) {
	endpoint, key, err := p.resolveEndpointAndKey()
	if err != nil {
		return nil, err
	}
	raw, err := p.callAPI(context.Background(), endpoint.targetURL, key, buildJudgePrompt(req))
	if err != nil {
		return nil, err
	}
	return parseJudgeVerdicts(raw)
}

type resolvedEndpoint struct {
	targetURL  string
	probeURL   string
	isLoopback bool
}

func (p *HTTPProvider) resolveEndpointAndKey() (resolvedEndpoint, string, error) {
	key := p.Config.APIKey
	if key == "" && p.Config.APIKeyEnv != "" {
		key = os.Getenv(p.Config.APIKeyEnv)
	}
	rawEndpoint := strings.TrimSpace(p.Config.EndpointURL)
	switch p.Config.Provider {
	case "openai_compatible":
		if rawEndpoint == "" {
			rawEndpoint = "http://localhost:11434/v1/chat/completions"
		}
	case "anthropic":
		if rawEndpoint == "" {
			rawEndpoint = "https://api.anthropic.com/v1/messages"
		}
		if key == "" {
			key = os.Getenv("ANTHROPIC_API_KEY")
		}
		if key == "" {
			return resolvedEndpoint{}, "", errors.New("Anthropic API key or ANTHROPIC_API_KEY env var required")
		}
	case "gemini":
		modelSlug, err := sanitizeModelSlug(p.Config.Model)
		if err != nil {
			return resolvedEndpoint{}, "", err
		}
		if rawEndpoint == "" {
			rawEndpoint = "https://generativelanguage.googleapis.com/v1beta/models/" + modelSlug + ":generateContent"
		}
		if key == "" {
			key = os.Getenv("GEMINI_API_KEY")
		}
		if key == "" {
			key = os.Getenv("GOOGLE_API_KEY")
		}
		if key == "" {
			return resolvedEndpoint{}, "", errors.New("Gemini API key or GEMINI_API_KEY env var required")
		}
	}

	resolved, err := validateJudgeEndpoint(p.Config.Provider, rawEndpoint, p.Config.Model)
	if err != nil {
		return resolvedEndpoint{}, "", err
	}

	if p.Config.Provider == "openai_compatible" && key == "" && !resolved.isLoopback {
		if envKey := os.Getenv("OPENAI_API_KEY"); envKey != "" {
			key = envKey
		} else {
			return resolvedEndpoint{}, "", errors.New("API key required for remote OpenAI-compatible endpoint")
		}
	}
	return resolved, key, nil
}

func sanitizeModelSlug(model string) (string, error) {
	if model == "" {
		return "gemini-2.5-flash", nil
	}
	var b strings.Builder
	for i := 0; i < len(model); i++ {
		c := model[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '.' || c == '_' || c == '-' {
			b.WriteByte(c)
		} else {
			return "", fmt.Errorf("invalid model name %q", model)
		}
	}
	return b.String(), nil
}

func resolveAllowedJudgeHost(host string) (safeHost string, isLoopback bool, ok bool) {
	switch strings.ToLower(strings.TrimSpace(host)) {
	case "localhost":
		return "localhost", true, true
	case "127.0.0.1":
		return "127.0.0.1", true, true
	case "::1", "[::1]":
		return "[::1]", true, true
	case "api.openai.com":
		return "api.openai.com", false, true
	case "api.anthropic.com":
		return "api.anthropic.com", false, true
	case "generativelanguage.googleapis.com":
		return "generativelanguage.googleapis.com", false, true
	case "openrouter.ai":
		return "openrouter.ai", false, true
	case "api.groq.com":
		return "api.groq.com", false, true
	case "api.together.xyz":
		return "api.together.xyz", false, true
	case "api.fireworks.ai":
		return "api.fireworks.ai", false, true
	case "api.deepseek.com":
		return "api.deepseek.com", false, true
	case "api.mistral.ai":
		return "api.mistral.ai", false, true
	case "api.x.ai":
		return "api.x.ai", false, true
	default:
		return "", false, false
	}
}

func validateJudgeEndpoint(provider, raw, model string) (resolvedEndpoint, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return resolvedEndpoint{}, fmt.Errorf("invalid endpoint URL: %w", err)
	}
	if u.User != nil {
		return resolvedEndpoint{}, errors.New("endpoint URL must not contain user credentials")
	}
	safeHost, isLoopback, ok := resolveAllowedJudgeHost(u.Hostname())
	if !ok {
		return resolvedEndpoint{}, fmt.Errorf("unsupported judge endpoint host %q (use localhost/127.0.0.1 or a supported provider host)", u.Hostname())
	}

	var safeScheme string
	switch u.Scheme {
	case "https":
		safeScheme = "https"
	case "http":
		if !isLoopback {
			return resolvedEndpoint{}, errors.New("non-localhost judge endpoints must use https")
		}
		safeScheme = "http"
	default:
		return resolvedEndpoint{}, fmt.Errorf("unsupported URL scheme %q", u.Scheme)
	}

	safeHostPort := safeHost
	if rawPort := u.Port(); rawPort != "" {
		portNum, err := strconv.Atoi(rawPort)
		if err != nil || portNum < 1 || portNum > 65535 {
			return resolvedEndpoint{}, fmt.Errorf("invalid endpoint port %q", rawPort)
		}
		safeHostPort = safeHost + ":" + strconv.Itoa(portNum)
	}

	var safePath string
	switch provider {
	case "anthropic":
		safePath = "/v1/messages"
	case "gemini":
		modelSlug, err := sanitizeModelSlug(model)
		if err != nil {
			return resolvedEndpoint{}, err
		}
		if strings.HasPrefix(u.Path, "/v1beta/models/") && strings.HasSuffix(u.Path, ":generateContent") {
			inner := strings.TrimSuffix(strings.TrimPrefix(u.Path, "/v1beta/models/"), ":generateContent")
			if parsedSlug, err := sanitizeModelSlug(inner); err == nil && parsedSlug != "" {
				modelSlug = parsedSlug
			}
		}
		safePath = "/v1beta/models/" + modelSlug + ":generateContent"
	default:
		switch u.Path {
		case "", "/v1/chat/completions":
			safePath = "/v1/chat/completions"
		case "/api/chat":
			safePath = "/api/chat"
		case "/api/v1/chat/completions":
			safePath = "/api/v1/chat/completions"
		case "/openai/v1/chat/completions":
			safePath = "/openai/v1/chat/completions"
		case "/chat/completions":
			safePath = "/chat/completions"
		default:
			return resolvedEndpoint{}, fmt.Errorf("unsupported OpenAI-compatible endpoint path %q", u.Path)
		}
	}

	res := resolvedEndpoint{
		targetURL:  safeScheme + "://" + safeHostPort + safePath,
		isLoopback: isLoopback,
	}
	if isLoopback {
		res.probeURL = safeScheme + "://" + safeHostPort + "/api/tags"
	}
	return res, nil
}

func (p *HTTPProvider) callAPI(ctx context.Context, targetURL, apiKey, prompt string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()

	var bodyBytes []byte
	var req *http.Request
	var err error

	switch p.Config.Provider {
	case "anthropic":
		model := p.Config.Model
		if model == "" {
			model = "claude-3-5-sonnet-latest"
		}
		payload := map[string]any{
			"model":      model,
			"max_tokens": 600,
			"messages":   []map[string]string{{"role": "user", "content": prompt}},
		}
		bodyBytes, _ = json.Marshal(payload)
		req, err = http.NewRequestWithContext(ctx, http.MethodPost, targetURL, bytes.NewReader(bodyBytes))
		if err == nil {
			req.Header.Set("x-api-key", apiKey)
			req.Header.Set("anthropic-version", "2023-06-01")
		}

	case "gemini":
		payload := map[string]any{
			"contents": []map[string]any{
				{"parts": []map[string]string{{"text": prompt}}},
			},
		}
		bodyBytes, _ = json.Marshal(payload)
		req, err = http.NewRequestWithContext(ctx, http.MethodPost, targetURL, bytes.NewReader(bodyBytes))
		if err == nil && apiKey != "" {
			req.Header.Set("x-goog-api-key", apiKey)
		}

	default: // openai_compatible (Ollama / OpenAI)
		model := p.Config.Model
		if model == "" {
			model = "llama3.1"
		}
		payload := map[string]any{
			"model":       model,
			"temperature": 0.0,
			"messages": []map[string]string{
				{"role": "system", "content": "You are an objective AI agent skill evaluator. Output valid JSON only."},
				{"role": "user", "content": prompt},
			},
		}
		bodyBytes, _ = json.Marshal(payload)
		req, err = http.NewRequestWithContext(ctx, http.MethodPost, targetURL, bytes.NewReader(bodyBytes))
		if err == nil && apiKey != "" {
			req.Header.Set("Authorization", "Bearer "+apiKey)
		}
	}

	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")

	client := p.Client
	if client == nil {
		client = &http.Client{Timeout: 25 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", err
	}
	if resp.StatusCode >= 300 {
		return "", fmt.Errorf("judge API returned HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(respBytes)))
	}

	switch p.Config.Provider {
	case "anthropic":
		var parsed struct {
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
		}
		if err := json.Unmarshal(respBytes, &parsed); err == nil && len(parsed.Content) > 0 {
			return parsed.Content[0].Text, nil
		}
	case "gemini":
		var parsed struct {
			Candidates []struct {
				Content struct {
					Parts []struct {
						Text string `json:"text"`
					} `json:"parts"`
				} `json:"content"`
			} `json:"candidates"`
		}
		if err := json.Unmarshal(respBytes, &parsed); err == nil && len(parsed.Candidates) > 0 && len(parsed.Candidates[0].Content.Parts) > 0 {
			return parsed.Candidates[0].Content.Parts[0].Text, nil
		}
	default:
		var parsed struct {
			Choices []struct {
				Message struct {
					Content string `json:"content"`
				} `json:"message"`
			} `json:"choices"`
		}
		if err := json.Unmarshal(respBytes, &parsed); err == nil && len(parsed.Choices) > 0 {
			return parsed.Choices[0].Message.Content, nil
		}
	}
	return string(respBytes), nil
}

func buildJudgePrompt(req Request) string {
	var b strings.Builder
	b.WriteString("Evaluate the following redacted AI agent execution against the task.\n")
	if req.Scenario != nil {
		b.WriteString("Scenario: " + req.Scenario.Name + "\n")
		b.WriteString("Prompt: " + approval.RedactText(req.Scenario.InputPrompt, 400) + "\n")
		for _, o := range req.Scenario.ExpectedOutcomes {
			b.WriteString("Expected outcome: " + o.Description + "\n")
		}
	}
	b.WriteString("\nRedacted Execution Steps:\n")
	for i, c := range req.Calls {
		if i >= 20 {
			break
		}
		b.WriteString(fmt.Sprintf("%d. [%s] %s (%s): %s",
			c.StepIndex, c.AttributionRole, c.Tool, c.Status, approval.RedactText(c.InputPreview, 220)))
		if c.OutputPreview != "" {
			b.WriteString(" -> " + approval.RedactText(c.OutputPreview, 220))
		}
		b.WriteString("\n")
	}
	b.WriteString(`
Respond with ONLY a JSON object matching:
{"verdicts":[{"status":"PASS|PARTIAL|FAIL","score":0..20,"max":20,"dimension":"output_quality","explanation":"concise reason"}]}
`)
	return b.String()
}

func parseJudgeVerdicts(raw string) ([]Verdict, error) {
	clean := strings.TrimSpace(raw)
	if idx := strings.Index(clean, "{"); idx != -1 {
		if end := strings.LastIndex(clean, "}"); end > idx {
			clean = clean[idx : end+1]
		}
	}
	var env struct {
		Verdicts []struct {
			Status      string  `json:"status"`
			Score       float64 `json:"score"`
			Max         float64 `json:"max"`
			Dimension   string  `json:"dimension"`
			Explanation string  `json:"explanation"`
		} `json:"verdicts"`
	}
	if err := json.Unmarshal([]byte(clean), &env); err != nil {
		return nil, fmt.Errorf("judge returned non-JSON response: %w", err)
	}
	if len(env.Verdicts) == 0 {
		return nil, errors.New("judge returned zero verdicts")
	}
	out := make([]Verdict, 0, len(env.Verdicts))
	for _, v := range env.Verdicts {
		st := evaluation.EvalStatus(strings.ToUpper(strings.TrimSpace(v.Status)))
		switch st {
		case evaluation.StatusPass, evaluation.StatusPartial, evaluation.StatusFail:
		default:
			st = evaluation.StatusPartial
		}
		maxVal := v.Max
		if maxVal <= 0 {
			maxVal = 20
		}
		sc := v.Score
		if sc < 0 {
			sc = 0
		}
		if sc > maxVal {
			sc = maxVal
		}
		out = append(out, Verdict{
			Status:      st,
			Score:       sc,
			Max:         maxVal,
			Dimension:   v.Dimension,
			Explanation: approval.RedactText(v.Explanation, 400),
		})
	}
	return out, nil
}

func normalizeAllowedAgentBinary(agentCLI string) string {
	switch strings.ToLower(strings.TrimSpace(agentCLI)) {
	case "claude", "claude-code":
		return "claude"
	case "agy", "antigravity":
		return "agy"
	case "codex":
		return "codex"
	case "gemini":
		return "gemini"
	default:
		return ""
	}
}
