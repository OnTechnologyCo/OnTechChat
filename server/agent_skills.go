package server

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// OpenJarvis / agentskills.io-compatible SKILL.md reusable skill system with progressive disclosure.
// - Personal skills: DataDir/agent-skills/users/<userID>/<slug>/SKILL.md (per-user private)
// - Shared skills:   DataDir/agent-skills/shared/<slug>/SKILL.md (superadmin-managed, readable by all)
// - Workspace skills: <workspace>/.skills/<slug>/SKILL.md (read-only discovery per user workspace)

const (
	maxAgentSkillBytes    = 32 << 10 // 32 KiB per SKILL.md
	maxSkillsPerScope     = 64
	maxPlannerSkillIndex  = 24
)

var agentSkillSlugRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{1,47}$`)

type AgentSkillSummary struct {
	Name        string   `json:"name"`
	Scope       string   `json:"scope"` // "user" | "shared" | "workspace"
	Description string   `json:"description,omitempty"`
	Tags        []string `json:"tags,omitempty"`
}

type parsedAgentSkill struct {
	Summary AgentSkillSummary
	Body    string
	Raw     string
	Path    string
}

func normalizeSkillSlug(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	s = strings.ReplaceAll(s, " ", "-")
	s = strings.ReplaceAll(s, "/", "-")
	s = strings.ReplaceAll(s, "\\", "-")
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		}
	}
	return strings.Trim(b.String(), "-_")
}

func parseSkillMarkdown(slug, scope, filePath string, raw []byte) parsedAgentSkill {
	text := strings.ReplaceAll(string(raw), "\r\n", "\n")
	name := slug
	desc := ""
	var tags []string
	body := strings.TrimSpace(text)

	if strings.HasPrefix(text, "---\n") {
		if end := strings.Index(text[4:], "\n---"); end >= 0 {
			fm := text[4 : 4+end]
			body = strings.TrimSpace(text[4+end+4:])
			for _, line := range strings.Split(fm, "\n") {
				line = strings.TrimSpace(line)
				if line == "" || strings.HasPrefix(line, "#") {
					continue
				}
				colon := strings.IndexByte(line, ':')
				if colon <= 0 {
					continue
				}
				k := strings.ToLower(strings.TrimSpace(line[:colon]))
				v := strings.TrimSpace(line[colon+1:])
				v = strings.Trim(v, `"'`)
				switch k {
				case "name":
					if v != "" && len([]rune(v)) <= 64 {
						name = v
					}
				case "description":
					if v != "" {
						desc = compactSnippet(v, 140)
					}
				case "tags":
					v = strings.Trim(v, "[]")
					for _, part := range strings.Split(v, ",") {
						t := strings.Trim(strings.TrimSpace(part), `"'`)
						if t != "" && len(tags) < 8 {
							tags = append(tags, t)
						}
					}
				}
			}
		}
	}
	if desc == "" && body != "" {
		for _, line := range strings.Split(body, "\n") {
			line = strings.TrimSpace(strings.TrimLeft(line, "#*- "))
			if line != "" {
				desc = compactSnippet(line, 140)
				break
			}
		}
	}
	return parsedAgentSkill{
		Summary: AgentSkillSummary{
			Name:        name,
			Scope:       scope,
			Description: desc,
			Tags:        tags,
		},
		Body: body,
		Raw:  strings.TrimSpace(text),
		Path: filePath,
	}
}

func (a *App) agentSkillsDir(scope, userID string) (string, error) {
	base := filepath.Join(a.cfg.DataDir, "agent-skills")
	switch scope {
	case "shared":
		return filepath.Join(base, "shared"), nil
	case "user":
		if strings.TrimSpace(userID) == "" || strings.ContainsAny(userID, `/\..`) {
			return "", bad("사용자 식별자가 올바르지 않습니다.")
		}
		return filepath.Join(base, "users", userID), nil
	default:
		return "", bad("스킬 범위는 user 또는 shared만 허용됩니다.")
	}
}

func scanSkillsInDir(dir, scope string) []parsedAgentSkill {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	out := make([]parsedAgentSkill, 0, len(entries))
	for _, ent := range entries {
		if !ent.IsDir() {
			continue
		}
		slug := ent.Name()
		if !agentSkillSlugRe.MatchString(slug) {
			continue
		}
		p := filepath.Join(dir, slug, "SKILL.md")
		info, err := os.Stat(p)
		if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > maxAgentSkillBytes {
			continue
		}
		raw, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		out = append(out, parseSkillMarkdown(slug, scope, p, raw))
		if len(out) >= maxSkillsPerScope {
			break
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Summary.Name < out[j].Summary.Name })
	return out
}

func (a *App) discoverAgentSkills(userID, workspaceRoot string) []parsedAgentSkill {
	var all []parsedAgentSkill
	seen := map[string]bool{}
	add := func(list []parsedAgentSkill) {
		for _, sk := range list {
			key := strings.ToLower(sk.Summary.Scope + ":" + sk.Summary.Name)
			if seen[key] {
				continue
			}
			seen[key] = true
			all = append(all, sk)
		}
	}
	if uDir, err := a.agentSkillsDir("user", userID); err == nil {
		add(scanSkillsInDir(uDir, "user"))
	}
	if workspaceRoot != "" {
		add(scanSkillsInDir(filepath.Join(workspaceRoot, ".skills"), "workspace"))
	}
	if sDir, err := a.agentSkillsDir("shared", ""); err == nil {
		add(scanSkillsInDir(sDir, "shared"))
	}
	return all
}

// buildPlannerSkillIndex implements OpenJarvis progressive disclosure:
// injects only compact metadata (name, scope, description, tags) ranked by relevance to requestText.
func (a *App) buildPlannerSkillIndex(userID, workspaceRoot, requestText string) []AgentSkillSummary {
	all := a.discoverAgentSkills(userID, workspaceRoot)
	if len(all) == 0 {
		return nil
	}
	tokens := extractSearchTokens(requestText)
	type ranked struct {
		sk    AgentSkillSummary
		score int
	}
	list := make([]ranked, 0, len(all))
	for _, p := range all {
		sc := 0
		hay := strings.ToLower(p.Summary.Name + " " + p.Summary.Description + " " + strings.Join(p.Summary.Tags, " "))
		for _, tok := range tokens {
			if strings.Contains(hay, tok) {
				sc += 2
			}
		}
		if p.Summary.Scope == "user" {
			sc++
		}
		list = append(list, ranked{sk: p.Summary, score: sc})
	}
	sort.SliceStable(list, func(i, j int) bool {
		if list[i].score != list[j].score {
			return list[i].score > list[j].score
		}
		return list[i].sk.Name < list[j].sk.Name
	})
	limit := len(list)
	if limit > maxPlannerSkillIndex {
		limit = maxPlannerSkillIndex
	}
	out := make([]AgentSkillSummary, 0, limit)
	for i := 0; i < limit; i++ {
		out = append(out, list[i].sk)
	}
	return out
}

func (a *App) removeUserAgentSkillsDir(userID string) {
	if uDir, err := a.agentSkillsDir("user", userID); err == nil {
		_ = os.RemoveAll(uDir)
	}
}

func (a *App) findAgentSkill(userID, workspaceRoot, query, preferredScope string) (parsedAgentSkill, bool) {
	all := a.discoverAgentSkills(userID, workspaceRoot)
	q := strings.ToLower(strings.TrimSpace(query))
	qSlug := normalizeSkillSlug(query)
	scope := strings.ToLower(strings.TrimSpace(preferredScope))
	// Exact match first (preferring requested scope, else user > workspace > shared).
	for _, sk := range all {
		if scope != "" && sk.Summary.Scope != scope {
			continue
		}
		slug := strings.ToLower(filepath.Base(filepath.Dir(sk.Path)))
		if strings.ToLower(sk.Summary.Name) == q || (qSlug != "" && slug == qSlug) {
			return sk, true
		}
	}
	// Substring fallback if unique or best match.
	for _, sk := range all {
		if scope != "" && sk.Summary.Scope != scope {
			continue
		}
		if q != "" && (strings.Contains(strings.ToLower(sk.Summary.Name), q) || strings.Contains(strings.ToLower(sk.Summary.Description), q)) {
			return sk, true
		}
	}
	return parsedAgentSkill{}, false
}

func formatSkillMarkdown(slug, content string) string {
	trimmed := strings.TrimSpace(content)
	if strings.HasPrefix(trimmed, "---\n") || strings.HasPrefix(trimmed, "---\r\n") {
		return trimmed + "\n"
	}
	desc := slug
	for _, line := range strings.Split(strings.ReplaceAll(trimmed, "\r\n", "\n"), "\n") {
		clean := strings.TrimSpace(strings.TrimLeft(line, "#*- "))
		if clean != "" {
			desc = compactSnippet(clean, 120)
			break
		}
	}
	return fmt.Sprintf("---\nname: %s\ndescription: %q\n---\n\n%s\n", slug, desc, trimmed)
}

func (m *agentJobManager) toolSkillList(q AgentJob, workspaceRoot string, call AgentToolCall) AgentToolResult {
	res := AgentToolResult{ID: call.ID, Name: call.Name}
	all := m.app.discoverAgentSkills(q.OwnerID, workspaceRoot)
	query := strings.ToLower(strings.TrimSpace(call.Target))
	var lines []string
	for _, sk := range all {
		if query != "" {
			hay := strings.ToLower(sk.Summary.Name + " " + sk.Summary.Description + " " + strings.Join(sk.Summary.Tags, " "))
			if !strings.Contains(hay, query) {
				continue
			}
		}
		tagStr := ""
		if len(sk.Summary.Tags) > 0 {
			tagStr = " [" + strings.Join(sk.Summary.Tags, ", ") + "]"
		}
		lines = append(lines, fmt.Sprintf("- %s (%s)%s: %s", sk.Summary.Name, sk.Summary.Scope, tagStr, sk.Summary.Description))
	}
	res.OK = true
	res.Summary = fmt.Sprintf("사용 가능한 스킬 %d개 조회", len(lines))
	if len(lines) == 0 {
		res.Output = "(등록된 스킬이 없습니다. 반복 작업 절차를 skill.save로 저장해 재사용할 수 있습니다.)"
	} else {
		res.Output = strings.Join(lines, "\n")
	}
	return res
}

func (m *agentJobManager) toolSkillLoad(q AgentJob, workspaceRoot string, call AgentToolCall) AgentToolResult {
	res := AgentToolResult{ID: call.ID, Name: call.Name}
	sk, ok := m.app.findAgentSkill(q.OwnerID, workspaceRoot, call.Target, call.Action)
	if !ok {
		res.Summary = fmt.Sprintf("스킬 '%s'을(를) 찾지 못했습니다.", compactSnippet(call.Target, 48))
		return res
	}
	res.OK = true
	res.Summary = fmt.Sprintf("스킬 '%s' (%s) 로드 완료", sk.Summary.Name, sk.Summary.Scope)
	res.Output = fmt.Sprintf("# Skill: %s (scope: %s)\n%s", sk.Summary.Name, sk.Summary.Scope, limitAgentOutput(sk.Raw, 16<<10))
	return res
}

func (m *agentJobManager) toolSkillSave(q AgentJob, call AgentToolCall) AgentToolResult {
	res := AgentToolResult{ID: call.ID, Name: call.Name}
	slug := normalizeSkillSlug(call.Target)
	if !agentSkillSlugRe.MatchString(slug) {
		res.Summary = "스킬 이름(target)은 영문 소문자·숫자·-_ 2~48자로 지정하세요(예: weekly-report)."
		return res
	}
	scope := strings.ToLower(strings.TrimSpace(call.Action))
	if scope == "" {
		scope = "user"
	}
	if scope != "user" && scope != "shared" {
		res.Summary = "스킬 범위(action)는 user(개인) 또는 shared(공용·최고관리자 전용)만 허용됩니다."
		return res
	}
	if scope == "shared" {
		isSuper := false
		_ = m.app.store.view(func(st *State) error {
			if u, ok := st.Users[q.OwnerID]; ok && isSuperadmin(u) && !u.Disabled {
				isSuper = true
			}
			return nil
		})
		if !isSuper {
			res.Summary = "공용(shared) 스킬 저장은 최고관리자만 가능합니다. 개인(user) 범위로 저장하세요."
			return res
		}
	}
	body := strings.TrimSpace(call.Content)
	if body == "" {
		res.Summary = "저장할 스킬 내용(content)이 비어 있습니다."
		return res
	}
	if len(body) > maxAgentSkillBytes {
		res.Summary = "스킬 내용은 32KB 이하로 작성하세요."
		return res
	}
	if scan := scanPromptInjection(body); scan.Highest >= threatHigh {
		res.Summary = "보안 정책상 프롬프트 인젝션·명령 주입 패턴이 포함된 스킬은 저장할 수 없습니다."
		return res
	}
	if containsSensitiveMemoryToken(body) {
		res.Summary = "비밀번호·API 키·토큰 같은 민감 정보는 스킬에 저장할 수 없습니다."
		return res
	}
	baseDir, err := m.app.agentSkillsDir(scope, q.OwnerID)
	if err != nil {
		res.Summary = publicAgentError(err)
		return res
	}
	existing := scanSkillsInDir(baseDir, scope)
	targetDir := filepath.Join(baseDir, slug)
	targetFile := filepath.Join(targetDir, "SKILL.md")
	if _, statErr := os.Stat(targetFile); os.IsNotExist(statErr) && len(existing) >= maxSkillsPerScope {
		res.Summary = fmt.Sprintf("%s 스킬은 최대 %d개까지 저장할 수 있습니다.", scope, maxSkillsPerScope)
		return res
	}
	if err := os.MkdirAll(targetDir, 0700); err != nil {
		res.Summary = "스킬 폴더를 만들지 못했습니다."
		return res
	}
	formatted := formatSkillMarkdown(slug, body)
	if err := os.WriteFile(targetFile, []byte(formatted), 0600); err != nil {
		res.Summary = "스킬 파일을 저장하지 못했습니다."
		return res
	}
	_ = m.app.store.update(func(st *State) error {
		appendAudit(st, AuditEvent{
			ActorID: q.OwnerID, Action: "agent.skill.save",
			ResourceType: "skill", ResourceID: scope + "/" + slug, Result: "allowed",
		})
		return nil
	})
	res.OK = true
	res.Summary = fmt.Sprintf("스킬 '%s' (%s) 저장 완료", slug, scope)
	res.Output = fmt.Sprintf("저장됨: %s (%s)\n다음부터 유사한 요청 시 자동으로 목록에 표시되며 skill.load로 불러와 실행합니다.", slug, scope)
	return res
}

func (m *agentJobManager) toolSkillDelete(q AgentJob, call AgentToolCall) AgentToolResult {
	res := AgentToolResult{ID: call.ID, Name: call.Name}
	slug := normalizeSkillSlug(call.Target)
	if !agentSkillSlugRe.MatchString(slug) {
		res.Summary = "삭제할 스킬 이름(target)을 올바르게 지정하세요."
		return res
	}
	scope := strings.ToLower(strings.TrimSpace(call.Action))
	if scope == "" {
		scope = "user"
	}
	if scope != "user" && scope != "shared" {
		res.Summary = "스킬 삭제 범위(action)는 user 또는 shared만 허용됩니다."
		return res
	}
	if scope == "shared" {
		isSuper := false
		_ = m.app.store.view(func(st *State) error {
			if u, ok := st.Users[q.OwnerID]; ok && isSuperadmin(u) && !u.Disabled {
				isSuper = true
			}
			return nil
		})
		if !isSuper {
			res.Summary = "공용(shared) 스킬 삭제는 최고관리자만 가능합니다."
			return res
		}
	}
	baseDir, err := m.app.agentSkillsDir(scope, q.OwnerID)
	if err != nil {
		res.Summary = publicAgentError(err)
		return res
	}
	targetDir := filepath.Join(baseDir, slug)
	if _, err := os.Stat(filepath.Join(targetDir, "SKILL.md")); err != nil {
		res.Summary = fmt.Sprintf("스킬 '%s' (%s)을(를) 찾지 못했습니다.", slug, scope)
		return res
	}
	if err := os.RemoveAll(targetDir); err != nil {
		res.Summary = "스킬을 삭제하지 못했습니다."
		return res
	}
	_ = m.app.store.update(func(st *State) error {
		appendAudit(st, AuditEvent{
			ActorID: q.OwnerID, Action: "agent.skill.delete",
			ResourceType: "skill", ResourceID: scope + "/" + slug, Result: "allowed",
		})
		return nil
	})
	res.OK = true
	res.Summary = fmt.Sprintf("스킬 '%s' (%s) 삭제 완료", slug, scope)
	res.Output = "삭제됨: " + slug
	return res
}

// HTTP read/delete endpoints for inspecting user/shared skills.
func (a *App) listAgentSkillsAPI(w http.ResponseWriter, r *http.Request, u User) {
	all := a.discoverAgentSkills(u.ID, "")
	out := make([]AgentSkillSummary, 0, len(all))
	for _, sk := range all {
		out = append(out, sk.Summary)
	}
	respond(w, 200, map[string]any{"skills": out})
}

func (a *App) deleteAgentSkillAPI(w http.ResponseWriter, r *http.Request, u User) {
	scope := strings.ToLower(strings.TrimSpace(r.PathValue("scope")))
	slug := normalizeSkillSlug(r.PathValue("name"))
	if (scope != "user" && scope != "shared") || !agentSkillSlugRe.MatchString(slug) {
		fail(w, bad("올바른 스킬 범위 또는 이름이 아닙니다."))
		return
	}
	if scope == "shared" && !isSuperadmin(u) {
		fail(w, forbidden())
		return
	}
	baseDir, err := a.agentSkillsDir(scope, u.ID)
	if err != nil {
		fail(w, err)
		return
	}
	targetDir := filepath.Join(baseDir, slug)
	if _, err := os.Stat(filepath.Join(targetDir, "SKILL.md")); err != nil {
		fail(w, notfound())
		return
	}
	if err := os.RemoveAll(targetDir); err != nil {
		fail(w, err)
		return
	}
	_ = a.store.update(func(st *State) error {
		appendAudit(st, AuditEvent{
			ActorID: u.ID, Action: "agent.skill.delete",
			ResourceType: "skill", ResourceID: scope + "/" + slug, Result: "allowed",
		})
		return nil
	})
	respond(w, 200, map[string]any{"ok": true})
}
