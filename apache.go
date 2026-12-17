package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// Apache Windows resmi didistribusikan sebagai build Apache Lounge.
const apacheDownloadPage = "https://www.apachelounge.com/download/"

// Cadangan bila halaman unduhan berubah format.
const apacheFallbackURL = "https://www.apachelounge.com/download/VS18/binaries/httpd-2.4.71-261112-Win64-VS18.zip"

type apacheBuild struct {
	Version string
	File    string
	URL     string
	VS      string
}

var apacheZipRe = regexp.MustCompile(`(?i)download/(VS\d+)/binaries/(httpd-([0-9.]+)-[0-9]+-Win64-(VS\d+)\.zip)`)

// parseApacheBuilds mengambil semua build Win64 dari HTML halaman unduhan.
// VS17 lebih diutamakan karena cocok dengan build PHP 8.4/8.5 (vs17);
// bila hanya ada VS18, itu yang dipakai.
func parseApacheBuilds(html string) []apacheBuild {
	seen := map[string]bool{}
	var builds []apacheBuild
	for _, m := range apacheZipRe.FindAllStringSubmatch(html, -1) {
		file := m[2]
		if seen[file] {
			continue
		}
		seen[file] = true
		builds = append(builds, apacheBuild{
			Version: m[3],
			File:    file,
			VS:      strings.ToUpper(m[4]),
			URL:     "https://www.apachelounge.com/download/" + strings.ToUpper(m[1]) + "/binaries/" + file,
		})
	}
	sort.Slice(builds, func(i, j int) bool {
		pi, pj := vsPriority(builds[i].VS), vsPriority(builds[j].VS)
		if pi != pj {
			return pi < pj
		}
		return compareVersion(builds[i].Version, builds[j].Version) > 0
	})
	return builds
}

func vsPriority(vs string) int {
	switch vs {
	case "VS17":
		return 0
	case "VS18":
		return 1
	default:
		return 2
	}
}

func fetchApacheBuild() (apacheBuild, error) {
	html, err := httpGet(apacheDownloadPage)
	if err == nil {
		if builds := parseApacheBuilds(string(html)); len(builds) > 0 {
			return builds[0], nil
		}
	}
	// Fallback versi yang diketahui.
	m := apacheZipRe.FindStringSubmatch("download/VS18/binaries/httpd-2.4.71-261112-Win64-VS18.zip")
	if m == nil {
		return apacheBuild{}, fmt.Errorf("tidak bisa membaca daftar unduhan Apache Lounge")
	}
	return apacheBuild{Version: m[3], File: m[2], VS: "VS18", URL: apacheFallbackURL}, nil
}

func installApache(force bool) (string, error) {
	cfg := loadConfig()
	if cfg.Apache != "" && !force &&
		exists(filepath.Join(apacheDir(cfg.Apache), "bin", "httpd.exe")) {
		infof("Apache %s sudah terpasang.", cfg.Apache)
		return cfg.Apache, nil
	}
	build, err := fetchApacheBuild()
	if err != nil {
		return "", err
	}
	dest := apacheDir(build.Version)
	if exists(filepath.Join(dest, "bin", "httpd.exe")) && !force {
		infof("Apache %s sudah terpasang.", build.Version)
	} else {
		infof("Mengunduh Apache %s (%s, Apache Lounge)...", build.Version, build.VS)
		zipPath, err := downloadFile(build.URL, build.File, "")
		if err != nil {
			return "", err
		}
		infof("Mengekstrak ke %s ...", dest)
		// Zip Apache Lounge berisi folder Apache24/ di dalamnya.
		if err := unzip(zipPath, dest, true); err != nil {
			return "", err
		}
		if !exists(filepath.Join(dest, "bin", "httpd.exe")) {
			return "", fmt.Errorf("ekstrak Apache selesai tapi httpd.exe tidak ditemukan di %s", dest)
		}
	}
	cfg.Apache = build.Version
	if err := saveConfig(cfg); err != nil {
		return "", err
	}
	if err := generateHttpdConf(); err != nil {
		return "", err
	}
	infof("Apache %s terpasang di %s", build.Version, dest)
	return build.Version, nil
}

// generateHttpdConf menulis etc/httpd.conf lengkap: DocumentRoot www,
// mod_php sesuai PHP aktif, alias /phpmyadmin, dan vhost tambahan.
func generateHttpdConf() error {
	cfg := loadConfig()
	if cfg.Apache == "" {
		return fmt.Errorf("Apache belum terpasang")
	}
	srvRoot := slash(apacheDir(cfg.Apache))
	modules := srvRoot + "/modules"
	var b strings.Builder
	fmt.Fprintf(&b, `# Dibuat otomatis oleh DevStack. Edit lewat devstack config / vhost,
# perubahan manual di file ini akan ditimpa saat ganti versi PHP.
ServerRoot "%s"
ServerName localhost
Listen %d
PidFile "%s"
ErrorLog "%s"
LogLevel warn
TypesConfig "%s/conf/mime.types"

`,
		srvRoot, cfg.ApachePort,
		slash(filepath.Join(logsDir(), "httpd.pid")),
		slash(filepath.Join(logsDir(), "apache-error.log")),
		srvRoot)

	// Hanya muat modul yang filenya benar-benar ada. Di build Windows,
	// mpm_winnt sudah built-in (tidak ada mod_mpm_winnt.so), dan daftar
	// modul bisa berubah antar rilis Apache Lounge.
	apacheModules := []struct{ name, file string }{
		{"mpm_winnt_module", "mod_mpm_winnt.so"},
		{"authn_core_module", "mod_authn_core.so"},
		{"authz_core_module", "mod_authz_core.so"},
		{"authz_host_module", "mod_authz_host.so"},
		{"access_compat_module", "mod_access_compat.so"},
		{"dir_module", "mod_dir.so"},
		{"mime_module", "mod_mime.so"},
		{"log_config_module", "mod_log_config.so"},
		{"env_module", "mod_env.so"},
		{"setenvif_module", "mod_setenvif.so"},
		{"headers_module", "mod_headers.so"},
		{"rewrite_module", "mod_rewrite.so"},
		{"alias_module", "mod_alias.so"},
		{"negotiation_module", "mod_negotiation.so"},
	}
	for _, m := range apacheModules {
		if exists(filepath.Join(apacheDir(cfg.Apache), "modules", m.file)) {
			fmt.Fprintf(&b, "LoadModule %s \"%s/%s\"\n", m.name, modules, m.file)
		}
	}

	if cfg.PHPActive != "" {
		phpHome := slash(phpDir(cfg.PHPActive))
		fmt.Fprintf(&b, `
# PHP %s sebagai modul Apache (mod_php)
LoadModule php_module "%s/php8apache2_4.dll"
PHPIniDir "%s"
<FilesMatch "\.php$">
    SetHandler application/x-httpd-php
</FilesMatch>
`, cfg.PHPActive, phpHome, slash(phpIniDir(cfg.PHPActive)))
	}

	fmt.Fprintf(&b, `
DirectoryIndex index.php index.html index.htm

DocumentRoot "%s"
<Directory "%s">
    Options Indexes FollowSymLinks
    AllowOverride All
    Require all granted
</Directory>

<Directory />
    AllowOverride none
    Require all denied
</Directory>

<Files ".ht*">
    Require all denied
</Files>

CustomLog "%s" common
`, slash(wwwDir()), slash(wwwDir()),
		slash(filepath.Join(logsDir(), "apache-access.log")))

	if exists(pmaDir()) {
		fmt.Fprintf(&b, `
Alias /phpmyadmin "%s"
<Directory "%s">
    Options FollowSymLinks
    AllowOverride All
    Require local
</Directory>
`, slash(pmaDir()), slash(pmaDir()))
	}

	fmt.Fprintf(&b, `
# Virtual host tambahan dari: devstack vhost add <nama>
IncludeOptional "%s"
`, slash(filepath.Join(etcDir(), "vhosts.conf")))

	if err := os.MkdirAll(etcDir(), 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(etcDir(), "httpd.conf"), []byte(b.String()), 0o644)
}

func httpdConfPath() string { return filepath.Join(etcDir(), "httpd.conf") }

func cmdApache(args []string) error {
	if len(args) == 0 {
		cfg := loadConfig()
		if cfg.Apache == "" {
			infof("Apache belum terpasang. Jalankan: devstack apache install")
		} else {
			infof("Apache %s (%s), port %d", cfg.Apache, apacheDir(cfg.Apache), cfg.ApachePort)
		}
		return nil
	}
	switch args[0] {
	case "install":
		_, err := installApache(hasFlag(args, "force"))
		return err
	case "upgrade":
		wasRunning := isRunning("apache")
		if wasRunning {
			if err := stopService("apache"); err != nil {
				return err
			}
		}
		if _, err := installApache(true); err != nil {
			return err
		}
		if wasRunning {
			return startService("apache")
		}
		return nil
	default:
		return fmt.Errorf("sub-perintah apache tidak dikenal: %s (pakai install|upgrade)", args[0])
	}
}

// cmdVhost: devstack vhost add blog  ->  http://blog.test (folder www/blog)
func cmdVhost(args []string) error {
	if len(args) == 0 || args[0] == "list" {
		data, err := os.ReadFile(filepath.Join(etcDir(), "vhosts.conf"))
		if err != nil || len(data) == 0 {
			infof("Belum ada virtual host. Tambah: devstack vhost add blog")
			return nil
		}
		fmt.Print(string(data))
		return nil
	}
	if args[0] != "add" || len(args) < 2 {
		return fmt.Errorf("pakai: devstack vhost add <nama> [folder-di-www]")
	}
	name := strings.ToLower(args[1])
	folder := name
	if len(args) >= 3 {
		folder = args[2]
	}
	cfg := loadConfig()
	docRoot := filepath.Join(wwwDir(), folder)
	if err := os.MkdirAll(docRoot, 0o755); err != nil {
		return err
	}
	block := fmt.Sprintf(`
<VirtualHost *:%d>
    ServerName %s.test
    DocumentRoot "%s"
    <Directory "%s">
        AllowOverride All
        Require all granted
    </Directory>
    ErrorLog "%s"
</VirtualHost>
`, cfg.ApachePort, name, slash(docRoot), slash(docRoot),
		slash(filepath.Join(logsDir(), "vhost-"+name+"-error.log")))
	f, err := os.OpenFile(filepath.Join(etcDir(), "vhosts.conf"),
		os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	if _, err := f.WriteString(block); err != nil {
		f.Close()
		return err
	}
	f.Close()
	infof("Virtual host %s.test -> %s", name, docRoot)
	infof("Tambahkan baris ini ke C:\\Windows\\System32\\drivers\\etc\\hosts (butuh admin):")
	infof("  127.0.0.1 %s.test", name)
	if isRunning("apache") {
		infof("Me-restart Apache...")
		return restartService("apache")
	}
	return nil
}
