package protocol_test

import (
	"context"
	"crypto/md5"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"ftpgo/internal/model"
	"ftpgo/internal/protocol"

	"github.com/icholy/digest"
)

// miniWebDAV is an in-process WebDAV server good enough to exercise the adapter:
// PROPFIND (Depth 0/1), GET (with Range), PUT, MKCOL, DELETE and MOVE, optionally
// behind Basic or Digest authentication.
type miniWebDAV struct {
	root   string
	prefix string
	mode   string // "" | "basic" | "digest"
	user   string
	pass   string
	nonce  string

	mu                      sync.Mutex
	lastPutLength           int64
	unauthorizedCount       int
	lastPropfindPath        string
	lastPropfindPrefer      string
	lastPropfindBody        string
	requireDirTrailingSlash bool

	// reauthOnce simulates a rotating nonce: the first Depth: 1 PROPFIND that
	// arrives with valid credentials is challenged again.
	reauthOnce bool
	reauthed   bool
}

func newMiniWebDAV(t *testing.T, mode, user, pass string) (*miniWebDAV, *httptest.Server) {
	t.Helper()
	d := &miniWebDAV{
		root:   t.TempDir(),
		prefix: "/dav/",
		mode:   mode,
		user:   user,
		pass:   pass,
		nonce:  "deadbeefcafe",
	}
	handler := http.HandlerFunc(d.serve)
	if mode == "" {
		return d, httptest.NewServer(handler)
	}
	return d, httptest.NewTLSServer(handler)
}

func (d *miniWebDAV) baseURL(srv *httptest.Server) string {
	return srv.URL + d.prefix
}

func (d *miniWebDAV) local(u *url.URL) (string, bool) {
	p := u.Path
	if !strings.HasPrefix(p, d.prefix) {
		return "", false
	}
	rel := strings.TrimPrefix(p, d.prefix)
	clean := filepath.ToSlash(filepath.Clean("/" + rel))
	return filepath.Join(d.root, strings.TrimPrefix(clean, "/")), true
}

func md5hex(s string) string {
	sum := md5.Sum([]byte(s))
	return hex.EncodeToString(sum[:])
}

func (d *miniWebDAV) checkDigest(r *http.Request, header string) bool {
	cred, err := digest.ParseCredentials(header)
	if err != nil {
		return false
	}
	if cred.Username != d.user || cred.Realm != "mini" || cred.Nonce != d.nonce {
		return false
	}
	ha1 := md5hex(d.user + ":mini:" + d.pass)
	ha2 := md5hex(r.Method + ":" + cred.URI)
	expected := md5hex(fmt.Sprintf("%s:%s:%08x:%s:%s:%s", ha1, d.nonce, cred.Nc, cred.Cnonce, cred.QOP, ha2))
	return expected == cred.Response
}

func (d *miniWebDAV) authorized(r *http.Response, w http.ResponseWriter, req *http.Request) bool {
	_ = r
	switch d.mode {
	case "":
		return true
	case "basic":
		auth := req.Header.Get("Authorization")
		if strings.HasPrefix(auth, "Basic ") {
			token := strings.TrimPrefix(auth, "Basic ")
			decoded, err := base64.StdEncoding.DecodeString(token)
			if err == nil && string(decoded) == d.user+":"+d.pass {
				return true
			}
		}
		w.Header().Set("WWW-Authenticate", `Basic realm="mini"`)
		d.mu.Lock()
		d.unauthorizedCount++
		d.mu.Unlock()
		w.WriteHeader(http.StatusUnauthorized)
		return false
	case "digest":
		auth := req.Header.Get("Authorization")
		if digest.IsDigest(auth) && d.checkDigest(req, auth) {
			if d.reauthOnce && !d.reauthed && req.Method == "PROPFIND" && req.Header.Get("Depth") == "1" {
				d.reauthed = true
				d.mu.Lock()
				d.unauthorizedCount++
				d.mu.Unlock()
				w.Header().Set("WWW-Authenticate", fmt.Sprintf(`Digest realm="mini", nonce="%s", qop="auth", algorithm=MD5`, d.nonce))
				w.WriteHeader(http.StatusUnauthorized)
				return false
			}
			return true
		}
		d.mu.Lock()
		d.unauthorizedCount++
		d.mu.Unlock()
		w.Header().Set("WWW-Authenticate", fmt.Sprintf(`Digest realm="mini", nonce="%s", qop="auth", algorithm=MD5`, d.nonce))
		w.WriteHeader(http.StatusUnauthorized)
		return false
	}
	return true
}

func writeDAVEntry(w io.Writer, href string, isDir bool, size int64, modTime string) {
	hrefURL := (&url.URL{Path: href}).EscapedPath()
	if isDir && !strings.HasSuffix(hrefURL, "/") {
		hrefURL += "/"
	}
	rt := "<d:resourcetype/>"
	if isDir {
		rt = "<d:resourcetype><d:collection/></d:resourcetype>"
	}
	_, _ = io.WriteString(w, "<d:response><d:href>"+hrefURL+"</d:href><d:propstat><d:prop>"+
		"<d:displayname>"+filepath.Base(href)+"</d:displayname>"+rt+
		"<d:getcontentlength>"+strconv.FormatInt(size, 10)+"</d:getcontentlength>"+
		"<d:getlastmodified>"+modTime+"</d:getlastmodified>"+
		"</d:prop><d:status>HTTP/1.1 200 OK</d:status></d:propstat></d:response>")
}

func (d *miniWebDAV) serve(w http.ResponseWriter, r *http.Request) {
	if !d.authorized(nil, w, r) {
		return
	}
	local, ok := d.local(r.URL)
	if !ok {
		http.NotFound(w, r)
		return
	}
	modTime := "Mon, 02 Jan 2006 15:04:05 GMT"
	st, statErr := os.Stat(local)

	switch r.Method {
	case "PROPFIND":
		bodyBytes, _ := io.ReadAll(r.Body)
		d.mu.Lock()
		d.lastPropfindPath = r.URL.Path
		d.lastPropfindPrefer = r.Header.Get("Prefer")
		d.lastPropfindBody = string(bodyBytes)
		requireSlash := d.requireDirTrailingSlash
		d.mu.Unlock()
		if len(bodyBytes) == 0 {
			// The adapter must resend its property request body after auth.
			http.Error(w, "PROPFIND requires a body", http.StatusBadRequest)
			return
		}
		if statErr != nil {
			http.NotFound(w, r)
			return
		}
		if requireSlash && st.IsDir() && !strings.HasSuffix(r.URL.Path, "/") {
			http.Redirect(w, r, r.URL.Path+"/", http.StatusMovedPermanently)
			return
		}
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(http.StatusMultiStatus)
		_, _ = io.WriteString(w, `<?xml version="1.0" encoding="utf-8"?><d:multistatus xmlns:d="DAV:">`)
		writeDAVEntry(w, r.URL.Path, st.IsDir(), st.Size(), modTime)
		if r.Header.Get("Depth") == "1" && st.IsDir() {
			children, _ := os.ReadDir(local)
			for _, c := range children {
				info, err := c.Info()
				if err != nil {
					continue
				}
				writeDAVEntry(w, r.URL.Path+"/"+c.Name(), info.IsDir(), info.Size(), modTime)
			}
			// A member outside the configured root must be ignored by the adapter.
			writeDAVEntry(w, "/elsewhere/evil.txt", false, 1, modTime)
			// A member whose only propstat failed (real servers do this for
			// properties that cannot be read) must not appear in the listing.
			_, _ = io.WriteString(w, "<d:response><d:href>"+
				(&url.URL{Path: r.URL.Path + "/ghost.txt"}).EscapedPath()+
				"</d:href><d:propstat><d:prop><d:getcontentlength>1</d:getcontentlength></d:prop>"+
				"<d:status>HTTP/1.1 404 Not Found</d:status></d:propstat></d:response>")
		}
		_, _ = io.WriteString(w, `</d:multistatus>`)
	case http.MethodGet:
		if statErr != nil || st.IsDir() {
			http.NotFound(w, r)
			return
		}
		f, err := os.Open(local)
		if err != nil {
			http.Error(w, "open failed", http.StatusInternalServerError)
			return
		}
		defer f.Close()
		if rng := r.Header.Get("Range"); strings.HasPrefix(rng, "bytes=") {
			offStr := strings.TrimSuffix(strings.TrimPrefix(rng, "bytes="), "-")
			offset, convErr := strconv.ParseInt(offStr, 10, 64)
			if convErr == nil && offset < st.Size() {
				_, _ = f.Seek(offset, io.SeekStart)
				w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", offset, st.Size()-1, st.Size()))
				w.WriteHeader(http.StatusPartialContent)
				_, _ = io.Copy(w, f)
				return
			}
		}
		_, _ = io.Copy(w, f)
	case http.MethodPut:
		d.mu.Lock()
		d.lastPutLength = r.ContentLength
		d.mu.Unlock()
		if statErr == nil && st.IsDir() {
			w.WriteHeader(http.StatusConflict)
			return
		}
		f, err := os.Create(local)
		if err != nil {
			w.WriteHeader(http.StatusConflict)
			return
		}
		_, copyErr := io.Copy(f, r.Body)
		_ = f.Close()
		if copyErr != nil {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusCreated)
	case "MKCOL":
		if statErr == nil {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if err := os.Mkdir(local, 0o755); err != nil {
			w.WriteHeader(http.StatusConflict)
			return
		}
		w.WriteHeader(http.StatusCreated)
	case http.MethodDelete:
		if statErr != nil {
			http.NotFound(w, r)
			return
		}
		if err := os.RemoveAll(local); err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	case "MOVE":
		dest, err := url.Parse(r.Header.Get("Destination"))
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		destLocal, ok := d.local(dest)
		if !ok {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		if _, err := os.Stat(destLocal); err == nil && r.Header.Get("Overwrite") == "F" {
			w.WriteHeader(http.StatusPreconditionFailed)
			return
		}
		if err := os.Rename(local, destLocal); err != nil {
			w.WriteHeader(http.StatusConflict)
			return
		}
		w.WriteHeader(http.StatusCreated)
	default:
		w.WriteHeader(http.StatusNotImplemented)
	}
}

func webdavSite(baseURL string) model.SiteConfig {
	site := model.SiteConfig{
		ID:        "dav",
		Name:      "WebDAV Test",
		Protocol:  model.ProtocolWebDAV,
		WebDAVURL: baseURL,
	}
	return model.ApplyWebDAVURL(site)
}

func TestWebDAVClient_AnonymousCRUD_RangeAndUnsupportedOperations(t *testing.T) {
	srv, ts := newMiniWebDAV(t, "", "", "")
	defer ts.Close()
	_ = srv

	site := webdavSite(ts.URL + "/dav/")
	c := protocol.NewWebDAVClient(protocol.DialOptions{SessionID: "dav-1", Site: site})
	ctx := context.Background()

	if err := c.Connect(ctx); err != nil {
		t.Fatalf("Connect failed: %v", err)
	}
	defer c.Close()

	if got := c.Capabilities(); got.Chmod || !got.DownloadResume || got.UploadResume || !got.AtomicRename {
		t.Fatalf("unexpected capabilities: %+v", got)
	}

	// Anonymous root listing works and must not leak out-of-root members.
	rootEntries, err := c.List(ctx, "/")
	if err != nil {
		t.Fatalf("List(/) failed: %v", err)
	}
	if len(rootEntries) != 0 {
		t.Fatalf("expected empty root (out-of-root and failed-propstat members skipped), got %+v", rootEntries)
	}

	if err := c.Mkdir(ctx, "/docs/notes"); err != nil {
		t.Fatalf("Mkdir recursive failed: %v", err)
	}
	if !c.Capabilities().DownloadResume {
		t.Fatalf("expected download resume capability")
	}

	w, err := c.OpenWrite(ctx, "/docs/notes/hello.txt", 0)
	if err != nil {
		t.Fatalf("OpenWrite failed: %v", err)
	}
	if _, err := w.Write([]byte("HELLO_WORLD")); err != nil {
		t.Fatalf("write failed: %v", err)
	}
	if err := w.Close(); err != nil {
		t.Fatalf("close failed: %v", err)
	}

	// Ranged read is confirmed by 206.
	r, err := c.OpenRead(ctx, "/docs/notes/hello.txt", 6)
	if err != nil {
		t.Fatalf("OpenRead(6) failed: %v", err)
	}
	tail, _ := io.ReadAll(r)
	_ = r.Close()
	if string(tail) != "WORLD" {
		t.Fatalf("expected WORLD from offset 6, got %q", string(tail))
	}

	// Resumable uploads are refused instead of silently restarting.
	if _, err := c.OpenWrite(ctx, "/docs/notes/hello.txt", 6); !errors.Is(err, model.ErrUnsupportedOperation) {
		t.Fatalf("expected ErrUnsupportedOperation for offset upload, got %v", err)
	}

	st, err := c.Stat(ctx, "/docs/notes/hello.txt")
	if err != nil || st.IsDir || st.Size != 11 {
		t.Fatalf("Stat mismatch: st=%+v err=%v", st, err)
	}

	entries, err := c.List(ctx, "/docs/notes")
	if err != nil || len(entries) != 1 || entries[0].Name != "hello.txt" {
		t.Fatalf("List mismatch: entries=%+v err=%v", entries, err)
	}

	// Rename must not silently overwrite an existing target.
	if err := c.Mkdir(ctx, "/docs/notes/other.txt"); err != nil {
		t.Fatalf("Mkdir other failed: %v", err)
	}
	w2, err := c.OpenWrite(ctx, "/docs/notes/other.txt", 0)
	if err != nil {
		t.Fatalf("OpenWrite other failed: %v", err)
	}
	_ = w2.Close()
	if err := c.Rename(ctx, "/docs/notes/hello.txt", "/docs/notes/other.txt"); !errors.Is(err, model.ErrConflict) {
		t.Fatalf("expected ErrConflict on overwrite rename, got %v", err)
	}
	if err := c.Rename(ctx, "/docs/notes/hello.txt", "/docs/notes/renamed.txt"); err != nil {
		t.Fatalf("Rename failed: %v", err)
	}

	// Chmod is a protocol-level unsupported operation.
	if err := c.Chmod(ctx, "/docs/notes/renamed.txt", 0o644); !errors.Is(err, model.ErrUnsupportedOperation) {
		t.Fatalf("expected ErrUnsupportedOperation from Chmod, got %v", err)
	}

	// Path traversal is clamped to the root instead of escaping it.
	if err := c.Mkdir(ctx, "/../../escape"); err != nil {
		t.Fatalf("Mkdir traversal clamp failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(strings.TrimSuffix(srv.root, "/")), "escape")); err == nil {
		t.Fatalf("path traversal escaped the WebDAV root")
	}

	if err := c.Remove(ctx, "/docs", true); err != nil {
		t.Fatalf("Remove recursive failed: %v", err)
	}
	if _, err := c.Stat(ctx, "/docs"); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("expected ErrNotFound after delete, got %v", err)
	}
	if err := c.Ping(ctx); err != nil {
		t.Fatalf("Ping failed: %v", err)
	}
}

func TestWebDAVClient_HTTPS_RequiresCredentialsOverHTTP(t *testing.T) {
	site := webdavSite("http://dav.example.com/remote.php/dav/files/alice/")
	site.Username = "alice"
	c := protocol.NewWebDAVClient(protocol.DialOptions{
		Site:    site,
		Secrets: model.SiteSecrets{Password: "secret"},
	})
	err := c.Connect(context.Background())
	if err == nil {
		t.Fatalf("expected cleartext HTTP with credentials to be refused")
	}
	var appErr *model.AppError
	if !errors.As(err, &appErr) || appErr.Code != "WEBDAV_CREDENTIALS_REQUIRE_HTTPS" {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestWebDAVClient_BasicAndDigestChallenges(t *testing.T) {
	for _, mode := range []string{"basic", "digest"} {
		t.Run(mode, func(t *testing.T) {
			_, ts := newMiniWebDAV(t, mode, "alice", "s3cret")
			defer ts.Close()

			site := webdavSite(ts.URL + "/dav/")
			site.Username = "alice"
			site.AllowInsecureTLS = true // self-signed httptest certificate

			c := protocol.NewWebDAVClient(protocol.DialOptions{
				Site:    site,
				Secrets: model.SiteSecrets{Password: "s3cret"},
				LogHook: func(model.LogEntry) {},
			})
			if err := c.Connect(context.Background()); err != nil {
				t.Fatalf("%s Connect failed: %v", mode, err)
			}
			if err := c.Mkdir(context.Background(), "/authdir"); err != nil {
				t.Fatalf("%s Mkdir after auth failed: %v", mode, err)
			}
			_ = c.Close()

			badSite := site
			bad := protocol.NewWebDAVClient(protocol.DialOptions{
				Site:    badSite,
				Secrets: model.SiteSecrets{Password: "wrong"},
			})
			err := bad.Connect(context.Background())
			if !errors.Is(err, model.ErrAuthentication) {
				t.Fatalf("%s expected ErrAuthentication, got %v", mode, err)
			}
		})
	}
}

func TestWebDAVClient_ConnectRejectsNonWebDAVEndpoint(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "<html>not webdav</html>")
	}))
	defer ts.Close()

	c := protocol.NewWebDAVClient(protocol.DialOptions{Site: webdavSite(ts.URL + "/")})
	err := c.Connect(context.Background())
	if err == nil {
		t.Fatalf("expected plain HTTP 200 to be rejected as non-WebDAV")
	}
	var appErr *model.AppError
	if !errors.As(err, &appErr) || appErr.Code != "WEBDAV_NOT_SUPPORTED" {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestWebDAVClient_RedirectOutOfRootIsRefused(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/dav/" {
			http.Redirect(w, r, "/elsewhere/", http.StatusFound)
			return
		}
		w.WriteHeader(http.StatusMultiStatus)
	}))
	defer ts.Close()

	c := protocol.NewWebDAVClient(protocol.DialOptions{Site: webdavSite(ts.URL + "/dav/")})
	err := c.Connect(context.Background())
	if err == nil {
		t.Fatalf("expected redirect outside the WebDAV root to be refused")
	}
	if !strings.Contains(err.Error(), "WEBDAV_REDIRECT_OUT_OF_ROOT") && !strings.Contains(err.Error(), "redirect") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestWebDAVClient_SizedUploadSendsContentLength(t *testing.T) {
	dav, ts := newMiniWebDAV(t, "", "", "")
	defer ts.Close()

	c := protocol.NewWebDAVClient(protocol.DialOptions{Site: webdavSite(ts.URL + "/dav/")})
	ctx := context.Background()
	if err := c.Connect(ctx); err != nil {
		t.Fatalf("Connect failed: %v", err)
	}
	defer c.Close()

	w, err := c.OpenWriteSized(ctx, "/sized.txt", 0, 5)
	if err != nil {
		t.Fatalf("OpenWriteSized failed: %v", err)
	}
	if _, err := w.Write([]byte("abcde")); err != nil {
		t.Fatalf("write failed: %v", err)
	}
	if err := w.Close(); err != nil {
		t.Fatalf("close failed: %v", err)
	}

	dav.mu.Lock()
	got := dav.lastPutLength
	dav.mu.Unlock()
	if got != 5 {
		t.Fatalf("expected PUT Content-Length 5, got %d", got)
	}
}

func TestWebDAVClient_DigestReAuthResendsRequestBody(t *testing.T) {
	dav, ts := newMiniWebDAV(t, "digest", "alice", "s3cret")
	dav.reauthOnce = true
	defer ts.Close()

	site := webdavSite(ts.URL + "/dav/")
	site.Username = "alice"
	site.AllowInsecureTLS = true

	c := protocol.NewWebDAVClient(protocol.DialOptions{
		Site:    site,
		Secrets: model.SiteSecrets{Password: "s3cret"},
	})
	ctx := context.Background()
	if err := c.Connect(ctx); err != nil {
		t.Fatalf("Connect failed: %v", err)
	}
	defer c.Close()

	if err := os.WriteFile(filepath.Join(dav.root, "hello.txt"), []byte("hi"), 0o644); err != nil {
		t.Fatalf("seed file: %v", err)
	}

	// The stale challenge must be answered with the same request body, not an
	// empty one, otherwise the server rejects the retried PROPFIND.
	entries, err := c.List(ctx, "/")
	if err != nil {
		t.Fatalf("List after re-auth failed: %v", err)
	}
	if len(entries) != 1 || entries[0].Name != "hello.txt" {
		t.Fatalf("unexpected listing after re-auth: %+v", entries)
	}
}

func TestWebDAVClient_LargeDirectoryParsing(t *testing.T) {
	dav, ts := newMiniWebDAV(t, "", "", "")
	defer ts.Close()

	const fileCount = 200
	for i := 0; i < fileCount; i++ {
		name := fmt.Sprintf("file_%03d.txt", i)
		if err := os.WriteFile(filepath.Join(dav.root, name), []byte("x"), 0o644); err != nil {
			t.Fatalf("seed %s: %v", name, err)
		}
	}

	c := protocol.NewWebDAVClient(protocol.DialOptions{Site: webdavSite(ts.URL + "/dav/")})
	ctx := context.Background()
	if err := c.Connect(ctx); err != nil {
		t.Fatalf("Connect failed: %v", err)
	}
	defer c.Close()

	entries, err := c.List(ctx, "/")
	if err != nil {
		t.Fatalf("List of %d entries failed: %v", fileCount, err)
	}
	if len(entries) != fileCount {
		t.Fatalf("expected %d entries, got %d", fileCount, len(entries))
	}
	for _, e := range entries {
		if e.Size != 1 {
			t.Fatalf("unexpected entry size for %s: %+v", e.Name, e)
		}
	}
}

func TestWebDAVClient_DigestAuthReusedWithoutExtra401(t *testing.T) {
	dav, ts := newMiniWebDAV(t, "digest", "alice", "s3cret")
	defer ts.Close()

	if err := os.MkdirAll(filepath.Join(dav.root, "sub1"), 0o755); err != nil {
		t.Fatalf("mkdir sub1: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(dav.root, "sub2"), 0o755); err != nil {
		t.Fatalf("mkdir sub2: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dav.root, "sub1", "a.txt"), []byte("a"), 0o644); err != nil {
		t.Fatalf("seed a.txt: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dav.root, "sub2", "b.txt"), []byte("b"), 0o644); err != nil {
		t.Fatalf("seed b.txt: %v", err)
	}

	site := webdavSite(ts.URL + "/dav/")
	site.Username = "alice"
	site.AllowInsecureTLS = true

	c := protocol.NewWebDAVClient(protocol.DialOptions{
		Site:    site,
		Secrets: model.SiteSecrets{Password: "s3cret"},
	})
	ctx := context.Background()
	if err := c.Connect(ctx); err != nil {
		t.Fatalf("Connect failed: %v", err)
	}
	defer c.Close()

	dav.mu.Lock()
	afterConnect := dav.unauthorizedCount
	dav.mu.Unlock()
	if afterConnect != 1 {
		t.Fatalf("expected exactly 1 initial 401 challenge during Connect, got %d", afterConnect)
	}

	if entries, err := c.List(ctx, "/sub1"); err != nil || len(entries) != 1 || entries[0].Name != "a.txt" {
		t.Fatalf("List(/sub1) failed: entries=%+v err=%v", entries, err)
	}
	if entries, err := c.List(ctx, "/sub2"); err != nil || len(entries) != 1 || entries[0].Name != "b.txt" {
		t.Fatalf("List(/sub2) failed: entries=%+v err=%v", entries, err)
	}
	if _, err := c.Stat(ctx, "/sub1/a.txt"); err != nil {
		t.Fatalf("Stat(/sub1/a.txt) failed: %v", err)
	}

	dav.mu.Lock()
	afterLists := dav.unauthorizedCount
	dav.mu.Unlock()
	if afterLists != afterConnect {
		t.Fatalf("expected cached Digest auth to avoid extra 401s, got %d -> %d", afterConnect, afterLists)
	}
}

func TestWebDAVClient_DirectoryTrailingSlashAndMinimalPropfind(t *testing.T) {
	dav, ts := newMiniWebDAV(t, "", "", "")
	dav.requireDirTrailingSlash = true
	defer ts.Close()

	if err := os.MkdirAll(filepath.Join(dav.root, "sub1"), 0o755); err != nil {
		t.Fatalf("mkdir sub1: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dav.root, "sub1", "file.txt"), []byte("ok"), 0o644); err != nil {
		t.Fatalf("seed file.txt: %v", err)
	}

	c := protocol.NewWebDAVClient(protocol.DialOptions{Site: webdavSite(ts.URL + "/dav/")})
	ctx := context.Background()
	if err := c.Connect(ctx); err != nil {
		t.Fatalf("Connect failed: %v", err)
	}
	defer c.Close()

	entries, err := c.List(ctx, "/sub1")
	if err != nil || len(entries) != 1 || entries[0].Name != "file.txt" {
		t.Fatalf("List(/sub1) failed: entries=%+v err=%v", entries, err)
	}

	dav.mu.Lock()
	gotPath := dav.lastPropfindPath
	gotPrefer := dav.lastPropfindPrefer
	gotBody := dav.lastPropfindBody
	dav.mu.Unlock()

	if gotPath != "/dav/sub1/" {
		t.Fatalf("expected trailing slash on directory PROPFIND, got %q", gotPath)
	}
	if gotPrefer != "return=minimal" {
		t.Fatalf("expected Prefer: return=minimal, got %q", gotPrefer)
	}
	if strings.Contains(gotBody, "displayname") {
		t.Fatalf("expected PROPFIND body to omit unused displayname, got %s", gotBody)
	}
}

func TestWebDAVClient_ListWithProgressAndCancel(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Depth") == "0" {
			w.WriteHeader(http.StatusMultiStatus)
			_, _ = io.WriteString(w, `<?xml version="1.0" encoding="utf-8"?><d:multistatus xmlns:d="DAV:">`)
			writeDAVEntry(w, r.URL.Path, true, 0, "Mon, 02 Jan 2006 15:04:05 GMT")
			_, _ = io.WriteString(w, `</d:multistatus>`)
			return
		}
		flusher, _ := w.(http.Flusher)
		w.WriteHeader(http.StatusMultiStatus)
		_, _ = io.WriteString(w, `<?xml version="1.0" encoding="utf-8"?><d:multistatus xmlns:d="DAV:">`)
		writeDAVEntry(w, r.URL.Path, true, 0, "Mon, 02 Jan 2006 15:04:05 GMT")
		for i := 0; i < 20; i++ {
			writeDAVEntry(w, fmt.Sprintf("%sitem_%02d.txt", r.URL.Path, i), false, 1, "Mon, 02 Jan 2006 15:04:05 GMT")
			if flusher != nil {
				flusher.Flush()
			}
			select {
			case <-r.Context().Done():
				return
			case <-time.After(15 * time.Millisecond):
			}
		}
		_, _ = io.WriteString(w, `</d:multistatus>`)
	}))
	defer ts.Close()

	c := protocol.NewWebDAVClient(protocol.DialOptions{Site: webdavSite(ts.URL + "/dav/")})
	var _ protocol.ListProgressClient = c

	ctx := context.Background()
	if err := c.Connect(ctx); err != nil {
		t.Fatalf("Connect failed: %v", err)
	}
	defer c.Close()

	var progressCalls []int
	entries, err := c.ListWithProgress(ctx, "/", func(loaded int) {
		progressCalls = append(progressCalls, loaded)
	})
	if err != nil {
		t.Fatalf("ListWithProgress failed: %v", err)
	}
	if len(entries) != 20 {
		t.Fatalf("expected 20 entries, got %d", len(entries))
	}
	if len(progressCalls) == 0 {
		t.Fatalf("expected at least one progress callback during streamed PROPFIND")
	}

	cancelCtx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(40 * time.Millisecond)
		cancel()
	}()
	if _, err := c.ListWithProgress(cancelCtx, "/", nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
}

func TestWebDAVClient_OversizedMultistatusReturnsTooLarge(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusMultiStatus)
		_, _ = io.WriteString(w, `<?xml version="1.0" encoding="utf-8"?><d:multistatus xmlns:d="DAV:">`)
		if r.Header.Get("Depth") == "0" {
			writeDAVEntry(w, r.URL.Path, true, 0, "Mon, 02 Jan 2006 15:04:05 GMT")
			_, _ = io.WriteString(w, `</d:multistatus>`)
			return
		}
		chunk := strings.Repeat("a", 64<<10)
		// Stream slightly over 32 MiB.
		for written := 0; written < (33 << 20); written += len(chunk) {
			if _, err := io.WriteString(w, "<!--"+chunk+"-->"); err != nil {
				return
			}
		}
		_, _ = io.WriteString(w, `</d:multistatus>`)
	}))
	defer ts.Close()

	c := protocol.NewWebDAVClient(protocol.DialOptions{Site: webdavSite(ts.URL + "/dav/")})
	ctx := context.Background()
	if err := c.Connect(ctx); err != nil {
		t.Fatalf("Connect failed: %v", err)
	}
	defer c.Close()

	_, err := c.List(ctx, "/")
	var appErr *model.AppError
	if !errors.As(err, &appErr) || appErr.Code != "WEBDAV_XML_TOO_LARGE" {
		t.Fatalf("expected WEBDAV_XML_TOO_LARGE, got %v", err)
	}
}
