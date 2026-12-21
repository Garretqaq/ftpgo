package protocol

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"ftpgo/internal/model"

	"github.com/google/uuid"
	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
)

type SFTPClient struct {
	opts DialOptions

	mu         sync.Mutex
	sshClient  *ssh.Client
	sftpClient *sftp.Client
	agentConn  net.Conn
}

func NewSFTPClient(opts DialOptions) *SFTPClient {
	return &SFTPClient{opts: opts}
}

func (c *SFTPClient) log(level model.LogLevel, msg string) {
	if c.opts.LogHook == nil {
		return
	}
	c.opts.LogHook(model.LogEntry{
		ID:        uuid.NewString(),
		SessionID: c.opts.SessionID,
		Timestamp: time.Now(),
		Level:     level,
		Protocol:  string(model.ProtocolSFTP),
		Message:   msg,
	})
}

func (c *SFTPClient) buildAuthMethods() ([]ssh.AuthMethod, error) {
	var methods []ssh.AuthMethod
	switch c.opts.Site.AuthType {
	case model.AuthPrivateKey:
		if c.opts.Site.PrivateKeyPath == "" {
			return nil, model.NewAppError("PRIVATE_KEY_REQUIRED", "private key path is empty")
		}
		keyBytes, err := os.ReadFile(c.opts.Site.PrivateKeyPath)
		if err != nil {
			return nil, model.NewAppError("PRIVATE_KEY_READ_FAILED", err.Error())
		}
		var signer ssh.Signer
		if c.opts.Secrets.Passphrase != "" {
			signer, err = ssh.ParsePrivateKeyWithPassphrase(keyBytes, []byte(c.opts.Secrets.Passphrase))
		} else {
			signer, err = ssh.ParsePrivateKey(keyBytes)
		}
		if err != nil {
			return nil, model.NewAppError("PRIVATE_KEY_PARSE_FAILED", err.Error())
		}
		methods = append(methods, ssh.PublicKeys(signer))
	case model.AuthSSHAgent:
		sock := os.Getenv("SSH_AUTH_SOCK")
		if sock == "" {
			return nil, model.NewAppError("SSH_AGENT_UNAVAILABLE", "SSH_AUTH_SOCK is not set")
		}
		conn, err := net.Dial("unix", sock)
		if err != nil {
			return nil, model.NewAppError("SSH_AGENT_UNAVAILABLE", err.Error())
		}
		c.agentConn = conn
		methods = append(methods, ssh.PublicKeysCallback(agent.NewClient(conn).Signers))
	default:
		if c.opts.Secrets.Password != "" {
			methods = append(methods, ssh.Password(c.opts.Secrets.Password))
			methods = append(methods, ssh.KeyboardInteractive(func(_, _ string, questions []string, _ []bool) ([]string, error) {
				answers := make([]string, len(questions))
				for i := range questions {
					answers[i] = c.opts.Secrets.Password
				}
				return answers, nil
			}))
		}
	}
	return methods, nil
}

func (c *SFTPClient) hostKeyCallback(ctx context.Context) ssh.HostKeyCallback {
	return func(hostname string, remote net.Addr, key ssh.PublicKey) error {
		fp := ssh.FingerprintSHA256(key)
		alg := key.Type()

		if c.opts.KnownHosts != nil {
			status, err := c.opts.KnownHosts.Check(c.opts.Site.Host, c.opts.Site.Port, alg, fp)
			if err != nil {
				return err
			}
			switch status {
			case model.HostKeyMatch:
				return nil
			case model.HostKeyMismatch:
				if c.opts.HostKeyHook != nil {
					_, _ = c.opts.HostKeyHook.VerifyHostKey(ctx, model.HostKeyPrompt{
						PromptID:    uuid.NewString(),
						SessionID:   c.opts.SessionID,
						Host:        c.opts.Site.Host,
						Port:        c.opts.Site.Port,
						Algorithm:   alg,
						Fingerprint: fp,
						IsChanged:   true,
					})
				}
				return model.NewAppError("HOST_KEY_MISMATCH", fmt.Sprintf("host key changed for %s:%d (%s)", c.opts.Site.Host, c.opts.Site.Port, fp))
			case model.HostKeyUnknown:
				if c.opts.HostKeyHook == nil {
					return model.NewAppError("HOST_KEY_UNTRUSTED", "host key verification hook unavailable")
				}
				trust, err := c.opts.HostKeyHook.VerifyHostKey(ctx, model.HostKeyPrompt{
					PromptID:    uuid.NewString(),
					SessionID:   c.opts.SessionID,
					Host:        c.opts.Site.Host,
					Port:        c.opts.Site.Port,
					Algorithm:   alg,
					Fingerprint: fp,
					IsChanged:   false,
				})
				if err != nil {
					return err
				}
				if !trust {
					return model.NewAppError("HOST_KEY_REJECTED", "user rejected unknown host key")
				}
				return c.opts.KnownHosts.Trust(c.opts.Site.Host, c.opts.Site.Port, alg, fp)
			}
		}
		return nil
	}
}

func (c *SFTPClient) Connect(ctx context.Context) error {
	authMethods, err := c.buildAuthMethods()
	if err != nil {
		return err
	}
	port := c.opts.Site.Port
	if port <= 0 {
		port = 22
	}
	addr := net.JoinHostPort(c.opts.Site.Host, strconv.Itoa(port))
	c.log(model.LogInfo, fmt.Sprintf("Connecting SFTP %s@%s", c.opts.Site.Username, addr))

	cfg := &ssh.ClientConfig{
		User:            c.opts.Site.Username,
		Auth:            authMethods,
		HostKeyCallback: c.hostKeyCallback(ctx),
		Timeout:         15 * time.Second,
	}

	dialer := &net.Dialer{Timeout: 15 * time.Second}
	conn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		if c.agentConn != nil {
			_ = c.agentConn.Close()
			c.agentConn = nil
		}
		c.log(model.LogError, "Dial failed: "+err.Error())
		return model.NewAppError("CONNECT_FAILED", err.Error())
	}

	sshConn, chans, reqs, err := ssh.NewClientConn(conn, addr, cfg)
	if err != nil {
		_ = conn.Close()
		if c.agentConn != nil {
			_ = c.agentConn.Close()
			c.agentConn = nil
		}
		c.log(model.LogError, "SSH handshake failed: "+err.Error())
		var appErr *model.AppError
		if errors.As(err, &appErr) {
			return appErr
		}
		if strings.Contains(err.Error(), "unable to authenticate") {
			return model.NewAppError("AUTH_FAILED", err.Error())
		}
		return model.NewAppError("CONNECT_FAILED", err.Error())
	}

	sshClient := ssh.NewClient(sshConn, chans, reqs)
	sftpClient, err := sftp.NewClient(sshClient)
	if err != nil {
		_ = sshClient.Close()
		if c.agentConn != nil {
			_ = c.agentConn.Close()
			c.agentConn = nil
		}
		c.log(model.LogError, "SFTP subsystem failed: "+err.Error())
		return model.NewAppError("CONNECT_FAILED", err.Error())
	}

	c.mu.Lock()
	c.sshClient = sshClient
	c.sftpClient = sftpClient
	c.mu.Unlock()
	c.log(model.LogInfo, "SFTP connected")
	return nil
}

func (c *SFTPClient) client() (*sftp.Client, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.sftpClient == nil {
		return nil, model.NewAppError("NOT_CONNECTED", "sftp client not connected")
	}
	return c.sftpClient, nil
}

func (c *SFTPClient) Close() error {
	c.mu.Lock()
	sc := c.sftpClient
	sh := c.sshClient
	ag := c.agentConn
	c.sftpClient = nil
	c.sshClient = nil
	c.agentConn = nil
	c.mu.Unlock()

	var err error
	if sc != nil {
		err = sc.Close()
	}
	if sh != nil {
		if e := sh.Close(); e != nil && err == nil {
			err = e
		}
	}
	if ag != nil {
		_ = ag.Close()
	}
	return err
}

func (c *SFTPClient) Ping(ctx context.Context) error {
	sc, err := c.client()
	if err != nil {
		return err
	}
	_, err = sc.Getwd()
	return err
}

// Capabilities describes SFTP guarantees: chmod, seek based resume, and POSIX rename.
func (c *SFTPClient) Capabilities() model.Capabilities {
	return model.Capabilities{
		Chmod:          true,
		DownloadResume: true,
		UploadResume:   true,
		AtomicRename:   true,
	}
}

func (c *SFTPClient) encode(p string) string { return EncodePath(p, c.opts.Site.Charset) }
func (c *SFTPClient) decode(p string) string { return DecodePath(p, c.opts.Site.Charset) }

const maxSymlinkResolvePerList = 64

func (c *SFTPClient) List(ctx context.Context, remotePath string) ([]model.Entry, error) {
	return c.ListWithProgress(ctx, remotePath, nil)
}

func (c *SFTPClient) ListWithProgress(ctx context.Context, remotePath string, onProgress func(loaded int)) ([]model.Entry, error) {
	sc, err := c.client()
	if err != nil {
		return nil, err
	}
	if remotePath == "" {
		wd, err := sc.Getwd()
		if err == nil && wd != "" {
			remotePath = wd
		} else {
			remotePath = "/"
		}
	}
	infos, err := sc.ReadDir(c.encode(remotePath))
	if err != nil {
		return nil, classifyError(err)
	}

	type sortItem struct {
		entry model.Entry
		lower string
	}
	items := make([]sortItem, 0, len(infos))
	symlinkResolved := 0

	for idx, info := range infos {
		if ctx != nil && idx%2000 == 0 {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
		}
		if onProgress != nil && idx > 0 && idx%2000 == 0 {
			onProgress(idx)
		}
		name := c.decode(info.Name())
		if name == "." || name == ".." {
			continue
		}
		isDir := info.IsDir()
		isLink := info.Mode()&os.ModeSymlink != 0
		full := path.Join(remotePath, name)
		if isLink && symlinkResolved < maxSymlinkResolvePerList {
			symlinkResolved++
			if st, statErr := sc.Stat(c.encode(full)); statErr == nil {
				isDir = st.IsDir()
			}
		}
		items = append(items, sortItem{
			entry: model.Entry{
				Name:    name,
				Path:    full,
				IsDir:   isDir,
				IsLink:  isLink,
				Size:    info.Size(),
				ModTime: info.ModTime(),
				Mode:    fmt.Sprintf("%04o", info.Mode().Perm()),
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
	return entries, nil
}

func (c *SFTPClient) Stat(ctx context.Context, remotePath string) (*model.Entry, error) {
	sc, err := c.client()
	if err != nil {
		return nil, err
	}
	info, err := sc.Stat(c.encode(remotePath))
	if err != nil {
		return nil, classifyError(err)
	}
	return &model.Entry{
		Name:    path.Base(remotePath),
		Path:    remotePath,
		IsDir:   info.IsDir(),
		Size:    info.Size(),
		ModTime: info.ModTime(),
		Mode:    fmt.Sprintf("%04o", info.Mode().Perm()),
	}, nil
}

func (c *SFTPClient) Mkdir(ctx context.Context, remotePath string) error {
	sc, err := c.client()
	if err != nil {
		return err
	}
	c.log(model.LogCommand, "MKDIR "+remotePath)
	return classifyError(sc.MkdirAll(c.encode(remotePath)))
}

func (c *SFTPClient) Rename(ctx context.Context, oldPath, newPath string) error {
	sc, err := c.client()
	if err != nil {
		return err
	}
	c.log(model.LogCommand, fmt.Sprintf("RENAME %s -> %s", oldPath, newPath))
	return classifyError(sc.Rename(c.encode(oldPath), c.encode(newPath)))
}

func (c *SFTPClient) Remove(ctx context.Context, remotePath string, recursive bool) error {
	sc, err := c.client()
	if err != nil {
		return err
	}
	c.log(model.LogCommand, "REMOVE "+remotePath)
	enc := c.encode(remotePath)
	info, err := sc.Lstat(enc)
	if err != nil {
		return classifyError(err)
	}
	if !info.IsDir() || !recursive {
		return classifyError(sc.Remove(enc))
	}
	entries, err := sc.ReadDir(enc)
	if err != nil {
		return classifyError(err)
	}
	for _, entry := range entries {
		child := path.Join(remotePath, c.decode(entry.Name()))
		if err := c.Remove(ctx, child, true); err != nil {
			return err
		}
	}
	return sc.RemoveDirectory(enc)
}

func (c *SFTPClient) Chmod(ctx context.Context, remotePath string, mode uint32) error {
	sc, err := c.client()
	if err != nil {
		return err
	}
	c.log(model.LogCommand, fmt.Sprintf("CHMOD %04o %s", mode, remotePath))
	return classifyError(sc.Chmod(c.encode(remotePath), os.FileMode(mode)))
}

func (c *SFTPClient) OpenRead(ctx context.Context, remotePath string, offset int64) (io.ReadCloser, error) {
	sc, err := c.client()
	if err != nil {
		return nil, err
	}
	f, err := sc.Open(c.encode(remotePath))
	if err != nil {
		return nil, classifyError(err)
	}
	if offset > 0 {
		if _, err := f.Seek(offset, io.SeekStart); err != nil {
			_ = f.Close()
			return nil, err
		}
	}
	return f, nil
}

func (c *SFTPClient) OpenWrite(ctx context.Context, remotePath string, offset int64) (io.WriteCloser, error) {
	sc, err := c.client()
	if err != nil {
		return nil, err
	}
	enc := c.encode(remotePath)
	if dir := path.Dir(remotePath); dir != "." && dir != "/" {
		_ = sc.MkdirAll(c.encode(dir))
	}
	var flags int
	if offset > 0 {
		flags = os.O_WRONLY | os.O_CREATE
	} else {
		flags = os.O_WRONLY | os.O_CREATE | os.O_TRUNC
	}
	f, err := sc.OpenFile(enc, flags)
	if err != nil {
		return nil, classifyError(err)
	}
	if offset > 0 {
		if _, err := f.Seek(offset, io.SeekStart); err != nil {
			_ = f.Close()
			return nil, err
		}
	}
	return f, nil
}
