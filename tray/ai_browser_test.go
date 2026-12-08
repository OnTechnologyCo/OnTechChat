//go:build windows

package tray

import (
	"bufio"
	"context"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"io"
	"net"
	"strings"
	"testing"
	"time"
)

func TestValidateAIBrowserURL(t *testing.T) {
	if got, err := validateAIBrowserURL("https://example.com/path?a=1"); err != nil || got != "https://example.com/path?a=1" {
		t.Fatalf("valid https rejected: %q %v", got, err)
	}
	if _, err := validateAIBrowserURL("http://192.168.0.10:8080/login"); err != nil {
		t.Fatalf("valid http rejected: %v", err)
	}
	for _, badURL := range []string{"", "file:///C:/Windows/win.ini", "javascript:alert(1)", "chrome://settings", "data:text/html,hi", "ftp://example.com"} {
		if _, err := validateAIBrowserURL(badURL); err == nil {
			t.Fatalf("expected error for unsafe URL %q", badURL)
		}
	}
}

func TestAIBrowserProfileDirAndDiscovery(t *testing.T) {
	dir, err := aiBrowserProfileDir()
	if err != nil || !strings.HasSuffix(strings.ToLower(dir), `ontechchat\ai-browser-profile`) {
		t.Fatalf("unexpected profile dir: %q err=%v", dir, err)
	}
	exe, name := findAIBrowserExecutable()
	if exe != "" && name == "" {
		t.Fatalf("found exe %q without browser name", exe)
	}
}

func TestCDPWebSocketRoundTripAndRejectNonLoopback(t *testing.T) {
	if _, err := dialCDP(context.Background(), "ws://example.com:19222/devtools/page/1"); err == nil {
		t.Fatal("expected non-loopback CDP WebSocket to be rejected")
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	largeVal := strings.Repeat("A", 70000)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		br := bufio.NewReader(conn)
		wsKey := ""
		for {
			line, err := br.ReadString('\n')
			if err != nil {
				return
			}
			line = strings.TrimSpace(line)
			if line == "" {
				break
			}
			if k, v, ok := strings.Cut(line, ":"); ok && strings.EqualFold(strings.TrimSpace(k), "Sec-WebSocket-Key") {
				wsKey = strings.TrimSpace(v)
			}
		}
		sum := sha1.Sum([]byte(wsKey + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
		accept := base64.StdEncoding.EncodeToString(sum[:])
		_, _ = conn.Write([]byte("HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: " + accept + "\r\n\r\n"))

		// Read one masked client frame
		var hdr [2]byte
		if _, err := io.ReadFull(br, hdr[:]); err != nil {
			return
		}
		plen := int(hdr[1] & 0x7f)
		if plen == 126 {
			var ext [2]byte
			_, _ = io.ReadFull(br, ext[:])
			plen = int(binary.BigEndian.Uint16(ext[:]))
		}
		var mask [4]byte
		_, _ = io.ReadFull(br, mask[:])
		payload := make([]byte, plen)
		_, _ = io.ReadFull(br, payload)
		for i := range payload {
			payload[i] ^= mask[i%4]
		}
		var req struct {
			ID int `json:"id"`
		}
		_ = json.Unmarshal(payload, &req)
		resp, _ := json.Marshal(map[string]any{
			"id":     req.ID,
			"result": map[string]any{"data": largeVal},
		})
		// Write unmasked 64-bit length server frame (> 65535 bytes)
		var out []byte
		out = append(out, 0x81, 127)
		var b [8]byte
		binary.BigEndian.PutUint64(b[:], uint64(len(resp)))
		out = append(out, b[:]...)
		out = append(out, resp...)
		_, _ = conn.Write(out)
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ws, err := dialCDP(ctx, "ws://"+ln.Addr().String()+"/devtools/page/test")
	if err != nil {
		t.Fatalf("dialCDP failed: %v", err)
	}
	defer ws.Close()
	raw, err := ws.Call(ctx, "Page.captureScreenshot", map[string]any{"format": "png"})
	if err != nil {
		t.Fatalf("CDP Call failed: %v", err)
	}
	var got struct {
		Data string `json:"data"`
	}
	if err := json.Unmarshal(raw, &got); err != nil || len(got.Data) != len(largeVal) {
		t.Fatalf("unexpected large CDP payload: len=%d err=%v", len(got.Data), err)
	}
}
