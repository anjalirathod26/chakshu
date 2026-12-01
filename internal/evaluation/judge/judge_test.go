package judge

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"chakshu/internal/evaluation"
	"chakshu/internal/store"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type fakeProvider struct{ called bool }

func (f *fakeProvider) Name() string { return "fake" }
func (f *fakeProvider) Judge(Request) ([]Verdict, error) {
	f.called = true
	return []Verdict{{Status: evaluation.StatusPass, Max: 10, Explanation: "ok"}}, nil
}

func TestJudgeDisabledByDefaultAndRequiresConsent(t *testing.T) {
	j := New()
	if j.Enabled() {
		t.Fatal("judge must be disabled by default")
	}
	p := &fakeProvider{}
	j.Configure(p, false)
	if j.Enabled() {
		t.Fatal("judge must stay disabled without consent")
	}
	if _, _, err := j.Evaluate("r", evaluation.ExecutionAssociation{}, nil, nil); err == nil || p.called {
		t.Fatal("provider must not be called without consent")
	}
	j.Configure(p, true)
	js, _, err := j.Evaluate("r", evaluation.ExecutionAssociation{}, nil, nil)
	if err != nil || len(js) != 1 || js[0].EarnedReward != 10 {
		t.Fatalf("unexpected judgments: %v %v", js, err)
	}
}

func TestLocalAgentProviderAndDiscovery(t *testing.T) {
	list := DiscoverLocalAgentCLIs()
	if len(list) != 4 {
		t.Fatalf("expected 4 local agent CLI entries (claude, agy, codex, gemini), got %d", len(list))
	}
	if runtime.GOOS == "windows" {
		return
	}
	binPath := filepath.Join(t.TempDir(), "mock-claude")
	script := "#!/bin/sh\necho '{\"verdicts\":[{\"status\":\"PASS\",\"score\":18,\"max\":20,\"dimension\":\"output_quality\",\"explanation\":\"Clear review\"}]}'\n"
	if err := os.WriteFile(binPath, []byte(script), 0o755); err != nil {
		t.Fatalf("write mock cli: %v", err)
	}

	p := &LocalAgentProvider{AgentCLI: "claude", BinaryPath: binPath}
	verdicts, err := p.Judge(Request{
		Calls: []evaluation.AttributedCallSummary{{StepIndex: 1, Tool: "read_file", Status: "ok", InputPreview: "main.go"}},
	})
	if err != nil || len(verdicts) != 1 || verdicts[0].Score != 18 {
		t.Fatalf("LocalAgentProvider failed: verdicts=%+v err=%v", verdicts, err)
	}
}

func TestHTTPProviderOpenAIAnthropicGemini(t *testing.T) {
	mockClient := &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			var payload any
			switch {
			case r.Header.Get("x-api-key") != "":
				payload = map[string]any{
					"content": []map[string]string{{"text": `{"verdicts":[{"status":"PASS","score":20,"max":20,"dimension":"output_quality","explanation":"anthropic ok"}]}`}},
				}
			case r.Header.Get("x-goog-api-key") != "":
				payload = map[string]any{
					"candidates": []map[string]any{
						{"content": map[string]any{"parts": []map[string]string{{"text": `{"verdicts":[{"status":"PARTIAL","score":12,"max":20,"dimension":"output_quality","explanation":"gemini partial"}]}`}}}},
					},
				}
			default:
				payload = map[string]any{
					"choices": []map[string]any{
						{"message": map[string]string{"content": `{"verdicts":[{"status":"PASS","score":19,"max":20,"dimension":"output_quality","explanation":"ollama ok"}]}`}},
					},
				}
			}
			b, _ := json.Marshal(payload)
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(bytes.NewReader(b)),
				Header:     make(http.Header),
			}, nil
		}),
	}

	// 1. OpenAI-compatible (Ollama)
	pOAI := &HTTPProvider{Config: store.JudgeConfigRecord{Provider: "openai_compatible", EndpointURL: "http://localhost:11434/v1/chat/completions", Model: "llama3.1"}, Client: mockClient}
	v1, err := pOAI.Judge(Request{})
	if err != nil || len(v1) != 1 || v1[0].Score != 19 {
		t.Fatalf("openai_compatible judge failed: %+v err=%v", v1, err)
	}

	// 2. Anthropic
	pAnt := &HTTPProvider{Config: store.JudgeConfigRecord{Provider: "anthropic", EndpointURL: "https://api.anthropic.com/v1/messages", APIKey: "sk-ant-test"}, Client: mockClient}
	v2, err := pAnt.Judge(Request{})
	if err != nil || len(v2) != 1 || v2[0].Explanation != "anthropic ok" {
		t.Fatalf("anthropic judge failed: %+v err=%v", v2, err)
	}

	// 3. Gemini
	pGem := &HTTPProvider{Config: store.JudgeConfigRecord{Provider: "gemini", EndpointURL: "https://generativelanguage.googleapis.com/v1beta/models/gemini:generateContent", APIKey: "gem-test"}, Client: mockClient}
	v3, err := pGem.Judge(Request{})
	if err != nil || len(v3) != 1 || v3[0].Status != evaluation.StatusPartial {
		t.Fatalf("gemini judge failed: %+v err=%v", v3, err)
	}
}
