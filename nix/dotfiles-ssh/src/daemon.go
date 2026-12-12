package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
	"golang.org/x/term"
)

// Linux abstract sockets disappear with the last listener. Check the UID on
// both ends because the abstract namespace has no filesystem permissions.
func address(group string) *net.UnixAddr {
	return &net.UnixAddr{Name: fmt.Sprintf("@dotfiles-auth.%d.%s", os.Getuid(), group), Net: "unixpacket"}
}

// Only listening SOCK_SEQPACKET sockets visible in our network namespace.
// request checks SO_PEERCRED independently before sending any data.
func groups(dir string, includeLocked bool) ([]string, error) {
	f, err := os.Open("/proc/net/unix")
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var names []string
	prefix := address("").Name
	scan := bufio.NewScanner(f)
	for scan.Scan() {
		fields := strings.Fields(scan.Text())
		if len(fields) != 8 || fields[3] != "00010000" || fields[4] != "0005" {
			continue
		}
		if name, ok := strings.CutPrefix(fields[7], prefix); ok && groupName.MatchString(name) {
			names = append(names, name)
		}
	}
	if err := scan.Err(); err != nil {
		return nil, err
	}
	if includeLocked {
		entries, err := os.ReadDir(dir)
		if err != nil && !errors.Is(err, os.ErrNotExist) && !errors.Is(err, os.ErrPermission) {
			return nil, err
		}
		for _, e := range entries {
			if name, ok := strings.CutSuffix(e.Name(), ".age"); ok && groupName.MatchString(name) {
				names = append(names, name)
			}
		}
	}
	slices.Sort(names)
	return slices.Compact(names), nil
}

func peer(c *net.UnixConn) (int, error) {
	raw, err := c.SyscallConn()
	if err != nil {
		return 0, err
	}
	var u *unix.Ucred
	var inner error
	err = raw.Control(func(fd uintptr) { u, inner = unix.GetsockoptUcred(int(fd), unix.SOL_SOCKET, unix.SO_PEERCRED) })
	if err != nil {
		return 0, err
	}
	if inner != nil {
		return 0, inner
	}
	if int(u.Uid) != os.Getuid() {
		return 0, errors.New("wrong socket owner")
	}
	return int(u.Pid), nil
}

// Only the unlock process sends this over the daemon's startup pipe.
type session struct {
	credential
	AcceptNew bool
}

func start(group string, ttl time.Duration, c session) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	cmd := exec.Command(self, group, ttl.String())
	cmd.Args[0] = "askpassd"
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Dir = "/"
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	defer out.Close()
	if err = cmd.Start(); err != nil {
		return err
	}
	err = json.NewEncoder(in).Encode(c)
	in.Close()
	var ready [1]byte
	if _, readErr := io.ReadFull(out, ready[:]); err != nil || readErr != nil || ready[0] != 1 {
		cmd.Process.Kill()
		cmd.Wait()
		return errors.New("unable to enable profile (already enabled?)")
	}
	return cmd.Process.Release()
}

func request(group string, args []string, files ...int) (string, error) {
	conn, err := net.DialUnix("unixpacket", nil, address(group))
	if err != nil {
		return "", err
	}
	defer conn.Close()
	if _, err = peer(conn); err != nil {
		return "", err
	}
	var resize chan os.Signal
	if len(files) > 0 {
		if state, err := term.GetState(files[0]); err == nil {
			defer term.Restore(files[0], state)
			resize = make(chan os.Signal, 1)
			signal.Notify(resize, syscall.SIGWINCH)
			defer func() { signal.Stop(resize); close(resize) }()
			args = append([]string{"ssh-term", os.Getenv("TERM")}, args[1:]...)
		}
	}
	data, err := json.Marshal(args)
	if err != nil {
		return "", err
	}
	var rights []byte
	if len(files) > 0 {
		rights = unix.UnixRights(files...)
	} else {
		conn.SetDeadline(time.Now().Add(10 * time.Second))
	}
	if _, _, err = conn.WriteMsgUnix(data, rights, nil); err != nil {
		return "", err
	}
	if resize != nil {
		go func() {
			for range resize {
				if _, err := conn.Write([]byte{'W'}); err != nil {
					return
				}
			}
		}()
	}
	buf := make([]byte, 4096)
	n, err := conn.Read(buf)
	return string(buf[:n]), err
}

func control(group, op string) error {
	msg, err := request(group, []string{op})
	if errors.Is(err, unix.ECONNREFUSED) {
		msg = "locked"
		err = nil
	}
	if err != nil {
		return err
	}
	// Translate the original daemon responses, including those from older sessions.
	if details, ok := strings.CutPrefix(msg, "unlocked "); ok {
		msg = "enabled " + details
	} else if msg == "locked" {
		msg = "disabled"
	}
	fmt.Println(group, msg)
	return nil
}

func serve(group string, ttl time.Duration, c session) error {
	l, err := net.ListenUnix("unixpacket", address(group))
	if err != nil {
		return err
	}
	defer l.Close()
	parent, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	// Unlike Go's monotonic timers, CLOCK_BOOTTIME includes system suspend.
	fd, err := unix.TimerfdCreate(unix.CLOCK_BOOTTIME, unix.TFD_CLOEXEC|unix.TFD_NONBLOCK)
	if err != nil {
		return err
	}
	timer := os.NewFile(uintptr(fd), "group TTL")
	defer timer.Close()
	spec := unix.ItimerSpec{Value: unix.NsecToTimespec(ttl.Nanoseconds())}
	if err := unix.TimerfdSettime(fd, 0, &spec, nil); err != nil {
		return err
	}
	go func() {
		var expirations [8]byte
		timer.Read(expirations[:])
		cancel()
	}()
	go func() { <-ctx.Done(); l.Close() }()
	if _, err = os.Stdout.Write([]byte{1}); err != nil {
		return err
	}
	var sessions sync.WaitGroup
	var lock *net.UnixConn
	for ctx.Err() == nil {
		conn, err := l.AcceptUnix()
		if err != nil {
			break
		}
		args, files, err := receive(conn)
		if err != nil {
			conn.Close()
			continue
		}
		// A request can arrive before the expiry goroutine runs on resume.
		var remaining unix.ItimerSpec
		if unix.TimerfdGettime(fd, &remaining) != nil || remaining.Value.Nano() == 0 || ctx.Err() != nil {
			closeFiles(files)
			conn.Close()
			break
		}
		switch args[0] {
		case "lock":
			lock = conn
			cancel()
		case "status":
			deadline := time.Now().Add(time.Duration(remaining.Value.Nano()))
			mode := ""
			if c.AcceptNew {
				mode = " (accept-new)"
			}
			fmt.Fprintf(conn, "unlocked %s until %s%s", c.User, deadline.Format(time.RFC3339), mode)
			conn.Close()
		case "ssh", "ssh-term":
			sessions.Add(1)
			go func() {
				defer sessions.Done()
				defer conn.Close()
				defer closeFiles(files)
				terminal := os.Getenv("TERM")
				if args[0] == "ssh-term" {
					terminal, args = args[1], args[1:]
				}
				code, err := execute(ctx, conn, group, terminal, c, args[1:], files)
				if err != nil {
					fmt.Fprintln(files[2], err)
					code = 1
				}
				conn.Write([]byte(strconv.Itoa(code)))
			}()
		}
	}
	cancel()
	l.Close()
	sessions.Wait()
	if lock != nil {
		lock.Write([]byte("locked"))
		lock.Close()
	}
	return nil
}

func closeFiles(files []*os.File) {
	for _, f := range files {
		f.Close()
	}
}

func receive(conn *net.UnixConn) ([]string, []*os.File, error) {
	if _, err := peer(conn); err != nil {
		return nil, nil, err
	}
	conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	defer conn.SetReadDeadline(time.Time{})
	data := make([]byte, 65536)
	oob := make([]byte, unix.CmsgSpace(12))
	n, m, flags, _, err := conn.ReadMsgUnix(data, oob)
	if err != nil {
		return nil, nil, err
	}
	msgs, err := unix.ParseSocketControlMessage(oob[:m])
	if err != nil {
		return nil, nil, err
	}
	var files []*os.File
	for i := range msgs {
		fds, err := unix.ParseUnixRights(&msgs[i])
		if err != nil {
			closeFiles(files)
			return nil, nil, err
		}
		for _, fd := range fds {
			files = append(files, os.NewFile(uintptr(fd), "stdio"))
		}
	}
	var args []string
	if flags&(unix.MSG_TRUNC|unix.MSG_CTRUNC) == 0 && json.Unmarshal(data[:n], &args) == nil && len(args) > 0 {
		ssh := args[0] == "ssh" || args[0] == "ssh-term" && len(args) > 2
		control := args[0] == "lock" || args[0] == "status"
		if ssh && len(files) == 3 || control && len(files) == 0 {
			return args, files, nil
		}
	}
	closeFiles(files)
	return nil, nil, errors.New("invalid request")
}
