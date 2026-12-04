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

	// 2. Manual AI profile avatar & status message (strictly per-user isolated)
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
	// Bob can fetch his AI avatar; Alice still gets 404 (per-user isolation)
	status, b, h := request(t, s, bt, "GET", "/api/ai/avatar", nil)
	expectStatus(t, status, 200, b)
	if h.Get("Content-Type") != "image/jpeg" || len(b) == 0 {
		t.Fatalf("unexpected ai avatar payload")
	}
	status, b, _ = request(t, s, at, "GET", "/api/ai/avatar", nil)
	expectStatus(t, status, 404, b)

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
		u := st.Users[aliceID]
		if u.AIAvatarRevision == "" || u.AIAvatarImage == "" {
			t.Fatal("AI avatar not persisted")
		}
		raw, err := base64.StdEncoding.DecodeString(u.AIAvatarImage)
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
		if st.Users[aliceID].AIAvatarRevision != "" || st.Users[aliceID].AIAvatarImage != "" {
			t.Fatal("AI avatar not reset")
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
}
