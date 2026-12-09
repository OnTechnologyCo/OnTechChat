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
	for _, suffix := range []string{
		"-low", "-medium", "-high", "-xhigh", "-max",
		"(low)", "(medium)", "(high)", "(xhigh)", "(max)",
		" low", " medium", " high", " xhigh", " max",
	} {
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

func extractAntigravityErrorText(diagnostic []byte) string {
	var nonJSON []string
	for _, line := range bytes.Split(diagnostic, []byte("\n")) {
		line = bytes.TrimSpace(line)
		if len(line) == 0 {
			continue
		}
		if bytes.HasPrefix(line, []byte("AGY_ERROR:")) {
			payload := bytes.TrimSpace(bytes.TrimPrefix(line, []byte("AGY_ERROR:")))
			var agyErr struct {
				ShortError string `json:"short_error"`
				Status     string `json:"status"`
			}
			if json.Unmarshal(payload, &agyErr) == nil {
				if strings.TrimSpace(agyErr.ShortError) != "" {
					return strings.TrimSpace(agyErr.ShortError)
				}
				if strings.TrimSpace(agyErr.Status) != "" {
					return strings.TrimSpace(agyErr.Status)
				}
			}
			return string(payload)
		}
		if line[0] != '{' {
			nonJSON = append(nonJSON, string(line))
			continue
		}
		var env struct {
			Event  string `json:"event"`
			Error  string `json:"error"`
			Result *struct {
				Error string `json:"error"`
			} `json:"result"`
		}
		if json.Unmarshal(line, &env) != nil {
			continue
		}
		if env.Result != nil && strings.TrimSpace(env.Result.Error) != "" {
			return strings.TrimSpace(env.Result.Error)
		}
		if strings.TrimSpace(env.Error) != "" {
			return strings.TrimSpace(env.Error)
		}
	}
	if len(nonJSON) > 0 {
		return strings.Join(nonJSON, "\n")
	}
	return string(diagnostic)
}

func antigravityFailure(ctx context.Context, diagnostic []byte) error {
	return antigravityFailureWithBridge(ctx, diagnostic, true)
}

func antigravityFailureWithBridge(ctx context.Context, diagnostic []byte, usedBridge bool) error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return AIExecutionError{Code: "AI_TIMEOUT", Public: "AI 응답 시간이 초과되었습니다."}
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	text := strings.ToLower(extractAntigravityErrorText(diagnostic))
	code, message := "AI_CLI_FAILED", "Antigravity CLI 호출에 실패했습니다. 트레이 로컬 AI CLI 연결과 agy 로그인 상태를 확인하세요."
	switch {
	case strings.Contains(text, "401"), strings.Contains(text, "unauthorized"), strings.Contains(text, "not logged"), strings.Contains(text, "login required"), strings.Contains(text, "please login"), strings.Contains(text, "please log in"), strings.Contains(text, "authentication"), strings.Contains(text, "unauthenticated"), strings.Contains(text, "sign in"), strings.Contains(text, "credentials"):
		if !usedBridge {
			code, message = "AI_CLI_AUTH_REQUIRED", "트레이 로컬 AI CLI 브리지가 서버에 연결되지 않아 서비스 계정(LocalService)으로 실행되었습니다. 서버 PC 재부팅 후 Windows 바탕화면 로그인 전이라면 로그인 후 자동 연결되며, 로그인 상태라면 작업표시줄 트레이 실행 여부와 트레이 우클릭 → 「로컬 AI CLI 연결」을 확인하세요."
		} else {
			code, message = "AI_CLI_AUTH_REQUIRED", "Antigravity CLI 로그인이 필요합니다. 현재 로그인된 PC 계정에서 agy 로그인을 완료한 뒤 다시 시도하세요."
		}
	case strings.Contains(text, "flag provided but not defined"), strings.Contains(text, "unknown flag"), strings.Contains(text, "unknown option"):
		code, message = "AI_CLI_VERSION_UNSUPPORTED", "설치 PC의 Antigravity CLI 버전이 실행 옵션을 지원하지 않습니다. agy를 업데이트한 뒤 다시 확인하세요."
	case strings.Contains(text, "conflicts with --effort"), strings.Contains(text, "--effort is not supported"), strings.Contains(text, "invalid model"), strings.Contains(text, "unknown model"), strings.Contains(text, "model not found"), strings.Contains(text, "not recognized as a known model"), strings.Contains(text, "invalid effort"), strings.Contains(text, "unsupported effort"):
		code, message = "AI_CLI_MODEL_REJECTED", "Antigravity CLI가 선택한 모델 또는 추론 강도를 거부했습니다. 모델을 default로 두거나 agy models에 표시된 이름을 사용하세요."
	case strings.Contains(text, "invalid_argument"), strings.Contains(text, "json_schema"), strings.Contains(text, "cannot be empty"):
		code, message = "AGENT_PLANNER_SCHEMA", "Antigravity CLI가 구조화 응답 스키마를 거부했습니다."
	case strings.Contains(text, "429"), strings.Contains(text, "rate limit"), strings.Contains(text, "quota"), strings.Contains(text, "resource_exhausted"), strings.Contains(text, "overloaded"):
		code, message = "AI_RATE_LIMITED", "Antigravity AI 사용 한도 또는 일시적 혼잡으로 응답하지 못했습니다. 잠시 후 다시 시도하세요."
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
	execCtx := ctx
	if p.analysisOnly {
		execCtx = withAIMedia(ctx, nil)
	}
	if !p.analysisOnly {
		if hint := antigravityInputFilesPromptHint(mediaFrom(execCtx)); hint != "" {
			prompt += hint
		}
	}
	stdin, err := encodeAntigravityStreamInput(prompt)
	if err != nil {
		return "", nil, "", err
	}
	workDir := ""
	_, _, isBridge := parseCLIBridgeExecutable(executable)
	if !isBridge && !p.analysisOnly && mediaFrom(execCtx) != nil {
		if tmpDir, tmpErr := os.MkdirTemp("", "ontech-agy-*"); tmpErr == nil {
			workDir = tmpDir
			defer os.RemoveAll(workDir)
			if stageErr := stageAntigravityInputFiles(workDir, mediaFrom(execCtx)); stageErr != nil {
				return "", nil, "", AIExecutionError{Code: "AI_ATTACHMENT_STAGE_FAILED", Public: "첨부 파일을 AI 작업 폴더에 준비하지 못했습니다."}
			}
		}
	}
	runAttempt := func(tryModel, tryEffort string) ([]byte, error) {
		args := buildAntigravityCLIArgs(tryModel, tryEffort, schemaPath)
		out, diagnostic, runErr := runner.Run(execCtx, executable, args, stdin, workDir)
		if runErr != nil {
			if errors.Is(runErr, os.ErrPermission) {
				return nil, AIExecutionError{Code: "AI_CLI_ACCESS_DENIED", Public: "서버 실행 계정에 Antigravity CLI 실행 권한이 없습니다."}
			}
			return nil, antigravityFailureWithBridge(ctx, append(diagnostic, out...), isBridge)
		}
		return out, nil
	}
	out, err := runAttempt(model, effort)
	if err != nil && ctx.Err() == nil {
		var ae AIExecutionError
		if errors.As(err, &ae) && ae.Code == "AI_CLI_MODEL_REJECTED" {
			hasEffort := effort != "" && effort != aiProviderDefaultEffort && !antigravityModelHasEffortSuffix(model)
			hasExplicitModel := strings.TrimSpace(model) != "" && !strings.EqualFold(strings.TrimSpace(model), "default")
			if hasEffort {
				if retryOut, retryErr := runAttempt(model, ""); retryErr == nil {
					out, err = retryOut, nil
				} else {
					err = retryErr
				}
			}
			if err != nil && hasExplicitModel && errors.As(err, &ae) && ae.Code == "AI_CLI_MODEL_REJECTED" {
				if retryOut, retryErr := runAttempt("default", ""); retryErr == nil {
					out, err = retryOut, nil
				}
			}
		}
	}
	if err != nil {
		return "", nil, "", err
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
