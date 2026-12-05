package server

import (
	"context"
	"encoding/json"
	"net"
	"strings"
	"testing"
)

func TestAgentBotToolsChatLocationWebAndPCInfo(t *testing.T) {
	dir := t.TempDir()
	st, err := openStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	cfg := defaults()
	cfg.DataDir = dir
	a := &App{
		store: st,
		cfg:   cfg,
		hub:   &Hub{},
	}
	mgr := &agentJobManager{app: a}

	var adminID, aliceID, bobID string
	if err := st.update(func(s *State) error {
		admin := User{ID: "u-admin", Username: "admin", DisplayName: "관리자", Role: roleSuperadmin}
		alice := User{ID: "u-alice", Username: "alice", DisplayName: "앨리스", Role: roleUser, StatusMessage: "회의 중"}
		bob := User{ID: "u-bob", Username: "bob", DisplayName: "밥", Role: roleUser}
		s.Users[admin.ID] = admin
		s.Users[alice.ID] = alice
		s.Users[bob.ID] = bob
		adminID, aliceID, bobID = admin.ID, alice.ID, bob.ID

		// Alice shares location with all friends; Bob does NOT share location.
		s.Sessions["sess-alice"] = Session{UserID: alice.ID, Persistent: true, Expires: now() + 3600}
		s.Devices["dev-alice"] = Device{
			ID:     "dev-alice",
			UserID: alice.ID,
			LocationSharing: &LocationGrant{
				Enabled:     true,
				Scope:       "all_friends",
				Revision:    "rev-1",
				SessionHash: "sess-alice",
			},
			LocationHistory: &LocationHistoryGrant{
				Enabled:     true,
				Share:       true,
				Revision:    "rev-1",
				SessionHash: "sess-alice",
				Since:       now() - 600,
			},
		}
		if s.LocationHistory == nil {
			s.LocationHistory = map[string][]LocationHistoryPoint{}
		}
		s.LocationHistory[alice.ID] = []LocationHistoryPoint{
			{DeviceID: "dev-alice", Revision: "rev-1", Latitude: 37.5665, Longitude: 126.9780, Accuracy: 12, Captured: now() - 120},
		}
		s.LocationHistory[bob.ID] = []LocationHistoryPoint{
			{DeviceID: "dev-bob", Revision: "rev-b", Latitude: 35.1796, Longitude: 129.0756, Accuracy: 15, Captured: now() - 120},
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	adminJob := AgentJob{ID: "job-1", OwnerID: adminID, ProjectID: "proj-1"}
	aliceJob := AgentJob{ID: "job-2", OwnerID: aliceID, ProjectID: "proj-2"}
	proj := AgentProject{ID: "proj-1", OwnerID: adminID, StorageKey: "auto-admin"}

	// 1. chat.list_friends
	res := mgr.executeTool(context.Background(), adminJob, proj, AgentToolCall{ID: "c1", Name: "chat.list_friends"})
	if !res.OK || !strings.Contains(res.Output, `"alice"`) || !strings.Contains(res.Output, `"location_shared":true`) {
		t.Fatalf("chat.list_friends unexpected: %+v", res)
	}

	// 2. chat.send_message to alice by Korean display name
	res = mgr.executeTool(context.Background(), adminJob, proj, AgentToolCall{
		ID: "c2", Name: "chat.send_message", Target: "앨리스", Content: "안녕하세요! 회의 10분 전입니다.",
	})
	if !res.OK || !strings.Contains(res.Output, `"sent":true`) {
		t.Fatalf("chat.send_message failed: %+v", res)
	}

	// 3. chat.list_rooms & chat.read_messages
	res = mgr.executeTool(context.Background(), adminJob, proj, AgentToolCall{ID: "c3", Name: "chat.list_rooms"})
	if !res.OK || !strings.Contains(res.Output, "alice") {
		t.Fatalf("chat.list_rooms unexpected: %+v", res)
	}
	res = mgr.executeTool(context.Background(), adminJob, proj, AgentToolCall{ID: "c4", Name: "chat.read_messages", Target: "alice", Limit: 5})
	if !res.OK || !strings.Contains(res.Output, "회의 10분 전입니다") {
		t.Fatalf("chat.read_messages unexpected: %+v", res)
	}

	// 4. location.check_user: allowed for alice, DENIED for bob even by superadmin!
	res = mgr.executeTool(context.Background(), adminJob, proj, AgentToolCall{ID: "c5", Name: "location.check_user", Target: "alice", Hours: 2})
	if !res.OK || !strings.Contains(res.Output, "37.5665") {
		t.Fatalf("location.check_user(alice) failed: %+v", res)
	}
	res = mgr.executeTool(context.Background(), adminJob, proj, AgentToolCall{ID: "c6", Name: "location.check_user", Target: "bob", Hours: 2})
	if res.OK || !strings.Contains(res.Summary, "위치 공유를 허용하지 않았습니다") {
		t.Fatalf("location.check_user(bob) must be denied even for superadmin, got %+v", res)
	}

	// 5. web.fetch SSRF protection blocks loopback/private/link-local/non-http
	for _, blocked := range []string{
		"http://127.0.0.1:8787/healthz",
		"http://localhost/admin",
		"http://169.254.169.254/latest/meta-data/",
		"http://192.168.0.1/",
		"file:///C:/Windows/win.ini",
	} {
		r := mgr.executeTool(context.Background(), adminJob, proj, AgentToolCall{ID: "w-" + blocked, Name: "web.fetch", Target: blocked})
		if r.OK {
			t.Fatalf("web.fetch must block %s, got %+v", blocked, r)
		}
	}
	if isPublicWebIP(net.ParseIP("100.64.0.1")) || isPublicWebIP(net.ParseIP("10.0.0.1")) || !isPublicWebIP(net.ParseIP("93.184.216.34")) {
		t.Fatal("isPublicWebIP classification mismatch")
	}

	// 6. pc.system_info: superadmin allowed, standard user denied
	res = mgr.executeTool(context.Background(), adminJob, proj, AgentToolCall{ID: "p1", Name: "pc.system_info"})
	if !res.OK || !strings.Contains(res.Output, `"server_version"`) {
		t.Fatalf("pc.system_info for admin failed: %+v", res)
	}
	res = mgr.executeTool(context.Background(), aliceJob, proj, AgentToolCall{ID: "p2", Name: "pc.system_info"})
	if res.OK {
		t.Fatalf("pc.system_info must be denied for non-admin: %+v", res)
	}

	// 7. Validate bob cannot read admin<->alice direct room
	var directRoomID string
	var parsed map[string]any
	_ = json.Unmarshal([]byte(mgr.executeTool(context.Background(), adminJob, proj, AgentToolCall{ID: "c7", Name: "chat.send_message", Target: "alice", Content: "ping"}).Output), &parsed)
	directRoomID, _ = parsed["room_id"].(string)
	bobJob := AgentJob{ID: "job-3", OwnerID: bobID, ProjectID: "proj-3"}
	res = mgr.executeTool(context.Background(), bobJob, proj, AgentToolCall{ID: "c8", Name: "chat.read_messages", Target: directRoomID})
	if res.OK {
		t.Fatalf("bob must not read admin<->alice direct room: %+v", res)
	}
}

func TestAuthRetention3HoursAndAutoUpdateSemVer(t *testing.T) {
	c := defaults()
	if c.AuthRetentionMinutes != 180 || c.Mail.MaxAgeMinutes != 180 || !c.AutoUpdate.Enabled {
		t.Fatalf("unexpected defaults: auth=%d mail=%d autoUpdate=%+v", c.AuthRetentionMinutes, c.Mail.MaxAgeMinutes, c.AutoUpdate)
	}
	if err := c.validate(); err != nil {
		t.Fatalf("defaults must validate: %v", err)
	}

	// Old 15-min default migrates once to 180 min; custom 12-min stays 12 min
	st, err := openStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	oldDefault := defaults()
	oldDefault.AuthRetentionMinutes = 15
	oldDefault.Mail.MaxAgeMinutes = 15
	migrated, err := migrateConfiguration(oldDefault, st)
	if err != nil || migrated.AuthRetentionMinutes != 180 || migrated.Mail.MaxAgeMinutes != 180 || !migrated.AuthRetentionMigrated180 {
		t.Fatalf("expected 15->180 migration, got auth=%d mail=%d flag=%v err=%v", migrated.AuthRetentionMinutes, migrated.Mail.MaxAgeMinutes, migrated.AuthRetentionMigrated180, err)
	}
	custom := defaults()
	custom.AuthRetentionMinutes = 12
	custom.Mail.MaxAgeMinutes = 12
	kept, err := migrateConfiguration(custom, st)
	if err != nil || kept.AuthRetentionMinutes != 12 {
		t.Fatalf("custom 12-min retention must be preserved, got %d err=%v", kept.AuthRetentionMinutes, err)
	}

	// SemVer comparison
	if compareSemVer("1.15.55", "1.15.54") <= 0 || compareSemVer("1.15.54", "1.15.54") != 0 || compareSemVer("1.15.53", "1.15.54") >= 0 {
		t.Fatal("compareSemVer mismatch")
	}
}
