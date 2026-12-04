//go:build windows

package tray

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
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

	out := []byte(`{"event":"init","conversation_id":"` + convID + `"}` + "\n")
	images := collectTrayAntigravityImages(out, workDir)
	if len(images) != 1 || images[0].MIME != "image/png" {
		t.Fatalf("expected 1 deduplicated valid png, got %+v", images)
	}
}
