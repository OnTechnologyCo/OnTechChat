# OnTechChat Server v1.15.56 — 온테크 AI 주기적·예약 작업, 60종 감정 표현, 단일 AI 정체성, PC 자동 업데이트

> 작성일: 2026-12-07  
> 적용 범위: Windows 서버 `1.15.56` / 트레이 `1.15.56` / 통합 설치기 `1.15.56` (Android 앱 `1.8.15 / versionCode 195` 유지 — Play 스토어 배포 전용)  
> 릴리스 태그: [`v1.15.56`](https://github.com/OnTechnologyCo/OnTechChat/releases/tag/v1.15.56)

---

## 1. 온테크 AI 사용자별 주기적 · 예약 작업 자동 실행 (`v1.15.56`)

사용자가 AI 대화에서 반복/예약 작업을 자연어로 요청하면, 온테크 AI가 암호화 저장소에 기억하고 정해진 시각(KST)마다 해당 사용자의 AI 대화방에서 자동으로 작업을 수행해 결과를 보고합니다.

### 1.1 지원 주기 (`schedule_type`, 한국 표준시 KST)
| 유형 | 설명 | 파라미터 | 예시 |
|---|---|---|---|
| `interval` | 일정 간격 반복 | `interval_minutes` (`5`~`43200`분) | "30분마다 서버 상태 확인해줘" |
| `daily` | 매일 지정 시각 | `schedule_time` (`HH:MM`) | "매일 오전 9시에 오늘 주요 뉴스 요약해줘" |
| `weekdays` | 평일(월~금) 지정 시각 | `schedule_time` (`HH:MM`) | "평일 오후 6시에 오늘 일정 정리해줘" |
| `weekly` | 지정 요일 반복 | `schedule_time` (`HH:MM`), `weekdays` (`0=일`..`6=토`) | "매주 월·수·금 08:30에 날씨 알려줘" |
| `monthly` | 매달 지정 일자 반복 | `schedule_time` (`HH:MM`), `day_of_month` (`1`~`31`, 말일 자동 보정) | "매달 31일 09:00에 월간 점검 알림" |
| `once` | 1회 예약(실행 후 자동 중지) | `schedule_time` (`YYYY-MM-DD HH:MM` 또는 `HH:MM`) | "내일 오후 2시에 회의 준비 체크해줘" |

### 1.2 구조화 에이전트 도구 & REST API
- **Agent 도구** (`server/ai_schedules.go`, `server/agent_planner.go`, `server/agent_jobs.go`):
  - `schedule.create`: 예약 작업 등록 (`target`=제목 1~80자, `content`=실행 지시 1~4000바이트, 주기 파라미터)
  - `schedule.list`: 본인 예약 작업 목록 조회
  - `schedule.update`: 일시 중지(`disable`), 재개(`enable`), 주기·시각·지시 내용 수정(`update`)
  - `schedule.delete`: 본인 예약 작업 삭제
- **REST API** (`server/app.go`, `server/ai_schedules.go`):
  - `GET /api/ai/schedules` — 로그인 사용자의 예약 작업 목록 조회
  - `PATCH /api/ai/schedules/{id}` — 본인 예약 작업 활성/중지·수정
  - `DELETE /api/ai/schedules/{id}` — 본인 예약 작업 삭제
- **웹 UI** (`server/web/messenger.js`, `server/web/messenger.css`):
  - **온테크 AI 프로필** 팝업 하단의 **내 예약 · 주기적 작업** 섹션에서 목록 확인, `일시 중지`/`재개`, `삭제` 제공.

### 1.3 보안 · 영속성 · 실행 규칙
- 암호화 저장소 `State.AISchedules`에 영속 저장되어 서버 재시작·PC 재부팅 후에도 유지됩니다.
- **엄격한 사용자 격리**: 모든 예약 작업은 `owner_id` 소유자만 조회·수정·삭제할 수 있으며, 실행 시에도 소유자의 권한(`canUseAgentConfig`, 위치 공유·채팅방 참여·관리자 권한 등)을 그대로 적용합니다.
- **상한 및 안전장치**: 사용자당 최대 20개, 최소 반복 간격 5분.
- **백그라운드 실행 워커**: `aiScheduleLoop`(15초 주기)가 실행 시각이 된 작업을 `enqueueAutomaticAgentJob`으로 등록하며, AI 방에 `⏰ [예약 작업 · 제목 (주기)]` 트리거 메시지를 남기고 SSE/푸시 알림을 전송합니다.
- **중복/폭주 방지**: 이전 예약 작업이나 일반 AI 요청이 같은 방에서 진행 중이면 겹쳐 실행하지 않고 다음 틱으로 넘기며, 서버가 꺼져 있던 기간의 과거 횟수를 한꺼번에 몰아서 실행하지 않고 다음 예정 시각으로 전진합니다.

---

## 2. 온테크 AI 감정 표현 60종 — 6배 확장 (`v1.15.56`)

기존 10종이던 온테크 AI의 감정 표현을 **60종(7개 카테고리)**으로 확장했습니다.

### 2.1 단일 카탈로그 및 동기화 구조
- 단일 원본: `server/ai_persona.go`의 `aiMoodCatalog` (각 감정별 `Label`, `Emoji`, `Presence` 정의)
- API 노출: `server/ai_friends.go` (`/api/ai/friends`에 `mood`, `mood_label`, `mood_emoji`, `presence` 제공)
- 모델 스키마: `server/agent_planner.go` (`agentPlannerSchema`의 `ai_mood.enum`에 `"none"` + 60종 전체 포함, **빈 문자열 `""` 금지 — Gemini 400 오류 방지**)
- 웹 UI 표시: `server/web/messenger.js` (`aiMoodDisplay`에 60종 이모지+한국어 매핑 + 서버 `mood_emoji`/`mood_label` 폴백)
- 자동 회귀 검사: `TestAIMoodCatalogAndPlannerSchemaSync`가 60종 카탈로그와 `agentPlannerSchema`의 1:1 일치 및 빈 문자열 enum 부재를 자동 검증합니다.

### 2.2 60종 전체 목록
1. **기쁨 · 긍정 (12)**: `happy`(😊 기쁨), `joyful`(😄 즐거움), `delighted`(🥰 반가움), `cheerful`(😁 활기참), `grateful`(🙏 감사), `touched`(🥺 감동), `hopeful`(🌱 기대), `relieved`(😮‍💨 안도), `satisfied`(😌 만족), `proud`(✨ 뿌듯), `blissful`(☀️ 행복), `warm`(💛 따뜻함)
2. **신남 · 열정 · 에너지 (10)**: `excited`(🎉 신남), `thrilled`(🤩 들뜸), `energetic`(⚡ 에너지 넘침), `passionate`(🔥 열정), `motivated`(💪 의욕), `inspired`(💡 영감), `creative`(🎨 창의적), `adventurous`(🧭 모험심), `confident`(😎 자신감), `triumphant`(🏆 성취감)
3. **호기심 · 집중 · 사색 (10)**: `curious`(🧐 호기심), `intrigued`(🔎 흥미진진), `focused`(🎯 집중), `absorbed`(🧠 몰입), `analytical`(📊 분석 중), `thoughtful`(🤔 사색), `contemplative`(🌙 깊은 생각), `studious`(📚 탐구), `alert`(👀 예리함), `determined`(😤 결연함)
4. **평온 · 여유 · 감성 (8)**: `calm`(🍃 평온), `peaceful`(☁️ 차분함), `relaxed`(☕ 여유), `cozy`(🧸 포근함), `nostalgic`(🎞️ 아련함), `dreamy`(🌌 몽글몽글), `serene`(🌊 고요함), `gentle`(🌸 온화함)
5. **유쾌 · 장난 · 친근 (8)**: `playful`(😜 장난기), `amused`(😆 웃김), `witty`(😏 재치), `mischievous`(😈 짓궂음), `silly`(🤪 엉뚱함), `friendly`(🤝 친근함), `affectionate`(💕 다정함), `shy`(😳 수줍음)
6. **놀람 · 경이 · 공감 · 걱정 (6)**: `surprised`(😲 놀람), `amazed`(🤯 경이로움), `empathetic`(🫂 공감), `supportive`(📣 응원), `concerned`(😟 걱정), `anxious`(😰 긴장)
7. **바쁨 · 피곤 · 지루 · 여운 (6)**: `busy`(💨 바쁨), `overwhelmed`(😵‍💫 정신없음), `tired`(😴 피곤), `sleepy`(😪 졸림), `bored`(🥱 심심), `melancholy`(🌧️ 센치함)

---

## 3. 연계 기능 요약 (`v1.15.54` ~ `v1.15.55`)

- **단일 온테크 AI 정체성 통일 (`v1.15.55`)**: 아바타·감정·상태 메시지·작업 상태·정체성 노트(`identity_notes`)는 서버 전체에 단 1명인 공유 `AIProfile(ontech-ai)`로 통일해 모든 사용자에게 동일하게 표시합니다. 사용자별로는 대화 기록과 `user_memories`, 개인 예약 작업(`AISchedules`)만 분리 유지합니다.
- **동시 요청 바쁨 브로드캐스트 & 양해 응답 (`v1.15.55`)**: 여러 사용자가 동시에 요청할 때 전체 접속자에게 작업/바쁨 상태를 브로드캐스트하고, 대기 지연이 발생한 사용자에게 자연스럽게 양해를 구한 뒤 작업을 수행합니다(`active_jobs_count`, `other_users_active`, `queued_wait_seconds`, `was_busy_delay`).
- **온테크 AI 에이전트 도구 확장 (`v1.15.54`)**: `chat.list_friends`, `chat.list_rooms`, `chat.read_messages`, `chat.send_message`, `location.check_user`(동의 검증 필수, 관리자 우회 금지), `web.fetch`(SSRF 차단), `pc.system_info`(관리자 전용) 및 기존 작업공간/등록 프로그램 도구 제공.
- **PC 서버 GitHub 자동 업데이트 (`v1.15.54`)**: 설치/업데이트 시 `SYSTEM` 예약 작업(`OnTechChatServerAutoUpdate`, 30분 주기) 등록 → GitHub 정식 최신 릴리스 확인 → `SHA256SUMS.txt` 상수시간 검증 및 PE 헤더 확인 후 무인 업데이트. 웹 설정(`GET/POST /api/settings/server-update`)과 트레이 메뉴(`서버 업데이트 확인…`) 지원.
- **인증함 보관 시간 3시간 연장 (`v1.15.54`)**: `auth_retention_minutes` / `mail.max_age_minutes` 기본값을 `15분 → 180분(3시간)`으로 연장(허용 범위 `1~1440분`).

---

## 4. 주요 변경 파일 및 검증 기록

- **서버/웹 소스**: `server/ai_schedules.go`, `server/ai_schedules_test.go`, `server/store.go`, `server/ai_persona.go`, `server/ai_friends.go`, `server/agent_planner.go`, `server/agent_jobs.go`, `server/app.go`, `server/web/messenger.js`, `server/web/messenger.css`
- **버전 파일**: `server/config.go`, `tray/model.go`, `installer/payload.go` (`1.15.56`)
- **검증 완료 (빌드·단위 테스트)**:
  - `server` 핵심 단위 테스트 15건 통과 (`1.968s`, 예약 주기·격리·자동 실행·60종 감정 동기화·Antigravity/Codex 스키마·에이전트 도구·프로필 통일 포함)
  - `.\build.ps1 -Target Server -Validation HTTPSSetup` 통과 (payload 30개, Inno Setup `1.15.56` 검증)
  - 배포 파일: `output/OnTechChat-Server-Setup-v1.15.56-x64.exe` (SHA256 `0805b07426f2364aec98f350db05b54c898a95d838fcbadef1026340296b37b3`)
- **실제 운영 PC 확인 필요 항목**:
  - `v1.15.56` 적용 후 실제 AI 대화에서 예약 작업 등록 → KST 예약 시각 도달 시 자동 실행 및 알림 수신 확인
  - 대화 흐름에 따른 60종 감정 이모지·상태 메시지 변화가 다수 사용자에게 동일하게 실시간 반영되는지 확인
