package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// Paket ZIP resmi MySQL Community (noinstall). Cabang -> patch yang diketahui;
// versi persis lain bisa disebut langsung, mis. devstack mysql install 8.4.11
var mysqlKnown = map[string]string{
	"8.0": "8.0.46",
	"8.4": "8.4.11", // LTS, default
	"9.7": "9.7.2",  // LTS
}

const mysqlDefaultBranch = "8.4"

func resolveMySQL(input string) (version string, urls []string, err error) {
	if input == "" {
		input = mysqlDefaultBranch
	}
	if isBranch(input) {
		v, ok := mysqlKnown[input]
		if !ok {
			var branches []string
			for b := range mysqlKnown {
				branches = append(branches, b)
			}
			sort.Strings(branches)
			return "", nil, fmt.Errorf("cabang MySQL %s tidak dikenal (pilihan: %s, atau sebut versi persis)",
				input, strings.Join(branches, ", "))
		}
		version = v
	} else {
		version = input
	}
	file := fmt.Sprintf("mysql-%s-winx64.zip", version)
	// Beberapa cermin resmi; dev.mysql.com kadang menolak unduhan otomatis.
	urls = []string{
		fmt.Sprintf("https://cdn.mysql.com/Downloads/MySQL-%s/%s", branchOf(version), file),
		fmt.Sprintf("https://dev.mysql.com/get/Downloads/MySQL-%s/%s", branchOf(version), file),
		"https://downloads.mysql.com/archives/get/p/23/file/" + file,
	}
	return version, urls, nil
}

func installedMySQLVersions() []string {
	entries, err := os.ReadDir(mysqlRoot())
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() && strings.HasPrefix(e.Name(), "mysql-") {
			v := strings.TrimPrefix(e.Name(), "mysql-")
			if exists(filepath.Join(mysqlDir(v), "bin", "mysqld.exe")) {
				out = append(out, v)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return compareVersion(out[i], out[j]) < 0 })
	return out
}

func installMySQL(input string) (string, error) {
	version, urls, err := resolveMySQL(input)
	if err != nil {
		return "", err
	}
	dest := mysqlDir(version)
	if exists(filepath.Join(dest, "bin", "mysqld.exe")) {
		infof("MySQL %s sudah terpasang.", version)
	} else {
		infof("Mengunduh MySQL %s (ZIP resmi, ukurannya besar ~250-330 MB)...", version)
		var zipPath string
		var dlErr error
		for _, url := range urls {
			zipPath, dlErr = downloadFile(url, fmt.Sprintf("mysql-%s-winx64.zip", version), "")
			if dlErr == nil {
				break
			}
			if strings.Contains(dlErr.Error(), "no space") {
				return "", dlErr
			}
			infof("  cermin gagal (%v), mencoba berikutnya...", dlErr)
		}
		if dlErr != nil {
			return "", dlErr
		}
		infof("Mengekstrak MySQL ke %s (bisa beberapa menit, jangan tutup terminal)...", dest)
		// Zip MySQL berisi folder mysql-<versi>-winx64/ di dalamnya.
		if err := unzip(zipPath, dest, true); err != nil {
			return "", err
		}
		if !exists(filepath.Join(dest, "bin", "mysqld.exe")) {
			return "", fmt.Errorf("ekstrak MySQL selesai tapi mysqld.exe tidak ditemukan di %s", dest)
		}
	}
	cfg := loadConfig()
	cfg.MySQL = version
	if err := saveConfig(cfg); err != nil {
		return "", err
	}
	if err := generateMyIni(); err != nil {
		return "", err
	}
	if err := initMySQLData(); err != nil {
		return "", err
	}
	if err := setEnv(); err != nil {
		infof("Peringatan: gagal set env: %v", err)
	}
	infof("MySQL %s terpasang di %s (port %d, user root tanpa password, khusus lokal)",
		version, dest, cfg.MySQLPort)
	return version, nil
}

func myIniPath() string { return filepath.Join(etcDir(), "my.ini") }

var bindAddressRe = regexp.MustCompile(`(?m)^\s*bind-address\s*=\s*(\S+)\s*$`)

func generateMyIni() error {
	cfg := loadConfig()
	if cfg.MySQL == "" {
		return fmt.Errorf("MySQL belum terpasang")
	}
	// bind-address: dari devstack.json bila diatur lewat
	// `devstack config mysql-bind`, selain itu pertahankan edit manual
	// di my.ini yang sudah ada (jangan ditimpa balik ke 127.0.0.1).
	bind := cfg.MySQLBind
	if bind == "" {
		if old, err := os.ReadFile(myIniPath()); err == nil {
			if m := bindAddressRe.FindSubmatch(old); m != nil {
				bind = string(m[1])
				cfg.MySQLBind = bind
				_ = saveConfig(cfg)
			}
		}
	}
	if bind == "" {
		bind = "127.0.0.1"
	}
	content := fmt.Sprintf(`# Dibuat otomatis oleh DevStack.
# bind-address diatur lewat: devstack config mysql-bind <ip>
# (edit manual bind-address di file ini juga dipertahankan)
[mysqld]
basedir="%s"
datadir="%s"
port=%d
bind-address=%s
character-set-server=utf8mb4
collation-server=utf8mb4_unicode_ci
log-error="%s"
pid-file="%s"
max_connections=200
innodb_buffer_pool_size=256M

[client]
port=%d
host=127.0.0.1
default-character-set=utf8mb4
`,
		slash(mysqlDir(cfg.MySQL)), slash(dataDir()), cfg.MySQLPort, bind,
		slash(filepath.Join(logsDir(), "mysql-error.log")),
		slash(filepath.Join(logsDir(), "mysql.pid")),
		cfg.MySQLPort)
	if err := os.MkdirAll(etcDir(), 0o755); err != nil {
		return err
	}
	return os.WriteFile(myIniPath(), []byte(content), 0o644)
}

// initMySQLData membuat folder data + user root tanpa password, sekali saja.
func initMySQLData() error {
	if exists(filepath.Join(dataDir(), "mysql")) {
		return nil // sudah pernah diinisialisasi
	}
	cfg := loadConfig()
	mysqld := filepath.Join(mysqlDir(cfg.MySQL), "bin", "mysqld.exe")
	if err := os.MkdirAll(dataDir(), 0o755); err != nil {
		return err
	}
	infof("Menginisialisasi data MySQL di %s ...", dataDir())
	cmd := exec.Command(mysqld,
		"--defaults-file="+myIniPath(),
		"--initialize-insecure",
		"--console")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("inisialisasi MySQL gagal: %v\n%s", err, tailLines(string(out), 15))
	}
	infof("Data MySQL siap. Login: mysql -u root (tanpa password).")
	return nil
}

func tailLines(s string, n int) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}

func cmdMySQL(args []string) error {
	if len(args) == 0 {
		cfg := loadConfig()
		installed := installedMySQLVersions()
		if len(installed) == 0 {
			infof("MySQL belum terpasang. Jalankan: devstack mysql install")
			return nil
		}
		for _, v := range installed {
			mark := " "
			if v == cfg.MySQL {
				mark = "*"
			}
			infof(" %s MySQL %s", mark, v)
		}
		infof("Port %d, data di %s", cfg.MySQLPort, dataDir())
		return nil
	}
	switch args[0] {
	case "install":
		pos := positional(args[1:])
		input := ""
		if len(pos) > 0 {
			input = pos[0]
		}
		_, err := installMySQL(input)
		return err
	case "use":
		pos := positional(args[1:])
		if len(pos) == 0 {
			return fmt.Errorf("pakai: devstack mysql use <versi>")
		}
		// terima cabang maupun versi penuh
		target := pos[0]
		if isBranch(target) {
			for _, v := range installedMySQLVersions() {
				if branchOf(v) == target {
					target = v
				}
			}
		}
		if !exists(filepath.Join(mysqlDir(target), "bin", "mysqld.exe")) {
			return fmt.Errorf("MySQL %s belum terpasang. Jalankan: devstack mysql install %s", target, pos[0])
		}
		wasRunning := isRunning("mysql")
		if wasRunning {
			if err := stopService("mysql"); err != nil {
				return err
			}
		}
		cfg := loadConfig()
		cfg.MySQL = target
		if err := saveConfig(cfg); err != nil {
			return err
		}
		if err := generateMyIni(); err != nil {
			return err
		}
		if err := setEnv(); err != nil {
			infof("Peringatan: gagal set env: %v", err)
		}
		infof("MySQL aktif sekarang: %s", target)
		infof("Catatan: folder data dipakai bersama; pindah cabang besar (8.4 ke 9.7) tidak bisa dibalik.")
		if wasRunning {
			return startService("mysql")
		}
		return nil
	default:
		return fmt.Errorf("sub-perintah mysql tidak dikenal: %s (pakai install|use)", args[0])
	}
}
