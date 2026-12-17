package service

import (
	"bytes"
	"context"
	"encoding/base64"
	"mime"
	"path"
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

func (e *EditorService) ReadRemotePreview(sessionID, remotePath string) (model.PreviewResult, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	name := path.Base(remotePath)
	ext := path.Ext(name)
	mimeType := mime.TypeByExtension(ext)
	imgMime, isImg := isImageExt(ext)
	if isImg {
		mimeType = imgMime
	}
	if mimeType == "" {
		mimeType = "text/plain"
	}

	limit := maxTextPreviewBytes
	if isImg {
		limit = maxImagePreviewBytes
	}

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
	if int64(len(data)) > limit {
		return model.PreviewResult{
			Kind:     "too_large",
			FileName: name,
			MimeType: mimeType,
			Size:     int64(len(data)),
		}, nil
	}

	if isImg {
		return model.PreviewResult{
			Kind:     "image",
			FileName: name,
			MimeType: mimeType,
			Size:     int64(len(data)),
			ModTime:  modTime,
			Content:  "data:" + mimeType + ";base64," + base64.StdEncoding.EncodeToString(data),
		}, nil
	}

	if bytes.IndexByte(data, 0) >= 0 || !utf8.Valid(data) {
		return model.PreviewResult{
			Kind:     "binary",
			FileName: name,
			MimeType: mimeType,
			Size:     int64(len(data)),
			ModTime:  modTime,
		}, nil
	}

	return model.PreviewResult{
		Kind:     "text",
		FileName: name,
		MimeType: mimeType,
		Size:     int64(len(data)),
		ModTime:  modTime,
		Content:  string(data),
	}, nil
}

func (e *EditorService) SaveRemoteText(sessionID, remotePath, content string, expectedModTime time.Time, force bool) error {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if !force && !expectedModTime.IsZero() {
		if st, err := e.app.Sessions.Stat(ctx, sessionID, remotePath); err == nil && !st.ModTime.IsZero() {
			if st.ModTime.After(expectedModTime) {
				return model.NewAppError("REMOTE_FILE_CHANGED", st.ModTime.Format(time.RFC3339))
			}
		}
	}
	return e.app.Sessions.WriteBytes(ctx, sessionID, remotePath, []byte(content))
}

func (e *EditorService) OpenWithExternalEditor(sessionID, remotePath, appPath string) (string, error) {
	if appPath == "" {
		if cfg, err := e.app.Settings.Load(); err == nil {
			appPath = cfg.ExternalEditorPath
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return e.app.Editor.OpenExternal(ctx, sessionID, remotePath, appPath)
}

func (e *EditorService) UploadEditedTempFile(editID string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return e.app.Editor.UploadEdit(ctx, editID)
}

func (e *EditorService) DiscardTempEdit(editID string) {
	e.app.Editor.DiscardEdit(editID)
}
