package server

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"
)

func TestProfilePresenceAndAIProfileAvatar(t *testing.T) {
	a, s, admin, bob, _ := testApp(t)
	at := loginTest(t, s, admin.Username)
	bt := loginTest(t, s, bob.Username)

	// 1. User presence status update & SSE online/offline resolution
	status, b, _ := request(t, s, bt, "PATCH", "/api/profile", map[string]any{
		"display_name":    "Bob",
		"status_message":  "집중 중",
		"presence_status": "busy",
		"avatar_color":    "mint",
	})
	expectStatus(t, status, 200, b)
	prof := decodeMap(t, b)
	if prof["presence_status"] != "busy" || prof["presence"] != "busy" {
		t.Fatalf("expected busy presence, got %+v", prof)
	}

	// Reject invalid presence status
	status, b, _ = request(t, s, bt, "PATCH", "/api/profile", map[string]any{
		"display_name":    "Bob",
		"presence_status": "invisible_hack",
		"avatar_color":    "mint",
	})
	expectStatus(t, status, 400, b)

	// Auto mode reflects live Hub SSE subscription
	status, b, _ = request(t, s, bt, "PATCH", "/api/profile", map[string]any{
		"display_name":    "Bob",
		"presence_status": "auto",
		"avatar_color":    "mint",
	})
	expectStatus(t, status, 200, b)
	if decodeMap(t, b)["presence"] != "offline" {
		t.Fatalf("expected offline without SSE, got %s", b)
	}
	bobID := decodeMap(t, b)["id"].(string)
	_, unsub, becameOnline, ok := a.hub.subscribeWithPresence(bobID)
	if !ok || !becameOnline {
		t.Fatal("hub subscribe failed")
	}
	status, b, _ = request(t, s, bt, "GET", "/api/me", nil)
	expectStatus(t, status, 200, b)
	if decodeMap(t, b)["presence"] != "online" {
		t.Fatalf("expected online with active SSE, got %s", b)
	}
	if !unsub() {
		t.Fatal("expected becameOffline=true on last unsubscribe")
	}
	status, b, _ = request(t, s, bt, "GET", "/api/me", nil)
	expectStatus(t, status, 200, b)
	if decodeMap(t, b)["presence"] != "offline" {
		t.Fatalf("expected offline after SSE close, got %s", b)
	}

	// 2. Single shared OnTech AI avatar & status message (identical across ALL users!)
	var jpgBuf bytes.Buffer
	small := image.NewRGBA(image.Rect(0, 0, 64, 64))
	small.Set(10, 10, color.RGBA{R: 37, G: 99, B: 235, A: 255})
	if err := jpeg.Encode(&jpgBuf, small, &jpeg.Options{Quality: 85}); err != nil {
		t.Fatal(err)
	}
	status, b, _ = request(t, s, bt, "PATCH", "/api/ai/profile", map[string]any{
		"avatar_image":   base64.StdEncoding.EncodeToString(jpgBuf.Bytes()),
		"status_message": "언제든 물어보세요",
	})
	expectStatus(t, status, 200, b)
	res := decodeMap(t, b)
	if res["avatar_revision"] == "" || res["status_message"] != "언제든 물어보세요" {
		t.Fatalf("unexpected ai profile response: %s", b)
	}
	// Both Bob AND Admin see the exact same single OnTech AI avatar & status message
	status, bobImg, h := request(t, s, bt, "GET", "/api/ai/avatar", nil)
	expectStatus(t, status, 200, bobImg)
	if h.Get("Content-Type") != "image/jpeg" || len(bobImg) == 0 {
		t.Fatalf("unexpected ai avatar payload")
	}
	status, adminImg, _ := request(t, s, at, "GET", "/api/ai/avatar", nil)
	expectStatus(t, status, 200, adminImg)
	if !bytes.Equal(bobImg, adminImg) {
		t.Fatal("all users must see the exact same single OnTech AI avatar")
	}
	status, bobFriendsRaw, _ := request(t, s, bt, "GET", "/api/ai/friends", nil)
	expectStatus(t, status, 200, bobFriendsRaw)
	status, adminFriendsRaw, _ := request(t, s, at, "GET", "/api/ai/friends", nil)
	expectStatus(t, status, 200, adminFriendsRaw)
	var bobFriends, adminFriends []map[string]any
	_ = json.Unmarshal(bobFriendsRaw, &bobFriends)
	_ = json.Unmarshal(adminFriendsRaw, &adminFriends)
	if len(bobFriends) != 1 || len(adminFriends) != 1 ||
		bobFriends[0]["avatar_revision"] != adminFriends[0]["avatar_revision"] ||
		bobFriends[0]["status_message"] != adminFriends[0]["status_message"] ||
		bobFriends[0]["mood"] != adminFriends[0]["mood"] ||
		bobFriends[0]["presence"] != adminFriends[0]["presence"] {
		t.Fatalf("all users must see identical OnTech AI identity/mood/status: bob=%+v admin=%+v", bobFriends, adminFriends)
	}

	// 3. AI self-change avatar with large non-square generated PNG -> auto center-cropped 160x160 JPEG
	var largePNG bytes.Buffer
	big := image.NewRGBA(image.Rect(0, 0, 512, 256))
	for y := 0; y < 256; y++ {
		for x := 0; x < 512; x++ {
			big.SetRGBA(x, y, color.RGBA{R: 79, G: 70, B: 229, A: 255})
		}
	}
	if err := png.Encode(&largePNG, big); err != nil {
		t.Fatal(err)
	}
	var aliceID string
	_ = a.store.view(func(st *State) error {
		for _, u := range st.Users {
			if u.ID != bobID {
				aliceID = u.ID
				break
			}
		}
		return nil
	})
	media := &aiMedia{Generated: []aiGeneratedImage{{Data: largePNG.Bytes(), MIME: "image/png"}}}
	_ = a.store.update(func(st *State) error {
		if !applyAIAvatarChange(st, aliceID, "apply_generated", media) {
			t.Fatal("applyAIAvatarChange(apply_generated) returned false")
		}
		prof := st.AIProfiles[defaultAIProfileID]
		if prof.AvatarRevision == "" || prof.AvatarImage == "" {
			t.Fatal("shared AI avatar not persisted")
		}
		raw, err := base64.StdEncoding.DecodeString(prof.AvatarImage)
		if err != nil {
			t.Fatal(err)
		}
		cfg, format, err := image.DecodeConfig(bytes.NewReader(raw))
		if err != nil || format != "jpeg" || cfg.Width != 160 || cfg.Height != 160 {
			t.Fatalf("expected 160x160 jpeg, got %dx%d %s (%v)", cfg.Width, cfg.Height, format, err)
		}
		if !applyAIAvatarChange(st, aliceID, "reset", nil) {
			t.Fatal("applyAIAvatarChange(reset) returned false")
		}
		if st.AIProfiles[defaultAIProfileID].AvatarRevision != "" || st.AIProfiles[defaultAIProfileID].AvatarImage != "" {
			t.Fatal("shared AI avatar not reset")
		}
		return nil
	})

	// 4. Planner schema validation for ai_avatar_action
	turn, err := decodeAgentTurn([]byte(`{"final":"프로필 아이콘을 바꿨어요!","tool_calls":[],"ai_avatar_action":"apply_generated"}`))
	if err != nil || turn.AIAvatarAction != "apply_generated" {
		t.Fatalf("unexpected planner turn: %+v err=%v", turn, err)
	}
	if _, err := decodeAgentTurn([]byte(`{"final":"","tool_calls":[],"ai_avatar_action":"invalid"}`)); err == nil {
		t.Fatal("invalid ai_avatar_action accepted")
	}
	var codexSchema map[string]any
	if err := json.Unmarshal([]byte(codexAgentSchema()), &codexSchema); err != nil {
		t.Fatal(err)
	}
	reqFields := codexSchema["required"].([]any)
	foundAction := false
	for _, f := range reqFields {
		if f == "ai_avatar_action" {
			foundAction = true
		}
	}
	if !foundAction {
		t.Fatalf("codexAgentSchema missing ai_avatar_action in required: %v", reqFields)
	}

	// 5. Living AI identity, mood, memory isolation, secret filtering, idle boredom, and autonomous avatar toggle
	_ = a.store.update(func(st *State) error {
		turn := AgentPlannerTurn{
			Final:           "작업을 깔끔히 마쳤습니다!",
			AIMood:          "proud",
			AIStatusMessage: "방금 어려운 작업을 해내서 뿌듯해요!",
			AIMemoryNote:    "실패 원인을 로그로 먼저 확인하면 해결이 빠르다.",
			AIUserMemory:    "간결한 한국어 요약을 선호함",
			AIAvatarAction:  "apply_generated",
		}
		sharedChanged, userChanged := applyAIPersonaUpdate(st, bobID, turn, media, "")
		if !sharedChanged || !userChanged {
			t.Fatalf("expected sharedChanged and userChanged, got %v %v", sharedChanged, userChanged)
		}
		// Sensitive email/password notes must be filtered out of shared identity notes
		badTurn := AgentPlannerTurn{
			AIMemoryNote: "secret@example.com 비밀번호는 1234",
			AIUserMemory: "내 비밀번호 1234",
		}
		applyAIPersonaUpdate(st, bobID, badTurn, nil, "")
		p := st.AIProfiles[defaultAIProfileID]
		if p.Mood != "proud" || p.StatusMessage != "방금 어려운 작업을 해내서 뿌듯해요!" || p.AvatarRevision == "" {
			t.Fatalf("unexpected persona state: %+v", p)
		}
		if len(p.IdentityNotes) != 1 || p.IdentityNotes[0].Text != "실패 원인을 로그로 먼저 확인하면 해결이 빠르다." {
			t.Fatalf("unexpected identity notes (secret filter failed?): %+v", p.IdentityNotes)
		}
		if len(st.Users[bobID].AIMemoryNotes) != 1 {
			t.Fatalf("unexpected bob user memories: %+v", st.Users[bobID].AIMemoryNotes)
		}
		// Alice sees shared identity notes but NOT Bob's personal user memories
		aliceSnap := buildAgentPersonaSnapshot(st, aliceID)
		if len(aliceSnap.IdentityNotes) != 1 || len(aliceSnap.UserMemories) != 0 {
			t.Fatalf("cross-user memory leak detected: %+v", aliceSnap)
		}
		// Multi-user concurrent jobs set busy mood & WasBusyDelay for the later user
		tsNow := now()
		st.AgentJobs["busy-job-1"] = AgentJob{ID: "busy-job-1", OwnerID: bobID, Status: agentRunning, CreatedAt: tsNow - 8, StartedAt: tsNow - 8}
		st.AgentJobs["busy-job-2"] = AgentJob{ID: "busy-job-2", OwnerID: aliceID, Status: agentPlanning, CreatedAt: tsNow - 5, StartedAt: tsNow}
		busySnap := buildAgentPersonaSnapshotForJob(st, st.AgentJobs["busy-job-2"])
		if !busySnap.WasBusyDelay || busySnap.ActiveJobsCount < 2 || busySnap.OtherUsersActive < 1 || busySnap.QueuedWaitSeconds < 5 || busySnap.Mood != "busy" {
			t.Fatalf("expected busy multi-user snapshot, got %+v", busySnap)
		}
		delete(st.AgentJobs, "busy-job-1")
		delete(st.AgentJobs, "busy-job-2")
		// After 4 hours idle, effective mood naturally drifts to bored
		mood, _, _, dot := resolveEffectiveAIMood(st, p, true, p.LastInteractionAt+4*3600)
		if mood != "bored" || dot != "away" {
			t.Fatalf("expected bored/away after 4h idle, got %s/%s", mood, dot)
		}
		return nil
	})

	// Bob can clear his own memories; non-superadmin cannot clear shared memories
	status, b, _ = request(t, s, bt, "DELETE", "/api/ai/memories?scope=shared", nil)
	expectStatus(t, status, 403, b)
	status, b, _ = request(t, s, bt, "DELETE", "/api/ai/memories?scope=user", nil)
	expectStatus(t, status, 200, b)
	// Superadmin can toggle autonomous_avatar_allowed
	status, b, _ = request(t, s, at, "PATCH", "/api/ai/profile", map[string]any{"autonomous_avatar_allowed": false})
	expectStatus(t, status, 200, b)
	if decodeMap(t, b)["autonomous_avatar_allowed"] != false {
		t.Fatalf("expected autonomous_avatar_allowed=false, got %s", b)
	}

	// 6. Editable AI name propagates across profile, default AI rooms, /api/ai/friends, and planner prompt
	status, b, _ = request(t, s, at, "PATCH", "/api/ai/profile", map[string]any{"name": ""})
	expectStatus(t, status, 400, b)
	// Create Bob's default AI room first
	_ = a.store.update(func(st *State) error {
		st.Rooms["ai-room-bob"] = Room{ID: "ai-room-bob", Kind: "ai", Name: "온테크 AI", OwnerID: bobID, Members: map[string]int64{bobID: now()}, AIProfileID: defaultAIProfileID}
		st.AIDefaultRooms[aiDefaultRoomKey(bobID, defaultAIProfileID)] = "ai-room-bob"
		return nil
	})
	status, b, _ = request(t, s, at, "PATCH", "/api/ai/profile", map[string]any{"name": "자비스"})
	expectStatus(t, status, 200, b)
	if decodeMap(t, b)["name"] != "자비스" {
		t.Fatalf("expected renamed AI name '자비스', got %s", b)
	}
	status, b, _ = request(t, s, bt, "GET", "/api/ai/friends", nil)
	expectStatus(t, status, 200, b)
	if !bytes.Contains(b, []byte(`"name":"자비스"`)) {
		t.Fatalf("bob /api/ai/friends did not reflect renamed AI: %s", b)
	}
	_ = a.store.view(func(st *State) error {
		if st.Rooms["ai-room-bob"].Name != "자비스" {
			t.Fatalf("default AI room name not synced: %q", st.Rooms["ai-room-bob"].Name)
		}
		snap := buildAgentPersonaSnapshot(st, bobID)
		if snap.Name != "자비스" {
			t.Fatalf("persona snapshot name = %q, want 자비스", snap.Name)
		}
		prompt, err := agentPlannerPrompt(AgentPlannerInput{Request: "안녕", AIPersona: snap})
		if err != nil || !bytes.Contains([]byte(prompt), []byte("'자비스'")) {
			t.Fatalf("planner prompt did not use renamed AI name: %v", err)
		}
		return nil
	})
}
