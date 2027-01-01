# 완료 — 2027-01-01 OpenJarvis 오픈소스 분석 기반 AI 에이전트 6대 기능 고도화 (v1.15.76)

- 공식 루트: `D:\OnMakeSrc\OnTechChat`. 서버 `1.15.76` / 트레이 `1.15.76` / Android `1.8.15` (`versionCode 195`, APK 변경 없음).
- **참고 오픈소스**: `open-jarvis/OpenJarvis` (Stanford Scaling Intelligence Lab / Hazy Research)의 실제 소스(`agents/loop_guard.py`, `security/injection_scanner.py`, `memory/service.py`, `tools/memory_manage.py`, `skills/`, `traces/analyzer.py`, `tools/think.py`) 분석 후 OnTechChat 단일 공유 AI·사용자별 격리 아키텍처에 맞게 순수 Go로 이식. 상세: `docs/server/OPENJARVIS-AGENT-UPGRADE.md`.
- **변경 내용** (`server/agent_openjarvis.go`, `server/agent_skills.go`, `server/agent_traces.go`, `server/agent_openjarvis_test.go`, `server/agent_planner.go`, `server/agent_jobs.go`, `server/ai_persona.go`, `server/store.go`, `server/authorization.go`, `server/auth.go`, `server/app.go`, `server/web/help.js`, `server/web/index.html`):
  - **LoopGuard (`agentLoopGuard`)**: SHA-256 동일 도구 호출 추적(최대 3회) + 핑퐁 순환(`A-B-A-B` / `A-B-C-A-B-C`) 탐지 + **Warn-before-Block**으로 무한 루프를 안전 차단하되 1차 경고로 전략 전환을 유도.
  - **프롬프트 인젝션 스캐너 (`scanPromptInjection`)**: 영문·한국어 지시 무시·셸/코드 주입·데이터 유출·탈옥·구분자 주입을 탐지해 장기 기억·스킬 오염을 원천 차단하고, `web.fetch`/`browser.open`/`browser.read`/`mcp.call` 외부 데이터에 `[보안 경고]` 자동 부착.
  - **구조화 개인 기억 관리 (`memory.manage`) 및 관련도 회상**: `read`/`search`/`add`/`update`/`remove` 도구 추가, 사용자별 기억 상한 `20 → 60` 확대, 키워드 관련도 기반 과거 기억 자동 회상(`selectRelevantUserMemories`, 사용자별 완전 격리).
  - **재사용 스킬 엔진 (`SKILL.md` · `skill.list`/`load`/`save`/`delete`)**: `DataDir/agent-skills/users/<userID>/`·`shared/`(최고관리자 전용)·작업공간 `.skills/`에서 YAML 프론트매터 스킬을 점진적 공개(Progressive Disclosure) 색인으로 주입하고 요청 시 로드·저장. 사용자 삭제 시 개인 스킬 폴더도 자동 정리. API `GET /api/agent/skills`, `DELETE /api/agent/skills/{scope}/{name}` 추가.
  - **실행 트레이스 수집·분석 피드백 루프 (`AgentTraces`)**: 비식별 도구 성공률·지연·루프가드·인젝션 200건 링버퍼 저장, 최근 실패율 높은 도구에 대한 `trace_insights` 자동 피드백 및 최고관리자용 `GET /api/agent/traces/summary` 제공.
  - **구조화 추론 메모 (`agent.think`)**: 부작용 없는 다단계 계획·오류 복구 스크래치패드 도구 추가.
- **검증 및 배포 파일** (실제 운영 서버 `v1.15.76` 업데이트 후 AI 채팅에서 스킬 저장/로드·개인 기억 수정/삭제·장시간 작업 루프가드 동작 확인 필요):
  - `node --check server/web/help.js`, `go test . -run "TestOpenJarvis|TestAgentAutoWorkspace|TestDeleteUser" -v` (9/9 통과, `4.438s`), `build.ps1 -Target Server -Validation HTTPSSetup` 통과 (payload 32개, Inno Setup `1.15.76` 검증).
  - `output/OnTechChat-Server-Setup-v1.15.76-x64.exe`: SHA256 `b1ee2bb7bb566a58ab4ee2bee9b93192e974b03554a8cb92e69e3b8fe5fee878`.

# 완료 — 2026-12-22 최고관리자 사용자 삭제 기능 추가 (`DELETE /api/users/{id}`) (v1.15.75)

- 공식 루트: `D:\OnMakeSrc\OnTechChat`. 서버 `1.15.75` / 트레이 `1.15.75` / Android `1.8.15` (`versionCode 195`, APK 변경 없음).
- **변경 내용** (`server/auth.go`, `server/app.go`, `server/chat.go`, `server/messenger.go`, `server/auth_delete_test.go`, `server/web/app.js`, `server/web/settings.js`, `server/web/style.css`, `server/web/index.html`):
  - **최고관리자 전용 사용자 영구 삭제 API (`DELETE /api/users/{id}`)**: 최고관리자(`superadmin`) 비밀번호 재확인 필수, 본인 계정 및 마지막 활성 최고관리자 삭제 차단, 일반/위임 관리자 접근 차단, `user.delete` 감사 로그 기록.
  - **연관 개인 데이터 및 파일 완전 정리**: 대상 사용자의 세션·등록 기기·개인 인증함(`auth`)·개인 AI 대화방(`ai`)과 첨부파일(`DataDir/files`)·프로필 미디어(`DataDir/avatars`)·AI 요청/예약 작업/에이전트 작업·프로젝트·권한(`AccessGrants`)·위치 기록/요청·타 사용자 즐겨찾기/핀을 일괄 정리하고 실행 중인 AI/에이전트 작업을 즉시 취소.
  - **공유 대화 안전 보존**: 1:1(`direct`) 및 그룹(`chat`) 대화방의 기존 기록은 남은 참여자 화면에 유지(그룹 방장이 삭제된 경우 남은 참여자에게 자동 승계, 참여자 0명인 방은 정리). 삭제된 상대방/발신자는 `삭제된 사용자` / `(삭제됨)`으로 표시하고 `can_send=false` 및 읽지 않음 카운트(`unread_count`) 제외 처리.
  - **사용자 관리 UI (`showAdminV113`, `showDeleteUser`)**: 최고관리자 화면 각 사용자 행에 **「삭제」** 버튼과 영구 삭제 범위 안내·비밀번호 재입력·확인 창 추가. 서버 설정 내 「사용자 관리 · 추가」 버튼도 최신 관리 화면(`showAdminV113`)으로 통일.
- **검증 및 배포 파일** (운영 서버 `v1.15.75` 업데이트 후 실제 사용자 관리 화면에서 테스트 계정 삭제·로그인 차단·공유 대화 표시 확인 필요):
  - `node --check server/web/app.js`·`settings.js`, `go test . -run "TestDeleteUser" -v` (`TestDeleteUserAuthorizationCascadeAndProtection`, `2.600s`), `build.ps1 -Target Server -Validation HTTPSSetup` 통과 (payload 31개, Inno Setup `1.15.75` 검증).
  - `output/OnTechChat-Server-Setup-v1.15.75-x64.exe`: SHA256 `5553f65eebf1978f342f116e1dd1bf2e8d916eb53a8527e7bbefe53fd7edd0d2`.

# 완료 — 2026-12-12 MCP OAuth 동적 등록 `Supported callback required` 해결 (스마트 HTTPS·로컬 콜백 자동 폴백·수동 완료 API) (v1.15.74)

- 공식 루트: `D:\OnMakeSrc\OnTechChat`. 서버 `1.15.74` / 트레이 `1.15.74` / Android `1.8.15` (`versionCode 195`, APK 변경 없음).
- **원인**: 원격 MCP OAuth 서버에 RFC 7591 동적 클라이언트 등록을 요청할 때, ① `http://` 비로컬 IP·프록시 환경에서 `X-Forwarded-Proto`/`AutoHTTPS.Domain`/`PublicURL`이 우선 반영되지 않거나 ② 원격 MCP 서비스가 보안상 사용자 도메인/IP 콜백을 거부하고 `http://localhost:<port>/callback`·`http://127.0.0.1:<port>/callback`(RFC 8252)만 허용해 `HTTP 400 {"error":"invalid_client_metadata","error_description":"Supported callback required"}`가 발생.
- **변경 내용** (`server/mcp_oauth.go`, `server/mcp.go`, `server/app.go`, `server/mcp_test.go`, `server/web/settings.js`, `server/web/messenger.css`, `server/web/index.html`):
  - **스마트 HTTPS 콜백 선택 (`mcpOAuthRedirectURI`)**: `X-Forwarded-Proto: https`, `AutoHTTPS.Domain`, `PublicURL` HTTPS 도메인을 우선 사용해 불필요한 일반 `http://` IP 콜백 전송을 차단.
  - **RFC 8252 로컬 콜백 자동 폴백 (`startMCPOAuthLoopbackListener`)**: 동적 클라이언트 등록이 `HTTP 400` / `invalid_client_metadata` / `Supported callback required` 등 콜백 거부 오류를 반환하거나 기본 주소가 비로컬 HTTP인 경우, 서버가 자동으로 임시 로컬 콜백 수신기(`127.0.0.1:0` + IPv6 `[::1]` 병행, 완료 후/11분 자동 종료)를 열고 `http://127.0.0.1:<port>/callback`, `http://localhost:<port>/callback`, `/oauth/callback` 순으로 자동 재등록.
  - **휴대폰·원격 브라우저 수동 완료 (`POST /api/mcp/servers/{id}/oauth/complete`)**: 로컬 콜백 폴백 시 OAuth 배너에 리다이렉트된 주소 붙여넣기 입력창과 **「연결 완료」** 버튼을 함께 제공해, 서버 PC 브라우저에서는 자동 완료되고 휴대폰·다른 PC에서도 리다이렉트된 URL(`code=`·`state=` 포함)을 붙여넣어 즉시 토큰 교환 완료 가능.
- **검증 및 배포 파일** (실제 해당 원격 MCP 커넥터에서 서버 `v1.15.74` 업데이트 후 OAuth 로그인 연결 및 도구 조회 확인 필요):
  - `node --check server/web/settings.js`, `server` MCP OAuth 단위 테스트 4종(`TestMCPOAuthLoopbackFallbackAndManualComplete` 포함 `2.044s`), `build.ps1 -Target Server -Validation HTTPSSetup` 통과 (payload 31개, Inno Setup `1.15.74` 검증).
  - `output/OnTechChat-Server-Setup-v1.15.74-x64.exe`: SHA256 `981866c797ce4bfb19ed94f7f772191ed8e5a51737698927a51ba34b5608f117`.

# 완료 — 2026-12-11 Android 앱 WebView에서 MCP OAuth 로그인 외부 브라우저 열기 수정 (v1.15.73)

- 공식 루트: `D:\OnMakeSrc\OnTechChat`. 서버 `1.15.73` / 트레이 `1.15.73` / Android `1.8.15` (`versionCode 195`, APK 변경 없음).
- **원인**: Android 앱 WebView(`MainActivity.cs`)는 보안상 `SetSupportMultipleWindows(false)` 및 `JavaScriptCanOpenWindowsAutomatically = false`로 설정되어 `window.open()`이 무시되며, 외부 HTTPS 링크는 사용자가 직접 탭한 메인 프레임 `<a href="https://...">`(`IsForMainFrame && HasGesture`)를 `ChatWeb.cs`가 감지해 외부 브라우저 열기 창을 띄우도록 구현되어 있었음.
- **변경 내용** (`server/web/settings.js`, `server/web/messenger.css`):
  - 「OAuth 로그인 연결」 클릭 후 `authorize_url`이 준비되면 해당 커넥터 카드 바로 아래에 **OAuth 로그인 안내 배너**와 실제 네이티브 `<a href>` 버튼(**「🌐 브라우저에서 OAuth 로그인 열기」** · 앱 WebView에서는 `target` 없이 메인 프레임 링크로, PC 브라우저에서는 팝업 + 새 창 폴백), **「링크 복사」**, **「연결 상태 확인」** 버튼을 즉시 표시하고 화면으로 스크롤.
  - 휴대폰 외부 브라우저에서 OAuth 로그인을 마치고 앱으로 돌아오면 `visibilitychange` + 폴링으로 자동 감지해 커넥터 상태를 즉시 새로고침하며, 오류 발생 시에도 `toast()`로 바로 안내.
- **검증 및 배포 파일** (실제 Android 앱에서 서버 `v1.15.73` 업데이트 후 OAuth 로그인 연결 → 「브라우저에서 OAuth 로그인 열기」 → 외부 브라우저 완료 → 앱 복귀 자동 연동 확인 필요):
  - `node --check server/web/settings.js`, `server` MCP OAuth 테스트(`1.499s`), `build.ps1 -Target Server -Validation HTTPSSetup` 통과 (payload 31개, Inno Setup `1.15.73` 검증).
  - `output/OnTechChat-Server-Setup-v1.15.73-x64.exe`: SHA256 `b8e43319e1808fbd441433b94eb6427d93946fdf5349b78165cdc5d317b0af15`.

# 완료 — 2026-12-11 원격 HTTP MCP 커넥터 OAuth 2.1(PKCE·동적 등록·자동 토큰 갱신) 지원 (v1.15.72)

- 공식 루트: `D:\OnMakeSrc\OnTechChat`. 서버 `1.15.72` / 트레이 `1.15.72` / Android `1.8.15` (`versionCode 195`).
- **원인**: 원격 HTTP MCP 커넥터가 OAuth 2.1 Bearer 액세스 토큰을 요구해 `HTTP 401 {"error":"invalid_token","error_description":"A valid access token is required..."}`를 반환했으나, 기존 HTTP MCP 클라이언트에 OAuth 2.1 로그인·토큰 갱신 흐름이 없었음.
- **변경 내용** (`server/mcp_oauth.go`, `server/mcp.go`, `server/mcp_client.go`, `server/mcp_http.go`, `server/app.go`, `server/mcp_test.go`, `server/web/settings.js`):
  - **MCP OAuth 2.1 자동 탐색·동적 등록·PKCE 로그인**: RFC 9728(`WWW-Authenticate resource_metadata` / `/.well-known/oauth-protected-resource`), RFC 8414/OIDC(`/.well-known/oauth-authorization-server`), RFC 7591 동적 클라이언트 등록(`registration_endpoint`, 미지원 서버는 Client ID/Secret 직접 입력 폴백), RFC 7636 `S256` PKCE, RFC 8707 `resource` 파라미터 구현.
  - **엔드포인트**: `POST /api/mcp/servers/{id}/oauth/start`, `GET /api/mcp/oauth/callback`(1회용 256비트 `state` 검증, CSP 안전 완료 화면, 즉시 도구 목록 조회), `POST /api/mcp/servers/{id}/oauth/disconnect`.
  - **암호화 저장 및 무중단 자동 갱신**: `access_token`·`refresh_token`·`client_secret`은 서버 키(`sealSetting`/`openSetting`)로 암호화 저장되며 조회 응답에 절대 노출되지 않음. 만료 60초 전 선제 갱신 및 호출 중 `HTTP 401` 수신 시 `refresh_token`으로 1회 자동 갱신 후 즉시 재시도.
  - **서버 설정 → 커넥터 · MCP UI**: HTTP 커넥터 카드에 `🔑 OAuth 연결됨` / `🔐 OAuth 필요` 배지, **「OAuth 로그인 연결」** / **「OAuth 재연결」** / **「OAuth 해제」** 버튼, 신규 HTTP 커넥터가 401일 때 즉시 OAuth 로그인 창 연결 안내 및 완료 자동 갱신 추가.
- **검증 및 배포 파일** (실제 운영 서버 PC에서 `v1.15.72` 업데이트 후 해당 원격 HTTP MCP 커넥터에서 「OAuth 로그인 연결」 완료 및 AI 도구 호출 확인 필요):
  - `node --check server/web/settings.js`, `server` 단위 테스트(`TestMCPOAuthPKCEDiscoveryRefreshAndRetry` RFC 9728/8414 탐색·동적 등록·S256 PKCE·토큰 비노출·401 자동 갱신 재시도·연결 해제 및 `TestMCPHTTPServerLifecycleSecretsAndAgentRBAC`, `TestMCPValidationAndLogMasking` 포함 `1.508s`), `build.ps1 -Target Server -Validation HTTPSSetup` 통과 (payload 31개, Inno Setup `1.15.72` 검증).
  - `output/OnTechChat-Server-Setup-v1.15.72-x64.exe`: SHA256 `dae5b75d24e5f6d8415b70701b0d26607e0534ea9622bb96d363816b24b2cb63`.

# 완료 — 2026-12-11 온테크 서버 커넥터 · MCP 원클릭 설치·연동 및 온테크 AI 에이전트 도구 통합 (v1.15.71)

- 공식 루트: `D:\OnMakeSrc\OnTechChat`. 서버 `1.15.71` / 트레이 `1.15.71` / Android `1.8.15` (`versionCode 195`).
- **변경 내용** (`server/mcp.go`, `server/mcp_client.go`, `server/mcp_http.go`, `server/mcp_windows.go`, `server/mcp_other.go`, `server/mcp_test.go`, `server/store.go`, `server/authorization.go`, `server/app.go`, `server/agent_planner.go`, `server/agent_jobs.go`, `server/web/settings.js`, `server/web/messenger.css`, `server/web/help.js`):
  - **순수 Go MCP JSON-RPC 2.0 클라이언트 엔진 (`stdio` + `Streamable HTTP`)**: `initialize` → `notifications/initialized` → `tools/list` / `tools/call` 표준 프로토콜 구현. HTTP 응답은 일반 JSON과 SSE(`text/event-stream`) 및 `Mcp-Session-Id` 세션 헤더를 모두 지원하며 리다이렉트 차단·비밀 키 서버 암호화(`sealSetting`/`openSetting`)·바이너리 응답 안전 요약 적용.
  - **npm MCP 패키지 원클릭 설치기 (`DataDir/mcp-packages/<id>`)**: 패키지명 엄격 검증 후 `npm install --omit=dev --prefix`로 격리 설치하고 `package.json` `bin` 진입점을 자동 감지해 `node.exe`로 직접 실행(`LocalService` 환경에서도 빠른 시작 및 오프라인 유지, 삭제 시 패키지 폴더 자동 정리).
  - **최고관리자 서버 설정 → 「커넥터 · MCP」 탭 UI 및 REST API (`/api/mcp/presets`, `/api/mcp/servers`, `install`, `test`)**:
    - 추천 커넥터 프리셋 8종 원클릭 설치·연동: GitHub, Notion, Brave 검색, 지식 그래프 메모리, 단계적 심층 사고, Context7 기술 문서, 지정 폴더 파일 시스템, 원격 HTTP 커넥터.
    - 커스텀 npm 패키지·로컬 stdio 명령(`node`/`python`/`uvx`/절대경로)·원격 HTTP URL 직접 추가, 비밀 환경변수/HTTP 헤더 암호화 저장·수정, 연결 테스트 및 검색된 도구 목록 확인, 사용 권한(`관리자 전용` 기본 / `전체 사용자 허용`) 즉시 전환(서버 재시작 불필요).
  - **온테크 AI 에이전트 도구 통합**: `AgentPlannerInput.MCPServers`에 현재 사용자가 허용된 활성 커넥터와 캐시 도구 목록을 자동 전달하고, `mcp.list_tools`·`mcp.call` 구조화 도구 추가(매 호출마다 서버가 역할·권한 재검사, 진행 로그에 민감 인자 비노출, 감사 로그 기록).
- **검증 및 배포 파일** (실제 운영 서버 PC에서 `v1.15.71` 업데이트 후 「서버 설정 → 커넥터 · MCP」에서 프리셋 설치·연결 테스트 및 AI 채팅 호출 확인 필요):
  - `node --check server/web/settings.js`·`help.js`, `server` 단위 테스트(`TestMCPHTTPServerLifecycleSecretsAndAgentRBAC` 암호화 비밀 헤더·SSE 파싱·`admin_only`/`all_users` 권한 분리·바이너리 안전 요약·삭제 정리 및 `TestMCPValidationAndLogMasking`, `TestAgentBrowserToolsPermissionsAndBridge`, `TestAntigravityAgentPlannerStructuredOutput` 포함 `0.982s`), `build.ps1 -Target Server -Validation HTTPSSetup` 통과 (payload 31개, Inno Setup `1.15.71` 검증).
  - `output/OnTechChat-Server-Setup-v1.15.71-x64.exe`: SHA256 `be77de4c2c8b7b2dbfb6d939218327971814bb330d41228cdb3ab6fc4a85ee34`.

# 완료 — 2026-12-10 사용자 프로필 · AI 프로필 움직이는 GIF 및 짧은 영상(MP4/WebM) 지원 (v1.15.70)

- 공식 루트: `D:\OnMakeSrc\OnTechChat`. 서버 `1.15.70` / 트레이 `1.15.70` / Android `1.8.15` (`versionCode 195`).
- **변경 내용** (`server/avatar_media.go`, `server/store.go`, `server/messenger.go`, `server/ai_friends.go`, `server/ai_persona.go`, `server/app.go`, `server/avatar_media_test.go`, `server/web/messenger.js`, `server/web/messenger.css`):
  - **전용 아바타 미디어 저장소 (`DataDir/avatars/`) 및 업로드 API**: `state.json` 비대화를 방지하기 위해 움직이는 GIF(최대 `5MB`, `1280px`, `600프레임`)와 짧은 영상 MP4/WebM(최대 `8MB`, 매직 바이트 `ftyp`/`EBML webm` 검증)을 별도 디스크 파일(`AvatarMediaID`/`AvatarMIME`)로 저장하고 교체·삭제 시 이전 파일을 자동 정리.
  - `POST /api/profile/avatar`(내 프로필), `POST /api/ai/profile/avatar`(단일 공유 AI 프로필) 멀티파트 업로드 추가. `GET /api/users/{id}/avatar` 및 `GET /api/ai/avatar`가 `http.ServeContent`로 `image/gif`, `video/mp4`, `video/webm`(HTTP Range 지원) 및 기존 정적 JPEG를 모두 서빙.
  - **웹·앱 UI 무깜빡임 재생 및 실시간 미리보기**: `avatarBlobCache`를 `{ url, mime }` 캐시로 확장하고 `makeAvatarMediaEl()`이 영상일 때 `<video autoplay loop muted playsinline>`을 `object-fit: cover`로 모든 아바타 크기(친구 목록·채팅 목록·채팅 헤더·메시지·프로필 팝업)에 부드럽게 재생.
  - 내 프로필 편집·AI 프로필 편집에서 `사진 · GIF · 영상 선택` 시 15초 이하 짧은 영상 길이 검증과 저장 전 실시간 움직이는 미리보기 지원.
- **검증 및 배포 파일** (실제 운영 서버 PC·Android 앱에서 `v1.15.70` 업데이트 후 GIF/MP4 프로필 업로드 및 자동 반복 재생 확인 필요):
  - `node --check server/web/messenger.js`, `server` 단위 테스트(`TestUserAndAIAnimatedGIFAndVideoAvatars` 멀티프레임 GIF 보존·MP4 Range 206·이전 파일 정리·AI 공유 WebM·위장 파일 400 거부 및 `TestProfilePresenceAndAIProfileAvatar` 포함 `1.688s`), `build.ps1 -Target Server -Validation HTTPSSetup` 통과 (payload 31개, Inno Setup `1.15.70` 검증).
  - `output/OnTechChat-Server-Setup-v1.15.70-x64.exe`: SHA256 `ac73c9081901347e85c0554361cf64f1e278c534c6aa490824cbe69a74be95bd`.

# 완료 — 2026-12-10 서버 재실행·자동 업데이트·RDP/로그온 시 트레이 3중 자동 기동 복구 및 브리지 진단 강화 (v1.15.69)

- 공식 루트: `D:\OnMakeSrc\OnTechChat`. 서버 `1.15.69` / 트레이 `1.15.69` / Android `1.8.15` (`versionCode 195`).
- **원인**:
  1. `v1.15.68`의 Session 0 자동 업데이트 트레이 재시작이 물리 콘솔(`WTSGetActiveConsoleSessionId`)만 조회해 원격 데스크톱(RDP)·다중 세션·연결 끊김 로그인 세션을 놓쳤고, Task Scheduler Job Object에서 분리(`CREATE_BREAKAWAY_FROM_JOB`)되지 않거나 `seclogon` 비활성 시 `CreateProcessWithTokenW`가 실패할 수 있었음.
  2. `HKLM\...\Run`이 Windows `StartupApproved` 등으로 지연·차단된 PC에서 재부팅 후 트레이가 실행되지 않았고, `--start`/`--restart` 서버 재실행 경로에도 트레이 자동 확인·기동이 빠져 있었음.
- **변경 내용** (`installer/tray_windows.go`, `installer/cli_bridge_windows.go`, `installer/inno_worker_windows.go`, `installer/main_windows.go`, `installer/runtime_dispatch_test.go`, `server/cli_bridge.go`, `server/ai_antigravity.go`):
  - **Windows 로그온 예약 작업(`OnTechChatTrayAutoStart`) 추가**: `HKLM\...\Run`과 함께 `BUILTIN\Users(S-1-5-32-545)` `LeastPrivilege`, 로그온 5초 지연(`PT5S`), 무제한 실행(`PT0S`), 배터리 허용으로 등록해 재부팅·RDP 로그인 시 트레이가 안정적으로 기동(제거 시 함께 삭제).
  - **3중 트레이 자동 기동 (`launchTrayAsDesktopUser`)**:
    1. Session 1+ 설치/재실행: Explorer 토큰 `CreateProcessWithTokenW` → 실패 시 `schtasks /Run /TN OnTechChatTrayAutoStart` 폴백.
    2. Session 0(`SYSTEM`) 자동 업데이트: `WTSEnumerateSessionsW`로 콘솔·활성 RDP·연결 끊긴 로그인 세션 전체에 `CreateProcessAsUserW`(`CREATE_BREAKAWAY_FROM_JOB` 우선 + 폴백, UTF-16 포인터 명시적 `KeepAlive`) 실행 + `schtasks /Run /TN OnTechChatTrayAutoStart` 보조 실행.
    3. `--start` / `--restart` 서버 재실행 직후에도 트레이 자동 기동 수행, 결과를 `private\tray-launch.log`에 기록.
  - **서버 브리지 원인 세분화 (`cliBridgeDiagnosticReason`)**: 브리지 미연결 시 단순 안내 대신 `브리지 미연결(트레이 미실행 또는 로그인 전)` / `브리지 연결 만료(마지막 신호 N초 전)` / `트레이 브리지 연결됨 · CLI 실행 파일 미발견`을 오류 메시지에 직접 표시.
- **검증 및 배포 파일** (실제 운영 PC에서 `v1.15.69` 적용 후 자동 업데이트 및 서버 재실행/재부팅 직후 트레이 자동 기동·`private\tray-launch.log`·AI 채팅 동작 확인 필요):
  - `installer` 테스트(`TestBuildTrayAutoStartTaskXML`, `TestUnifiedRuntimeDispatch`, `TestTrayEndpoint` 포함 `0.360s`), `server` 테스트(`1.323s`), `build.ps1 -Target Server -Validation HTTPSSetup` 통과 (payload 31개, Inno Setup `1.15.69` 검증).
  - `output/OnTechChat-Server-Setup-v1.15.69-x64.exe`: SHA256 `6d5a2946b0fc91d89201cb5dd4829e2450fbbd5e6b427c72b80de2e0af2ad8f7`.

# 완료 — 2026-12-10 재부팅·자동 업데이트 후 트레이 CLI 브리지 자동 연결 복구 및 최초 실행 CLI 자동 예열 (v1.15.68)

- 공식 루트: `D:\OnMakeSrc\OnTechChat`. 서버 `1.15.68` / 트레이 `1.15.68` / Android `1.8.15` (`versionCode 195`).
- **원인**:
  1. UAC가 꺼져 있거나 관리자 계정으로 로그인된 PC에서 재부팅 시 `HKLM\...\Run`이 `OnTechChat.Server.exe --tray --startup`을 실행하면 `isAdmin()`이 참으로 판정되어 Explorer 토큰 복제 재실행을 무한 반복하다 트레이가 시작되지 못했음.
  2. `SYSTEM`(Session 0) 예약 작업으로 실행되는 자동 업데이트(`OnTechChatServerAutoUpdate`)가 업데이트 중 Session 1의 트레이를 종료한 뒤 `GetShellWindow()` 실패(Session 0에는 Explorer 없음)로 트레이를 다시 띄우지 못해 CLI 브리지 연결이 끊긴 상태로 남았음.
  3. 부팅 직후 환경변수 미준비/서비스 지연 시 브리지 재연결 주기와 서버 유효시간 여유가 짧았고, 최초 실행 시 CLI 런타임(특히 Antigravity `agy`)이 콜드 스타트 상태여서 첫 AI 응답이 느렸음.
- **1) 재부팅 · 자동 업데이트 후 트레이 및 CLI 브리지 자동 연결 복구** (`installer/windows_api.go`, `installer/main_windows.go`, `installer/tray_windows.go`, `installer/cli_bridge_windows.go`, `installer/lifecycle_windows.go`, `tray/cli_bridge_windows.go`, `tray/main_windows.go`, `server/cli_bridge.go`, `server/ai_antigravity.go`):
  - `isElevatedSplitToken()` (`TokenElevationType == TokenElevationTypeFull`) 검사 및 `--tray-direct` 플래그를 도입해 UAC 해제·관리자 계정 재부팅 시 무한 재실행을 원천 차단하고, `--startup` 초기 로그인 중 Explorer가 아직 준비되지 않았을 때도 트레이가 종료되지 않고 바로 시작되도록 보강.
  - Session 0(`SYSTEM`) 자동 업데이트·설치 시 `GetShellWindow()==0`이면 `WTSGetActiveConsoleSessionId` + `WTSQueryUserToken` + `CreateProcessAsUserW`로 활성 콘솔 세션(Session 1+)에 트레이를 자동 재시작(`desktopUserFromExplorer`도 동일 폴백 지원).
  - 트레이 CLI 탐색에 `SHGetFolderPathW`(`USERPROFILE`/`LOCALAPPDATA`/`APPDATA`) 폴백 추가, 미연결 시 **2초 간격 고속 재연결**(연결 후 5초), 서버 브리지 유효시간 `45초 → 90초` 확대, 트레이 우클릭 메뉴에 실제 연결 상태(`✓ 로컬 AI CLI 연결됨` / `⚠ 로컬 AI CLI 연결 대기 중…`) 실시간 표시.
- **2) 프로그램 최초 실행 시 CLI 세션 기록 감지 및 자동 백그라운드 예열** (`server/cli_bridge.go`, `server/main.go`, `tray/cli_bridge_windows.go`):
  - 서버 등록 응답(`POST /api/internal/cli-bridge/register`)에 기존 AI 세션 기록(`AIRequests`·`AgentJobs`·AI 대화방 메시지) 유무에 따른 `warmup_providers` 포함, 서버 시작 시 `codex_cli` 사용 기록이 있으면 백그라운드 예열(`codex --version`).
  - 트레이 최초 실행 시 로컬 CLI 세션 기록(`~/.gemini/antigravity-cli/brain`·`conversations`·`settings.json`, `~/.claude/projects`·`history.jsonl`) 또는 서버 `warmup_providers`가 있으면 프로세스당 1회 백그라운드 비과금 예열(`agy models` / `claude --version`, 숨김 창)을 자동 수행해 첫 AI 채팅 응답 속도 개선.
- **검증 및 배포 파일** (실제 운영 PC에서 `v1.15.68` 업데이트 후 PC 재부팅 및 자동 업데이트 직후 트레이 자동 기동·`✓ 로컬 AI CLI 연결됨`·첫 AI 응답 속도 확인 필요):
  - `tray` 전체 단위 테스트(`TestHasLocalCLISessionHistory`, `TestTrayBridgeLiveStatusTransitions`, `TestTrayCLIBridgeRegistersOverSelfSignedLoopbackHTTPS` 포함 `1.425s`), `server` 테스트(`TestCLIBridgeWarmupProvidersFollowsAISessionHistory`, `TestCLIBridgeRegistrationAuthAndExecution`, Antigravity/Browser 포함 `1.288s`), `installer` 테스트(`TestUnifiedRuntimeDispatch`, `TestTrayEndpoint` 포함 `0.359s`), `build.ps1 -Target Server -Validation HTTPSSetup` 통과 (payload 31개, Inno Setup `1.15.68` 검증).
  - `output/OnTechChat-Server-Setup-v1.15.68-x64.exe`: SHA256 `8ecb8219fe6286d114ad38b99b65576bdf7373203a453b7ad5099086c51625b3`.

# 완료 — 2026-12-10 서버·앱 처음 사용자를 위한 대화형 사용 도움말 · 시작 가이드 추가 (v1.15.67)

- 공식 루트: `D:\OnMakeSrc\OnTechChat`. 서버 `1.15.67` / 트레이 `1.15.67` / Android `1.8.15` (`versionCode 195`).
- **변경 내용** (`server/web/help.js`, `server/web/index.html`, `server/web/messenger.js`, `server/web/messenger.css`, `server/app.go`, `tray/model.go`, `tray/main_windows.go`, `tray/model_test.go`, `server/ai_media_test.go`):
  - **대화형 사용 도움말 모달 (`server/web/help.js`)**: 키워드 실시간 검색과 6개 카테고리 탭(`처음 시작`, `채팅 · 파일`, `위치 공유`, `AI · 에이전트`, `서버 · 관리자`, `자주 묻는 질문`)으로 서버·웹·Android 앱 사용법과 문제 해결 안내를 알기 쉽게 제공.
  - 로그인 후에는 권한에 맞는 빠른 바로가기 버튼(`위치 공유 설정 열기`, `AI 프로필 · 예약 보기`, 관리자 `사용자 관리 열기`, 최고관리자 `서버 설정 열기`)을 하단에 함께 제공.
  - **어디서나 열 수 있는 4곳 진입점**:
    1. 로그인 화면 하단 「처음 사용하시나요? 사용 도움말 보기」 (로그인 전에도 `INITIAL-LOGIN.txt` 확인·앱 연결 방법 열람 가능)
    2. 메뉴 · 설정 화면 상단 「사용 도움말 · 시작 가이드」 버튼 (PC 웹·Android 앱 WebView 공통)
    3. PC 웰컴 화면 「사용 도움말」 버튼
    4. Windows 트레이 우클릭 메뉴 「사용 도움말 열기」 (`/?help=1` 직접 열기)
  - 표준 `<dialog>` 기반으로 Android 뒤로 가기(`navigation.js`)가 모달 닫기로 자연스럽게 동작.
- **검증 및 배포 파일** (실제 서버 PC·Android 앱에서 `v1.15.67` 업데이트 후 로그인 화면·메뉴·트레이 도움말 열기 확인 필요):
  - `node --check server/web/help.js`·`messenger.js`, `tray` 전체 단위 테스트(`TestHelpURL` 포함 `1.454s`), `server` 테스트(`TestAIAttachmentOwnershipVisionAndDeletedSource` `/help.js` HTTP 200 검증 포함 `0.796s`), `build.ps1 -Target Server -Validation HTTPSSetup` 통과 (payload 31개, Inno Setup `1.15.67` 검증).
  - `output/OnTechChat-Server-Setup-v1.15.67-x64.exe`: SHA256 `a786824f1577203dae2114ac40d82831b205e020fd141cfc339e9d421a881eaa`.

# 완료 — 2026-12-09 AI 응답 대기 시간 확대(기존 서버 자동 업그레이드) 및 실시간 작업 상태 모니터링 UI (v1.15.66)

- 공식 루트: `D:\OnMakeSrc\OnTechChat`. 서버 `1.15.66` / 트레이 `1.15.66` / Android `1.8.15` (`versionCode 195`).
- **원인**: 기존에 운영 중인 서버의 `config.json`에 구 기본값(`agent.timeout_seconds: 300`(5분), `ai.request_timeout_seconds: 120`(2분), CLI 제공자 `timeout_seconds: 180`(3분))이 그대로 남아 있어 복합 에이전트·브라우저 작업 중 `"실패 AI 응답 시간이 초과되었습니다"` 오류가 발생했으며, UI에서도 현재 어떤 도구를 실행 중인지·얼마나 경과했는지 실시간으로 확인할 수 없었음.
- **1) AI 응답·에이전트 작업 타임아웃 확대 및 기존 서버 자동 업그레이드** (`server/config.go`, `server/ai_config.go`, `server/agent_config.go`, `server/settings_storage.go`, `server/cli_bridge.go`):
  - 에이전트 작업 기본 제한 시간 **`3600초(60분)`**(허용 상한 `7200초`), AI 일반 요청 및 CLI 제공자(`antigravity-cli`, `codex-cli`, `claude-cli`) 기본 타임아웃 **`600초(10분)`**(OpenAI `300초`, 허용 상한 `3600초`), AI 전용 브라우저 브리지 호출 타임아웃 `45초 → 90초`로 확대.
  - 서버 시작 시 1회 자동 마이그레이션(`ai_timeouts_migrated`) 추가: 기존 `config.json`에 구 기본값(`300`/`1800`/`180`/`120`)이 남아 있으면 자동으로 새 기본값으로 업그레이드·저장하며, 관리자가 별도로 지정한 사용자 정의 값은 그대로 보존.
- **2) 실시간 AI 동작 상태 모니터링 및 진행 로그 UI** (`server/agent_jobs.go`, `server/web/index.html`, `server/web/messenger.js`, `server/web/messenger.css`):
  - 서버가 각 단계(`단계 N · AI 생각·작업 계획 중…`) 및 도구 실행 직전/직후마다 구체적 작업 내용(`formatAgentToolStartNote`, `browser.type` 입력 비밀번호·내용 비노출, `[HH:MM:SS]` 타임스탬프, 최대 60건)을 기록하고 `changed(roomID)` SSE로 즉시 전달.
  - AI 채팅 상단 상태 바에 **펄스 동작 표시점**, **현재 단계 · 도구 호출 횟수**, **1초 단위 실시간 경과 타이머(`00:24 경과`)**, **현재 수행 중인 작업 한 줄**, 그리고 클릭해 전체 단계별 기록을 실시간 확인할 수 있는 **「진행 로그 (N)」** 패널 추가.
- **검증 및 배포 파일** (실제 운영 PC에서 `v1.15.66` 자동 업데이트 또는 설치 후 기존 `config.json` 타임아웃 자동 상향 및 장시간 작업 모니터링 확인 필요):
  - `node --check server/web/messenger.js`, `server` 단위 테스트(`TestMigrateConfigurationUpgradesLegacyAITimeouts`, `TestMigrateConfigurationPreservesCustomAITimeouts`, `TestFormatAgentToolStartNoteNeverLeaksTypedSecrets`, `TestAppendBoundedAgentLogTimestampsAndCap`, `TestAgentBrowserToolsPermissionsAndBridge` 포함 `0.305s`), `build.ps1 -Target Server -Validation HTTPSSetup` 통과 (payload 31개, Inno Setup `1.15.66` 검증).
  - `output/OnTechChat-Server-Setup-v1.15.66-x64.exe`: SHA256 `b2198fbb8209ae6d6b0285eb350b1d22a765d592bc3110580bf752c4b9ac7fce`.

# 완료 — 2026-12-09 AI 프로필 이름 수정 및 전체 사용자·대화방·프롬프트 실시간 동기화 (v1.15.65)

- 공식 루트: `D:\OnMakeSrc\OnTechChat`. 서버 `1.15.65` / 트레이 `1.15.65` / Android `1.8.15` (`versionCode 195`).
- **변경 내용** (`server/ai_friends.go`, `server/ai_persona.go`, `server/agent_jobs.go`, `server/ai_jobs.go`, `server/agent_planner.go`, `server/web/messenger.js`, `server/ai_profile_test.go`):
  - `PATCH /api/ai/profile`에 `name` 필드(1~40자, 제어 문자 차단) 추가. 단일 공유 `AIProfile(ontech-ai).Name`을 갱신하고 기존 모든 사용자의 기본 AI 대화방 이름까지 함께 동기화한 뒤 `directoryChanged()` SSE 브로드캐스트.
  - `AgentPersonaContext.Name` 및 `agentPlannerPrompt`에 현재 AI 이름을 동적 반영해 AI 스스로 변경된 이름으로 인식·응답.
  - AI 프로필 편집 화면(`editAIProfile`) 상단에 **AI 이름** 입력란 및 실시간 미리보기 추가, AI 탭·프로필 팝업·채팅 헤더·메시지 발신자 이름(`currentAIName()`)에 하드코딩된 `"온테크 AI"`를 모두 동적 이름으로 교체.
- **검증 및 배포 파일**:
  - `server` 단위 테스트 13건 통과(`TestProfilePresenceAndAIProfileAvatar` 이름 변경·빈 값 400 거부·기본 방 동기화·프롬프트 반영 포함 `2.574s`), `node --check`, `build.ps1 -Target Server -Validation HTTPSSetup` 통과 (payload 31개, Inno Setup `1.15.65` 검증).
  - `output/OnTechChat-Server-Setup-v1.15.65-x64.exe`: SHA256 `cc0a69008e0441d67be73f78027c97bafaa7a345277c45d4ed092ae13effecc1`.

# 완료 — 2026-12-09 AI 작업 도구·단계 한도 무제한 전환 및 대화·도구 문맥 자동 압축 (v1.15.64)

- 공식 루트: `D:\OnMakeSrc\OnTechChat`. 서버 `1.15.64` / 트레이 `1.15.64` / Android `1.8.15` (`versionCode 195`).
- **1) 작업 도구 호출 · 단계 한도 무제한 전환** (`server/agent_jobs.go`, `server/agent_planner.go`, `server/agent_config.go`):
  - 고정 상한(`maxAgentTurns`, `maxAgentToolCalls`)을 제거해 작업 완료 또는 사용자 중지(Cancel) 전까지 무제한 단계·도구 실행 가능(턴당 `tool_calls` 최대 `16개`, 기본 작업 제한 시간 `300초 → 1800초(30분)` 확대).
  - 무한 오류 반복만 막기 위해 **동일한 도구+인자+오류 메시지가 5회 연속 반복**될 때만 안전하게 중단하고 지금까지 수행한 결과를 정리해 답변.
- **2) 대화 기록 · 도구 결과 문맥(컨텍스트) 자동 압축** (`server/agent_jobs.go`):
  - `buildAgentConversation`: 최근 대화(예산의 75%)는 원문 그대로 유지하고, 예산을 넘는 과거 대화는 버리지 않고 `[이전 대화 자동 압축 요약]` 시스템 메시지로 자동 압축해 장기 대화 문맥을 유지.
  - `compactAgentToolResults`: 무제한 도구 실행 중 누적 출력이 문맥 예산(`ContextMaxBytes`, 최소 `48KB`)을 넘으면 최근 6개 도구 출력은 원문 유지하고 이전 도구 출력은 자동 요약(`context.compacted`)으로 압축해 컨텍스트 초과 없이 장시간 작업 지속.
- **검증 및 배포 파일**:
  - `server` 단위 테스트 15건 통과(`TestAgentMultiStepAndGracefulToolLimitWrapUp` 50회 무제한 도구 실행 + 5회 동일 실패 방어 + `compactAgentToolResults` + `buildAgentConversation` 자동 압축 포함 `1.886s`), `build.ps1 -Target Server -Validation HTTPSSetup` 통과 (payload 31개, Inno Setup `1.15.64` 검증).
  - `output/OnTechChat-Server-Setup-v1.15.64-x64.exe`: SHA256 `3e4440453e7cf7ad1767afdedf604830252f064a890f8ccdba69a7da65e494a8`.

# 완료 — 2026-12-09 AI 작업 도구 호출 한도 확대(40회/20단계) 및 한도 도달 시 정상 요약 마무리 (v1.15.63)

- 공식 루트: `D:\OnMakeSrc\OnTechChat`. 서버 `1.15.63` / 트레이 `1.15.63` / Android `1.8.15` (`versionCode 195`).
- **원인**: `server/agent_jobs.go`의 작업당 최대 `6단계` / `12회` 도구 호출 제한(`AGENT_TOOL_LIMIT`)이 브라우저 조작이나 복합 에이전트 작업 시 쉽게 초과되었고, 초과 즉시 오류로 실패해 이미 수행한 결과를 모두 버리고 있었음.
- **변경 내용** (`server/agent_jobs.go`, `server/agent_planner.go`, `server/agent_browser_test.go`):
  - 작업당 한도를 **`maxAgentTurns = 20`**, **`maxAgentToolCalls = 40`**, 턴당 도구 요청 `maxItems = 8`로 확대.
  - `AgentPlannerInput`에 `max_turns`, `remaining_tools`를 전달해 모델이 잔여 한도를 인지하고 스스로 마무리할 수 있도록 개선.
  - 한도에 도달하더라도 즉시 실패(`AGENT_TOOL_LIMIT`)하지 않고, 남은 예산 내 도구를 실행한 뒤 최종 요약 턴(`remaining_tools=0`) 또는 자동 결과 요약(`synthesizeAgentWrapUpSummary`)으로 지금까지 수행한 작업을 정상 전달.
- **검증 및 배포 파일**:
  - `server` 단위 테스트 15건 통과(`TestAgentMultiStepAndGracefulToolLimitWrapUp` 16회 멀티스텝 완료 + 40회 한도 정상 마무리 포함 `1.804s`), `build.ps1 -Target Server -Validation HTTPSSetup` 통과 (payload 31개, Inno Setup `1.15.63` 검증).
  - `output/OnTechChat-Server-Setup-v1.15.63-x64.exe`: SHA256 `33ea82dc70f3d1e3f9a19eca8d23653bdc94900d7a38c18151785616d2972892`.

# 완료 — 2026-12-08 AI 전용 브라우저(영속 로그인 프로필·CDP 자동화) 및 온테크 AI 캐릭터 아바타 깜빡임 제거 (v1.15.62)

- 공식 루트: `D:\OnMakeSrc\OnTechChat`. 서버 `1.15.62` / 트레이 `1.15.62` / Android `1.8.15` (`versionCode 195`).
- **1) AI 전용 브라우저 (영속 로그인 세션 유지 · 순수 Go CDP 제어)** (`tray/ai_browser_windows.go`, `tray/cli_bridge_windows.go`, `tray/main_windows.go`, `server/agent_browser.go`, `server/cli_bridge.go`, `server/agent_planner.go`, `server/agent_jobs.go`):
  - 트레이 우클릭 메뉴에 **「AI 전용 브라우저 열기 (로그인·인증)」** 추가. 서버 PC의 Chrome/Edge를 격리된 영속 프로필(`%LOCALAPPDATA%\OnTechChat\ai-browser-profile`, 개인 브라우저 프로필과 완전 분리) 및 루프백 전용 CDP(`127.0.0.1:19222`)로 실행.
  - 사용자가 전용 브라우저에서 로그인·2단계 인증을 한 번 완료하면 쿠키/세션이 프로필에 영속 유지되어, 브라우저 창을 닫았다가 나중에 온테크 AI가 자동 실행해도 로그인된 상태 그대로 작업을 이어서 처리.
  - 외부 라이브러리 없는 순수 Go RFC 6455 루프백 WebSocket CDP 클라이언트 및 트레이 브리지 `POST /browser` 엔드포인트 구현.
  - 관리자(`admin`/`superadmin`) 전용 서버 에이전트 도구 7종 추가: `browser.status`, `browser.open`(http/https 전용), `browser.read`(본문 + `[@1]`..`[@60]` 번호 요소 스냅샷), `browser.click`, `browser.type`(React/Vue 입력 이벤트 + 선택적 제출), `browser.scroll`, `browser.screenshot`(PNG 캡처 후 AI 채팅방 자동 첨부).
  - 로그인·2FA·CAPTCHA가 필요할 경우 우회하지 않고 `browser.open`으로 서버 PC 전용 브라우저에 로그인 페이지를 띄운 뒤 사용자에게 인증을 요청하는 핸드오프 규칙 적용.
- **2) 온테크 AI 캐릭터 아바타 깜빡임 제거** (`server/web/messenger.js`):
  - 리비전별 메모리 `blob:` 캐시(`avatarBlobCache`)를 추가해 동일 리비전의 아바타 이미지를 매 SSE 하트비트/상태 갱신마다 재다운로드·`"AI"` 텍스트 깜빡임 없이 즉시 표시(로그아웃 및 리비전 변경 시 기존 blob 해제).
  - `#header-avatar`는 이미지 리비전이 동일하면 DOM을 재생성하지 않고 `.status-dot` 클래스만 제자리 갱신하며, `refreshFriends()`/`refreshAIFriends()`도 AI 아바타 리비전이 실제로 바뀐 경우에만 타임라인을 다시 그림.
- **검증 및 배포 파일** (실제 서버 PC에서 `v1.15.62` 업데이트 후 트레이 「AI 전용 브라우저 열기」 로그인 유지 및 AI 채팅방 아바타 무깜빡임 확인 필요):
  - `tray` 전체 테스트(`TestValidateAIBrowserURL`, `TestAIBrowserProfileDirAndDiscovery`, `TestCDPWebSocketRoundTripAndRejectNonLoopback` 포함 `2.661s`), `server` 테스트 15건(`TestAgentBrowserToolsPermissionsAndBridge`, Antigravity/Codex/Schedule/Mood 포함 `1.608s`), `node --check`, `build.ps1 -Target Server -Validation HTTPSSetup` 통과 (payload 31개, Inno Setup `1.15.62` 검증).
  - `output/OnTechChat-Server-Setup-v1.15.62-x64.exe`: SHA256 `4d8e9db45a6eebfd2dbeaa30e3c007af78ba8ad79c6442b44de35e038e1c5ae9`.

# 완료 — 2026-12-08 Antigravity CLI 이미지 · PDF · 오디오 · 동영상 첨부 AI 분석 지원 (v1.15.61)

- 공식 루트: `D:\OnMakeSrc\OnTechChat`. 서버 `1.15.61` / 트레이 `1.15.61` / Android `1.8.15` (`versionCode 195`).
- **원인**: `server/ai_media.go`의 `requireCLIImageSupport`가 `antigravity_cli`를 이미지 미지원(`AI_IMAGE_PROVIDER_UNSUPPORTED`)으로 일괄 차단하고 있었음. 실제 `agy.exe`는 작업 폴더 내 이미지·PDF·오디오·동영상을 내장 `read_file` 도구로 권한 확인 없이 직접 시각/미디어 분석할 수 있음을 실측 확인(`EXIT: 0`).
- **변경 내용** (`server/ai_media.go`, `server/ai_antigravity.go`, `server/cli_bridge.go`, `tray/cli_bridge_windows.go`, `server/ai_antigravity_test.go`, `server/cli_bridge_test.go`, `tray/cli_bridge_test.go`):
  - `requireCLIImageSupport`에서 `antigravity_cli` 차단을 해제하고, 이미지(`PNG`/`JPEG`/`GIF`/`WebP`/`BMP`), `PDF`, 오디오(`MP3`/`WAV`/`OGG`/`M4A`/`WebM`), 동영상(`MP4`/`WebM`) 첨부를 임시 작업 폴더 `attachments/input-N.<ext>`에 안전하게 준비.
  - 트레이 로컬 AI CLI 브리지(`POST /run`)에 `input_files`(최대 4개, 합계 20MB, 요청 본문 36MB 한도, 파일명 경로 탐색 차단) 전달을 추가해 Windows 서비스(`LocalService`) + 트레이 브리지 환경에서도 동일하게 동작.
  - `antigravityInputFilesPromptHint`로 첨부 파일 경로와 `read_file` 분석 지침(및 임시 로컬 경로 비노출 규칙)을 자동 전달.
  - 생성 이미지 수집(`collectImagesFromScopedDir`, `collectTrayImagesInDir`, `appendValidatedGeneratedImage`)에서 `attachments/` 디렉터리 및 업로드 입력 이미지 SHA-256을 제외해 사용자가 올린 이미지가 AI 생성 이미지로 중복 재전송되지 않도록 차단.
- **검증 및 배포 파일** (실제 운영 PC에서 `v1.15.61` 서버+트레이 업데이트 후 AI 채팅방 이미지 첨부 응답 확인 필요):
  - 실제 `agy.exe` 라이브 테스트(초록 단색 PNG → `read_file` 자동 호출 및 `"선명한 초록색 단색으로 채워진 이미지"` 정확 응답 `EXIT: 0`), 서버 단위 테스트 15건(`3.268s`), 트레이 전체 테스트(`2.151s`), `build.ps1 -Target Server -Validation HTTPSSetup` 통과 (payload 31개, Inno Setup `1.15.61` 검증).
  - `output/OnTechChat-Server-Setup-v1.15.61-x64.exe`: SHA256 `959107c007135b301c7d022c0f0cbdc4dbd6d00e117ce473ec6b5018f23ae6e4`.

# 완료 — 2026-12-08 채팅 입력창 18px 글씨·32px 아이콘 정중앙(0.0px 오차) 정렬 및 줄바꿈 동적 전환 (v1.15.60)

- 공식 루트: `D:\OnMakeSrc\OnTechChat`. 서버 `1.15.60` / 트레이 `1.15.60` / Android `1.8.15` (`versionCode 195`).
- **변경 내용** (`server/web/composer.css`, `server/web/messenger.js`, `server/web/index.html`):
  - 입력창(`#message-form.composer textarea`) 상하 패딩을 `0`으로 제거하고 `.composer-row`에 `align-items: center` 적용(2줄 이상일 때만 `sizeComposer()`가 `.multiline` 클래스를 토글해 `align-items: flex-end` 전환).
  - 입력 글꼴 `18px`(`line-height: 1.38`), 좌우 원형 버튼(`+`·`↑`) `32×32px`(SVG 아이콘 `17px`)로 크기 비율을 맞추고, AI 채팅창 안내 문구를 `"메시지 또는 AI 작업 요청"`으로 간결화해 360px 화면에서 1줄 유지.
  - `selectRoom()`에서 `updateChatHeader()` 이후 `sizeComposer()`를 호출해 표시된 상태에서 실제 폰트 높이를 정확히 계산.
- **검증 및 배포 파일**:
  - Edge 헤드리스 `360px` 폭 렌더링 검증(빈 안내·1줄 입력에서 버튼/텍스트 중심선 오차 `0.0px`, 2줄 입력 `.multiline` 전환 확인), `node --check`, `build.ps1 -Target Server -Validation HTTPSSetup` 통과 (Inno Setup `1.15.60` 검증).
  - `output/OnTechChat-Server-Setup-v1.15.60-x64.exe`: SHA256 `69d8250a6abda7dd8fa89bb66e938ce53a1da692b09aa9dfc799eb5bcbc92866`.

# 완료 — 2026-12-08 채팅 입력창 SVG 아이콘·17px 픽셀 정렬 및 엔터 줄내림·버튼 전송 전환 (v1.15.59)

- 공식 루트: `D:\OnMakeSrc\OnTechChat`. 서버 `1.15.59` / 트레이 `1.15.59` / Android `1.8.15` (`versionCode 195`).
- **변경 내용** (`server/web/index.html`, `server/web/composer.css`, `server/web/messenger.js`, `server/web/app.js`):
  - 좌측 `+` 버튼의 전각 텍스트(`＋`)를 정중앙 정렬 SVG `+` 아이콘(`18px`)으로 교체하고, 좌우 버튼(`34×34px`)과 입력창(`font-size: 17px`, `line-height: 24px`, 상하 패딩 `5px` = 정확히 `34px`)의 높이와 중심선을 1:1 일치.
  - `app.js`의 엔터 자동 전송 핸들러를 제거하고 `textarea`에 `enterkeyhint="enter"`를 추가해, 모바일·PC 모두 **엔터 = 줄내림**, **전송 버튼(`↑`) = 전송**으로 동작하도록 변경.
- **검증 및 배포 파일**:
  - `node --check` (`app.js`, `messenger.js`) 및 `build.ps1 -Target Server -Validation HTTPSSetup` 통과 (payload 31개, Inno Setup `1.15.59` 검증).
  - `output/OnTechChat-Server-Setup-v1.15.59-x64.exe`: SHA256 `faa4f4fbaf60ee3e5d16356d242a5a943e693900cb5814c9ed3491d2b377d32e`.

# 완료 — 2026-12-08 채팅 입력창 글씨 크기 확대(16px) 및 아이콘 비율 균형 조정 (v1.15.58)

- 공식 루트: `D:\OnMakeSrc\OnTechChat`. 서버 `1.15.58` / 트레이 `1.15.58` / Android `1.8.15` (`versionCode 195`).
- **변경 내용** (`server/web/composer.css`, `server/web/messenger.js`, `server/web/index.html`):
  - 한 줄 입력창(`textarea` 및 `placeholder`)의 글꼴 크기를 `14px → 16px`(`line-height: 1.45`, `max-height: 132px`)로 키워 모바일·데스크톱 모두 가독성과 버튼 비율을 개선.
  - 좌측 `+` 첨부 아이콘(`20px`)과 우측 전송 아이콘(`18px`) 크기를 `36px` 원형 버튼 안에서 입력 텍스트와 균형 있게 조정.
  - 정적 리소스 캐시 쿼리 갱신(`?v=1.15.58`).
- **검증 및 배포 파일**:
  - `build.ps1 -Target Server -Validation HTTPSSetup` 통과 (payload 31개, Inno Setup `1.15.58` 검증).
  - `output/OnTechChat-Server-Setup-v1.15.58-x64.exe`: SHA256 `df4cda6aee7020df8c3f0d38cd39a763141f30633e877e1c91f8574234d34d5d`.

# 완료 — 2026-12-08 채팅 입력창 한 줄 통합 및 다양한 파일 첨부 메뉴·미리보기·AI Office 문서 분석 확대 (v1.15.57)

- 공식 루트: `D:\OnMakeSrc\OnTechChat`. 서버 `1.15.57` / 트레이 `1.15.57` / Android `1.8.15` (`versionCode 195` — 웹 UI 서버 제공으로 앱 재설치 없이 즉시 반영).
- **1) 입력창 한 줄 통합 (`+` 버튼 · 텍스트 입력 · 전송 버튼 같은 줄 배치)** (`server/web/index.html`, `server/web/composer.css`, `server/web/messenger.js`):
  - 기존 2줄 구조(`textarea` 아래 `.composer-tools` 줄)를 단일 `.composer-row` 플렉스 행(`+` 좌측 · `textarea` 중앙 가변 · `↑` 우측)으로 통합해 모바일·데스크톱 하단 공간 효율 개선(`min-height: 36px`, 여러 줄 입력 시 자동 확장).
- **2) `+` 첨부 파일 기능 확대 및 다양한 형식 지원** (`server/web/composer.js`, `server/web/composer.css`, `server/web/messenger.js`, `server/web/app.js`, `server/files.go`, `server/app.go`, `server/ai_media.go`):
  - `+` 클릭 시 6개 카테고리 팝오버 메뉴 제공: **사진·이미지**, **동영상**, **오디오**, **문서·오피스**(PDF·Word·Excel·PowerPoint·한글 HWP/HWPX·텍스트·CSV·Markdown), **압축·코드**(ZIP·7z·RAR·JSON·XML·소스코드), **모든 파일**(형식 제한 없음).
  - PC 웹 **드래그 앤 드롭** 및 **클립보드 붙여넣기(Ctrl+V)** 첨부 추가. 일반 채팅방 1회 대기 첨부 상한 `4개 → 10개` 확대(AI 방은 4개 유지), 파일 유형별 아이콘·확장자 배지 표시.
  - 서버 `detectUploadMIME` 확장 및 `safeInline` 확대(MP4/WebM 동영상, MP3/WAV/OGG/M4A 오디오, BMP, CSV/Markdown/JSON/XML 미리보기·인라인 재생 지원; HTML/SVG 인라인 XSS 차단 유지), CSP `media-src 'self' blob:` 추가.
  - AI 대화방 첨부 분석(`server/ai_media.go`)에서 일반 텍스트/코드 상한 `64KB → 128KB` 확대 및 `.docx`/`.xlsx`/`.pptx`/`.hwpx` Office·한글 ZIP-XML 본문 텍스트 자동 추출(zip-bomb 상한 적용) 추가.
- **검증 및 배포 파일** (실제 브라우저·Android 기기 화면에서 입력창 레이아웃과 파일 선택·동영상/오디오 재생 확인 필요):
  - `server` 테스트(`TestExpandedFileMIMEInlineAndOfficeExtraction`, `TestAIAttachment*`, `TestAISchedule*`, `TestAIMood*` 9건 `2.145s`) 및 `node --check` (`composer.js`, `messenger.js`, `app.js`) 통과.
  - `build.ps1 -Target Server -Validation HTTPSSetup` 통과 (payload 31개, Inno Setup `1.15.57` 검증).
  - `output/OnTechChat-Server-Setup-v1.15.57-x64.exe`: SHA256 `50f9ca94853650888317cd6f2140466a367932e9f4181262c73138458fc6b863`.

# 완료 — 2026-12-07 온테크 AI 사용자별 주기적·예약 작업 자동 실행 및 60종 풍부한 감정 표현 확장 (v1.15.56)

- 공식 루트: `D:\OnMakeSrc\OnTechChat`. 서버 `1.15.56` / 트레이 `1.15.56` / Android `1.8.15` (`versionCode 195`).
- **1) 사용자별 주기적·예약 작업 자동 실행** (`server/ai_schedules.go`, `server/store.go`, `server/agent_planner.go`, `server/agent_jobs.go`, `server/app.go`, `server/web/messenger.js`, `server/web/messenger.css`, `server/ai_schedules_test.go`):
  - 암호화 영속 저장소(`State.AISchedules`)에 사용자별 예약·주기적 작업 저장(재시작/재부팅 후 유지, 사용자당 최대 20개, 최소 반복 간격 5분, 타 사용자 완전 격리).
  - 지원 주기(KST 기준): `interval`(N분/N시간마다), `daily`(매일 HH:MM), `weekdays`(평일 HH:MM), `weekly`(지정 요일 HH:MM), `monthly`(매달 N일 HH:MM, 말일 자동 보정), `once`(1회 예약, 실행 후 자동 비활성화).
  - AI 대화 중 자연어로 요청하면 구조화 도구 `schedule.create`, `schedule.list`, `schedule.update`, `schedule.delete`로 등록·조회·일시중지/재개·수정·삭제 가능. `AgentPersonaContext.CurrentTimeKST`를 함께 제공해 상대 시각("내일 오전 9시", "30분마다")을 정확히 계산.
  - 서버 백그라운드 워커(`aiScheduleLoop`, 15초 주기)가 실행 시각이 된 작업을 해당 사용자의 AI 대화방에 `⏰ [예약 작업 · 제목 (주기)]` 메시지로 자동 실행(`enqueueAutomaticAgentJob`), 동일 방 중복 실행 방지 및 SSE/푸시 알림 전파.
  - REST API(`GET /api/ai/schedules`, `PATCH /api/ai/schedules/{id}`, `DELETE /api/ai/schedules/{id}`) 및 온테크 AI 프로필 팝업(`showAIProfile()`) 내 **내 예약 · 주기적 작업** 목록(일시 중지/재개·삭제) 추가.
- **2) 온테크 AI 감정 표현 60종(6배 확장)** (`server/ai_persona.go`, `server/ai_friends.go`, `server/agent_planner.go`, `server/web/messenger.js`):
  - 기존 10종에서 **60종**(기쁨·긍정 12, 신남·열정 10, 호기심·집중·사색 10, 평온·여유·감성 8, 유쾌·장난·친근 8, 놀람·공감·걱정 6, 바쁨·피곤·여운 6)으로 확장.
  - 모든 감정에 전용 이모지·한국어 라벨·접속 상태 점(`online`/`working`/`busy`/`away`)을 단일 카탈로그(`aiMoodCatalog`)로 관리하고 `agentPlannerSchema`·`/api/ai/friends`(`mood_emoji`)·웹 UI(`aiMoodDisplay`)를 100% 동기화(빈 문자열 enum 없음 검증 포함).
- **검증 및 배포 파일** (실제 운영 PC에서 예약 시각 도달 시 실제 CLI 응답 및 감정 변화 확인 필요):
  - `server` 단위 테스트 15건 통과(`TestAIScheduleComputeNextRun`, `TestAIScheduleToolsIsolationAndHTTP`, `TestAIScheduleFireDueEnqueuesJobAndAdvances`, `TestAIScheduleDecodeTurnNormalizesNoneScheduleType`, `TestAIMoodCatalogAndPlannerSchemaSync`, Antigravity/Codex 스키마·에이전트·프로필 테스트 포함 `1.968s`).
  - `build.ps1 -Target Server -Validation HTTPSSetup` 통과 (payload 30개, Inno Setup `1.15.56` 검증).
  - `output/OnTechChat-Server-Setup-v1.15.56-x64.exe`: SHA256 `0805b07426f2364aec98f350db05b54c898a95d838fcbadef1026340296b37b3`.

# 완료 — 2026-12-05 단일 온테크 AI 정체성·감정·상태 통일 및 동시 요청 바쁨 양해 응답 (v1.15.55)

- 공식 루트: `D:\OnMakeSrc\OnTechChat`. 서버 `1.15.55` / 트레이 `1.15.55` / Android `1.8.15` (`versionCode 195`).
- **변경 내용** (`server/ai_persona.go`, `server/ai_friends.go`, `server/agent_jobs.go`, `server/agent_planner.go`, `server/ai_profile_test.go`):
  - **단일 온테크 AI (1명) 통일**: 아바타(`avatar_image`/`avatar_revision`), 감정(`mood`/`mood_label`), 상태 메시지(`status_message`/`live_status_message`), 작업 상태(`presence`), 정체성 노트(`identity_notes`)를 모두 단일 공유 `AIProfile(ontech-ai)`로 일원화해 모든 사용자에게 100% 동일하게 표시되도록 수정. (수동 변경·AI 자율 변경 모두 전체 접속자에게 즉시 SSE 브로드캐스트.)
  - **사용자별 대화 기억만 개별 유지**: `conversation` 및 `user_memories`만 해당 대화 상대별로 분리해 기억·응답(타 사용자 사적 대화 유출 차단).
  - **다중 사용자 동시 요청 시 바쁨 상태 브로드캐스트 및 양해 응답**:
    - AI 작업 시작(`start`)·종료(`release`) 시 `directoryChanged()`로 전체 사용자에게 실시간 `집중 중`/`바쁨` 상태 전파.
    - `AgentPersonaContext`에 `active_jobs_count`, `other_users_active`, `queued_wait_seconds`, `was_busy_delay` 추가. 여러 사용자가 동시에 요청하거나 대기 지연이 발생하면 진행 로그에 바쁨 안내를 남기고, AI가 답변 첫머리에 "다른 분들의 요청도 함께 처리하느라 조금 바빠서 응답이 조금 늦었을 수 있어요!"처럼 자연스럽게 양해를 구한 뒤 작업을 수행하도록 반영(직접 채팅 폴백 포함).
- **검증 및 배포 파일**:
  - `server` 테스트(`TestProfilePresenceAndAIProfileAvatar` 단일 아바타/상태 통일 및 동시 바쁨 지연 검증 포함 10건 `1.512s`), `build.ps1 -Target Server -Validation HTTPSSetup` 통과 (payload 30개, Inno Setup `1.15.55` 검증).
  - `output/OnTechChat-Server-Setup-v1.15.55-x64.exe`: SHA256 `89213e3bdff51c8a6e9593a808b4cb0411ce3dd4a752f8829be98e65f202afef`.

# 완료 — 2026-12-05 온테크 AI 에이전트 도구 확장 · PC 서버 GitHub 자동 업데이트 · 인증함 보관 3시간 연장 (v1.15.54)

- 공식 루트: `D:\OnMakeSrc\OnTechChat`. 서버 `1.15.54` / 트레이 `1.15.54` / Android `1.8.15` (`versionCode 195`).
- **1) 온테크 AI 에이전트 도구 확장** (`server/agent_bot_tools.go`, `server/agent_pcinfo_windows.go`, `server/agent_planner.go`, `server/agent_jobs.go`):
  - `chat.list_friends`: 활성 친구 목록(아이디·표시 이름·접속 상태·상태 메시지·위치 공유 허용 여부) 조회.
  - `chat.list_rooms` / `chat.read_messages`: 요청자가 참여 중인 대화방 목록 및 최근 메시지(최대 30건, 삭제·만료·인증 메시지 제외, 본인 삭제 경계 준수) 조회.
  - `chat.send_message`: 사용자의 명시적 요청 시 친구(1:1 대화방 자동 열기) 또는 참여 중인 그룹 채팅방으로 메시지 직접 전송(실시간 SSE/푸시 알림 및 감사 로그 기록).
  - `location.check_user`: 위치 공유를 허용한 친구(또는 본인)의 최근 1~48시간 공유 위치 확인(기존 `historyGrantActive` + `grantAllowsRequester` 권한 검증 동일 적용, 관리자 우회 불가).
  - `web.fetch`: 공개 `http`/`https` 웹페이지·API 조회(루프백·사설망·링크로컬·CGNAT·리디렉션 SSRF 차단, HTML 본문 추출).
  - `pc.system_info`: 관리자 전용 읽기 전용 서버 PC 상태(호스트명·CPU·메모리·디스크·접속자·HTTPS·트레이 브리지 상태) 조회. 기존 작업공간(`workspace.*`/`build.run`/`program.run`)·등록 프로그램(`host_program.action`) 도구 유지.
- **2) PC 서버 GitHub 자동 업데이트** (`installer/auto_update_windows.go`, `installer/main_windows.go`, `server/server_auto_update.go`, `server/web/settings.js`, `tray/main_windows.go`):
  - 설치/업데이트 시 `SYSTEM` 권한 Windows 예약 작업(`OnTechChatServerAutoUpdate`, 30분 주기)을 자동 등록하고 제거 시 함께 정리.
  - `--auto-update-check`가 GitHub 정식 최신 릴리스(`OnTechnologyCo/OnTechChat`)를 확인해 더 높은 SemVer 버전이 있으면 `OnTechChat-Server-Setup-v<ver>-x64.exe`와 `SHA256SUMS.txt`를 다운로드 → SHA-256 상수시간 비교 + PE 헤더 검증 후 무인 설치(`/VERYSILENT /SUPPRESSMSGBOXES /NORESTART /SP-`) 수행(기존 설정·데이터·인증서 보존).
  - 서버 설정 → 일반에서 자동 업데이트 켜기/끄기 및 `서버 업데이트 지금 확인`(`GET/POST /api/settings/server-update`), 트레이 우클릭 메뉴 `서버 업데이트 확인…`(`--auto-update-now`) 제공. (Android 앱은 기존과 동일하게 Play 스토어 전용 유지.)
- **3) 인증함 인증 메시지 보관 시간 3시간(180분) 연장** (`server/config.go`, `server/settings_storage.go`, `server/web/settings.js`, `server/web/app.js`):
  - 기본값 `auth_retention_minutes` 및 `mail.max_age_minutes`를 `15분 → 180분(3시간)`으로 변경하고 허용 범위를 `1~1440분(24시간)`으로 확장.
  - 기존 15분 기본값을 사용 중이던 서버 설정은 시작/업데이트 시 1회 자동 `180분`으로 상향(관리자가 별도 설정한 값은 보존). 웹 UI 남은 시간 표시도 `시간/분/초` 형식으로 개선.
- **검증 및 배포 파일** (실제 운영 PC 설치 후 예약 작업·자동 업데이트·AI 에이전트 대화 확인 필요):
  - `server` 테스트(`TestAgentBotToolsChatLocationWebAndPCInfo`, `TestAuthRetention3HoursAndAutoUpdateSemVer`, Antigravity/Agent/Settings 테스트 전체 통과), `tray` 전체 테스트(`1.843s`), `installer` 테스트(`TestInstallerAutoUpdateHelpers` 포함 전체 통과), `build.ps1 -Target Server -Validation HTTPSSetup` 통과 (payload 30개, Inno Setup `1.15.54` 검증).
  - `output/OnTechChat-Server-Setup-v1.15.54-x64.exe`: SHA256 `ff108b507a12b6f8590eefea9c5530a1f1064aa673502e021dc817dd664ab314`.

# 완료 — 2026-12-05 Antigravity CLI AI 대화 실패(Gemini 빈 문자열 enum 스키마 400 거부) 수정 (v1.15.53)

- 공식 루트: `D:\OnMakeSrc\OnTechChat`. 서버 `1.15.53` / 트레이 `1.15.53` / Android `1.8.15` (`versionCode 195`).
- **원인 (설정 테스트는 성공하는데 실제 AI 대화만 실패하던 문제)**:
  1. `v1.15.48`~`v1.15.49`에서 추가된 `agentPlannerSchema`의 `ai_avatar_action`·`ai_mood` enum에 빈 문자열 `""`가 포함되어 있었고, Gemini 백엔드(`Antigravity CLI`)는 JSON Schema `enum` 내 빈 문자열을 `INVALID_ARGUMENT (code 400): enum[0]: cannot be empty`로 거부함. 설정의 '실제 호출 테스트'는 `--json-schema`를 전달하지 않아 성공했으나, 실제 AI 채팅은 `agentPlannerSchema`를 사용해 매번 실패.
  2. `server/ai_antigravity.go`: `AGY_ERROR:` 줄을 파싱하지 못해 `init` 이벤트 stdout까지 오류 텍스트로 섞여 오분류할 수 있었음.
- **수정 내용**:
  - `server/agent_planner.go`: `agentPlannerSchema`의 `ai_avatar_action`·`ai_mood` enum에서 `""`를 제거하고 `"none"`으로 교체, `decodeAgentTurn`에서 `"none"`과 `""`를 동일하게 변경 없음으로 정규화(Antigravity/Codex/Claude 호환).
  - `server/ai_antigravity.go`: `extractAntigravityErrorText`가 `AGY_ERROR:` JSON의 `short_error`와 비-JSON stderr만 우선 추출하도록 개선하고, `INVALID_ARGUMENT`/`cannot be empty` 스키마 거부를 `AGENT_PLANNER_SCHEMA`(직접 채팅 폴백 가능)로 분류.
  - `server/ai_antigravity_test.go`: `agentPlannerSchema`·`codexAgentSchema()` 전체에 빈 문자열 enum이 없음을 검증하는 회귀 테스트와 `AGY_ERROR` 파싱 테스트 추가.
- **검증 및 배포 파일**:
  - 실제 PC의 `agy.exe`로 수정된 `--json-schema` 직접 실행 검증 (`EXIT: 0`, `status: SUCCESS`, `structured_output` 정상 반환).
  - `build.ps1 -Target Server -Validation Core` 전체 통과 (`ontechdev.com/ontechchat/server` + `installer` 테스트 통과, payload 30개, Inno Setup `1.15.53` 검증).
  - `output/OnTechChat-Server-Setup-v1.15.53-x64.exe`: SHA256 `7e42e24cac14b8a04dfca2b9b573a5009f1b93ceb3d3cf64a826fe4ae4d85dba`.

# 완료 — 2026-12-05 HTTPS 서버에서 트레이 로컬 AI CLI 브리지 등록 실패(Antigravity 로그인 오인 오류) 수정 (v1.15.52)

- 공식 루트: `D:\OnMakeSrc\OnTechChat`. 서버 `1.15.52` / 트레이 `1.15.52` / Android `1.8.15` (`versionCode 195`).
- **원인 (PC에 agy 로그인이 되어 있는데도 `Antigravity CLI 로그인이 필요합니다` 오류가 뜨던 문제)**:
  1. `tray/cli_bridge_windows.go`: HTTPS 서버(`tray-endpoint.json`이 `https://127.0.0.1:<포트>/`)에 브리지 등록 요청을 보낼 때 기본 `http.Client`가 도메인/자체서명 인증서 불일치(`x509`)로 실패해 트레이 브리지가 서버에 등록되지 못했고, 서버가 `LocalService` 계정으로 `agy.exe`를 직접 실행하면서 로그인 없음 오류가 발생.
  2. `server/app.go`: `validHost`가 기본 포트(`80`/`443`)에서 HTTP 클라이언트가 `:443`을 생략한 `Host: 127.0.0.1`을 거부(`403`)할 수 있었음.
  3. `server/ai_antigravity.go`: 단순 `"login"` 단어 포함만으로 로그인 오류로 오분류하고, 트레이 브리지 미연결 시에도 서비스 계정 폴백 사실을 안내하지 않았음.
- **수정 내용**:
  - `tray/cli_bridge_windows.go`: 루프백(`127.0.0.1`/`[::1]`)으로 검증된 서버 등록 전용 `newLoopbackBridgeClient()`(`TLS InsecureSkipVerify` + 리디렉션 차단 + 256비트 `X-OnTech-Bridge-Secret` 인증) 추가 및 실패 시 `tray-endpoint.json` 재조회 지원.
  - `server/app.go`: `validHost`에서 `80`/`443` 포트의 포트 생략 루프백 Host(`127.0.0.1`, `localhost`, `[::1]`) 허용.
  - `server/ai_antigravity.go`: 인증 오류 판정 정교화 및 트레이 브리지 미연결 시 명확한 한국어 진단 문구 제공.
- **검증 및 배포 파일** (실제 PC HTTPS 운영 환경 확인은 설치 후 검증 필요):
  - `tray` 전체 테스트(`TestTrayCLIBridgeRegistersOverSelfSignedLoopbackHTTPS` 포함, `2.064s`), `server` Antigravity·CLI 테스트 9건(`1.058s`), `build.ps1 -Target Server -Validation HTTPSSetup` 통과 (payload 30개, Inno Setup `1.15.52` 검증).
  - `output/OnTechChat-Server-Setup-v1.15.52-x64.exe`: `34417664` bytes / SHA256 `a74e6a107eb275170158663599838a3e2cc9a4cecedd7928645fa7c2000832b3`.

# 완료 — 2026-12-05 Android 기본 서버 주소 빈칸화 및 Antigravity CLI 모델·추론 거부 자동 복구 (v1.15.51 / Android 1.8.15)

- 공식 루트: `D:\OnMakeSrc\OnTechChat`. 서버 `1.15.51` / 트레이 `1.15.51` / Android `1.8.15` (`versionCode 195`).
- **Android 앱 기본 서버 주소 하드코딩 제거** (`android/OnTechChat/MainActivity.cs`):
  - 하드코딩된 `https://175.119.187.91:49333` 및 `기본 서버 주소 사용` 버튼을 제거하여, 처음 실행 시 서버 주소 입력칸이 빈칸으로 시작하도록 수정.
- **Antigravity CLI 모델·추론 강도 거부 오류 수정 및 자동 복구** (`server/ai_antigravity.go`, `server/ai_antigravity_test.go`):
  - `antigravityModelHasEffortSuffix`: `-high` 형식뿐 아니라 `agy models`에 표시되는 괄호 표기 `(High)`/`(Medium)`/`(Low)`/`(XHigh)`/`(Max)`도 감지해 `--effort` 중복 전달 방지.
  - `extractAntigravityErrorText` + `antigravityFailure`: `init` JSON의 `"model"` 필드 등 단순 `"model"` 단어 포함만으로 `AI_CLI_MODEL_REJECTED`로 오분류하던 버그를 수정하고 실제 오류 메시지(`result.error`) 기준으로 정확히 분류(`AI_RATE_LIMITED` 포함).
  - `runAntigravity`: 모델/추론 거부가 발생하면 ① `--effort` 생략 재시도 → ② `default` 모델 자동 폴백 재시도를 수행해 구 모델명·추론 설정이 남아 있어도 대화가 끊기지 않도록 보강.
- **Google Play Console 내부 테스트 출시 완료 (`195 / 1.8.15`)**:
  - `output/OnTechChat-v1.8.15-play.aab` 업로드 및 즉시 게시 완료(`내부 테스터에게 제공됨`, 활성 테스터 5명, 참여 링크 `https://play.google.com/apps/internaltest/4699958691080695265`).
  - 사용자 지시: Android 앱 변경 시 항상 Google Play Console 내부 테스트까지 최신 버전으로 함께 업데이트한다.
- **검증 및 배포 파일** (실제 PC 설치 및 휴대전화 Play 스토어 업로드는 배포 후 확인 필요):
  - `server` Antigravity·CLI 테스트(`TestAntigravityModelEffortFallbackAndFailureClassification` 포함 9건 통과), `android/Tests` 202건 + `NotificationPolicy.Tests` 22건 통과.
  - `build.ps1 -Target Android`, `-Target PlayStore`, `-Target Server -Validation HTTPSSetup` 모두 통과.
  - `output/OnTechChat-Server-Setup-v1.15.51-x64.exe`: `34415835` bytes / SHA256 `8f964352d1d3f7122efaf06cee9763028a6f9d8016d11153bea8b4f7475bdf31`.
  - `output/OnTechChat-v1.8.15-arm64.apk`: `28495452` bytes / SHA256 `09e40fd0165386356277ffa69734f5cebb7c94764e2484a21953e38c53d7f3fc`.
  - `output/OnTechChat-v1.8.15-play.aab`: `28319610` bytes / SHA256 `66e840309cd53ee36acecf5a5734ac66cabdfba5f3931ef96217cc2a1072fc36` (`REQUEST_INSTALL_PACKAGES` 없음 검증).

# 완료 — 2026-12-05 실시간 SSE '연결 복구 중' 반복 끊김 원인 수정 (v1.15.50)

- 공식 루트: `D:\OnMakeSrc\OnTechChat`. 서버 `1.15.50` / 트레이 `1.15.50` / Android `1.8.14` (`versionCode 194`).
- **원인 분석**:
  1. `server/chat.go`: `send()`에서 `rc.SetWriteDeadline(time.Now().Add(10s))`를 설정한 뒤 해제(`time.Time{}`)하지 않고 20초 하트비트를 대기해, HTTPS(HTTP/2) 및 장기 스트림에서 10초 뒤 `i/o timeout`으로 SSE가 반복 종료됨.
  2. `server/main.go` / `server/auto_https.go`: `http.Server`의 `ReadTimeout: 90s`가 SSE 스트림에서 해제되지 않아 90초마다 연결이 끊어짐.
  3. `server/app.go`: 사용자당 SSE 상한(8개) 도달 시 `429`를 반환해 `EventSource`가 영구 `CLOSED` 상태에 빠질 수 있었음.
  4. `server/web/messenger.js`: `EventSource.onerror` 즉시 `'연결 복구 중'`을 표시해 일시적 네트워크 전환에도 문구가 깜빡였고, `CLOSED` 상태 자동 재연결 및 포그라운드 복귀(`visibilitychange`/`online`) 점검이 없었음.
- **수정 내용**:
  - `server/chat.go`, `server/messenger.go`: SSE 진입 시 `SetReadDeadline(time.Time{})`·`SetWriteDeadline(time.Time{})` 해제, 각 전송 직후 WriteDeadline 즉시 해제, `retry: 2000` 및 15초 하트비트 적용, 접속/해제 알림은 본인 제외(`directoryChangedExcept`)로 중복 `sync` 제거.
  - `server/app.go`: 사용자당 상한(12개) 도달 시 `429` 대신 가장 오래된 유휴 채널을 정리·교체해 새 연결이 항상 성립하도록 수정.
  - `server/web/messenger.js`: 4초 유예 후에만 `'연결 복구 중'` 표시(깜빡임 방지), `EventSource.CLOSED` 시 지수 백오프(2s→4s→8s→10s) 자동 재연결, 탭/앱 복귀(`visibilitychange`)·네트워크 복구(`online`) 시 즉시 연결 점검·복구.
- **검증 및 배포 파일** (실제 운영 HTTPS/모바일 장시간 유지 확인은 설치 후 검증 필요):
  - `node --check server/web/messenger.js`, `server` SSE·프로필·메신저 테스트(`TestSSESurvivesServerReadTimeoutAndEvictsStaleSubscribers`, `TestSSERealtimeAndLogout` 포함 10건 통과, `6.877s`), `build.ps1 -Target Server -Validation HTTPSSetup` 통과 (payload 30개, Inno Setup `1.15.50` 검증).
  - `output/OnTechChat-Server-Setup-v1.15.50-x64.exe`: `34416249` bytes / SHA256 `553df9dcb3baab11274ceaaaa0315ca1640b43fbae77fd08a0eb542eeaf9c7d1`.

# 완료 — 2026-12-05 온테크 AI 자율 정체성·기억·감정 상태표시 및 자율 프로필 이미지 변경 (v1.15.49)

- 공식 루트: `D:\OnMakeSrc\OnTechChat`. 서버 `1.15.49` / 트레이 `1.15.49` / Android `1.8.14` (`versionCode 194`).
- **온테크 AI 정체성·학습 기억 시스템 (개인정보 격리 + 공용 배움)** (`server/ai_persona.go`, `server/ai_friends.go`, `server/store.go`, `server/agent_planner.go`, `server/agent_jobs.go`):
  - **공용 정체성·배움 (`AIProfile.IdentityNotes`, 최대 24개)**: 여러 사람과의 대화·작업에서 얻은 온테크 AI만의 일하는 방식·교훈·정체성을 비식별 1줄로 누적 기억. 이메일·비밀번호·토큰·인증번호 등 민감 문자열은 서버 측 `sanitizeSharedMemoryNote`가 자동 차단.
  - **사용자별 개인 기억 (`User.AIMemoryNotes`, 최대 20개)**: 각 사용자 고유의 작업 스타일·선호·맥락을 사용자별로 완전 격리해 보관(타 사용자 문맥에 절대 혼입되지 않음), `DELETE /api/ai/memories?scope=user`로 본인이 언제든 삭제 가능.
- **감정이 있는 듯한 살아있는 AI 상태표시 (`ai_mood` + `ai_status_message` + 실시간 활동/유휴 반영)**:
  - AI가 대화 맥락·최근 1시간 작업량(`recent_requests_1h`)·유휴 시간(`idle_minutes`)을 참고해 스스로 감정(`happy` 기쁨 · `excited` 신남 · `focused` 집중 · `busy` 바쁨 · `tired` 피곤 · `bored` 심심 · `curious` 호기심 · `calm` 평온 · `proud` 뿌듯 · `thoughtful` 사색)과 짧은 한국어 상태 한 줄을 갱신.
  - 동시 작업 2건 이상 시 `⚡ 바쁨`, 작업 진행 중 `🔥 집중 중`, 3시간 이상 대화가 없으면 자연스럽게 `🥱 심심`으로 전환.
- **AI 스스로 판단해 프로필 이미지 생성·변경 허용 (기본 ON)**:
  - `AIProfile.AutonomousAvatarOff` 기본 `false`(허용). AI가 기분·정체성 변화나 사용자 요청에 따라 기본 이미지 생성 도구로 정사각형 아이콘을 생성해 `ai_avatar_action: "apply_generated"`로 스스로 프로필 이미지를 변경하면 160×160 JPEG로 변환해 전체 사용자에게 실시간 반영(`directoryChanged`). 최고관리자는 `AI 프로필 편집`에서 허용 여부 토글 가능.
- **UI** (`server/web/messenger.js`, `server/web/messenger.css`):
  - AI 대화 탭·채팅방 헤더·온테크 AI 프로필 팝업에 실시간 감정 배지(`😊 기쁨`, `⚡ 바쁨`, `🥱 심심`, `✨ 뿌듯` 등)와 AI 상태 한 줄, `온테크 AI의 정체성 · 배움`, `나와 함께 기억한 내용`(비우기 버튼 포함) 표시.
- **검증 및 배포 파일** (실제 PC 설치 후 실시간 대화 확인은 설치 후 검증 필요):
  - `node --check server/web/messenger.js`, `server` 테스트(`TestProfilePresenceAndAIProfileAvatar` 포함 21건 통과, `9.195s`), `build.ps1 -Target Server -Validation HTTPSSetup` 통과 (payload 30개, Inno Setup `1.15.49` 검증).
  - `output/OnTechChat-Server-Setup-v1.15.49-x64.exe`: `34413767` bytes / SHA256 `e700bc1629f66ca995854c82307385b5b8da3e2200d05c0d6bf7c463292b51fd`.

# 완료 — 2026-12-05 GitHub 업데이트 제거(Play 스토어 전용), 프로필 접속 상태표시, AI 프로필 아이콘 변경(직접 선택 + AI 스스로 변경) (v1.15.48 / Android 1.8.14)

- 공식 루트: `D:\OnMakeSrc\OnTechChat`. 서버 `1.15.48` / 트레이 `1.15.48` / Android `1.8.14` (`versionCode 194`).
- **GitHub 업데이트 기능·버튼 삭제 (Play 스토어 전용 업데이트)**:
  - `server/github_updates.go`, `server/github_updates_test.go`, `android/OnTechChat/Core/GitHubUpdates.cs`, `android/Tests/GitHubUpdateTests.cs` 삭제.
  - `server/app.go`: `GET /api/app-updates/github` 및 `releaseUpdates` 캐시 제거.
  - `server/web/index.html`, `server/web/messenger.js`, `server/web/settings.js`: 메뉴의 `GitHub 업데이트 · 설치 파일` 버튼과 `서버 설정 → 업데이트` 탭 제거. `앱 업데이트 확인` 버튼은 Google Play 스토어(`market://details?id=com.ontechdev.chat` / 웹 fallback)만 열도록 정리.
  - `android/OnTechChat/AppUpdates.cs`, `android/OnTechChat/MainActivity.cs`: 모든 빌드에서 GitHub APK 다운로드·설치 로직을 제거하고 Play 스토어 업데이트 화면만 열도록 단순화.
- **프로필 접속 상태표시 (사용자 + AI)**:
  - `server/store.go`, `server/app.go`, `server/chat.go`, `server/messenger.go`: `User.PresenceStatus`(`auto` / `away` / `busy` / `offline`) 및 SSE `Hub` 실시간 접속 상태(`isOnline` 0↔1 전환 시 `directoryChanged`) 구현. `GET /api/me`, `GET /api/friends`, `GET /api/profile`, `PATCH /api/profile`, `GET /api/rooms` peer에 `presence`·`presence_status` 포함.
  - `server/web/messenger.js`, `server/web/messenger.css`: 친구 목록·내 프로필·1:1 채팅 목록·채팅방 헤더·프로필 팝업 아바타 우측 하단에 상태 점(초록 온라인 / 노랑 자리비움 / 빨강 바쁨 / 파랑 AI 응답 중 / 회색 오프라인)과 상태 배지 표시, 프로필 편집에서 접속 상태 선택 지원.
- **온테크 AI 프로필 아이콘 변경 (직접 이미지 선택 + AI 스스로 변경) 및 AI 상태메시지**:
  - `server/ai_friends.go`, `server/messenger.go`, `server/app.go`: 사용자별 격리 저장(`User.AIAvatarImage`, `AIAvatarRevision`, `AIStatusMessage`), `GET /api/ai/avatar`, `PATCH /api/ai/profile`, 서버 측 자동 정사각형 중앙 크롭·리사이즈(`resizeAvatarFromBytes`, 160×160 JPEG ≤ 45KB) 구현.
  - `server/agent_planner.go`, `server/agent_jobs.go`: `AgentPlannerTurn.AIAvatarAction` (`""` / `"apply_generated"` / `"reset"`) 및 폴백 감지(`detectFallbackAIAvatarAction`) 추가 — AI 대화창에서 아이콘 변경을 요청하면 이미지 생성 도구로 이미지를 생성(또는 최근 첨부 이미지 사용)해 자동으로 AI 프로필 아이콘에 적용·실시간 반영.
  - `server/web/messenger.js`: AI 대화 탭 `아이콘` 버튼, AI 채팅방 헤더 클릭(`showAIProfile`), AI 방 메뉴에서 직접 이미지 선택·기본 복원·AI 상태메시지 편집·`AI가 스스로 아이콘 만들어 바꾸기` 원클릭 요청 지원.
- **검증 및 배포 파일** (실제 PC 설치 및 휴대전화 Play 스토어 업로드는 배포 후 확인 필요):
  - `node --check` (`messenger.js`, `settings.js`), `server` 테스트(`TestProfilePresenceAndAIProfileAvatar` 포함 17건 통과, `6.204s`), `android/Tests` 202건 + `NotificationPolicy.Tests` 22건 통과.
  - `build.ps1 -Target Android`, `-Target PlayStore`, `-Target Server -Validation HTTPSSetup` 모두 통과.
  - `output/OnTechChat-Server-Setup-v1.15.48-x64.exe`: `34408317` bytes / SHA256 `c9790bc67750f51d43006f8a8959beeeda8b1bf7522fb3c9e4569d5ae165d1b1`.
  - `output/OnTechChat-v1.8.14-arm64.apk`: `28495452` bytes / SHA256 `c4aea972989e07df673b98fdc3e22beee34ad016e52d64ef36dcf96868b7a31b`.
  - `output/OnTechChat-v1.8.14-play.aab`: `28319794` bytes / SHA256 `66983f834a0653080d4222490a947d55341b92e0a312a5c3e76a7ccc6f4912f6` (`REQUEST_INSTALL_PACKAGES` 없음 검증).

# 완료 — 2026-12-05 Antigravity CLI 생성 이미지 채팅 첨부 전달 및 실시간 갱신 수정 (v1.15.47)

- 공식 루트: `D:\OnMakeSrc\OnTechChat`. 서버 `1.15.47` / 트레이 `1.15.47` / Android `1.8.13` (`versionCode 193`).
- **원인 및 수정 (AI가 이미지를 생성·전송했다고 답했으나 채팅창에 표시되지 않던 문제)**:
  - 실측 확인: `agy.exe`가 `image-generator` (`generate_image`)로 실제 이미지 파일을 `%USERPROFILE%\.gemini\antigravity-cli\brain\<conversation_id>\`에 생성하지만, 트레이 브리지(`tray/cli_bridge_windows.go`)·서버 브리지(`server/cli_bridge.go`)·직접 실행(`server/ai_antigravity.go`) 모두 Antigravity 생성 이미지를 수집하지 않아 `media.Generated`가 비어 있었음.
  - `tray/cli_bridge_windows.go`, `server/cli_bridge.go`, `server/ai_media.go`, `server/ai_antigravity.go`:
    - 해당 실행의 `conversation_id`(부모 및 서브에이전트 ID, 엄격 검증)에 해당하는 `brain\<convID>\` 및 임시 `workDir`에서 생성 이미지(PNG/JPEG/GIF/WebP, 심볼릭 링크·`.system_generated` 제외, 실제 이미지 헤더/크기 검증, SHA256 중복 제거, 요청당 최대 4개)를 수집해 트레이 브리지 JSON(`images`) 또는 직접 실행 경로로 전달하고 채팅 첨부 메시지로 저장하도록 구현.
  - `server/ai_media.go`: `prepareAIMedia`에서 AI가 생성해 올린 이미지 메시지(`UserID == ""` 또는 `AgentJobID`/`AIRequestID` 존재)는 다음 턴의 사용자 업로드가 아닌 `Historical: true`로 구분해, 이미지 생성 직후 다음 일반 텍스트 질문이 `AI_IMAGE_PROVIDER_UNSUPPORTED`로 막히지 않도록 수정.
  - `server/agent_jobs.go`: `finishSuccess` 완료 직후 `m.app.changed(q.RoomID)`를 호출해 AI 답변과 생성 이미지가 새로고침 없이 채팅창에 즉시 표시되도록 수정.
  - `server/agent_planner.go`: 이미지 생성 프롬프트에 Antigravity `generate_image`/`image-generator` 및 Codex `image_gen`을 명시하고, 미지원 CLI(Claude Code 등)는 생성했다고 주장하지 않도록 지침 보강.
- **Google Play Console 내부 테스트 테스터 추가 완료** (`AI MCP 내부 테스터` 총 5명, 로컬 `docs/play-store/testers.csv` 동기화, 내부 테스트 링크 `https://play.google.com/apps/internaltest/4699958691080695265`).
- **검증 및 배포 파일** (실제 PC 설치 후 채팅창 확인은 설치 후 검증 필요):
  - `server` 테스트(`TestAntigravityBridgeAndDirectImageCollection` 포함 24건 통과, `4.355s`), `tray` 테스트(`TestCollectTrayAntigravityImages` 포함 전체 통과, `1.816s`).
  - `build.ps1 -Target Server -Validation HTTPSSetup` 통과 (payload 30개, Inno Setup `1.15.47` 검증).
  - `output/OnTechChat-Server-Setup-v1.15.47-x64.exe`: `34414113` bytes / SHA256 `422145ca78cef0ee889199e42582892db19f7b66591fde1e4698681769fa6a73`.

# 완료 — 2026-12-05 로컬 AI CLI 브리지(서비스 암호 불필요) 및 CLI 무응답 방지 복구 (v1.15.46)

- 공식 루트: `D:\OnMakeSrc\OnTechChat`. 서버 `1.15.46` / 트레이 `1.15.46` / Android `1.8.13` (`versionCode 193`).
- **트레이 로컬 AI CLI 브리지 (AgentCLIHub 방식 — Windows 서비스 계정·암호 불필요)**:
  - `server/cli_bridge.go`, `tray/cli_bridge_windows.go`, `installer/cli_bridge_windows.go`, `server/app.go`, `server/ai_provider.go`, `server/ai_chat.go`, `server/ai_friends.go`, `server/web/settings.js`, `tray/main_windows.go`, `installer/main_windows.go`:
  - Windows 서비스(`NT AUTHORITY\LocalService`)와 데이터 폴더(`private\`) ACL은 그대로 유지하면서, 로그인한 데스크톱 사용자 세션의 트레이 프로세스가 `127.0.0.1` 루프백 전용 브리지로 `Antigravity CLI (agy.exe)`·`Claude Code CLI (claude.exe/claude.cmd)`를 직접 실행하도록 구현.
  - 설치·업데이트 시 탐색기(Explorer) 토큰에서 로그인 사용자 SID를 읽어 `C:\ProgramData\OnTechChatServer\cli-bridge\config.json`을 자동 생성(이미 사용자가 명시적으로 해제한 `{"enabled":false}` 상태는 보존), 보호된 SDDL로 `SYSTEM`·`Administrators`·서비스 SID·해당 로그인 사용자 SID만 읽기 허용.
  - 서버↔트레이 등록(`POST /api/internal/cli-bridge/register`)과 실행 호출 모두 루프백 전용·상수 시간 공유 비밀키(`X-OnTech-Bridge-Secret`)·CSRF 헤더(`X-OnTech-Request: 1`)·허용 provider 화이트리스트(`antigravity_cli`, `claude_cli`)·빈 임시 작업 디렉터리 격리·취소 시 프로세스 트리 종료를 적용.
  - 트레이 메뉴에서 `로컬 AI CLI 연결 (Antigravity·Claude)…` / `✓ 로컬 AI CLI 연결됨 (해제…)`로 언제든 연결·해제 가능.
- **CLI 사용 시 간헐적 무응답·빈 응답 방지**:
  - `server/ai_antigravity.go`: `parseAntigravityResponse`가 스트리밍 `step_update.text_delta`(`agent_response`)를 누적 보관해 `result.response`가 비었거나 `result` 이벤트가 누락돼도 실제 답변을 복구.
  - `server/agent_planner.go`: `decodeAgentTurn`이 마크다운 코드펜스(` ```json ... ``` `)를 제거하고, JSON이 아닌 일반 대화 텍스트를 그대로 최종 답변(`AgentPlannerTurn{Final: text}`)으로 수용(JSON 객체의 미허용·특권 필드 거부는 그대로 유지).
  - `server/agent_jobs.go`: 자동(`auto`) 모드 첫 턴에서 CLI 플래너 JSON 스키마 파싱 실패·빈 응답·도구 미호출 등 복구 가능한 오류가 발생하면 스키마 없는 일반 대화 실행(`m.app.aiExecutor.Execute`)으로 자동 폴백해 답변이 누락되지 않도록 보강.
- **검증 및 배포 파일** (실제 타 PC 설치·로그인 세션 실행은 별도 실PC 검증 필요):
  - `server` 단위 테스트(`TestCLI|TestAntigravity|TestAgentPlanner|TestAgentTool|TestAIAutomatic`, 신규 `TestCLIBridgeRegistrationAuthAndExecution`·`TestCLIResponseResilience` 포함) 통과(`3.790s`), `installer` 핵심 테스트 통과(`0.491s`), `tray` 전체 테스트 통과(`1.788s`), `node --check server/web/settings.js` 통과.
  - `build.ps1 -Target Server -Validation HTTPSSetup` 통과 (payload 30개, Inno Setup `1.15.46` 검증).
  - `output/OnTechChat-Server-Setup-v1.15.46-x64.exe`: `34408918` bytes / SHA256 `507d54323290f5f49204003b99dc7642e39d3023b67000641a25ab9761f4975a`.

# 완료 — 2026-12-05 이전 이미지 첨부 간섭 수정 및 새 AI 대화 원클릭 시작 (v1.15.45)

- 공식 루트: `D:\OnMakeSrc\OnTechChat`. 서버 `1.15.45` / 트레이 `1.15.45` / Android `1.8.13` (`versionCode 193`).
- **이전 이미지가 일반 텍스트 AI 대화를 막던 버그 수정** (`server/ai_media.go`, `server/ai_antigravity_test.go`):
  - `prepareAIMedia`가 최근 24개 메시지 중 이전 턴의 이미지 첨부까지 현재 턴과 구분 없이 `requireCLIImageSupport`에 넘겨, 과거에 이미지를 한 번이라도 보낸 AI 방에서 Antigravity/Claude CLI 텍스트 대화가 `AI_IMAGE_PROVIDER_UNSUPPORTED`로 실패하던 문제를 수정.
  - 이전 턴의 첨부를 `Historical: true`로 구분해 **이번 턴에 새로 이미지를 첨부한 경우에만** 미지원 안내를 반환하고, 일반 텍스트 질문은 정상 동작하도록 수정.
- **새 AI 대화 설정 팝업 제거 → 즉시 새 대화 시작** (`server/web/messenger.js`):
  - `새 AI 대화 시작` 클릭 시 모델·추론 선택 팝업 없이 서버 설정의 기본 모델·추론 강도로 새 AI 대화방을 바로 생성하고 열도록 변경.
- **검증 및 배포 파일**:
  - `node --check server/web/messenger.js`, `server` AI/첨부 테스트 7건 통과, `build.ps1 -Target Server -Validation HTTPSSetup` 통과 (payload 30개, Inno Setup `1.15.45` 검증).
  - `output/OnTechChat-Server-Setup-v1.15.45-x64.exe`: `34390198` bytes / SHA256 `4f2db41843989fd43243a2202c9e166026eec5a2554ff357a03a8513c93500ea`.

# 완료 — 2026-12-05 설치 파일 교체 Access Denied 해결 (SCM PID 트리 종료 + 인플레이스 교체 폴백, v1.15.44)

- 공식 루트: `D:\OnMakeSrc\OnTechChat`. 서버 `1.15.44` / 트레이 `1.15.44` / Android `1.8.13` (`versionCode 193`).
- **설치 단계 `프로그램 파일 교체` `rename C:\Program Files\OnTechChatServer: Access is denied` 해결**:
  - `installer/windows_api.go`: `QueryServiceStatusEx`로 SCM이 관리하는 정확한 서비스 PID를 조회(`queryServicePID`).
  - `installer/lifecycle_windows.go`, `installer/main_windows.go`:
    - 경로 검증된 소유 PID 종료 시 `taskkill.exe /PID <pid> /T /F`로 자식 프로세스 트리까지 정리(이미지 이름 `/IM` 사용 금지 규칙 준수).
    - Windows 탐색기·터미널·아이콘 캐시·보안 프로그램 등이 `C:\Program Files\OnTechChatServer` 폴더 핸들을 열어둬 최상위 디렉터리 `os.Rename`이 `Access is denied`로 실패하더라도, 자동으로 개별 파일 단위 백업·교체(`replaceProgramInPlace`) 및 동일 파일 잠금 우회로 전환하고 실패 시 인플레이스 롤백(`restoreProgramBackup`)까지 지원.
- **검증 및 배포 파일**:
  - 실제 Windows 디렉터리 잠금 회귀 테스트(`TestReplaceProgramSucceedsWhenDirectoryHandleLocked`) 포함 `installer` 프로세스·교체·복원 테스트 통과(`12.855s`).
  - `build.ps1 -Target Server -Validation HTTPSSetup` 통과 (payload 30개, Inno Setup `1.15.44` 검증).
  - `output/OnTechChat-Server-Setup-v1.15.44-x64.exe`: `34391385` bytes / SHA256 `9e2e9c66528df9180dfe77cfd3ddbd5e5c099651bf3742955e80352681b67a0d`.

# 완료 — 2026-12-05 AI 대화 전송 버튼 비활성화 수정 (v1.15.43)

- 공식 루트: `D:\OnMakeSrc\OnTechChat`. 서버 `1.15.43` / 트레이 `1.15.43` / Android `1.8.13` (`versionCode 193`).
- **AI 대화 전송 버튼 수정** (`server/web/composer.js`):
  - `composerCanSend()`가 `effectiveAIModel(r)` 대신 구 `aiModel(r.ai_model_id)`를 검사해 기존 AI 방에서 입력해도 `#send-button`이 비활성화되던 버그를 수정.
  - `syncComposer()`에서 서버에 사용 가능한 AI 모델이 없을 때 `#composer-status`에 한국어 사유(`aiFriends[0].unavailable_reason`)를 입력창 바로 위에 표시하도록 보강.
- **검증 및 배포 파일**:
  - `node --check server/web/composer.js`, `build.ps1 -Target Server -Validation HTTPSSetup` 통과 (payload 30개, Inno Setup `1.15.43` 검증).
  - `output/OnTechChat-Server-Setup-v1.15.43-x64.exe`: `34384144` bytes / SHA256 `2e1cd0c61e998fe96773f3da4a277d14b5afa78a1c6263dd71eb84131e887e24`.

# 완료 — 2026-12-05 Antigravity CLI 모델·추론 충돌 수정 및 트레이 메뉴 정리 (v1.15.42)

- 공식 루트: `D:\OnMakeSrc\OnTechChat`. 서버 `1.15.42` / 트레이 `1.15.42` / Android `1.8.13` (`versionCode 193`).
- **Antigravity CLI (`agy`) 호환성 수정**:
  - `server/ai_antigravity.go`: `-low`/`-medium`/`-high`/`-xhigh`/`-max` 접미사가 포함된 모델에 `--effort`를 함께 넘길 때 `agy`가 `conflicts with --effort=...` 오류를 내는 문제를 수정(접미사 모델은 `--effort` 생략).
  - 모델명이 `default`이면 `--model` 인자를 생략해 각 계정의 기본 `agy` 모델을 자동 사용하도록 지원.
  - `server/web/settings.js`: Antigravity 기본 모델을 `default`로 설정하고 프리셋 선택·직접 입력(`<datalist>`) 지원, 고급 설정에 서비스 실행 계정(`LocalService` vs 로그인 계정) 안내 추가.
- **트레이 메뉴 정리** (`tray/main_windows.go`, `tray/model.go`, `installer/service_account_windows.go`):
  - 트레이 버전을 `1.15.17` → `1.15.42`로 동기화하고 상단 상태 줄에 버전을 함께 표시.
  - 중복된 `서버 상태 확인` 항목을 정리하고 4개 그룹(열기 / 서버 제어 / AI·방화벽 / 트레이 닫기)으로 구분선 배치.
  - `고급: 서비스 실행 계정…` → `AI 서비스 계정 설정…`으로 명칭을 명확히 하고 Antigravity(agy)·Claude Code·Codex 안내 반영.
- **검증 및 배포 파일**:
  - `server` Antigravity 단위 테스트 5건, `tray` 전체 단위 테스트 통과, `node --check settings.js`, `build.ps1 -Target Server -Validation HTTPSSetup` 통과 (payload 30개, Inno Setup `1.15.42` 검증).
  - `output/OnTechChat-Server-Setup-v1.15.42-x64.exe`: `34383409` bytes / SHA256 `ccb7e8a935bc6ec142366fc7131e19672d2940de6ae55c537616a0b6b915a298`.

# 완료 — 2026-12-05 INI 가져오기·RemoteControl 제거 및 AI 대화방 입력창 수정 (v1.15.41)

- 공식 루트: `D:\OnMakeSrc\OnTechChat`. 서버 `1.15.41` / Android `1.8.13` (`versionCode 193`).
- **INI 가져오기 및 RemoteControl MCP 기능 완전 제거**:
  - `server/remotecontrol_agent.go`, `server/remotecontrol_config.go`, `server/remotecontrol_mcp.go`, `server/remotecontrol_test.go` 삭제.
  - `POST /api/settings/import-ini`, `POST /api/settings/test-remotecontrol` 엔드포인트 및 설정 화면의 `INI 가져오기` 탭·`RemoteControl MCP` 항목 제거(`server/web/settings.js`, `server/app.go`, `server/settings.go`, `server/settings_storage.go`, `server/agent_jobs.go`, `server/agent_planner.go`, `server/agent_projects.go`).
  - 기존 서버의 `config.json`에 `remotecontrol`·`legacy_ini` 필드가 남아 있어도 오류 없이 로드되고 저장/마이그레이션 시 자동 정리되도록 하위 호환 유지(`TestRemovedINIImportAndRemoteControlCompatibility`).
- **AI 대화방 입력창 사라짐 수정**:
  - `server/web/messenger.js`: 기존 AI 대화방에 저장된 예전 `ai_model_id`가 서버의 새 기본 모델과 다를 때 입력 폼(`#message-form`)을 숨기던 문제를 수정(`effectiveAIModel` fallback + AI 방에서 입력창 상시 표시).
  - `server/ai_chat.go`, `server/agent_jobs.go`, `server/ai_friends.go`: 기존 AI 대화방의 모델이 비활성/변경된 경우 서버의 현재 활성 기본 모델(`DefaultModelID`)로 자동 전환·동기화(`resolveAIRuntimeForRoom`, `TestAIRoomStaleModelFallsBackToActiveDefault`).
- **검증 및 배포 파일**:
  - `node --check` (`messenger.js`, `settings.js`), `server` 설정·AI·에이전트 테스트 전체 통과, `build.ps1 -Target Server -Validation HTTPSSetup` 통과 (payload 30개, Inno Setup `1.15.41` 검증).
  - `output/OnTechChat-Server-Setup-v1.15.41-x64.exe`: `34384569` bytes / SHA256 `977d56bb74a68e3ceb46c3780eb330286235856788a3f2569a59740c6524f947`.

# 완료 — 2026-12-05 하단 AI 대화 탭 즉시 활성화 수정 및 GitHub v1.15.40 릴리스

- 공식 루트: `D:\OnMakeSrc\OnTechChat`. 서버 `1.15.40` / Android `1.8.13` (`versionCode 193`).
- **하단 AI 대화 탭 활성화 수정**:
  - `server/web/messenger.js`: `isAIEnabled()`가 `aiCatalog.models.length > 0`까지 요구해 `AI 대화 사용`을 켰는데도 CLI 경로 미탐지 등으로 하단 `AI 대화` 탭 자체가 비활성화되던 문제를 `!!aiCatalog.enabled` 기준으로 수정.
  - `server/web/settings.js`: `저장 후 적용` 완료 직후 `refreshAICatalog()`·`refreshAIFriends()`를 즉시 호출해 새로고침 없이 하단 `AI 대화` 탭이 바로 활성화되도록 수정.
  - `server/ai_friends.go`: CLI 경로 미탐지/접근 거부/Codex 로그인 필요/API 키 미설정 시 AI 탭 안내 문구를 명확한 한국어로 표시.
- **검증 및 배포 파일**:
  - `node --check` (`messenger.js`, `settings.js`), `server` AI 단위 테스트 6건 통과, `build.ps1 -Target Server -Validation HTTPSSetup` 통과 (payload 30개, Inno Setup `1.15.40` 검증).
  - `output/OnTechChat-Server-Setup-v1.15.40-x64.exe`: `34403804` bytes / SHA256 `bf70721dcd1572e7ab63cf9504aab6ba22f0b9a261a01be53e33912864ffc830`.

# 완료 — 2026-12-05 설치·업데이트 시 실행 중인 서버·트레이 자동 종료 개선 및 GitHub v1.15.39 릴리스

- 공식 루트: `D:\OnMakeSrc\OnTechChat`. 서버 `1.15.39` / Android `1.8.13` (`versionCode 193`).
- **설치·업데이트 자동 종료 개선**:
  - `installer/lifecycle_windows.go`:
    - 관리자 설치기 프로세스 토큰에 `SeDebugPrivilege`를 활성화하여 `LocalService` / `SYSTEM` / 타 세션에서 실행 중인 소유 프로세스 접근 시 `Access Denied` 오류 없이 정상 종료·정리 가능하도록 수정.
    - 2단계 핸들 열기(`PROCESS_QUERY_LIMITED_INFORMATION`로 전체 경로 검증 후 일치하는 소유 프로세스에만 `PROCESS_TERMINATE|SYNCHRONIZE` 적용) 및 `ownedRuntimePath`를 설치 폴더(`p.program\...`) 전체 하위 실행 파일까지 확장(이미지 이름만으로 타 프로그램 종료 금지 규칙 유지).
    - 트레이 창 클래스(`FindWindowW`)에 정상 `WM_CLOSE`를 먼저 보내 작업표시줄 아이콘을 깔끔히 정리한 뒤 최대 5회 수렴 패스로 잔여 프로세스 종료 확인, `EnumWindows` 콜백 단일 등록으로 콜백 슬롯 누수 제거.
    - 서비스 실패 자동 복구(`sc failure`)를 업데이트 중 임시 해제하고 롤백/설치 완료 시 복구, `stopServiceWithTimeout(12s)` 적용.
    - `replaceProgramWithRetry` / `renameWithRetry`: Windows 디렉터리 일시 잠금 시 최대 20회(5초) 재시도 및 중간 재종료 콜백 실행.
  - `installer/tray_windows.go`: 트레이 시작 작업 디렉터리를 설치 폴더(`p.program`) 밖(`filepath.Dir(p.program)`)으로 변경해 불필요한 폴더 잠금 방지.
  - `installer/OnTechChat.iss`: 설치 진행 문구에 실행 중인 서버·트레이 자동 종료 안내 반영.
- **검증 및 배포 파일**:
  - `installer` 전체 Windows 회귀 테스트 26건 통과(`TestStopOnlyExactInstalledProcesses`, 신규 `TestStopInstalledSubdirProcessAndReplaceRetry` 포함, `16.523s`).
  - `build.ps1 -Target Server -Validation HTTPSSetup` 통과 (payload 30개, Inno Setup `1.15.39` 검증).
  - `output/OnTechChat-Server-Setup-v1.15.39-x64.exe`: `34402490` bytes / SHA256 `a0b382c46ec6f71f959cc29749693a762a00b8218a83baa858e6b21e8db5b159`.
  - 실제 실행 중인 운영 서버 위에서 UAC 덮어쓰기 업데이트 확인은 별도 수행 필요.

# 완료 — GitHub v1.15.38 정식 릴리스 게시 (2026-12-05 00:06 KST)

- 소스 커밋 및 태그: `e69993906cfd4ca034c19c1f70648e039e0bad06` (`main`, 태그 `v1.15.38`).
- 정식 최신 릴리스: `https://github.com/OnTechnologyCo/OnTechChat/releases/tag/v1.15.38`
- 업로드 자산 5개 공개 검증 완료 (비로그인 `/releases/latest` API·크기·SHA256·HTTP 200 일치):
  - `OnTechChat-Server-Setup-v1.15.38-x64.exe` (`34398648` bytes / SHA256 `5e63fd42634a9c73f48ea097da8f5f9405a5fa177421dd8d03cd836e9e9d1793`)
  - `OnTechChat-v1.8.13-arm64.apk` (`28503644` bytes / SHA256 `e8581b7dda022d3adc680c1b23b2b37dc8a7f0e480feb902f98deb11f44365fa`)
  - `android-update.json` (`526` bytes / SHA256 `80ef18abcfb6d431f6326a8f4fefea6bae002d8a1db470d851643f2e6dad1412`)
  - `manifest.json` (`965` bytes / SHA256 `61956480bff661cdd19d5b3cbdd60e7cd83726f5874b7ae23fac158d611c57dc`)
  - `SHA256SUMS.txt` (`389` bytes / SHA256 `29d8edaf93580729bdaaa240278c7d5933825233cb11cf4fe5c685c7d7712784`)
- 임시 `scripts/share.py` 공유 터널 종료 완료. 운영 서버 및 실기기 설치는 별도 수행 필요.

# 완료 — 2026-12-05 AI 설정 화면 간소화 및 4종 AI 연결(Antigravity · Codex · Claude Code · OpenAI API) 지원 (v1.15.38)

- 공식 루트: `D:\OnMakeSrc\OnTechChat`. 서버 `1.15.38` / Android `1.8.13` (`versionCode 193`, 변경 없음).
- **백엔드 Antigravity CLI(`antigravity_cli`) 지원 추가**:
  - `server/ai_antigravity.go` 신규 추가: `agy` CLI를 `--disable-slash-commands --sandbox --input-format stream-json --output-format stream-json --model <id> [--effort <level>] [--json-schema <path>]`로 실행하고 NDJSON 스트림(`init.model`, `result.status/response/structured_output/error`) 파싱 및 오류 분류(`AI_CLI_AUTH_REQUIRED`, `AI_CLI_MODEL_REJECTED`, `AI_CLI_VERSION_UNSUPPORTED`, `AI_TIMEOUT`) 구현.
  - `server/ai_config.go`, `server/ai_cli_diagnostics.go`, `server/ai_provider.go`: 기본 제공자에 `antigravity-cli`(Antigravity CLI, `agy`) 추가, 개인 경로 하드코딩 없이 `%LOCALAPPDATA%\agy\bin\agy.exe`·Registry ProfileList·WinGet·npm·pnpm·Scoop·Program Files·Chocolatey 표준 위치 자동 탐색.
  - `server/ai_chat.go`, `server/agent_jobs.go`, `server/agent_planner.go`, `server/ai_media.go`, `server/host_programs.go`: 일반 AI 대화·자동 작업 Agent 계획(`--json-schema`)·연결 테스트·이미지 미지원 안내(`AI_IMAGE_PROVIDER_UNSUPPORTED`)까지 연결.
- **AI 설정 화면 단순화 (`server/web/settings.js`, `server/web/style.css`)**:
  - 상단 1줄 요약 바(`AI 대화 사용` 토글 + `기본 모델` 선택) + 4개 연결 카드(**Antigravity · Codex · Claude Code · OpenAI API**) 구성.
  - 기존 서버 설정에 `antigravity-cli`나 `openai`가 빠져 있어도 4개 연결이 자동으로 표시되어 체크 한 번으로 활성화 가능.
  - 꺼진 연결은 1줄 헤더로 자동 접힘, 켠 연결만 모델·추론 강도(및 OpenAI API 키) 표시, CLI 실행 경로·OpenAI API 주소·키 삭제는 `고급 설정` 안에 접어서 보관.
  - `AGENTS.md` 규칙 준수: Agent 작업공간·동시성·할당량·프로젝트/권한 UI 미노출 유지, AI 대화방 상단 모델 선택 UI 미추가 유지.
- **검증 및 배포 파일**:
  - 신규 단위 테스트(`server/ai_antigravity_test.go`) 4건 포함 `build.ps1 -Target Server -Validation Core` 전체 통과 (서버 Core `190.044s`, 설치기 HTTPS `0.367s`, payload 30개, Inno Setup `1.15.38` 검증).
  - `node --check server/web/settings.js` 통과.
  - `output/OnTechChat-Server-Setup-v1.15.38-x64.exe`: `34398648` bytes / SHA256 `5e63fd42634a9c73f48ea097da8f5f9405a5fa177421dd8d03cd836e9e9d1793` (Android `1.8.13` APK 내장 유지).
  - 운영 서버 설치 및 타 PC 실환경 Antigravity/OpenAI 실제 호출 확인은 별도 수행 필요.

# 완료 — 2026-12-04 메뉴·설정 통합, 하단 AI 대화 탭, 친구·채팅 AI 제거 (v1.8.13 / v1.15.37)

- 공식 루트: `D:\OnMakeSrc\OnTechChat`. 서버 `1.15.37` / Android `1.8.13` (`versionCode 193`).
- **UI/내비게이션 변경**:
  - Android 상단 `메뉴 · 설정` 버튼과 웹 설정 패널(`#preferences-panel`) 통합(`ontechToggleMenu()` + `ontechchat://` 네이티브 앱 관리·진단 메뉴 통합, 오프라인/로그인 화면에서는 기존 네이티브 메뉴 fallback 유지).
  - 하단 `설정` 탭 제거 → 하단 `AI 대화` 탭(`#ai-tab-button`, `#ai-panel`) 추가. 서버에서 AI 기능이 비활성화되어 있으면 하단 `AI 대화` 탭 버튼을 `disabled` 상태로 비활성화.
  - `친구` 탭에서 `AI 친구(온테크 AI)` 제거, `채팅` 탭에서 `AI 대화방` 및 `AI 대화 시작` 버튼 제거(AI 대화는 하단 `AI 대화` 탭 전용).
- **Google Play Console 내부 테스트 출시 완료**:
  - `OnTechChat-v1.8.13-play.aab` (`193 / 1.8.13`) 업로드 및 내부 테스트 활성화(`najhna@gmail.com`): `https://play.google.com/apps/internaltest/4699958691080695265`.
  - 콘텐츠 등급(IARC: 북미/브라질/독일 전체이용가, 한국 12세 이상), 타겟층(13~15세/16~17세/만 18세 이상), 개인정보처리방침(`https://chat.ontechdev.com/privacy`), 광고 없음, 로그인 세부정보 저장 완료.
- **검증 및 배포 파일**:
  - `build.ps1 -Target PlayStore` 및 `build.ps1 -Target All -Validation Core` 모두 통과 (Android 핵심 `212` + 알림 `22`, 서버 Core 전체 통과 222.247초, 설치기 HTTPS 테스트 통과, Inno Setup `1.15.37` payload 30개 검증).
  - `output/OnTechChat-Server-Setup-v1.15.37-x64.exe`: `34391392` bytes / SHA256 `a2707d9375c65cd404abc5a2085bb471ad365f0fde3e102a510cf1e948e4e50d`.
  - `output/OnTechChat-v1.8.13-arm64.apk`: `28503644` bytes / SHA256 `e8581b7dda022d3adc680c1b23b2b37dc8a7f0e480feb902f98deb11f44365fa`.
  - `output/OnTechChat-v1.8.13-play.aab`: `28325156` bytes / SHA256 `32c3c105b03bc8d536d7c7a6a26e4e1e956e0eda60825c77ced7b5271013acd2`.
  - `output/android-update.json`: `526` bytes / SHA256 `80ef18abcfb6d431f6326a8f4fefea6bae002d8a1db470d851643f2e6dad1412`.
  - 공식 `scripts/share.py` 임시 공유 HTTP 200 / `Content-Disposition: OnTechChat-Server-Setup-v1.15.37-x64.exe` / `34391392` bytes 확인: `https://wyoming-psi-motivated-mostly.trycloudflare.com/server` (최신 상태 `.build/download.json`).
  - 운영 서버 설치 및 실기기 UI 확인은 별도 수행 필요.

# 완료 — 2026-12-04 GPS 지속 유지 · 새 아이콘 · UI 개선 · Google Play 내부 테스트 출시 (v1.8.12 / v1.15.36)

- 공식 루트: `D:\OnMakeSrc\OnTechChat`. 서버 `1.15.36` / Android `1.8.12` (`versionCode 192`).
- **Google Play 내부 테스트 출시 완료 (`억만이` 개발자 계정 `6798835184592312058`, 앱 ID `4975712958164943861`)**:
  - 내부 테스트 설치 링크 (`najhna@gmail.com` 테스터 등록·활성): `https://play.google.com/apps/internaltest/4699958691080695265`
  - 패키지명: `com.ontechdev.chat`, 버전: `192 (1.8.12)`, 타겟 SDK: `36`, ABI: `arm64-v8a`
  - Play Store 전용 빌드(`build.ps1 -Target PlayStore`): `REQUEST_INSTALL_PACKAGES` 권한 제거(`AndroidManifest.PlayStore.xml`), Play Store 링크 전환(`PLAY_STORE`), 백그라운드 위치 명시적 사전 고지(Prominent Disclosure), 공개 개인정보처리방침(`GET /privacy`), 4096비트 RSA 업로드 키스토어(`.build/play-keys/ontechchat-upload.jks`, Git 제외) 서명 검증 완료.
  - 스토어 등록용 그래픽 및 안내: `docs/play-store/icon-512.png`, `docs/play-store/feature-graphic-1024x500.png`, `docs/play-store/testers.csv`, `docs/PLAY-STORE-GUIDE.md`.
- **GPS 백그라운드 지속 유지 수정**:
  - `LocationHistoryService`: `StartCommandResult.Sticky`, `StartForeground(..., ForegroundService.TypeLocation)`, `OnTaskRemoved` + `AlarmManager.SetAndAllowWhileIdle` Doze 깨우기 + 측정/동기화 `PartialWakeLock`, `RecordLoop` 예외 격리, 시작 실패 시 `HistoryEnabled = false` 덮어쓰기 제거.
  - `LocationHistoryBootReceiver`: `BOOT_COMPLETED` / `MY_PACKAGE_REPLACED` / 깨우기 알람 수신 시 자동 재개.
  - `LocationHistoryPolicy.ShouldDisableOnApiError`: 프록시/임시 `401/403/404`로 GPS를 끄지 않고 `SESSION_INVALID` 또는 실제 서버 해제 시에만 중단(서버 해제 반응 시 `LocationSharingRevocationPending` 미설정).
  - `LocationHistorySettings`: 백그라운드 위치(`항상 허용`) 및 배터리 제한 해제 상태 칩/설정 바로가기, `ResumeHistoryAsync` 직렬화.
  - 서버 `push.go` / `location_monitoring.go` / `location_history.go`: FCM `UNREGISTERED` 시 기기 레코드 전체 삭제 대신 토큰만 비워 `LocationSharing`/`LocationHistory` 설정 보존.
- **새 브랜드 아이콘 및 UI 개선**:
  - 그룹 채팅(이중 말풍선) + 위치 공유(GPS 핀) + AI 대화(스파클) 테마로 Android 적응형 아이콘(`app_icon.xml`, `app_icon_background.xml`, `app_icon_foreground.xml`, `ic_notification.xml`), 웹 `favicon.svg`, Windows 다중 해상도 `.ico`(`tray/icons/*.ico`) 전면 교체.
  - 웹 UI(`index.html`, `style.css`, `messenger.css`, `composer.css`) 및 Android 네이티브 UI(`MainActivity.cs`, `LocationHistorySettings.cs`, `styles.xml`) 현대화.
- **검증 및 배포 파일**:
  - Android 핵심 `212` 통과 + 알림 `22` 통과 (프록시/임시 오류 GPS 보호 회귀 포함).
  - 서버 Core 전체 통과(208.143초, `TestLocationHistorySurvivesFCMUnregisteredAndFaviconServed` 포함) + 설치기 HTTPS 테스트 통과 + Inno Setup `1.15.36` 검증(payload 30개).
  - `output/OnTechChat-v1.8.12-play.aab`: `28324425` bytes / SHA256 `dd318b583b76020e342be14e5e74799cfaae99c01053e35d9d153709cbf613fb` (`jarsigner -verify` 통과, 비-디버그 4096비트 RSA 업로드 키).
  - `output/OnTechChat-v1.8.12-arm64.apk`: `28503644` bytes / SHA256 `a4249522f3309eef3c2007667543b9f0dd7675d65ea336f546ca7a2d5429b4a0` (`apksigner`/`zipalign`/`aapt2` 통과, 기존 서명 유지).
  - `output/OnTechChat-Server-Setup-v1.15.36-x64.exe`: `34387780` bytes / SHA256 `7fa64167a03a2e80d293be57494f2b8df86457bf34d67cff91c401d207854762`.
  - `output/android-update.json`: `526` bytes / SHA256 `1ec244a76adb46131fcf217b01f4afc600d88018f2d54d4058de2793854de7a6`.
- **미완료/참고**:
  - 실제 휴대전화에서 Play 내부 테스트 설치·화면 꺼짐 장시간 GPS 측정·운영 서버 `v1.15.36` 설치는 별도 실기기/운영 확인 필요.
  - 프로덕션 공개 배포 시 Play Console의 `앱 설정 완료`(스토어 등록정보·개인정보처리방침 URL·데이터 보안·백그라운드 위치 선언) 및 비공개 테스트(12명/14일) 절차가 추가로 필요함.

# 완료 — GitHub v1.15.35 정식 릴리스 게시 (2026-10-31 15:19 KST)

- 소스 커밋: 92e99310bb21ee96de038b8665c4363eb390b400.
- PR #4 main 병합: https://github.com/OnTechnologyCo/OnTechChat/pull/4
- 병합/릴리스 태그 커밋: 1095a0c3d4b39904fc27e1b7ccb6aa249c69e2c0. 병합 트리가 검증한 소스와 동일함을 확인.
- 정식 최신 릴리스: https://github.com/OnTechnologyCo/OnTechChat/releases/tag/v1.15.35
- PC Inno Setup1.15.35, Android1.8.11(191), android-update.json, manifest.json, SHA256SUMS.txt 총5개 업로드 및 공개 완료.
- GitHub latest API가 v1.15.35를 반환. 태그의 소스 커밋 확인. 로그인/토큰 없이 모든 자산을 실제 GET하여 HTTP200/크기/전체SHA256이 로컬 원본과 일치함을 확인.
- 서버 다운로드: https://github.com/OnTechnologyCo/OnTechChat/releases/download/v1.15.35/OnTechChat-Server-Setup-v1.15.35-x64.exe
- APK 다운로드: https://github.com/OnTechnologyCo/OnTechChat/releases/download/v1.15.35/OnTechChat-v1.8.11-arm64.apk
- GitHub 다운로드는 임시 터널/개발 PC 실행 상태에 의존하지 않음. 아래 임시 다운로드 기록은 이전 배포 방식.
- 검증 기록: .build/logs/release-1.15.35-github-verification.json. 운영 서버/실제 휴대전화 설치는 수행하지 않음.

# 완료 — 2026-10-31 메일 다중 제목 / GitHub 업데이트

- 공식 루트: D:\OnMakeSrc\OnTechChat. 서버1.15.35 / Android1.8.11(191).
- 메일 제목 조건: 한 줄당 하나, 최대20개/각200자, OR 포함 비교. 빈 줄·중복 조건 정리, 대소문자·연속 공백 무시. 기존 단일 조건 유지, 본문만 일치하는 메일 제외, 사용자별 중복 전달 방지 유지.
- GitHub: 공개 OnTechnologyCo/OnTechChat 최신 정식 릴리스 사용. 서버 설정 → 업데이트에서 PC Inno Setup/ARM64 APK 다운로드 링크 제공.
- 새 Android는 별도 공개 HTTP 클라이언트로 GitHub APK 직접 다운로드. 채팅 토큰·쿠키 미전달, 고정 저장소/HTTPS/다운로드 호스트 제한, manifest·APK SHA256/크기/패키지/버전/기존 서명 검증 및 Android 설치 승인 유지.
- 공식 빌드가 output/android-update.json을 생성합니다. 앞으로 같은 GitHub 릴리스에 Setup/APK/android-update.json/manifest.json/SHA256SUMS.txt를 함께 게시해야 합니다. 새 APK가 있고 메타데이터가 없으면 오류로 안내합니다.
- 기존 서버 APK 배포 API와 Setup 포함 APK는 이전 앱 호환용으로 유지합니다. 설정 화면의 APK 배포 폴더 메뉴는 GitHub 업데이트 메뉴로 변경했습니다.

## 검증 및 배포 파일
- build.ps1 -Target All -Validation Core 성공: 2026-10-31 15:07:48 KST. task.json completed, 빌드 잠금 정상 해제.
- Android 핵심211/알림22 통과. 서버 Core132 통과/실계정 opt-in5 skip/실패0 (159.137초). 설치기 HTTPS 핵심 통과, Inno 컴파일/x64 GUI/내부 payload30개/실행버전1.15.35 검증.
- 실제 headless Chrome UI15개 통과: 다중 줄 입력/이전 단일 조건/전송 payload/저장값 복원/PC Setup 및 APK 링크/신규 서버 버전 표시.
- APK730항목, ARM64/package191/minSdk26/정렬 확인. 기존 서명 SHA256 7fb644ceceefc9cfa7e6dbf775c1c21833bb62f79a792ef65cd2d82ddb2a99f1 유지.
- APK: output/OnTechChat-v1.8.11-arm64.apk / 28494858 bytes / SHA256 565ca02a065a6ce91f38dfe1b557ee7b5107154650ab185fcd3738d5df804bd6.
- Setup: output/OnTechChat-Server-Setup-v1.15.35-x64.exe / 34226445 bytes / SHA256 5548bb71755efff748e16d38bea98034a2d74df6605065ddda8e2c07f22610fa.
- android-update.json:526 bytes / SHA256 af9dcbe74628bcd5a047257a3b3c281aba60a9cef78c3e0a7e0446b1d74c23a4. APK191/서명/크기/SHA256과 일치.
- 공식 scripts/share.py 공유를 통해 공개 GET200/파일명/크기/전체 SHA256 일치 확인(15:08 KST).
- APK: https://conventions-documentary-memorabilia-federal.trycloudflare.com/apk
- Setup: https://conventions-documentary-memorabilia-federal.trycloudflare.com/server
- 공유는 개발 PC/프로세스 실행 중에만 유효. MCP session5cfe8c64bdad42708ea7ae2579f768c8, Python PID13284/cloudflared PID14184. 최신 주소 .build/download.json.

## 환경 및 남은 범위
- 최초 Core 경로 검사 실패는 SYSTEM의 C:\Windows\Temp가 테스트상 신뢰된 Windows 루트에 포함된 데 따른 fixture 환경 차이. 기존 .build/system-test-temp/SystemTemp/GOTMPDIR 사용 후 해당 검사와 전체Core 모두 통과. 제품 권한 코드는 변경하지 않음.
- 최초 APK 빌드의 NuGet System32/SysWOW64 경로 불일치를 기존 개발 캐시의 프로세스 환경 참조로 해결. 기존 Android debug.keystore도 프로세스 환경으로 참조하여 서명을 유지함. 키 복사/새 키 생성/전역 Windows 환경 변경 없음.
- 첫 실패 후 재빌드 기록을 성공으로 숨기지 않음. 최종 All/Core만 위 완료 결과로 사용.
- GitHub 공개 최신 릴리스 v1.15.34의 실제 API/Setup/APK 자산 메타데이터를 확인했음. 이후 사용자 요청으로 새1.15.35 소스 커밋/푸시/main 병합/릴리스 게시 완료(상단 최종 기록 참조). GitHub CLI OnTechnologyCo 인증과 공개 저장소 접근은 정상.
- 운영 서버 설치·서비스 재시작·실제 메일 전송/휴대전화 설치는 수행하지 않음.
- 주요 신규: server/github_updates.go 및 검사, server/mail_multifilter_test.go, Android Core/GitHubUpdates.cs 및 검사, docs/server/RELEASE-1.15.35.md.
- 로그: .build/logs/server-core-test.log, Tests-test.log, NotificationPolicy.Tests-test.log, android-arm64-*.log, inno-setup-build.log, release-1.15.35-download-verification.json. UI: .build/mail35-dom.html.
- 변경 원본 백업: .build/mail-multi-20261031-backup, .build/github-updates-20261031-backup. 제품 소스/설치 payload에는 포함하지 않음.

# 완료 — GitHub v1.15.34 게시 (2026-10-18 KST)

- 소스 변경 커밋: `6c3577edfa43eb42099835f7efa95f6598605124`.
- PR #3 main 병합 완료: https://github.com/OnTechnologyCo/OnTechChat/pull/3
- 병합 커밋: `c296a1e3a80817cb02db3940a59da5e56bec9f1e`.
- 정식 릴리스: https://github.com/OnTechnologyCo/OnTechChat/releases/tag/v1.15.34
- Inno Setup 서버 1.15.34, Android 1.8.10 ARM64 APK, SHA256SUMS.txt, manifest.json 업로드 완료. GitHub의 파일 크기 및 SHA-256이 로컬 배포 파일과 일치함.
- 기존 GitHub CLI 인증으로 업로드 성공. 아래 과거 기록의 GitHub 업로드 제한은 해결됨.
- 네이버 지도 인증은 https://chat.ontechdev.com 기준 성공. 실제 휴대폰 지도 화면 확인은 별도이며 IP 주소 인증 성공을 의미하지 않음.

# 2026-10-18 01:44 KST — 도메인 NAVER 인증 성공
- 사용자의 콘솔 확인 완료 후 재검사: https://chat.ontechdev.com/ NAVER 인증 HTTP200 result 확인.
- 기존 https://175.119.187.91:49333/는 NAVER 인증401 유지. 앱의 서버 접속 주소를 도메인 HTTPS로 변경해야 하며 휴대전화 실제 지도 표시까지 확인한 것은 아님.
- HomePC GitHub CLI는 OnTechnologyCo 계정으로 유효하게 로그인돼 있음. 이전 연결 앱403과 별개로 현재 CLI 인증을 사용해 소스/릴리스 업로드 진행.

# 2026-10-18 01:45 KST — NAVER 인증 후속 확인
- 실제 운영 https://chat.ontechdev.com/healthz가 공인 TLS 검증 포함 HTTP200 / 서버1.15.34로 응답. 기존 https://175.119.187.91:49333/healthz도200. 이전 운영 미설치/도메인 미연결 상태는 이제 변경됨.
- 공개 Client ID r6i3znksyy로 NAVER /v3/auth 확인: https://chat.ontechdev.com:8787/는200 result, https://chat.ontechdev.com/와 https://175.119.187.91:49333/는401 Authentication Failed. 현 배포 location-naver.js는 올바른 Client ID와 ncpKeyId 사용.
- 수정할 NAVER Web 서비스 URL: 포트 없는 https://chat.ontechdev.com 및 현재 앱의 IP 접속을 위한 https://175.119.187.91. 앱1.8.10 기본 주소는 여전히 IP:49333.
- NAVER 콘솔은 로그인 화면. Cloud Browser 보안 로그인 요청은 declined로 종료되어 등록값 변경은 하지 못함. 자격증명 재요청/우회 없이 중단. 다음 작업은 사용자가 로그인 재개를 요청하거나 콘솔에서 URL 등록을 완료한 뒤 인증 응답 확인.

# 완료 — 2026-10-18 서버1.15.34 자동 HTTPS / Inno Setup
- 공식 경로 D:\OnMakeSrc\OnTechChat, build.ps1 -Target Server -Validation HTTPSSetup 최종 성공: 2026-10-18 01:23:16 KST. 프로젝트 잠금 정상 해제.
- 사용자 요청대로 기존 자체 Setup 확인창과 Go EXE 직접 Setup 게시 경로를 제거. 유일한 배포 Setup 정의 installer/OnTechChat.iss, Inno Setup 6.7.3. 내부 서버·서비스 관리 실행 파일은 .build/OnTechChat.Runtime.exe로만 빌드하여 Inno에 포함.
- Inno 설치 마법사가 내부 --install-worker를 호출하고 실제 종료 코드를 확인. 실패는 완료 처리하지 않음. 기존 경로·서비스 계정·데이터 보존·업데이트 복원·APK 게시·트레이·단일 제거 항목/데이터 삭제 선택 유지.
- 공식 Inno 컴파일러 다운로드 Authenticode Valid, 발행자 Pyrsys B.V. 확인. 다운로드 SHA256 9c73c3bae7ed48d44112a0f48e66742c00090bdb5bef71d9d3c056c66e97b732. 컴파일러는 tools/InnoSetup, build.config.json에서 지정.
- 자동 HTTPS: 최고관리자 서버 설정 → 외부 접속 → 도메인 HTTPS 자동 설정. 별도 TCP443 수신기, TLS-ALPN-01 발급·갱신, 기존 서버 키로 암호화한 인증서/ACME 캐시. 기존 IP 접속·수신 포트·TLS 설정 유지.
- Cloudflare DNS 전용 A chat → 175.119.187.91, 외부 TCP443 → 실제 서버 TCP443 연결이 필요. 서버 PC localhost 설정의 전용 방화벽 버튼 제공. 공유기 포트 전달은 자동 변경하지 않음.
- 인증서 확인은 실제 도메인 SNI와 공인 CA 검증을 사용한 로컬 TLS 확인이며 인터넷 접속 성공으로 표시하지 않음. 운영 서버 설치/인증서 발급/외부 도메인 접속은 미수행.
- 최초 Server/Core 통과 후 Inno 변경은 핵심11개(HTTPS4 + 설치7)만 확인. settings.js 구문, 내부 x64 GUI/서버버전1.15.34/payload29개, Inno 스크립트 컴파일/최종 PE 버전 확인. 실제 UAC 설치·업데이트·제거·재부팅 시험은 미수행.
- 최종 Setup: output/OnTechChat-Server-Setup-v1.15.34-x64.exe / 34210905 bytes / SHA256 83ef409466935616912beb0cbf653370d47b261418fa20c0abd7e2964fdcf301.
- APK는 기존 output/OnTechChat-v1.8.10-arm64.apk (190) 유지. 28486666 bytes / SHA256 cf93b27506ce821f2849b150758e5c4f1bc0c6969cbffc335033b25b732d7b6e. 서명/package/version/정렬을 확인해 Setup에 포함.
- 다운로드: https://humanitarian-turbo-saving-boat.trycloudflare.com/server (2026-10-18 01:23:48 KST 공개 GET200, 파일명·크기·전체 SHA256 일치 확인).
- scripts/share.py 단일 임시 공유 실행: Python PID3564, cloudflared PID7500, MCP session4687ee02c8cc441b9b34f157995a20bf. PC/공유 프로세스 종료 시 링크도 종료. 최신 상태 .build/download.json.
- 로그: .build/logs/inno-setup-build.log, https-server-test.log, https-setup-test.log, release-1.15.34-download-verification.json.
- 편집 백업은 .build/https-edit-backups로 이동하여 소스/payload에 포함하지 않음. output에는 종류별 최신 APK/Setup 하나씩만 유지.
- 실제 서버는 별도 PC 175.119.187.91. HomePC_AMD는 개발 PC이며 운영 Caddy/DNS/방화벽/서비스/데이터를 변경하지 않음.
- GitHub 업로드 미완료: 연결 앱의 쓰기 요청403 기록 유지. 커밋/푸시/운영 배포 성공으로 보고하지 않음.
- 다음 순서: 실제 서버에서 새 Inno Setup 설치 → 도메인 HTTPS 설정/외부443 연결 → 도메인 접속 → NAVER 등록 URL을 실제 앱 주소에 맞춰 적용.

# 완료 — 2026-10-18 앱1.8.10(190) / 서버Setup1.15.33 — 네이버 지도
- 공식 원본 D:\OnMakeSrc\OnTechChat에 적용하고 build.ps1 -Target All -Validation Core 최종 성공: 2026-10-18 00:31:39 KST. 빌드 종료, 프로젝트 잠금 정상 해제.
- GPS 경로 기본 지도를 NAVER Dynamic Map으로 변경. 시작/마지막 지점, 경로 테두리, 정확도 원, 위치 선택, 카메라 복원, 대체 지도 및 기존 60초 기록/48시간 보관/15초 공유 권한 재검증 유지. 공개 Client ID만 사용하며 Secret은 사용하지 않음.
- 실제 SDK 검사에서 콜백이 전역 객체 등록보다 먼저 실행되는 문제를 발견해 microtask 이후 준비 판정으로 수정. JSONP 스타일 메타데이터와 .cur 리소스의 Android 허용 정책 보완. CSP 외부 스크립트는 SDK/인증/고정 메타데이터 파일로 제한. style-src-attr만 inline을 허용하고 inline script/style 요소/eval/wildcard는 계속 차단. SDK 오류 수집 POST도 차단 유지.
- Android 핵심201 + 알림22 + 서버 Core123 = 총346개 통과. 서버 opt-in5 skip. 서버 검사 안의 지도 생명주기 모의10개 포함(총합에 중복 가산하지 않음). 기존 Firebase obsolete 경고 유지.
- 실제 Chrome 검사 통과: 등록 도메인 https://chat.ontechdev.com:8787 원점을 로컬 프로젝트 fixture로 구성하고 실제 NAVER SDK/인증/메타데이터/타일을 요청함. 서울 모의 GPS 경로, 한글 지도, 타일25응답/로드 이미지29/SVG21, 위치 선택·카메라 복원·대체 지도 선택·정리 확인. 지도 필수 리소스 CSP 위반 없음; SDK telemetry POST 차단 확인. 실제 운영 도메인의 DNS/TLS/서버 배포 검증과는 다름.
- APK: output/OnTechChat-v1.8.10-arm64.apk / 28486666 bytes / SHA256 cf93b27506ce821f2849b150758e5c4f1bc0c6969cbffc335033b25b732d7b6e.
- Setup: output/OnTechChat-Server-Setup-v1.15.33-x64.exe / 41677312 bytes / SHA256 15ef5c6fef6a9e10418a1ea333284c932e470d755ee54404903f439ddfe3162f.
- APK730 entries, package com.ontechdev.chat, versionCode190, minSdk26, ARM64, 서명/16KiB 정렬 확인. 기존 인증서 SHA256 7fb644ceceefc9cfa7e6dbf775c1c21833bb62f79a792ef65cd2d82ddb2a99f1 유지.
- Setup x64 GUI/버전1.15.33/내부 payload27개 확인. 포함 APK1.8.10(190)의 크기·SHA256·서명 정보가 공식 APK와 일치. 편집 백업은 .build/naver-edit-backups로 이동하여 배포물에서 제외.
- 공식 scripts/share.py 단일 다운로드 실행. 공개 APK/Setup 실제 GET HTTP200, Content-Disposition 버전 파일명, 크기와 전체 SHA256 일치 확인.
- APK: https://acting-conservative-bicycle-commissions.trycloudflare.com/apk
- Setup: https://acting-conservative-bicycle-commissions.trycloudflare.com/server
- 임시 주소는 다운로드 작업과 PC가 실행 중일 때 유효. 최신 상태는 .build/download.json. 재부팅 자동 실행이나 영구 다운로드 서비스는 추가하지 않음.
- 검증 기록: .build/logs/release-1.15.33-verification.json, release-1.15.33-download-verification.json, naver-ui-verification.json, server-core-test.log 및 Android 빌드/서명 로그. 화면: .build/naver-map-ui.jpg.
- HomePC 접근 설정은 사용자 승인에 따라 공식 프로젝트 루트만 추가했고 파일 도구 접근을 확인함. 원본 HEAD b1fcb5751697a0b17006935ad507a7bb7e50eb94에서 기존 변경 없음/잠금 사용 가능 확인 후 적용. 이전 전달 패치는 초안이며 현재 공식 원본이 최종 수정본임.
- GitHub 원격 브랜치/커밋/PR 업로드는 수행하지 않음(아래 이전 연결 앱403 기록 참조).
- 운영 서버 설치·서비스 재시작·DNS/Cloudflare/Caddy/방화벽·사용자 데이터 변경 없음. 에뮬레이터/실제 휴대전화 설치·GPS 이동 검증 미수행. IP로 접속하는 경우 그 IP 원점도 NAVER Web 서비스 URL에 등록해야 함.
- 상세: docs/server/RELEASE-1.15.33.md. 아래 이전 패치 준비/접근 차단 기록은 해결 전 상태.

## 이전 패치 준비 — 2026-10-17 네이버 지도 / 앱1.8.10(190) · 서버Setup1.15.33
- 기준 main: c09bb1bb795edb675924f099ac70ee454d8fa24a. PR #2는 이 커밋에서 병합됨. 아래 10월14일 기록의 '병합 대기'는 당시 상태.
- 변경안은 OnTechChat-NaverMap-1.15.33.patch로 전달. GitHub feat/naver-gps-map-1.8.10 브랜치 생성은 연결 앱의 403 Resource not accessible by integration 응답으로 거부되어 push/PR 생성되지 않음. 네이버 지도 기본 렌더러, Android 외부 리소스 제한, CSP, 이전 APK/연결 실패 대체 지도 및 회귀 검사 추가. GPS 공유·보관·15초 재검증 정책 유지.
- Node.js 문법 및 메모리상 SDK 모의 검사 9개 통과. 공식 SDK/CDN URL 형식 조회 확인. Go/Android 공식 검사, APK/Setup 빌드·서명, 실제 브라우저/기기 지도 표시는 미검증.
- 2026-10-18 KST 정정: 사용자 화면에서 등록 URL http://chat.ontechdev.com:8787을 확인하고 같은 키로 수동 인증 요청한 결과 HTTP 200/result 성공. 앞선 IP 원점 요청은 등록 URL과 달랐음. 키 정상 확인, 실제 브라우저/Android 지도 렌더링 검증은 미완료.
- HomePC_AMD의 파일 허용 루트 제한 때문에 D:\OnMakeSrc\OnTechChat 접근이 거부되어 공식 build.ps1을 실행하지 못함. 허용 목록이나 빌드 경로/잠금을 우회하지 않음. 복제 작업 폴더/새 배포물은 만들지 않았음.
- 신규 APK/Setup/SHA256 없음. 기존 output 1.8.9/1.15.32 및 운영 서버·DNS·Caddy·사용자 데이터는 변경하지 않음.
- 상세·남은 빌드/검증: docs/server/RELEASE-1.15.33.md.

# GitHub 인증 및 동기화 완료 — 2026-10-14
- 원격 작업은 현재 실행 계정의 기본 GitHub CLI 프로필과 Windows keyring을 사용한다. GH_CONFIG_DIR로 다른 Windows 사용자의 인증 폴더를 지정하지 않는다.
- 인증 값은 소스/문서/hosts.yml에 저장하지 않았다. 만료 여부는 GitHub 응답으로 확인하며 HTTP401만으로 만료라고 단정하지 않는다.
- Git 작업은 저장된 GitHub CLI 인증을 credential helper로 사용한다. 전역 Git 설정을 바꾸지 않으려면 명령별로 -c credential.helper= -c 'credential.helper=!gh auth git-credential'를 지정한다.
- GPS 알림 및 지도 개선 커밋 push와 PR #2 생성 완료: https://github.com/OnTechnologyCo/OnTechChat/pull/2 (main 병합 대기).
- 이번 마무리는 인증 등록과 작업 기록 갱신이며 앱/서버 코드 변경은 없다. 2026-10-13 All/Core 빌드 검증 결과를 유지한다.

# 완료 — 2026-10-13 앱1.8.9(189) / 서버Setup1.15.32 — 가입 없는 벡터 지도
- 브이월드 API 키 방식은 사용자 요청에 따라 보류. 가입/API 키 없는 OpenFreeMap + MapLibre GL JS 5.24.0 벡터 지도 적용. OpenStreetMap 기반이며 국내 업체의 독자 데이터로 전환한 것은 아님.
- 한국어 우선 이름, 선명한 확대, 흰 테두리 경로, 시작/마지막 지점, 축척, 전체 경로/마지막 위치 제공. 기존 Leaflet 지도 선택 및 WebGL 실패/타일 지연 fallback, 자동 조회 시 카메라/기본 지도 선택 유지.
- 엔진/워커/스타일/아이콘 자체 포함. 외부는 고정 타일/폰트 GET만 허용. Android URL 정책과 CSP 확장, 외부 스크립트/unsafe-eval 허용 없음. 위치 공유·48시간 보관·15초 권한 재검증 정책 유지.
- 공식 build.ps1 -Target All -Validation Core 성공: 2026-10-13 23:12:09 KST. Android 핵심159 + 알림22 + 서버121 = 총302 통과. 서버 선택 검사5 skip. 기존 Firebase obsolete 경고 유지.
- 브라우저 실제 OpenFreeMap 타일/한글 지도/경로 렌더링 확인(서울 도심 모의 GPS, 렌더 피처1510, 지도 오류/CSP 위반0). 위치 선택·카메라 복원·기본 지도 선택·제공자 차단·WebGL 실패·dispose 및 기존 GPS 권한 회수/로그아웃/범위 검사 통과.
- 검사 기록: .build/logs/map-ui-verification.json, .build/map-ui.jpg, .build/logs/release-1.15.32-verification.json. 실기기 GPU/WebView·현장 이동·운영 설치 검증은 미실행.
- APK: output/OnTechChat-v1.8.9-arm64.apk / 28486666 bytes / SHA256 45d157cf7ed718d4b89b926f2e3e8c5a1f3a71a1f6e9cdf44afe577166c10010.
- Setup: output/OnTechChat-Server-Setup-v1.15.32-x64.exe / 41666560 bytes / SHA256 116950cdebf7142bf4022ba967c3babe4a68202c393918b384b21ae4d5dd36fa.
- APK730 entries, 기존 인증서 SHA256 7fb644ceceefc9cfa7e6dbf775c1c21833bb62f79a792ef65cd2d82ddb2a99f1. Setup x64 GUI/26개 payload 검증, 포함 APK1.8.9(189) 해시 일치.
- GitHub: 2026-10-14 실행 계정의 Windows 자격 증명 저장소(keyring)에 인증 등록. 새 프로세스에서 계정/API 인증 확인, GPS 알림6b78d15 및 지도a0ce184를 fix/keyless-gps-map-1.8.9에 push 완료. PR #2: https://github.com/OnTechnologyCo/OnTechChat/pull/2 (base main, 미병합). 운영 서비스/개인 데이터/방화벽 변경 없음.
- 상세: docs/server/RELEASE-1.15.32.md 및 MAP-LICENSES.md.

# 완료 — 2026-10-13 앱1.8.8(188) / 서버Setup1.15.31 — GPS 알림 숨기기
- GPS 기록 알림·앱 메뉴·알림 설정에 GPS 알림 숨기기 추가. 이동 기록 설정 상단에 현재 표시 상태/안내를 제공하고 작은 화면에서 스크롤 지원.
- 기존 GPS 전용 채널 ontech_location_history 유지. 사용자가 Android 설정에서 해당 알림만 한 번 끄면 됨. 알림을 숨기기 위해 위치 기록/공유를 중지하거나 채팅 알림을 끄지 않음. 시스템 실행 중인 앱 표시는 별도.
- 공식 All/Core 성공: Android130개/알림22개/서버120 PASS·5 opt-in SKIP. APK730개 항목, package188/기존 서명 유지/정렬 확인. Setup x64 GUI/payload24개/버전1.15.31 및 공식 APK188 포함 검증.
- 실제 Android 기기 연결 없음. 기기의 채널 설정 화면/숨김 적용 및 에뮬레이터 실행은 미검증. 운영 설치·서비스 변경 없음.
- 백업 .build/gps-notification-backup-20261013. 검증 .build/logs/release-1.15.31-verification.json.
- output/OnTechChat-Server-Setup-v1.15.31-x64.exe / 39866880 bytes / SHA256 affbaa7fd82119f49e681f821acf3ac4e4cb4e292c9632f1eab9d159bb72a965.
- output/OnTechChat-v1.8.8-arm64.apk / 28486666 bytes / SHA256 4dc33f4c3f62f43bb20c9ab4136382a16f9664518d83415941504deb27ccaca9.

# 완료 — 2026-10-10 앱1.8.7(187) / 서버Setup1.15.30 — 로그인 상태 보존
- 사용자: 친구/대화는 정상이나 상단 로그인 상태 불일치, 설정 진입 시 native 로그인 화면 복귀. 휴대전화 오류 로그는 미확보. 제보의 단일 원인을 실기기에서 확정하지는 않음.
- 확인한 코드 결함: SecureState 읽기/복호화/키 접근 오류를 빈 LocalState로 반환하고 배경 FCM 저장이 해당 상태로 덮어쓸 수 있었음. 빈 상태 반환을 제거하고 처음 성공한 상태 캐시, 복제본 조회, 저장 성공 후 상태 교체로 변경. IO 접근 실패를 파일 없음으로 처리하거나 기존 키 접근 실패 시 새 키로 덮어쓰기 금지.
- 기존 Android Keystore AES-GCM 저장 형식/키 이름/앱 서명을 유지. 읽기·쓰기 실패로 로그인과 설정을 초기화하지 않음. 명시 로그아웃 및 서버 SESSION_INVALID 권한 해제 유지.
- 서버 연결·로그인 유지 상단 표시와 FCM 알림 상태 분리. 쿠키 콜백의 managed 타입 판정 대신 실제 ontech_session 일치 확인, 이미 저장된 쿠키 재쓰기 방지. STATE_READ_FAILED/STATE_SAVE_FAILED/WEB_COOKIE_MISSING/WEB_COOKIE_TIMEOUT 구분. 민감정보 없이 오류 단계와 타입 기록.
- 공식 All/Core 성공. Android 핵심130개/알림22개, 서버 120 PASS/5 opt-in SKIP/실패0. 새 저장 실패·배경 동시 저장·명시 로그아웃·쿠키 확인 검증17개 추가.
- 깨끗한 APK 빌드 730 entries/libxamarin-app.so 1450320 bytes, 서명·정렬·package187/기존 인증서 확인. Setup x64 GUI/payload/version1.15.30 및 공식187 APK 포함 검증.
- 운영 설치·서비스 변경·휴대전화 실행·PC 재부팅 검증 미수행. 기본 서버 healthz1.15.29 응답 확인. 현재 SDK 에뮬레이터 실행 파일/이미지 없음.
- 임시 다운로드 https://volt-customers-stretch-task.trycloudflare.com. 공개 실제 GET200/파일명/크기/전체SHA256 모두 검증.
- 소스 백업 .build/session-state-backup-20261010. 검증 .build/logs/release-1.15.30-verification.json.
- output/OnTechChat-Server-Setup-v1.15.30-x64.exe / 39865344 bytes / SHA256 d8bb5df4f060867df240bd09923a75914183f0073c1bea955c1d9ad5a217a810.
- output/OnTechChat-v1.8.7-arm64.apk / 28486666 bytes / SHA256 37e75678b2f6f681f7373efe10c04278e6a92132d97191a996e912a2e85ef46a.

# 완료 — 2026-10-10 즉시 종료 보완 / 앱1.8.6(186)·서버1.15.29
- 사용자 증상: 앱을 누르면 열리자마자 종료. 직접 기기 오류 로그는 미확보.
- APK 패키지 누락: 1.8.4 730개 → 1.8.5 109개. 캐시 삭제·전체 빌드로 새 APK 730 개, libxamarin-app.so 1450320 bytes 및 필수 Kotlin/Firebase/AndroidX 리소스 확인. 공식 빌드에 캐시 재생성·필수 페이로드 검사 추가.
- FirebaseInitProvider 자동 초기화 대신 기존 Application의 명시 초기화를 예외 보호. 알림 채널 생성 보호. Activity 시작 실패 시 로그인 데이터 유지 및 진단 화면/복사 제공. 진단에는 토큰/계정/예외 메시지를 기록하지 않음.
- 기존 로그인 유지·자동 복구 유지. APK 기존 설치 위에 덮어 설치. 데이터 초기화/앱 삭제 필요 없음.
- 공식 All/Core 완료. Android 핵심113개/알림22개, 서버 120 개 PASS/5 개 opt-in SKIP/실패0. APK 서명/정렬/package186/기존 인증서, Setup x64 GUI/payload/--version1.15.29 검증 통과.
- output/OnTechChat-Server-Setup-v1.15.29-x64.exe / 39863296 bytes / SHA256 1f6a5195dcdd6c41193c7ffd2ea5f715f383fa839f08440d1b5729ccff650518.
- output/OnTechChat-v1.8.6-arm64.apk / 28486666 bytes / SHA256 b6e766b08a0e9b573984bb5d01c4431173f32643586f9619adc3ac00ed94b28e.
- 공개 다운로드 실제 GET HTTP200/파일명/크기/전체SHA256 검증. 임시 주소 https://bryant-walks-ranger-sao.trycloudflare.com.
- 백업 .build/startup-fix-backup-20261010. 검증 .build/logs/release-1.15.29-verification.json.
- 실제 휴대전화 실행·제보 재현·운영 설치 미수행. 현재 SDK에는 emulator 실행 파일/이미지가 없어 에뮬레이터 실행도 하지 않음. 패키지 누락은 확인했으나 제보 종료 원인 자체를 확정한 것은 아님.

# 완료 — 2026-10-10 앱1.8.5(185) / 서버Setup1.15.28 로그인 복구
- 웹 GET API 인증 실패와 로그인 시도에서 저장 세션으로 실제 복구. 이전 WebView 오류 콜백 무시. 연결 실패 동안5초 재시도.
- 쿠키 저장8초 제한, 늦은 콜백/로그아웃/계정 전환 뒤 화면 재열기 차단. 연결 진단 메뉴 추가, GPS 안내 분리.
- 공식 build.ps1: All/Core에서 Android 핵심113개/알림22개, APK 생성·서명·정렬·package185 확인. Server/Core 최종 성공. 서버 120 개 PASS/5 개 opt-in SKIP/실패0. Setup x64 GUI/payload21개/--version1.15.28 검증 통과.
- 패키징의 SYSTEM Git 소유권 검사는 재시도 프로세스에만 GIT_CONFIG_COUNT/safe.directory를 설정하여 해결. 전역Git 설정·Windows 계정 변경 없음.
- output/OnTechChat-Server-Setup-v1.15.28-x64.exe / 39350272 bytes / SHA256 e38047efc170d902e6e8110239ccc3d730fdbdf2c6b3a2d360dababf256a4eea.
- output/OnTechChat-v1.8.5-arm64.apk / 27838614 bytes / SHA256 5afd95fb0253b6deba6c24e566f6407e28c4a7eee8750b702ced4c738bd54373.
- 공개 APK/Setup 실제 GET 다운로드 HTTP200, 파일명/크기/전체SHA256 일치 확인. 현재 주소 https://bryant-walks-ranger-sao.trycloudflare.com. 임시 링크는 PC와 다운로드 작업 실행 동안 유효.
- 소스 백업 .build/login-recovery-backup-20261010. 검증 기록 .build/logs/release-1.15.28-verification.json.
- 실제 휴대전화 재현/PC재부팅/운영 설치 미수행. 기본 주소 /healthz는 기존서버1.15.27 정상 확인, 이번 앱과 호환.

# 1.15.27 / Android 1.8.4 완료 — 로그인 유지
- 2026-10-09: PC 재부팅/서버 재시작/앱 재실행/일시 연결 실패에도 로그인 유지. 직접 로그아웃 또는 비밀번호 변경·계정 사용 중지 등 명시적 권한 회수까지 서버 세션 영속 유지.
- 기존 유효 세션만 이전. 만료·로그아웃·회수한 토큰은 복구하지 않음. 다른 기기 로그인 때문에 기존 기기를 자동 로그아웃시키지 않음.
- Android 연결 대기 화면 및 5초 자동 복구, 정상 연결 중 30초 인증 확인, 암호화 토큰으로 WebView 쿠키 갱신. 프록시 401/403·5xx·잘못된 현재 비밀번호 입력으로 세션 삭제하지 않음.
- 서버 Core 120개 최상위 검사 통과, 5개 실계정 opt-in skip, 실패0, 151.981초. 재시작/이전/직접 로그아웃/계정 중지/다른 기기 로그인/비밀번호 오류의 새 회귀 포함.
- Android 핵심106개/알림22개 통과. Chrome 실제 headless UI9개 통과(자동 재연결 타이머 포함). JavaScript 구문 검사 통과.
- Android 서명/zipalign/package/version184 확인. 기존 인증서 SHA256 7fb644ceceefc9cfa7e6dbf775c1c21833bb62f79a792ef65cd2d82ddb2a99f1 유지.
- 공식 build.ps1로 Android 생성 후 Server/Core 최종 성공. Setup x64 GUI/내부 payload20개/--version1.15.27 및 최신 APK 포함 검증. manifest.json과 실제 파일 크기·SHA256 모두 일치.
- APK: output/OnTechChat-v1.8.4-arm64.apk / 28,482,570 bytes / SHA256 265842dae68742bf31fc99d435ff7afbddbf0e9904e57e9de0f4bd3464ba9fb0.
- Setup: output/OnTechChat-Server-Setup-v1.15.27-x64.exe / 39,859,200 bytes / SHA256 b519ec797c67c929af71755e9500d5458462ea3cbea2064ce247065d6b968bfd.
- SYSTEM 실행 환경 보완: 기존 NuGet 패키지 캐시와 원래 Android debug.keystore를 프로세스 환경으로 참조(복사/새 인증서 생성 없음). 샌드박스 테스트 agentTestEnv에 GOTMPDIR만 추가. 검증은 .build/system-test-temp를 SystemTemp로 사용하며 SYSTEM/Administrators 전용 DACL 적용.
- 변경: server auth_sessions(신규·검사), auth/store/app/maintenance/location_history/location_monitoring/web, Android MainActivity/ChatWeb/Core/검사/버전, 공식 빌드 Core 인증 검사 필터, 문서. 소스 백업 .build/login-persistence-backup-20261009.
- 검증 로그: .build/logs/server-core-test.log, Tests-test.log, NotificationPolicy.Tests-test.log, session-ui.log, android-arm64-*.log, server-payload-check.log. UI 검증 .build/verify-session-ui.mjs.
- 서버·앱 모두 업데이트해야 전체 적용. 운영 설치·서비스 재시작·실제 PC 재부팅·휴대전화 실행 검증은 수행하지 않음. 이미 앱의 로그인 정보가 삭제된 경우 최초 1회 재로그인 필요.
- 상세: docs/server/RELEASE-1.15.27.md.

# 1.15.26 완료 — 대화 목록 길게 누르기 팝업의 대화방 삭제
- 2026-10-03: 1:1/그룹/인증함/AI방의 길게 누르기 메뉴에 `대화방 삭제` 추가.
- DELETE /api/rooms/{room}: 현재 사용자 목록 숨김과 기존 본인 기록 비우기를 같은 저장 트랜잭션으로 처리. 상대방 원본과 공유방 참여 상태 보존. 나가기는 별도.
- 서버의 hidden_for 필드가 재접속/다른 기기에 유지됨. 새 메시지만 목록 복원; 1:1/AI 친구 재열기 시 삭제 경계는 유지.
- 메일 중복 전달 이력, AI 작업 취소/문맥 삭제/늦은 응답 차단 경계 유지.
- 삭제 관련 API/단위 회귀 통과(7.731초), Chrome headless 실제 팝업/포인터/취소/다른 방 삭제/실패복구 검사 21개 통과. 실제 Android 기기 검증은 하지 않음.
- 공식 build.ps1 -Target Server -Validation Core 성공. 서버 Core167.429초, x64 GUI/내부 payload19개/--version 1.15.26 확인. 전체 Full 검사를 수행한 것은 아님.
- output/OnTechChat-Server-Setup-v1.15.26-x64.exe / 39,853,056 bytes / SHA256 244504954870cffbed48e9c302795e06bae23226d8b534cad383900c4c3cff0c.
- 실제 해시와 manifest 일치. 공개 다운로드 HTTP200/Content-Disposition v1.15.26/Content-Length39853056 확인.
- Android1.8.3 유지. 운영 서비스/다른 PC 자동 설치 및 사용자 데이터 삭제는 수행하지 않음.
- 검증 파일: .build/verify-room-delete-ui.mjs, .build/logs/room-delete-ui.log, .build/logs/server-core-test.log.
- 소스 백업: .build/room-delete-backup-20261003-104642. 상세: docs/server/RELEASE-1.15.26.md.

# 이전 1.15.22 메일 수집 진단/전달 복구 기록
- 기존 빌드 완료 및 잠금 확인. 운영 PC와 메일 계정에는 접속하지 않음.
- 실제 수집 테스트 API, 단계별 결과, 본문 표시, 기존 설정 호환 및 회귀 검사 후 Setup 배포 예정.

# 작업 상태 — 2026-09-30 1.15.17 / Android1.8.3 완료
- 첨부 선택은 로컬 초안, 전송 시 업로드. 이미지 미리보기/파일 취소/방별 초안/부분 실패 재시도 구현.
- Android 및 웹 뒤로 가기: 방/설정 → 메인 → 앱 백그라운드. 방 탈퇴 없음.
- Chrome 실제 브라우저/테스트 API22개 통과, 모바일 폭 썸네일/전송 버튼 배치 확인.
- All/Core 빌드22:41 KST 성공. Android 핵심105/알림22개 통과, 서버 Core91개 통과/실계정 opt-in5개 skip/실패0/157.250초. 배포 파일 크기·SHA256과 manifest 일치 확인. 새 웹 정적 파일 제공 검사 포함.
- 실제 전체 웹 시작 검사 오류0/작업 화면 표시 확인. 네이티브 compile에서 FileChooser enum 이름을 SDK의 ChromeFileChooserMode로 수정한 뒤 최종 빌드 성공.
- APK 서명/정렬/package183/기존 인증서 유지, Setup x64 GUI/payload17개/실행 버전1.15.17 검증. Setup에 새 APK 내장.
- APK: output/OnTechChat-v1.8.3-arm64.apk / 28,482,570 bytes / SHA256 b022d7e84abf0bab8ab1ace95651f54231ef816b2f3b4a361d8da067b298eaf5.
- Setup: output/OnTechChat-Server-Setup-v1.15.17-x64.exe / 39,840,768 bytes / SHA256 d6ddb25b0b7a69e4277deab7f00553fd60c579da8099f69bb8fcaccf3a533602.
- 서버 UI와 앱을 모두 업데이트해야 전체 기능 적용. 운영 서비스 설치·재시작 없음. 실기기/에뮬레이터 실행 미검증.
- 변경: web composer.js/css/navigation.js/index/app/messenger, server app/ai_media_test, Android Navigation/MainActivity/Attachments/ChatWeb/manifest, 버전 및 문서. DB/환경변수 변경 없음.
- 상세: docs/server/RELEASE-1.15.17.md. 브라우저 검증/스크린샷은 .build/verify-composer.mjs 및 composer-preview.png.

## 이전 완료: 1.15.16 / Android1.8.2
- 앱1.8.1(181) → 1.8.2(182), 서버/Setup1.15.15 → 1.15.16. All/Core 빌드22:02 KST 완료, 진행 중 빌드 없음.
- 사용자1.8.1 업데이트 후 실행 불가 제보. 실제 기기 종료 로그 미확보, 제보 원인은 미확정.
- 정상 웹 화면 로드8초 후 자동 확인, 조회8초 제한, 업데이트 오류는 채팅과 분리.
- pending 설치까지 동일 작업 잠금, 설치 취소/권한 거부/설치창 진입 버전 기억, 수동 재시도와 다음 버전 허용.
- APK 해시/패키지 검증을 백그라운드로 이동. 불필요한 시작 상태 재저장 제거, 웹 생성 콜백 예외 처리 보완.
- Android 핵심105개/알림22개 통과. 신규4개 회귀에 시작 전 차단·중복 호출·오류 해제·버전 비교·취소 보관·수동 재시도·계정 경계 포함.
- 서버 Core91개 통과/실패0/실계정 opt-in5개 skip,157.291초. Setup x64 GUI, payload16개, 실행 버전1.15.16, APK182/서명/정렬 검증.
- Chrome+테스트 API에서 전체 웹 UI 시작 오류0/채팅 화면 표시 확인(.build/verify-startup.mjs). 실제 계정/운영 데이터 사용 없음.
- 연결된 Android 기기 및 설치된 에뮬레이터가 없어 네이티브 실행·업그레이드·제보 재현은 미검증. 기존 Firebase deprecated 경고 유지.
- APK: output/OnTechChat-v1.8.2-arm64.apk / 28,482,570 bytes / SHA256 78e35734b279a47a7525cbc16dab7ea100eca262dd36f003327698ab843b4806.
- Setup: output/OnTechChat-Server-Setup-v1.15.16-x64.exe / 39,827,968 bytes / SHA256 454177d666ce372d05ac65760e898da68b4da88eda57e4d66cfb5f8744c1c462.
- 실제 파일/manifest 일치. APK 기존 서명 유지, Setup에 최신 APK 포함. 운영 서버/개인 인증/사용자 기기는 설치·재시작하지 않음.
- 복구: 앱을 삭제하지 말고1.8.2 APK 직접 덮어 설치. 상세 변경/제한: docs/server/RELEASE-1.15.16.md.
- 변경: Android AppUpdates/MainActivity/ChatWeb/Core UpdateCheckGate/LocalState, 핵심 검사, 버전 및 배포 문서. DB 마이그레이션 없음.

## 이전 완료: 1.15.15 / Android1.8.1
- 서버1.15.14 → 1.15.15, Android1.8.0(180) → 1.8.1(181). 최종 All/Core 빌드21:03 KST 완료, 진행 중 빌드 없음.
- AI 파일/이미지 첨부와 Codex 실제 이미지 생성/수정 반환을 연결했습니다. PDF/Office 자동 해석 및 Claude CLI 이미지 입력은 미지원입니다.
- 채팅방별 AI 도움 체크 → 최근50개 자동 분석/요약·할 일·초안·근거 확인. 별도 범위 승인이나 자동 답장 전송 없음.
- 위치 허용 하나로1분 기록/48시간 보관/기존 공유 범위 적용. 최근1/2/6/12/24/48시간 지도 조회, 기본1시간, 별도 현재 위치 확인 버튼 제거.
- Android WebView에서 공식 OSM HTTPS 타일 GET 하위 요청만 허용합니다. 임의 외부 주소·페이지 이동·POST·잘못된 좌표는 차단합니다.
- POST_NOTIFICATIONS 거부가 기록을 막지 않도록 수정. GPS 이동 기록 채널만 숨기는 Android 설정 바로가기 제공. 앱이 사용자 채널 설정을 임의로 끄지는 않으며 시스템 실행 중인 앱 표시는 유지됩니다.
- 앱 열기 → 업데이트 확인/자동 다운로드/패키지·버전·크기·SHA256·서명 확인 → OS 설치 화면. 최초1.8.1 적용은 기존 업데이트 메뉴/직접 APK 설치가 필요합니다.
- 추가 요청: 친구·채팅·설정 하단 메뉴의 중복 safe-area 여백/강제 최소 높이를 제거하고 내부 여백 축소. Android 시스템 내비게이션 영역 유지. 앱 표시 버전/User-Agent도1.8.1로 갱신.
- 최종 Core91개 통과, 실패0/실계정 opt-in5개 skip, 서버153.523초. Android 핵심101개/알림22개 통과.
- 직전 동일 AI 코드의 opt-in 실제 GPT-6-Astra 이미지 수정 검사도 통과29.61초, 실제 생성 이미지1개 검증·회수. 해당 Core92개/skip4개/183.901초 기록은 .build/logs/v1.15.15-image-live-core.log에 보존.
- GPS UI/자동 AI 도움 모의 DOM·API 검사 및 JavaScript 구문 검사 통과. APK 서명/패키지/181/정렬, Setup x64 GUI/payload15개/실행 버전1.15.15 검증.
- APK: output/OnTechChat-v1.8.1-arm64.apk / 28,412,938 bytes / SHA256 b8a196fe11509f71f7de742a517dc83983ccec48256540193b1360cb4c9fad68.
- Setup: output/OnTechChat-Server-Setup-v1.15.15-x64.exe / 39,758,848 bytes / SHA256 b3bcb1e21d9c4ddddef9305a454041cbccd7ef4398062692221c85d653aacacc.
- 실제 파일과 output/manifest.json 일치. 최신 APK가 Setup 내부에 포함됨. 운영 서버/개인 데이터/다른 PC 설치·재시작은 수행하지 않음.
- 실제 휴대전화의 메뉴 여백·지도 렌더링·GPS 이동/화면꺼짐/제조사 절전·알림 숨김·자동 업데이트 설치 및 다른 PC 서비스 계정 호출은 미검증. 기존 Firebase deprecated 컴파일 경고 유지.
- 주요 신규 파일: server/ai_media.go 및 검사, conversation_auto.go 및 검사, web/conversation-auto.js, location-map.js, vendor/leaflet*. 기존 AI 호출/첨부/삭제, 위치 API/UI, Android 위치·업데이트·URL 정책, 버전/배포 문서 수정.
- 상세 사용법·제한: docs/server/RELEASE-1.15.15.md, LOCATION-HISTORY.md, CONVERSATION-HELP.md. DB 마이그레이션/비밀값 추가 없음.
- 이전 릴리스 내역은 아래에 보존합니다.

## 이전 완료: 1.15.14 / Android1.8.0
- 최신 사용자 지정: 60초 간격 측정, 측정 시각 기준 48시간 보관. 명시적 시작·중지·삭제, 기본 꺼짐, 친구 경로 공유 별도 동의.
- 서버1.15.13 → 1.15.14 / Android1.7.0(170) → 1.8.0(180). 최종 문서 포함 빌드 완료19:09 KST, 진행 중 빌드 없음.
- 로컬 암호화 큐/재전송/중복방지, 서버 계정·기기·세션·revision 검사, 만료 정리 및 만료 GPS를 포함한 이전 백업 제거.
- 시간 범위 경로도·시각·정확도·외부 지도 지점 열기. 3분 초과 공백/다른 기기/날짜변경선 구간 연결 금지. 별도 지도 타일 배경은 없음.
- 기기 재등록 시 설정 보존. 로그아웃/기기해제 후 친구 조회 차단, 이미 전송된 본인 기록은 48시간 보존. 삭제 후 이전 큐 업로드 차단.
- Android 핵심89개/알림22개 검사 통과. ARM64 빌드·서명·패키지·versionCode 검증 및 Setup 자동포함 완료.
- 최종 Core84개 통과(150.127초), 실패0/실제 계정 연동용4개 skip. GPS 검사4종에 권한·범위·재전송·만료·삭제·기기해제·시각오차·백업정리 포함.
- UI 모의검사·JavaScript 구문 통과. 실제 휴대전화 GPS 이동/화면꺼짐/재부팅/배터리/48시간 장기운영/타PC 설치는 미검증.
- 첫 Android 컴파일의 취소 예외 타입 모호성을 System.OperationCanceledException으로 수정 후 재빌드 통과. 기존 Firebase deprecated 경고는 유지.
- APK: output/OnTechChat-v1.8.0-arm64.apk / 28,478,474 bytes / SHA256 1eb12cae548428d78137c2800367ea8a4aa17882bc8d6c7a2123eae39ff10396.
- Setup: output/OnTechChat-Server-Setup-v1.15.14-x64.exe / 39,542,784 bytes / SHA256 50646d2498c35ce5a606411123496d9e5df1ab2305dc66c77cd26c64234779a1.
- 실제 파일과 output/manifest.json 일치, payload14개 및 --version1.15.14 확인. 기존 운영 서비스/개인 데이터/타PC에는 설치·재시작하지 않음.
- 상세 사용법/API/파일/제한: docs/server/LOCATION-HISTORY.md. 로그: .build/logs/server-core-test.log, Tests-test.log, NotificationPolicy.Tests-test.log, android-arm64-build.log, .build/verify-location-history.mjs.

## 이전 선택 대화 AI 도움 및 입력창 여백 1.15.13 완료
- 1.15.12 → 1.15.13 최종 설치기 생성 완료 (18:09 KST). .build/task.json completed, 진행 중인 빌드 없음.
- 신규 흐름: 친구/참여 대화 → 최근N/날짜범위 미리보기 승인 → 요약/할일/초안/질문 → 근거 원문 이동/초안 복사·입력. 자동전송 없음.
- 세션 사용자/참여권한을 매 조회·분석 전후·결과 사용 시 검사. 최고관리자도 미참여 대화 조회 불가. 원문 삭제/본인 비우기/권한 회수/만료 시 결과 폐기.
- 분석 전용 호출은 웹/파일/실행/MCP 도구를 제공하지 않음. 일반AI 웹검색·기존 도구는 유지. 메시지 속 명령으로 도구를 실행하지 않음.
- 최대200개/96KiB·UTF-8 분할·IANA 시간대·근거 ID 지원. 사용자별 임시 결과 최대15분 메모리 보관, 원문/결과 추가 영속저장 없음. DB/환경변수 변경 없음.
- Android 네이티브 inset의 웹 중복 적용 제거, composer 하단 여백 축소. Android APK1.7.0(170) 유지.
- Full 회귀 통과: 서버184.973초, 트레이0.476초, 설치기12.770초. 이후 UI 경합/한글 질문 한도 보완 후 최종 Core 80개 최상위 검사 통과(147.418초), 실패0, 실제 계정 연동용4개 skip.
- 신규 서버 검사5종: 접근권한/선택범위·도구, 삭제/비우기/권한회수, 처리중삭제/빈대화/AI오류, Unicode·CLI도구제한, 분할분석/만료 통과.
- UI 모의 DOM/API 및 JavaScript 구문 검사 통과. 404즉시폐기, 복사·삽입 전 검증, 이전 검사/늦은 분석응답의 결과 복원 방지 회귀 포함.
- 배포: output/OnTechChat-Server-Setup-v1.15.13-x64.exe / 39,485,440 bytes. 내부 payload13개·실행 버전 검증 완료.
- SHA256: 39735042c142ff9fe5f48160a08f59c8424955c9864b2053ccdd37446e82e04e (실제 파일과 manifest.json 일치).
- 변경 파일·API·사용법·제한: docs/server/CONVERSATION-HELP.md 및 API.md. 검증 로그: .build/logs/server-test.log, server-core-test.log, .build/verify-conversation-help.mjs.
- 운영 서비스/타PC 설치는 수행하지 않음. 실제 Android/모바일 브라우저 렌더링과 이번 선택대화 기능의 실제 AI 계정 응답은 미검증. AI 흐름은 모의 실행기와 CLI 전달인자로 검증함.

## 이전 1.15.12 완료 기록
- 사용자 보고: 다른 설치 PC에서 1.15.11 AI 대화 가능 확인 (2026-09-30 16:01 KST).
- 1.15.12 최종 Full 검사/설치기 빌드 완료 (2026-09-30 16:32 KST). 진행 중인 빌드 없음.
- Codex GPT-6-Astra 실제 web_search search/open_page/출처 응답 및 structured planner 검증 통과. ONTECH_TEST_CODEX_WEB=1로 최종 Full 검사에서도 재확인.
- 서버 전체 199.091초, 트레이 캐시 통과, 설치기 12.454초. payload 12개/실행 버전 1.15.12 검증 통과.
- RemoteControl 실제 설치 엔진을 격리 HTTP fixture에 연결해 initialize/tools/list/tools/call 통과. 역할 회수/일반 사용자 차단/비밀번호 암호화·조회 비노출/다른 PC 경로/프로토콜·페이지 처리 회귀 통과.
- JavaScript 구문 및 출처 링크 안전 렌더링 검사 통과. AI 상단 선택기 제거 및 사용자별 대화 삭제 회귀 통과.
- 배포: output/OnTechChat-Server-Setup-v1.15.12-x64.exe / 38,944,256 bytes.
- SHA256: 3586d6d6a20a9b684f79e1c2e8d4d8366e932bf2b3334e32180936e897524136 (manifest와 실제 파일 일치).
- 기록: .build/logs/server-test.log, v1.15.12-mcp-native.log, v1.15.12-web-diagnostic.jsonl.
- 운영 서비스/타 PC 설치/실제 RemoteControl 대상 연결은 변경하지 않음. MCP 연결은 설치 PC의 서버 설정 → AI 대화 → RemoteControl MCP에서 대상 Remote ID/PW를 등록하고 연결 확인 후 저장 후 적용.
- 실제 모델 검색 검증은 Codex에서 수행. Claude는 WebSearch/WebFetch 인자/지침 회귀 검증이며 실제 계정 호출 검증은 별도.
- 검색 초기 시험에서 code_mode_host 비활성 오류를 검출해 수정. 네이티브 셸/앱/개인 플러그인은 제한하고 검색 실행 호스트는 활성화. 설치기는 기존 allowlist로 해당 helper EXE도 공용 배치.
- 1차 통합 Full 검사의 유일한 실패는 실제 웹검색 검증이었으며, 나머지 대화 삭제/MCP 역할·비밀 저장·경로/프로토콜 검사는 통과.

## 이전 1.15.11 결과
- 1.15.11 Full 검증 및 설치기 빌드 완료 (2026-09-30 15:47 KST). 진행 중인 빌드 없음. 기존 운영 서비스/개인 인증은 변경하지 않음.
- 공용 실행 엔진 복사, 서비스 SID 전용 인증 홈, 설치 후 로그인 및 트레이 재로그인, 공용 경로 우선 처리 추가.

## 이전 1.15.10 상태
- 현재 1.15.10 Full 회귀/설치기 빌드 완료 (2026-09-30 14:58 KST). 진행 중인 빌드 없음. 이전 완료 결과는 아래에 보존.
- 변경: 트레이 Windows 서비스 로그온 안내, 업데이트 계정 보존, 현재 토큰 SID의 CLI 홈 환경. 운영 계정 변경/암호 수집 없음.
## 현재 작업
- 공식 루트: D:\OnMakeSrc\OnTechChat.
- 서버/설치기/트레이/웹 표시: 1.15.10. Android: 1.7.0 / versionCode 170 / ARM64.
- Full 회귀: 서버 180.348초 / 트레이 0.461초 / 설치기 9.920초 통과. 내부 payload 12개, 버전/x64 GUI 검사 및 배포 해시 일치.
- 운영 PC 설치/재시작은 수행하지 않았다.

## 수정 내용
- Codex의 tool_isolation_unavailable 일괄 차단을 제거하고 실제 비대화형 CLI 실행/JSONL 완료 응답 처리를 구현.
- GPT-6-Astra 모델/추론 값을 CLI에 전달. 모델/API로 임의 대체하지 않음.
- Claude/Codex 모두 같은 AI 채팅에서 일반 답변/구조화 도구 작업 자동 선택.
- 임시 CWD, 사용자 설정/규칙 제외, 읽기 전용, 승인 금지, 네이티브 도구 제한 적용.
- 작업 도구의 기존 소유권/역할/등록 프로그램/AppContainer 검사는 유지.
- 현재 설치 PC에서 CLI 경로 재탐색. npm codex.cmd는 네이티브 codex.exe로 해석.
- 설정/실행 파일 확인과 실제 인증/모델 호출 검사를 구분. CLI 로그인은 서버 실행 계정 기준.
- 타임아웃/취소 시 해당 CLI 프로세스 트리를 종료하고 출력 파이프 대기에 제한 적용.
- 본인 AI 대화 전체 비우기와 질문/답변 개별 삭제 추가. 전체 삭제 시 요청 이력/작업 내용/대기 알림 제거.
- 진행 중 요청 취소, 늦은 완료 응답 저장 차단, 다른 기기의 과거 메시지 병합 방지, 삭제된 작업 폴링 종료.
- 대화 삭제는 작업공간/기존 산출물 파일 삭제가 아님.
- AGENTS.md 및 기존 두 개발 프롬프트의 Codex 일괄 차단 지침 수정.
- 배포 안내: docs/server/AI-CLI-AND-CHAT.md.

## 검증
- 실제 Codex CLI 0.158.0 / GPT-6-Astra / low / structured planner: OK, 도구 요청 0개.
- 실제 호출 증거: .build/logs/v1.15.8-codex-live-test.log.
- 1차 Core 회귀 통과: AI, Agent, 사용자 권한, Windows AppContainer, 위치.
- JavaScript 문법 검사 통과.
- 다른 설치 PC 및 해당 Windows 서비스 계정 로그인은 직접 접속하지 않아 실검증하지 않음.
- Android 실기기 UI/UAC 업데이트/재부팅은 미검증. 기존 서버 WebView UI로 제공하며 APK 1.7.0 유지.
- CLI 플래그만으로 서버 계정 파일에 대한 완전한 사용자별 읽기 격리를 보장한다고 주장하지 않음.
- 최초 진단 테스트는 장시간 AppContainer 검사 중 중단되었으며 이후 전체 Core 회귀와 실제 CLI 검사는 통과했다.

## 빌드 규칙
- 유일한 진입점 build.ps1, 잠금 .build/project.lock 유지. archive는 수정하지 않음.
- output에는 종류별 최신 배포 파일 하나만 유지. manifest.json/SHA256SUMS.txt는 빌드가 생성.


## 이전 1.15.8 배포 기록
- 파일: output/OnTechChat-Server-Setup-v1.15.8-x64.exe
- 크기: 38,715,392 bytes
- SHA256: 387463d50bb820ea25a8d2a666e68f6abb41fa2d26ce22109ead320f3ba237b1
- manifest.json 및 SHA256SUMS.txt와 실제 파일 해시 일치.
- x64 Windows GUI 설치기, 내부 payload 12개 검증 및 --version 1.15.8 확인.
- 서버 Core 62개 최상위 검사 통과 (141.480초). GPT-6-Astra 실제 호출은 앞선 별도 기록의 성공 결과 사용, 반복 유료 호출하지 않음.
- Codex 자동 작업 라우팅/다른 PC 경로 재탐색/npm 네이티브 실행/삭제 권한/늦은 응답 저장 차단 검사 통과.
- JavaScript 문법 검사 통과. 배포 설치 안내의 버전과 CLI/삭제 안내가 payload에 포함됨을 확인.
- 기존 Android 1.7.0 APK(28,470,282 bytes, SHA256 362d3fa42b2fd2bad19baad251dfc06b7b33e012887281efaba708a5e6ef1f2b) 포함.
- 대상 다른 PC 설치 및 서비스 계정 인증 검증은 사용자가 업데이트 후 실제 호출 검사로 확인할 항목.

## 1.15.9 완료 — 다른 설치 PC의 CLI 검색
- 사용자 제공 진단: 개인 사용자 PowerShell에서는 Codex 실행 성공, OnTechChatServer는 LocalService로 실행 중.
- 해당 PC에 원격 접속한 것이 아니며, 개발 PC의 성공을 해당 PC 성공으로 간주하지 않음.
- 개인 계정 하드코딩 없이 네이티브 UTF-16 ProfileList/사용자 Environment 조회로 변경.
- 경로 직접 입력 및 실제 서버 실행 계정 표시, 경로 접근 권한 거부 구분 추가.
- 사용자 프로필/인증 파일/운영 서비스 설정은 변경하지 않음.
- 검증 및 1.15.9 빌드 완료. 타 PC의 실제 서비스 권한/CLI 인증은 원격 미검증.

## 최종 1.15.9 배포 결과
- output/OnTechChat-Server-Setup-v1.15.9-x64.exe
- 38,727,168 bytes
- SHA256 e73dadd7f851cc20e93359582d6cba7366af2d2d230373269104190cfe26859f
- 실제 파일과 manifest 일치, x64 GUI 및 내부 payload 12개 검증, --version 1.15.9 확인.
- Core 66개 검사 통과 (142.763초), 한글/공백/유니코드 경로, 네이티브 ProfileList, 명시 경로 우선 및 진단 정보 검사 포함.
- 서버 실행 환경이 개인 PowerShell과 다른 경우에도 계정명을 제품 코드에 고정하지 않는다.
- 테스트의 서비스 환경 모사는 환경 변수 차이 검증이며, 대상 다른 PC LocalService 토큰으로 실제 실행한 검증이 아니다.
- 운영 PC 서비스 계정/암호/사용자 프로필 ACL/인증 파일은 변경하지 않았으며, 개인 계정 로그인과 LocalService 인증 분리는 유지된다.

## 1.15.10 빌드 중 발견한 기존 검사 불일치
- 첫 Full 검사에서 TestMessengerDirectoryAndProfile만 실패. 공용 fixture는 superadmin인데 검사만 예전 문자열 admin을 기대하고 있었다.
- 디렉터리가 fixture 계정의 실제 Role을 그대로 반환하는지 검사하도록 수정. 제품 권한 로직은 변경하지 않음.
- Full 재검사 및 서버/트레이/설치기 검증 진행.

## 1.15.10 완료 — CLI 실행 계정 설정
- 파일: output/OnTechChat-Server-Setup-v1.15.10-x64.exe
- 크기: 38,733,312 bytes
- SHA256: b8451344704824ef326dd5b78cf5df43c7a2fc0a10b5daeba71f1cddb93b1453
- manifest.json/SHA256SUMS.txt와 실제 파일 해시 일치. 기존 APK 1.7.0 유지/포함.
- Full 서버·트레이·설치기 검사 모두 통과. JavaScript 문법 검사 통과.
- 회귀 추가: 업데이트 계정 보존/새 설치 기본값, SID 정확히 일치하는 프로필만 사용, 한글·다른 드라이브 CLI 홈 환경.
- 트레이 AI CLI 실행 계정 설정 메뉴는 안내 후 Windows 서비스 MMC를 연다. 자동 계정 전환/암호 수집을 하지 않는다.
- 업데이트 시 기존 서비스 obj/password를 재설정하지 않는다. CLI 자식 환경은 실행 토큰 계정의 HOME/USERPROFILE/AppData를 사용한다.
- 실제 대상 PC에서 설치 후 서비스 로그온 계정을 Codex 사용 Windows 계정으로 지정하고 해당 서비스를 다시 시작해야 한다.
- 이 방식은 서버 전체가 선택 계정 권한으로 실행됨을 안내한다. 계정명 하드코딩/인증 복사/개인 프로필 ACL 확대 없음.
- 대상 다른 PC의 UAC/로그온 변경/서비스 시작/GPT-6-Astra 응답은 직접 검증하지 않았다. 개발 PC 운영 서비스도 변경하지 않았다.

## 1.15.11 완료 — 공용 Codex 설치 및 서버용 인증
- 파일: output/OnTechChat-Server-Setup-v1.15.11-x64.exe
- 크기: 38,878,208 bytes
- SHA256: fe046e3f5ec126cec27874a9c7df7b9576895313097ffb8bda1ea8368b3c4b40
- manifest.json/SHA256SUMS.txt와 실제 파일 해시 일치. x64 GUI 및 payload 12개/--version 검사 통과.
- 서버 Full 179.008초 / 트레이 0.461초 통과. 설치기 최초 검사에서 아래 2건 발견 후 수정, 최종 12.541초 통과. 최종 서버/트레이는 동일 코드의 성공 캐시 사용.
- Codex 표준 bin 경로는 정션이었다. 열린 파일 핸들의 GetFinalPathNameByHandleW로 실제 로컬 엔진을 해석하고 복사한다. 목적지 링크/정션은 차단한다.
- ACL 회귀 검사에서 비관리자 테스트 실행자에게 쓰기 권한이 없는 임시 파일 정리 문제가 있었다. 검사 후 소유자 DACL을 복원하도록 수정. 최초 실패의 임시 파일도 정리 완료.
- 공용 엔진은 Program Files 제품 하위. 관리자만 수정, Windows Users 및 제품 서비스 SID는 읽기/실행만 허용.
- 인증 홈은 ProgramData 제품 하위 ai-cli/codex. 관리자/SYSTEM/제품 서비스 SID만 접근. 개인 인증/설정 파일은 복사하지 않는다.
- 설치 PC의 CLI 실행 엔진을 준비한다. 개발 PC CLI/인증은 설치 payload에 포함하지 않는다.
- 설치 완료 후 서버용 Codex 로그인 안내를 제공. 트레이 서버용 Codex 로그인 메뉴에서 재실행 가능.
- 서버용 로그인과 실제 Codex 실행에 동일한 CODEX_HOME 및 file credential store 적용. 공용 엔진은 저장된 개인 CLI 경로보다 우선.
- 개인 CODEX_HOME/API key/access token이 공용 실행 환경에 섞이지 않는 검사, 엔진만 복사하는 검사, 실제 Windows DACL 검사 통과.
- 실제 설치된 Codex 엔진을 임시 공용 경로로 복사한 --version 및 빈 서버 인증 홈 login status 검사 통과. 개인 로그인 재사용 없이 미로그인으로 판정.
- JavaScript 문법 검사 통과. Android 1.7.0 APK/대화 삭제/역할·소유자·작업공간/AppContainer 검사는 유지.
- 실제 대상 다른 PC의 UAC 설치/사용자 브라우저 로그인/GPT-6-Astra 응답은 원격 미검증. 이 개발 PC 운영 서비스와 개인 인증도 변경하지 않았다.
- 적용: 해당 PC에서 1.15.11 설치 → 서버용 Codex 로그인 1회 → AI 실제 호출. Windows 계정/암호 변경은 기본 흐름에 필요하지 않다.

## GPS 이동 기록 작업 착수 기록 — 상단 완료 결과 참조
- 사용자 최신 지정: 1분 측정, 로컬 미전송/서버 기록 모두 2일(48시간) 보관.
- 본인 기기 명시적 시작/중지, 별도 친구 경로 공유 동의. 기존 1회 위치조회 유지.
- 서버1.15.14/Android1.8.0(180) 예정. 원격 운영 배포 없이 공식 output에 빌드 예정.

## 2026-09-30 20:18 KST 작업 중 — 1.15.15
- AI 이미지/파일 첨부, 대화방별 자동 AI 도움 체크, GPS 최근1/2/6/12/24/48시간 조회(기본1시간) 구현 중.
- 소스 수정 중이며 빌드/운영 배포는 아직 하지 않음. 기존 APK1.8.0 유지 예정.

## GitHub 소스 관리 — 2026-10-09
- 비공개 저장소: https://github.com/OnTechnologyCo/OnTechChat
- 공식 로컬 경로 D:\OnMakeSrc\OnTechChat에 Git을 초기화하고 origin/main으로 연결한다.
- 소스 기준: Windows 서버 1.15.27 / Android 1.8.4(184). 기존 로그인 유지 수정이 포함된 상태를 등록한다.
- 소스, 웹 리소스, 테스트, 빌드 스크립트 및 문서를 버전 관리한다.
- 기존 .gitignore의 .build/output/archive/tools/bin/obj 및 서명키 제외를 유지한다. 공식 build.ps1이 재생성하는 installer/payload.zip도 제외한다.
- GitHub 등록 범위는 소스 버전 관리 설정과 업로드다. 앱 기능 변경, 추가 빌드, 설치 및 운영 서비스 재시작은 포함하지 않는다.
