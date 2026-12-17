package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// desiredPathEntries: folder yang masuk PATH user, urut prioritas.
func desiredPathEntries() []string {
	cfg := loadConfig()
	entries := []string{rootDir()}
	if cfg.PHPActive != "" {
		entries = append(entries, phpDir(cfg.PHPActive))
	}
	if cfg.MySQL != "" {
		entries = append(entries, filepath.Join(mysqlDir(cfg.MySQL), "bin"))
	}
	if cfg.Apache != "" {
		entries = append(entries, filepath.Join(apacheDir(cfg.Apache), "bin"))
	}
	return entries
}

// setEnv menulis PATH + DEVSTACK_HOME + PHPRC ke environment user Windows
// (tanpa admin). Di OS lain hanya menampilkan baris export.
func setEnv() error {
	cfg := loadConfig()
	entries := desiredPathEntries()
	if runtime.GOOS != "windows" {
		infof("Tambahkan ke shell profile kamu:")
		infof("  export DEVSTACK_HOME=%q", rootDir())
		if cfg.PHPActive != "" {
			infof("  export PHPRC=%q", phpIniDir(cfg.PHPActive))
		}
		infof("  export PATH=%q:$PATH", strings.Join(entries, ":"))
		return nil
	}
	current, err := getUserEnv("Path")
	if err != nil {
		return err
	}
	// Buang entri lama milik DevStack, lalu taruh yang baru di depan.
	rootLower := strings.ToLower(rootDir())
	var kept []string
	for _, p := range strings.Split(current, ";") {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if strings.HasPrefix(strings.ToLower(p), rootLower) {
			continue
		}
		kept = append(kept, p)
	}
	newPath := strings.Join(append(entries, kept...), ";")
	if err := setUserEnv("Path", newPath); err != nil {
		return err
	}
	if err := setUserEnv("DEVSTACK_HOME", rootDir()); err != nil {
		return err
	}
	if cfg.PHPActive != "" {
		if err := setUserEnv("PHPRC", phpIniDir(cfg.PHPActive)); err != nil {
			return err
		}
	}
	infof("Environment user diperbarui (PATH, DEVSTACK_HOME, PHPRC).")
	return nil
}

func removeEnv() error {
	if runtime.GOOS != "windows" {
		infof("Hapus baris export DevStack dari shell profile kamu.")
		return nil
	}
	current, err := getUserEnv("Path")
	if err != nil {
		return err
	}
	rootLower := strings.ToLower(rootDir())
	var kept []string
	for _, p := range strings.Split(current, ";") {
		p = strings.TrimSpace(p)
		if p == "" || strings.HasPrefix(strings.ToLower(p), rootLower) {
			continue
		}
		kept = append(kept, p)
	}
	if err := setUserEnv("Path", strings.Join(kept, ";")); err != nil {
		return err
	}
	_ = setUserEnv("DEVSTACK_HOME", "")
	_ = setUserEnv("PHPRC", "")
	infof("Environment DevStack dibersihkan dari PATH user.")
	return nil
}

// Nilai diteruskan lewat environment proses PowerShell supaya tidak ada
// masalah quoting/injeksi.
func getUserEnv(name string) (string, error) {
	cmd := exec.Command("powershell", "-NoProfile", "-Command",
		"[Environment]::GetEnvironmentVariable($env:DS_NAME, 'User')")
	cmd.Env = append(os.Environ(), "DS_NAME="+name)
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("baca env %s: %w", name, err)
	}
	return strings.TrimRight(string(out), "\r\n"), nil
}

func setUserEnv(name, value string) error {
	cmd := exec.Command("powershell", "-NoProfile", "-Command",
		"[Environment]::SetEnvironmentVariable($env:DS_NAME, $env:DS_VALUE, 'User')")
	cmd.Env = append(os.Environ(), "DS_NAME="+name, "DS_VALUE="+value)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("set env %s: %v (%s)", name, err, strings.TrimSpace(string(out)))
	}
	return nil
}

func cmdEnv(args []string) error {
	if len(args) > 0 && args[0] == "set" {
		return setEnv()
	}
	cfg := loadConfig()
	infof("DEVSTACK_HOME = %s", rootDir())
	if cfg.PHPActive != "" {
		infof("PHPRC         = %s", phpIniDir(cfg.PHPActive))
	}
	infof("PATH yang dikelola DevStack:")
	for _, e := range desiredPathEntries() {
		infof("  %s", e)
	}
	infof("")
	infof("Terapkan ulang: devstack env set  (lalu buka terminal baru)")
	return nil
}
