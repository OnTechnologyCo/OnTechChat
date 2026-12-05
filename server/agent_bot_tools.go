package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

var (
	webFetchScriptStyleRe = regexp.MustCompile(`(?is)<(script|style|noscript|svg)[^>]*>.*?</(script|style|noscript|svg)>`)
	webFetchTitleRe       = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)
	webFetchTagRe         = regexp.MustCompile(`(?s)<[^>]+>`)
)

func kstLocation() *time.Location {
	return time.FixedZone("KST", 9*3600)
}

func resolveAgentPeerUser(st *State, ownerID, rawTarget string) (User, error) {
	q := strings.TrimSpace(rawTarget)
	if q == "" {
		return User{}, bad("대상 사용자를 지정하세요.")
	}
	if u, ok := st.Users[q]; ok && !u.Disabled && u.ID != ownerID {
		return u, nil
	}
	low := strings.ToLower(q)
	for _, u := range st.Users {
		if u.Disabled || u.ID == ownerID {
			continue
		}
		if strings.ToLower(strings.TrimSpace(u.Username)) == low {
			return u, nil
		}
	}
	matches := []User{}
	for _, u := range st.Users {
		if u.Disabled || u.ID == ownerID {
			continue
		}
		if strings.ToLower(strings.TrimSpace(u.DisplayName)) == low {
			matches = append(matches, u)
		}
	}
	if len(matches) == 1 {
		return matches[0], nil
	}
	if len(matches) > 1 {
		names := make([]string, 0, len(matches))
		for _, m := range matches {
			names = append(names, m.Username)
		}
		sort.Strings(names)
		return User{}, bad("같은 표시 이름의 사용자가 여러 명입니다. 아이디를 지정하세요: " + strings.Join(names, ", "))
	}
	return User{}, notfound()
}

func (m *agentJobManager) toolChatListFriends(q AgentJob) AgentToolResult {
	res := AgentToolResult{ID: "", Name: "chat.list_friends"}
	type friendItem struct {
		UserID         string `json:"user_id"`
		Username       string `json:"username"`
		DisplayName    string `json:"display_name,omitempty"`
		Presence       string `json:"presence"`
		StatusMessage  string `json:"status_message,omitempty"`
		LocationShared bool   `json:"location_shared"`
	}
	items := []friendItem{}
	_ = m.app.store.view(func(st *State) error {
		users := sortedUsers(st)
		for _, peer := range users {
			if peer.Disabled || peer.ID == q.OwnerID {
				continue
			}
			shared := false
			for _, d := range st.Devices {
				if d.UserID == peer.ID && historyGrantActive(st, d) && d.LocationHistory.Share && grantAllowsRequester(st, d, q.OwnerID, false) {
					shared = true
					break
				}
			}
			items = append(items, friendItem{
				UserID:         peer.ID,
				Username:       peer.Username,
				DisplayName:    peer.DisplayName,
				Presence:       effectivePresence(peer, m.app.hub.isOnline(peer.ID)),
				StatusMessage:  peer.StatusMessage,
				LocationShared: shared,
			})
		}
		return nil
	})
	raw, _ := json.Marshal(items)
	res.OK = true
	res.Summary = fmt.Sprintf("친구 %d명 조회 완료", len(items))
	res.Output = string(raw)
	return res
}

func (m *agentJobManager) toolChatListRooms(q AgentJob) AgentToolResult {
	res := AgentToolResult{Name: "chat.list_rooms"}
	type roomItem struct {
		RoomID  string   `json:"room_id"`
		Kind    string   `json:"kind"`
		Name    string   `json:"name"`
		Members []string `json:"members"`
	}
	items := []roomItem{}
	_ = m.app.store.view(func(st *State) error {
		for _, r := range st.Rooms {
			if r.Kind != "direct" && r.Kind != "group" {
				continue
			}
			if _, ok := r.Members[q.OwnerID]; !ok || r.HiddenFor[q.OwnerID] {
				continue
			}
			members := []string{}
			name := r.Name
			for uid := range r.Members {
				if u, ok := st.Users[uid]; ok {
					label := u.Username
					if strings.TrimSpace(u.DisplayName) != "" {
						label = u.DisplayName + "(" + u.Username + ")"
					}
					members = append(members, label)
					if r.Kind == "direct" && uid != q.OwnerID {
						name = label
					}
				}
			}
			sort.Strings(members)
			items = append(items, roomItem{
				RoomID:  r.ID,
				Kind:    r.Kind,
				Name:    name,
				Members: members,
			})
		}
		return nil
	})
	sort.Slice(items, func(i, j int) bool { return items[i].Name < items[j].Name })
	raw, _ := json.Marshal(items)
	res.OK = true
	res.Summary = fmt.Sprintf("참여 중인 대화방 %d개 조회 완료", len(items))
	res.Output = string(raw)
	return res
}

func (m *agentJobManager) toolChatReadMessages(q AgentJob, call AgentToolCall) AgentToolResult {
	res := AgentToolResult{ID: call.ID, Name: call.Name}
	limit := call.Limit
	if limit <= 0 {
		limit = 15
	}
	if limit > 30 {
		limit = 30
	}
	type msgItem struct {
		Sender string `json:"sender"`
		Time   string `json:"time"`
		Text   string `json:"text"`
	}
	var roomName string
	items := []msgItem{}
	err := m.app.store.view(func(st *State) error {
		var targetRoom Room
		found := false
		if r, ok := member(st, strings.TrimSpace(call.Target), q.OwnerID); ok && (r.Kind == "direct" || r.Kind == "group") {
			targetRoom = r
			found = true
		} else if peer, perr := resolveAgentPeerUser(st, q.OwnerID, call.Target); perr == nil {
			key := directKey(q.OwnerID, peer.ID)
			for _, r := range st.Rooms {
				if r.Kind == "direct" && r.DirectKey == key {
					if _, ok := r.Members[q.OwnerID]; ok {
						targetRoom = r
						found = true
						break
					}
				}
			}
		}
		if !found {
			return forbidden()
		}
		roomName = targetRoom.Name
		cleared := roomClearedThrough(targetRoom, q.OwnerID)
		loc := kstLocation()
		for i := len(st.Messages) - 1; i >= 0 && len(items) < limit; i-- {
			msg := st.Messages[i]
			if msg.RoomID != targetRoom.ID || msg.ID <= cleared {
				continue
			}
			if msg.Kind != "text" || strings.TrimSpace(msg.Text) == "" {
				continue
			}
			sender := msg.Username
			if u, ok := st.Users[msg.UserID]; ok && strings.TrimSpace(u.DisplayName) != "" {
				sender = u.DisplayName + "(" + u.Username + ")"
			}
			text := strings.TrimSpace(msg.Text)
			if r := []rune(text); len(r) > 400 {
				text = string(r[:400]) + "…"
			}
			items = append(items, msgItem{
				Sender: sender,
				Time:   time.Unix(msg.Created, 0).In(loc).Format("2006-01-02 15:04"),
				Text:   text,
			})
		}
		return nil
	})
	if err != nil {
		res.OK = false
		res.Summary = "대화방을 찾을 수 없거나 접근 권한이 없습니다."
		return res
	}
	for i, j := 0, len(items)-1; i < j; i, j = i+1, j-1 {
		items[i], items[j] = items[j], items[i]
	}
	raw, _ := json.Marshal(items)
	res.OK = true
	res.Summary = fmt.Sprintf("%s 최근 메시지 %d건 조회 완료", roomName, len(items))
	res.Output = string(raw)
	return res
}

func (m *agentJobManager) toolChatSendMessage(q AgentJob, call AgentToolCall) AgentToolResult {
	res := AgentToolResult{ID: call.ID, Name: call.Name}
	text := strings.TrimSpace(call.Content)
	if !utf8.ValidString(text) || text == "" || len(text) > 4000 {
		res.Summary = "전송할 메시지는 1~4000바이트의 유효한 텍스트여야 합니다."
		return res
	}
	var targetRoomID, targetLabel string
	err := m.app.store.update(func(st *State) error {
		sender, ok := st.Users[q.OwnerID]
		if !ok || sender.Disabled {
			return forbidden()
		}
		target := strings.TrimSpace(call.Target)
		var room Room
		foundRoom := false
		if r, ok := member(st, target, sender.ID); ok && (r.Kind == "direct" || r.Kind == "group") && canPost(st, r) {
			room = r
			foundRoom = true
			targetLabel = r.Name
		} else {
			peer, perr := resolveAgentPeerUser(st, sender.ID, target)
			if perr != nil {
				return perr
			}
			targetLabel = peer.Username
			if strings.TrimSpace(peer.DisplayName) != "" {
				targetLabel = peer.DisplayName + "(" + peer.Username + ")"
			}
			key := directKey(sender.ID, peer.ID)
			for _, v := range st.Rooms {
				if v.Kind == "direct" && v.DirectKey == key && len(v.Members) == 2 {
					if _, ok1 := v.Members[sender.ID]; ok1 {
						if _, ok2 := v.Members[peer.ID]; ok2 {
							room = v
							foundRoom = true
							break
						}
					}
				}
			}
			if !foundRoom {
				if len(st.Rooms) >= 1000 {
					return bad("대화방 수 제한에 도달했습니다.")
				}
				room = Room{
					ID:        randomID(),
					DirectKey: key,
					Name:      "1:1 대화",
					Kind:      "direct",
					OwnerID:   sender.ID,
					Created:   now(),
					Members:   map[string]int64{sender.ID: 0, peer.ID: 0},
				}
				st.Rooms[room.ID] = room
			}
		}
		if room.HiddenFor != nil {
			changed := false
			for uid := range room.Members {
				if room.HiddenFor[uid] {
					delete(room.HiddenFor, uid)
					changed = true
				}
			}
			if changed {
				st.Rooms[room.ID] = room
			}
		}
		if _, e := addMessage(st, Message{
			RoomID:   room.ID,
			UserID:   sender.ID,
			Username: sender.Username,
			Kind:     "text",
			Text:     text,
			ClientID: "agent-" + randomID()[:16],
		}, m.app.cfg.MaxMessages, m.app.cfg.FCM.Enabled); e != nil {
			return e
		}
		targetRoomID = room.ID
		return nil
	})
	if err != nil {
		res.Summary = publicAgentError(err)
		return res
	}
	m.app.changed(targetRoomID)
	res.OK = true
	res.Summary = fmt.Sprintf("%s에게 메시지를 전송했습니다.", targetLabel)
	res.Output = fmt.Sprintf(`{"room_id":%q,"target":%q,"sent":true}`, targetRoomID, targetLabel)
	return res
}

func (m *agentJobManager) toolLocationCheckUser(q AgentJob, call AgentToolCall) AgentToolResult {
	res := AgentToolResult{ID: call.ID, Name: call.Name}
	hours := call.Hours
	if hours <= 0 {
		hours = 1
	}
	if hours > 48 {
		hours = 48
	}
	nowUnix := now()
	fromUnix := nowUnix - int64(hours)*3600
	var targetName string
	points := []LocationHistoryPoint{}
	err := m.app.store.view(func(st *State) error {
		rawTarget := strings.TrimSpace(call.Target)
		var person User
		var ok bool
		if rawTarget == "" || strings.EqualFold(rawTarget, "me") || strings.EqualFold(rawTarget, "self") || rawTarget == "나" || rawTarget == q.OwnerID {
			person, ok = st.Users[q.OwnerID]
			if !ok || person.Disabled {
				return notfound()
			}
		} else {
			var perr error
			person, perr = resolveAgentPeerUser(st, q.OwnerID, rawTarget)
			if perr != nil {
				return perr
			}
		}
		targetName = person.Username
		if strings.TrimSpace(person.DisplayName) != "" {
			targetName = person.DisplayName + "(" + person.Username + ")"
		}
		devices := map[string]bool{}
		for id, d := range st.Devices {
			if d.UserID == person.ID && historyGrantActive(st, d) && d.LocationHistory.Share && grantAllowsRequester(st, d, q.OwnerID, false) {
				devices[id] = true
			}
		}
		if person.ID != q.OwnerID && len(devices) == 0 {
			return apiError{403, targetName + "님이 위치 공유를 허용하지 않았습니다."}
		}
		for _, p := range st.LocationHistory[person.ID] {
			if p.Captured < fromUnix || p.Captured > nowUnix || p.Captured <= nowUnix-historyRetention {
				continue
			}
			d, exists := st.Devices[p.DeviceID]
			if person.ID != q.OwnerID && (!exists || d.UserID != person.ID) {
				continue
			}
			if person.ID != q.OwnerID && (!devices[p.DeviceID] || d.LocationHistory.Revision != p.Revision) {
				continue
			}
			p.Revision = ""
			points = append(points, p)
		}
		return nil
	})
	if err != nil {
		res.Summary = publicAgentError(err)
		return res
	}
	sort.Slice(points, func(i, j int) bool { return points[i].Captured < points[j].Captured })
	if len(points) == 0 {
		res.OK = true
		res.Summary = fmt.Sprintf("%s님의 최근 %d시간 위치 기록이 없습니다.", targetName, hours)
		res.Output = fmt.Sprintf(`{"user":%q,"hours":%d,"count":0}`, targetName, hours)
		return res
	}
	loc := kstLocation()
	last := points[len(points)-1]
	type ptOut struct {
		Time      string  `json:"time"`
		Latitude  float64 `json:"latitude"`
		Longitude float64 `json:"longitude"`
		AccuracyM float64 `json:"accuracy_m"`
	}
	recent := []ptOut{}
	step := 1
	if len(points) > 5 {
		step = len(points) / 5
	}
	for i := 0; i < len(points) && len(recent) < 5; i += step {
		p := points[i]
		recent = append(recent, ptOut{
			Time:      time.Unix(p.Captured, 0).In(loc).Format("2006-01-02 15:04:05 KST"),
			Latitude:  p.Latitude,
			Longitude: p.Longitude,
			AccuracyM: p.Accuracy,
		})
	}
	payload := map[string]any{
		"user":  targetName,
		"hours": hours,
		"count": len(points),
		"latest": map[string]any{
			"time":       time.Unix(last.Captured, 0).In(loc).Format("2006-01-02 15:04:05 KST"),
			"latitude":   last.Latitude,
			"longitude":  last.Longitude,
			"accuracy_m": last.Accuracy,
			"map_url":    fmt.Sprintf("https://maps.google.com/?q=%.6f,%.6f", last.Latitude, last.Longitude),
		},
		"sample_points": recent,
	}
	raw, _ := json.Marshal(payload)
	res.OK = true
	res.Summary = fmt.Sprintf("%s님 최근 %d시간 위치 %d건 확인 완료", targetName, hours, len(points))
	res.Output = string(raw)
	return res
}

func isPublicWebIP(ip net.IP) bool {
	if ip == nil {
		return false
	}
	if v4 := ip.To4(); v4 != nil {
		ip = v4
		if ip[0] == 100 && ip[1] >= 64 && ip[1] <= 127 {
			return false // CGNAT 100.64.0.0/10
		}
		if ip[0] == 0 || ip[0] == 127 {
			return false
		}
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
		return false
	}
	return true
}

func validatePublicWebURL(raw string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u == nil {
		return nil, bad("올바른 URL 형식이 아닙니다.")
	}
	if u.Scheme != "https" && u.Scheme != "http" {
		return nil, bad("http 또는 https 공개 웹 주소만 조회할 수 있습니다.")
	}
	if u.Host == "" || u.User != nil {
		return nil, bad("허용되지 않은 URL 형식입니다.")
	}
	host := strings.ToLower(strings.TrimSpace(u.Hostname()))
	if host == "" || host == "localhost" || strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") {
		return nil, forbidden()
	}
	if ip := net.ParseIP(host); ip != nil && !isPublicWebIP(ip) {
		return nil, forbidden()
	}
	return u, nil
}

func extractReadableWebText(raw []byte) (title, text string) {
	s := string(raw)
	if m := webFetchTitleRe.FindStringSubmatch(s); len(m) >= 2 {
		title = strings.Join(strings.Fields(html.UnescapeString(webFetchTagRe.ReplaceAllString(m[1], " "))), " ")
	}
	cleaned := webFetchScriptStyleRe.ReplaceAllString(s, " ")
	cleaned = webFetchTagRe.ReplaceAllString(cleaned, " ")
	cleaned = html.UnescapeString(cleaned)
	cleaned = strings.Join(strings.Fields(cleaned), " ")
	if r := []rune(cleaned); len(r) > 6000 {
		cleaned = string(r[:6000]) + "…"
	}
	return title, cleaned
}

func (m *agentJobManager) toolWebFetch(ctx context.Context, call AgentToolCall) AgentToolResult {
	res := AgentToolResult{ID: call.ID, Name: call.Name}
	parsed, err := validatePublicWebURL(call.Target)
	if err != nil {
		res.Summary = publicAgentError(err)
		return res
	}
	dialer := &net.Dialer{Timeout: 8 * time.Second}
	transport := &http.Transport{
		DialContext: func(dctx context.Context, network, addr string) (net.Conn, error) {
			host, port, splitErr := net.SplitHostPort(addr)
			if splitErr != nil {
				return nil, splitErr
			}
			ips, lookupErr := net.DefaultResolver.LookupIPAddr(dctx, host)
			if lookupErr != nil || len(ips) == 0 {
				return nil, errors.New("호스트 주소를 확인하지 못했습니다.")
			}
			for _, ipAddr := range ips {
				if !isPublicWebIP(ipAddr.IP) {
					return nil, errors.New("사설/로컬 네트워크 주소에는 접근할 수 없습니다.")
				}
			}
			return dialer.DialContext(dctx, network, net.JoinHostPort(ips[0].IP.String(), port))
		},
	}
	defer transport.CloseIdleConnections()
	client := &http.Client{
		Timeout:   15 * time.Second,
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("리디렉션 횟수가 너무 많습니다.")
			}
			if _, vErr := validatePublicWebURL(req.URL.String()); vErr != nil {
				return vErr
			}
			return nil
		},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, parsed.String(), nil)
	if err != nil {
		res.Summary = "웹 요청을 만들지 못했습니다."
		return res
	}
	req.Header.Set("User-Agent", "OnTechChat-Agent/"+version)
	req.Header.Set("Accept", "text/html,application/json,text/plain;q=0.9,*/*;q=0.5")
	resp, err := client.Do(req)
	if err != nil {
		res.Summary = "웹페이지를 가져오지 못했습니다: " + err.Error()
		return res
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 256<<10))
	if err != nil {
		res.Summary = "웹 응답 본문을 읽지 못했습니다."
		return res
	}
	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	title, text := "", ""
	if strings.Contains(ct, "html") {
		title, text = extractReadableWebText(body)
	} else {
		text = strings.TrimSpace(string(body))
		if r := []rune(text); len(r) > 6000 {
			text = string(r[:6000]) + "…"
		}
	}
	out, _ := json.Marshal(map[string]any{
		"status":     resp.StatusCode,
		"url":        resp.Request.URL.String(),
		"title":      title,
		"fetched_at": time.Now().In(kstLocation()).Format("2006-01-02 15:04:05 KST"),
		"content":    text,
	})
	res.OK = resp.StatusCode >= 200 && resp.StatusCode < 400
	res.Summary = fmt.Sprintf("웹 조회 HTTP %d (%s)", resp.StatusCode, resp.Request.URL.Host)
	res.Output = string(out)
	return res
}

func (m *agentJobManager) toolPCSystemInfo(q AgentJob) AgentToolResult {
	res := AgentToolResult{Name: "pc.system_info"}
	var allowed bool
	var userCount, onlineCount int
	_ = m.app.store.view(func(st *State) error {
		u, ok := st.Users[q.OwnerID]
		if !ok || u.Disabled || (u.Role != roleSuperadmin && u.Role != roleAdmin) {
			return nil
		}
		allowed = true
		for _, peer := range st.Users {
			if !peer.Disabled {
				userCount++
				if m.app.hub.isOnline(peer.ID) {
					onlineCount++
				}
			}
		}
		return nil
	})
	if !allowed {
		res.Summary = "PC 시스템 상태 조회는 관리자 계정만 사용할 수 있습니다."
		return res
	}
	host, _ := os.Hostname()
	metrics := collectPCHostMetrics(m.app.cfg.DataDir)
	_, bridgeAgy := activeCLIBridgeExecutable("antigravity_cli")
	_, bridgeClaude := activeCLIBridgeExecutable("claude_cli")
	out, _ := json.Marshal(map[string]any{
		"hostname":           host,
		"os":                 runtime.GOOS + "/" + runtime.GOARCH,
		"server_version":     version,
		"cpu_cores":          runtime.NumCPU(),
		"goroutines":         runtime.NumGoroutine(),
		"active_users":       userCount,
		"online_users":       onlineCount,
		"https_enabled":      m.app.cfg.AutoHTTPS.Enabled,
		"auto_update_on":     m.app.cfg.AutoUpdate.Enabled,
		"tray_bridge_agy":    bridgeAgy,
		"tray_bridge_claude": bridgeClaude,
		"host_metrics":       metrics,
		"checked_at":         time.Now().In(kstLocation()).Format("2006-01-02 15:04:05 KST"),
	})
	res.OK = true
	res.Summary = fmt.Sprintf("서버 PC(%s) 상태 조회 완료", host)
	res.Output = string(out)
	return res
}
