package service

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"mime"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"ftpgo/internal/model"
)

const (
	maxTextPreviewBytes  int64 = 2 * 1024 * 1024  // 2 MB
	maxImagePreviewBytes int64 = 10 * 1024 * 1024 // 10 MB
)

type EditorService struct {
	app *AppContainer
}

func NewEditorService(app *AppContainer) *EditorService {
	return &EditorService{app: app}
}

func isImageExt(ext string) (string, bool) {
	switch strings.ToLower(ext) {
	case ".png":
		return "image/png", true
	case ".jpg", ".jpeg":
		return "image/jpeg", true
	case ".gif":
		return "image/gif", true
	case ".webp":
		return "image/webp", true
	case ".svg":
		return "image/svg+xml", true
	case ".ico":
		return "image/x-icon", true
	default:
		return "", false
	}
}

func classifyPreviewMeta(name string) (mimeType string, isImg bool, limit int64) {
	ext := path.Ext(name)
	mimeType = mime.TypeByExtension(ext)
	if imgMime, ok := isImageExt(ext); ok {
		mimeType = imgMime
		isImg = true
	}
	if mimeType == "" {
		mimeType = "text/plain"
	}
	limit = maxTextPreviewBytes
	if isImg {
		limit = maxImagePreviewBytes
	}
	return mimeType, isImg, limit
}

func buildPreviewResult(name, mimeType string, isImg bool, limit int64, data []byte, modTime time.Time) model.PreviewResult {
	if int64(len(data)) > limit {
		return model.PreviewResult{
			Kind:     "too_large",
			FileName: name,
			MimeType: mimeType,
			Size:     int64(len(data)),
			ModTime:  modTime,
		}
	}

	if isImg {
		return model.PreviewResult{
			Kind:     "image",
			FileName: name,
			MimeType: mimeType,
			Size:     int64(len(data)),
			ModTime:  modTime,
			Content:  "data:" + mimeType + ";base64," + base64.StdEncoding.EncodeToString(data),
		}
	}

	if bytes.IndexByte(data, 0) >= 0 || !utf8.Valid(data) {
		return model.PreviewResult{
			Kind:     "binary",
			FileName: name,
			MimeType: mimeType,
			Size:     int64(len(data)),
			ModTime:  modTime,
		}
	}

	return model.PreviewResult{
		Kind:     "text",
		FileName: name,
		MimeType: mimeType,
		Size:     int64(len(data)),
		ModTime:  modTime,
		Content:  string(data),
	}
}

func (e *EditorService) ReadRemotePreview(sessionID, remotePath string) (model.PreviewResult, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	name := path.Base(remotePath)
	mimeType, isImg, limit := classifyPreviewMeta(name)

	var modTime time.Time
	if st, err := e.app.Sessions.Stat(ctx, sessionID, remotePath); err == nil {
		modTime = st.ModTime
		if st.Size > limit {
			return model.PreviewResult{
				Kind:     "too_large",
				FileName: name,
				MimeType: mimeType,
				Size:     st.Size,
				ModTime:  modTime,
			}, nil
		}
	}

	data, err := e.app.Sessions.ReadBytes(ctx, sessionID, remotePath, limit)
	if err != nil {
		return model.PreviewResult{}, err
	}
	return buildPreviewResult(name, mimeType, isImg, limit, data, modTime), nil
}

func (e *EditorService) SaveRemoteText(sessionID, remotePath, content string, expectedModTime time.Time, force bool) (model.SaveTextResult, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if !force && !expectedModTime.IsZero() {
		if st, err := e.app.Sessions.Stat(ctx, sessionID, remotePath); err == nil && !st.ModTime.IsZero() {
			if st.ModTime.After(expectedModTime) {
				return model.SaveTextResult{}, model.NewAppError("REMOTE_FILE_CHANGED", st.ModTime.Format(time.RFC3339))
			}
		}
	}
	payload := []byte(content)
	if err := e.app.Sessions.WriteBytes(ctx, sessionID, remotePath, payload); err != nil {
		return model.SaveTextResult{}, err
	}
	modTime := time.Now()
	if st, err := e.app.Sessions.Stat(ctx, sessionID, remotePath); err == nil && !st.ModTime.IsZero() {
		modTime = st.ModTime
	}
	return model.SaveTextResult{
		Size:    int64(len(payload)),
		ModTime: modTime,
	}, nil
}

func (e *EditorService) ReadLocalPreview(localPath string) (model.PreviewResult, error) {
	p := filepath.Clean(localPath)
	st, err := os.Stat(p)
	if err != nil {
		return model.PreviewResult{}, err
	}
	if st.IsDir() {
		return model.PreviewResult{}, fmt.Errorf("cannot preview directory: %s", p)
	}

	name := filepath.Base(p)
	mimeType, isImg, limit := classifyPreviewMeta(name)
	modTime := st.ModTime()
	if st.Size() > limit {
		return model.PreviewResult{
			Kind:     "too_large",
			FileName: name,
			MimeType: mimeType,
			Size:     st.Size(),
			ModTime:  modTime,
		}, nil
	}

	data, err := os.ReadFile(p)
	if err != nil {
		return model.PreviewResult{}, err
	}
	return buildPreviewResult(name, mimeType, isImg, limit, data, modTime), nil
}

func (e *EditorService) SaveLocalText(localPath, content string, expectedModTime time.Time, force bool) (model.SaveTextResult, error) {
	p := filepath.Clean(localPath)
	perm := os.FileMode(0o644)
	if st, err := os.Stat(p); err == nil {
		if st.IsDir() {
			return model.SaveTextResult{}, fmt.Errorf("cannot save over directory: %s", p)
		}
		perm = st.Mode().Perm()
		if !force && !expectedModTime.IsZero() && st.ModTime().After(expectedModTime) {
			return model.SaveTextResult{}, model.NewAppError("LOCAL_FILE_CHANGED", st.ModTime().Format(time.RFC3339))
		}
	} else if !os.IsNotExist(err) {
		return model.SaveTextResult{}, err
	}

	payload := []byte(content)
	if err := os.WriteFile(p, payload, perm); err != nil {
		return model.SaveTextResult{}, err
	}

	modTime := time.Now()
	if st, err := os.Stat(p); err == nil {
		modTime = st.ModTime()
	}
	return model.SaveTextResult{
		Size:    int64(len(payload)),
		ModTime: modTime,
	}, nil
}
