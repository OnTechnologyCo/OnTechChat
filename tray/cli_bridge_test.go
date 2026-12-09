//go:build windows

package tray

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestCollectTrayAntigravityImages(t *testing.T) {
	var buf bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	img.Set(1, 1, color.RGBA{R: 255, A: 255})
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	pngBytes := buf.Bytes()

	fakeProfile := t.TempDir()
	t.Setenv("USERPROFILE", fakeProfile)
	convID := "8e845e70-c781-47b4-9d6a-31f2afe13fb5"
	brainDir := filepath.Join(fakeProfile, ".gemini", "antigravity-cli", "brain", convID)
	sysDir := filepath.Join(brainDir, ".system_generated")
	if err := os.MkdirAll(sysDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(brainDir, "generated.png"), pngBytes, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(brainDir, "corrupt.png"), []byte("not-a-png"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sysDir, "ignored.png"), pngBytes, 0600); err != nil {
		t.Fatal(err)
	}
	workDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(workDir, "dup.png"), pngBytes, 0600); err != nil {
		t.Fatal(err)
	}
	attachDir := filepath.Join(workDir, "attachments")
	if err := os.MkdirAll(attachDir, 0700); err != nil {
		t.Fatal(err)
	}
	// Uploaded user attachment inside attachments/ must never be collected as a generated image.
	var userBuf bytes.Buffer
	userImg := image.NewRGBA(image.Rect(0, 0, 5, 5))
	userImg.Set(0, 0, color.RGBA{G: 255, A: 255})
	_ = png.Encode(&userBuf, userImg)
	if err := os.WriteFile(filepath.Join(attachDir, "input-1.png"), userBuf.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}

	out := []byte(`{"event":"init","conversation_id":"` + convID + `"}` + "\n")
	images := collectTrayAntigravityImages(out, workDir, nil)
	if len(images) != 1 || images[0].MIME != "image/png" {
		t.Fatalf("expected 1 deduplicated valid png (excluding attachments/), got %+v", images)
	}
}

func TestTrayCLIBridgeRegistersOverSelfSignedLoopbackHTTPS(t *testing.T) {
	gotSecret := ""
	gotCSRF := ""
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/internal/cli-bridge/register" {
			http.NotFound(w, r)
			return
		}
		gotSecret = r.Header.Get("X-OnTech-Bridge-Secret")
		gotCSRF = r.Header.Get("X-OnTech-Request")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true,"warmup_providers":["antigravity_cli"]}`))
	}))
	defer srv.Close()

	client := newLoopbackBridgeClient()
	warmup, err := registerTrayBridgeOnce(context.Background(), client, srv.URL, 55123, "desktop-user", "secret-0123456789abcdef0123456789abcdef", map[string]string{"antigravity_cli": `C:\agy\agy.exe`})
	if err != nil {
		t.Fatalf("registerTrayBridgeOnce over loopback HTTPS failed: %v", err)
	}
	if gotSecret != "secret-0123456789abcdef0123456789abcdef" || gotCSRF != "1" {
		t.Fatalf("missing auth headers: secret=%q csrf=%q", gotSecret, gotCSRF)
	}
	if len(warmup) != 1 || warmup[0] != "antigravity_cli" {
		t.Fatalf("expected warmup_providers=[antigravity_cli], got %+v", warmup)
	}
	// Non-loopback origin must still be rejected.
	if _, err := registerTrayBridgeOnce(context.Background(), client, "https://example.com", 55123, "desktop-user", "secret-0123456789abcdef0123456789abcdef", nil); err == nil {
		t.Fatal("non-loopback origin was accepted")
	}
}

func TestHasLocalCLISessionHistory(t *testing.T) {
	empty := t.TempDir()
	t.Setenv("USERPROFILE", empty)
	if hasLocalCLISessionHistory("antigravity_cli") || hasLocalCLISessionHistory("claude_cli") {
		t.Fatal("empty profile should not report CLI session history")
	}
	brainSession := filepath.Join(empty, ".gemini", "antigravity-cli", "brain", "conv-1")
	if err := os.MkdirAll(brainSession, 0700); err != nil {
		t.Fatal(err)
	}
	if !hasLocalCLISessionHistory("antigravity_cli") {
		t.Fatal("expected antigravity_cli session history to be detected")
	}
	claudeProj := filepath.Join(empty, ".claude", "projects", "demo")
	if err := os.MkdirAll(claudeProj, 0700); err != nil {
		t.Fatal(err)
	}
	if !hasLocalCLISessionHistory("claude_cli") {
		t.Fatal("expected claude_cli session history to be detected")
	}
}

func TestTrayBridgeLiveStatusTransitions(t *testing.T) {
	setTrayBridgeStatus(false, false, "")
	if st := currentTrayBridgeStatus(); st.Configured || st.Connected {
		t.Fatalf("expected unconfigured/disconnected, got %+v", st)
	}
	setTrayBridgeStatus(true, false, "connection refused")
	if st := currentTrayBridgeStatus(); !st.Configured || st.Connected || st.LastError != "connection refused" {
		t.Fatalf("expected configured/disconnected with error, got %+v", st)
	}
	setTrayBridgeStatus(true, true, "")
	if st := currentTrayBridgeStatus(); !st.Configured || !st.Connected || st.LastError != "" {
		t.Fatalf("expected configured/connected, got %+v", st)
	}
}
