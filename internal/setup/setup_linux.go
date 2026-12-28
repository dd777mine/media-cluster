package setup

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const goos = "linux"

// Default: у root это служба всей системы, у обычного пользователя — его собственная.
func Default() Place {
	if os.Getuid() == 0 {
		return Place{Root: "/opt/media-cluster", State: "/var/lib/media-cluster", Name: "media-cluster"}
	}
	home, _ := os.UserHomeDir()
	conf, err := os.UserConfigDir()
	if err != nil {
		conf = filepath.Join(home, ".config")
	}
	return Place{Root: filepath.Join(home, ".local", "lib", "media-cluster"), State: filepath.Join(conf, "media-cluster", "agent"), Name: "media-cluster"}
}

func (p Place) unit() string {
	if os.Getuid() == 0 {
		return "/etc/systemd/system/" + p.Name + ".service"
	}
	conf, _ := os.UserConfigDir()
	return filepath.Join(conf, "systemd", "user", p.Name+".service")
}

func systemctl(args ...string) error {
	if os.Getuid() != 0 {
		args = append([]string{"--user"}, args...)
	}
	b, err := exec.Command("systemctl", args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("systemctl %s: %v %s", strings.Join(args, " "), err, strings.TrimSpace(string(b)))
	}
	return nil
}

// SetAuto включает или выключает службу systemd.
func (p Place) SetAuto(on bool) error {
	if !on {
		return systemctl("disable", p.Name)
	}
	want := "default.target"
	if os.Getuid() == 0 {
		want = "multi-user.target"
	}
	// KillMode=mixed: сначала вежливо просим сторожа, он сам закрывает остальных.
	text := fmt.Sprintf("[Unit]\nDescription=Media Cluster\nAfter=network-online.target\nWants=network-online.target\n\n[Service]\nExecStart=\"%s\" guard -dir \"%s\"\nRestart=always\nRestartSec=3\nKillMode=mixed\nTimeoutStopSec=20\n\n[Install]\nWantedBy=%s\n", p.Exe(), p.State, want)
	if err := os.MkdirAll(filepath.Dir(p.unit()), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(p.unit(), []byte(text), 0o644); err != nil {
		return err
	}
	if err := errors.Join(systemctl("daemon-reload"), systemctl("enable", p.Name)); err != nil {
		return err
	}
	if os.Getuid() != 0 { // работать и без входа в систему
		if err := exec.Command("loginctl", "enable-linger").Run(); err != nil {
			fmt.Println("[Media-Cluster] без входа в систему работать не будет. Чтобы работало: sudo loginctl enable-linger", os.Getenv("USER"))
		}
	}
	return nil
}

func (p Place) Auto() bool { return systemctl("is-enabled", "--quiet", p.Name) == nil }

// links делает команду media-cluster доступной из любой папки.
func (p Place) links() error {
	l := p.link()
	if err := os.MkdirAll(filepath.Dir(l), 0o755); err != nil {
		return err
	}
	if t, err := os.Readlink(l); err == nil && t == p.Exe() {
		return nil
	}
	if err := os.Symlink(p.Exe(), l); err != nil && !os.IsExist(err) {
		return err
	}
	return nil
}

func (p Place) link() string {
	if os.Getuid() == 0 {
		return "/usr/local/bin/" + p.Name
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".local", "bin", p.Name)
}

// Start запускает службу, если она установлена.
func (p Place) Start() bool {
	_, err := os.Stat(p.unit())
	return err == nil && systemctl("restart", p.Name) == nil
}

// Stop останавливает службу до следующей загрузки.
func (p Place) Stop() bool {
	_, err := os.Stat(p.unit())
	return err == nil && systemctl("stop", p.Name) == nil
}

func (p Place) Remove() error {
	err := systemctl("disable", "--now", p.Name)
	if e := os.Remove(p.unit()); e != nil && !os.IsNotExist(e) {
		err = errors.Join(err, e)
	}
	if t, e := os.Readlink(p.link()); e == nil && t == p.Exe() {
		os.Remove(p.link())
	}
	return errors.Join(err, systemctl("daemon-reload"))
}
