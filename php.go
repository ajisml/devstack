package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// Sumber resmi build PHP Windows. releases.json berisi cabang yang masih
// didukung beserta path zip + sha256 untuk tiap varian.
const phpReleasesURL = "https://downloads.php.net/~windows/releases/releases.json"
const phpBaseURL = "https://downloads.php.net/~windows/releases/"
const phpArchiveURL = "https://downloads.php.net/~windows/releases/archives/"

type phpBuild struct {
	Zip struct {
		Path   string `json:"path"`
		Size   string `json:"size"`
		SHA256 string `json:"sha256"`
	} `json:"zip"`
}

type phpBranch struct {
	Version string
	Builds  map[string]phpBuild
}

func (b *phpBranch) UnmarshalJSON(data []byte) error {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	b.Builds = map[string]phpBuild{}
	for k, v := range raw {
		if k == "version" {
			_ = json.Unmarshal(v, &b.Version)
			continue
		}
		var build phpBuild
		if err := json.Unmarshal(v, &build); err == nil && build.Zip.Path != "" {
			b.Builds[k] = build
		}
	}
	return nil
}

// tsBuild memilih build Thread Safe x64 (wajib untuk mod_php di Apache).
func (b phpBranch) tsBuild() (phpBuild, bool) {
	var keys []string
	for k := range b.Builds {
		if strings.HasPrefix(k, "ts-") && strings.HasSuffix(k, "-x64") {
			keys = append(keys, k)
		}
	}
	if len(keys) == 0 {
		return phpBuild{}, false
	}
	sort.Strings(keys)
	return b.Builds[keys[len(keys)-1]], true
}

func fetchPHPReleases() (map[string]phpBranch, error) {
	body, err := httpGet(phpReleasesURL)
	if err != nil {
		return nil, fmt.Errorf("ambil daftar rilis PHP: %w", err)
	}
	var releases map[string]phpBranch
	if err := json.Unmarshal(body, &releases); err != nil {
		return nil, fmt.Errorf("parse releases.json PHP: %w", err)
	}
	return releases, nil
}

func sortedBranches(releases map[string]phpBranch) []string {
	var branches []string
	for b := range releases {
		branches = append(branches, b)
	}
	sort.Slice(branches, func(i, j int) bool {
		return compareVersion(branches[i], branches[j]) < 0
	})
	return branches
}

// compilerTag menebak tag compiler build Windows per cabang PHP, untuk
// versi lama yang sudah tidak ada di releases.json (diambil dari arsip).
func compilerTags(branch string) []string {
	switch {
	case compareVersion(branch, "8.6") >= 0:
		return []string{"vs18", "vs17"}
	case compareVersion(branch, "8.4") >= 0:
		return []string{"vs17"}
	case compareVersion(branch, "8.0") >= 0:
		return []string{"vs16"}
	default:
		return []string{"vc15"}
	}
}

type phpPackage struct {
	Version string
	URL     string
	SHA256  string
}

// resolvePHP mengubah input "8.3" atau "8.3.36" menjadi paket unduhan.
func resolvePHP(input string) (phpPackage, error) {
	releases, err := fetchPHPReleases()
	if err != nil {
		return phpPackage{}, err
	}
	branch := branchOf(input)
	if rel, ok := releases[branch]; ok && (isBranch(input) || input == rel.Version) {
		build, ok := rel.tsBuild()
		if !ok {
			return phpPackage{}, fmt.Errorf("build Thread Safe x64 PHP %s tidak ditemukan", branch)
		}
		return phpPackage{
			Version: rel.Version,
			URL:     phpBaseURL + build.Zip.Path,
			SHA256:  build.Zip.SHA256,
		}, nil
	}
	if isBranch(input) {
		return phpPackage{}, fmt.Errorf("cabang PHP %s tidak ada di rilis resmi (coba: devstack php list)", input)
	}
	// Versi persis yang sudah diarsipkan: coba pola nama file arsip.
	for _, tag := range compilerTags(branch) {
		file := fmt.Sprintf("php-%s-Win32-%s-x64.zip", input, tag)
		url := phpArchiveURL + file
		if httpExists(url) {
			return phpPackage{Version: input, URL: url}, nil
		}
	}
	return phpPackage{}, fmt.Errorf("PHP %s tidak ditemukan di arsip resmi", input)
}

func installedPHPVersions() []string {
	entries, err := os.ReadDir(phpRoot())
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() && strings.HasPrefix(e.Name(), "php-") {
			v := strings.TrimPrefix(e.Name(), "php-")
			if exists(filepath.Join(phpDir(v), "php.exe")) {
				out = append(out, v)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return compareVersion(out[i], out[j]) < 0 })
	return out
}

// findInstalledPHP menerima "8.3" (pilih patch tertinggi terpasang) atau versi penuh.
func findInstalledPHP(input string) (string, bool) {
	versions := installedPHPVersions()
	if !isBranch(input) {
		for _, v := range versions {
			if v == input {
				return v, true
			}
		}
		return "", false
	}
	best := ""
	for _, v := range versions {
		if branchOf(v) == input {
			best = v // terurut naik, yang terakhir tertinggi
		}
	}
	return best, best != ""
}

func installPHP(input string) (string, error) {
	if v, ok := findInstalledPHP(input); ok && !isBranch(input) {
		infof("PHP %s sudah terpasang.", v)
		return v, nil
	}
	pkg, err := resolvePHP(input)
	if err != nil {
		return "", err
	}
	if exists(filepath.Join(phpDir(pkg.Version), "php.exe")) {
		infof("PHP %s sudah terpasang.", pkg.Version)
		return pkg.Version, nil
	}
	infof("Mengunduh PHP %s (Thread Safe x64, untuk Apache)...", pkg.Version)
	zipPath, err := downloadFile(pkg.URL, filepath.Base(pkg.URL), pkg.SHA256)
	if err != nil {
		return "", err
	}
	dest := phpDir(pkg.Version)
	infof("Mengekstrak ke %s ...", dest)
	if err := unzip(zipPath, dest, false); err != nil {
		return "", err
	}
	if !exists(filepath.Join(dest, "php.exe")) {
		return "", fmt.Errorf("ekstrak PHP %s selesai tapi php.exe tidak ditemukan", pkg.Version)
	}
	if err := generatePHPIni(pkg.Version); err != nil {
		return "", err
	}
	infof("PHP %s terpasang di %s", pkg.Version, dest)
	return pkg.Version, nil
}

var phpExtensions = []string{
	"curl", "exif", "fileinfo", "gd", "intl", "mbstring", "mysqli",
	"openssl", "pdo_mysql", "soap", "sodium", "xsl", "zip", "bz2",
}

// generatePHPIni membuat etc/php/php-<versi>/php.ini dari php.ini-development
// bawaan paket, dengan ekstensi umum diaktifkan. File yang sudah ada tidak
// ditimpa supaya editan pengguna aman.
func generatePHPIni(version string) error {
	dir := filepath.Join(etcDir(), "php", "php-"+version)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	iniPath := filepath.Join(dir, "php.ini")
	if exists(iniPath) {
		return nil
	}
	tmplPath := filepath.Join(phpDir(version), "php.ini-development")
	tmpl, err := os.ReadFile(tmplPath)
	var content string
	if err == nil {
		content = string(tmpl)
		for _, ext := range phpExtensions {
			re := regexp.MustCompile(`(?m)^;extension=` + ext + `\s*$`)
			content = re.ReplaceAllString(content, "extension="+ext)
		}
		content = regexp.MustCompile(`(?m)^;zend_extension=opcache\s*$`).
			ReplaceAllString(content, "zend_extension=opcache")
		content = regexp.MustCompile(`(?m)^;extension_dir = "ext"\s*$`).
			ReplaceAllString(content, `extension_dir = "`+slash(filepath.Join(phpDir(version), "ext"))+`"`)
	} else {
		var b strings.Builder
		b.WriteString("[PHP]\n")
		b.WriteString(`extension_dir = "` + slash(filepath.Join(phpDir(version), "ext")) + "\"\n")
		for _, ext := range phpExtensions {
			b.WriteString("extension=" + ext + "\n")
		}
		content = b.String()
	}
	content += fmt.Sprintf(`
; --- ditambahkan DevStack ---
date.timezone = Asia/Jakarta
memory_limit = 512M
upload_max_filesize = 64M
post_max_size = 64M
max_execution_time = 120
display_errors = On
log_errors = On
error_log = "%s"
session.save_path = "%s"
opcache.enable = 1
`, slash(filepath.Join(logsDir(), "php-error.log")), slash(tmpDir()))
	return os.WriteFile(iniPath, []byte(content), 0o644)
}

func phpIniDir(version string) string {
	return filepath.Join(etcDir(), "php", "php-"+version)
}

// usePHP mengaktifkan versi PHP: config, httpd.conf, env, dan restart Apache
// bila sedang jalan.
func usePHP(input string) error {
	version, ok := findInstalledPHP(input)
	if !ok {
		return fmt.Errorf("PHP %s belum terpasang. Jalankan: devstack php install %s", input, input)
	}
	cfg := loadConfig()
	apacheWasRunning := isRunning("apache")
	cfg.PHPActive = version
	if err := saveConfig(cfg); err != nil {
		return err
	}
	if err := generatePHPIni(version); err != nil {
		return err
	}
	if cfg.Apache != "" {
		if err := generateHttpdConf(); err != nil {
			return err
		}
	}
	if err := setEnv(); err != nil {
		infof("Peringatan: gagal set env: %v", err)
	}
	infof("PHP aktif sekarang: %s", version)
	infof("Buka terminal baru agar `php -v` memakai versi ini.")
	if apacheWasRunning {
		infof("Me-restart Apache agar memakai PHP %s...", version)
		if err := restartService("apache"); err != nil {
			return err
		}
	}
	return nil
}

func cmdPHP(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("pakai: devstack php list|install|use|upgrade|remove|current")
	}
	switch args[0] {
	case "list":
		cfg := loadConfig()
		installed := installedPHPVersions()
		infof("PHP terpasang:")
		if len(installed) == 0 {
			infof("  (belum ada)")
		}
		for _, v := range installed {
			mark := " "
			if v == cfg.PHPActive {
				mark = "*"
			}
			infof(" %s %s", mark, v)
		}
		infof("")
		infof("Cabang PHP resmi yang bisa dipasang (patch terbaru):")
		releases, err := fetchPHPReleases()
		if err != nil {
			return err
		}
		for _, branch := range sortedBranches(releases) {
			infof("  %s -> %s", branch, releases[branch].Version)
		}
		infof("")
		infof("Pasang: devstack php install 8.3    Aktifkan: devstack php use 8.3")
		return nil
	case "install":
		pos := positional(args[1:])
		if len(pos) == 0 {
			return fmt.Errorf("pakai: devstack php install <versi>, contoh: devstack php install 8.3")
		}
		version, err := installPHP(pos[0])
		if err != nil {
			return err
		}
		if loadConfig().PHPActive == "" || hasFlag(args, "use") {
			return usePHP(version)
		}
		infof("Aktifkan dengan: devstack php use %s", version)
		return nil
	case "use":
		pos := positional(args[1:])
		if len(pos) == 0 {
			return fmt.Errorf("pakai: devstack php use <versi>, contoh: devstack php use 8.3")
		}
		return usePHP(pos[0])
	case "upgrade":
		pos := positional(args[1:])
		branch := ""
		if len(pos) > 0 {
			branch = branchOf(pos[0])
		} else if cfg := loadConfig(); cfg.PHPActive != "" {
			branch = branchOf(cfg.PHPActive)
		} else {
			return fmt.Errorf("belum ada PHP aktif; sebutkan cabang: devstack php upgrade 8.4")
		}
		releases, err := fetchPHPReleases()
		if err != nil {
			return err
		}
		rel, ok := releases[branch]
		if !ok {
			return fmt.Errorf("cabang PHP %s sudah tidak dirilis resmi", branch)
		}
		if cur, ok := findInstalledPHP(branch); ok && compareVersion(cur, rel.Version) >= 0 {
			infof("PHP %s sudah patch terbaru (%s).", branch, cur)
			return usePHP(cur)
		}
		version, err := installPHP(branch)
		if err != nil {
			return err
		}
		return usePHP(version)
	case "remove":
		pos := positional(args[1:])
		if len(pos) == 0 {
			return fmt.Errorf("pakai: devstack php remove <versi>")
		}
		version, ok := findInstalledPHP(pos[0])
		if !ok {
			return fmt.Errorf("PHP %s tidak terpasang", pos[0])
		}
		if loadConfig().PHPActive == version {
			return fmt.Errorf("PHP %s sedang aktif; aktifkan versi lain dulu", version)
		}
		if err := os.RemoveAll(phpDir(version)); err != nil {
			return err
		}
		infof("PHP %s dihapus.", version)
		return nil
	case "current":
		cfg := loadConfig()
		if cfg.PHPActive == "" {
			infof("Belum ada PHP aktif.")
		} else {
			infof("%s (%s)", cfg.PHPActive, phpDir(cfg.PHPActive))
		}
		return nil
	default:
		return fmt.Errorf("sub-perintah php tidak dikenal: %s", args[0])
	}
}
