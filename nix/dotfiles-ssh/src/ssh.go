package main

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

var sshPath = "ssh"
var hostName = regexp.MustCompile(`^[a-zA-Z0-9_:][a-zA-Z0-9_.:-]*$`)
var option = regexp.MustCompile(`(?i)^(HostKeyAlgorithms|PubkeyAcceptedAlgorithms|KexAlgorithms|Ciphers|MACs|ConnectTimeout|ServerAliveInterval|ServerAliveCountMax)=[a-z0-9@+*?^.,_-]+$`)
var switches = regexp.MustCompile(`^-[46Ttvq]+$`)
var sudoCommand = regexp.MustCompile(`^[a-zA-Z0-9_./][a-zA-Z0-9_./,:@%+= -]*$`)

type invocation struct {
	group, host   string
	opts, command []string
	forward       []string
	sudo          bool
}

func parse(args []string) (invocation, error) {
	r := invocation{forward: args}
	hostIndex := -1
	terminated := false
	invalid := errors.New("unsupported or invalid SSH argument")
	for len(args) > 0 {
		a := args[0]
		if !terminated && a == "--" {
			if hostIndex >= 0 {
				break
			}
			terminated = true
			args = args[1:]
			continue
		}
		if terminated || !strings.HasPrefix(a, "-") {
			if hostIndex >= 0 {
				break
			}
			hostIndex = len(r.forward) - len(args)
			r.host = a
			args = args[1:]
			if g, h, ok := strings.Cut(r.host, "@"); ok {
				if r.group != "" || !groupName.MatchString(g) {
					return r, invalid
				}
				r.group, r.host = g, h
			}
			if !hostName.MatchString(r.host) {
				return r, invalid
			}
			continue
		}
		args = args[1:]
		if a == "--sudo" {
			r.sudo = true
			continue
		}
		if switches.MatchString(a) {
			r.opts = append(r.opts, a)
			continue
		}
		if len(a) < 2 || !strings.Contains("lop", a[1:2]) {
			return r, invalid
		}
		value := a[2:]
		if value == "" {
			if len(args) == 0 {
				return r, invalid
			}
			value = args[0]
			args = args[1:]
		}
		switch a[1] {
		case 'l':
			if r.group != "" || !groupName.MatchString(value) {
				return r, invalid
			}
			r.group = value
			continue
		case 'p':
			if p, err := strconv.ParseUint(value, 10, 16); err != nil || p == 0 {
				return r, invalid
			}
		case 'o':
			if !option.MatchString(value) {
				return r, invalid
			}
		}
		r.opts = append(r.opts, a[:2], value)
	}
	if hostIndex < 0 {
		return r, invalid
	}
	// Keep options before the host for already running daemons and plain ssh.
	end := len(r.forward) - len(args)
	if !terminated && len(args) > 0 && args[0] == "--" {
		args = args[1:]
	}
	if end > hostIndex+1 {
		raw := r.forward
		r.forward = slices.Concat(raw[:hostIndex], raw[hostIndex+1:end], raw[hostIndex:hostIndex+1], raw[end:])
	}
	r.command = args
	if len(r.command) > 0 {
		cmd := strings.TrimSpace(strings.Join(r.command, " "))
		if cmd == "sudo" || strings.HasPrefix(cmd, "sudo ") {
			r.sudo = true
			r.command = []string{strings.TrimSpace(cmd[4:])}
		}
	}
	if r.sudo && (r.group == "" || !sudoCommand.MatchString(strings.Join(r.command, " "))) {
		return r, invalid
	}
	if r.sudo {
		for _, opt := range r.opts {
			if switches.MatchString(opt) && strings.Contains(opt, "v") {
				return r, errors.New("verbose SSH logging is disabled for sudo")
			}
		}
	}
	return r, nil
}

func clientSSH(args []string) error {
	r, err := parse(args)
	if err != nil {
		return err
	}
	if r.group == "" {
		return plain(r.forward)
	}
	msg, err := request(r.group, append([]string{"ssh"}, r.forward...), 0, 1, 2)
	if errors.Is(err, unix.ECONNREFUSED) {
		home, e := os.UserHomeDir()
		if e != nil {
			return e
		}
		if _, e = os.Stat(home + "/.local/share/dotfiles/auth/store/" + r.group + ".age"); errors.Is(e, os.ErrNotExist) && !r.sudo {
			return plain(r.forward)
		}
		return errors.New("profile is disabled")
	}
	if err != nil {
		return err
	}
	code, err := strconv.Atoi(msg)
	if err != nil {
		return err
	}
	os.Exit(code)
	return nil
}

func plain(args []string) error {
	path, err := exec.LookPath(sshPath)
	if err != nil {
		return err
	}
	return syscall.Exec(path, append([]string{"ssh"}, args...), os.Environ())
}

// Only the helper spawned directly by this SSH process receives a password.
func sendPassword(l *net.UnixListener, pid int, password string) {
	for {
		conn, err := l.AcceptUnix()
		if err != nil {
			return
		}
		id, err := peer(conn)
		if err == nil {
			stat, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", id))
			tail := strings.Fields(string(stat[strings.LastIndexByte(string(stat), ')')+1:]))
			if err == nil && len(tail) > 1 && tail[1] == strconv.Itoa(pid) {
				conn.Write([]byte(password))
				conn.Close()
				return
			}
		}
		conn.Close()
	}
}

func askpass() {
	if len(os.Args) != 2 || !strings.HasSuffix(os.Args[1], "'s password: ") {
		os.Exit(1)
	}
	c, err := net.DialUnix("unixpacket", nil, address(os.Getenv("DOTFILES_ASKPASS")))
	if err != nil {
		os.Exit(1)
	}
	defer c.Close()
	buf := make([]byte, 65536)
	n, err := c.Read(buf)
	if err != nil {
		os.Exit(1)
	}
	os.Stdout.Write(buf[:n])
}

func execute(parent context.Context, conn *net.UnixConn, group, terminal string, c session, args []string, files []*os.File) (int, error) {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	r, err := parse(args)
	if err != nil || r.group != group {
		return 1, errors.New("invalid SSH request")
	}
	self, err := os.Executable()
	if err != nil {
		return 1, err
	}
	// A leading dash cannot occur in a group name. Keep these one-shot
	// sockets out of group enumeration.
	token := "-askpass." + rand.Text()
	l, err := net.ListenUnix("unixpacket", address(token))
	if err != nil {
		return 1, err
	}
	defer l.Close()
	home, err := os.UserHomeDir()
	if err != nil {
		return 1, err
	}
	checking := "yes"
	if c.AcceptNew {
		checking = "accept-new"
	}
	opts := []string{
		"-F", "/dev/null", "-e", "none", "-oStrictHostKeyChecking=" + checking,
		"-oUserKnownHostsFile=" + home + "/.ssh/known_hosts", "-oUpdateHostKeys=no",
		"-oPreferredAuthentications=publickey,password", "-oNumberOfPasswordPrompts=1",
		"-oIdentitiesOnly=yes", "-oForwardAgent=no", "-l", c.User,
	}
	// Login identities come from the unlock user's home, never the calling client.
	agent := os.Getenv("SSH_AUTH_SOCK")
	var identities []string
	for _, name := range defaultKeys {
		path := home + "/.ssh/" + name
		_, err := os.Stat(path)
		if errors.Is(err, os.ErrNotExist) && agent != "" {
			// A public key can select its matching private key in ssh-agent.
			path += ".pub"
			_, err = os.Stat(path)
		}
		if !errors.Is(err, os.ErrNotExist) {
			identities = append(identities, "-oIdentityFile="+path)
		}
	}
	if len(identities) == 0 {
		// Prevent OpenSSH from selecting other default identities.
		identities = append(identities, "-oIdentityFile=none")
	}
	opts = append(opts, identities...)
	opts = append(opts, r.opts...)
	marker := "dotfiles-" + rand.Text()
	if r.sudo {
		opts = append(opts, "-T")
		// Preserve command-specific sudoers checks and avoid shell expansion.
		r.command = []string{"sudo -k -S -p " + marker + " -- " + strings.Join(r.command, " ")}
	}
	opts = append(opts, "--", r.host)
	opts = append(opts, r.command...)
	cmd := exec.CommandContext(ctx, sshPath, opts...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = time.Second
	cmd.Env = []string{
		"LC_ALL=C", "SSH_ASKPASS_REQUIRE=force", "SSH_ASKPASS=" + self,
		"DOTFILES_ASKPASS=" + token, "TERM=" + terminal,
	}
	if agent != "" {
		cmd.Env = append(cmd.Env, "SSH_AUTH_SOCK="+agent)
	}
	cmd.Stdin = files[0]
	cmd.Stdout = files[1]
	cmd.Stderr = files[2]
	if r.sudo {
		cmd.Stdin = nil
		in, err := cmd.StdinPipe()
		if err != nil {
			return 1, err
		}
		defer in.Close()
		timeout := time.AfterFunc(60*time.Second, func() { in.Close() })
		defer timeout.Stop()
		cmd.Stderr = &sudoPrompt{marker: marker, in: in, out: files[2], password: c.Sudo}
	}
	// Linux ties Pdeathsig to the creating thread, not just the process.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err = cmd.Start(); err != nil {
		return 1, err
	}
	go func() {
		defer cancel()
		var msg [1]byte
		for {
			if n, err := conn.Read(msg[:]); err != nil || n != 1 || msg[0] != 'W' {
				return
			}
			cmd.Process.Signal(syscall.SIGWINCH)
		}
	}()
	go sendPassword(l, cmd.Process.Pid, c.Password)
	err = cmd.Wait()
	if ctx.Err() != nil {
		return 255, nil
	}
	if p, ok := cmd.Stderr.(*sudoPrompt); ok {
		io.WriteString(p.out, p.pending)
	}
	if exit, ok := err.(*exec.ExitError); ok {
		if exit.ExitCode() < 0 {
			return 255, nil
		}
		return exit.ExitCode(), nil
	}
	return 0, err
}

type sudoPrompt struct {
	marker, pending, password string
	in                        io.WriteCloser
	out                       io.Writer
}

func (p *sudoPrompt) Write(b []byte) (int, error) {
	if p.in == nil {
		return p.out.Write(b)
	}
	s := p.pending + string(b)
	if before, after, ok := strings.Cut(s, p.marker); ok {
		p.pending = ""
		_, err := io.WriteString(p.in, p.password+"\n")
		p.in.Close()
		p.in = nil
		if err != nil {
			return 0, err
		}
		_, err = io.WriteString(p.out, before+after)
		return len(b), err
	}
	n := min(len(s), len(p.marker)-1)
	for n > 0 && !strings.HasSuffix(s, p.marker[:n]) {
		n--
	}
	p.pending = s[len(s)-n:]
	_, err := io.WriteString(p.out, s[:len(s)-n])
	return len(b), err
}
