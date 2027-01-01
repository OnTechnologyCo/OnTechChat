package server

import (
	"fmt"
	"net/http"
	"sort"
	"time"
)

// OpenJarvis-inspired Execution Trace Collector & Analyzer (privacy-safe: stores only tool/timing metrics, never raw user chat text).

const maxStoredAgentTraces = 200

type AgentTraceToolStep struct {
	Tool       string `json:"tool"`
	DurationMs int64  `json:"duration_ms"`
	OK         bool   `json:"ok"`
	ErrorHint  string `json:"error_hint,omitempty"`
}

type AgentTrace struct {
	ID               string               `json:"id"`
	JobID            string               `json:"job_id"`
	Model            string               `json:"model,omitempty"`
	Provider         string               `json:"provider,omitempty"`
	Outcome          string               `json:"outcome"` // "success" | "stalled" | "error" | "canceled"
	Turns            int                  `json:"turns"`
	TotalDurationMs  int64                `json:"total_duration_ms"`
	LoopGuardWarned  int                  `json:"loop_guard_warned,omitempty"`
	LoopGuardBlocked int                  `json:"loop_guard_blocked,omitempty"`
	InjectionFlagged int                  `json:"injection_flagged,omitempty"`
	ToolSteps        []AgentTraceToolStep `json:"tool_steps,omitempty"`
	CreatedAt        int64                `json:"created_at"`
}

type AgentToolTraceStat struct {
	Tool           string  `json:"tool"`
	CallCount      int     `json:"call_count"`
	SuccessCount   int     `json:"success_count"`
	SuccessRate    float64 `json:"success_rate"`
	AvgDurationMs  int64   `json:"avg_duration_ms"`
	LastErrorHint  string  `json:"last_error_hint,omitempty"`
}

type AgentTraceSummary struct {
	TotalTraces      int                  `json:"total_traces"`
	SuccessRate      float64              `json:"success_rate"`
	AvgTurns         float64              `json:"avg_turns"`
	AvgDurationMs    int64                `json:"avg_duration_ms"`
	LoopGuardWarned  int                  `json:"loop_guard_warned"`
	LoopGuardBlocked int                  `json:"loop_guard_blocked"`
	InjectionFlagged int                  `json:"injection_flagged"`
	Tools            []AgentToolTraceStat `json:"tools,omitempty"`
}

// Compact trace-driven learning hints injected into AgentPlannerInput only when actionable.
type AgentTraceInsights struct {
	TotalJobs        int      `json:"total_jobs"`
	OverallSuccess   float64  `json:"overall_success_rate"`
	ReliabilityNotes []string `json:"reliability_notes,omitempty"`
}

type agentTraceRecorder struct {
	jobID            string
	model            string
	provider         string
	startedAt        time.Time
	turns            int
	steps            []AgentTraceToolStep
	loopWarned       int
	loopBlocked      int
	injectionFlagged int
}

func newAgentTraceRecorder(q AgentJob) *agentTraceRecorder {
	return &agentTraceRecorder{
		jobID:     q.ID,
		model:     q.Model,
		provider:  q.ProviderID,
		startedAt: time.Now(),
		steps:     make([]AgentTraceToolStep, 0, 8),
	}
}

func (r *agentTraceRecorder) recordTool(toolName string, dur time.Duration, ok bool, summary string) {
	if r == nil || len(r.steps) >= 64 {
		return
	}
	hint := ""
	if !ok {
		hint = compactSnippet(summary, 90)
	}
	r.steps = append(r.steps, AgentTraceToolStep{
		Tool:       toolName,
		DurationMs: dur.Milliseconds(),
		OK:         ok,
		ErrorHint:  hint,
	})
}

func (r *agentTraceRecorder) finish(store *Store, outcome string, turns int, guard *agentLoopGuard) {
	if r == nil || store == nil {
		return
	}
	if guard != nil {
		r.loopWarned = guard.warnCount
		r.loopBlocked = guard.blockCount
	}
	tr := AgentTrace{
		ID:               randomID(),
		JobID:            r.jobID,
		Model:            r.model,
		Provider:         r.provider,
		Outcome:          outcome,
		Turns:            turns,
		TotalDurationMs:  time.Since(r.startedAt).Milliseconds(),
		LoopGuardWarned:  r.loopWarned,
		LoopGuardBlocked: r.loopBlocked,
		InjectionFlagged: r.injectionFlagged,
		ToolSteps:        r.steps,
		CreatedAt:        now(),
	}
	_ = store.update(func(st *State) error {
		st.AgentTraces = append(st.AgentTraces, tr)
		if len(st.AgentTraces) > maxStoredAgentTraces {
			st.AgentTraces = append([]AgentTrace(nil), st.AgentTraces[len(st.AgentTraces)-maxStoredAgentTraces:]...)
		}
		return nil
	})
}

func analyzeAgentTraces(traces []AgentTrace) AgentTraceSummary {
	out := AgentTraceSummary{TotalTraces: len(traces)}
	if len(traces) == 0 {
		return out
	}
	type agg struct {
		count     int
		successes int
		totalDur  int64
		lastErr   string
	}
	toolMap := map[string]*agg{}
	var totalTurns int
	var totalDur int64
	var successes int

	for _, t := range traces {
		if t.Outcome == "success" {
			successes++
		}
		totalTurns += t.Turns
		totalDur += t.TotalDurationMs
		out.LoopGuardWarned += t.LoopGuardWarned
		out.LoopGuardBlocked += t.LoopGuardBlocked
		out.InjectionFlagged += t.InjectionFlagged
		for _, s := range t.ToolSteps {
			a, ok := toolMap[s.Tool]
			if !ok {
				a = &agg{}
				toolMap[s.Tool] = a
			}
			a.count++
			a.totalDur += s.DurationMs
			if s.OK {
				a.successes++
			} else if s.ErrorHint != "" {
				a.lastErr = s.ErrorHint
			}
		}
	}
	out.SuccessRate = float64(successes) / float64(len(traces))
	out.AvgTurns = float64(totalTurns) / float64(len(traces))
	out.AvgDurationMs = totalDur / int64(len(traces))

	stats := make([]AgentToolTraceStat, 0, len(toolMap))
	for name, a := range toolMap {
		stats = append(stats, AgentToolTraceStat{
			Tool:          name,
			CallCount:     a.count,
			SuccessCount:  a.successes,
			SuccessRate:   float64(a.successes) / float64(a.count),
			AvgDurationMs: a.totalDur / int64(a.count),
			LastErrorHint: a.lastErr,
		})
	}
	sort.Slice(stats, func(i, j int) bool {
		if stats[i].CallCount != stats[j].CallCount {
			return stats[i].CallCount > stats[j].CallCount
		}
		return stats[i].Tool < stats[j].Tool
	})
	out.Tools = stats
	return out
}

// buildAgentTraceInsights extracts compact, actionable reliability feedback from recent traces
// (OpenJarvis trace-driven feedback loop) so the planner adapts around unreliable tools.
func buildAgentTraceInsights(st *State) *AgentTraceInsights {
	if st == nil || len(st.AgentTraces) < 3 {
		return nil
	}
	recent := st.AgentTraces
	if len(recent) > 50 {
		recent = recent[len(recent)-50:]
	}
	summary := analyzeAgentTraces(recent)
	var notes []string
	for _, ts := range summary.Tools {
		if ts.CallCount >= 3 && ts.SuccessRate < 0.65 {
			note := fmt.Sprintf("최근 %s 성공률 %.0f%% (%d/%d)", ts.Tool, ts.SuccessRate*100, ts.SuccessCount, ts.CallCount)
			if ts.LastErrorHint != "" {
				note += " · 최근 오류: " + ts.LastErrorHint
			}
			notes = append(notes, note)
			if len(notes) >= 4 {
				break
			}
		}
	}
	if len(notes) == 0 {
		return nil
	}
	return &AgentTraceInsights{
		TotalJobs:        summary.TotalTraces,
		OverallSuccess:   summary.SuccessRate,
		ReliabilityNotes: notes,
	}
}

func (a *App) agentTraceSummaryAPI(w http.ResponseWriter, r *http.Request, u User) {
	if !isSuperadmin(u) {
		fail(w, forbidden())
		return
	}
	var summary AgentTraceSummary
	_ = a.store.view(func(st *State) error {
		summary = analyzeAgentTraces(st.AgentTraces)
		return nil
	})
	respond(w, 200, summary)
}
