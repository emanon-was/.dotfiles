package main

import (
	"bufio"
	_ "embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"filippo.io/age"
	"filippo.io/age/agessh"
	"golang.org/x/crypto/ssh"
	"golang.org/x/sys/unix"
	"golang.org/x/term"
)

//go:embed skills/dotfiles-ssh/SKILL.md
var sshSkill string

const usage = `Usage:
  dotfiles ssh askpass add <profile> [--github <github-user> | --public-key <public-key> | --passphrase]
  dotfiles ssh askpass enable <profile> [--private-key <private-key>] [--ttl <duration>] [--accept-new]
  dotfiles ssh askpass list
  dotfiles ssh askpass disable <profile> | --all

<profile> names a saved SSH username, SSH password and sudo password.
By default, add looks for ~/.ssh/id_ed25519.pub and ~/.ssh/id_rsa.pub.
Press Enter for all listed keys, or select by number (e.g. 1,3).
enable starts askpassd for the profile (default TTL: 8h).
list shows enabled or disabled. disable ends sessions and keeps saved credentials.
--accept-new trusts unknown hosts on first use for this session only.
Keys saved in ~/.ssh/known_hosts persist after disabling a profile. Changed keys are rejected.`

const sshUsage = `Usage:
  dotfiles ssh --skill
  dotfiles ssh askpass [add | enable | list | disable]
  dotfiles ssh [-p <port>] [-o <option>=<value>] [--sudo] [<profile>@]<host> [<command>...]
  dotfiles ssh -l <profile> [<options>] <host> [<command>...]
  dotfiles ssh [<options>] <host> -l <profile> [<options>] [<command>...]

For a registered <profile>, ssh uses the saved login name.
Use dotfiles ssh -- askpass to connect to a host named askpass.
Options may appear before or after the host, up to -- or the command.`

var groupName = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]{0,63}$`)
var username = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.@\\$-]*$`)

type credential struct{ User, Password, Sudo string }

func (c credential) valid() bool {
	return username.MatchString(c.User) && c.Password != "" && !strings.ContainsAny(c.Password+c.Sudo, "\r\n\x00")
}

func save(path string, c credential, recipients ...age.Recipient) error {
	if !c.valid() {
		return errors.New("invalid credentials")
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".new-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	w, err := age.Encrypt(f, recipients...)
	if err != nil {
		return err
	}
	if err = json.NewEncoder(w).Encode(c); err != nil {
		return err
	}
	if err = w.Close(); err != nil {
		return err
	}
	if err = f.Sync(); err != nil {
		return err
	}
	return os.Link(f.Name(), path)
}

func load(path string, key age.Identity) (credential, error) {
	var c credential
	f, err := os.Open(path)
	if err != nil {
		return c, err
	}
	defer f.Close()
	r, err := age.Decrypt(f, key)
	if err != nil {
		return c, err
	}
	data, err := io.ReadAll(r)
	if err != nil {
		return c, err
	}
	defer clear(data)
	if json.Unmarshal(data, &c) != nil || !c.valid() {
		return credential{}, errors.New("invalid credential file")
	}
	return c, nil
}

func prompt(tty *os.File, label string) (string, error) {
	fmt.Fprint(tty, label)
	b, err := term.ReadPassword(int(tty.Fd()))
	fmt.Fprintln(tty)
	defer clear(b)
	return string(b), err
}

var defaultKeys = []string{"id_ed25519", "id_rsa"}

func publicKeys(home string, args []string) ([]byte, error) {
	switch {
	case len(args) == 1 && args[0] == "--passphrase":
		return nil, nil
	case len(args) == 2 && args[0] == "--github":
		return githubKeys(args[1])
	case len(args) == 2 && args[0] == "--public-key":
		return os.ReadFile(args[1])
	case len(args) != 0:
		return nil, errors.New(usage)
	}
	var keys []byte
	for _, name := range defaultKeys {
		data, err := os.ReadFile(filepath.Join(home, ".ssh", name+".pub"))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		keys = append(keys, data...)
		keys = append(keys, '\n')
	}
	if len(keys) == 0 {
		return nil, errors.New("no default SSH public key found\n" + usage)
	}
	return keys, nil
}

func add(tty *os.File, path string, keys []byte) error {
	var recipients []age.Recipient
	if keys != nil {
		var err error
		recipients, err = chooseRecipients(keys, tty, tty)
		if err != nil {
			return err
		}
	}
	user, err := prompt(tty, "Username (hidden): ")
	if err != nil {
		return err
	}
	pw, err := prompt(tty, "SSH password: ")
	if err != nil {
		return err
	}
	sudo, err := prompt(tty, "sudo password (Enter = SSH password): ")
	if err != nil {
		return err
	}
	if sudo == "" {
		sudo = pw
	}
	if keys == nil {
		pass, err := prompt(tty, "Profile passphrase: ")
		if err != nil {
			return err
		}
		confirm, err := prompt(tty, "Confirm passphrase: ")
		if err != nil {
			return err
		}
		if pass != confirm || pass == "" {
			return errors.New("empty or mismatched passphrase")
		}
		key, err := age.NewScryptRecipient(pass)
		if err != nil {
			return err
		}
		recipients = []age.Recipient{key}
	}
	return save(path, credential{user, pw, sudo}, recipients...)
}

type unlockConfig struct {
	file      string
	ttl       time.Duration
	acceptNew bool
}

func unlockOptions(args []string) (unlockConfig, error) {
	var cfg unlockConfig
	flags := flag.NewFlagSet("enable", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.StringVar(&cfg.file, "private-key", "", "private key")
	flags.DurationVar(&cfg.ttl, "ttl", 8*time.Hour, "time to live")
	flags.BoolVar(&cfg.acceptNew, "accept-new", false, "trust new host keys on first use")
	if err := flags.Parse(args); err != nil || flags.NArg() != 0 || cfg.ttl <= 0 {
		return unlockConfig{}, errors.New(usage)
	}
	return cfg, nil
}

func run(args []string) error {
	if os.Args[0] == "askpassd" {
		if len(args) != 2 || !groupName.MatchString(args[0]) {
			return errors.New("invalid askpassd arguments")
		}
		ttl, err := time.ParseDuration(args[1])
		if err != nil || ttl <= 0 {
			return errors.New("invalid TTL")
		}
		var c session
		if json.NewDecoder(os.Stdin).Decode(&c) != nil || !c.valid() {
			return errors.New("invalid credentials")
		}
		return serve(args[0], ttl, c)
	}
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" {
		fmt.Println(sshUsage)
		return nil
	}
	if len(args) == 1 && args[0] == "--skill" {
		_, err := fmt.Print(sshSkill)
		return err
	}
	if args[0] == "askpass" {
		return runAskpass(args[1:])
	}
	return clientSSH(args)
}

func runAskpass(args []string) error {
	if len(args) == 0 || args[0] == "help" || args[0] == "--help" || args[0] == "-h" {
		fmt.Println(usage)
		return nil
	}
	switch args[0] {
	case "add", "enable", "disable", "list":
		if len(args) == 1 && args[0] != "list" || len(args) == 2 && (args[1] == "-h" || args[1] == "--help") {
			fmt.Println(usage)
			return nil
		}
	default:
		return errors.New(usage)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	dir := filepath.Join(home, ".local/share/dotfiles/auth/store")
	if len(args) == 1 && args[0] == "list" || len(args) == 2 && args[0] == "disable" && args[1] == "--all" {
		// Keep the wire protocol compatible with running sessions.
		action := "status"
		if args[0] == "disable" {
			action = "lock"
		}
		names, err := groups(dir, action == "status")
		if err != nil {
			return err
		}
		var failures []error
		for _, name := range names {
			if err := control(name, action); err != nil {
				failures = append(failures, err)
			}
		}
		return errors.Join(failures...)
	}
	if len(args) < 2 || !groupName.MatchString(args[1]) {
		return errors.New(usage)
	}
	group := args[1]
	if args[0] == "disable" && len(args) == 2 {
		return control(group, "lock")
	}
	path := filepath.Join(dir, group+".age")
	if args[0] == "add" {
		if _, err = os.Lstat(path); err == nil {
			return errors.New("profile already exists")
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		keys, err := publicKeys(home, args[2:])
		if err != nil {
			return err
		}
		if err = os.MkdirAll(dir, 0700); err != nil {
			return err
		}
		tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
		if err != nil {
			return err
		}
		defer tty.Close()
		return add(tty, path, keys)
	}
	if args[0] != "enable" {
		return errors.New(usage)
	}
	cfg, err := unlockOptions(args[2:])
	if err != nil {
		return err
	}
	id := unlockIdentity{home: home, file: cfg.file, ask: func(label string) (string, error) {
		tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
		if err != nil {
			return "", err
		}
		defer tty.Close()
		return prompt(tty, label)
	}}
	c, err := load(path, id)
	if err != nil {
		return err
	}
	return start(group, cfg.ttl, session{credential: c, AcceptNew: cfg.acceptNew})
}

func main() {
	if err := unix.Prctl(unix.PR_SET_DUMPABLE, 0, 0, 0, 0); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if os.Getenv("DOTFILES_ASKPASS") != "" {
		askpass()
		return
	}
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

type unlockIdentity struct {
	home, file string
	ask        func(string) (string, error)
}

func (id unlockIdentity) Unwrap(stanzas []*age.Stanza) ([]byte, error) {
	if len(stanzas) == 1 && stanzas[0].Type == "scrypt" {
		if id.file != "" {
			return nil, errors.New("profile uses a passphrase, omit --private-key")
		}
		pass, err := id.ask("Profile passphrase: ")
		if err != nil {
			return nil, err
		}
		key, err := age.NewScryptIdentity(pass)
		if err != nil {
			return nil, err
		}
		key.SetMaxWorkFactor(19)
		return key.Unwrap(stanzas)
	}
	if id.file != "" {
		return id.tryKey(id.file, stanzas)
	}
	for _, name := range defaultKeys {
		key, err := id.tryKey(filepath.Join(id.home, ".ssh", name), stanzas)
		if errors.Is(err, os.ErrNotExist) || errors.Is(err, age.ErrIncorrectIdentity) {
			continue
		}
		return key, err
	}
	return nil, errors.New("no matching SSH key, specify --private-key <private-key>")
}

func (id unlockIdentity) tryKey(path string, stanzas []*age.Stanza) ([]byte, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	defer clear(data)
	key, err := agessh.ParseIdentity(data)
	var missing *ssh.PassphraseMissingError
	if errors.As(err, &missing) {
		if missing.PublicKey == nil {
			return nil, errors.New("encrypted key must use OpenSSH format")
		}
		key, err = agessh.NewEncryptedSSHIdentity(missing.PublicKey, data, func() ([]byte, error) {
			pass, err := id.ask("SSH key passphrase: ")
			return []byte(pass), err
		})
	}
	if err != nil {
		return nil, err
	}
	return key.Unwrap(stanzas)
}

var githubUser = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,38}$`)

func githubKeys(user string) ([]byte, error) {
	if !githubUser.MatchString(user) {
		return nil, errors.New("invalid GitHub username")
	}
	client := http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Get("https://github.com/" + user + ".keys")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GitHub keys: %s", resp.Status)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if len(b) == 1<<20 {
		return nil, errors.New("key list too large")
	}
	return b, err
}

func chooseRecipients(data []byte, display io.Writer, read io.Reader) ([]age.Recipient, error) {
	var keys []age.Recipient
	for _, line := range strings.Split(string(data), "\n") {
		k, _, _, _, err := ssh.ParseAuthorizedKey([]byte(line))
		if err != nil {
			continue
		}
		recipient, err := agessh.ParseRecipient(string(ssh.MarshalAuthorizedKey(k)))
		if err != nil {
			continue
		}
		keys = append(keys, recipient)
		fmt.Fprintf(display, "%d  %s  %s\n", len(keys), k.Type(), ssh.FingerprintSHA256(k))
	}
	if len(keys) == 0 {
		return nil, errors.New("no supported Ed25519 or RSA public keys")
	}
	fmt.Fprintln(display, "Verify the fingerprints. Each selected key can decrypt independently.")
	fmt.Fprint(display, "Select keys (e.g. 1,3) [all]: ")
	line, err := bufio.NewReader(read).ReadString('\n')
	if err != nil {
		return nil, err
	}
	line = strings.TrimSpace(line)
	if line == "" || line == "all" {
		return keys, nil
	}
	var selected []age.Recipient
	seen := make(map[int]bool)
	for _, part := range strings.Split(line, ",") {
		n, err := strconv.Atoi(strings.TrimSpace(part))
		if err != nil || n < 1 || n > len(keys) || seen[n] {
			return nil, errors.New("invalid or repeated key number")
		}
		seen[n] = true
		selected = append(selected, keys[n-1])
	}
	return selected, nil
}
