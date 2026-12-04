# Google Play 스토어 배포 가이드 (OnTech Chat)

---

## 0. `najhna@gmail.com` 계정으로 바로 Play 스토어에서 설치하기 (내부 테스트 — 심사 대기 없음)
> **참고**: Play 스토어에서 어떤 구글 계정(`najhna@gmail.com`)에 설치 권한을 줄지는 `.aab` 파일 내부가 아니라 **Google Play Console**에서 설정합니다. 아래 순서대로 등록하면 **구글 심사 없이 수 분 내에** `najhna@gmail.com` 계정의 Play 스토어에서 바로 설치할 수 있습니다.

1. [Google Play Console](https://play.google.com/console) 로그인 → 앱 선택 (최초라면 **앱 만들기**로 `온테크 채팅` 생성).
2. 왼쪽 메뉴 **테스트 → 내부 테스트(Internal testing)** 이동.
3. **테스터** 탭 → **이메일 목록 만들기** → `docs\play-store\testers.csv` 업로드 또는 `najhna@gmail.com` 직접 입력 후 저장·체크.
4. **새 버전 만들기** → `output\OnTechChat-v1.8.12-play.aab` 업로드 → **버전 검토 → 내부 테스트 출시 시작**.
5. **테스터** 탭 하단의 **링크 복사** → 휴대전화(`najhna@gmail.com`으로 Play 스토어 로그인된 기기)에서 링크 열기 → **초대 수락** → **Google Play에서 다운로드** 클릭!

*(Play Console 없이 오늘 바로 휴대전화에 설치해 테스트하려면 `output\OnTechChat-v1.8.12-arm64.apk`를 직접 설치할 수도 있습니다.)*

---

## 1. Play Store 전용 빌드 (AAB + 업로드 키 서명)
Google Play는 `.aab`(Android App Bundle), 비-디버그 릴리스 업로드 키 서명, `REQUEST_INSTALL_PACKAGES` 권한 제거를 필수로 요구합니다.

1. **업로드 키스토어 최초 1회 생성** (Git에 포함되지 않는 `.build/play-keys/`에 저장됨):
   ```powershell
   .\scripts\new-play-upload-key.ps1
   ```
   > **중요**: 생성된 `.build\play-keys\ontechchat-upload.jks`와 `signing.json`을 반드시 안전한 오프라인 백업(USB/비밀번호 관리자)에 보관하세요. 키를 분실하면 Play Console에서 업로드 키 재설정을 신청해야 합니다.

2. **Play Store AAB 빌드 및 자동 검증**:
   ```powershell
   .\build.ps1 -Target PlayStore
   ```
   - 출력 파일: `output\OnTechChat-v1.8.12-play.aab`
   - 자동 검증 항목:
     - `REQUEST_INSTALL_PACKAGES` 권한 완전 제거 확인
     - Google Play 스토어 업데이트 링크 전환(`PLAY_STORE` 빌드 플래그)
     - 비-디버그 4096비트 RSA 업로드 키 서명(`jarsigner -verify`) 확인
     - `targetSdkVersion 36` / `minSdkVersion 26` / `arm64-v8a` 64비트 네이티브 페이로드 확인

---

## 2. 스토어 등록정보 에셋 (준비 완료)
- **고해상도 앱 아이콘 (512×512 PNG)**: `docs\play-store\icon-512.png`
- **그래픽 이미지 (1024×500 PNG)**: `docs\play-store\feature-graphic-1024x500.png`
- **앱 이름**: 온테크 채팅
- **간단한 설명 (80자 이내)**:
  > 그룹 채팅, 실시간 GPS 위치 공유, AI 스마트 대화를 하나의 프라이빗 서버에서 안전하게 이용하세요.
- **자세한 설명 예시**:
  > 온테크 채팅(OnTech Chat)은 팀·가족·지인을 위한 프라이빗 자체 서버 메신저입니다.
  >
  > • 1:1 및 그룹 채팅, 사진·파일 첨부, 읽음 확인
  > • 선택적 GPS 이동 경로 기록(1분 간격, 최근 48시간 자동 삭제) 및 허용한 친구 간 위치 공유
  > • AI 대화 및 채팅방 자동 요약·할 일·답장 도우미
  > • HTTPS 암호화 통신 및 Android Keystore 기반 세션 보호
  >
  > ※ 사용하려면 자체 운영 중인 OnTech Chat HTTPS 서버 주소와 발급받은 계정이 필요합니다.

---

## 3. Google Play Console 필수 정책 제출 항목

### 개인정보처리방침 URL
- 서버 1.15.36 이상 배포 후 별도 로그인 없이 접근 가능:
  `https://<운영-도메인>/privacy` (예: `https://chat.ontechdev.com/privacy`)

### 데이터 보안 (Data Safety)
- **수집 데이터**:
  - 개인 정보: 사용자 ID / 이름 (앱 기능, 계정 관리)
  - 메시지: 인앱 메시지 및 첨부파일 (앱 기능, 사용자 지정 자체 서버에만 저장)
  - 위치: 정확한 위치 / 대략적 위치 (**선택 사항**, 사용자가 위치 조회 허용을 직접 켠 경우에만 수집, 48시간 후 자동 삭제)
  - 기기 또는 기타 ID: FCM 푸시 알림 토큰 (앱 기능 — 푸시 알림)
- **제3자 공유**: 없음 (광고·마케팅·분석 수집 없음)
- **전송 중 암호화**: 예 (HTTPS/TLS 강제)
- **데이터 삭제 방법 제공**: 예 (앱 내 이동 기록 전체 삭제·대화 삭제·로그아웃 및 서버 관리자 계정 삭제)

### 백그라운드 위치 권한 (`ACCESS_BACKGROUND_LOCATION`) 선언
- **앱 내 명시적 사전 고지(Prominent Disclosure)**: 사용자가 `GPS 이동 기록`을 활성화할 때 앱이 닫혀 있거나 사용 중이 아닐 때도 위치 데이터를 수집한다는 동의 팝업을 먼저 표시합니다.
- **심사 제출용 안내 문구**:
  > 사용자가 명시적으로 '내 위치 조회 허용'을 켠 경우, 앱이 닫혀 있거나 백그라운드 상태일 때도 1분 간격으로 이동 경로를 기록(최근 48시간 보관)하고 허용한 친구의 위치 조회 요청에 응답하기 위해 백그라운드 위치 권한을 사용합니다. 기본값은 꺼짐이며 언제든 앱 내에서 중지 및 전체 삭제할 수 있습니다.
- **권장**: 실제 기기에서 `메뉴 → GPS 이동 기록 → 켜기 → 사전 고지 동의 → 항상 허용 선택 → 지도 경로 확인` 과정을 30초 내외 화면 녹화로 첨부하면 심사가 빠릅니다.

### 포그라운드 서비스 권한 (`FOREGROUND_SERVICE_LOCATION`) 선언
- 용도: 사용자가 직접 켠 1분 간격 GPS 이동 경로 기록 및 위치 조회 응답 중 Android 위치 포그라운드 서비스 유지(상주 알림 표시).

### 앱 액세스 (App Access)
- 자체 서버 로그인 앱이므로 Play Console **앱 콘텐츠 → 앱 액세스**에 심사위원이 로그인해 테스트할 수 있는 **운영 HTTPS 서버 주소 + 테스트 아이디/비밀번호**를 반드시 등록하세요.
