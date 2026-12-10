package server

import (
	"bytes"
	"image"
	"image/color"
	"image/gif"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func makeAnimatedTestGIF(t *testing.T) []byte {
	t.Helper()
	pal := color.Palette{color.RGBA{255, 0, 0, 255}, color.RGBA{0, 0, 255, 255}}
	f1 := image.NewPaletted(image.Rect(0, 0, 8, 8), pal)
	f2 := image.NewPaletted(image.Rect(0, 0, 8, 8), pal)
	for y := 0; y < 8; y++ {
		for x := 0; x < 8; x++ {
			f1.SetColorIndex(x, y, 0)
			f2.SetColorIndex(x, y, 1)
		}
	}
	var buf bytes.Buffer
	err := gif.EncodeAll(&buf, &gif.GIF{
		Image: []*image.Paletted{f1, f2},
		Delay: []int{10, 10},
	})
	if err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func makeMinimalTestMP4() []byte {
	// Valid ISO BMFF ftyp box (isom) + minimal free box
	return []byte{
		0x00, 0x00, 0x00, 0x18, 'f', 't', 'y', 'p',
		'i', 's', 'o', 'm', 0x00, 0x00, 0x02, 0x00,
		'i', 's', 'o', 'm', 'm', 'p', '4', '2',
		0x00, 0x00, 0x00, 0x08, 'f', 'r', 'e', 'e',
	}
}

func makeMinimalTestWebM() []byte {
	return append([]byte{0x1A, 0x45, 0xDF, 0xA3, 0x9F, 0x42, 0x82, 0x84}, []byte("webm\x00\x00\x00\x00")...)
}

func uploadAvatarMultipart(t *testing.T, s *httptest.Server, token, path, filename string, content []byte) (int, []byte) {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	part, err := mw.CreateFormFile("file", filename)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(content); err != nil {
		t.Fatal(err)
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest("POST", s.URL+path, &body)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("X-OnTech-Request", "1")
	req.AddCookie(&http.Cookie{Name: "ontech_session", Value: token})
	resp, err := s.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	out, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, out
}

func TestUserAndAIAnimatedGIFAndVideoAvatars(t *testing.T) {
	a, s, admin, bob, _ := testApp(t)
	at := loginTest(t, s, admin.Username)
	bt := loginTest(t, s, bob.Username)
	animGIF := makeAnimatedTestGIF(t)
	mp4Bytes := makeMinimalTestMP4()
	webmBytes := makeMinimalTestWebM()
	aliceID := admin.ID

	// 1. User uploads animated GIF -> preserves multi-frame GIF and serves image/gif
	code, b := uploadAvatarMultipart(t, s, at, "/api/profile/avatar", "dance.gif", animGIF)
	expectStatus(t, code, 200, b)
	prof := decodeMap(t, b)
	revGIF, _ := prof["avatar_revision"].(string)
	if len(revGIF) != 16 {
		t.Fatalf("expected 16-char avatar_revision, got %q", revGIF)
	}
	req, _ := http.NewRequest("GET", s.URL+"/api/users/"+aliceID+"/avatar?v="+revGIF, nil)
	req.AddCookie(&http.Cookie{Name: "ontech_session", Value: bt})
	resp, err := s.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	servedGIF, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "image/gif" {
		t.Fatalf("expected 200 image/gif, got %d %q", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	decodedGIF, err := gif.DecodeAll(bytes.NewReader(servedGIF))
	if err != nil || len(decodedGIF.Image) != 2 {
		t.Fatalf("animated GIF frames not preserved: frames=%d err=%v", len(decodedGIF.Image), err)
	}

	var firstMediaID string
	_ = a.store.view(func(st *State) error {
		firstMediaID = st.Users[aliceID].AvatarMediaID
		return nil
	})
	if firstMediaID == "" {
		t.Fatal("expected AvatarMediaID to be stored on user")
	}

	// 2. User replaces avatar with short MP4 -> old disk file cleaned up & Range requests work
	code, b = uploadAvatarMultipart(t, s, at, "/api/profile/avatar", "clip.mp4", mp4Bytes)
	expectStatus(t, code, 200, b)
	if _, err := os.Stat(filepath.Join(a.cfg.DataDir, "avatars", firstMediaID)); !os.IsNotExist(err) {
		t.Fatal("previous avatar disk file was not removed on replacement")
	}
	req, _ = http.NewRequest("GET", s.URL+"/api/users/"+aliceID+"/avatar", nil)
	req.Header.Set("Range", "bytes=0-7")
	req.AddCookie(&http.Cookie{Name: "ontech_session", Value: bt})
	resp, err = s.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	part, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 206 || resp.Header.Get("Content-Type") != "video/mp4" || len(part) != 8 {
		t.Fatalf("expected 206 video/mp4 (8 bytes), got %d %q len=%d", resp.StatusCode, resp.Header.Get("Content-Type"), len(part))
	}

	// 3. Clearing user profile avatar via PATCH deletes disk file and returns 404
	var mp4MediaID string
	_ = a.store.view(func(st *State) error {
		mp4MediaID = st.Users[aliceID].AvatarMediaID
		return nil
	})
	code, b, _ = request(t, s, at, "PATCH", "/api/profile", map[string]any{
		"display_name": "admin", "status_message": "", "avatar_color": "blue", "avatar_image": "",
	})
	expectStatus(t, code, 200, b)
	if _, err := os.Stat(filepath.Join(a.cfg.DataDir, "avatars", mp4MediaID)); !os.IsNotExist(err) {
		t.Fatal("avatar disk file was not removed on clear")
	}
	code, _, _ = request(t, s, bt, "GET", "/api/users/"+aliceID+"/avatar", nil)
	if code != 404 {
		t.Fatalf("expected 404 after clearing avatar, got %d", code)
	}

	// 4. AI profile uploads WebM video -> shared across users and serves video/webm
	code, b = uploadAvatarMultipart(t, s, at, "/api/ai/profile/avatar", "ai-loop.webm", webmBytes)
	expectStatus(t, code, 200, b)
	aiRes := decodeMap(t, b)
	if aiRes["avatar_mime"] != "video/webm" || len(aiRes["avatar_revision"].(string)) != 16 {
		t.Fatalf("unexpected AI avatar response: %v", aiRes)
	}
	req, _ = http.NewRequest("GET", s.URL+"/api/ai/avatar", nil)
	req.AddCookie(&http.Cookie{Name: "ontech_session", Value: bt})
	resp, err = s.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	servedWebM, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "video/webm" || !bytes.Equal(servedWebM, webmBytes) {
		t.Fatalf("expected shared AI video/webm, got %d %q len=%d", resp.StatusCode, resp.Header.Get("Content-Type"), len(servedWebM))
	}

	// 5. Spoofed HTML/script disguised as .mp4 must be rejected with 400
	code, b = uploadAvatarMultipart(t, s, at, "/api/profile/avatar", "evil.mp4", []byte("<html><script>alert(1)</script></html>"))
	if code != 400 || !strings.Contains(string(b), "지원하는 프로필 형식") {
		t.Fatalf("expected 400 for spoofed avatar file, got %d %s", code, string(b))
	}
}
