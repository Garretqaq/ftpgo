package protocol_test

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"ftpgo/internal/model"
	"ftpgo/internal/protocol"
	"ftpgo/internal/store"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

type hookFunc func(ctx context.Context, prompt model.HostKeyPrompt) (bool, error)

func (f hookFunc) VerifyHostKey(ctx context.Context, prompt model.HostKeyPrompt) (bool, error) {
	return f(ctx, prompt)
}

func generateSSHSigner(t *testing.T) ssh.Signer {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("rsa.GenerateKey: %v", err)
	}
	signer, err := ssh.NewSignerFromKey(key)
	if err != nil {
		t.Fatalf("ssh.NewSignerFromKey: %v", err)
	}
	return signer
}

func startTestSFTPServer(t *testing.T, rootDir string, hostSigner ssh.Signer, user, pass string) (string, int, func()) {
	t.Helper()
	cfg := &ssh.ServerConfig{
		PasswordCallback: func(conn ssh.ConnMetadata, password []byte) (*ssh.Permissions, error) {
			if conn.User() == user && string(password) == pass {
				return nil, nil
			}
			return nil, errors.New("bad credentials")
		},
	}
	cfg.AddHostKey(hostSigner)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen sftp: %v", err)
	}

	var wg sync.WaitGroup
	ctx, cancel := context.WithCancel(context.Background())

	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			wg.Add(1)
			go func(conn net.Conn) {
				defer wg.Done()
				defer conn.Close()
				_, chans, reqs, err := ssh.NewServerConn(conn, cfg)
				if err != nil {
					return
				}
				go ssh.DiscardRequests(reqs)
				for newChannel := range chans {
					if newChannel.ChannelType() != "session" {
						_ = newChannel.Reject(ssh.UnknownChannelType, "unknown channel type")
						continue
					}
					ch, requests, err := newChannel.Accept()
					if err != nil {
						continue
					}
					go func(in <-chan *ssh.Request) {
						for req := range in {
							ok := req.Type == "subsystem" && len(req.Payload) >= 4 && string(req.Payload[4:]) == "sftp"
							_ = req.Reply(ok, nil)
						}
					}(requests)

					srv, err := sftp.NewServer(ch, sftp.WithServerWorkingDirectory(rootDir))
					if err != nil {
						_ = ch.Close()
						continue
					}
					go func() {
						<-ctx.Done()
						_ = srv.Close()
					}()
					_ = srv.Serve()
					_ = ch.Close()
				}
			}(c)
		}
	}()

	tcpAddr := ln.Addr().(*net.TCPAddr)
	return tcpAddr.IP.String(), tcpAddr.Port, func() {
		cancel()
		_ = ln.Close()
		wg.Wait()
	}
}

func TestSFTPClient_TOFU_CRUD_And_ResumeOffsets(t *testing.T) {
	root := t.TempDir()
	kh := store.NewKnownHostsStore(t.TempDir())
	signer1 := generateSSHSigner(t)
	signer2 := generateSSHSigner(t)

	host, port, stop1 := startTestSFTPServer(t, root, signer1, "alice", "secret")
	defer stop1()

	baseSite := model.SiteConfig{
		ID:       "s1",
		Name:     "SFTP Test",
		Protocol: model.ProtocolSFTP,
		Host:     host,
		Port:     port,
		Username: "alice",
		AuthType: model.AuthPassword,
		Charset:  model.CharsetUTF8,
	}

	// 1) Unknown host rejected by user -> must fail
	cReject := protocol.NewSFTPClient(protocol.DialOptions{
		SessionID:  "tab-1",
		Site:       baseSite,
		Secrets:    model.SiteSecrets{Password: "secret"},
		KnownHosts: kh,
		HostKeyHook: hookFunc(func(ctx context.Context, p model.HostKeyPrompt) (bool, error) {
			if p.IsChanged {
				t.Fatalf("expected IsChanged=false on first connect")
			}
			return false, nil
		}),
	})
	if err := cReject.Connect(context.Background()); err == nil {
		t.Fatalf("expected Connect error when host key is rejected")
	}

	// 2) Unknown host accepted -> trusted, persisted, and CRUD works
	promptCalls := 0
	c1 := protocol.NewSFTPClient(protocol.DialOptions{
		SessionID:  "tab-1",
		Site:       baseSite,
		Secrets:    model.SiteSecrets{Password: "secret"},
		KnownHosts: kh,
		HostKeyHook: hookFunc(func(ctx context.Context, p model.HostKeyPrompt) (bool, error) {
			promptCalls++
			return true, nil
		}),
	})
	if err := c1.Connect(context.Background()); err != nil {
		t.Fatalf("Connect with trust failed: %v", err)
	}
	if promptCalls != 1 {
		t.Fatalf("expected 1 host key prompt, got %d", promptCalls)
	}

	// 3) Second connection must NOT prompt again
	c2 := protocol.NewSFTPClient(protocol.DialOptions{
		SessionID:  "tab-2",
		Site:       baseSite,
		Secrets:    model.SiteSecrets{Password: "secret"},
		KnownHosts: kh,
		HostKeyHook: hookFunc(func(ctx context.Context, p model.HostKeyPrompt) (bool, error) {
			t.Fatalf("unexpected prompt on already-trusted host")
			return false, nil
		}),
	})
	if err := c2.Connect(context.Background()); err != nil {
		t.Fatalf("second Connect failed: %v", err)
	}

	// CRUD + offset resume
	sub := filepath.Join(root, "docs")
	if err := c1.Mkdir(context.Background(), sub); err != nil {
		t.Fatalf("Mkdir failed: %v", err)
	}
	remoteFile := filepath.Join(sub, "hello.txt")
	w, err := c1.OpenWrite(context.Background(), remoteFile, 0)
	if err != nil {
		t.Fatalf("OpenWrite(0) failed: %v", err)
	}
	_, _ = w.Write([]byte("HELLO_"))
	_ = w.Close()

	// Resume append at offset 6
	w2, err := c1.OpenWrite(context.Background(), remoteFile, 6)
	if err != nil {
		t.Fatalf("OpenWrite(6) failed: %v", err)
	}
	_, _ = w2.Write([]byte("WORLD"))
	_ = w2.Close()

	// Read from offset 6
	r, err := c1.OpenRead(context.Background(), remoteFile, 6)
	if err != nil {
		t.Fatalf("OpenRead(6) failed: %v", err)
	}
	gotTail, _ := io.ReadAll(r)
	_ = r.Close()
	if string(gotTail) != "WORLD" {
		t.Fatalf("expected WORLD from offset 6, got %q", string(gotTail))
	}

	if err := c1.Chmod(context.Background(), remoteFile, 0o640); err != nil {
		t.Fatalf("Chmod failed: %v", err)
	}
	st, err := c1.Stat(context.Background(), remoteFile)
	if err != nil || st.Size != 11 {
		t.Fatalf("Stat failed: st=%+v err=%v", st, err)
	}

	renamed := filepath.Join(sub, "renamed.txt")
	if err := c1.Rename(context.Background(), remoteFile, renamed); err != nil {
		t.Fatalf("Rename failed: %v", err)
	}
	entries, err := c1.List(context.Background(), sub)
	if err != nil || len(entries) != 1 || entries[0].Name != "renamed.txt" {
		t.Fatalf("List mismatch: entries=%+v err=%v", entries, err)
	}
	if err := c1.Ping(context.Background()); err != nil {
		t.Fatalf("Ping failed: %v", err)
	}
	if err := c1.Remove(context.Background(), sub, true); err != nil {
		t.Fatalf("Remove recursive failed: %v", err)
	}
	_ = c1.Close()
	_ = c2.Close()

	// 4) Host key changed -> MUST block even if hook says anything
	stop1()
	host2, port2, stop2 := startTestSFTPServer(t, root, signer2, "alice", "secret")
	defer stop2()
	// Seed known_hosts with signer1 for host2:port2 so we simulate key change on same host:port
	_ = kh.Trust(host2, port2, signer1.PublicKey().Type(), ssh.FingerprintSHA256(signer1.PublicKey()))

	siteChanged := baseSite
	siteChanged.Host = host2
	siteChanged.Port = port2
	changedNotified := false
	cEvil := protocol.NewSFTPClient(protocol.DialOptions{
		SessionID:  "tab-evil",
		Site:       siteChanged,
		Secrets:    model.SiteSecrets{Password: "secret"},
		KnownHosts: kh,
		HostKeyHook: hookFunc(func(ctx context.Context, p model.HostKeyPrompt) (bool, error) {
			changedNotified = p.IsChanged
			return true, nil
		}),
	})
	if err := cEvil.Connect(context.Background()); err == nil {
		t.Fatalf("expected error on host key mismatch")
	}
	if !changedNotified {
		t.Fatalf("expected IsChanged=true notification on mismatch")
	}
}

// --- Lightweight in-process FTP/FTPS test server ---

type miniFTPServer struct {
	root      string
	tlsConfig *tls.Config
	charset   model.Charset
	user      string
	pass      string
	ln        net.Listener
	wg        sync.WaitGroup
}

func generateSelfSignedTLS(t *testing.T) *tls.Config {
	t.Helper()
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("rsa key: %v", err)
	}
	tmpl := x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "127.0.0.1"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageKeyEncipherment | x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
	}
	der, err := x509.CreateCertificate(rand.Reader, &tmpl, &tmpl, &priv.PublicKey, priv)
	if err != nil {
		t.Fatalf("create cert: %v", err)
	}
	return &tls.Config{
		Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: priv}},
	}
}

func startMiniFTPServer(t *testing.T, root string, tlsCfg *tls.Config, charset model.Charset, user, pass string) (string, int, func()) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen ftp: %v", err)
	}
	srv := &miniFTPServer{root: root, tlsConfig: tlsCfg, charset: charset, user: user, pass: pass, ln: ln}
	srv.wg.Add(1)
	go func() {
		defer srv.wg.Done()
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			srv.wg.Add(1)
			go func(c net.Conn) {
				defer srv.wg.Done()
				srv.handleConn(c)
			}(conn)
		}
	}()
	addr := ln.Addr().(*net.TCPAddr)
	return addr.IP.String(), addr.Port, func() {
		_ = ln.Close()
		srv.wg.Wait()
	}
}

func pathDirSlash(cwd string) string {
	idx := strings.LastIndex(strings.TrimSuffix(cwd, "/"), "/")
	if idx <= 0 {
		return "/"
	}
	return cwd[:idx]
}

func (s *miniFTPServer) resolve(cwd, arg string) string {
	decodedArg := protocol.DecodePath(arg, s.charset)
	clean := decodedArg
	if !strings.HasPrefix(clean, "/") {
		if cwd == "/" {
			clean = "/" + clean
		} else {
			clean = cwd + "/" + clean
		}
	}
	clean = filepath.ToSlash(filepath.Clean("/" + clean))
	return filepath.Join(s.root, strings.TrimPrefix(clean, "/"))
}

func (s *miniFTPServer) handleConn(rawConn net.Conn) {
	conn := rawConn
	defer func() { _ = conn.Close() }()

	rw := bufio.NewReadWriter(bufio.NewReader(conn), bufio.NewWriter(conn))
	writeLine := func(line string) {
		_, _ = rw.WriteString(line + "\r\n")
		_ = rw.Flush()
	}
	writeLine("220 MiniFTP ready")

	cwd := "/"
	authed := false
	pendingUser := ""
	rnfrPath := ""
	var restOffset int64
	var pasvLn net.Listener
	protP := false

	openData := func() (net.Conn, error) {
		if pasvLn == nil {
			return nil, errors.New("no passive listener")
		}
		dc, err := pasvLn.Accept()
		_ = pasvLn.Close()
		pasvLn = nil
		if err != nil {
			return nil, err
		}
		if protP && s.tlsConfig != nil {
			tc := tls.Server(dc, s.tlsConfig)
			if err := tc.Handshake(); err != nil {
				_ = dc.Close()
				return nil, err
			}
			return tc, nil
		}
		return dc, nil
	}

	for {
		line, err := rw.ReadString('\n')
		if err != nil {
			if pasvLn != nil {
				_ = pasvLn.Close()
			}
			return
		}
		line = strings.TrimRight(line, "\r\n")
		cmd, arg, _ := strings.Cut(line, " ")
		cmd = strings.ToUpper(cmd)

		switch cmd {
		case "AUTH":
			if strings.ToUpper(arg) == "TLS" && s.tlsConfig != nil {
				writeLine("234 AUTH TLS OK")
				tc := tls.Server(conn, s.tlsConfig)
				if err := tc.Handshake(); err != nil {
					return
				}
				conn = tc
				rw = bufio.NewReadWriter(bufio.NewReader(conn), bufio.NewWriter(conn))
			} else {
				writeLine("502 Unsupported AUTH")
			}
		case "PBSZ":
			writeLine("200 PBSZ=0")
		case "PROT":
			if strings.ToUpper(arg) == "P" {
				protP = true
			}
			writeLine("200 PROT OK")
		case "USER":
			pendingUser = arg
			writeLine("331 Password required")
		case "PASS":
			if pendingUser == s.user && arg == s.pass {
				authed = true
				writeLine("230 Login successful")
			} else {
				writeLine("530 Login incorrect")
			}
		case "SYST":
			writeLine("215 UNIX Type: L8")
		case "FEAT":
			writeLine("211-Features:")
			writeLine(" SIZE")
			writeLine(" REST STREAM")
			writeLine("211 End")
		case "OPTS":
			writeLine("200 OK")
		case "TYPE":
			writeLine("200 Type set")
		case "NOOP":
			writeLine("200 NOOP ok")
		case "PWD":
			writeLine(fmt.Sprintf("257 \"%s\" is current directory", protocol.EncodePath(cwd, s.charset)))
		case "CWD":
			if !authed {
				writeLine("530 Not logged in")
				continue
			}
			decodedArg := protocol.DecodePath(arg, s.charset)
			target := s.resolve(cwd, arg)
			if st, err := os.Stat(target); err == nil && st.IsDir() {
				if strings.HasPrefix(decodedArg, "/") {
					cwd = filepath.ToSlash(filepath.Clean(decodedArg))
				} else {
					cwd = filepath.ToSlash(filepath.Clean(cwd + "/" + decodedArg))
				}
				writeLine("250 Directory changed")
			} else {
				writeLine("550 Not a directory")
			}
		case "CDUP":
			cwd = pathDirSlash(cwd)
			writeLine("250 CDUP command successful")
		case "PASV", "EPSV":
			if pasvLn != nil {
				_ = pasvLn.Close()
			}
			ln, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				writeLine("425 Can't open data connection")
				continue
			}
			pasvLn = ln
			port := ln.Addr().(*net.TCPAddr).Port
			if cmd == "EPSV" {
				writeLine(fmt.Sprintf("229 Entering Extended Passive Mode (|||%d|)", port))
			} else {
				writeLine(fmt.Sprintf("227 Entering Passive Mode (127,0,0,1,%d,%d)", port/256, port%256))
			}
		case "LIST":
			dc, err := openData()
			if err != nil {
				writeLine("425 Can't open data connection")
				continue
			}
			writeLine("150 Here comes the directory listing")
			listArg := strings.TrimSpace(arg)
			if strings.HasPrefix(listArg, "-a ") {
				listArg = strings.TrimSpace(strings.TrimPrefix(listArg, "-a "))
			} else if listArg == "-a" {
				listArg = ""
			}
			target := s.resolve(cwd, listArg)
			entries, _ := os.ReadDir(target)
			for _, e := range entries {
				info, err := e.Info()
				if err != nil {
					continue
				}
				perm := "-rw-r--r--"
				if e.IsDir() {
					perm = "drwxr-xr-x"
				}
				_, _ = fmt.Fprintf(dc, "%s 1 user group %d Jan 02 15:04 %s\r\n", perm, info.Size(), protocol.EncodePath(e.Name(), s.charset))
			}
			_ = dc.Close()
			writeLine("226 Directory send OK")
		case "SIZE":
			st, err := os.Stat(s.resolve(cwd, arg))
			if err != nil {
				writeLine("550 Could not get file size")
			} else {
				writeLine("213 " + strconv.FormatInt(st.Size(), 10))
			}
		case "REST":
			off, _ := strconv.ParseInt(arg, 10, 64)
			restOffset = off
			writeLine("350 Restart position accepted")
		case "RETR":
			dc, err := openData()
			if err != nil {
				writeLine("425 Can't open data connection")
				continue
			}
			f, err := os.Open(s.resolve(cwd, arg))
			if err != nil {
				_ = dc.Close()
				writeLine("550 Failed to open file")
				continue
			}
			if restOffset > 0 {
				_, _ = f.Seek(restOffset, io.SeekStart)
				restOffset = 0
			}
			writeLine("150 Opening BINARY mode data connection")
			_, _ = io.Copy(dc, f)
			_ = f.Close()
			_ = dc.Close()
			writeLine("226 Transfer complete")
		case "STOR":
			dc, err := openData()
			if err != nil {
				writeLine("425 Can't open data connection")
				continue
			}
			p := s.resolve(cwd, arg)
			_ = os.MkdirAll(filepath.Dir(p), 0o755)
			flags := os.O_CREATE | os.O_WRONLY
			if restOffset == 0 {
				flags |= os.O_TRUNC
			}
			f, err := os.OpenFile(p, flags, 0o644)
			if err != nil {
				_ = dc.Close()
				writeLine("550 Cannot open file for write")
				continue
			}
			if restOffset > 0 {
				_, _ = f.Seek(restOffset, io.SeekStart)
				restOffset = 0
			}
			writeLine("150 Ok to send data")
			_, _ = io.Copy(f, dc)
			_ = f.Close()
			_ = dc.Close()
			writeLine("226 Transfer complete")
		case "MKD":
			if err := os.MkdirAll(s.resolve(cwd, arg), 0o755); err != nil {
				writeLine("550 Mkdir failed")
			} else {
				writeLine("257 Directory created")
			}
		case "RNFR":
			rnfrPath = s.resolve(cwd, arg)
			writeLine("350 Ready for RNTO")
		case "RNTO":
			if err := os.Rename(rnfrPath, s.resolve(cwd, arg)); err != nil {
				writeLine("550 Rename failed")
			} else {
				writeLine("250 Rename OK")
			}
		case "DELE":
			if err := os.Remove(s.resolve(cwd, arg)); err != nil {
				writeLine("550 Delete failed")
			} else {
				writeLine("250 Delete OK")
			}
		case "RMD":
			if err := os.Remove(s.resolve(cwd, arg)); err != nil {
				writeLine("550 RMD failed")
			} else {
				writeLine("250 RMD OK")
			}
		case "QUIT":
			writeLine("221 Goodbye")
			return
		default:
			writeLine("502 Command not implemented")
		}
	}
}

func TestFTPClient_Plain_GBK_Resume_And_LogRedaction(t *testing.T) {
	root := t.TempDir()
	host, port, stop := startMiniFTPServer(t, root, nil, model.CharsetGBK, "bob", "my-secret-ftp-pw")
	defer stop()

	var logsMu sync.Mutex
	var logs []model.LogEntry

	c := protocol.NewFTPClient(protocol.DialOptions{
		SessionID: "ftp-tab",
		Site: model.SiteConfig{
			Protocol:    model.ProtocolFTP,
			Host:        host,
			Port:        port,
			Username:    "bob",
			PassiveMode: true,
			Charset:     model.CharsetGBK,
		},
		Secrets: model.SiteSecrets{Password: "my-secret-ftp-pw"},
		LogHook: func(e model.LogEntry) {
			logsMu.Lock()
			logs = append(logs, e)
			logsMu.Unlock()
		},
	})

	if err := c.Connect(context.Background()); err != nil {
		t.Fatalf("FTP Connect failed: %v", err)
	}
	defer c.Close()

	// Verify log redaction
	logsMu.Lock()
	for _, entry := range logs {
		if strings.Contains(entry.Message, "my-secret-ftp-pw") {
			t.Fatalf("FTP log leaked plaintext password: %q", entry.Message)
		}
	}
	logsMu.Unlock()

	// GBK path + upload + REST resume + download
	if err := c.Mkdir(context.Background(), "/中文目录"); err != nil {
		t.Fatalf("Mkdir failed: %v", err)
	}
	remoteFile := "/中文目录/测试.bin"
	w, err := c.OpenWrite(context.Background(), remoteFile, 0)
	if err != nil {
		t.Fatalf("OpenWrite(0) failed: %v", err)
	}
	_, _ = w.Write([]byte("AAAA"))
	if err := w.Close(); err != nil {
		t.Fatalf("Close write(0) failed: %v", err)
	}

	w2, err := c.OpenWrite(context.Background(), remoteFile, 4)
	if err != nil {
		t.Fatalf("OpenWrite(4) failed: %v", err)
	}
	_, _ = w2.Write([]byte("BBBB"))
	if err := w2.Close(); err != nil {
		t.Fatalf("Close write(4) failed: %v", err)
	}

	r, err := c.OpenRead(context.Background(), remoteFile, 4)
	if err != nil {
		t.Fatalf("OpenRead(4) failed: %v", err)
	}
	data, _ := io.ReadAll(r)
	_ = r.Close()
	if !bytes.Equal(data, []byte("BBBB")) {
		t.Fatalf("expected BBBB from offset 4, got %q", string(data))
	}

	entries, err := c.List(context.Background(), "/中文目录")
	if err != nil || len(entries) != 1 || entries[0].Name != "测试.bin" {
		t.Fatalf("List GBK mismatch: entries=%+v err=%v", entries, err)
	}

	if err := c.Remove(context.Background(), "/中文目录", true); err != nil {
		t.Fatalf("Remove recursive failed: %v", err)
	}
}

func TestFTPSClient_ExplicitTLS_SelfSignedSwitch(t *testing.T) {
	root := t.TempDir()
	tlsCfg := generateSelfSignedTLS(t)
	host, port, stop := startMiniFTPServer(t, root, tlsCfg, model.CharsetUTF8, "tlsuser", "tlspass")
	defer stop()

	// 1) Self-signed rejected when AllowInsecureTLS=false
	cStrict := protocol.NewFTPClient(protocol.DialOptions{
		SessionID: "ftps-strict",
		Site: model.SiteConfig{
			Protocol:         model.ProtocolFTPS,
			FTPSMode:         model.FTPSModeExplicit,
			AllowInsecureTLS: false,
			Host:             host,
			Port:             port,
			Username:         "tlsuser",
			PassiveMode:      true,
		},
		Secrets: model.SiteSecrets{Password: "tlspass"},
	})
	if err := cStrict.Connect(context.Background()); err == nil {
		t.Fatalf("expected self-signed cert rejection when AllowInsecureTLS=false")
	}

	// 2) Allowed when AllowInsecureTLS=true
	cInsecure := protocol.NewFTPClient(protocol.DialOptions{
		SessionID: "ftps-allow",
		Site: model.SiteConfig{
			Protocol:         model.ProtocolFTPS,
			FTPSMode:         model.FTPSModeExplicit,
			AllowInsecureTLS: true,
			Host:             host,
			Port:             port,
			Username:         "tlsuser",
			PassiveMode:      true,
		},
		Secrets: model.SiteSecrets{Password: "tlspass"},
	})
	if err := cInsecure.Connect(context.Background()); err != nil {
		t.Fatalf("expected FTPS connect success when AllowInsecureTLS=true: %v", err)
	}
	defer cInsecure.Close()
	if err := cInsecure.Ping(context.Background()); err != nil {
		t.Fatalf("FTPS Ping failed: %v", err)
	}
}

func TestFTPClient_LargeDir_NoLogStorm_Stat_And_Cancel(t *testing.T) {
	root := t.TempDir()
	bigDir := filepath.Join(root, "big")
	subDir := filepath.Join(bigDir, "nested")
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	const fileCount = 1500
	for i := 0; i < fileCount; i++ {
		p := filepath.Join(bigDir, fmt.Sprintf("item_%04d.txt", i))
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatalf("write file: %v", err)
		}
	}

	host, port, stop := startMiniFTPServer(t, root, nil, model.CharsetUTF8, "u", "p")
	defer stop()

	var logsMu sync.Mutex
	var logs []model.LogEntry
	c := protocol.NewFTPClient(protocol.DialOptions{
		SessionID: "ftp-big",
		Site: model.SiteConfig{
			Protocol:    model.ProtocolFTP,
			Host:        host,
			Port:        port,
			Username:    "u",
			PassiveMode: true,
		},
		Secrets: model.SiteSecrets{Password: "p"},
		LogHook: func(e model.LogEntry) {
			logsMu.Lock()
			logs = append(logs, e)
			logsMu.Unlock()
		},
	})
	if err := c.Connect(context.Background()); err != nil {
		t.Fatalf("Connect failed: %v", err)
	}
	defer c.Close()

	logsMu.Lock()
	logsBeforeList := len(logs)
	logsMu.Unlock()

	entries, err := c.ListWithProgress(context.Background(), "/big", nil)
	if err != nil {
		t.Fatalf("ListWithProgress failed: %v", err)
	}
	if len(entries) != fileCount+1 {
		t.Fatalf("expected %d entries, got %d", fileCount+1, len(entries))
	}

	logsMu.Lock()
	listLogDelta := len(logs) - logsBeforeList
	logsMu.Unlock()
	if listLogDelta > 5 {
		t.Fatalf("expected <= 5 summary logs for %d-entry LIST, got %d (log storm!)", fileCount, listLogDelta)
	}

	// Verify Stat differentiates dir vs file without MLST (miniFTPServer responds 213 to SIZE on dirs!)
	dirSt, err := c.Stat(context.Background(), "/big/nested")
	if err != nil || !dirSt.IsDir {
		t.Fatalf("expected /big/nested Stat IsDir=true, got st=%+v err=%v", dirSt, err)
	}
	fileSt, err := c.Stat(context.Background(), "/big/item_0001.txt")
	if err != nil || fileSt.IsDir || fileSt.Size != 1 {
		t.Fatalf("expected /big/item_0001.txt Stat file size=1, got st=%+v err=%v", fileSt, err)
	}
	if _, err := c.Stat(context.Background(), "/big/does_not_exist.txt"); err == nil {
		t.Fatalf("expected Stat error for missing path")
	}

	// Verify already-canceled context aborts ListWithProgress immediately
	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := c.ListWithProgress(canceledCtx, "/big", nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
}
