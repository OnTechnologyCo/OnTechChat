package server

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

func TestDeleteUserAuthorizationCascadeAndProtection(t *testing.T) {
	a, s, admin, bob, eve := testApp(t)
	adminTok := loginTest(t, s, admin.Username)
	bobTok := loginTest(t, s, bob.Username)
	eveTok := loginTest(t, s, eve.Username)

	// 1. Non-superadmin (regular user) cannot delete anyone.
	code, body, _ := request(t, s, bobTok, http.MethodDelete, "/api/users/"+eve.ID, map[string]any{
		"current_password": testPassword,
	})
	expectStatus(t, code, 403, body)

	// 2. Superadmin cannot delete self.
	code, body, _ = request(t, s, adminTok, http.MethodDelete, "/api/users/"+admin.ID, map[string]any{
		"current_password": testPassword,
	})
	expectStatus(t, code, 400, body)

	// 3. Superadmin must provide valid current_password.
	code, body, _ = request(t, s, adminTok, http.MethodDelete, "/api/users/"+bob.ID, map[string]any{
		"current_password": "wrong-password",
	})
	expectStatus(t, code, 401, body)

	// Seed rich data owned by / linked to bob:
	// - avatar media file on disk
	// - personal AI room + message + attachment file on disk + AIRequest + AISchedule
	// - device + location history + location request + access grant + agent project
	// - group chat owned by bob (shared with eve) -> ownership must transfer to eve
	// - solo group chat owned by bob -> must be deleted
	// - 1:1 direct chat with eve + message -> must remain readable by eve with can_send=false and unread_count=0
	avatarID, _, err := a.writeAvatarMediaFile([]byte("GIF89a\x01\x00\x01\x00\x80\x00\x00\x00\x00\x00\xff\xff\xff!\xf9\x04\x01\x00\x00\x00\x00,\x00\x00\x00\x00\x01\x00\x01\x00\x00\x02\x02D\x01\x00;"))
	if err != nil {
		t.Fatal(err)
	}
	avatarPath, _ := a.avatarMediaPath(avatarID)
	aiFileID := randomID()
	aiFilePath := filepath.Join(a.cfg.DataDir, "files", aiFileID)
	if err := os.WriteFile(aiFilePath, []byte("secret-ai-file"), 0600); err != nil {
		t.Fatal(err)
	}

	var (
		bobAuthRoomID string
		bobAIRoomID   = "ai-room-bob-del"
		sharedGroupID = "group-shared-del"
		soloGroupID   = "group-solo-del"
		directRoomID  = "direct-bob-eve-del"
	)
	err = a.store.update(func(st *State) error {
		b := st.Users[bob.ID]
		b.AvatarMediaID = avatarID
		b.AvatarMIME = "image/gif"
		st.Users[bob.ID] = b

		e := st.Users[eve.ID]
		if e.Favorites == nil {
			e.Favorites = map[string]bool{}
		}
		e.Favorites[bob.ID] = true
		st.Users[eve.ID] = e

		for rid, rm := range st.Rooms {
			if rm.Kind == "auth" && rm.OwnerID == bob.ID {
				bobAuthRoomID = rid
			}
		}

		st.Rooms[bobAIRoomID] = Room{ID: bobAIRoomID, Name: "온테크 AI", OwnerID: bob.ID, Kind: "ai", Created: now(), Members: map[string]int64{bob.ID: 0}}
		st.AIDefaultRooms[bob.ID] = bobAIRoomID
		st.Messages = append(st.Messages, Message{ID: st.NextMessage, RoomID: bobAIRoomID, UserID: bob.ID, Username: bob.Username, Kind: "file", Text: "ai.txt", FileID: aiFileID, Created: now()})
		st.NextMessage++
		st.Files[aiFileID] = Attachment{ID: aiFileID, RoomID: bobAIRoomID, UserID: bob.ID, Name: "ai.txt", MIME: "text/plain", Size: 14, Created: now()}
		st.AIRequests["req-bob-1"] = AIRequest{ID: "req-bob-1", RoomID: bobAIRoomID, OwnerID: bob.ID, Status: aiQueued, CreatedAt: now()}
		st.AISchedules["sched-bob-1"] = AISchedule{ID: "sched-bob-1", OwnerID: bob.ID, RoomID: bobAIRoomID, Title: "매일 알림", Enabled: true}

		st.Rooms[sharedGroupID] = Room{ID: sharedGroupID, Name: "팀방", OwnerID: bob.ID, Kind: "chat", Created: now(), Members: map[string]int64{bob.ID: 0, eve.ID: 0}}
		st.Rooms[soloGroupID] = Room{ID: soloGroupID, Name: "혼자방", OwnerID: bob.ID, Kind: "chat", Created: now(), Members: map[string]int64{bob.ID: 0}}

		bobMsgID := st.NextMessage
		st.NextMessage++
		eveMsgID := st.NextMessage
		st.NextMessage++
		st.Rooms[directRoomID] = Room{ID: directRoomID, Name: "1:1 대화", OwnerID: bob.ID, Kind: "direct", DirectKey: directKey(bob.ID, eve.ID), Created: now(), Members: map[string]int64{bob.ID: 0, eve.ID: eveMsgID}}
		st.Messages = append(st.Messages,
			Message{ID: bobMsgID, RoomID: directRoomID, UserID: bob.ID, Username: bob.Username, Kind: "text", Text: "안녕 이브", Created: now()},
			Message{ID: eveMsgID, RoomID: directRoomID, UserID: eve.ID, Username: eve.Username, Kind: "text", Text: "안녕 밥", Created: now()},
		)

		st.Devices["dev-bob-1"] = Device{ID: "dev-bob-1", UserID: bob.ID, Token: "fcm-tok", Name: "Bob Phone", Updated: now()}
		if st.LocationHistory == nil {
			st.LocationHistory = map[string][]LocationHistoryPoint{}
		}
		st.LocationHistory[bob.ID] = []LocationHistoryPoint{{ID: "pt1", Latitude: 37.5, Longitude: 127.0, Captured: now()}}
		if st.LocationRequests == nil {
			st.LocationRequests = map[string]LocationRequest{}
		}
		st.LocationRequests["lr-1"] = LocationRequest{ID: "lr-1", RequesterID: eve.ID, TargetID: bob.ID, Status: "pending"}
		st.AgentProjects["proj-bob"] = AgentProject{ID: "proj-bob", OwnerID: bob.ID, Name: "BobProj", Enabled: true}
		st.AccessGrants["grant-bob"] = AccessGrant{ID: "grant-bob", SubjectID: eve.ID, ResourceType: "user", ResourceID: bob.ID, Actions: []string{"user.manage"}}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	// 4. Superadmin deletes bob with valid password.
	code, body, _ = request(t, s, adminTok, http.MethodDelete, "/api/users/"+bob.ID, map[string]any{
		"current_password": testPassword,
	})
	expectStatus(t, code, 200, body)

	// 5. Bob's existing session is immediately revoked (401).
	code, body, _ = request(t, s, bobTok, http.MethodGet, "/api/me", nil)
	expectStatus(t, code, 401, body)

	// 6. Verify physical files cleaned up.
	if _, err := os.Stat(avatarPath); !os.IsNotExist(err) {
		t.Fatalf("expected bob avatar file removed, stat err=%v", err)
	}
	if _, err := os.Stat(aiFilePath); !os.IsNotExist(err) {
		t.Fatalf("expected bob AI attachment removed, stat err=%v", err)
	}

	// 7. Verify state cascade cleanup & ownership transfer.
	_ = a.store.view(func(st *State) error {
		if _, exists := st.Users[bob.ID]; exists {
			t.Fatal("bob still in st.Users")
		}
		if _, exists := st.Rooms[bobAuthRoomID]; exists {
			t.Fatal("bob personal auth room still exists")
		}
		if _, exists := st.Rooms[bobAIRoomID]; exists {
			t.Fatal("bob personal AI room still exists")
		}
		if _, exists := st.Rooms[soloGroupID]; exists {
			t.Fatal("solo group room still exists")
		}
		shared, ok := st.Rooms[sharedGroupID]
		if !ok {
			t.Fatal("shared group room was unexpectedly deleted")
		}
		if shared.OwnerID != eve.ID {
			t.Fatalf("expected shared group owner transferred to eve (%s), got %s", eve.ID, shared.OwnerID)
		}
		if _, stillMem := shared.Members[bob.ID]; stillMem {
			t.Fatal("deleted bob still member of shared group")
		}
		if _, exists := st.Devices["dev-bob-1"]; exists {
			t.Fatal("bob device still exists")
		}
		if _, exists := st.LocationHistory[bob.ID]; exists {
			t.Fatal("bob location history still exists")
		}
		if _, exists := st.LocationRequests["lr-1"]; exists {
			t.Fatal("bob location request still exists")
		}
		if _, exists := st.AISchedules["sched-bob-1"]; exists {
			t.Fatal("bob AI schedule still exists")
		}
		if _, exists := st.AIRequests["req-bob-1"]; exists {
			t.Fatal("bob AI request still exists")
		}
		if _, exists := st.AgentProjects["proj-bob"]; exists {
			t.Fatal("bob agent project still exists")
		}
		if _, exists := st.AccessGrants["grant-bob"]; exists {
			t.Fatal("bob access grant still exists")
		}
		if st.Users[eve.ID].Favorites[bob.ID] {
			t.Fatal("bob still in eve favorites")
		}
		return nil
	})

	// 8. Verify surviving user (eve) sees direct room gracefully: title="삭제된 사용자", can_send=false, message display_name="bob (삭제됨)", unread_count=0.
	code, body, _ = request(t, s, eveTok, http.MethodGet, "/api/rooms", nil)
	expectStatus(t, code, 200, body)
	var rooms []map[string]any
	if err := json.Unmarshal(body, &rooms); err != nil {
		t.Fatal(err)
	}
	foundDirect := false
	for _, m := range rooms {
		if m["id"] == directRoomID {
			foundDirect = true
			if m["name"] != "삭제된 사용자" || m["can_send"] != false {
				t.Fatalf("unexpected direct room summary after peer deletion: %+v", m)
			}
		}
	}
	if !foundDirect {
		t.Fatal("expected eve direct room to remain visible for history")
	}

	code, body, _ = request(t, s, eveTok, http.MethodGet, "/api/rooms/"+directRoomID+"/messages", nil)
	expectStatus(t, code, 200, body)
	rawMsgs, _ := decodeMap(t, body)["messages"].([]any)
	if len(rawMsgs) != 2 {
		t.Fatalf("expected 2 direct messages preserved, got %d", len(rawMsgs))
	}
	msg0 := rawMsgs[0].(map[string]any)
	msg1 := rawMsgs[1].(map[string]any)
	if msg0["display_name"] != "bob (삭제됨)" || msg0["unread_count"].(float64) != 0 {
		t.Fatalf("unexpected deleted-sender message rendering: %+v", msg0)
	}
	if msg1["unread_count"].(float64) != 0 {
		t.Fatalf("expected deleted peer not counted as unread on eve message, got %+v", msg1)
	}

	// 9. Deleted username can be re-created cleanly.
	code, body, _ = request(t, s, adminTok, http.MethodPost, "/api/users", map[string]any{
		"username": bob.Username,
		"password": testPassword,
	})
	expectStatus(t, code, 201, body)
}
