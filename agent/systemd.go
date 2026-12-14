package main

// The agent as a service on Linux: a systemd user service that starts it at boot and again
// whenever it stops, as the hub's (hub/systemd.go).

import (
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strings"
	"time"
)

const unitName = "ringback-agent.service"

func unitPath() string {
	dir := os.Getenv("XDG_CONFIG_HOME")
	if dir == "" {
		dir = expand("~/.config")
	}
	return filepath.Join(dir, "systemd", "user", unitName)
}

// systemdUnit runs the agent with claude's folder on its PATH, again 10 s after it stops.
func systemdUnit(exe, claudeDir string) string {
	quote := func(s string) string { return strings.NewReplacer(`\`, `\\`, `"`, `\"`, "%", "%%").Replace(s) }
	return `# Written by ringback-agent install; install again to rewrite it.
[Unit]
Description=ringback agent

[Service]
ExecStart="` + quote(exe) + `" serve
Environment="PATH=` + quote(claudeDir) + `:/usr/local/bin:/usr/bin:/bin"
Restart=always
RestartSec=10

[Install]
WantedBy=default.target
`
}

func installSystemd(exe, claudeDir string) {
	_ = exec.Command("systemctl", "--user", "stop", unitName).Run()
	_ = exec.Command("systemctl", "--user", "reset-failed", unitName).Run()
	socketFree()
	if err := os.MkdirAll(filepath.Dir(unitPath()), 0o755); err != nil {
		fail(err.Error())
	}
	if err := os.WriteFile(unitPath(), []byte(systemdUnit(exe, claudeDir)), 0o644); err != nil {
		fail(err.Error())
	}
	for _, args := range [][]string{{"daemon-reload"}, {"enable", unitName}, {"restart", unitName}} {
		if out, err := exec.Command("systemctl", append([]string{"--user"}, args...)...).CombinedOutput(); err != nil {
			fail("systemctl --user " + strings.Join(args, " ") + ": " + strings.TrimSpace(string(out)))
		}
	}
	// Without lingering, a user's services run only while they're logged in.
	lingering := true
	if u, err := user.Current(); err == nil {
		out, _ := exec.Command("loginctl", "show-user", u.Username, "--property=Linger").Output()
		if strings.TrimSpace(string(out)) != "Linger=yes" {
			if err := exec.Command("loginctl", "enable-linger", u.Username).Run(); err != nil {
				lingering = false
			}
		}
	}
	active := false
	for end := time.Now().Add(10 * time.Second); !active && time.Now().Before(end); time.Sleep(300 * time.Millisecond) {
		out, _ := exec.Command("systemctl", "--user", "is-active", unitName).Output()
		active = strings.TrimSpace(string(out)) == "active"
	}
	if !active {
		fail("The agent didn't start: `journalctl --user -u ringback-agent` says why.")
	}
	fmt.Println("The agent runs as a systemd user service (" + unitName + "), from " + exe + ": it starts at boot and again whenever it stops.")
	if !lingering {
		fmt.Println("It runs only while you're logged in: `sudo loginctl enable-linger " + os.Getenv("USER") + "` makes it run from boot.")
	}
	fmt.Println("Its log: `journalctl --user -u ringback-agent -f`. `ringback-agent uninstall` stops it.")
}

func uninstallSystemd() {
	_ = exec.Command("systemctl", "--user", "disable", "--now", unitName).Run()
	if err := os.Remove(unitPath()); err != nil && !os.IsNotExist(err) {
		fail(err.Error())
	}
	_ = exec.Command("systemctl", "--user", "daemon-reload").Run()
	fmt.Println("The agent's service is stopped and gone.")
}
