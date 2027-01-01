package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	agentQueued      = "queued"
	agentPlanning    = "planning"
	agentRunning     = "running"
	agentCompleted   = "completed"
	agentFailed      = "failed"
	agentCancelled   = "cancelled"
	agentInterrupted = "interrupted"

	maxIdenticalFailedToolStreak = 5
)

type AgentJob struct {
	ID             string                     `json:"id"`
	OwnerID        string                     `json:"owner_id"`
	RoomID         string                     `json:"room_id"`
	ProjectID      string                     `json:"project_id"`
	ClientID       string                     `json:"client_id"`
	RetryOf        string                     `json:"retry_of,omitempty"`
	SourceMessage  int64                      `json:"source_message_id,omitempty"`
	AnswerMessage  int64                      `json:"answer_message_id,omitempty"`
	Mode           string                     `json:"mode"`
	Status         string                     `json:"status"`
	ProviderID     string                     `json:"provider_id"`
	ModelID        string                     `json:"model_id"`
	Model          string                     `json:"model"`
	Effort         string                     `json:"effort"`
	SentEffort     string                     `json:"sent_effort,omitempty"`
	ObservedModel  string                     `json:"observed_model,omitempty"`
	RequestText    string                     `json:"request_text,omitempty"`
	PolicyRevision uint64                     `json:"policy_revision"`
	ErrorCode      string                     `json:"error_code,omitempty"`
	Error          string                     `json:"error,omitempty"`
	CreatedAt      int64                      `json:"created_at"`
	StartedAt      int64                      `json:"started_at,omitempty"`
	FinishedAt     int64                      `json:"finished_at,omitempty"`
	Turns          int                        `json:"turns,omitempty"`
	ToolCount      int                        `json:"tool_count,omitempty"`
	ArtifactIDs    []string                   `json:"artifact_ids,omitempty"`
	ToolResults    map[string]AgentToolResult `json:"tool_results,omitempty"`
	Log            []string                   `json:"log,omitempty"`
}
type AgentArtifact struct {
	ID           string `json:"id"`
	OwnerID      string `json:"owner_id"`
	ProjectID    string `json:"project_id"`
	JobID        string `json:"job_id"`
	RelativePath string `json:"relative_path"`
	Name         string `json:"name"`
	MIME         string `json:"mime"`
	Size         int64  `json:"size"`
	SHA256       string `json:"sha256"`
	CreatedAt    int64  `json:"created_at"`
}

type agentJobManager struct {
	app            *App
	wakeCh         chan struct{}
	mu             sync.Mutex
	running        int
	runningUser    map[string]int
	runningProject map[string]bool
	cancels        map[string]context.CancelFunc
	jobs           sync.WaitGroup
}

func newAgentJobManager(a *App) *agentJobManager {
	return &agentJobManager{
		app: a, wakeCh: make(chan struct{}, 1),
		runningUser: map[string]int{}, runningProject: map[string]bool{}, cancels: map[string]context.CancelFunc{},
	}
}
func (m *agentJobManager) wake() {
	select {
	case m.wakeCh <- struct{}{}:
	default:
	}
}

func (m *agentJobManager) run(ctx context.Context) {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	defer m.cancelAll()
	m.wake()
	for {
		select {
		case <-ctx.Done():
			return
		case <-m.wakeCh:
			m.dispatch()
		case <-ticker.C:
			m.dispatch()
		}
	}
}

func (m *agentJobManager) wait() { m.jobs.Wait() }

func (m *agentJobManager) cancelAll() {
	m.mu.Lock()
	cancels := make([]context.CancelFunc, 0, len(m.cancels))
	for _, cancel := range m.cancels {
		cancels = append(cancels, cancel)
	}
	m.mu.Unlock()
	for _, cancel := range cancels {
		cancel()
	}
}
func (m *agentJobManager) queued() []AgentJob {
	out := []AgentJob{}
	_ = m.app.store.view(func(st *State) error {
		for _, q := range st.AgentJobs {
			if q.Status == agentQueued {
				out = append(out, q)
			}
		}
		return nil
	})
	sort.Slice(out, func(i, j int) bool {
		if out[i].CreatedAt == out[j].CreatedAt {
			return out[i].ID < out[j].ID
		}
		return out[i].CreatedAt < out[j].CreatedAt
	})
	return out
}

func (m *agentJobManager) capacity(owner string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.running < m.app.cfg.Agent.Concurrency &&
		m.runningUser[owner] < m.app.cfg.Agent.PerUserConcurrency
}

func (m *agentJobManager) dispatch() {
	if m.app.agentPlanner == nil || m.app.agentRunner == nil {
		return
	}
	for {
		list := m.queued()
		if len(list) == 0 {
			return
		}
		progress := false
		for _, q := range list {
			if !m.capacity(q.OwnerID) {
				continue
			}
			if m.start(q) {
				progress = true
				break
			}
		}
		if !progress {
			return
		}
	}
}

func (m *agentJobManager) start(q AgentJob) bool {
	started := false
	err := m.app.store.update(func(st *State) error {
		current, ok := st.AgentJobs[q.ID]
		if !ok || current.Status != agentQueued {
			return errUnchanged
		}
		u, uok := st.Users[current.OwnerID]
		p, pok := st.AgentProjects[current.ProjectID]
		if !uok || !pok || !canUseAgentConfig(m.app, u) ||
			!canAccessProject(st, u, p, "project.run") {
			current.Status = agentFailed
			current.ErrorCode = "AGENT_PERMISSION_REVOKED"
			current.Error = "작업 권한이 없어 실행하지 않았습니다."
			current.FinishedAt = now()
			st.AgentJobs[current.ID] = current
			return nil
		}
		current.Status = agentPlanning
		current.StartedAt = now()
		st.AgentJobs[current.ID] = current
		q = current
		started = true
		return nil
	})
	if err != nil || !started {
		return false
	}
	timeout := m.app.cfg.Agent.TimeoutSeconds
	if timeout <= 0 {
		timeout = 3600
	}
	ctx, cancel := context.WithTimeout(m.app.ctx, time.Duration(timeout)*time.Second)
	m.mu.Lock()
	m.running++
	m.runningUser[q.OwnerID]++
	m.cancels[q.ID] = cancel
	m.mu.Unlock()
	m.jobs.Add(1)
	go m.execute(ctx, q)
	m.app.changed(q.RoomID)
	m.app.directoryChanged()
	return true
}

func (m *agentJobManager) release(q AgentJob) {
	m.mu.Lock()
	if cancel := m.cancels[q.ID]; cancel != nil {
		cancel()
		delete(m.cancels, q.ID)
	}
	if m.running > 0 {
		m.running--
	}
	if m.runningUser[q.OwnerID] > 0 {
		m.runningUser[q.OwnerID]--
	}
	m.mu.Unlock()
	m.jobs.Done()
	m.app.directoryChanged()
	m.wake()
}

func (m *agentJobManager) cancelProject(projectID string) {
	m.cancelMatching(func(q AgentJob) bool { return q.ProjectID == projectID })
}
func (m *agentJobManager) cancelUnauthorized() {
	m.cancelMatching(func(q AgentJob) bool {
		var allowed bool
		_ = m.app.store.view(func(st *State) error {
			u, uok := st.Users[q.OwnerID]
			p, pok := st.AgentProjects[q.ProjectID]
			allowed = uok && pok && canUseAgentConfig(m.app, u) &&
				canAccessProject(st, u, p, "project.run")
			return nil
		})
		return !allowed
	})
}

func (m *agentJobManager) cancelMatching(match func(AgentJob) bool) {
	var ids []string
	_ = m.app.store.view(func(st *State) error {
		for id, q := range st.AgentJobs {
			if (q.Status == agentQueued || q.Status == agentPlanning || q.Status == agentRunning) && match(q) {
				ids = append(ids, id)
			}
		}
		return nil
	})
	for _, id := range ids {
		m.cancel(id)
	}
}

func (m *agentJobManager) cancel(id string) {
	m.mu.Lock()
	cancel := m.cancels[id]
	m.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	var roomID, ownerID string
	_ = m.app.store.update(func(st *State) error {
		q, ok := st.AgentJobs[id]
		if !ok || (q.Status != agentQueued && q.Status != agentPlanning && q.Status != agentRunning) {
			return errUnchanged
		}
		q.Status = agentCancelled
		q.ErrorCode = "AGENT_CANCELLED"
		q.Error = "작업을 중지했습니다."
		q.FinishedAt = now()
		st.AgentJobs[id] = q
		roomID, ownerID = q.RoomID, q.OwnerID
		appendAudit(st, AuditEvent{
			ActorID: q.OwnerID, Action: "agent.cancel",
			ResourceType: "project", ResourceID: q.ProjectID,
			JobID: q.ID, Result: "allowed",
		})
		return nil
	})
	if roomID != "" {
		m.app.changed(roomID, ownerID)
	}
}

func interruptAgentJobs(s *Store) error {
	return s.update(func(st *State) error {
		changed := false
		for id, q := range st.AgentJobs {
			if q.Status != agentQueued && q.Status != agentPlanning && q.Status != agentRunning {
				continue
			}
			q.Status = agentInterrupted
			q.ErrorCode = "AGENT_SERVER_RESTARTED"
			q.Error = "서버가 다시 시작되어 작업이 중단되었습니다."
			q.FinishedAt = now()
			st.AgentJobs[id] = q
			changed = true
		}
		if !changed {
			return errUnchanged
		}
		return nil
	})
}

func publicAgentJob(q AgentJob) map[string]any {
	return map[string]any{
		"id": q.ID, "room_id": q.RoomID, "project_id": q.ProjectID,
		"status": q.Status, "mode": q.Mode, "model_id": q.ModelID,
		"effort": q.Effort, "error_code": q.ErrorCode, "error": q.Error,
		"created_at": q.CreatedAt, "started_at": q.StartedAt, "finished_at": q.FinishedAt,
		"turns": q.Turns, "tool_count": q.ToolCount,
		"artifact_ids": q.ArtifactIDs, "log": q.Log,
	}
}

func agentTerminal(status string) bool {
	switch status {
	case agentCompleted, agentFailed, agentCancelled, agentInterrupted:
		return true
	default:
		return false
	}
}
func compactSnippet(s string, maxRunes int) string {
	clean := strings.Join(strings.Fields(strings.TrimSpace(s)), " ")
	runes := []rune(clean)
	if len(runes) <= maxRunes {
		return clean
	}
	return string(runes[:maxRunes]) + "…"
}

// buildAgentConversation preserves recent messages in full and automatically compacts
// older messages beyond the budget into a rolling digest so long user sessions keep context.
func buildAgentConversation(st *State, q AgentJob, maxBytes int) []AIWireMessage {
	if maxBytes < 4096 {
		maxBytes = 4096
	}
	var all []AIWireMessage
	for _, msg := range st.Messages {
		if msg.RoomID != q.RoomID || msg.ID >= q.SourceMessage || msg.Kind != "text" || msg.Text == "" {
			continue
		}
		switch {
		case msg.UserID == q.OwnerID:
			all = append(all, AIWireMessage{Role: "user", Content: msg.Text})
		case msg.UserID == "":
			all = append(all, AIWireMessage{Role: "assistant", Content: msg.Text})
		}
	}
	if len(all) == 0 {
		return nil
	}
	recentBudget := (maxBytes * 3) / 4
	if recentBudget < 2048 {
		recentBudget = maxBytes
	}
	recentStart := len(all)
	used := 0
	for i := len(all) - 1; i >= 0; i-- {
		size := len(all[i].Content) + 32
		if used+size > recentBudget && recentStart < len(all) {
			break
		}
		if len(all)-i > 24 && used > recentBudget/2 {
			break
		}
		used += size
		recentStart = i
	}
	recent := append([]AIWireMessage(nil), all[recentStart:]...)
	if recentStart == 0 {
		return recent
	}
	// Auto-compact older messages into a single bounded digest message.
	older := all[:recentStart]
	digestBudget := maxBytes - used
	if digestBudget < 1024 {
		digestBudget = 1024
	}
	var digest strings.Builder
	digest.WriteString(fmt.Sprintf("[이전 대화 자동 압축 요약 · 총 %d건]\n", len(older)))
	startIdx := 0
	if len(older) > 40 {
		startIdx = len(older) - 40
		digest.WriteString(fmt.Sprintf("(가장 최근 과거 대화 %d건 요약)\n", len(older)-startIdx))
	}
	for _, m := range older[startIdx:] {
		who := "사용자"
		if m.Role == "assistant" {
			who = "AI"
		}
		line := "- " + who + ": " + compactSnippet(m.Content, 90) + "\n"
		if digest.Len()+len(line) > digestBudget {
			digest.WriteString("…(추가 과거 대화 생략)…\n")
			break
		}
		digest.WriteString(line)
	}
	out := make([]AIWireMessage, 0, len(recent)+1)
	out = append(out, AIWireMessage{Role: "system", Content: strings.TrimSpace(digest.String())})
	out = append(out, recent...)
	return out
}

func agentToolResultsBytes(results []AgentToolResult) int {
	total := 0
	for _, r := range results {
		total += len(r.ID) + len(r.Name) + len(r.Summary) + len(r.Output) + 48
	}
	return total
}

// compactAgentToolResults keeps recent tool outputs intact and automatically compacts older
// outputs when accumulated tool history exceeds maxBytes, enabling unlimited tool turns.
func compactAgentToolResults(results []AgentToolResult, maxBytes int) ([]AgentToolResult, int) {
	if maxBytes < 16<<10 {
		maxBytes = 16 << 10
	}
	if agentToolResultsBytes(results) <= maxBytes {
		return results, 0
	}
	out := make([]AgentToolResult, len(results))
	copy(out, results)
	keepRecent := 6
	if len(out) <= keepRecent {
		keepRecent = len(out) / 2
	}
	cutoff := len(out) - keepRecent
	compacted := 0
	for i := 0; i < cutoff; i++ {
		if len(out[i].Output) > 220 {
			out[i].Output = "[자동 압축됨] " + compactSnippet(out[i].Output, 160)
			compacted++
		}
	}
	if agentToolResultsBytes(out) <= maxBytes {
		return out, compacted
	}
	// Still above budget (e.g. 50+ tool calls): roll older entries into a single compact digest entry.
	var digest strings.Builder
	digest.WriteString(fmt.Sprintf("이전 도구 실행 %d건 자동 압축 요약:\n", cutoff))
	for i := 0; i < cutoff; i++ {
		st := "완료"
		if !out[i].OK {
			st = "실패"
		}
		line := fmt.Sprintf("- #%d %s(%s): %s\n", i+1, out[i].Name, st, compactSnippet(out[i].Summary, 80))
		if digest.Len()+len(line) > maxBytes/3 {
			digest.WriteString(fmt.Sprintf("…외 %d건 생략\n", cutoff-i))
			break
		}
		digest.WriteString(line)
	}
	merged := make([]AgentToolResult, 0, 1+keepRecent)
	merged = append(merged, AgentToolResult{
		ID:      "compacted-history",
		Name:    "context.compacted",
		OK:      true,
		Summary: fmt.Sprintf("이전 %d회 도구 실행 자동 압축", cutoff),
		Output:  strings.TrimSpace(digest.String()),
	})
	for i := cutoff; i < len(out); i++ {
		if len(out[i].Output) > 6000 {
			out[i].Output = limitAgentOutput(out[i].Output, 6000)
		}
		merged = append(merged, out[i])
	}
	return merged, cutoff
}

func (m *agentJobManager) execute(ctx context.Context, q AgentJob) {
	defer m.release(q)
	var project AgentProject
	var provider AIProviderConfig
	var model AIModelConfig
	var currentUser User
	var conversation []AIWireMessage
	err := m.app.store.view(func(st *State) error {
		current, ok := st.AgentJobs[q.ID]
		if !ok || current.Status != agentPlanning {
			return errUnchanged
		}
		u, uok := st.Users[current.OwnerID]
		p, pok := st.AgentProjects[current.ProjectID]
		if !uok || !pok || !canUseAgentConfig(m.app, u) ||
			!canAccessProject(st, u, p, "project.run") {
			return AIExecutionError{Code: "AGENT_PERMISSION_REVOKED", Public: "작업 권한이 회수되었습니다."}
		}
		currentUser = u
		project = p
		conversation = buildAgentConversation(st, current, m.app.cfg.AI.ContextMaxBytes/2)
		var okp, okm bool
		provider, okp = findAIProvider(m.app.cfg.AI, current.ProviderID)
		model, okm = findAIModel(m.app.cfg.AI, current.ModelID)
		if !okp || !okm || model.Model != current.Model || !isAutomaticAgentProvider(provider.Type) {
			return AIExecutionError{Code: "AGENT_CONFIGURATION_CHANGED", Public: "에이전트 AI 설정이 변경되었습니다."}
		}
		return nil
	})
	if err != nil {
		if err != errUnchanged {
			m.finishError(q, err)
		}
		return
	}
	media, err := m.app.prepareAIMedia(q.OwnerID, q.RoomID, q.SourceMessage)
	if err != nil {
		m.finishError(q, err)
		return
	}
	defer os.RemoveAll(media.Dir)
	ctx = withAIMedia(ctx, media)
	q.RequestText += media.Text
	root, err := m.app.projectRoot(project)
	if err != nil {
		m.finishError(q, err)
		return
	}
	if err = m.app.ensureAgentPolicyFiles(currentUser, project); err != nil {
		m.finishError(q, AIExecutionError{Code: "AGENT_POLICY_WRITE_FAILED", Public: "사용자 Agent 정책 파일을 준비하지 못했습니다."})
		return
	}
	policy, err := readWorkspaceFile(root, "AGENT.md", 64<<10)
	if err != nil {
		m.finishError(q, AIExecutionError{Code: "AGENT_POLICY_READ_FAILED", Public: "사용자 Agent 정책 파일을 읽지 못했습니다."})
		return
	}
	files, err := listWorkspace(root)
	if err != nil {
		files = nil
	}
	results := []AgentToolResult{}
	var lastTurn AgentPlannerTurn
	lastFailSig := ""
	failStreak := 0
	loopGuard := newAgentLoopGuard()
	traceRec := newAgentTraceRecorder(q)
	traceOutcome := "error"
	lastTurnNo := 0
	defer func() {
		traceRec.finish(m.app.store, traceOutcome, lastTurnNo, loopGuard)
	}()
	toolBudget := m.app.cfg.AI.ContextMaxBytes
	if toolBudget < 48<<10 {
		toolBudget = 48 << 10
	}
	for turnNo := 1; ; turnNo++ {
		lastTurnNo = turnNo
		if err = m.checkPermission(q); err != nil {
			if errors.Is(err, context.Canceled) {
				traceOutcome = "canceled"
			}
			m.finishError(q, err)
			return
		}
		plannerResults, compactedCount := compactAgentToolResults(results, toolBudget)
		planNote := fmt.Sprintf("단계 %d · AI 생각·작업 계획 중…", turnNo)
		if compactedCount > 0 {
			planNote = fmt.Sprintf("문맥 자동 압축 후 단계 %d 이어서 계획 중… (도구 %d회)", turnNo, len(results))
		}
		m.updateProgress(q.ID, agentPlanning, turnNo, len(results), planNote)
		programs := []AgentProgramToolInfo{}
		var mcpServers []AgentMCPServerInfo
		var persona *AgentPersonaContext
		var traceInsights *AgentTraceInsights
		_ = m.app.store.view(func(st *State) error {
			if currentUser, ok := st.Users[q.OwnerID]; ok {
				programs = agentProgramCatalog(st, currentUser)
				mcpServers = agentMCPCatalog(st, currentUser)
			}
			curJob := q
			if saved, ok := st.AgentJobs[q.ID]; ok {
				curJob = saved
			}
			persona = buildAgentPersonaSnapshotForJob(st, curJob)
			traceInsights = buildAgentTraceInsights(st)
			return nil
		})
		skills := m.app.buildPlannerSkillIndex(q.OwnerID, root, q.RequestText)
		if turnNo == 1 && persona != nil && persona.WasBusyDelay {
			m.updateProgress(q.ID, agentPlanning, turnNo, len(results), "다른 분들의 요청도 함께 처리하느라 조금 바빠요. 순서대로 응답을 준비하고 있습니다.")
		}
		turn, planErr := m.app.agentPlanner.Next(ctx, provider, model, q.Effort, AgentPlannerInput{
			Request: q.RequestText, ProjectName: project.Name, Policy: policy,
			Conversation: conversation, AIPersona: persona, Files: files, Programs: programs, MCPServers: mcpServers,
			Skills: skills, TraceInsights: traceInsights,
			Results: plannerResults, Turn: turnNo, WorkDir: root,
		})
		if (planErr != nil || (len(turn.ToolCalls) == 0 && strings.TrimSpace(turn.Final) == "")) &&
			q.Mode == "auto" && turnNo == 1 && len(results) == 0 && m.app.aiExecutor != nil &&
			ctx.Err() == nil && canFallbackToDirectChat(planErr) {
			m.updateProgress(q.ID, agentRunning, turnNo, len(results), "AI가 직접 답변을 생성하고 있습니다…")
			directMsgs := make([]AIWireMessage, 0, len(conversation)+3)
			if strings.TrimSpace(m.app.cfg.AI.SystemPrompt) != "" {
				directMsgs = append(directMsgs, AIWireMessage{Role: "system", Content: m.app.cfg.AI.SystemPrompt})
			}
			if persona != nil && persona.WasBusyDelay {
				directMsgs = append(directMsgs, AIWireMessage{
					Role:    "system",
					Content: "지금 여러 사용자의 요청을 함께 처리하느라 조금 바빠서 응답이 늦어졌을 수 있습니다. 답변 첫머리에 자연스럽게 양해를 구한 뒤 요청에 성실히 답하세요.",
				})
			}
			directMsgs = append(directMsgs, conversation...)
			directMsgs = append(directMsgs, AIWireMessage{Role: "user", Content: q.RequestText})
			if res, directErr := m.app.aiExecutor.Execute(ctx, provider, model, q.Effort, directMsgs); directErr == nil && strings.TrimSpace(res.Content) != "" {
				avatarAction := detectFallbackAIAvatarAction(q.RequestText, media)
				if err = m.finishSuccessWithPersona(q, strings.TrimSpace(res.Content), AgentPlannerTurn{}, avatarAction, media); err != nil {
					m.finishError(q, AIExecutionError{Code: "AGENT_STORAGE_FAILED", Public: "작업 결과를 저장하지 못했습니다."})
				} else {
					traceOutcome = "success"
				}
				return
			}
		}
		if planErr != nil {
			if len(results) > 0 && ctx.Err() == nil {
				traceOutcome = "stalled"
				break
			}
			if errors.Is(ctx.Err(), context.Canceled) {
				traceOutcome = "canceled"
			}
			m.finishError(q, planErr)
			return
		}
		lastTurn = turn
		if len(turn.ToolCalls) == 0 {
			final := strings.TrimSpace(turn.Final)
			if final == "" {
				m.finishError(q, AIExecutionError{Code: "AGENT_EMPTY_FINAL", Public: "AI가 작업 결과를 반환하지 않았습니다."})
				return
			}
			fallbackAvatar := detectFallbackAIAvatarAction(q.RequestText, media)
			if err = m.finishSuccessWithPersona(q, final, turn, fallbackAvatar, media); err != nil {
				m.finishError(q, AIExecutionError{Code: "AGENT_STORAGE_FAILED", Public: "작업 결과를 저장하지 못했습니다."})
			} else {
				traceOutcome = "success"
			}
			return
		}
		stalled := false
		for idx, call := range turn.ToolCalls {
			if err = m.checkPermission(q); err != nil {
				if errors.Is(err, context.Canceled) {
					traceOutcome = "canceled"
				}
				m.finishError(q, err)
				return
			}
			if prior, ok := m.savedToolResult(q.ID, call.ID); ok {
				results = append(results, prior)
				continue
			}
			verdict := loopGuard.checkCall(call)
			if verdict.Blocked {
				blockedRes := AgentToolResult{
					ID:      call.ID,
					Name:    call.Name,
					OK:      false,
					Summary: "루프 가드 차단: " + verdict.Reason,
					Output:  "반복 호출 패턴이 지속되어 안전을 위해 도구 실행을 중단했습니다. 지금까지 수집한 결과로 답변을 정리하세요.",
				}
				results = append(results, blockedRes)
				_ = m.saveToolResult(q.ID, call, blockedRes)
				traceRec.recordTool(call.Name, 0, false, blockedRes.Summary)
				traceOutcome = "stalled"
				stalled = true
				break
			}
			stepNote := formatAgentToolStartNote(call)
			if len(turn.ToolCalls) > 1 {
				stepNote = fmt.Sprintf("(%d/%d) %s", idx+1, len(turn.ToolCalls), stepNote)
			}
			m.updateProgress(q.ID, agentRunning, turnNo, len(results), stepNote)
			toolStart := time.Now()
			result := m.executeTool(ctx, q, project, call)
			toolDur := time.Since(toolStart)
			var flagged bool
			result, flagged = annotateUntrustedToolOutput(result)
			if flagged {
				traceRec.injectionFlagged++
			}
			if verdict.Warned {
				warnMsg := "[루프 가드 경고: " + verdict.Reason + " 동일한 호출이나 순환을 멈추고 전략을 바꾸거나 지금까지의 결과로 마무리하세요.]"
				if strings.TrimSpace(result.Output) != "" {
					result.Output += "\n\n" + warnMsg
				} else {
					result.Output = warnMsg
				}
			}
			traceRec.recordTool(call.Name, toolDur, result.OK, result.Summary)
			results = append(results, result)
			if err = m.saveToolResult(q.ID, call, result); err != nil {
				m.finishError(q, AIExecutionError{Code: "AGENT_STORAGE_FAILED", Public: "도구 실행 결과를 저장하지 못했습니다."})
				return
			}
			if !result.OK {
				sig := call.Name + "|" + call.Target + "|" + call.Action + "|" + result.Summary
				if sig == lastFailSig {
					failStreak++
				} else {
					lastFailSig = sig
					failStreak = 1
				}
				if failStreak >= maxIdenticalFailedToolStreak {
					traceOutcome = "stalled"
					stalled = true
					break
				}
			} else {
				lastFailSig = ""
				failStreak = 0
			}
			if ctx.Err() != nil {
				if errors.Is(ctx.Err(), context.Canceled) {
					traceOutcome = "canceled"
				}
				m.finishError(q, ctx.Err())
				return
			}
		}
		files, _ = listWorkspace(root)
		if stalled {
			break
		}
	}
	// Graceful wrap-up if stalled on repeated identical failures or planner error after tools ran.
	final := strings.TrimSpace(lastTurn.Final)
	if final == "" && ctx.Err() == nil && len(results) > 0 {
		compactResults, _ := compactAgentToolResults(results, toolBudget)
		m.updateProgress(q.ID, agentPlanning, q.Turns, len(results), "지금까지 수행한 작업 결과를 정리하고 있습니다.")
		var persona *AgentPersonaContext
		_ = m.app.store.view(func(st *State) error {
			curJob := q
			if saved, ok := st.AgentJobs[q.ID]; ok {
				curJob = saved
			}
			persona = buildAgentPersonaSnapshotForJob(st, curJob)
			return nil
		})
		if summaryTurn, sErr := m.app.agentPlanner.Next(ctx, provider, model, q.Effort, AgentPlannerInput{
			Request:      q.RequestText + "\n\n(안내: 동일한 도구 실패가 반복되어 자동 재시도를 멈췄습니다. 추가 도구 호출 없이 지금까지의 tool_results만 바탕으로 완료된 내용과 막힌 원인을 사용자에게 친절히 정리해 주세요.)",
			ProjectName:  project.Name,
			Policy:       policy,
			Conversation: conversation,
			AIPersona:    persona,
			Files:        files,
			Results:      compactResults,
			Turn:         q.Turns + 1,
			WorkDir:      root,
		}); sErr == nil && strings.TrimSpace(summaryTurn.Final) != "" {
			final = strings.TrimSpace(summaryTurn.Final)
			lastTurn = summaryTurn
		}
	}
	if final == "" && len(results) > 0 {
		final = synthesizeAgentWrapUpSummary(results)
	}
	if final != "" {
		fallbackAvatar := detectFallbackAIAvatarAction(q.RequestText, media)
		if err = m.finishSuccessWithPersona(q, final, lastTurn, fallbackAvatar, media); err != nil {
			m.finishError(q, AIExecutionError{Code: "AGENT_STORAGE_FAILED", Public: "작업 결과를 저장하지 못했습니다."})
		}
		return
	}
	m.finishError(q, AIExecutionError{Code: "AGENT_TURN_LIMIT", Public: "작업을 마무리하지 못했습니다."})
}

func synthesizeAgentWrapUpSummary(results []AgentToolResult) string {
	var b strings.Builder
	b.WriteString("요청하신 작업 중 동일 오류가 반복되어 지금까지 수행한 결과를 먼저 정리해 드립니다.\n")
	start := 0
	if len(results) > 8 {
		start = len(results) - 8
		b.WriteString(fmt.Sprintf("(총 %d회 도구 실행 중 최근 8건 표시)\n", len(results)))
	}
	for _, r := range results[start:] {
		status := "완료"
		if !r.OK {
			status = "실패"
		}
		b.WriteString(fmt.Sprintf("- %s (%s): %s\n", r.Name, status, r.Summary))
	}
	b.WriteString("이어서 진행이 필요하시면 다음 단계를 말씀해 주세요!")
	return strings.TrimSpace(b.String())
}

func canFallbackToDirectChat(err error) bool {
	if err == nil {
		return true
	}
	var ae AIExecutionError
	if !errors.As(err, &ae) {
		return false
	}
	switch ae.Code {
	case "AGENT_PLANNER_SCHEMA", "AGENT_PLANNER_EMPTY", "AGENT_PLANNER_INVALID",
		"AGENT_EMPTY_FINAL", "AI_CLI_INCOMPLETE", "AI_EMPTY_RESPONSE", "AI_RESPONSE_INVALID":
		return true
	default:
		return false
	}
}

func (m *agentJobManager) checkPermission(q AgentJob) error {
	return m.app.store.view(func(st *State) error {
		current, ok := st.AgentJobs[q.ID]
		if !ok || (current.Status != agentPlanning && current.Status != agentRunning) {
			return context.Canceled
		}
		u, uok := st.Users[q.OwnerID]
		p, pok := st.AgentProjects[q.ProjectID]
		if !uok || !pok || !canUseAgentConfig(m.app, u) ||
			!canAccessProject(st, u, p, "project.run") {
			return AIExecutionError{Code: "AGENT_PERMISSION_REVOKED", Public: "작업 권한이 회수되었습니다."}
		}
		return nil
	})
}
func formatAgentToolStartNote(call AgentToolCall) string {
	switch call.Name {
	case "browser.status":
		return "AI 전용 브라우저 상태 확인 중…"
	case "browser.open":
		if strings.TrimSpace(call.Target) != "" {
			return "AI 전용 브라우저로 열기 중: " + compactSnippet(call.Target, 80)
		}
		return "AI 전용 브라우저로 페이지 여는 중…"
	case "browser.read":
		return "AI 전용 브라우저 페이지 읽는 중…"
	case "browser.click":
		if strings.TrimSpace(call.Target) != "" {
			return "AI 전용 브라우저 클릭 중: " + compactSnippet(call.Target, 60)
		}
		return "AI 전용 브라우저 요소 클릭 중…"
	case "browser.type":
		// Never log typed content/passwords in activity logs.
		if strings.TrimSpace(call.Target) != "" {
			return "AI 전용 브라우저 입력란 작성 중: " + compactSnippet(call.Target, 60)
		}
		return "AI 전용 브라우저 입력란 작성 중…"
	case "browser.scroll":
		return "AI 전용 브라우저 스크롤 중…"
	case "browser.screenshot":
		return "AI 전용 브라우저 화면 캡처 중…"
	case "web.fetch":
		if strings.TrimSpace(call.Target) != "" {
			return "웹 페이지 조회 중: " + compactSnippet(call.Target, 80)
		}
		return "웹 페이지 조회 중…"
	case "chat.list_friends":
		return "친구 목록 확인 중…"
	case "chat.list_rooms":
		return "대화방 목록 확인 중…"
	case "chat.read_messages":
		if strings.TrimSpace(call.Target) != "" {
			return "대화 메시지 확인 중: " + compactSnippet(call.Target, 40)
		}
		return "대화 메시지 확인 중…"
	case "chat.send_message":
		if strings.TrimSpace(call.Target) != "" {
			return "메시지 전송 중: " + compactSnippet(call.Target, 40)
		}
		return "메시지 전송 중…"
	case "location.check_user":
		if strings.TrimSpace(call.Target) != "" {
			return "위치 공유 정보 확인 중: " + compactSnippet(call.Target, 40)
		}
		return "위치 공유 정보 확인 중…"
	case "pc.system_info":
		return "서버 PC 상태 확인 중…"
	case "schedule.create", "schedule.list", "schedule.update", "schedule.delete":
		return "예약 작업 처리 중 (" + call.Name + ")…"
	case "workspace.list":
		return "작업공간 파일 목록 확인 중…"
	case "workspace.read":
		return "파일 읽는 중: " + compactSnippet(call.Path, 60)
	case "workspace.write":
		return "파일 작성 중: " + compactSnippet(call.Path, 60)
	case "build.run":
		return "프로젝트 빌드 실행 중…"
	case "program.run":
		if strings.TrimSpace(call.Path) != "" {
			return "프로그램 실행 중: " + compactSnippet(call.Path, 60)
		}
		return "프로그램 실행 중…"
	case "host_program.action":
		if strings.TrimSpace(call.ProgramID) != "" {
			return "등록 프로그램 실행 중: " + compactSnippet(call.ProgramID, 40)
		}
		return "등록 프로그램 실행 중…"
	case "mcp.list_tools":
		return "MCP 도구 목록 조회 중: " + compactSnippet(call.Target, 40)
	case "mcp.call":
		// Never log call.Content which may contain sensitive tool arguments.
		return fmt.Sprintf("MCP 도구 실행 중: %s / %s", compactSnippet(call.Target, 32), compactSnippet(call.Action, 40))
	case "agent.think":
		return "🧠 작업 전략·단계 정리 중…"
	case "memory.manage":
		return "🧠 개인 기억 관리 중 (" + compactSnippet(call.Action, 16) + ")"
	case "skill.list":
		return "📚 사용 가능한 스킬 목록 조회 중…"
	case "skill.load":
		return "📖 스킬 지침 불러오는 중: " + compactSnippet(call.Target, 40)
	case "skill.save":
		return "💾 재사용 스킬 저장 중: " + compactSnippet(call.Target, 40)
	case "skill.delete":
		return "🗑️ 스킬 삭제 중: " + compactSnippet(call.Target, 40)
	default:
		return "도구 실행 중: " + call.Name
	}
}

func (m *agentJobManager) updateProgress(id, status string, turns, tools int, note string) {
	var roomID string
	err := m.app.store.update(func(st *State) error {
		q, ok := st.AgentJobs[id]
		if !ok || agentTerminal(q.Status) {
			return errUnchanged
		}
		q.Status = status
		q.Turns = turns
		q.ToolCount = tools
		if note != "" {
			q.Log = appendBoundedAgentLog(q.Log, note)
		}
		st.AgentJobs[id] = q
		roomID = q.RoomID
		return nil
	})
	if err == nil && roomID != "" {
		m.app.changed(roomID)
	}
}

func appendBoundedAgentLog(log []string, line string) []string {
	line = strings.TrimSpace(line)
	if line == "" {
		return log
	}
	if !strings.HasPrefix(line, "[") {
		line = "[" + time.Now().Format("15:04:05") + "] " + line
	}
	runes := []rune(line)
	if len(runes) > 400 {
		line = string(runes[:400]) + "…"
	}
	log = append(log, line)
	if len(log) > 60 {
		log = append([]string(nil), log[len(log)-60:]...)
	}
	return log
}

func (m *agentJobManager) savedToolResult(jobID, toolID string) (AgentToolResult, bool) {
	var result AgentToolResult
	var ok bool
	_ = m.app.store.view(func(st *State) error {
		if q, exists := st.AgentJobs[jobID]; exists && q.ToolResults != nil {
			result, ok = q.ToolResults[toolID]
		}
		return nil
	})
	return result, ok
}
func (m *agentJobManager) saveToolResult(jobID string, call AgentToolCall, result AgentToolResult) error {
	var roomID string
	err := m.app.store.update(func(st *State) error {
		q, ok := st.AgentJobs[jobID]
		if !ok || agentTerminal(q.Status) {
			return errUnchanged
		}
		if q.ToolResults == nil {
			q.ToolResults = map[string]AgentToolResult{}
		}
		if previous, exists := q.ToolResults[call.ID]; exists {
			if previous.Name != call.Name {
				return apiError{409, "같은 tool_call_id를 다른 도구에 재사용할 수 없습니다."}
			}
			return errUnchanged
		}
		q.ToolResults[call.ID] = result
		q.ToolCount = len(q.ToolResults)
		summary := call.Name + ": " + result.Summary
		q.Log = appendBoundedAgentLog(q.Log, summary)
		st.AgentJobs[jobID] = q
		roomID = q.RoomID
		appendAudit(st, AuditEvent{
			ActorID: q.OwnerID, Action: "agent.tool." + call.Name,
			ResourceType: "project", ResourceID: q.ProjectID,
			JobID: q.ID, Result: func() string {
				if result.OK {
					return "allowed"
				}
				return "failed"
			}(),
		})
		return nil
	})
	if err == nil && roomID != "" {
		m.app.changed(roomID)
	}
	return err
}

func hasScheduleToolArgs(call AgentToolCall) bool {
	return call.ScheduleType != "" || call.ScheduleTime != "" || call.IntervalMinutes != 0 || len(call.Weekdays) != 0 || call.DayOfMonth != 0
}

func validateAgentToolCall(call AgentToolCall) error {
	switch call.Name {
	case "workspace.list":
		if call.Path != "" || call.Content != "" || len(call.Args) != 0 || call.Output != "" || call.ProgramID != "" || call.Action != "" || call.Target != "" || call.Hours != 0 || call.Limit != 0 || hasScheduleToolArgs(call) {
			return bad("workspace.list 인자가 올바르지 않습니다.")
		}
	case "workspace.read":
		if call.Path == "" || call.Content != "" || len(call.Args) != 0 || call.Output != "" || call.ProgramID != "" || call.Action != "" || call.Target != "" || call.Hours != 0 || call.Limit != 0 || hasScheduleToolArgs(call) {
			return bad("workspace.read 인자가 올바르지 않습니다.")
		}
	case "workspace.write":
		if call.Path == "" || len(call.Args) != 0 || call.Output != "" || call.ProgramID != "" || call.Action != "" || call.Target != "" || call.Hours != 0 || call.Limit != 0 || hasScheduleToolArgs(call) {
			return bad("workspace.write 인자가 올바르지 않습니다.")
		}
		if managedAgentPolicyPath(call.Path) {
			return forbidden()
		}
	case "build.run":
		if call.Path != "" || call.Content != "" || len(call.Args) != 0 || call.ProgramID != "" || call.Action != "" || call.Target != "" || call.Hours != 0 || call.Limit != 0 || hasScheduleToolArgs(call) {
			return bad("build.run 인자가 올바르지 않습니다.")
		}
	case "program.run":
		if call.Path == "" || call.Content != "" || call.Output != "" || call.ProgramID != "" || call.Action != "" || call.Target != "" || call.Hours != 0 || call.Limit != 0 || !validProgramArgs(call.Args) || hasScheduleToolArgs(call) {
			return bad("program.run 인자가 올바르지 않습니다.")
		}
	case "host_program.action":
		if call.ProgramID == "" || call.Action == "" || call.Path != "" || call.Content != "" || call.Output != "" || len(call.Args) != 0 || call.Target != "" || call.Hours != 0 || call.Limit != 0 || hasScheduleToolArgs(call) {
			return bad("host_program.action 인자가 올바르지 않습니다.")
		}
	case "chat.list_friends", "chat.list_rooms", "pc.system_info", "schedule.list", "browser.status":
		if call.Path != "" || call.Content != "" || len(call.Args) != 0 || call.Output != "" || call.ProgramID != "" || call.Action != "" || call.Target != "" || call.Hours != 0 || call.Limit != 0 || hasScheduleToolArgs(call) {
			return bad(call.Name + " 인자가 올바르지 않습니다.")
		}
	case "chat.read_messages":
		if strings.TrimSpace(call.Target) == "" || call.Path != "" || call.Content != "" || len(call.Args) != 0 || call.Output != "" || call.ProgramID != "" || call.Action != "" || call.Hours != 0 || call.Limit < 0 || call.Limit > 30 || hasScheduleToolArgs(call) {
			return bad("chat.read_messages 인자가 올바르지 않습니다.")
		}
	case "chat.send_message":
		if strings.TrimSpace(call.Target) == "" || strings.TrimSpace(call.Content) == "" || call.Path != "" || len(call.Args) != 0 || call.Output != "" || call.ProgramID != "" || call.Action != "" || call.Hours != 0 || call.Limit != 0 || hasScheduleToolArgs(call) {
			return bad("chat.send_message 인자가 올바르지 않습니다.")
		}
	case "location.check_user":
		if call.Path != "" || call.Content != "" || len(call.Args) != 0 || call.Output != "" || call.ProgramID != "" || call.Action != "" || call.Hours < 0 || call.Hours > 48 || call.Limit != 0 || hasScheduleToolArgs(call) {
			return bad("location.check_user 인자가 올바르지 않습니다.")
		}
	case "web.fetch":
		if strings.TrimSpace(call.Target) == "" || call.Path != "" || call.Content != "" || len(call.Args) != 0 || call.Output != "" || call.ProgramID != "" || call.Action != "" || call.Hours != 0 || call.Limit != 0 || hasScheduleToolArgs(call) {
			return bad("web.fetch 인자가 올바르지 않습니다.")
		}
	case "schedule.create":
		if strings.TrimSpace(call.Target) == "" || strings.TrimSpace(call.Content) == "" || !validScheduleType(call.ScheduleType) || call.Path != "" || len(call.Args) != 0 || call.Output != "" || call.ProgramID != "" || (call.Action != "" && call.Action != "none") || call.Hours != 0 || call.Limit != 0 {
			return bad("schedule.create 인자가 올바르지 않습니다.")
		}
	case "schedule.update":
		if strings.TrimSpace(call.Target) == "" || call.Path != "" || len(call.Args) != 0 || call.Output != "" || call.ProgramID != "" || call.Hours != 0 || call.Limit != 0 {
			return bad("schedule.update 인자가 올바르지 않습니다.")
		}
	case "schedule.delete":
		if strings.TrimSpace(call.Target) == "" || call.Path != "" || call.Content != "" || len(call.Args) != 0 || call.Output != "" || call.ProgramID != "" || (call.Action != "" && call.Action != "none") || call.Hours != 0 || call.Limit != 0 || hasScheduleToolArgs(call) {
			return bad("schedule.delete 인자가 올바르지 않습니다.")
		}
	case "browser.open":
		if strings.TrimSpace(call.Target) == "" || call.Path != "" || call.Content != "" || len(call.Args) != 0 || call.Output != "" || call.ProgramID != "" || call.Hours != 0 || call.Limit != 0 || hasScheduleToolArgs(call) {
			return bad("browser.open 인자가 올바르지 않습니다.")
		}
	case "browser.read", "browser.screenshot":
		if call.Path != "" || call.Content != "" || len(call.Args) != 0 || call.Output != "" || call.ProgramID != "" || (call.Action != "" && call.Action != "none") || call.Hours != 0 || call.Limit != 0 || hasScheduleToolArgs(call) {
			return bad(call.Name + " 인자가 올바르지 않습니다.")
		}
	case "browser.click":
		if strings.TrimSpace(call.Target) == "" || call.Path != "" || call.Content != "" || len(call.Args) != 0 || call.Output != "" || call.ProgramID != "" || call.Hours != 0 || call.Limit != 0 || hasScheduleToolArgs(call) {
			return bad("browser.click 인자가 올바르지 않습니다.")
		}
	case "browser.type":
		if strings.TrimSpace(call.Target) == "" || call.Path != "" || len(call.Args) != 0 || call.Output != "" || call.ProgramID != "" || call.Hours != 0 || call.Limit != 0 || hasScheduleToolArgs(call) {
			return bad("browser.type 인자가 올바르지 않습니다.")
		}
	case "browser.scroll":
		if call.Path != "" || call.Content != "" || len(call.Args) != 0 || call.Output != "" || call.ProgramID != "" || call.Hours != 0 || call.Limit != 0 || hasScheduleToolArgs(call) {
			return bad("browser.scroll 인자가 올바르지 않습니다.")
		}
	case "mcp.list_tools":
		if strings.TrimSpace(call.Target) == "" || call.Path != "" || call.Content != "" || len(call.Args) != 0 || call.Output != "" || call.ProgramID != "" || (call.Action != "" && call.Action != "none") || call.Hours != 0 || call.Limit != 0 || hasScheduleToolArgs(call) {
			return bad("mcp.list_tools 인자가 올바르지 않습니다.")
		}
	case "mcp.call":
		if strings.TrimSpace(call.Target) == "" || strings.TrimSpace(call.Action) == "" || call.Path != "" || len(call.Args) != 0 || call.Output != "" || call.ProgramID != "" || call.Hours != 0 || call.Limit != 0 || hasScheduleToolArgs(call) {
			return bad("mcp.call 인자가 올바르지 않습니다.")
		}
	case "agent.think":
		if (strings.TrimSpace(call.Content) == "" && strings.TrimSpace(call.Target) == "") || call.Path != "" || len(call.Args) != 0 || call.Output != "" || call.ProgramID != "" || call.Hours != 0 || call.Limit != 0 || hasScheduleToolArgs(call) {
			return bad("agent.think 인자가 올바르지 않습니다.")
		}
	case "memory.manage":
		if call.Path != "" || len(call.Args) != 0 || call.Output != "" || call.ProgramID != "" || call.Hours != 0 || call.Limit != 0 || hasScheduleToolArgs(call) {
			return bad("memory.manage 인자가 올바르지 않습니다.")
		}
	case "skill.list":
		if call.Path != "" || call.Content != "" || len(call.Args) != 0 || call.Output != "" || call.ProgramID != "" || call.Hours != 0 || call.Limit != 0 || hasScheduleToolArgs(call) {
			return bad("skill.list 인자가 올바르지 않습니다.")
		}
	case "skill.load":
		if strings.TrimSpace(call.Target) == "" || call.Path != "" || call.Content != "" || len(call.Args) != 0 || call.Output != "" || call.ProgramID != "" || call.Hours != 0 || call.Limit != 0 || hasScheduleToolArgs(call) {
			return bad("skill.load 인자가 올바르지 않습니다.")
		}
	case "skill.save":
		if strings.TrimSpace(call.Target) == "" || strings.TrimSpace(call.Content) == "" || call.Path != "" || len(call.Args) != 0 || call.Output != "" || call.ProgramID != "" || call.Hours != 0 || call.Limit != 0 || hasScheduleToolArgs(call) {
			return bad("skill.save 인자가 올바르지 않습니다.")
		}
	case "skill.delete":
		if strings.TrimSpace(call.Target) == "" || call.Path != "" || call.Content != "" || len(call.Args) != 0 || call.Output != "" || call.ProgramID != "" || call.Hours != 0 || call.Limit != 0 || hasScheduleToolArgs(call) {
			return bad("skill.delete 인자가 올바르지 않습니다.")
		}
	default:
		return bad("허용되지 않은 도구입니다.")
	}
	return nil
}

func (m *agentJobManager) executeTool(ctx context.Context, q AgentJob, project AgentProject, call AgentToolCall) AgentToolResult {
	result := AgentToolResult{ID: call.ID, Name: call.Name}
	failResult := func(summary string) AgentToolResult {
		result.OK = false
		result.Summary = summary
		return result
	}
	if err := validateAgentToolCall(call); err != nil {
		return failResult(publicAgentError(err))
	}
	switch call.Name {
	case "chat.list_friends":
		r := m.toolChatListFriends(q)
		r.ID = call.ID
		return r
	case "chat.list_rooms":
		r := m.toolChatListRooms(q)
		r.ID = call.ID
		return r
	case "chat.read_messages":
		return m.toolChatReadMessages(q, call)
	case "chat.send_message":
		return m.toolChatSendMessage(q, call)
	case "location.check_user":
		return m.toolLocationCheckUser(q, call)
	case "web.fetch":
		return m.toolWebFetch(ctx, call)
	case "pc.system_info":
		r := m.toolPCSystemInfo(q)
		r.ID = call.ID
		return r
	case "schedule.create":
		return m.toolScheduleCreate(q, call)
	case "schedule.list":
		r := m.toolScheduleList(q)
		r.ID = call.ID
		return r
	case "schedule.update":
		return m.toolScheduleUpdate(q, call)
	case "schedule.delete":
		return m.toolScheduleDelete(q, call)
	case "browser.status":
		return m.toolBrowserStatus(ctx, q, call)
	case "browser.open":
		return m.toolBrowserOpen(ctx, q, call)
	case "browser.read":
		return m.toolBrowserRead(ctx, q, call)
	case "browser.click":
		return m.toolBrowserClick(ctx, q, call)
	case "browser.type":
		return m.toolBrowserType(ctx, q, call)
	case "browser.scroll":
		return m.toolBrowserScroll(ctx, q, call)
	case "browser.screenshot":
		return m.toolBrowserScreenshot(ctx, q, call)
	case "mcp.list_tools":
		return m.toolMCPListTools(ctx, q, call)
	case "mcp.call":
		return m.toolMCPCall(ctx, q, call)
	case "agent.think":
		return m.toolAgentThink(call)
	case "memory.manage":
		return m.toolMemoryManage(q, call)
	case "skill.save":
		return m.toolSkillSave(q, call)
	case "skill.delete":
		return m.toolSkillDelete(q, call)
	}
	root, err := m.app.projectRoot(project)
	if err != nil {
		return failResult("프로젝트 경로를 확인하지 못했습니다.")
	}
	switch call.Name {
	case "skill.list":
		return m.toolSkillList(q, root, call)
	case "skill.load":
		return m.toolSkillLoad(q, root, call)
	case "workspace.list":
		files, e := listWorkspace(root)
		if e != nil {
			return failResult("프로젝트 파일 목록을 읽지 못했습니다.")
		}
		result.OK = true
		result.Summary = fmt.Sprintf("파일 %d개", len(files))
		result.Output = strings.Join(files, "\n")
		return result
	case "workspace.read":
		text, e := readWorkspaceFile(root, call.Path, 256<<10)
		if e != nil {
			return failResult("요청한 파일을 읽지 못했습니다.")
		}
		result.OK = true
		result.Summary = "파일 읽기 완료"
		result.Output = text
		return result
	case "workspace.write":
		if call.Path == "" {
			return failResult("파일 경로가 없습니다.")
		}
		if e := ensureProjectWriteQuota(root, project, call.Path, int64(len(call.Content))); e != nil {
			return failResult(e.Error())
		}
		if e := writeWorkspaceFile(root, call.Path, call.Content, 256<<10); e != nil {
			return failResult("파일 작성에 실패했습니다: " + publicAgentError(e))
		}
		result.OK = true
		result.Summary = "파일 작성 완료: " + filepath.ToSlash(call.Path)
		return result
	case "build.run":
		return m.runGoBuild(ctx, q, project, call)
	case "program.run":
		return m.runProjectProgram(ctx, q, project, call)
	case "host_program.action":
		res, e := m.app.executeAgentHostProgram(q, call)
		if e != nil {
			return failResult(publicAgentError(e))
		}
		return res
	default:
		return failResult("허용되지 않은 도구입니다.")
	}
}
func ensureProjectWriteQuota(root string, project AgentProject, rel string, newBytes int64) error {
	current, err := workspaceSize(root, project.QuotaBytes)
	if err != nil {
		return err
	}
	var old int64
	if path, e := resolveAgentPath(root, rel, true); e == nil {
		if info, e := os.Stat(path); e == nil && info.Mode().IsRegular() {
			old = info.Size()
		}
	}
	if current-old+newBytes > project.QuotaBytes {
		return bad("프로젝트 저장 용량 한도를 초과합니다.")
	}
	return nil
}

func publicAgentError(err error) string {
	var ae apiError
	if errors.As(err, &ae) {
		return ae.message
	}
	var ex AIExecutionError
	if errors.As(err, &ex) {
		return ex.Public
	}
	return "격리 실행 오류"
}

func (m *agentJobManager) runGoBuild(ctx context.Context, q AgentJob, project AgentProject, call AgentToolCall) AgentToolResult {
	result := AgentToolResult{ID: call.ID, Name: call.Name}
	root, err := m.app.projectRoot(project)
	if err != nil {
		result.Summary = "프로젝트 경로 오류"
		return result
	}
	goroot := m.app.agentGoRoot()
	if goroot == "" {
		result.Summary = "서버에서 Go toolchain을 자동으로 찾지 못했습니다."
		return result
	}
	goexe := filepath.Join(goroot, "bin", "go.exe")
	if info, e := os.Stat(goexe); e != nil || info.IsDir() {
		result.Summary = "자동 감지한 Go toolchain을 사용할 수 없습니다."
		return result
	}
	output := call.Output
	if strings.TrimSpace(output) == "" {
		output = "bin\\app.exe"
	}
	outputPath, err := resolveAgentPath(root, output, true)
	if err != nil || strings.ToLower(filepath.Ext(outputPath)) != ".exe" {
		result.Summary = "빌드 출력 경로가 올바르지 않습니다."
		return result
	}
	if err = os.MkdirAll(filepath.Dir(outputPath), 0700); err != nil {
		result.Summary = "빌드 출력 폴더를 만들지 못했습니다."
		return result
	}
	relOut, _ := filepath.Rel(root, outputPath)
	env, err := agentEnvironment(root, goroot)
	if err != nil {
		result.Summary = "격리 환경을 구성하지 못했습니다."
		return result
	}
	env["GOPROXY"] = "off"
	env["GOSUMDB"] = "off"
	run, err := m.app.agentRunner.Run(ctx, agentRunRequest{
		OwnerID: q.OwnerID, ProjectID: q.ProjectID, Executable: goexe,
		Args: []string{"build", "-trimpath", "-o", relOut, "."},
		Dir:  root, Env: env, ReadOnlyPaths: []string{goroot},
	})
	if err != nil || run.ExitCode != 0 || !run.IsAppContainer {
		result.Summary = "Go 빌드 실패"
		result.Output = limitAgentOutput(run.Stderr+"\n"+run.Stdout, 16<<10)
		return result
	}
	if _, err = workspaceSize(root, project.QuotaBytes); err != nil {
		_ = os.Remove(outputPath)
		result.Summary = "빌드 결과가 프로젝트 용량 한도를 초과했습니다."
		return result
	}
	artifact, err := m.registerArtifact(q, project, filepath.ToSlash(relOut))
	if err != nil {
		result.Summary = "빌드는 성공했지만 산출물 등록에 실패했습니다."
		return result
	}
	result.OK = true
	result.Summary = "AppContainer Go 빌드 성공"
	result.Output = "path=" + filepath.ToSlash(relOut) + "; artifact_id=" + artifact.ID
	return result
}

func validProgramArgs(args []string) bool {
	if len(args) > 8 {
		return false
	}
	for _, arg := range args {
		if len(arg) > 512 || strings.ContainsRune(arg, 0) {
			return false
		}
	}
	return true
}

func (m *agentJobManager) runProjectProgram(ctx context.Context, q AgentJob, project AgentProject, call AgentToolCall) AgentToolResult {
	result := AgentToolResult{ID: call.ID, Name: call.Name}
	if !validProgramArgs(call.Args) {
		result.Summary = "프로그램 인자 형식이 올바르지 않습니다."
		return result
	}
	root, err := m.app.projectRoot(project)
	if err != nil {
		result.Summary = "프로젝트 경로 오류"
		return result
	}
	exe, err := resolveAgentPath(root, call.Path, false)
	if err != nil || strings.ToLower(filepath.Ext(exe)) != ".exe" {
		result.Summary = "프로젝트 내부 실행 파일만 실행할 수 있습니다."
		return result
	}
	info, err := os.Stat(exe)
	if err != nil || !info.Mode().IsRegular() {
		result.Summary = "실행 파일을 찾을 수 없습니다."
		return result
	}
	goroot := m.app.agentGoRoot()
	env, err := agentEnvironment(root, goroot)
	if err != nil {
		result.Summary = "격리 환경을 구성하지 못했습니다."
		return result
	}
	run, err := m.app.agentRunner.Run(ctx, agentRunRequest{
		OwnerID: q.OwnerID, ProjectID: q.ProjectID, Executable: exe,
		Args: append([]string(nil), call.Args...), Dir: root, Env: env,
	})
	if err != nil || run.ExitCode != 0 || !run.IsAppContainer {
		result.Summary = "프로그램 실행 실패"
		result.Output = limitAgentOutput(run.Stderr+"\n"+run.Stdout, 32<<10)
		return result
	}
	result.OK = true
	result.Summary = "AppContainer 프로그램 실행 성공"
	result.Output = limitAgentOutput(run.Stdout, 32<<10)
	return result
}

func limitAgentOutput(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max] + "\n…출력 생략…"
}
func (m *agentJobManager) registerArtifact(q AgentJob, project AgentProject, relative string) (AgentArtifact, error) {
	var artifact AgentArtifact
	root, err := m.app.projectRoot(project)
	if err != nil {
		return artifact, err
	}
	path, err := resolveAgentPath(root, relative, false)
	if err != nil {
		return artifact, err
	}
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return artifact, bad("산출물 파일을 찾을 수 없습니다.")
	}
	hash, size, err := fileSHA256(path)
	if err != nil {
		return artifact, err
	}
	artifact = AgentArtifact{
		ID: randomID(), OwnerID: q.OwnerID, ProjectID: q.ProjectID, JobID: q.ID,
		RelativePath: filepath.ToSlash(relative), Name: filepath.Base(path),
		MIME: artifactMIME(path), Size: size, SHA256: hash, CreatedAt: now(),
	}
	err = m.app.store.update(func(st *State) error {
		current, ok := st.AgentJobs[q.ID]
		if !ok || agentTerminal(current.Status) {
			return errUnchanged
		}
		u, uok := st.Users[q.OwnerID]
		p, pok := st.AgentProjects[q.ProjectID]
		if !uok || !pok || !canAccessProject(st, u, p, "project.read") {
			return forbidden()
		}
		st.AgentArtifacts[artifact.ID] = artifact
		current.ArtifactIDs = append(current.ArtifactIDs, artifact.ID)
		st.AgentJobs[q.ID] = current
		appendAudit(st, AuditEvent{
			ActorID: q.OwnerID, Action: "artifact.register",
			ResourceType: "project", ResourceID: q.ProjectID,
			JobID: q.ID, Result: "allowed",
		})
		return nil
	})
	return artifact, err
}

func detectFallbackAIAvatarAction(req string, media *aiMedia) string {
	low := strings.ToLower(req)
	mentionsProfile := strings.Contains(low, "프로필") || strings.Contains(low, "아이콘") || strings.Contains(low, "아바타") || strings.Contains(low, "avatar") || strings.Contains(low, "profile icon")
	if !mentionsProfile {
		return ""
	}
	if strings.Contains(low, "기본") || strings.Contains(low, "원래") || strings.Contains(low, "복원") || strings.Contains(low, "초기화") || strings.Contains(low, "삭제") || strings.Contains(low, "reset") {
		if strings.Contains(low, "바꿔") || strings.Contains(low, "돌려") || strings.Contains(low, "되돌") || strings.Contains(low, "복원") || strings.Contains(low, "초기화") || strings.Contains(low, "삭제") || strings.Contains(low, "reset") {
			return "reset"
		}
	}
	wantsChange := strings.Contains(low, "바꿔") || strings.Contains(low, "바꾸") || strings.Contains(low, "변경") || strings.Contains(low, "설정") || strings.Contains(low, "적용") || strings.Contains(low, "change") || strings.Contains(low, "set ")
	if wantsChange && media != nil && len(media.Generated) > 0 {
		return "apply_generated"
	}
	return ""
}

func applyAIAvatarChange(st *State, ownerID, action string, media *aiMedia) bool {
	if action == "" {
		return false
	}
	u, ok := st.Users[ownerID]
	if !ok || u.Disabled {
		return false
	}
	profile, pok := st.AIProfiles[defaultAIProfileID]
	if !pok {
		ensureDefaultAIProfile(st)
		profile = st.AIProfiles[defaultAIProfileID]
	}
	ts := now()
	switch action {
	case "reset":
		if profile.AvatarImage == "" && profile.AvatarRevision == "" {
			return false
		}
		profile.AvatarImage = ""
		profile.AvatarRevision = ""
		profile.AvatarUpdatedAt = ts
		st.AIProfiles[defaultAIProfileID] = profile
		return true
	case "apply_generated":
		var raw []byte
		if media != nil {
			if len(media.Generated) > 0 {
				raw = media.Generated[0].Data
			} else {
				for _, in := range media.Inputs {
					if len(in.Data) > 0 && in.ImagePath != "" {
						raw = in.Data
						break
					}
				}
			}
		}
		if len(raw) == 0 {
			return false
		}
		encoded, err := resizeAvatarFromBytes(raw)
		if err != nil {
			return false
		}
		profile.AvatarImage = encoded
		profile.AvatarRevision = digest(encoded)[:16]
		profile.AvatarUpdatedAt = ts
		st.AIProfiles[defaultAIProfileID] = profile
		return true
	}
	return false
}

func (m *agentJobManager) finishSuccess(q AgentJob, final string, inputs ...*aiMedia) error {
	return m.finishSuccessWithPersona(q, final, AgentPlannerTurn{}, "", inputs...)
}

func (m *agentJobManager) finishSuccessWithPersona(q AgentJob, final string, turn AgentPlannerTurn, fallbackAvatarAction string, inputs ...*aiMedia) error {
	media := firstAIMedia(inputs)
	sharedChanged, userChanged := false, false
	err := m.app.commitAIMedia(q.OwnerID, q.RoomID, media, func(st *State, created *[]string) error {
		current, ok := st.AgentJobs[q.ID]
		if !ok || (current.Status != agentPlanning && current.Status != agentRunning) {
			return errUnchanged
		}
		u, uok := st.Users[q.OwnerID]
		p, pok := st.AgentProjects[q.ProjectID]
		room, rok := st.Rooms[q.RoomID]
		if !uok || !pok || !rok || room.Kind != "ai" || room.OwnerID != q.OwnerID ||
			!canUseAgentConfig(m.app, u) || !canAccessProject(st, u, p, "project.run") {
			current.Status = agentFailed
			current.ErrorCode = "AGENT_PERMISSION_REVOKED"
			current.Error = "완료 시점에 작업 권한이 없어 결과를 저장하지 않았습니다."
			current.FinishedAt = now()
			st.AgentJobs[q.ID] = current
			return nil
		}
		msg, err := addMessage(st, Message{
			RoomID: q.RoomID, UserID: "", Username: effectiveAIName(st), Kind: "text",
			Text: final, ClientID: "agent-" + q.ID, AgentJobID: q.ID,
			AIModelID: q.ModelID, AIEffort: q.Effort,
		}, m.app.cfg.MaxMessages, m.app.cfg.FCM.Enabled)
		if err != nil {
			return err
		}
		if media != nil {
			if e := m.app.saveAIImages(st, q.OwnerID, q.RoomID, q.ID, "", media.Generated, created); e != nil {
				return e
			}
		}
		sharedChanged, userChanged = applyAIPersonaUpdate(st, q.OwnerID, turn, media, fallbackAvatarAction)
		current.Status = agentCompleted
		current.AnswerMessage = msg.ID
		current.ErrorCode, current.Error = "", ""
		current.FinishedAt = now()
		current.Log = appendBoundedAgentLog(current.Log, "작업을 완료했습니다.")
		st.AgentJobs[q.ID] = current
		appendAudit(st, AuditEvent{
			ActorID: q.OwnerID, Action: "agent.complete",
			ResourceType: "project", ResourceID: q.ProjectID,
			JobID: q.ID, Result: "allowed",
		})
		return nil
	})
	if err == nil {
		if sharedChanged {
			m.app.directoryChanged()
			m.app.changed(q.RoomID)
		} else if userChanged {
			m.app.changed(q.RoomID, q.OwnerID)
		} else {
			m.app.changed(q.RoomID)
		}
	}
	return err
}

func (m *agentJobManager) finishError(q AgentJob, runErr error) {
	status := agentFailed
	code, message := "AGENT_FAILED", "에이전트 작업에 실패했습니다."
	if errors.Is(runErr, context.Canceled) {
		status, code, message = agentCancelled, "AGENT_CANCELLED", "작업을 중지했습니다."
	} else if errors.Is(runErr, context.DeadlineExceeded) {
		code, message = "AGENT_TIMEOUT", "에이전트 작업 시간이 초과되었습니다."
	} else {
		var ae AIExecutionError
		if errors.As(runErr, &ae) {
			code, message = ae.Code, ae.Public
		}
		var api apiError
		if errors.As(runErr, &api) {
			message = api.message
		}
	}
	changed := false
	_ = m.app.store.update(func(st *State) error {
		current, ok := st.AgentJobs[q.ID]
		if !ok || agentTerminal(current.Status) {
			return errUnchanged
		}
		current.Status = status
		current.ErrorCode = code
		current.Error = message
		current.FinishedAt = now()
		current.Log = appendBoundedAgentLog(current.Log, message)
		st.AgentJobs[q.ID] = current
		appendAudit(st, AuditEvent{
			ActorID: q.OwnerID, Action: "agent.finish",
			ResourceType: "project", ResourceID: q.ProjectID,
			JobID: q.ID, Result: "failed", Code: code,
		})
		changed = true
		return nil
	})
	if changed {
		m.app.changed(q.RoomID)
	}
}
func findAgentJobByClient(st *State, ownerID, projectID, clientID string) (AgentJob, bool) {
	for _, q := range st.AgentJobs {
		if q.OwnerID == ownerID && q.ProjectID == projectID && q.ClientID == clientID {
			return q, true
		}
	}
	return AgentJob{}, false
}

func activeAgentJobForProject(st *State, projectID string) (AgentJob, bool) {
	for _, q := range st.AgentJobs {
		if q.ProjectID == projectID &&
			(q.Status == agentQueued || q.Status == agentPlanning || q.Status == agentRunning) {
			return q, true
		}
	}
	return AgentJob{}, false
}

func activeAgentJobForRoom(st *State, roomID string) (AgentJob, bool) {
	for _, q := range st.AgentJobs {
		if q.RoomID == roomID &&
			(q.Status == agentQueued || q.Status == agentPlanning || q.Status == agentRunning) {
			return q, true
		}
	}
	return AgentJob{}, false
}

func (a *App) enqueueAutomaticAgentJob(room Room, u User, text, clientID string) (Message, AgentJob, bool, error) {
	var message Message
	var q AgentJob
	if !canUseAgentConfig(a, u) {
		return message, q, false, forbidden()
	}
	project, err := a.ensureDefaultAgentProject(u)
	if err != nil {
		return message, q, false, err
	}
	provider, model, resolved, err := a.resolveAIRuntimeForRoom(room.AIModelID, room.AIEffort)
	if err != nil {
		return message, q, false, err
	}
	if !isAutomaticAgentProvider(provider.Type) {
		return message, q, false, AIExecutionError{Code: "AGENT_PROVIDER_UNSUPPORTED", Public: "선택한 모델은 자동 작업 Agent를 지원하지 않습니다."}
	}
	if !a.limiter.allow("ai:"+u.ID, a.cfg.AI.PerUserPerMinute, time.Minute) {
		return message, q, false, apiError{429, "AI 요청 횟수가 너무 많습니다. 잠시 후 다시 시도하세요."}
	}
	q = AgentJob{
		ID: randomID(), OwnerID: u.ID, RoomID: room.ID, ProjectID: project.ID,
		ClientID: clientID, Mode: "auto", Status: agentQueued,
		ProviderID: provider.ID, ModelID: model.ID, Model: model.Model,
		Effort: resolved, RequestText: text, CreatedAt: now(),
		ToolResults: map[string]AgentToolResult{},
	}
	created := false
	err = a.store.update(func(st *State) error {
		currentUser, ok := st.Users[u.ID]
		if !ok || !canUseAgentConfig(a, currentUser) {
			return forbidden()
		}
		currentRoom, ok := member(st, room.ID, currentUser.ID)
		if !ok || currentRoom.Kind != "ai" || currentRoom.OwnerID != currentUser.ID || len(currentRoom.Members) != 1 {
			return forbidden()
		}
		p, ok := st.AgentProjects[project.ID]
		if !ok || !canAccessProject(st, currentUser, p, "project.run") {
			return notfound()
		}
		if old, ok := findAgentJobByClient(st, currentUser.ID, p.ID, clientID); ok {
			if old.RoomID != room.ID || old.RequestText != text {
				return apiError{409, "같은 client_id로 다른 AI 요청을 보낼 수 없습니다."}
			}
			q = old
			if m, found := findMessageByID(st, old.SourceMessage); found {
				message = m
			}
			return errUnchanged
		}
		if aiReq, active := activeAIRequest(st, room.ID); active {
			return codedAPIError{status: 409, code: "AI_REQUEST_ACTIVE", message: "이 AI 대화방에서 이미 응답을 생성하고 있습니다.", data: map[string]any{"request": publicAIRequest(aiReq)}}
		}
		if active, ok := activeAgentJobForRoom(st, room.ID); ok {
			return codedAPIError{status: 409, code: "AGENT_REQUEST_ACTIVE", message: "이 AI 대화방에서 이미 응답을 생성하고 있습니다.", data: map[string]any{"agent_job": publicAgentJob(active)}}
		}
		queued := 0
		for _, old := range st.AgentJobs {
			if old.Status == agentQueued {
				queued++
			}
		}
		if queued >= a.cfg.Agent.QueueLimit {
			return apiError{503, "AI 작업 대기열이 가득 찼습니다."}
		}
		if !aiMessageCapacityAvailable(st, a.cfg.MaxMessages, 2) {
			return apiError{503, "AI 질문과 답변을 저장할 공간이 부족합니다."}
		}
		q.PolicyRevision = st.Revision + 1
		message, err = addMessage(st, Message{
			RoomID: room.ID, UserID: currentUser.ID, Username: currentUser.Username,
			Kind: "text", Text: text, ClientID: "agent-user-" + clientID, AgentJobID: q.ID,
		}, a.cfg.MaxMessages, false)
		if err != nil {
			return err
		}
		q.SourceMessage = message.ID
		st.AgentJobs[q.ID] = q
		appendAudit(st, AuditEvent{ActorID: currentUser.ID, Action: "agent.auto_create", ResourceType: "project", ResourceID: p.ID, JobID: q.ID, Result: "allowed"})
		created = true
		return nil
	})
	return message, q, created, err
}

func (a *App) sendAutomaticAgentMessage(w http.ResponseWriter, r *http.Request, u User, room Room, text, clientID string) {
	message, q, created, err := a.enqueueAutomaticAgentJob(room, u, text, clientID)
	if err != nil {
		fail(w, err)
		return
	}
	a.changed(room.ID)
	if created && a.agentJobs != nil {
		a.agentJobs.wake()
	}
	respond(w, http.StatusAccepted, map[string]any{"message": message, "agent_job": publicAgentJob(q)})
}

func (a *App) createAgentJob(w http.ResponseWriter, r *http.Request, u User) {
	if !canUseAgentConfig(a, u) {
		fail(w, apiError{403, "에이전트 작업 사용 권한이 없습니다."})
		return
	}
	var in struct {
		RoomID    string `json:"room_id"`
		ProjectID string `json:"project_id"`
		ClientID  string `json:"client_id"`
		Request   string `json:"request"`
		ModelID   string `json:"model_id,omitempty"`
		Effort    string `json:"effort,omitempty"`
	}
	if err := decode(w, r, &in); err != nil {
		fail(w, err)
		return
	}
	in.Request = strings.TrimSpace(in.Request)
	if !clientIDPattern.MatchString(in.ClientID) || in.Request == "" || len(in.Request) > 16000 {
		fail(w, bad("작업 요청과 client_id를 확인하세요."))
		return
	}
	var room Room
	var project AgentProject
	err := a.store.view(func(st *State) error {
		var ok bool
		room, ok = member(st, in.RoomID, u.ID)
		if !ok || room.Kind != "ai" || room.OwnerID != u.ID || len(room.Members) != 1 {
			return forbidden()
		}
		project, ok = st.AgentProjects[in.ProjectID]
		if !ok || !canAccessProject(st, u, project, "project.run") {
			return notfound()
		}
		if aiReq, active := activeAIRequest(st, room.ID); active {
			return codedAPIError{status: 409, code: "AI_REQUEST_ACTIVE", message: "AI 답변 생성 중에는 작업 모드를 시작할 수 없습니다.", data: map[string]any{"request": publicAIRequest(aiReq)}}
		}
		if old, ok := findAgentJobByClient(st, u.ID, project.ID, in.ClientID); ok {
			if old.RequestText != in.Request {
				return apiError{409, "같은 client_id로 다른 작업을 요청할 수 없습니다."}
			}
			return codedAPIError{
				status: http.StatusAccepted, code: "AGENT_DUPLICATE",
				message: "이미 접수된 작업입니다.",
				data:    map[string]any{"request": publicAgentJob(old)},
			}
		}
		if active, ok := activeAgentJobForRoom(st, room.ID); ok {
			return codedAPIError{
				status: 409, code: "AGENT_REQUEST_ACTIVE",
				message: "이 AI 대화방에서 이미 응답을 생성하고 있습니다.",
				data:    map[string]any{"request": publicAgentJob(active)},
			}
		}
		return nil
	})
	if err != nil {
		var ce codedAPIError
		if errors.As(err, &ce) && ce.code == "AGENT_DUPLICATE" {
			respond(w, http.StatusAccepted, ce.data)
			return
		}
		fail(w, err)
		return
	}
	modelID := strings.TrimSpace(in.ModelID)
	if modelID == "" {
		modelID = room.AIModelID
	}
	effort := strings.TrimSpace(in.Effort)
	if effort == "" {
		effort = room.AIEffort
	}
	provider, model, resolved, err := a.resolveAIRuntime(modelID, effort)
	if err != nil {
		fail(w, err)
		return
	}
	if !isAutomaticAgentProvider(provider.Type) {
		fail(w, apiError{503, "자동 작업은 Antigravity, Codex 또는 Claude Code CLI 모델을 선택하세요."})
		return
	}
	q := AgentJob{
		ID: randomID(), OwnerID: u.ID, RoomID: room.ID, ProjectID: project.ID,
		ClientID: in.ClientID, Mode: "work", Status: agentQueued,
		ProviderID: provider.ID, ModelID: model.ID, Model: model.Model,
		Effort: resolved, RequestText: in.Request, CreatedAt: now(),
		ToolResults: map[string]AgentToolResult{},
	}
	var message Message
	created := false
	err = a.store.update(func(st *State) error {
		currentUser, ok := st.Users[u.ID]
		if !ok || !canUseAgentConfig(a, currentUser) {
			return forbidden()
		}
		p, ok := st.AgentProjects[project.ID]
		if !ok || !canAccessProject(st, currentUser, p, "project.run") {
			return notfound()
		}
		if aiReq, active := activeAIRequest(st, room.ID); active {
			return codedAPIError{status: 409, code: "AI_REQUEST_ACTIVE", message: "AI 답변 생성 중에는 작업 모드를 시작할 수 없습니다.", data: map[string]any{"request": publicAIRequest(aiReq)}}
		}
		if old, ok := findAgentJobByClient(st, u.ID, p.ID, in.ClientID); ok {
			if old.RequestText != in.Request {
				return apiError{409, "같은 client_id로 다른 작업을 요청할 수 없습니다."}
			}
			q = old
			return errUnchanged
		}
		if active, ok := activeAgentJobForRoom(st, room.ID); ok {
			return codedAPIError{
				status: 409, code: "AGENT_REQUEST_ACTIVE",
				message: "이 AI 대화방에서 이미 응답을 생성하고 있습니다.",
				data:    map[string]any{"request": publicAgentJob(active)},
			}
		}
		if active, ok := activeAgentJobForProject(st, p.ID); ok {
			return codedAPIError{
				status: 409, code: "AGENT_PROJECT_BUSY",
				message: "이 프로젝트에서 이미 작업을 실행하고 있습니다.",
				data:    map[string]any{"request": publicAgentJob(active)},
			}
		}
		queued := 0
		for _, old := range st.AgentJobs {
			if old.Status == agentQueued {
				queued++
			}
		}
		if queued >= a.cfg.Agent.QueueLimit {
			return apiError{503, "에이전트 작업 대기열이 가득 찼습니다."}
		}
		q.PolicyRevision = st.Revision + 1
		message, err = addMessage(st, Message{
			RoomID: room.ID, UserID: u.ID, Username: u.Username, Kind: "text",
			Text: in.Request, ClientID: "agent-user-" + in.ClientID, AgentJobID: q.ID,
		}, a.cfg.MaxMessages, false)
		if err != nil {
			return err
		}
		q.SourceMessage = message.ID
		st.AgentJobs[q.ID] = q
		appendAudit(st, AuditEvent{
			ActorID: u.ID, Action: "agent.create",
			ResourceType: "project", ResourceID: p.ID,
			JobID: q.ID, Result: "allowed",
		})
		created = true
		return nil
	})
	if err != nil {
		fail(w, err)
		return
	}
	a.changed(room.ID)
	if created && a.agentJobs != nil {
		a.agentJobs.wake()
	}
	respond(w, http.StatusAccepted, map[string]any{
		"message": message, "request": publicAgentJob(q),
	})
}

func (a *App) getAgentJob(w http.ResponseWriter, r *http.Request, u User) {
	id := r.PathValue("id")
	var q AgentJob
	err := a.store.view(func(st *State) error {
		var ok bool
		q, ok = st.AgentJobs[id]
		if !ok {
			return notfound()
		}
		project, pok := st.AgentProjects[q.ProjectID]
		if !pok || !canAccessProject(st, u, project, "project.read") {
			return notfound()
		}
		if q.OwnerID != u.ID && !hasGrant(st, u.ID, "project", q.ProjectID, "project.manage") {
			return notfound()
		}
		return nil
	})
	if err != nil {
		fail(w, err)
		return
	}
	respond(w, 200, publicAgentJob(q))
}

func (a *App) cancelAgentJob(w http.ResponseWriter, r *http.Request, u User) {
	id := r.PathValue("id")
	allowed := false
	err := a.store.view(func(st *State) error {
		q, ok := st.AgentJobs[id]
		if !ok {
			return notfound()
		}
		project, pok := st.AgentProjects[q.ProjectID]
		if !pok || !canAccessProject(st, u, project, "project.run") {
			return notfound()
		}
		allowed = q.OwnerID == u.ID || hasGrant(st, u.ID, "project", q.ProjectID, "project.manage")
		if !allowed {
			return forbidden()
		}
		return nil
	})
	if err != nil {
		fail(w, err)
		return
	}
	if a.agentJobs == nil {
		fail(w, apiError{503, "에이전트 작업자가 준비되지 않았습니다."})
		return
	}
	a.agentJobs.cancel(id)
	var q AgentJob
	_ = a.store.view(func(st *State) error { q = st.AgentJobs[id]; return nil })
	respond(w, 200, publicAgentJob(q))
}

func (a *App) retryAgentJob(w http.ResponseWriter, r *http.Request, u User) {
	id := r.PathValue("id")
	var in struct {
		ClientID string `json:"client_id"`
	}
	if err := decode(w, r, &in); err != nil {
		fail(w, err)
		return
	}
	if !clientIDPattern.MatchString(in.ClientID) {
		fail(w, bad("재시도에는 새 client_id가 필요합니다."))
		return
	}
	var original AgentJob
	err := a.store.view(func(st *State) error {
		var ok bool
		original, ok = st.AgentJobs[id]
		if !ok || original.OwnerID != u.ID || !agentTerminal(original.Status) || original.Status == agentCompleted {
			return notfound()
		}
		project, pok := st.AgentProjects[original.ProjectID]
		if !pok || !canAccessProject(st, u, project, "project.run") {
			return notfound()
		}
		return nil
	})
	if err != nil {
		fail(w, err)
		return
	}
	var q AgentJob
	created := false
	err = a.store.update(func(st *State) error {
		if old, ok := findAgentJobByClient(st, u.ID, original.ProjectID, in.ClientID); ok {
			if old.RetryOf == original.ID {
				q = old
				return errUnchanged
			}
			return apiError{409, "이미 사용한 client_id입니다."}
		}
		if active, ok := activeAgentJobForProject(st, original.ProjectID); ok {
			return codedAPIError{
				status: 409, code: "AGENT_PROJECT_BUSY",
				message: "프로젝트에서 이미 작업 중입니다.",
				data:    map[string]any{"request": publicAgentJob(active)},
			}
		}
		q = original
		q.ID = randomID()
		q.ClientID = in.ClientID
		q.RetryOf = original.ID
		q.SourceMessage = original.SourceMessage
		q.AnswerMessage = 0
		q.Status = agentQueued
		q.ErrorCode, q.Error = "", ""
		q.CreatedAt, q.StartedAt, q.FinishedAt = now(), 0, 0
		q.Turns, q.ToolCount = 0, 0
		q.ArtifactIDs = nil
		q.ToolResults = map[string]AgentToolResult{}
		q.Log = nil
		q.PolicyRevision = st.Revision + 1
		st.AgentJobs[q.ID] = q
		appendAudit(st, AuditEvent{
			ActorID: u.ID, Action: "agent.retry",
			ResourceType: "project", ResourceID: q.ProjectID,
			JobID: q.ID, Result: "allowed",
		})
		created = true
		return nil
	})
	if err != nil {
		fail(w, err)
		return
	}
	if created && a.agentJobs != nil {
		a.agentJobs.wake()
	}
	a.changed(q.RoomID)
	respond(w, http.StatusAccepted, publicAgentJob(q))
}
