package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

const appName = "DevStack"
const appVersion = "0.1.4"

// Config disimpan di <root>/devstack.json
type Config struct {
	PHPActive  string `json:"php_active,omitempty"`
	Apache     string `json:"apache,omitempty"`
	MySQL      string `json:"mysql,omitempty"`
	ApachePort int    `json:"apache_port,omitempty"`
	MySQLPort  int    `json:"mysql_port,omitempty"`
	MySQLBind  string `json:"mysql_bind,omitempty"`
	Blowfish   string `json:"blowfish,omitempty"`
}

func rootDir() string {
	if v := os.Getenv("DEVSTACK_HOME"); v != "" {
		return v
	}
	if runtime.GOOS == "windows" {
		return `C:\DevStack`
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "DevStack")
}

func binDir() string   { return filepath.Join(rootDir(), "bin") }
func wwwDir() string   { return filepath.Join(rootDir(), "www") }
func etcDir() string   { return filepath.Join(rootDir(), "etc") }
func logsDir() string  { return filepath.Join(rootDir(), "logs") }
func tmpDir() string   { return filepath.Join(rootDir(), "tmp") }
func dataDir() string  { return filepath.Join(rootDir(), "data", "mysql") }
func cacheDir() string { return filepath.Join(rootDir(), "cache") }

func phpRoot() string { return filepath.Join(binDir(), "php") }
func phpDir(v string) string {
	return filepath.Join(phpRoot(), "php-"+v)
}
func apacheRoot() string { return filepath.Join(binDir(), "apache") }
func apacheDir(v string) string {
	return filepath.Join(apacheRoot(), "httpd-"+v)
}
func mysqlRoot() string { return filepath.Join(binDir(), "mysql") }
func mysqlDir(v string) string {
	return filepath.Join(mysqlRoot(), "mysql-"+v)
}
func pmaDir() string { return filepath.Join(binDir(), "phpmyadmin") }

func configPath() string { return filepath.Join(rootDir(), "devstack.json") }

func loadConfig() Config {
	cfg := Config{ApachePort: 80, MySQLPort: 3306}
	b, err := os.ReadFile(configPath())
	if err == nil {
		_ = json.Unmarshal(b, &cfg)
	}
	if cfg.ApachePort == 0 {
		cfg.ApachePort = 80
	}
	if cfg.MySQLPort == 0 {
		cfg.MySQLPort = 3306
	}
	return cfg
}

func saveConfig(cfg Config) error {
	if err := os.MkdirAll(rootDir(), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(configPath(), append(b, '\n'), 0o644)
}

func ensureDirs() error {
	for _, d := range []string{
		rootDir(), binDir(), phpRoot(), apacheRoot(), mysqlRoot(),
		wwwDir(), etcDir(), logsDir(), tmpDir(), cacheDir(),
		filepath.Join(rootDir(), "data"),
	} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return err
		}
	}
	// Halaman awal www/index.php kalau belum ada isinya.
	idx := filepath.Join(wwwDir(), "index.php")
	if _, err := os.Stat(idx); os.IsNotExist(err) {
		_ = os.WriteFile(idx, []byte(indexPHP), 0o644)
	}
	return nil
}

const indexPHP = `<!doctype html>
<html lang="id"><head><meta charset="utf-8"><title>DevStack</title>
<style>body{font-family:system-ui,sans-serif;max-width:640px;margin:60px auto;padding:0 20px;color:#1f2937}
a{color:#2563eb}code{background:#f3f4f6;padding:2px 6px;border-radius:4px}</style></head>
<body><h1>DevStack jalan.</h1>
<p>PHP <?php echo PHP_VERSION; ?> &middot; Apache <?php echo $_SERVER['SERVER_SOFTWARE'] ?? ''; ?></p>
<p>Folder proyek: <code><?php echo __DIR__; ?></code></p>
<p><a href="/phpmyadmin/">Buka phpMyAdmin</a> &middot; <a href="/?info=1">phpinfo()</a></p>
<?php if (isset($_GET['info'])) { phpinfo(); } ?>
</body></html>
`

func exeName(name string) string {
	if runtime.GOOS == "windows" {
		return name + ".exe"
	}
	return name
}

// slash mengubah path Windows jadi forward-slash untuk file konfigurasi Apache/MySQL/PHP.
func slash(p string) string { return strings.ReplaceAll(p, `\`, "/") }

func exists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func parseVersion(v string) []int {
	parts := strings.Split(strings.TrimSpace(v), ".")
	out := make([]int, 0, len(parts))
	for _, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil {
			// buang suffix non-angka, mis. "36-1"
			digits := ""
			for _, c := range p {
				if c >= '0' && c <= '9' {
					digits += string(c)
				} else {
					break
				}
			}
			n, _ = strconv.Atoi(digits)
		}
		out = append(out, n)
	}
	return out
}

// compareVersion: -1 bila a<b, 0 sama, 1 bila a>b.
func compareVersion(a, b string) int {
	pa, pb := parseVersion(a), parseVersion(b)
	for i := 0; i < len(pa) || i < len(pb); i++ {
		var x, y int
		if i < len(pa) {
			x = pa[i]
		}
		if i < len(pb) {
			y = pb[i]
		}
		if x != y {
			if x < y {
				return -1
			}
			return 1
		}
	}
	return 0
}

func branchOf(v string) string {
	parts := strings.Split(v, ".")
	if len(parts) >= 2 {
		return parts[0] + "." + parts[1]
	}
	return v
}

func isBranch(v string) bool { return len(strings.Split(v, ".")) == 2 }

func randomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "devstack-blowfish-secret-change-me"
	}
	return hex.EncodeToString(b)
}

func copyFile(src, dst string) error {
	in, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	return os.WriteFile(dst, in, 0o755)
}

func flagValue(args []string, name, def string) string {
	for i, a := range args {
		if a == "--"+name && i+1 < len(args) {
			return args[i+1]
		}
		if strings.HasPrefix(a, "--"+name+"=") {
			return strings.TrimPrefix(a, "--"+name+"=")
		}
	}
	return def
}

func hasFlag(args []string, name string) bool {
	for _, a := range args {
		if a == "--"+name {
			return true
		}
	}
	return false
}

// positional mengambil argumen non-flag pertama setelah melewati nilai flag.
func positional(args []string) []string {
	var out []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if strings.HasPrefix(a, "--") {
			if !strings.Contains(a, "=") {
				i++ // lewati nilainya
			}
			continue
		}
		out = append(out, a)
	}
	return out
}

func infof(format string, args ...any) {
	fmt.Printf(format+"\n", args...)
}

// mysqlBind mengembalikan bind-address efektif MySQL (default lokal saja).
func mysqlBind(cfg Config) string {
	if cfg.MySQLBind != "" {
		return cfg.MySQLBind
	}
	return "127.0.0.1"
}
