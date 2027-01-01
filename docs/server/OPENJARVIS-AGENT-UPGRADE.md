# OpenJarvis 오픈소스 분석 및 OnTechChat AI 에이전트 적용 (v1.15.76)

## 1. OpenJarvis (`open-jarvis/OpenJarvis`) 핵심 아키텍처 분석
스탠퍼드 Scaling Intelligence Lab / Hazy Research가 공개한 로컬 우선 개인용 AI 에이전트 프레임워크 **OpenJarvis**(`github.com/open-jarvis/OpenJarvis`)의 실제 소스를 분석해, OnTechChat의 단일 공유 AI + 사용자별 격리 에이전트 구조에 즉시 실질적인 효과가 큰 6가지 핵심 프리미티브를 선별해 순수 Go로 이식했습니다.

| OpenJarvis 원본 모듈 | 핵심 설계 원리 | OnTechChat 적용 결과 (`v1.15.76`) |
|---|---|---|
| `agents/loop_guard.py` | SHA-256 동일 호출 추적 + 슬라이딩 윈도우 핑퐁(`A-B-A-B`, `A-B-C-A-B-C`) 탐지 + **Warn-before-Block** | `server/agent_openjarvis.go` `agentLoopGuard` — 무한 도구 호출을 허용하면서도 1차 경고로 전략 전환을 유도하고, 반복 시 안전 차단 후 결과를 깔끔하게 정리 |
| `security/injection_scanner.py` | 외부 텍스트·메모리의 프롬프트 인젝션(`prompt_override`, `shell_injection`, `exfiltration`, `jailbreak`, `delimiter_injection`) 탐지 및 메모리 격리 | `server/agent_openjarvis.go` `scanPromptInjection()` — 한국어/영문 인젝션 탐지, 장기 기억·스킬 오염 차단, `web.fetch`/`browser.*`/`mcp.call` 결과에 `[보안 경고]` 자동 부착 |
| `memory/service.py` + `tools/memory_manage.py` | 장기 기억 CRUD(`read`/`search`/`add`/`update`/`remove`) + 관련 기억 회상 | `memory.manage` 도구 추가, 사용자별 기억 상한 `20 → 60` 확대, 키워드 관련도 기반 과거 기억 자동 회상(`selectRelevantUserMemories`) |
| `skills/` (`agentskills.io` `SKILL.md`) | YAML 프론트매터 기반 재사용 스킬 + **점진적 공개(Progressive Disclosure)** | `server/agent_skills.go` — `DataDir/agent-skills/users/<userID>/`·`shared/`·작업공간 `.skills/`의 `SKILL.md`를 색인만 프롬프트에 주입하고 `skill.list`/`skill.load`/`skill.save`/`skill.delete`로 필요 시 로드·저장 |
| `traces/collector.py` + `traces/analyzer.py` | 도구별 성공률·지연·루프가드·인젝션 지표를 수집·분석해 에이전트에 피드백 | `server/agent_traces.go` — 비식별 실행 트레이스 200건 링버퍼(`State.AgentTraces`), 실패율 높은 도구에 대한 `trace_insights` 자동 피드백 및 `GET /api/agent/traces/summary` |
| `tools/think.py` | 부작용 없는 중간 추론·계획 정리 스크래치패드 | `agent.think` 도구 추가 — 복잡한 작업 분해 및 오류 복구 전략 정리 |

## 2. OnTechChat 보안·격리 원칙 유지
- **단일 온테크 AI + 사용자별 격리**: `memory.manage`는 현재 대화 사용자의 `AIMemoryNotes`만 접근하며, 개인 스킬(`user`)은 본인만 조회·수정·삭제할 수 있습니다. 공용 스킬(`shared`) 저장·삭제와 실행 트레이스 요약 API(`GET /api/agent/traces/summary`)는 최고관리자(`superadmin`) 전용입니다.
- **프라이버시 보호**: `State.AgentTraces`에는 도구명·소요시간·성공 여부·루프가드/인젝션 건수만 기록하며 사용자 대화 원문이나 민감 인자는 저장하지 않습니다.
- **사용자 삭제 연동**: 최고관리자가 사용자를 삭제하면 해당 사용자의 개인 스킬 폴더(`DataDir/agent-skills/users/<userID>`)도 함께 정리됩니다.
- **간단한 설정 UI 유지**: 별도 복잡한 에이전트 튜닝 UI를 추가하지 않고 모든 개선 사항이 서버 내부에서 자동으로 동작합니다.

## 3. 사용 예시 (AI 채팅에서 바로 사용)
- **재사용 스킬 가르치기**: `"앞으로 주간 보고서는 핵심 성과 / 이슈 / 다음 주 계획 순으로 작성하도록 weekly-report 스킬로 저장해줘"`
- **개인 기억 직접 관리**: `"내가 저장해둔 기억 목록 보여줘"`, `"커피 취향 기억을 라떼로 수정해줘"`, `"오래된 프로젝트 기억 지워줘"`
- **스킬·트레이스 API**:
  - `GET /api/agent/skills`, `DELETE /api/agent/skills/{scope}/{name}`
  - `GET /api/agent/traces/summary` (최고관리자 전용)
