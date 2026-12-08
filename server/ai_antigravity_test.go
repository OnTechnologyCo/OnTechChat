package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestAntigravityDefaultAndValidation(t *testing.T) {
	cfg := defaultAIConfig()
	types := map[string]bool{}
	for _, p := range cfg.Providers {
		types[p.Type] = true
	}
	for _, want := range []string{"antigravity_cli", "codex_cli", "claude_cli", "openai_compatible"} {
		if !types[want] {
			t.Fatalf("defaultAIConfig missing provider type %q", want)
		}
	}
	if cliCommandName("antigravity_cli") != "agy" {
		t.Fatalf("unexpected cliCommandName: %q", cliCommandName("antigravity_cli"))
	}
	if !isAutomaticAgentProvider("antigravity_cli") {
		t.Fatal("antigravity_cli must be accepted as automatic agent provider")
	}
	cfg.Enabled = true
	cfg.DefaultModelID = "agy-neon"
	for i := range cfg.Providers {
		if cfg.Providers[i].Type == "antigravity_cli" {
			cfg.Providers[i].Enabled = true
		}
	}
	cfg.Models = []AIModelConfig{{
		ID: "agy-neon", ProviderID: "antigravity-cli", Name: "Antigravity Neon",
		Model: "gemini-4-neon-high", Enabled: true, DefaultEffort: "high",
		AllowedEfforts: []string{"low", "medium", "high"}, SupportedEfforts: []string{"low", "medium", "high"},
	}}
	if err := validateAIConfig(cfg); err != nil {
		t.Fatalf("valid antigravity config rejected: %v", err)
	}
	badCfg := cfg
	badCfg.Providers = append([]AIProviderConfig(nil), cfg.Providers...)
	for i := range badCfg.Providers {
		if badCfg.Providers[i].Type == "antigravity_cli" {
			badCfg.Providers[i].Executable = ""
		}
	}
	if err := validateAIConfig(badCfg); err == nil {
		t.Fatal("blank antigravity executable should fail validation")
	}
}

func TestAntigravityStreamExecutionAndObservedModel(t *testing.T) {
	exe := filepath.Join(t.TempDir(), "agy.exe")
	if err := os.WriteFile(exe, []byte("fake"), 0o600); err != nil {
		t.Fatal(err)
	}
	ndjson := strings.Join([]string{
		`{"event":"init","conversation_id":"c1","init":{"model":"gemini-4-hydrogen-low","cwd":"C:\\temp"}}`,
		`{"event":"step_update","step_update":{"state":"DONE","step_type":"agent_response","text_delta":"OK"}}`,
		`{"event":"result","result":{"status":"SUCCESS","response":"안녕하세요, 정상 응답입니다.\n"}}`,
	}, "\n") + "\n"
	runner := &fakeAIRunner{stdout: []byte(ndjson)}
	x := &defaultAIExecutor{httpClient: http.DefaultClient, runner: runner}
	result, err := x.Execute(context.Background(), AIProviderConfig{
		ID: "antigravity-cli", Type: "antigravity_cli", Enabled: true, Executable: exe,
	}, AIModelConfig{Model: "gemini-4-hydrogen-low"}, "high", []AIWireMessage{{Role: "user", Content: "테스트 \"인용\"\n둘째 줄"}})
	if err != nil {
		t.Fatalf("execute antigravity failed: %v", err)
	}
	if result.Content != "안녕하세요, 정상 응답입니다." || result.ObservedModel != "gemini-4-hydrogen-low" || result.SentEffort != "" {
		t.Fatalf("unexpected result: %+v", result)
	}
	joined := strings.Join(runner.args, " ")
	for _, flag := range []string{"--disable-slash-commands", "--sandbox", "--input-format stream-json", "--output-format stream-json", "--model gemini-4-hydrogen-low"} {
		if !strings.Contains(joined, flag) {
			t.Fatalf("missing flag %q in %q", flag, joined)
		}
	}
	if strings.Contains(joined, "--effort") {
		t.Fatalf("effort-suffixed model must not receive conflicting --effort flag: %q", joined)
	}
	// default model omits --model and forwards explicit --effort cleanly
	defaultArgs := strings.Join(buildAntigravityCLIArgs("default", "medium", ""), " ")
	if strings.Contains(defaultArgs, "--model") || !strings.Contains(defaultArgs, "--effort medium") {
		t.Fatalf("unexpected default args: %q", defaultArgs)
	}
	var sent struct {
		Event   string        `json:"event"`
		Message AIWireMessage `json:"message"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(runner.stdin)), &sent); err != nil {
		t.Fatalf("stdin not valid JSON: %v (%s)", err, runner.stdin)
	}
	if sent.Event != "user" || sent.Message.Role != "user" || !strings.Contains(sent.Message.Content, `테스트 \"인용\"\n둘째 줄`) {
		t.Fatalf("unexpected stdin envelope: %+v", sent)
	}

	// Auth error mapping
	runner.stdout = []byte(`{"event":"result","result":{"status":"ERROR","error":"401 Unauthorized: please login"}}` + "\n")
	_, err = x.Execute(context.Background(), AIProviderConfig{Type: "antigravity_cli", Enabled: true, Executable: exe}, AIModelConfig{Model: "gemini-4-neon-high"}, aiProviderDefaultEffort, []AIWireMessage{{Role: "user", Content: "hi"}})
	var ae AIExecutionError
	if !errors.As(err, &ae) || ae.Code != "AI_CLI_AUTH_REQUIRED" {
		t.Fatalf("expected AI_CLI_AUTH_REQUIRED, got %v", err)
	}
}

func TestAntigravityAgentPlannerStructuredOutput(t *testing.T) {
	exe := filepath.Join(t.TempDir(), "agy.exe")
	if err := os.WriteFile(exe, []byte("fake"), 0o600); err != nil {
		t.Fatal(err)
	}
	runner := &fakeAIRunner{stdout: []byte(`{"event":"result","result":{"status":"SUCCESS","response":"{\"final\":\"완료\",\"tool_calls\":[]}","structured_output":{"final":"완료","tool_calls":[]}}}` + "\n")}
	planner := &claudeAgentPlanner{runner: runner}
	turn, err := planner.Next(context.Background(), AIProviderConfig{
		ID: "antigravity-cli", Type: "antigravity_cli", Enabled: true, Executable: exe,
	}, AIModelConfig{Model: "gemini-4-neon-high"}, "medium", AgentPlannerInput{Request: "요약해줘", Policy: "규칙", Turn: 1})
	if err != nil {
		t.Fatalf("planner failed: %v", err)
	}
	if turn.Final != "완료" || len(turn.ToolCalls) != 0 {
		t.Fatalf("unexpected turn: %+v", turn)
	}
	if !strings.Contains(strings.Join(runner.args, " "), "--json-schema") {
		t.Fatalf("expected --json-schema in args: %v", runner.args)
	}
}

func TestAntigravityImageUnsupportedAndWindowsCandidates(t *testing.T) {
	// Antigravity CLI now supports image inputs via staged attachments/ files + read_file.
	ctx := withAIMedia(context.Background(), &aiMedia{Inputs: []aiInputFile{{ImagePath: "sample.png", StageName: "input-1.png", Data: []byte("png"), File: Attachment{Name: "sample.png", MIME: "image/png"}}}})
	if err := requireCLIImageSupport(ctx, AIProviderConfig{Type: "antigravity_cli"}); err != nil {
		t.Fatalf("antigravity_cli should allow image inputs, got %v", err)
	}
	// Claude CLI still blocks non-historical image inputs.
	err := requireCLIImageSupport(ctx, AIProviderConfig{Type: "claude_cli"})
	var ae AIExecutionError
	if !errors.As(err, &ae) || ae.Code != "AI_IMAGE_PROVIDER_UNSUPPORTED" {
		t.Fatalf("expected AI_IMAGE_PROVIDER_UNSUPPORTED for claude_cli, got %v", err)
	}
	// Historical images from earlier turns must not block plain text chat on Claude CLI either.
	histCtx := withAIMedia(context.Background(), &aiMedia{Inputs: []aiInputFile{{ImagePath: "old.png", Historical: true}}})
	if err := requireCLIImageSupport(histCtx, AIProviderConfig{Type: "claude_cli"}); err != nil {
		t.Fatalf("historical image should not block text chat on claude_cli: %v", err)
	}
	// Staging helper writes attachments/input-1.png and builds prompt hint.
	dir := t.TempDir()
	m := mediaFrom(ctx)
	if err := stageAntigravityInputFiles(dir, m); err != nil {
		t.Fatalf("stageAntigravityInputFiles failed: %v", err)
	}
	if got, err := os.ReadFile(filepath.Join(dir, "attachments", "input-1.png")); err != nil || string(got) != "png" {
		t.Fatalf("staged attachment missing: %q %v", string(got), err)
	}
	hint := antigravityInputFilesPromptHint(m)
	if !strings.Contains(hint, "attachments/input-1.png") || !strings.Contains(hint, "read_file") {
		t.Fatalf("unexpected prompt hint: %s", hint)
	}
	if runtime.GOOS == "windows" {
		found := false
		for _, c := range windowsCLIExecutableCandidates("antigravity_cli") {
			if strings.HasSuffix(strings.ToLower(c), filepath.Join("agy", "bin", "agy.exe")) {
				found = true
				break
			}
		}
		if !found {
			t.Fatal("windowsCLIExecutableCandidates(antigravity_cli) missing agy\\bin\\agy.exe")
		}
	}
}

func TestAIRoomStaleModelFallsBackToActiveDefault(t *testing.T) {
	a := &App{cfg: Config{AI: aiTestConfig()}}
	p, m, eff, err := a.resolveAIRuntimeForRoom("deleted-old-model-id", "high")
	if err != nil {
		t.Fatalf("expected fallback to default model, got error: %v", err)
	}
	if p.ID != "test" || m.ID != "test-model" || eff != aiProviderDefaultEffort {
		t.Fatalf("unexpected fallback runtime: p=%s m=%s eff=%s", p.ID, m.ID, eff)
	}
}

type antigravityRetryRunner struct {
	calls [][]string
}

func (r *antigravityRetryRunner) Run(_ context.Context, _ string, args []string, _, _ string) ([]byte, []byte, error) {
	r.calls = append(r.calls, append([]string(nil), args...))
	joined := strings.Join(args, " ")
	if strings.Contains(joined, "--model stale-model") {
		return []byte(`{"event":"result","result":{"status":"ERROR","error":"invalid model selection: model stale-model is not recognized as a known model"}}` + "\n"), nil, errors.New("exit 1")
	}
	return []byte(`{"event":"result","result":{"status":"SUCCESS","response":"자동 복구 응답"}}` + "\n"), nil, nil
}

func TestAntigravityModelEffortFallbackAndFailureClassification(t *testing.T) {
	// 1. Parenthesized effort suffix omits --effort
	args := buildAntigravityCLIArgs("Gemini 4 Neon (High)", "medium", "")
	if strings.Contains(strings.Join(args, " "), "--effort") {
		t.Fatalf("parenthesized effort model should omit --effort: %v", args)
	}

	// 2. Generic failure containing init JSON "model" must NOT be misclassified as AI_CLI_MODEL_REJECTED
	diag := []byte("{\"event\":\"init\",\"init\":{\"model\":\"gemini-4-neon\"}}\n{\"event\":\"result\",\"result\":{\"status\":\"ERROR\",\"error\":\"temporary backend 503\"}}\n")
	err := antigravityFailure(context.Background(), diag)
	var ae AIExecutionError
	if !errors.As(err, &ae) || ae.Code != "AI_CLI_FAILED" {
		t.Fatalf("expected AI_CLI_FAILED, got %+v", err)
	}

	// 3. Quota / rate limit classified accurately
	quotaDiag := []byte(`{"event":"result","result":{"status":"ERROR","error":"429 RESOURCE_EXHAUSTED quota exceeded"}}`)
	err = antigravityFailure(context.Background(), quotaDiag)
	if !errors.As(err, &ae) || ae.Code != "AI_RATE_LIMITED" {
		t.Fatalf("expected AI_RATE_LIMITED, got %+v", err)
	}

	// 4. Stale model automatically falls back to default agy model and succeeds
	exe := filepath.Join(t.TempDir(), "agy.exe")
	if err := os.WriteFile(exe, []byte("fake"), 0o600); err != nil {
		t.Fatal(err)
	}
	rr := &antigravityRetryRunner{}
	p := AIProviderConfig{ID: "antigravity-cli", Type: "antigravity_cli", Enabled: true, Executable: exe}
	text, _, _, err := runAntigravity(context.Background(), rr, p, "stale-model", "high", "안녕", "")
	if err != nil || text != "자동 복구 응답" {
		t.Fatalf("expected automatic default fallback success, got text=%q err=%v calls=%v", text, err, rr.calls)
	}
	if len(rr.calls) < 2 {
		t.Fatalf("expected retry calls, got %v", rr.calls)
	}

	// 5. Direct LocalService auth failure explicitly points to Tray Bridge
	directAuthErr := antigravityFailureWithBridge(context.Background(), []byte(`{"event":"result","result":{"status":"ERROR","error":"401 unauthenticated"}}`), false)
	if !errors.As(directAuthErr, &ae) || ae.Code != "AI_CLI_AUTH_REQUIRED" || !strings.Contains(ae.Public, "트레이") {
		t.Fatalf("expected tray bridge guidance on non-bridge auth error, got %+v", directAuthErr)
	}
	// Bare word "login" in an unrelated error must not be misclassified as auth required
	unrelatedErr := antigravityFailureWithBridge(context.Background(), []byte(`{"event":"result","result":{"status":"ERROR","error":"failed to parse login_page.html"}}`), true)
	if !errors.As(unrelatedErr, &ae) || ae.Code != "AI_CLI_FAILED" {
		t.Fatalf("expected AI_CLI_FAILED for unrelated error mentioning login, got %+v", unrelatedErr)
	}

	// 6. Gemini JSON schema must NEVER contain empty strings inside any enum, and "none" decodes to empty
	for name, rawSchema := range map[string]string{"agentPlannerSchema": agentPlannerSchema, "codexAgentSchema": codexAgentSchema()} {
		var parsed any
		if err := json.Unmarshal([]byte(rawSchema), &parsed); err != nil {
			t.Fatalf("%s invalid JSON: %v", name, err)
		}
		var checkEnums func(any)
		checkEnums = func(v any) {
			switch x := v.(type) {
			case map[string]any:
				if enumRaw, ok := x["enum"].([]any); ok {
					for _, item := range enumRaw {
						if s, ok := item.(string); ok && s == "" {
							t.Fatalf("%s contains forbidden empty string in enum", name)
						}
					}
				}
				for _, child := range x {
					checkEnums(child)
				}
			case []any:
				for _, child := range x {
					checkEnums(child)
				}
			}
		}
		checkEnums(parsed)
	}
	turn, err := decodeAgentTurn([]byte(`{"final":"안녕","tool_calls":[],"ai_avatar_action":"none","ai_mood":"none"}`))
	if err != nil || turn.AIAvatarAction != "" || turn.AIMood != "" || turn.Final != "안녕" {
		t.Fatalf("expected none values to normalize to empty, got %+v err=%v", turn, err)
	}

	// 7. AGY_ERROR INVALID_ARGUMENT extracts cleanly as AGENT_PLANNER_SCHEMA (allows direct fallback)
	agySchemaErr := []byte("AGY_ERROR: {\"short_error\":\"INVALID_ARGUMENT (code 400): enum[0]: cannot be empty\",\"status\":\"INVALID_ARGUMENT\",\"error_code\":400}\n{\"event\":\"init\",\"init\":{\"tools\":[\"list_plugin_accounts\"]}}\n")
	schemaErr := antigravityFailureWithBridge(context.Background(), agySchemaErr, true)
	if !errors.As(schemaErr, &ae) || ae.Code != "AGENT_PLANNER_SCHEMA" || !canFallbackToDirectChat(schemaErr) {
		t.Fatalf("expected AGENT_PLANNER_SCHEMA fallback-eligible error, got %+v", schemaErr)
	}
}
