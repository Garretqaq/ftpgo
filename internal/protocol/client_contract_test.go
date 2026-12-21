package protocol_test

import (
	"context"
	"errors"
	"io"
	"path"
	"testing"

	"ftpgo/internal/model"
	"ftpgo/internal/protocol"
	"ftpgo/internal/store"
)

// contractCase runs the shared protocol.Client contract against any adapter.
type contractCase struct {
	name        string
	root        string
	expectChmod bool
	newClient   func(t *testing.T) protocol.Client
}

// TestProtocolContract_AllAdapters is the single contract every adapter must
// satisfy. Protocol specific behaviour belongs in the adapter's own tests; this
// test only covers the unified surface.
func TestProtocolContract_AllAdapters(t *testing.T) {
	sftpRoot := t.TempDir()
	sftpSigner := generateSSHSigner(t)
	sftpHost, sftpPort, stopSFTP := startTestSFTPServer(t, sftpRoot, sftpSigner, "contract", "contract")
	defer stopSFTP()

	ftpRoot := t.TempDir()
	ftpHost, ftpPort, stopFTP := startMiniFTPServer(t, ftpRoot, nil, model.CharsetUTF8, "contract", "contract")
	defer stopFTP()

	_, davServer := newMiniWebDAV(t, "", "", "")
	defer davServer.Close()

	cases := []contractCase{
		{
			name:        "ftp",
			root:        "/",
			expectChmod: false,
			newClient: func(t *testing.T) protocol.Client {
				return protocol.NewFTPClient(protocol.DialOptions{
					SessionID: "contract-ftp",
					Site: model.SiteConfig{
						Protocol:    model.ProtocolFTP,
						Host:        ftpHost,
						Port:        ftpPort,
						Username:    "contract",
						PassiveMode: true,
						Charset:     model.CharsetUTF8,
					},
					Secrets: model.SiteSecrets{Password: "contract"},
				})
			},
		},
		{
			name:        "sftp",
			root:        "",
			expectChmod: true,
			newClient: func(t *testing.T) protocol.Client {
				return protocol.NewSFTPClient(protocol.DialOptions{
					SessionID: "contract-sftp",
					Site: model.SiteConfig{
						Protocol: model.ProtocolSFTP,
						Host:     sftpHost,
						Port:     sftpPort,
						Username: "contract",
						AuthType: model.AuthPassword,
						Charset:  model.CharsetUTF8,
					},
					Secrets:    model.SiteSecrets{Password: "contract"},
					KnownHosts: store.NewKnownHostsStore(t.TempDir()),
					HostKeyHook: hookFunc(func(context.Context, model.HostKeyPrompt) (bool, error) {
						return true, nil
					}),
				})
			},
		},
		{
			name:        "webdav",
			root:        "/",
			expectChmod: false,
			newClient: func(t *testing.T) protocol.Client {
				return protocol.NewWebDAVClient(protocol.DialOptions{
					SessionID: "contract-dav",
					Site:      webdavSite(davServer.URL + "/dav/"),
				})
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			c := tc.newClient(t)
			if err := c.Connect(ctx); err != nil {
				t.Fatalf("Connect failed: %v", err)
			}
			defer c.Close()

			caps := c.Capabilities()
			if caps.Chmod != tc.expectChmod {
				t.Fatalf("unexpected Chmod capability: %+v", caps)
			}

			dir := path.Join(tc.root, "contract", "sub")
			if err := c.Mkdir(ctx, dir); err != nil {
				t.Fatalf("Mkdir failed: %v", err)
			}
			file := path.Join(dir, "payload.bin")

			w, err := c.OpenWrite(ctx, file, 0)
			if err != nil {
				t.Fatalf("OpenWrite(0) failed: %v", err)
			}
			if _, err := w.Write([]byte("abcd")); err != nil {
				t.Fatalf("write failed: %v", err)
			}
			if err := w.Close(); err != nil {
				t.Fatalf("close write failed: %v", err)
			}

			w2, err := c.OpenWrite(ctx, file, 4)
			if caps.UploadResume {
				if err != nil {
					t.Fatalf("OpenWrite(4) failed: %v", err)
				}
				if _, err := w2.Write([]byte("efgh")); err != nil {
					t.Fatalf("resume write failed: %v", err)
				}
				if err := w2.Close(); err != nil {
					t.Fatalf("resume close failed: %v", err)
				}
			} else if !errors.Is(err, model.ErrUnsupportedOperation) {
				t.Fatalf("expected ErrUnsupportedOperation for offset upload, got %v", err)
			}

			st, err := c.Stat(ctx, file)
			if err != nil {
				t.Fatalf("Stat failed: %v", err)
			}
			wantSize := int64(4)
			if caps.UploadResume {
				wantSize = 8
			}
			if st.Size != wantSize || st.IsDir {
				t.Fatalf("unexpected stat: %+v (want size %d)", st, wantSize)
			}

			entries, err := c.List(ctx, dir)
			if err != nil {
				t.Fatalf("List failed: %v", err)
			}
			if len(entries) != 1 || entries[0].Name != "payload.bin" {
				t.Fatalf("unexpected listing: %+v", entries)
			}

			readOffset := int64(4)
			wantTail := "efgh"
			if !caps.UploadResume {
				readOffset = 2
				wantTail = "cd"
			}
			r, err := c.OpenRead(ctx, file, readOffset)
			if err != nil {
				t.Fatalf("OpenRead(%d) failed: %v", readOffset, err)
			}
			tail, _ := io.ReadAll(r)
			_ = r.Close()
			if string(tail) != wantTail {
				t.Fatalf("expected tail %q, got %q", wantTail, string(tail))
			}

			renamed := path.Join(dir, "renamed.bin")
			if err := c.Rename(ctx, file, renamed); err != nil {
				t.Fatalf("Rename failed: %v", err)
			}

			if caps.Chmod {
				if err := c.Chmod(ctx, renamed, 0o640); err != nil {
					t.Fatalf("Chmod failed: %v", err)
				}
			} else if err := c.Chmod(ctx, renamed, 0o640); !errors.Is(err, model.ErrUnsupportedOperation) {
				t.Fatalf("expected ErrUnsupportedOperation from Chmod, got %v", err)
			}

			if err := c.Ping(ctx); err != nil {
				t.Fatalf("Ping failed: %v", err)
			}
			if err := c.Remove(ctx, path.Join(tc.root, "contract"), true); err != nil {
				t.Fatalf("Remove recursive failed: %v", err)
			}
			if _, err := c.Stat(ctx, dir); !errors.Is(err, model.ErrNotFound) && err == nil {
				t.Fatalf("expected Stat to fail after Remove")
			}
		})
	}
}
