package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
)

func isAutomaticAgentProvider(providerType string) bool {
	switch providerType {
	case "claude_cli", "codex_cli", "antigravity_cli":
		return true
	default:
		return false
	}
}

func antigravityModelHasEffortSuffix(model string) bool {
	m := strings.ToLower(strings.TrimSpace(model))
	for _, suffix := range []string{"-low", "-medium", "-high", "-xhigh", "-max"} {
		if strings.HasSuffix(m, suffix) {
			return true
		}
	}
	return false
}

func buildAntigravityCLIArgs(model, effort, schemaPath string) []string {
	args := []string{
		"--disable-slash-commands", "--sandbox",
		"--input-format", "stream-json", "--output-format", "stream-json",
	}
	trimmedModel := strings.TrimSpace(model)
	if trimmedModel != "" && !strings.EqualFold(trimmedModel, "default") {
		args = append(args, "--model", trimmedModel)
	}
	if effort != "" && effort != aiProviderDefaultEffort && !antigravityModelHasEffortSuffix(trimmedModel) {
		args = append(args, "--effort", effort)
	}
	if strings.TrimSpace(schemaPath) != "" {
		args = append(args, "--json-schema", schemaPath)
	}
	return args
}

func encodeAntigravityStreamInput(prompt string) (string, error) {
	payload := struct {
		Event   string        `json:"event"`
		Message AIWireMessage `json:"message"`
	}{
		Event:   "user",
		Message: AIWireMessage{Role: "user", Content: prompt},
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	return string(raw) + "\n", nil
}

func antigravityFailure(ctx context.Context, diagnostic []byte) error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return AIExecutionError{Code: "AI_TIMEOUT", Public: "AI 응답 시간이 초과되었습니다."}
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	text := strings.ToLower(string(diagnostic))
	code, message := "AI_CLI_FAILED", "Antigravity CLI 호출에 실패했습니다. 서버 실행 계정(트레이 → AI 서비스 계정 설정)에서 agy 로그인과 모델 설정을 확인하세요."
	switch {
	case strings.Contains(text, "401"), strings.Contains(text, "unauthorized"), strings.Contains(text, "not logged"), strings.Contains(text, "login"), strings.Contains(text, "authentication"), strings.Contains(text, "unauthenticated"), strings.Contains(text, "sign in"), strings.Contains(text, "credentials"):
		code, message = "AI_CLI_AUTH_REQUIRED", "Antigravity CLI 로그인이 필요합니다. 서버 서비스 실행 계정(트레이 → AI 서비스 계정 설정)에서 agy 로그인을 완료한 뒤 다시 시도하세요."
	case strings.Contains(text, "flag provided but not defined"), strings.Contains(text, "unknown flag"), strings.Contains(text, "unknown option"):
		code, message = "AI_CLI_VERSION_UNSUPPORTED", "설치 PC의 Antigravity CLI 버전이 실행 옵션을 지원하지 않습니다. agy를 업데이트한 뒤 다시 확인하세요."
	case strings.Contains(text, "conflicts with --effort"), strings.Contains(text, "invalid model"), strings.Contains(text, "unknown model"), strings.Contains(text, "model not found"), strings.Contains(text, "model"), strings.Contains(text, "effort"):
		code, message = "AI_CLI_MODEL_REJECTED", "Antigravity CLI가 선택한 모델 또는 추론 강도를 거부했습니다. 모델을 default로 두거나 agy models에 표시된 이름을 사용하세요."
	}
	return AIExecutionError{Code: code, Public: message}
}

type antigravityResultPayload struct {
	Status           string          `json:"status"`
	Response         string          `json:"response"`
	Error            string          `json:"error"`
	StructuredOutput json.RawMessage `json:"structured_output"`
}

func parseAntigravityResponse(out []byte) (string, json.RawMessage, string, error) {
	trimmed := bytes.TrimSpace(out)
	if len(trimmed) == 0 {
		return "", nil, "", AIExecutionError{Code: "AI_EMPTY_RESPONSE", Public: "Antigravity CLI가 빈 응답을 반환했습니다."}
	}
	var observed string
	var streamed strings.Builder
	var finalResult *antigravityResultPayload
	for _, line := range bytes.Split(trimmed, []byte("\n")) {
		line = bytes.TrimSpace(line)
		if len(line) == 0 {
			continue
		}
		var envelope struct {
			Event  string `json:"event"`
			Status string `json:"status"`
			Init   *struct {
				Model string `json:"model"`
			} `json:"init"`
			StepUpdate *struct {
				StepType  string `json:"step_type"`
				TextDelta string `json:"text_delta"`
			} `json:"step_update"`
			Result           *antigravityResultPayload `json:"result"`
			Response         string                    `json:"response"`
			Error            string                    `json:"error"`
			StructuredOutput json.RawMessage           `json:"structured_output"`
		}
		if err := json.Unmarshal(line, &envelope); err != nil {
			continue
		}
		if envelope.Event == "init" && envelope.Init != nil && strings.TrimSpace(envelope.Init.Model) != "" {
			observed = strings.TrimSpace(envelope.Init.Model)
		}
		if envelope.Event == "step_update" && envelope.StepUpdate != nil && envelope.StepUpdate.StepType == "agent_response" && envelope.StepUpdate.TextDelta != "" {
			streamed.WriteString(envelope.StepUpdate.TextDelta)
		}
		if envelope.Event == "result" && envelope.Result != nil {
			res := *envelope.Result
			finalResult = &res
		} else if envelope.Event == "" && envelope.Status != "" {
			finalResult = &antigravityResultPayload{
				Status:           envelope.Status,
				Response:         envelope.Response,
				Error:            envelope.Error,
				StructuredOutput: envelope.StructuredOutput,
			}
		}
	}
	streamedText := strings.TrimSpace(streamed.String())
	if finalResult == nil {
		if streamedText != "" {
			return streamedText, nil, observed, nil
		}
		return "", nil, observed, AIExecutionError{Code: "AI_RESPONSE_INVALID", Public: "Antigravity CLI 응답 형식을 읽지 못했습니다."}
	}
	if !strings.EqualFold(strings.TrimSpace(finalResult.Status), "SUCCESS") {
		if streamedText != "" && strings.TrimSpace(finalResult.Error) == "" {
			return streamedText, nil, observed, nil
		}
		diag := []byte(finalResult.Error)
		if len(diag) == 0 {
			diag = trimmed
		}
		return "", nil, observed, antigravityFailure(context.Background(), diag)
	}
	text := strings.TrimSpace(finalResult.Response)
	if text == "" {
		text = streamedText
	}
	structured := bytes.TrimSpace(finalResult.StructuredOutput)
	if text == "" && (len(structured) == 0 || bytes.Equal(structured, []byte("null"))) {
		return "", nil, observed, AIExecutionError{Code: "AI_EMPTY_RESPONSE", Public: "Antigravity CLI가 빈 응답을 반환했습니다."}
	}
	return text, structured, observed, nil
}

func runAntigravity(ctx context.Context, runner aiCommandRunner, p AIProviderConfig, model, effort, prompt, schema string) (string, json.RawMessage, string, error) {
	if err := requireCLIImageSupport(ctx, p); err != nil {
		return "", nil, "", err
	}
	executable, ok := resolveAIConfigurationExecutable(p)
	if !ok {
		if _, reason := aiCLIExecutableState(p); reason == "executable_access_denied" {
			return "", nil, "", AIExecutionError{Code: "AI_CLI_ACCESS_DENIED", Public: "서버 실행 계정이 Antigravity CLI 경로에 접근할 수 없습니다. CLI 경로와 실행 계정 권한을 확인하세요."}
		}
		return "", nil, "", AIExecutionError{Code: "AI_CLI_EXECUTABLE_MISSING", Public: "이 서버 PC에서 Antigravity CLI(agy)를 찾지 못했습니다. 설치 상태를 확인하거나 CLI 경로를 지정하세요."}
	}
	schemaPath := ""
	if strings.TrimSpace(schema) != "" {
		f, err := os.CreateTemp("", "ontech-agy-schema-*.json")
		if err != nil {
			return "", nil, "", err
		}
		schemaPath = f.Name()
		defer os.Remove(schemaPath)
		_, writeErr := f.WriteString(schema)
		closeErr := f.Close()
		if err = errors.Join(writeErr, closeErr); err != nil {
			return "", nil, "", err
		}
	}
	stdin, err := encodeAntigravityStreamInput(prompt)
	if err != nil {
		return "", nil, "", err
	}
	args := buildAntigravityCLIArgs(model, effort, schemaPath)
	execCtx := ctx
	if p.analysisOnly {
		execCtx = withAIMedia(ctx, nil)
	}
	workDir := ""
	_, _, isBridge := parseCLIBridgeExecutable(executable)
	if !isBridge && !p.analysisOnly && mediaFrom(execCtx) != nil {
		if tmpDir, tmpErr := os.MkdirTemp("", "ontech-agy-*"); tmpErr == nil {
			workDir = tmpDir
			defer os.RemoveAll(workDir)
		}
	}
	out, diagnostic, err := runner.Run(execCtx, executable, args, stdin, workDir)
	if err != nil {
		if errors.Is(err, os.ErrPermission) {
			return "", nil, "", AIExecutionError{Code: "AI_CLI_ACCESS_DENIED", Public: "서버 실행 계정에 Antigravity CLI 실행 권한이 없습니다."}
		}
		return "", nil, "", antigravityFailure(ctx, append(diagnostic, out...))
	}
	text, structured, observed, parseErr := parseAntigravityResponse(out)
	if parseErr == nil && !isBridge && !p.analysisOnly {
		if media := mediaFrom(execCtx); media != nil {
			profileDir := currentCLIProfile()
			if profileDir == "" {
				profileDir, _ = os.UserHomeDir()
			}
			_ = collectAntigravityImages(out, profileDir, workDir, media)
		}
	}
	return text, structured, observed, parseErr
}

func (x *defaultAIExecutor) executeAntigravity(ctx context.Context, p AIProviderConfig, m AIModelConfig, effort string, messages []AIWireMessage) (AIExecutionResult, error) {
	prompt, err := renderCLIConversationForProvider(p, messages)
	if err != nil {
		return AIExecutionResult{}, err
	}
	text, _, observed, err := runAntigravity(ctx, x.runner, p, m.Model, effort, prompt, "")
	if err != nil {
		return AIExecutionResult{}, err
	}
	sent := ""
	if effort != "" && effort != aiProviderDefaultEffort && !antigravityModelHasEffortSuffix(m.Model) {
		sent = effort
	}
	return AIExecutionResult{Content: text, ObservedModel: observed, SentEffort: sent}, nil
}
