package protocol

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"path"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"ftpgo/internal/model"

	"github.com/google/uuid"
	"github.com/icholy/digest"
)

const (
	// webdavMaxMultistatusBytes bounds a single PROPFIND response so a hostile or
	// misconfigured server cannot exhaust memory.
	webdavMaxMultistatusBytes = 32 << 20
	// webdavMaxMultistatusMembers bounds parsed <response> members.
	webdavMaxMultistatusMembers = 200000
	// webdavMaxRedirects bounds safe redirect following.
	webdavMaxRedirects = 5
	// webdavDialTimeout is shared with the other protocol adapters.
	webdavDialTimeout = 15 * time.Second
)

const webdavPropfindBody = `<?xml version="1.0" encoding="utf-8"?>
<d:propfind xmlns:d="DAV:"><d:prop>` +
	`<d:resourcetype/><d:getcontentlength/><d:getlastmodified/>` +
	`</d:prop></d:propfind>`

// WebDAVClient implements the unified protocol.Client contract on top of plain
// HTTP verbs (PROPFIND/GET/PUT/MKCOL/DELETE/MOVE) using net/http + encoding/xml.
type WebDAVClient struct {
	opts DialOptions

	mu         sync.Mutex
	base       *url.URL
	basePath   string
	httpClient *http.Client
	knownDirs  map[string]struct{}

	authMu     sync.Mutex
	authHost   string
	authValue  string
	authChal   *digest.Challenge
	authNonces int
}

// NewWebDAVClient builds a WebDAV adapter for the given dial options.
func NewWebDAVClient(opts DialOptions) *WebDAVClient {
	return &WebDAVClient{opts: opts, knownDirs: map[string]struct{}{}}
}

func (c *WebDAVClient) log(level model.LogLevel, msg string) {
	if c.opts.LogHook == nil {
		return
	}
	c.opts.LogHook(model.LogEntry{
		ID:        uuid.NewString(),
		SessionID: c.opts.SessionID,
		Timestamp: time.Now(),
		Level:     level,
		Protocol:  string(model.ProtocolWebDAV),
		Message:   redactWebDAVMessage(msg),
	})
}

// redactWebDAVMessage removes anything that could carry credentials from a log
// line. WebDAV log entries never contain request bodies or auth headers.
func redactWebDAVMessage(msg string) string {
	lower := strings.ToLower(msg)
	if idx := strings.Index(lower, "authorization:"); idx >= 0 {
		return msg[:idx] + "Authorization: ******"
	}
	return msg
}

// Capabilities describes WebDAV guarantees: no POSIX permission bits, Range
// downloads confirmed by 206, no reliable resumable upload, and MOVE rename.
func (c *WebDAVClient) Capabilities() model.Capabilities {
	return model.Capabilities{
		Chmod:          false,
		DownloadResume: true,
		UploadResume:   false,
		AtomicRename:   true,
	}
}

// normalizeWebDAVURL validates and canonicalises the configured base URL.
func normalizeWebDAVURL(raw string) (*url.URL, error) {
	u, err := model.NormalizeWebDAVURL(raw)
	if err != nil {
		if errors.Is(err, model.WebDAVURLRequiredError()) {
			return nil, model.NewAppError("WEBDAV_URL_REQUIRED", "webdav url is empty")
		}
		return nil, model.NewClassifiedError("WEBDAV_URL_INVALID", err.Error(), model.ErrProtocol)
	}
	return u, nil
}

// remotePath converts a client-facing path ("/docs/a.txt") into an absolute
// remote path relative to the WebDAV root, clamping traversal attempts.
func cleanWebDAVPath(remotePath string) string {
	cleaned := path.Clean("/" + strings.TrimSpace(remotePath))
	if cleaned == "." || cleaned == "" {
		return "/"
	}
	return cleaned
}

// withinRootPath reports whether an absolute, cleaned URL path stays inside the
// configured WebDAV root.
func withinRootPath(p, basePath string) bool {
	return strings.HasPrefix(p+"/", basePath)
}

// rootPath returns the configured root prefix ("/dav/").
func (c *WebDAVClient) rootPath() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.basePath
}

// withinRoot reports whether an absolute URL path stays inside the WebDAV root.
func (c *WebDAVClient) withinRoot(p string) bool {
	return withinRootPath(p, c.rootPath())
}

// resolve maps a remote path to an absolute URL inside the configured root.
func (c *WebDAVClient) resolve(remotePath string) (*url.URL, error) {
	return c.resolveWithTrailingSlash(remotePath, false)
}

// resolveWithTrailingSlash maps a remote path to an absolute URL inside the
// configured root, optionally ensuring a trailing slash for collection requests.
func (c *WebDAVClient) resolveWithTrailingSlash(remotePath string, trailingSlash bool) (*url.URL, error) {
	c.mu.Lock()
	base := c.base
	basePath := c.basePath
	c.mu.Unlock()
	if base == nil {
		return nil, model.NewAppError("NOT_CONNECTED", "webdav client not connected")
	}

	cleaned := cleanWebDAVPath(remotePath)
	rel := strings.TrimPrefix(cleaned, "/")

	u := *base
	if rel == "" {
		u.Path = basePath
	} else {
		u.Path = basePath + rel
	}
	if trailingSlash && !strings.HasSuffix(u.Path, "/") {
		u.Path += "/"
	}
	u.RawPath = ""
	if !withinRootPath(u.Path, basePath) {
		return nil, model.NewClassifiedError("WEBDAV_PATH_OUT_OF_ROOT", "remote path escapes the WebDAV root", model.ErrProtocol)
	}
	return &u, nil
}

// remotePathForURL maps a server-supplied href back into a client path, rejecting
// anything outside the configured root.
func (c *WebDAVClient) remotePathForURL(u *url.URL) (string, bool) {
	return remotePathForURLWithBase(u, c.rootPath())
}

func remotePathForURLWithBase(u *url.URL, basePath string) (string, bool) {
	p := u.Path
	if p == "" {
		return "", false
	}
	// Normalise away duplicate slashes without allowing traversal.
	p = path.Clean("/" + strings.TrimPrefix(p, "/"))
	if !withinRootPath(p, basePath) {
		return "", false
	}
	if p+"/" == basePath {
		return "/", true
	}
	rel := strings.TrimPrefix(p, strings.TrimSuffix(basePath, "/"))
	return cleanWebDAVPath(rel), true
}

func (c *WebDAVClient) knownDir(p string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	_, ok := c.knownDirs[p]
	return ok
}

func (c *WebDAVClient) markDir(p string) {
	clean := cleanWebDAVPath(p)
	c.mu.Lock()
	if len(c.knownDirs) > 4096 {
		c.knownDirs = map[string]struct{}{}
	}
	c.knownDirs[clean] = struct{}{}
	c.mu.Unlock()
}

func (c *WebDAVClient) forgetDirPrefix(p string) {
	clean := cleanWebDAVPath(p)
	prefix := strings.TrimSuffix(clean, "/") + "/"
	c.mu.Lock()
	for k := range c.knownDirs {
		if k == clean || strings.HasPrefix(k, prefix) {
			delete(c.knownDirs, k)
		}
	}
	c.mu.Unlock()
}

// Connect validates the base URL, TLS policy, and the WebDAV capability of the
// remote endpoint with a single read-only PROPFIND Depth: 0 probe.
func (c *WebDAVClient) Connect(ctx context.Context) error {
	base, err := normalizeWebDAVURL(c.opts.Site.WebDAVURL)
	if err != nil {
		return err
	}
	username := strings.TrimSpace(c.opts.Site.Username)
	if base.Scheme == "http" && (username != "" || c.opts.Secrets.Password != "") {
		// Credentials are never sent over cleartext HTTP; anonymous HTTP stays usable.
		return model.NewClassifiedError(
			"WEBDAV_CREDENTIALS_REQUIRE_HTTPS",
			"WebDAV credentials require https://; http:// only supports anonymous access",
			model.ErrProtocol,
		)
	}

	tlsCfg := &tls.Config{
		ServerName:         base.Hostname(),
		InsecureSkipVerify: c.opts.Site.AllowInsecureTLS, //nolint:gosec // controlled by explicit user site toggle
	}
	transport := &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           (&net.Dialer{Timeout: webdavDialTimeout, KeepAlive: 30 * time.Second}).DialContext,
		ForceAttemptHTTP2:     true,
		TLSClientConfig:       tlsCfg,
		TLSHandshakeTimeout:   webdavDialTimeout,
		ResponseHeaderTimeout: 60 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
		IdleConnTimeout:       90 * time.Second,
		MaxIdleConns:          16,
		MaxIdleConnsPerHost:   8,
	}

	c.mu.Lock()
	c.base = base
	c.basePath = base.Path
	if !strings.HasSuffix(c.basePath, "/") {
		c.basePath += "/"
	}
	c.knownDirs = map[string]struct{}{"/": {}}
	c.httpClient = &http.Client{
		Transport:     transport,
		CheckRedirect: c.checkRedirect,
	}
	c.mu.Unlock()

	c.authMu.Lock()
	c.authHost = strings.ToLower(base.Host)
	c.authValue = ""
	c.authChal = nil
	c.authNonces = 0
	c.authMu.Unlock()

	c.log(model.LogInfo, fmt.Sprintf("Connecting WEBDAV %s", base.Redacted()))
	if _, _, err := c.propfind(ctx, "/", 0, true, nil); err != nil {
		c.resetConnection()
		c.log(model.LogError, "WebDAV probe failed: "+err.Error())
		return err
	}
	c.log(model.LogInfo, "WebDAV connected")
	return nil
}

func (c *WebDAVClient) checkRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= webdavMaxRedirects {
		return model.NewClassifiedError("WEBDAV_TOO_MANY_REDIRECTS", "too many redirects", model.ErrProtocol)
	}
	first := via[0].URL
	// Never allow a transport downgrade of an authenticated session.
	if first.Scheme == "https" && req.URL.Scheme != "https" {
		return model.NewClassifiedError("WEBDAV_REDIRECT_INSECURE", "redirect would downgrade https to http", model.ErrProtocol)
	}
	// A redirect must never widen the reachable namespace beyond the root.
	if !c.withinRoot(req.URL.Path) {
		return model.NewClassifiedError("WEBDAV_REDIRECT_OUT_OF_ROOT", "redirect escaped the WebDAV root", model.ErrProtocol)
	}
	return nil
}

func (c *WebDAVClient) resetConnection() {
	c.mu.Lock()
	if c.httpClient != nil {
		c.httpClient.CloseIdleConnections()
	}
	c.httpClient = nil
	c.base = nil
	c.basePath = ""
	c.mu.Unlock()
	c.authMu.Lock()
	c.authValue = ""
	c.authChal = nil
	c.authNonces = 0
	c.authMu.Unlock()
}

// Close releases idle HTTP connections.
func (c *WebDAVClient) Close() error {
	c.resetConnection()
	return nil
}

// Ping re-runs the read-only capability probe.
func (c *WebDAVClient) Ping(ctx context.Context) error {
	_, _, err := c.propfind(ctx, "/", 0, true, nil)
	return err
}

func (c *WebDAVClient) cachedAuth(method string, u *url.URL) string {
	c.authMu.Lock()
	defer c.authMu.Unlock()
	if c.authHost == "" || !strings.EqualFold(c.authHost, u.Host) {
		return ""
	}
	if c.authChal != nil {
		c.authNonces++
		cred, err := digest.Digest(c.authChal, digest.Options{
			Method:   method,
			URI:      u.RequestURI(),
			Count:    c.authNonces,
			Username: c.opts.Site.Username,
			Password: c.opts.Secrets.Password,
		})
		if err != nil {
			return ""
		}
		return cred.String()
	}
	return c.authValue
}

// buildAndCacheAuthHeader computes an Authorization header for the given challenge
// and caches the negotiated credentials safely under c.authMu.
func (c *WebDAVClient) buildAndCacheAuthHeader(scheme string, chal *digest.Challenge, method, uri string) (string, error) {
	username := c.opts.Site.Username
	password := c.opts.Secrets.Password
	switch scheme {
	case "basic":
		token := base64.StdEncoding.EncodeToString([]byte(username + ":" + password))
		header := "Basic " + token
		c.authMu.Lock()
		c.authValue = header
		c.authChal = nil
		c.authNonces = 0
		c.authMu.Unlock()
		return header, nil
	case "digest":
		c.authMu.Lock()
		if c.authChal == nil || c.authChal.Nonce != chal.Nonce {
			c.authNonces = 0
		}
		c.authNonces++
		count := c.authNonces
		cred, err := digest.Digest(chal, digest.Options{
			Method:   method,
			URI:      uri,
			Count:    count,
			Username: username,
			Password: password,
		})
		if err != nil {
			c.authMu.Unlock()
			return "", model.NewClassifiedError("WEBDAV_AUTH_CHALLENGE_INVALID", "cannot answer digest challenge", model.ErrAuthentication)
		}
		c.authChal = chal
		c.authValue = ""
		c.authMu.Unlock()
		return cred.String(), nil
	default:
		return "", model.NewClassifiedError("WEBDAV_AUTH_UNSUPPORTED", "server offered an unsupported auth scheme", model.ErrAuthentication)
	}
}

// selectAuthChallenge picks Digest when offered, otherwise Basic.
func selectAuthChallenge(values []string) (string, *digest.Challenge) {
	for _, v := range values {
		lower := strings.ToLower(v)
		if idx := strings.Index(lower, "digest"); idx >= 0 {
			if ch, err := digest.ParseChallenge(v[idx:]); err == nil {
				return "digest", ch
			}
		}
	}
	for _, v := range values {
		if strings.Contains(strings.ToLower(v), "basic") {
			return "basic", nil
		}
	}
	return "", nil
}

type webdavCall struct {
	method string
	target *url.URL
	// body is a one-shot stream (PUT); bodyBytes is replayable so an auth
	// challenge can resend the identical payload.
	body          io.Reader
	bodyBytes     []byte
	contentLength int64
	header        http.Header
	replayable    bool
}

// do performs one logical WebDAV request, answering a single auth challenge and
// retrying at most once. Credentials only ever go to the configured host.
func (c *WebDAVClient) do(ctx context.Context, call webdavCall) (*http.Response, error) {
	c.mu.Lock()
	client := c.httpClient
	c.mu.Unlock()
	if client == nil {
		return nil, model.NewAppError("NOT_CONNECTED", "webdav client not connected")
	}

	build := func() (*http.Request, error) {
		payload := call.body
		if call.bodyBytes != nil {
			payload = bytes.NewReader(call.bodyBytes)
		}
		req, err := http.NewRequestWithContext(ctx, call.method, call.target.String(), payload)
		if err != nil {
			return nil, model.NewClassifiedError("WEBDAV_REQUEST_INVALID", "cannot build webdav request", model.ErrProtocol)
		}
		for k, vs := range call.header {
			for _, v := range vs {
				req.Header.Add(k, v)
			}
		}
		if call.contentLength >= 0 && call.method == http.MethodPut {
			req.ContentLength = call.contentLength
		}
		if auth := c.cachedAuth(call.method, call.target); auth != "" {
			req.Header.Set("Authorization", auth)
		}
		return req, nil
	}

	req, err := build()
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, c.transportError(ctx, err)
	}
	if resp.StatusCode != http.StatusUnauthorized {
		return resp, nil
	}

	// Answer the challenge exactly once, and only for the configured host.
	finalURL := resp.Request.URL
	if !strings.EqualFold(finalURL.Host, c.hostForAuth()) {
		return resp, nil
	}
	scheme, chal := selectAuthChallenge(resp.Header.Values("Www-Authenticate"))
	if scheme == "" {
		return resp, nil
	}
	if c.opts.Site.Username == "" && c.opts.Secrets.Password == "" {
		closeResponse(ctx, resp)
		return nil, model.NewClassifiedError("WEBDAV_AUTH_REQUIRED", "server requires authentication but no credentials were configured", model.ErrAuthentication)
	}
	closeResponse(ctx, resp)
	if !call.replayable {
		// A streamed body cannot be replayed; the caller must reconnect.
		return nil, model.NewClassifiedError("WEBDAV_AUTH_STALE", "authentication expired during a streamed request", model.ErrAuthentication)
	}
	header, authErr := c.buildAndCacheAuthHeader(scheme, chal, call.method, finalURL.RequestURI())
	if authErr != nil {
		return nil, authErr
	}

	req, err = build()
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", header)
	resp, err = client.Do(req)
	if err != nil {
		return nil, c.transportError(ctx, err)
	}
	return resp, nil
}

func (c *WebDAVClient) hostForAuth() string {
	c.authMu.Lock()
	defer c.authMu.Unlock()
	return c.authHost
}

func closeResponse(ctx context.Context, resp *http.Response) {
	if resp == nil || resp.Body == nil {
		return
	}
	if ctx != nil && ctx.Err() != nil {
		_ = resp.Body.Close()
		return
	}
	drainAndClose(resp)
}

func drainAndClose(resp *http.Response) {
	if resp == nil || resp.Body == nil {
		return
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	_ = resp.Body.Close()
}

func (c *WebDAVClient) transportError(ctx context.Context, err error) error {
	if ctx != nil && ctx.Err() != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return model.NewClassifiedError("WEBDAV_TIMEOUT", "webdav request timed out", model.ErrTimeout)
		}
		return ctx.Err()
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return model.NewClassifiedError("WEBDAV_TIMEOUT", "webdav request timed out", model.ErrTimeout)
	}
	return model.NewClassifiedError("WEBDAV_NETWORK_ERROR", err.Error(), model.ErrProtocol)
}

// statusError maps an HTTP status code to a classified application error without
// leaking URLs, response bodies, or auth headers.
func (c *WebDAVClient) statusError(op string, status int) *model.AppError {
	var cause error
	var code string
	switch {
	case status == http.StatusUnauthorized || status == http.StatusProxyAuthRequired:
		code, cause = "WEBDAV_AUTH_FAILED", model.ErrAuthentication
	case status == http.StatusForbidden:
		code, cause = "WEBDAV_PERMISSION_DENIED", model.ErrPermissionDenied
	case status == http.StatusNotFound || status == http.StatusGone:
		code, cause = "WEBDAV_NOT_FOUND", model.ErrNotFound
	case status == http.StatusConflict || status == http.StatusPreconditionFailed:
		code, cause = "WEBDAV_CONFLICT", model.ErrConflict
	case status == http.StatusLocked:
		code, cause = "WEBDAV_LOCKED", model.ErrLocked
	case status == http.StatusRequestTimeout || status == http.StatusGatewayTimeout:
		code, cause = "WEBDAV_TIMEOUT", model.ErrTimeout
	case status == http.StatusMethodNotAllowed || status == http.StatusNotImplemented:
		code, cause = "WEBDAV_UNSUPPORTED", model.ErrUnsupportedOperation
	case status >= 500:
		code, cause = "WEBDAV_SERVER_ERROR", model.ErrProtocol
	default:
		code, cause = "WEBDAV_REQUEST_FAILED", model.ErrProtocol
	}
	return model.NewClassifiedError(code, fmt.Sprintf("%s failed with HTTP status %d", op, status), cause).
		WithParam("status", strconv.Itoa(status)).
		WithParam("protocol", string(model.ProtocolWebDAV))
}

func (c *WebDAVClient) propfind(ctx context.Context, remotePath string, depth int, trailingSlash bool, onProgress func(int)) ([]davResponse, string, error) {
	target, err := c.resolveWithTrailingSlash(remotePath, trailingSlash)
	if err != nil {
		return nil, "", err
	}
	header := http.Header{}
	header.Set("Depth", strconv.Itoa(depth))
	header.Set("Content-Type", "application/xml; charset=utf-8")
	header.Set("Prefer", "return=minimal")
	c.log(model.LogCommand, fmt.Sprintf("PROPFIND %s Depth: %d", cleanWebDAVPath(remotePath), depth))
	resp, err := c.do(ctx, webdavCall{
		method:        "PROPFIND",
		target:        target,
		bodyBytes:     []byte(webdavPropfindBody),
		contentLength: int64(len(webdavPropfindBody)),
		header:        header,
		replayable:    true,
	})
	if err != nil {
		return nil, "", err
	}
	defer closeResponse(ctx, resp)

	if resp.StatusCode == http.StatusOK {
		return nil, "", model.NewClassifiedError("WEBDAV_NOT_SUPPORTED", "endpoint answered PROPFIND with plain HTTP 200", model.ErrProtocol)
	}
	if resp.StatusCode != http.StatusMultiStatus {
		return nil, "", c.statusError("PROPFIND", resp.StatusCode)
	}
	members, err := parseMultistatus(ctx, resp.Body, onProgress)
	if err != nil {
		return nil, "", err
	}
	c.log(model.LogResponse, fmt.Sprintf("207 Multi-Status %d members", len(members)))
	return members, cleanWebDAVPath(remotePath), nil
}

func (c *WebDAVClient) List(ctx context.Context, remotePath string) ([]model.Entry, error) {
	return c.ListWithProgress(ctx, remotePath, nil)
}

func (c *WebDAVClient) ListWithProgress(ctx context.Context, remotePath string, onProgress func(loaded int)) ([]model.Entry, error) {
	members, requested, err := c.propfind(ctx, remotePath, 1, true, onProgress)
	if err != nil {
		return nil, err
	}
	basePath := c.rootPath()
	type sortItem struct {
		entry model.Entry
		lower string
	}
	items := make([]sortItem, 0, len(members))
	for idx, m := range members {
		if ctx != nil && idx%2000 == 0 {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
		}
		u, err := url.Parse(strings.TrimSpace(m.Href))
		if err != nil || u.Path == "" {
			continue
		}
		entryPath, ok := remotePathForURLWithBase(u, basePath)
		if !ok || entryPath == requested || !m.ok {
			continue
		}
		if path.Dir(entryPath) != requested {
			// Depth: 1 must not leak deeper descendants.
			continue
		}
		name := path.Base(entryPath)
		items = append(items, sortItem{
			entry: model.Entry{
				Name:    name,
				Path:    entryPath,
				IsDir:   m.IsDir,
				IsLink:  false,
				Size:    m.Size,
				ModTime: m.ModTime,
			},
			lower: strings.ToLower(name),
		})
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].entry.IsDir != items[j].entry.IsDir {
			return items[i].entry.IsDir
		}
		return items[i].lower < items[j].lower
	})
	entries := make([]model.Entry, len(items))
	for i := range items {
		entries[i] = items[i].entry
	}
	c.markDir(requested)
	return entries, nil
}

func (c *WebDAVClient) Stat(ctx context.Context, remotePath string) (*model.Entry, error) {
	members, requested, err := c.propfind(ctx, remotePath, 0, false, nil)
	if err != nil {
		return nil, err
	}
	basePath := c.rootPath()
	cleaned := cleanWebDAVPath(remotePath)
	for _, m := range members {
		u, err := url.Parse(strings.TrimSpace(m.Href))
		if err != nil || u.Path == "" {
			continue
		}
		entryPath, ok := remotePathForURLWithBase(u, basePath)
		if !ok || !m.ok {
			continue
		}
		if entryPath != cleanWebDAVPath(requested) && entryPath != cleaned {
			continue
		}
		name := path.Base(entryPath)
		if entryPath == "/" {
			name = "/"
		}
		entry := &model.Entry{
			Name:    name,
			Path:    entryPath,
			IsDir:   m.IsDir,
			Size:    m.Size,
			ModTime: m.ModTime,
		}
		if entry.IsDir {
			c.markDir(entryPath)
		}
		return entry, nil
	}
	return nil, model.NewClassifiedError("WEBDAV_NOT_FOUND", "resource is missing from the multi-status response", model.ErrNotFound)
}

func (c *WebDAVClient) Mkdir(ctx context.Context, remotePath string) error {
	cleaned := cleanWebDAVPath(remotePath)
	if cleaned == "/" || c.knownDir(cleaned) {
		return nil
	}
	segments := strings.Split(strings.Trim(cleaned, "/"), "/")
	cur := "/"
	for _, seg := range segments {
		if seg == "" {
			continue
		}
		if cur == "/" {
			cur = "/" + seg
		} else {
			cur = cur + "/" + seg
		}
		if c.knownDir(cur) {
			continue
		}
		if err := c.mkcol(ctx, cur); err != nil {
			return err
		}
		c.markDir(cur)
	}
	return nil
}

func (c *WebDAVClient) mkcol(ctx context.Context, remotePath string) error {
	target, err := c.resolve(remotePath)
	if err != nil {
		return err
	}
	c.log(model.LogCommand, "MKCOL "+remotePath)
	resp, err := c.do(ctx, webdavCall{method: "MKCOL", target: target, contentLength: 0, replayable: true})
	if err != nil {
		return err
	}
	defer drainAndClose(resp)
	switch resp.StatusCode {
	case http.StatusCreated, http.StatusOK, http.StatusNoContent:
		return nil
	case http.StatusMethodNotAllowed, http.StatusConflict:
		// Already exists (or its parent does): accept when it really is a directory.
		if st, statErr := c.Stat(ctx, remotePath); statErr == nil && st.IsDir {
			return nil
		}
		return c.statusError("MKCOL", resp.StatusCode)
	default:
		return c.statusError("MKCOL", resp.StatusCode)
	}
}

func (c *WebDAVClient) Rename(ctx context.Context, oldPath, newPath string) error {
	source, err := c.resolve(oldPath)
	if err != nil {
		return err
	}
	dest, err := c.resolve(newPath)
	if err != nil {
		return err
	}
	header := http.Header{}
	header.Set("Destination", dest.String())
	// Refuse to silently overwrite an existing target.
	header.Set("Overwrite", "F")
	c.log(model.LogCommand, fmt.Sprintf("MOVE %s -> %s", cleanWebDAVPath(oldPath), cleanWebDAVPath(newPath)))
	resp, err := c.do(ctx, webdavCall{method: "MOVE", target: source, header: header, contentLength: 0, replayable: true})
	if err != nil {
		return err
	}
	defer drainAndClose(resp)
	switch resp.StatusCode {
	case http.StatusCreated, http.StatusNoContent, http.StatusOK:
		c.forgetDirPrefix(oldPath)
		return nil
	default:
		return c.statusError("MOVE", resp.StatusCode)
	}
}

func (c *WebDAVClient) Remove(ctx context.Context, remotePath string, recursive bool) error {
	if cleanWebDAVPath(remotePath) == "/" {
		return model.UnsupportedError("WEBDAV_ROOT_DELETE_UNSUPPORTED", "cannot delete the WebDAV root")
	}
	if !recursive {
		st, err := c.Stat(ctx, remotePath)
		if err != nil {
			return err
		}
		if st.IsDir {
			children, listErr := c.List(ctx, remotePath)
			if listErr != nil {
				return listErr
			}
			if len(children) > 0 {
				return model.NewClassifiedError("WEBDAV_DIRECTORY_NOT_EMPTY", "directory is not empty", model.ErrConflict)
			}
		}
	}
	target, err := c.resolve(remotePath)
	if err != nil {
		return err
	}
	c.log(model.LogCommand, fmt.Sprintf("DELETE %s (recursive=%t)", cleanWebDAVPath(remotePath), recursive))
	resp, err := c.do(ctx, webdavCall{method: http.MethodDelete, target: target, contentLength: 0, replayable: true})
	if err != nil {
		return err
	}
	defer drainAndClose(resp)
	switch resp.StatusCode {
	case http.StatusOK, http.StatusNoContent, http.StatusAccepted, http.StatusNotFound:
		c.forgetDirPrefix(remotePath)
		return nil
	default:
		return c.statusError("DELETE", resp.StatusCode)
	}
}

func (c *WebDAVClient) Chmod(ctx context.Context, remotePath string, mode uint32) error {
	return model.UnsupportedError("CHMOD_UNSUPPORTED", "WebDAV does not expose POSIX permission bits").
		WithParam("protocol", string(model.ProtocolWebDAV))
}

type webdavBodyReader struct {
	body io.ReadCloser
}

func (r *webdavBodyReader) Read(p []byte) (int, error) { return r.body.Read(p) }
func (r *webdavBodyReader) Close() error               { return r.body.Close() }

func (c *WebDAVClient) OpenRead(ctx context.Context, remotePath string, offset int64) (io.ReadCloser, error) {
	target, err := c.resolve(remotePath)
	if err != nil {
		return nil, err
	}
	header := http.Header{}
	if offset > 0 {
		header.Set("Range", fmt.Sprintf("bytes=%d-", offset))
	}
	c.log(model.LogCommand, fmt.Sprintf("GET %s offset=%d", cleanWebDAVPath(remotePath), offset))
	resp, err := c.do(ctx, webdavCall{method: http.MethodGet, target: target, header: header, contentLength: -1, replayable: true})
	if err != nil {
		return nil, err
	}
	switch resp.StatusCode {
	case http.StatusOK:
		if offset > 0 {
			// The server ignored Range; refusing avoids silently re-reading from byte 0.
			drainAndClose(resp)
			return nil, model.UnsupportedError("WEBDAV_RANGE_UNSUPPORTED", "server did not honour a ranged download").
				WithParam("protocol", string(model.ProtocolWebDAV))
		}
		return resp.Body, nil
	case http.StatusPartialContent:
		// 206 also covers a zero-offset request against a server that ranges freely.
		return resp.Body, nil
	default:
		drainAndClose(resp)
		return nil, c.statusError("GET", resp.StatusCode)
	}
}

type webdavPipeWriter struct {
	pw   *io.PipeWriter
	done <-chan error
}

func (w *webdavPipeWriter) Write(p []byte) (int, error) { return w.pw.Write(p) }

func (w *webdavPipeWriter) Close() error {
	_ = w.pw.Close()
	return <-w.done
}

// OpenWriteSized streams an upload with a known total size so the PUT carries a
// Content-Length header instead of chunked encoding.
func (c *WebDAVClient) OpenWriteSized(ctx context.Context, remotePath string, offset, size int64) (io.WriteCloser, error) {
	if size < 0 {
		return c.openWrite(ctx, remotePath, offset, -1)
	}
	return c.openWrite(ctx, remotePath, offset, size-offset)
}

func (c *WebDAVClient) OpenWrite(ctx context.Context, remotePath string, offset int64) (io.WriteCloser, error) {
	return c.openWrite(ctx, remotePath, offset, -1)
}

func (c *WebDAVClient) openWrite(ctx context.Context, remotePath string, offset, contentLength int64) (io.WriteCloser, error) {
	if offset != 0 {
		// Streaming resume is not offered by WebDAV; never pretend it worked.
		return nil, model.UnsupportedError("WEBDAV_UPLOAD_RESUME_UNSUPPORTED", "WebDAV uploads cannot be resumed").
			WithParam("protocol", string(model.ProtocolWebDAV))
	}
	target, err := c.resolve(remotePath)
	if err != nil {
		return nil, err
	}
	if dir := path.Dir(cleanWebDAVPath(remotePath)); dir != "/" {
		if err := c.Mkdir(ctx, dir); err != nil {
			return nil, err
		}
	}

	pr, pw := io.Pipe()
	done := make(chan error, 1)
	c.log(model.LogCommand, "PUT "+cleanWebDAVPath(remotePath))
	go func() {
		resp, err := c.do(ctx, webdavCall{
			method:        http.MethodPut,
			target:        target,
			body:          pr,
			contentLength: contentLength,
			replayable:    false,
		})
		if err != nil {
			_ = pr.CloseWithError(err)
			done <- err
			return
		}
		respErr := error(nil)
		switch resp.StatusCode {
		case http.StatusOK, http.StatusCreated, http.StatusNoContent:
		default:
			respErr = c.statusError("PUT", resp.StatusCode)
		}
		drainAndClose(resp)
		_ = pr.CloseWithError(respErr)
		done <- respErr
	}()
	return &webdavPipeWriter{pw: pw, done: done}, nil
}

// --- WebDAV XML parsing ---

type davResponse struct {
	Href    string
	IsDir   bool
	Size    int64
	ModTime time.Time
	// ok reports that at least one property block succeeded (or that the server
	// supplied no status at all), so failed members are skipped by callers.
	ok bool
}

// parseMultistatus streams a 207 Multi-Status document. It is namespace-aware but
// prefix-agnostic (any prefix bound to DAV: works), refuses XML external entities
// (encoding/xml never resolves them), and bounds depth/member count.
func parseMultistatus(ctx context.Context, r io.Reader, onProgress func(int)) ([]davResponse, error) {
	lr := &io.LimitedReader{R: r, N: webdavMaxMultistatusBytes + 1}
	dec := xml.NewDecoder(lr)
	var (
		out                []davResponse
		cur                *davResponse
		propstatOK         bool
		sawStatus          bool
		inProp             bool
		inPropstat         bool
		elemDepth          int
		insideResourcetype bool
		tokenCount         int
		lastEmit           = time.Now()
		lastReported       int
	)

	// consumeText reads the text of a leaf element. It consumes that element's
	// closing token, so it must hand the depth bookkeeping back to the caller.
	consumeText := func() string {
		var b strings.Builder
		for {
			tok, err := dec.Token()
			if err != nil {
				return b.String()
			}
			switch t := tok.(type) {
			case xml.CharData:
				b.Write(t)
			case xml.StartElement:
				// Nested element inside a leaf: keep draining to stay well-formed.
				continue
			case xml.EndElement:
				elemDepth--
				return b.String()
			}
		}
	}

	for {
		tokenCount++
		if ctx != nil && tokenCount%1024 == 0 {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
		}
		tok, err := dec.Token()
		if err == io.EOF {
			if lr.N <= 0 {
				return nil, model.NewClassifiedError("WEBDAV_XML_TOO_LARGE", "WebDAV multi-status response exceeds size limit", model.ErrProtocol)
			}
			break
		}
		if err != nil {
			if ctx != nil && ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if lr.N <= 0 {
				return nil, model.NewClassifiedError("WEBDAV_XML_TOO_LARGE", "WebDAV multi-status response exceeds size limit", model.ErrProtocol)
			}
			return nil, model.NewClassifiedError("WEBDAV_XML_INVALID", "malformed WebDAV XML response", model.ErrProtocol)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			elemDepth++
			if elemDepth > 64 {
				return nil, model.NewClassifiedError("WEBDAV_XML_TOO_DEEP", "WebDAV XML response is nested too deeply", model.ErrProtocol)
			}
			if t.Name.Space != "DAV:" {
				continue
			}
			switch t.Name.Local {
			case "response":
				cur = &davResponse{}
				inPropstat = false
				propstatOK = true
				sawStatus = false
				inProp = false
			case "propstat":
				if cur != nil {
					inPropstat = true
					propstatOK = true
				}
			case "prop":
				if cur != nil && inPropstat {
					inProp = true
				}
			case "resourcetype":
				if cur != nil && inProp {
					insideResourcetype = true
				}
			case "collection":
				if cur != nil && insideResourcetype {
					cur.IsDir = true
				}
			case "href":
				if cur != nil && !inProp {
					text := strings.TrimSpace(consumeText())
					if cur.Href == "" {
						cur.Href = text
					}
				}
			case "status":
				if cur != nil && inPropstat {
					text := strings.TrimSpace(consumeText())
					if code := parseStatusLine(text); code > 0 {
						sawStatus = true
						if code >= 200 && code < 300 {
							cur.ok = true
						} else {
							propstatOK = false
						}
					}
				}
			case "getcontentlength":
				if cur != nil && inProp && propstatOK {
					text := strings.TrimSpace(consumeText())
					if n, convErr := strconv.ParseInt(text, 10, 64); convErr == nil {
						cur.Size = n
					}
				}
			case "getlastmodified":
				if cur != nil && inProp && propstatOK {
					text := strings.TrimSpace(consumeText())
					if ts, timeErr := http.ParseTime(text); timeErr == nil {
						cur.ModTime = ts
					}
				}
			}
		case xml.EndElement:
			if t.Name.Space == "DAV:" {
				switch t.Name.Local {
				case "response":
					if ctx != nil {
						if err := ctx.Err(); err != nil {
							return nil, err
						}
					}
					if cur != nil && !sawStatus {
						// Servers may omit per-property status; treat the member as valid.
						cur.ok = true
					}
					if cur != nil && strings.TrimSpace(cur.Href) != "" {
						out = append(out, *cur)
						if len(out) > webdavMaxMultistatusMembers {
							return nil, model.NewClassifiedError("WEBDAV_XML_TOO_LARGE", "WebDAV multi-status response has too many members", model.ErrProtocol)
						}
						if onProgress != nil && len(out) > lastReported && time.Since(lastEmit) >= 150*time.Millisecond {
							lastEmit = time.Now()
							lastReported = len(out)
							onProgress(lastReported)
						}
					}
					cur = nil
					inProp = false
					inPropstat = false
					insideResourcetype = false
				case "resourcetype":
					insideResourcetype = false
				case "prop":
					inProp = false
				case "propstat":
					inPropstat = false
				}
			}
			elemDepth--
		}
	}
	return out, nil
}

func parseStatusLine(s string) int {
	fields := strings.Fields(s)
	if len(fields) < 2 {
		return 0
	}
	code, err := strconv.Atoi(fields[1])
	if err != nil {
		return 0
	}
	return code
}
