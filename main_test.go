package main

import (
	"archive/zip"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCompareVersion(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"8.3.36", "8.3.9", 1},
		{"8.4", "8.10", -1},
		{"8.4.11", "8.4.11", 0},
		{"9.7.2", "8.4.11", 1},
	}
	for _, c := range cases {
		if got := compareVersion(c.a, c.b); got != c.want {
			t.Errorf("compareVersion(%q,%q)=%d, mau %d", c.a, c.b, got, c.want)
		}
	}
}

func TestParseApacheBuildsPrefersVS17(t *testing.T) {
	html := `
	<a href="download/VS18/binaries/httpd-2.4.71-261112-Win64-VS18.zip">x</a>
	<a href="download/VS17/binaries/httpd-2.4.66-251206-Win64-VS17.zip">y</a>
	<a href="download/VS17/binaries/httpd-2.4.66-251206-Win64-VS17.zip">dup</a>`
	builds := parseApacheBuilds(html)
	if len(builds) != 2 {
		t.Fatalf("dapat %d build, mau 2", len(builds))
	}
	if builds[0].VS != "VS17" || builds[0].Version != "2.4.66" {
		t.Errorf("build pertama = %+v, mau VS17 2.4.66", builds[0])
	}
	if !strings.HasSuffix(builds[0].URL, "httpd-2.4.66-251206-Win64-VS17.zip") {
		t.Errorf("URL salah: %s", builds[0].URL)
	}
}

func TestPHPBranchUnmarshalAndTSBuild(t *testing.T) {
	raw := `{"8.4":{"version":"8.4.27",
		"ts-vs17-x64":{"zip":{"path":"php-8.4.27-Win32-vs17-x64.zip","size":"33MB","sha256":"abc"}},
		"nts-vs17-x64":{"zip":{"path":"php-8.4.27-nts-Win32-vs17-x64.zip","size":"33MB","sha256":"def"}},
		"source":{"path":"php-8.4.27-src.zip"}}}`
	var releases map[string]phpBranch
	if err := json.Unmarshal([]byte(raw), &releases); err != nil {
		t.Fatal(err)
	}
	build, ok := releases["8.4"].tsBuild()
	if !ok || build.Zip.SHA256 != "abc" {
		t.Errorf("tsBuild salah: %+v ok=%v", build, ok)
	}
}

func TestResolveMySQL(t *testing.T) {
	v, urls, err := resolveMySQL("8.4")
	if err != nil || v != "8.4.11" || len(urls) == 0 ||
		!strings.Contains(urls[0], "MySQL-8.4/mysql-8.4.11-winx64.zip") {
		t.Errorf("resolveMySQL(8.4) = %q %v %v", v, urls, err)
	}
	if _, _, err := resolveMySQL("5.7"); err == nil {
		t.Error("resolveMySQL(5.7) harusnya error")
	}
	v, _, err = resolveMySQL("8.4.9")
	if err != nil || v != "8.4.9" {
		t.Errorf("resolveMySQL(8.4.9) = %q %v", v, err)
	}
}

func TestUnzipStripTopAndSlipProtection(t *testing.T) {
	dir := t.TempDir()
	zipPath := filepath.Join(dir, "a.zip")
	f, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	w, _ := zw.Create("Apache24/bin/httpd.exe")
	_, _ = w.Write([]byte("MZ"))
	w, _ = zw.Create("Apache24/../../evil.txt")
	_, _ = w.Write([]byte("x"))
	_ = zw.Close()
	_ = f.Close()

	dest := filepath.Join(dir, "out")
	if err := unzip(zipPath, dest, true); err == nil {
		t.Error("unzip harus menolak entri Apache24/../../evil.txt")
	}
	if !exists(filepath.Join(dest, "bin", "httpd.exe")) {
		t.Error("stripTop gagal: bin/httpd.exe tidak ada")
	}
	if exists(filepath.Join(dir, "evil.txt")) {
		t.Error("zip slip lolos!")
	}
}

func TestGenerateHttpdConf(t *testing.T) {
	home := t.TempDir()
	t.Setenv("DEVSTACK_HOME", home)
	if err := ensureDirs(); err != nil {
		t.Fatal(err)
	}
	cfg := Config{Apache: "2.4.66", PHPActive: "8.4.27", ApachePort: 8080, MySQLPort: 3306}
	if err := saveConfig(cfg); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(pmaDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	// Hanya sebagian modul ada; mpm_winnt built-in di Windows (tanpa .so).
	modDir := filepath.Join(apacheDir(cfg.Apache), "modules")
	if err := os.MkdirAll(modDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"mod_rewrite.so", "mod_dir.so"} {
		if err := os.WriteFile(filepath.Join(modDir, f), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := generateHttpdConf(); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(httpdConfPath())
	if err != nil {
		t.Fatal(err)
	}
	conf := string(b)
	for _, want := range []string{
		"Listen 8080",
		"php8apache2_4.dll",
		"PHPIniDir",
		"Alias /phpmyadmin",
		"DocumentRoot",
		"mod_rewrite.so",
		"mod_dir.so",
	} {
		if !strings.Contains(conf, want) {
			t.Errorf("httpd.conf tidak mengandung %q", want)
		}
	}
	if strings.Contains(conf, "mod_mpm_winnt.so") {
		t.Error("httpd.conf memuat mod_mpm_winnt.so yang tidak ada filenya")
	}
	if strings.Contains(conf, `\`) && !strings.Contains(conf, `\.php`) {
		t.Errorf("httpd.conf masih mengandung backslash path:\n%s", conf)
	}
}

func TestGeneratePHPIni(t *testing.T) {
	home := t.TempDir()
	t.Setenv("DEVSTACK_HOME", home)
	if err := ensureDirs(); err != nil {
		t.Fatal(err)
	}
	phpHome := phpDir("8.4.27")
	if err := os.MkdirAll(phpHome, 0o755); err != nil {
		t.Fatal(err)
	}
	tmpl := "[PHP]\n;extension=curl\n;extension=mysqli\n;zend_extension=opcache\n;extension_dir = \"ext\"\n"
	if err := os.WriteFile(filepath.Join(phpHome, "php.ini-development"), []byte(tmpl), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := generatePHPIni("8.4.27"); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(phpIniDir("8.4.27"), "php.ini"))
	if err != nil {
		t.Fatal(err)
	}
	ini := string(b)
	for _, want := range []string{"extension=curl", "extension=mysqli", "zend_extension=opcache",
		"date.timezone = Asia/Jakarta", "extension_dir = "} {
		if !strings.Contains(ini, want) {
			t.Errorf("php.ini tidak mengandung %q", want)
		}
	}
	// File yang sudah ada tidak ditimpa.
	if err := os.WriteFile(filepath.Join(phpIniDir("8.4.27"), "php.ini"), []byte("custom"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := generatePHPIni("8.4.27"); err != nil {
		t.Fatal(err)
	}
	b, _ = os.ReadFile(filepath.Join(phpIniDir("8.4.27"), "php.ini"))
	if string(b) != "custom" {
		t.Error("php.ini custom tertimpa")
	}
}

func TestGenerateMyIniPreservesManualBind(t *testing.T) {
	home := t.TempDir()
	t.Setenv("DEVSTACK_HOME", home)
	if err := ensureDirs(); err != nil {
		t.Fatal(err)
	}
	if err := saveConfig(Config{MySQL: "8.4.11", MySQLPort: 3306}); err != nil {
		t.Fatal(err)
	}
	// Edit manual pengguna: bind ke semua interface untuk jaringan lokal.
	if err := os.WriteFile(myIniPath(), []byte("[mysqld]\nbind-address=0.0.0.0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := generateMyIni(); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(myIniPath())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "bind-address=0.0.0.0") {
		t.Errorf("edit manual bind-address tertimpa:\n%s", b)
	}
	if got := loadConfig().MySQLBind; got != "0.0.0.0" {
		t.Errorf("MySQLBind tersimpan = %q, mau 0.0.0.0", got)
	}
	// Config eksplisit menang atas isi file.
	cfg := loadConfig()
	cfg.MySQLBind = "127.0.0.1"
	if err := saveConfig(cfg); err != nil {
		t.Fatal(err)
	}
	if err := generateMyIni(); err != nil {
		t.Fatal(err)
	}
	b, _ = os.ReadFile(myIniPath())
	if !strings.Contains(string(b), "bind-address=127.0.0.1") {
		t.Errorf("config mysql-bind tidak menang:\n%s", b)
	}
}
