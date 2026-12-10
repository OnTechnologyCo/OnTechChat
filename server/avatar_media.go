package server

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"image"
	"image/gif"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

const (
	maxAvatarGIFBytes    = 5 << 20  // 5 MiB animated GIF
	maxAvatarVideoBytes  = 8 << 20  // 8 MiB short MP4/WebM video
	maxAvatarStaticBytes = 10 << 20 // 10 MiB before resize
	maxAvatarGIFFrames   = 600
	maxAvatarGIFDim      = 1280
)

func detectAvatarVideoMIME(raw []byte) (string, bool) {
	if len(raw) >= 12 && string(raw[4:8]) == "ftyp" {
		brand := string(raw[8:12])
		switch brand {
		case "isom", "iso2", "iso3", "iso4", "iso5", "iso6", "avc1", "hvc1", "hev1", "mp41", "mp42", "M4V ", "qt  ", "MSNV", "av01", "dash":
			return "video/mp4", true
		}
	}
	if len(raw) >= 16 && raw[0] == 0x1A && raw[1] == 0x45 && raw[2] == 0xDF && raw[3] == 0xA3 {
		headLen := len(raw)
		if headLen > 128 {
			headLen = 128
		}
		if bytes.Contains(bytes.ToLower(raw[:headLen]), []byte("webm")) {
			return "video/webm", true
		}
	}
	return "", false
}

func validateAvatarMediaUpload(raw []byte) (mime string, staticBase64 string, mediaBytes []byte, err error) {
	if len(raw) == 0 {
		return "", "", nil, bad("업로드할 프로필 파일이 비어 있습니다.")
	}
	if vMIME, ok := detectAvatarVideoMIME(raw); ok {
		if len(raw) > maxAvatarVideoBytes {
			return "", "", nil, bad("프로필 영상은 8MB 이하의 짧은 MP4/WebM 파일을 선택하세요.")
		}
		return vMIME, "", raw, nil
	}
	cfg, format, decodeErr := image.DecodeConfig(bytes.NewReader(raw))
	if decodeErr == nil {
		switch format {
		case "gif":
			if len(raw) > maxAvatarGIFBytes {
				return "", "", nil, bad("움직이는 GIF 프로필은 5MB 이하 파일을 선택하세요.")
			}
			if cfg.Width < 1 || cfg.Height < 1 || cfg.Width > maxAvatarGIFDim || cfg.Height > maxAvatarGIFDim {
				return "", "", nil, bad("GIF 프로필은 가로·세로 1280픽셀 이하를 사용하세요.")
			}
			g, gErr := gif.DecodeAll(bytes.NewReader(raw))
			if gErr != nil || len(g.Image) == 0 || len(g.Image) > maxAvatarGIFFrames {
				return "", "", nil, bad("GIF 파일이 손상되었거나 프레임 수가 너무 많습니다(최대 600프레임).")
			}
			return "image/gif", "", raw, nil
		case "jpeg", "png":
			if len(raw) > maxAvatarStaticBytes {
				return "", "", nil, bad("프로필 이미지는 10MB 이하 파일을 선택하세요.")
			}
			encoded, rErr := resizeAvatarFromBytes(raw)
			if rErr != nil {
				return "", "", nil, rErr
			}
			return "image/jpeg", encoded, nil, nil
		}
	}
	return "", "", nil, bad("지원하는 프로필 형식은 JPEG/PNG/WebP 이미지, 움직이는 GIF(5MB 이하), 짧은 영상 MP4/WebM(8MB 이하)입니다.")
}

func (a *App) avatarMediaPath(fileID string) (string, bool) {
	if !fileIDPattern.MatchString(fileID) {
		return "", false
	}
	return filepath.Join(a.cfg.DataDir, "avatars", fileID), true
}

func (a *App) writeAvatarMediaFile(raw []byte) (fileID, rev string, err error) {
	dir := filepath.Join(a.cfg.DataDir, "avatars")
	if err = os.MkdirAll(dir, 0700); err != nil {
		return "", "", err
	}
	fileID = randomID()
	target, ok := a.avatarMediaPath(fileID)
	if !ok {
		return "", "", bad("프로필 미디어 저장 경로가 올바르지 않습니다.")
	}
	tmp, err := os.CreateTemp(dir, ".avatar-*.tmp")
	if err != nil {
		return "", "", err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err = tmp.Chmod(0600); err != nil {
		tmp.Close()
		return "", "", err
	}
	if _, err = tmp.Write(raw); err != nil {
		tmp.Close()
		return "", "", err
	}
	if err = tmp.Close(); err != nil {
		return "", "", err
	}
	if err = os.Rename(tmpName, target); err != nil {
		return "", "", err
	}
	sum := sha256.Sum256(raw)
	return fileID, hex.EncodeToString(sum[:])[:16], nil
}

func (a *App) removeAvatarMediaFile(fileID string) {
	if p, ok := a.avatarMediaPath(fileID); ok {
		_ = os.Remove(p)
	}
}

func (a *App) serveAvatarMedia(w http.ResponseWriter, r *http.Request, mediaID, mime, imgB64 string) {
	if mediaID != "" {
		path, ok := a.avatarMediaPath(mediaID)
		if !ok {
			fail(w, notfound())
			return
		}
		f, err := os.Open(path)
		if err != nil {
			fail(w, notfound())
			return
		}
		defer f.Close()
		info, err := f.Stat()
		if err != nil || !info.Mode().IsRegular() {
			fail(w, notfound())
			return
		}
		ct := strings.TrimSpace(mime)
		if ct != "image/gif" && ct != "video/mp4" && ct != "video/webm" {
			ct = "application/octet-stream"
		}
		w.Header().Set("Content-Type", ct)
		w.Header().Set("Content-Disposition", "inline")
		http.ServeContent(w, r, mediaID, info.ModTime(), f)
		return
	}
	if imgB64 == "" {
		fail(w, notfound())
		return
	}
	data, err := base64.StdEncoding.DecodeString(imgB64)
	if err != nil {
		fail(w, err)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Content-Disposition", "inline")
	w.WriteHeader(200)
	_, _ = w.Write(data)
}

func readMultipartAvatarFile(w http.ResponseWriter, r *http.Request) ([]byte, error) {
	const bodyLimit = maxAvatarStaticBytes + (256 << 10)
	r.Body = http.MaxBytesReader(w, r.Body, bodyLimit)
	if err := r.ParseMultipartForm(bodyLimit); err != nil {
		return nil, bad("프로필 파일이 너무 크거나 요청 형식이 올바르지 않습니다.")
	}
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}
	file, _, err := r.FormFile("file")
	if err != nil {
		return nil, bad("업로드할 프로필 파일을 선택하세요.")
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, maxAvatarStaticBytes+1))
	if err != nil {
		return nil, bad("프로필 파일을 읽지 못했습니다.")
	}
	if len(raw) > maxAvatarStaticBytes {
		return nil, bad("프로필 파일은 10MB 이하를 선택하세요.")
	}
	return raw, nil
}

func (a *App) uploadProfileAvatar(w http.ResponseWriter, r *http.Request, u User) {
	raw, err := readMultipartAvatarFile(w, r)
	if err != nil {
		fail(w, err)
		return
	}
	mime, staticB64, mediaBytes, err := validateAvatarMediaUpload(raw)
	if err != nil {
		fail(w, err)
		return
	}
	newMediaID, newRev := "", ""
	if len(mediaBytes) > 0 {
		newMediaID, newRev, err = a.writeAvatarMediaFile(mediaBytes)
		if err != nil {
			fail(w, err)
			return
		}
	} else {
		newRev = digest(staticB64)[:16]
	}
	oldMediaID := ""
	var result User
	err = a.store.update(func(st *State) error {
		v, ok := st.Users[u.ID]
		if !ok || v.Disabled {
			return forbidden()
		}
		oldMediaID = v.AvatarMediaID
		v.AvatarImage = staticB64
		v.AvatarMediaID = newMediaID
		v.AvatarMIME = mime
		v.AvatarRevision = newRev
		st.Users[u.ID] = v
		result = v
		return nil
	})
	if err != nil {
		if newMediaID != "" {
			a.removeAvatarMediaFile(newMediaID)
		}
		fail(w, err)
		return
	}
	if oldMediaID != "" && oldMediaID != newMediaID {
		a.removeAvatarMediaFile(oldMediaID)
	}
	a.directoryChanged()
	respond(w, 200, a.profileWithPresence(result))
}

func (a *App) uploadAIProfileAvatar(w http.ResponseWriter, r *http.Request, u User) {
	raw, err := readMultipartAvatarFile(w, r)
	if err != nil {
		fail(w, err)
		return
	}
	mime, staticB64, mediaBytes, err := validateAvatarMediaUpload(raw)
	if err != nil {
		fail(w, err)
		return
	}
	newMediaID, newRev := "", ""
	if len(mediaBytes) > 0 {
		newMediaID, newRev, err = a.writeAvatarMediaFile(mediaBytes)
		if err != nil {
			fail(w, err)
			return
		}
	} else {
		newRev = digest(staticB64)[:16]
	}
	oldMediaID := ""
	var savedName, savedStatus string
	var autoAllowed bool
	ts := now()
	err = a.store.update(func(st *State) error {
		v, ok := st.Users[u.ID]
		if !ok || v.Disabled {
			return forbidden()
		}
		profile, pok := st.AIProfiles[defaultAIProfileID]
		if !pok {
			ensureDefaultAIProfile(st)
			profile = st.AIProfiles[defaultAIProfileID]
		}
		oldMediaID = profile.AvatarMediaID
		profile.AvatarImage = staticB64
		profile.AvatarMediaID = newMediaID
		profile.AvatarMIME = mime
		profile.AvatarRevision = newRev
		profile.AvatarUpdatedAt = ts
		st.AIProfiles[defaultAIProfileID] = profile
		savedName = effectiveAIName(st)
		savedStatus = profile.StatusMessage
		autoAllowed = !profile.AutonomousAvatarOff
		return nil
	})
	if err != nil {
		if newMediaID != "" {
			a.removeAvatarMediaFile(newMediaID)
		}
		fail(w, err)
		return
	}
	if oldMediaID != "" && oldMediaID != newMediaID {
		a.removeAvatarMediaFile(oldMediaID)
	}
	a.directoryChanged()
	respond(w, 200, map[string]any{
		"ok":                        true,
		"name":                      savedName,
		"avatar_revision":           newRev,
		"avatar_mime":               mime,
		"status_message":            savedStatus,
		"autonomous_avatar_allowed": autoAllowed,
	})
}
