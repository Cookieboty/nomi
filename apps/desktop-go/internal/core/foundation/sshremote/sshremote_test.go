package sshremote

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/security"
	"golang.org/x/crypto/ssh"
)

func TestURIParsingAndContainment(t *testing.T) {
	u, err := FormatURI("Example.COM", "ubuntu", 22, "/srv/app/")
	if err != nil {
		t.Fatal(err)
	}
	if u != "ssh://ubuntu@example.com/srv/app" {
		t.Fatalf("unexpected canonical URI: %q", u)
	}
	if !InsideURI("ssh://ubuntu@EXAMPLE.COM:22/srv/app/src/main.go", u) {
		t.Fatal("expected nested URI to be inside parent")
	}
	if InsideURI("ssh://ubuntu@example.com/srv/app2", u) {
		t.Fatal("sibling prefix must not be treated as inside")
	}
	if InsideURI("ssh://other@example.com/srv/app/src", u) {
		t.Fatal("different user must not be treated as inside")
	}
	if !IsBroadRemotePath("/", "/home/ubuntu") || !IsBroadRemotePath("/home/ubuntu", "/home/ubuntu") || !IsBroadRemotePath("/etc", "/home/ubuntu") {
		t.Fatal("expected broad paths to be rejected")
	}
	if IsBroadRemotePath("/home/ubuntu/work/app", "/home/ubuntu") {
		t.Fatal("normal project folder must be allowed")
	}
	if IsSensitiveRemotePath("/home/ubuntu/app/.ssh/id_rsa") == "" || IsSensitiveRemotePath("/home/ubuntu/app/.env") == "" {
		t.Fatal("expected sensitive paths to be flagged")
	}
	if IsSensitiveRemotePath("/home/ubuntu/app/.env.example") != "" {
		t.Fatal(".env.example should be allowed")
	}

	cases := []struct {
		in         string
		user, host string
		port       int
	}{
		{"example.com", "", "example.com", 0},
		{"ubuntu@10.0.0.5:2222", "ubuntu", "10.0.0.5", 2222},
		{"ssh -p 2200 deploy@srv.local", "deploy", "srv.local", 2200},
		{"[::1]:2222", "", "::1", 2222},
		{"ssh://dev@box.internal:2222/work/repo", "dev", "box.internal", 2222},
	}
	for _, tc := range cases {
		gu, gh, gp := ParseHostSpec(tc.in)
		if gu != tc.user || gh != tc.host || gp != tc.port {
			t.Fatalf("ParseHostSpec(%q) = (%q,%q,%d), want (%q,%q,%d)", tc.in, gu, gh, gp, tc.user, tc.host, tc.port)
		}
	}
}

func TestSSHConfigParser(t *testing.T) {
	home := t.TempDir()
	sshDir := filepath.Join(home, ".ssh")
	if err := os.MkdirAll(sshDir, 0o700); err != nil {
		t.Fatal(err)
	}
	cfg := `
Host prod-api
  HostName 192.168.10.20
  User deploy
  IdentityFile ~/.ssh/id_prod

Host *
  User defaultuser
  Port 22022
`
	if err := os.WriteFile(filepath.Join(sshDir, "config"), []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	hosts := ListConfigHosts(home)
	if len(hosts) != 1 || hosts[0].Alias != "prod-api" {
		t.Fatalf("unexpected hosts: %+v", hosts)
	}
	if hosts[0].HostName != "192.168.10.20" || hosts[0].User != "deploy" || hosts[0].Port != 22022 {
		t.Fatalf("wildcard port/fields not merged properly: %+v", hosts[0])
	}
}

func TestSecretsRoundTrip(t *testing.T) {
	security.UseMockKeyring()
	if err := SaveCredentials("p_test", Credentials{Password: "s3cret", Passphrase: "pp"}); err != nil {
		t.Fatal(err)
	}
	got, err := LoadCredentials("p_test")
	if err != nil {
		t.Fatal(err)
	}
	if got.Password != "s3cret" || got.Passphrase != "pp" {
		t.Fatalf("unexpected creds: %+v", got)
	}
	if err := DeleteCredentials("p_test"); err != nil {
		t.Fatal(err)
	}
	got, err = LoadCredentials("p_test")
	if err != nil || got.Password != "" {
		t.Fatalf("expected deleted creds, got %+v err=%v", got, err)
	}
}

func TestKnownHostsTOFUAndMismatch(t *testing.T) {
	home := t.TempDir()
	ud := t.TempDir()
	store := newKnownHostsStore(home, ud)
	cb := store.hostKeyCallback()

	_, priv1, _ := ed25519.GenerateKey(rand.Reader)
	s1, _ := ssh.NewSignerFromKey(priv1)
	_, priv2, _ := ed25519.GenerateKey(rand.Reader)
	s2, _ := ssh.NewSignerFromKey(priv2)
	addr := &net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: 2222}

	if err := cb("127.0.0.1:2222", addr, s1.PublicKey()); err != nil {
		t.Fatalf("first TOFU connect failed: %v", err)
	}
	if err := cb("127.0.0.1:2222", addr, s1.PublicKey()); err != nil {
		t.Fatalf("repeat matching key failed: %v", err)
	}
	if err := cb("127.0.0.1:2222", addr, s2.PublicKey()); err == nil {
		t.Fatal("expected mismatch error for changed host key")
	}
}

type fakeSSHServer struct {
	addr     string
	ln       net.Listener
	mu       sync.Mutex
	files    map[string][]byte
	hostKey  ssh.Signer
	password string
	closed   chan struct{}
}

func startFakeSSHServer(t *testing.T, password string) *fakeSSHServer {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	hostKey, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	srv := &fakeSSHServer{
		files:    map[string][]byte{"/srv/app/README.md": []byte("hello remote")},
		hostKey:  hostKey,
		password: password,
		closed:   make(chan struct{}),
	}
	cfg := &ssh.ServerConfig{
		PasswordCallback: func(c ssh.ConnMetadata, pass []byte) (*ssh.Permissions, error) {
			if string(pass) == srv.password {
				return nil, nil
			}
			return nil, fmt.Errorf("bad password")
		},
	}
	cfg.AddHostKey(hostKey)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv.ln = ln
	srv.addr = ln.Addr().String()
	go func() {
		defer close(srv.closed)
		for {
			nConn, err := ln.Accept()
			if err != nil {
				return
			}
			go srv.handleConn(nConn, cfg)
		}
	}()
	t.Cleanup(func() {
		_ = ln.Close()
		<-srv.closed
	})
	return srv
}

func (s *fakeSSHServer) handleConn(nConn net.Conn, cfg *ssh.ServerConfig) {
	sConn, chans, reqs, err := ssh.NewServerConn(nConn, cfg)
	if err != nil {
		_ = nConn.Close()
		return
	}
	defer sConn.Close()

	go func() {
		for req := range reqs {
			switch req.Type {
			case "tcpip-forward":
				var payload struct {
					BindAddr string
					BindPort uint32
				}
				_ = ssh.Unmarshal(req.Payload, &payload)
				ln, err := net.Listen("tcp", net.JoinHostPort(payload.BindAddr, fmt.Sprintf("%d", payload.BindPort)))
				if err != nil {
					if req.WantReply {
						_ = req.Reply(false, nil)
					}
					continue
				}
				port := uint32(ln.Addr().(*net.TCPAddr).Port)
				if req.WantReply {
					var resp [4]byte
					binary.BigEndian.PutUint32(resp[:], port)
					_ = req.Reply(true, resp[:])
				}
				go func() {
					defer ln.Close()
					for {
						c, err := ln.Accept()
						if err != nil {
							return
						}
						go func(rc net.Conn) {
							defer rc.Close()
							type openPayload struct {
								Addr       string
								Port       uint32
								OriginAddr string
								OriginPort uint32
							}
							ch, creqs, err := sConn.OpenChannel("forwarded-tcpip", ssh.Marshal(openPayload{
								Addr: payload.BindAddr, Port: port, OriginAddr: "127.0.0.1", OriginPort: 50000,
							}))
							if err != nil {
								return
							}
							defer ch.Close()
							go ssh.DiscardRequests(creqs)
							var wg sync.WaitGroup
							wg.Add(2)
							go func() { defer wg.Done(); _, _ = io.Copy(ch, rc) }()
							go func() { defer wg.Done(); _, _ = io.Copy(rc, ch) }()
							wg.Wait()
						}(c)
					}
				}()
			default:
				if req.WantReply {
					_ = req.Reply(true, nil)
				}
			}
		}
	}()

	for newCh := range chans {
		if newCh.ChannelType() != "session" {
			_ = newCh.Reject(ssh.UnknownChannelType, "unsupported")
			continue
		}
		ch, sreqs, err := newCh.Accept()
		if err != nil {
			continue
		}
		go s.handleSession(ch, sreqs)
	}
}

func (s *fakeSSHServer) handleSession(ch ssh.Channel, reqs <-chan *ssh.Request) {
	defer ch.Close()
	sendExit := func(code uint32) {
		var buf [4]byte
		binary.BigEndian.PutUint32(buf[:], code)
		_, _ = ch.SendRequest("exit-status", false, buf[:])
	}
	for req := range reqs {
		switch req.Type {
		case "pty-req", "window-change":
			if req.WantReply {
				_ = req.Reply(true, nil)
			}
		case "exec":
			var p struct{ Cmd string }
			_ = ssh.Unmarshal(req.Payload, &p)
			if req.WantReply {
				_ = req.Reply(true, nil)
			}
			cmd := p.Cmd
			switch {
			case strings.Contains(cmd, "uname -s"):
				_, _ = io.WriteString(ch, "Linux\n/home/dev\n")
				sendExit(0)
			case strings.HasPrefix(cmd, "cat -- "):
				s.mu.Lock()
				data := s.files["/srv/app/README.md"]
				s.mu.Unlock()
				_, _ = ch.Write(data)
				sendExit(0)
			case strings.Contains(cmd, "MISSING"):
				_, _ = io.WriteString(ch, "f\t0\t12\t1700000000000.000\t644\n")
				sendExit(0)
			case strings.Contains(cmd, ".nomi-tmp-"):
				data, _ := io.ReadAll(ch)
				s.mu.Lock()
				s.files["/srv/app/README.md"] = bytes.Clone(data)
				s.mu.Unlock()
				sendExit(0)
			case strings.Contains(cmd, "echo-cli"):
				line, _ := io.ReadAll(ch)
				_, _ = io.WriteString(ch, "ECHO:"+string(line))
				sendExit(0)
			default:
				_, _ = io.WriteString(ch, "/srv/app\nd\tsrc\nf\tREADME.md\n")
				sendExit(0)
			}
			return
		default:
			if req.WantReply {
				_ = req.Reply(false, nil)
			}
		}
	}
}

func TestEndToEndSSHManager(t *testing.T) {
	security.UseMockKeyring()
	srv := startFakeSSHServer(t, "pass123")
	_, portStr, _ := net.SplitHostPort(srv.addr)
	var port int
	_, _ = fmt.Sscanf(portStr, "%d", &port)

	mgr := NewManager(t.TempDir())
	mgr.hostKeyOverride = ssh.InsecureIgnoreHostKey()
	defer mgr.CloseAll()

	cfg := Config{Host: "127.0.0.1", Port: port, User: "dev", AuthKind: AuthPassword}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// 1. TestConnection
	tr := mgr.TestConnection(ctx, cfg, Credentials{Password: "pass123"}, "")
	if !tr.OK || tr.Platform != "Linux" || tr.HomeDir != "/home/dev" {
		t.Fatalf("unexpected TestConnection: %+v", tr)
	}

	// 2. ListDirWithConfig
	ld := mgr.ListDirWithConfig(ctx, cfg, Credentials{Password: "pass123"}, "", "/srv/app")
	if !ld.OK || ld.Path != "/srv/app" || len(ld.Entries) != 2 || !ld.Entries[0].IsDir {
		t.Fatalf("unexpected ListDir: %+v", ld)
	}

	// 3. Pooled project ReadFile / WriteFileAtomic / Stat
	if err := SaveCredentials("p_1", Credentials{Password: "pass123"}); err != nil {
		t.Fatal(err)
	}
	mgr.SetProjectResolver(func(id string) (Config, string, bool) {
		if id == "p_1" {
			return cfg, fmt.Sprintf("ssh://dev@127.0.0.1:%d/srv/app", port), true
		}
		return Config{}, "", false
	})
	data, _, err := mgr.ReadFile(ctx, "p_1", "/srv/app/README.md", 1024)
	if err != nil || string(data) != "hello remote" {
		t.Fatalf("ReadFile got %q err=%v", data, err)
	}
	if err := mgr.WriteFileAtomic(ctx, "p_1", "/srv/app/README.md", []byte("updated!"), 0o644, false, false); err != nil {
		t.Fatal(err)
	}
	data, _, err = mgr.ReadFile(ctx, "p_1", "/srv/app/README.md", 1024)
	if err != nil || string(data) != "updated!" {
		t.Fatalf("ReadFile after write got %q err=%v", data, err)
	}

	// 4. Reverse loopback tunnel (simulating local gateway)
	localGW := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "gateway-ok")
	}))
	defer localGW.Close()
	localAddr := strings.TrimPrefix(localGW.URL, "http://")

	pc, err := mgr.acquireProject(ctx, "p_1")
	if err != nil {
		t.Fatal(err)
	}
	remoteAddr, err := pc.EnsureReverseForward(localAddr)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.Get("http://" + remoteAddr)
	if err != nil {
		t.Fatalf("reverse forward HTTP failed: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if string(body) != "gateway-ok" {
		t.Fatalf("unexpected proxied body: %q", body)
	}

	// 5. SpawnChild streams stdin/stdout
	child, err := mgr.SpawnChild(ctx, SpawnChildOptions{
		ProjectID: "p_1",
		RemoteCwd: "/srv/app",
		Command:   "echo-cli",
		Env:       map[string]string{"NOMI_GW": localGW.URL},
	})
	if err != nil {
		t.Fatal(err)
	}
	var outBuf bytes.Buffer
	var outMu sync.Mutex
	done := make(chan *int, 1)
	child.OnStdout(func(s string) {
		outMu.Lock()
		outBuf.WriteString(s)
		outMu.Unlock()
	})
	child.OnClose(func(code *int, _ string) {
		done <- code
	})
	child.Stdin().Write("ping\n")
	child.Stdin().End()
	code := <-done
	if code == nil || *code != 0 {
		t.Fatalf("unexpected child exit code: %v", code)
	}
	outMu.Lock()
	gotOut := outBuf.String()
	outMu.Unlock()
	if gotOut != "ECHO:ping\n" {
		t.Fatalf("unexpected child stdout: %q", gotOut)
	}
}
