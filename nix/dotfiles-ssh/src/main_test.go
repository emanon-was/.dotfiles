package main

import (
	"bufio"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/rsa"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"filippo.io/age"
	"golang.org/x/crypto/ssh"
	"golang.org/x/sys/unix"
)

func TestMain(m *testing.M) {
	if os.Getenv("DOTFILES_ASKPASS") != "" || os.Args[0] == "askpassd" || len(os.Args) > 1 && (os.Args[1] == "--skill" || os.Args[1] == "askpass") {
		main()
		return
	}
	os.Exit(m.Run())
}

var fixture = credential{"alice", "dummy-ssh", "dummy-sudo"}

func TestVault(t *testing.T) {
	key, err := age.NewScryptRecipient("example")
	if err != nil {
		t.Fatal(err)
	}
	id := unlockIdentity{ask: func(string) (string, error) { return "example", nil }}
	path := filepath.Join(t.TempDir(), "ad.age")
	if err := save(path, fixture, key); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil || strings.Contains(string(b), "dummy") {
		t.Fatal("plaintext or unreadable store")
	}
	if err := save(path, fixture, key); !errors.Is(err, os.ErrExist) {
		t.Fatal("overwrite", err)
	}
	got, err := load(path, id)
	if err != nil || got != fixture {
		t.Fatal("roundtrip", err)
	}
	if _, err = load(path, unlockIdentity{ask: func(string) (string, error) { return "wrong", nil }}); err == nil {
		t.Fatal("wrong passphrase")
	}
}
func TestParse(t *testing.T) {
	for _, args := range [][]string{
		{"-l", "ad", "-o", "HostKeyAlgorithms=+ssh-rsa", "-p2222", "server"},
		{"-oPubkeyAcceptedAlgorithms=+ssh-rsa", "ad@server"},
	} {
		r, err := parse(args)
		if err != nil || r.group != "ad" || r.host != "server" || len(r.opts) < 2 {
			t.Fatal(args, err)
		}
	}
	for _, args := range [][]string{{"../ad@host"}, {"-l", "ad", "other@host"}, {"-oProxyCommand=sh", "ad@host"}, {"-o", "StrictHostKeyChecking=no", "ad@host"}, {"--accept-new", "ad@host"}, {"-oStrictHostKeyChecking=accept-new", "ad@host"}, {"ad@-x"}, {"-F", "file", "ad@host"}, {"ad@host", "sudo"}, {"-p0", "ad@host"}, {"-v", "ad@host", "sudo id"}, {"ad@host", "sudo id; echo bad"}} {
		if _, err := parse(args); err == nil {
			t.Fatal(args)
		}
	}
	for _, v := range []string{"0", "-1m", "one"} {
		if _, err := unlockOptions([]string{"--ttl", v}); err == nil {
			t.Fatal(v)
		}
	}
}

func TestLoginAfterHost(t *testing.T) {
	for _, flag := range [][]string{{"-l", "ad"}, {"-lad"}} {
		args := slices.Concat([]string{"-p2222", "server"}, flag, []string{"ls", "-l"})
		r, err := parse(args)
		if err != nil || r.group != "ad" || r.host != "server" || !slices.Equal(r.command, []string{"ls", "-l"}) {
			t.Fatal(args, r, err)
		}
	}
	for _, args := range [][]string{{"server", "ls", "-l"}, {"server", "--", "-l", "ad"}, {"server", "herdr", "--skill"}} {
		r, err := parse(args)
		if err != nil || r.group != "" || !slices.Equal(r.command, args[len(args)-2:]) {
			t.Fatal(args, r, err)
		}
	}
	for _, args := range [][]string{
		{"server", "-l"}, {"server", "-l", "../ad"}, {"ad@server", "-l", "other"},
		{"-l", "ad", "server", "-lother"}, {"server", "-lad", "-l", "other"},
	} {
		if _, err := parse(args); err == nil {
			t.Fatal(args)
		}
	}
}

func TestSSHOptionOrder(t *testing.T) {
	want := []string{"-t", "-o", "ConnectTimeout=5", "-p2222", "-l", "ad", "server", "--", "ls", "-l"}
	for _, args := range [][]string{
		want,
		{"server", "-t", "-o", "ConnectTimeout=5", "-p2222", "-l", "ad", "--", "ls", "-l"},
		{"-t", "-o", "ConnectTimeout=5", "server", "-p2222", "-l", "ad", "--", "ls", "-l"},
	} {
		r, err := parse(args)
		if err != nil || !slices.Equal(r.forward, want) || !slices.Equal(r.command, []string{"ls", "-l"}) ||
			!slices.Equal(r.opts, []string{"-t", "-o", "ConnectTimeout=5", "-p", "2222"}) {
			t.Fatal(args, r, err)
		}
	}
	r, err := parse([]string{"--", "server", "-l", "ad"})
	if err != nil || r.group != "" || !slices.Equal(r.command, []string{"-l", "ad"}) {
		t.Fatal(r, err)
	}
	for _, args := range [][]string{{"server", "-p0"}, {"server", "-oProxyCommand=sh"}, {"ad@server", "-v", "sudo id"}} {
		if _, err := parse(args); err == nil {
			t.Fatal(args)
		}
	}
}

func unlockTest(t *testing.T, ttl time.Duration) string {
	t.Helper()
	return startTestSession(t, ttl, false)
}

func startTestSession(t *testing.T, ttl time.Duration, acceptNew bool) string {
	t.Helper()
	group := rand.Text()
	if err := start(group, ttl, session{credential: fixture, AcceptNew: acceptNew}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { request(group, []string{"lock"}) })
	return group
}
func TestGroups(t *testing.T) {
	a := unlockTest(t, time.Minute)
	b := unlockTest(t, 200*time.Millisecond)
	if err := start(a, time.Minute, session{credential: fixture}); err == nil {
		t.Fatal("duplicate unlock")
	}
	if s, err := request(a, []string{"status"}); err != nil || !strings.HasPrefix(s, "unlocked alice ") || strings.Contains(s, "dummy") {
		t.Fatal("status", err)
	}
	time.Sleep(350 * time.Millisecond)
	if _, err := request(b, []string{"status"}); !errors.Is(err, unix.ECONNREFUSED) {
		t.Fatal("expiry", err)
	}
	if s, err := request(a, []string{"lock"}); err != nil || s != "locked" {
		t.Fatal("lock", err)
	}
	if _, err := request(a, []string{"status"}); !errors.Is(err, unix.ECONNREFUSED) {
		t.Fatal("still running")
	}
}

func TestGroupDiscovery(t *testing.T) {
	group := unlockTest(t, time.Minute)
	dir := t.TempDir()
	locked := rand.Text()
	for _, name := range []string{group, locked} {
		if err := os.WriteFile(filepath.Join(dir, name+".age"), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	token := "-askpass." + rand.Text()
	l, err := net.ListenUnix("unixpacket", address(token))
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	for _, includeLocked := range []bool{true, false} {
		names, err := groups(dir, includeLocked)
		if err != nil || !slices.Contains(names, group) || slices.Contains(names, locked) != includeLocked || slices.Contains(names, token) {
			t.Fatal("wrong group enumeration", err)
		}
		if len(slices.Compact(names)) != len(names) {
			t.Fatal("duplicate group")
		}
	}
	if err := os.Remove(filepath.Join(dir, group+".age")); err != nil {
		t.Fatal(err)
	}
	// Only operate on the test daemon, never on other groups visible to this UID.
	for _, includeLocked := range []bool{true, false} {
		names, err := groups(dir, includeLocked)
		if err != nil || !slices.Contains(names, group) {
			t.Fatal("lost live group", err)
		}
	}
}

func openTestTTY(t *testing.T) int {
	t.Helper()
	master, err := unix.Open("/dev/ptmx", unix.O_RDWR|unix.O_NOCTTY|unix.O_CLOEXEC, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { unix.Close(master) })
	if err := unix.IoctlSetPointerInt(master, unix.TIOCSPTLCK, 0); err != nil {
		t.Fatal(err)
	}
	n, err := unix.IoctlGetInt(master, unix.TIOCGPTN)
	if err != nil {
		t.Fatal(err)
	}
	slave, err := unix.Open(fmt.Sprintf("/dev/pts/%d", n), unix.O_RDWR|unix.O_NOCTTY|unix.O_CLOEXEC, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { unix.Close(slave) })
	return slave
}

// Exercise the actual OpenSSH client against a one-use local SSH server.
// Only sudo's password prompt is simulated, with no privileges involved.
func TestSSH(t *testing.T) {
	t.Setenv("SSH_AUTH_SOCK", "")
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	key, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	for _, scenario := range []string{"unknown", "accept-new", "changed", "publickey", "fallback", "missing-keys", "encrypted", "sudo", "lock", "expiry", "terminal"} {
		t.Run(scenario, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			if err := os.Mkdir(home+"/.ssh", 0700); err != nil {
				t.Fatal(err)
			}
			var loginKey ssh.PublicKey
			if scenario == "publickey" || scenario == "fallback" || scenario == "encrypted" {
				pub, priv, err := ed25519.GenerateKey(rand.Reader)
				if err != nil {
					t.Fatal(err)
				}
				loginKey, err = ssh.NewPublicKey(pub)
				if err != nil {
					t.Fatal(err)
				}
				block, err := ssh.MarshalPrivateKey(priv, "test")
				if scenario == "encrypted" {
					block, err = ssh.MarshalPrivateKeyWithPassphrase(priv, "test", []byte("key secret"))
				}
				if err != nil {
					t.Fatal(err)
				}
				path := home + "/.ssh/id_ed25519"
				if err = os.WriteFile(path, pem.EncodeToMemory(block), 0600); err != nil {
					t.Fatal(err)
				}
				if err = os.WriteFile(path+".pub", ssh.MarshalAuthorizedKey(loginKey), 0600); err != nil {
					t.Fatal(err)
				}
			}
			acceptNew := scenario == "accept-new" || scenario == "changed"
			trusted := scenario != "unknown" && scenario != "changed"
			running := make(chan struct{})
			resized := make(chan struct{})
			disconnected := make(chan struct{})
			l, err := net.Listen("tcp4", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			defer l.Close()
			port := fmt.Sprint(l.Addr().(*net.TCPAddr).Port)
			knownHosts := home + "/.ssh/known_hosts"
			host := "[127.0.0.1]:" + port + " "
			line := host + string(ssh.MarshalAuthorizedKey(key.PublicKey()))
			initial := line
			switch scenario {
			case "unknown", "accept-new":
				initial = ""
			case "changed":
				other, _, err := ed25519.GenerateKey(rand.Reader)
				if err != nil {
					t.Fatal(err)
				}
				pub, err := ssh.NewPublicKey(other)
				if err != nil {
					t.Fatal(err)
				}
				initial = host + string(ssh.MarshalAuthorizedKey(pub))
			}
			if err := os.WriteFile(knownHosts, []byte(initial), 0600); err != nil {
				t.Fatal(err)
			}
			authenticated := make(chan bool, 1)
			keyOffered := make(chan bool, 1)
			go func() {
				raw, err := l.Accept()
				if err != nil {
					return
				}
				defer raw.Close()
				defer close(disconnected)
				raw.SetDeadline(time.Now().Add(6 * time.Second))
				cfg := &ssh.ServerConfig{PasswordCallback: func(meta ssh.ConnMetadata, pw []byte) (*ssh.Permissions, error) {
					authenticated <- true
					if meta.User() != fixture.User || string(pw) != fixture.Password {
						return nil, errors.New("invalid password")
					}
					return nil, nil
				}}
				if loginKey != nil || scenario == "missing-keys" {
					cfg.PublicKeyCallback = func(meta ssh.ConnMetadata, pk ssh.PublicKey) (*ssh.Permissions, error) {
						if loginKey == nil || meta.User() != fixture.User || ssh.FingerprintSHA256(pk) != ssh.FingerprintSHA256(loginKey) {
							return nil, errors.New("wrong identity")
						}
						select {
						case keyOffered <- true:
						default:
						}
						if scenario == "fallback" {
							return nil, errors.New("key not registered")
						}
						return nil, nil
					}
				}
				cfg.AddHostKey(key)
				conn, chans, reqs, err := ssh.NewServerConn(raw, cfg)
				if err != nil {
					return
				}
				defer conn.Close()
				go ssh.DiscardRequests(reqs)
				next, ok := <-chans
				if !ok {
					return
				}
				ch, requests, err := next.Accept()
				if err != nil {
					return
				}
				defer ch.Close()
				for req := range requests {
					if scenario == "terminal" {
						switch req.Type {
						case "pty-req":
							var p struct {
								Term                         string
								Columns, Rows, Width, Height uint32
								Modes                        string
							}
							if ssh.Unmarshal(req.Payload, &p) != nil || p.Term != "test-terminal" {
								return
							}
							req.Reply(true, nil)
						case "shell":
							req.Reply(true, nil)
							close(running)
						case "window-change":
							var size struct{ Columns, Rows, Width, Height uint32 }
							if ssh.Unmarshal(req.Payload, &size) == nil && size.Columns == 113 && size.Rows == 37 {
								close(resized)
								conn.Wait()
								return
							}
						default:
							req.Reply(false, nil)
						}
						continue
					}
					if req.Type != "exec" {
						req.Reply(false, nil)
						continue
					}
					var payload struct{ Command string }
					if ssh.Unmarshal(req.Payload, &payload) != nil {
						return
					}
					if (scenario == "lock" || scenario == "expiry") && payload.Command == "uptime" {
						req.Reply(true, nil)
						close(running)
						conn.Wait()
						return
					}
					fields := strings.Fields(payload.Command)
					if len(fields) < 6 || fields[0] != "sudo" {
						return
					}
					req.Reply(true, nil)
					io.WriteString(ch.Stderr(), fields[4][:5])
					io.WriteString(ch.Stderr(), fields[4][5:])
					line, err := bufio.NewReader(ch).ReadString('\n')
					if err != nil || line != fixture.Sudo+"\n" {
						return
					}
					io.WriteString(ch, "success")
					ch.SendRequest("exit-status", false, ssh.Marshal(struct{ Code uint32 }{17}))
					// Let OpenSSH finish the disconnect handshake before closing TCP.
					ch.Close()
					conn.Wait()
					return
				}
			}()
			f, err := os.CreateTemp(home, "out")
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			ttl := 10 * time.Second
			if scenario == "expiry" {
				ttl = 3 * time.Second
			}
			group := startTestSession(t, ttl, acceptNew)
			if status, err := request(group, []string{"status"}); err != nil || strings.Contains(status, "accept-new") != acceptNew {
				t.Fatal("incorrect session mode", status, err)
			}
			fd := int(f.Fd())
			if scenario == "terminal" {
				tty := openTestTTY(t)
				t.Setenv("TERM", "test-terminal")
				before, err := unix.IoctlGetTermios(tty, unix.TCGETS)
				if err != nil {
					t.Fatal(err)
				}
				done := make(chan struct{})
				go func() {
					defer close(done)
					request(group, []string{"ssh", "-p", port, group + "@127.0.0.1"}, tty, fd, fd)
				}()
				select {
				case <-running:
				case <-time.After(2 * time.Second):
					t.Fatal("no interactive shell")
				}
				if err := unix.IoctlSetWinsize(tty, unix.TIOCSWINSZ, &unix.Winsize{Col: 113, Row: 37}); err != nil {
					t.Fatal(err)
				}
				if err := unix.Kill(os.Getpid(), unix.SIGWINCH); err != nil {
					t.Fatal(err)
				}
				select {
				case <-resized:
				case <-time.After(2 * time.Second):
					t.Fatal("no resize event")
				}
				raw, err := unix.IoctlGetTermios(tty, unix.TCGETS)
				if err != nil || raw.Lflag&unix.ICANON != 0 {
					t.Fatal("expected raw terminal", err)
				}
				// Simulate sudden death of the freshly started test daemon.
				socket, err := net.DialUnix("unixpacket", nil, address(group))
				if err != nil {
					t.Fatal(err)
				}
				defer socket.Close()
				pid, err := peer(socket)
				if err != nil || pid <= 1 {
					t.Fatal("test daemon pid", err)
				}
				if err := unix.Kill(pid, unix.SIGKILL); err != nil {
					t.Fatal(err)
				}
				select {
				case <-disconnected:
				case <-time.After(2 * time.Second):
					t.Fatal("orphan SSH connection")
				}
				select {
				case <-done:
				case <-time.After(time.Second):
					t.Fatal("client did not exit")
				}
				after, err := unix.IoctlGetTermios(tty, unix.TCGETS)
				if err != nil || *before != *after {
					t.Fatal("failed to restore terminal", err)
				}
				return
			}
			if scenario == "lock" || scenario == "expiry" {
				done := make(chan string, 1)
				go func() {
					code, _ := request(group, []string{"ssh", "-p", port, "-l", group, "127.0.0.1", "uptime"}, 0, fd, fd)
					done <- code
				}()
				select {
				case <-running:
				case <-time.After(4 * time.Second):
					t.Fatal("session never started")
				}
				if scenario == "lock" {
					if s, err := request(group, []string{"lock"}); err != nil || s != "locked" {
						t.Fatal("lock", err)
					}
				}
				select {
				case code := <-done:
					if code != "255" {
						t.Fatal("session was not interrupted", code)
					}
				case <-time.After(4 * time.Second):
					t.Fatal("session still active")
				}
				return
			}
			code, err := request(group, []string{"ssh", "-p", port, group + "@127.0.0.1", "sudo id"}, 0, fd, fd)
			b, _ := os.ReadFile(f.Name())
			if err != nil || strings.Contains(string(b), "dummy") {
				t.Fatal("execution", err)
			}
			if trusted && (code != "17" || !strings.Contains(string(b), "success")) {
				t.Fatalf("code %s: %s", code, b)
			}
			if strings.Contains(string(b), "no such identity:") {
				t.Fatalf("missing identity warning: %s", b)
			}
			if loginKey != nil && (len(keyOffered) == 0 || (len(authenticated) == 0) != (scenario == "publickey")) {
				t.Fatalf("key offered %d, password attempts %d", len(keyOffered), len(authenticated))
			}
			if !trusted && (code != "255" || len(authenticated) != 0 || !strings.Contains(string(b), "Host key verification failed")) {
				t.Fatalf("host verification %s: %s", code, b)
			}
			want := initial
			if scenario == "accept-new" {
				want = line
			}
			if got, err := os.ReadFile(knownHosts); err != nil || string(got) != want {
				t.Fatalf("unexpected known_hosts contents %q: %v", got, err)
			}
		})
	}
}

func TestRecipientSelection(t *testing.T) {
	var list []byte
	var identities []unlockIdentity
	dir := t.TempDir()
	for i := 1; i <= 3; i++ {
		_, priv, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		signer, err := ssh.NewSignerFromKey(priv)
		if err != nil {
			t.Fatal(err)
		}
		list = append(list, ssh.MarshalAuthorizedKey(signer.PublicKey())...)
		block, err := ssh.MarshalPrivateKey(priv, "")
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(dir, fmt.Sprintf("key%d", i))
		if err := os.WriteFile(path, pem.EncodeToMemory(block), 0600); err != nil {
			t.Fatal(err)
		}
		identities = append(identities, unlockIdentity{file: path})
	}
	for _, tc := range []struct {
		input string
		want  []int
	}{
		{"", []int{1, 2, 3}},
		{"all", []int{1, 2, 3}},
		{"1", []int{1}},
		{"1,3", []int{1, 3}},
		{"3, 2", []int{2, 3}},
	} {
		t.Run("selection="+tc.input, func(t *testing.T) {
			keys, err := chooseRecipients(list, io.Discard, strings.NewReader(tc.input+"\n"))
			if err != nil || len(keys) != len(tc.want) {
				t.Fatal("selection", err)
			}
			path := filepath.Join(t.TempDir(), "ad.age")
			if err := save(path, fixture, keys...); err != nil {
				t.Fatal(err)
			}
			for i, id := range identities {
				got, err := load(path, id)
				if slices.Contains(tc.want, i+1) {
					if err != nil || got != fixture {
						t.Fatalf("key %d could not decrypt: %v", i+1, err)
					}
				} else if err == nil {
					t.Fatalf("unselected key %d decrypted", i+1)
				}
			}
		})
	}
	for _, input := range []string{"", "0\n", "4\n", "1,4\n", "1,,2\n", "1,\n", "1,1\n", "all,2\n", "bad\n"} {
		if _, err := chooseRecipients(list, io.Discard, strings.NewReader(input)); err == nil {
			t.Fatalf("accepted %q", input)
		}
	}
}

func TestSSHKeyVault(t *testing.T) {
	_, ed, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	var list []byte
	for _, key := range []any{ed, rsaKey} {
		signer, err := ssh.NewSignerFromKey(key)
		if err != nil {
			t.Fatal(err)
		}
		list = append(list, ssh.MarshalAuthorizedKey(signer.PublicKey())...)
	}
	if _, err := githubKeys("../user"); err == nil {
		t.Fatal("invalid username accepted")
	}
	home := t.TempDir()
	if err := os.Mkdir(home+"/.ssh", 0700); err != nil {
		t.Fatal(err)
	}
	for i, key := range []any{ed, rsaKey} {
		name := []string{"id_ed25519", "id_rsa"}[i]
		file := filepath.Join(home, ".ssh", name)
		path := filepath.Join(home, name+".age")
		recipients, err := chooseRecipients(list, io.Discard, strings.NewReader(fmt.Sprintln(i+1)))
		if err != nil {
			t.Fatal(err)
		}
		if err = save(path, fixture, recipients...); err != nil {
			t.Fatal(err)
		}
		calls := 0
		id := unlockIdentity{home: home, ask: func(string) (string, error) { calls++; return "secret", nil }}
		if _, err := load(path, id); err == nil || calls != 0 {
			t.Fatal("missing or unrelated key")
		}
		block, err := ssh.MarshalPrivateKey(key, "")
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(file, pem.EncodeToMemory(block), 0600); err != nil {
			t.Fatal(err)
		}
		if got, err := load(path, id); err != nil || got != fixture || calls != 0 {
			t.Fatal("plain key", err, calls)
		}
		block, err = ssh.MarshalPrivateKeyWithPassphrase(key, "", []byte("secret"))
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(file, pem.EncodeToMemory(block), 0600); err != nil {
			t.Fatal(err)
		}
		id.file = file
		if got, err := load(path, id); err != nil || got != fixture || calls != 1 {
			t.Fatal("protected key", err, calls)
		}
		id.ask = func(string) (string, error) { return "wrong", nil }
		if _, err := load(path, id); err == nil {
			t.Fatal("wrong key passphrase accepted")
		}
	}
}

func TestAuthOptions(t *testing.T) {
	home := t.TempDir()
	if _, err := publicKeys(home, nil); err == nil {
		t.Fatal("missing defaults should not enable passphrase mode")
	}
	if data, err := publicKeys(home, []string{"--passphrase"}); err != nil || data != nil {
		t.Fatal("passphrase", err)
	}
	for _, args := range [][]string{{"-r", "file"}, {"--public-key"}, {"--passphrase", "value"}, {"--github"}, {"--passphrase", "--github", "user"}} {
		if _, err := publicKeys(home, args); err == nil {
			t.Fatal(args)
		}
	}
	if err := os.Mkdir(filepath.Join(home, ".ssh"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"id_rsa", "id_ed25519"} {
		path := filepath.Join(home, ".ssh", name+".pub")
		if err := os.WriteFile(path, []byte(name), 0600); err != nil {
			t.Fatal(err)
		}
		if data, err := publicKeys(home, []string{"--public-key", path}); err != nil || string(data) != name {
			t.Fatal(name, err)
		}
	}
	if data, err := publicKeys(home, nil); err != nil || string(data) != "id_ed25519\nid_rsa\n" {
		t.Fatal(string(data), err)
	}
	if cfg, err := unlockOptions(nil); err != nil || cfg.ttl != 8*time.Hour || cfg.acceptNew {
		t.Fatal("unexpected defaults", cfg, err)
	}
	if cfg, err := unlockOptions([]string{"--accept-new", "--ttl", "12h", "--private-key", "work"}); err != nil || cfg.file != "work" || cfg.ttl != 12*time.Hour || !cfg.acceptNew {
		t.Fatal(cfg, err)
	}
	if _, err := unlockOptions([]string{"-i", "work"}); err == nil {
		t.Fatal("old -i accepted")
	}
}

func TestSkill(t *testing.T) {
	want, err := os.ReadFile("skills/dotfiles-ssh/SKILL.md")
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(os.Args[0], "--skill")
	cmd.Env = []string{"HOME="}
	got, err := cmd.Output()
	if err != nil || len(got) == 0 || string(got) != string(want) {
		t.Fatalf("dotfiles ssh --skill: %v, got %q", err, got)
	}
}

func TestHelp(t *testing.T) {
	t.Setenv("HOME", "")
	for _, args := range [][]string{nil, {"--help"}, {"askpass"}, {"askpass", "--help"}, {"askpass", "add"}, {"askpass", "enable"}, {"askpass", "disable"}, {"askpass", "list", "-h"}} {
		if err := run(args); err != nil {
			t.Fatal(args, err)
		}
	}
}

func TestAskpass(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	for _, args := range [][]string{{"unknown"}, {"auth", "old"}, {"remove", "--all"}, {"disable", "--all", "extra"}, {"list", "extra"}, {"enable", "../bad"}, {"add", "../bad"}} {
		if runAskpass(args) == nil {
			t.Fatal(args)
		}
	}
	r, err := parse([]string{"--", "askpass"})
	if err != nil || r.host != "askpass" {
		t.Fatal(r, err)
	}
}

func TestProfileLifecycle(t *testing.T) {
	home := t.TempDir()
	store := filepath.Join(home, ".local/share/dotfiles/auth/store")
	if err := os.MkdirAll(store, 0700); err != nil {
		t.Fatal(err)
	}
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	block, err := ssh.MarshalPrivateKey(key, "")
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(home, "test-key")
	if err := os.WriteFile(file, pem.EncodeToMemory(block), 0600); err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(key)
	if err != nil {
		t.Fatal(err)
	}
	recipients, err := chooseRecipients(ssh.MarshalAuthorizedKey(signer.PublicKey()), io.Discard, strings.NewReader("1\n"))
	if err != nil {
		t.Fatal(err)
	}
	profile := rand.Text()
	path := filepath.Join(store, profile+".age")
	if err := save(path, fixture, recipients...); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { request(profile, []string{"lock"}) })
	askpass := func(args ...string) string {
		t.Helper()
		cmd := exec.Command(os.Args[0], append([]string{"askpass"}, args...)...)
		cmd.Env = []string{"HOME=" + home}
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %v", args, err)
		}
		return string(out)
	}
	askpass("enable", profile, "--private-key", file, "--ttl", "1m")
	if !strings.Contains(askpass("list"), profile+" enabled alice until ") {
		t.Fatal("missing enabled profile")
	}
	askpass("disable", profile)
	if !strings.Contains(askpass("list"), profile+" disabled\n") {
		t.Fatal("missing disabled profile")
	}
	if got, err := load(path, unlockIdentity{file: file}); err != nil || got != fixture {
		t.Fatal("disable changed saved credentials", err)
	}
}
