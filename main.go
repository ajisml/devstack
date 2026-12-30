package main

import (
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

func main() {
	if len(os.Args) < 2 {
		printHelp()
		return
	}
	cmd := os.Args[1]
	args := os.Args[2:]
	var err error
	switch cmd {
	case "help", "-h", "--help":
		printHelp()
	case "version", "-v", "--version":
		infof("%s %s (%s/%s)", appName, appVersion, runtime.GOOS, runtime.GOARCH)
	case "install":
		err = cmdInstall(args)
	case "setup":
		err = cmdSetup(args)
	case "uninstall":
		err = cmdUninstall()
	case "php":
		err = cmdPHP(args)
	case "apache":
		err = cmdApache(args)
	case "mysql":
		err = cmdMySQL(args)
	case "pma", "phpmyadmin":
		err = cmdPMA(args)
	case "start":
		err = cmdStart(args)
	case "stop":
		err = cmdStop(args)
	case "restart":
		err = cmdRestart(args)
	case "status":
		err = cmdStatus()
	case "env":
		err = cmdEnv(args)
	case "config":
		err = cmdConfig(args)
	case "vhost":
		err = cmdVhost(args)
	case "open":
		err = cmdOpen(args)
	case "doctor":
		err = cmdDoctor()
	case "upgrade":
		err = cmdUpgrade()
	default:
		fmt.Fprintf(os.Stderr, "Perintah tidak dikenal: %s\n\n", cmd)
		printHelp()
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}

func printHelp() {
	fmt.Printf(`%s %s - stack lokal ala Laragon, versi CLI saja (Go)

Mulai cepat:
  devstack install            pasang devstack.exe ke C:\DevStack + set PATH
  devstack setup              unduh & pasang Apache + PHP + MySQL + phpMyAdmin
  devstack start              nyalakan MySQL + Apache
  devstack stop               matikan semuanya
  devstack status             lihat yang sedang jalan

PHP multi-versi:
  devstack php list           versi terpasang + cabang resmi yang tersedia
  devstack php install 8.3    pasang PHP 8.3 (patch terbaru)
  devstack php use 8.3        jadikan aktif (Apache + PATH + PHPRC ikut)
  devstack php upgrade        upgrade patch PHP aktif ke terbaru
  devstack php remove 8.1.34  hapus versi yang tidak aktif

Komponen:
  devstack apache install|upgrade
  devstack mysql install [8.4|9.7|8.4.11]
  devstack mysql use 9.7
  devstack pma install|upgrade

Lainnya:
  devstack restart [apache|mysql|all]
  devstack env [set]          lihat / terapkan ulang environment
  devstack config             lihat konfigurasi
  devstack config apache-port 8080
  devstack config mysql-port 3307
  devstack config mysql-bind 0.0.0.0   akses MySQL dari jaringan lokal
  devstack vhost add blog     virtual host blog.test -> www\blog
  devstack open [phpmyadmin]  buka browser
  devstack doctor             cek kesehatan instalasi
  devstack upgrade            upgrade PHP aktif + Apache + phpMyAdmin
  devstack uninstall          bersihkan PATH/env (file tidak dihapus)

Folder: %s  (www = document root, data\mysql = data, logs, etc = konfigurasi)
`, appName, appVersion, rootDir())
}

// cmdInstall menyalin exe ini ke folder tujuan dan mendaftarkan PATH user,
// supaya perintah `devstack` bisa dipanggil dari mana saja.
func cmdInstall(args []string) error {
	dir := flagValue(args, "dir", rootDir())
	if runtime.GOOS == "windows" && !strings.Contains(dir, ":") {
		return fmt.Errorf("folder tujuan harus path absolut, contoh: --dir D:\\DevStack")
	}
	// Hormati folder pilihan untuk proses ini juga.
	_ = os.Setenv("DEVSTACK_HOME", dir)
	if err := ensureDirs(); err != nil {
		return err
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	dst := filepath.Join(dir, exeName("devstack"))
	if !samePath(self, dst) {
		if err := copyFile(self, dst); err != nil {
			return fmt.Errorf("salin devstack.exe ke %s: %w (coba folder lain dengan --dir)", dst, err)
		}
		infof("devstack.exe terpasang di %s", dst)
	} else {
		infof("devstack.exe sudah berada di %s", dst)
	}
	if err := saveConfig(loadConfig()); err != nil {
		return err
	}
	if err := setEnv(); err != nil {
		return err
	}
	infof("")
	infof("Berhasil. Langkah berikutnya (buka terminal BARU dulu):")
	infof("  devstack setup     unduh Apache + PHP + MySQL + phpMyAdmin")
	infof("  devstack start     nyalakan server")
	infof("  lalu buka http://localhost dan http://localhost/phpmyadmin/")
	return nil
}

func samePath(a, b string) bool {
	aa, err1 := filepath.Abs(a)
	bb, err2 := filepath.Abs(b)
	return err1 == nil && err2 == nil && strings.EqualFold(aa, bb)
}

// cmdSetup memasang semua komponen dalam satu perintah.
func cmdSetup(args []string) error {
	phpInput := flagValue(args, "php", "8.4")
	mysqlInput := flagValue(args, "mysql", mysqlDefaultBranch)
	if err := ensureDirs(); err != nil {
		return err
	}
	cfg := loadConfig()
	if p := flagValue(args, "port", ""); p != "" {
		port, err := strconv.Atoi(p)
		if err != nil {
			return fmt.Errorf("port tidak valid: %s", p)
		}
		cfg.ApachePort = port
	}
	if p := flagValue(args, "mysql-port", ""); p != "" {
		port, err := strconv.Atoi(p)
		if err != nil {
			return fmt.Errorf("mysql-port tidak valid: %s", p)
		}
		cfg.MySQLPort = port
	}
	if err := saveConfig(cfg); err != nil {
		return err
	}
	infof("Setup DevStack di %s", rootDir())
	infof("Komponen: Apache (terbaru), PHP %s, MySQL %s, phpMyAdmin (terbaru)", phpInput, mysqlInput)
	infof("Total unduhan sekitar 350-450 MB (MySQL yang paling besar).")
	infof("")

	if _, err := installApache(false); err != nil {
		return err
	}
	phpVersion, err := installPHP(phpInput)
	if err != nil {
		return err
	}
	if err := usePHP(phpVersion); err != nil {
		return err
	}
	if _, err := installMySQL(mysqlInput); err != nil {
		return err
	}
	if err := installPMA(false); err != nil {
		return err
	}
	if err := setEnv(); err != nil {
		infof("Peringatan: gagal set env: %v", err)
	}
	infof("")
	infof("Setup selesai. Nyalakan dengan:")
	infof("  devstack start")
	infof("Lalu buka http://localhost:%d dan http://localhost:%d/phpmyadmin/",
		loadConfig().ApachePort, loadConfig().ApachePort)
	infof("Catatan: butuh Microsoft Visual C++ Redistributable 2015-2022 x64;")
	infof("kalau Apache/MySQL gagal start, pasang itu dulu lalu devstack doctor.")
	return nil
}

func cmdUninstall() error {
	_ = cmdStop(nil)
	if err := removeEnv(); err != nil {
		return err
	}
	infof("File di %s tidak dihapus (data MySQL kamu aman).", rootDir())
	infof("Hapus folder itu manual bila memang sudah tidak dipakai.")
	return nil
}

func cmdConfig(args []string) error {
	cfg := loadConfig()
	if len(args) == 0 {
		infof("Folder        %s", rootDir())
		infof("Apache        %s (port %d)", orDash(cfg.Apache), cfg.ApachePort)
		infof("PHP aktif     %s", orDash(cfg.PHPActive))
		infof("MySQL         %s (%s:%d)", orDash(cfg.MySQL), mysqlBind(cfg), cfg.MySQLPort)
		infof("phpMyAdmin    %s", orDash(pmaInstalledVersion()))
		infof("DocumentRoot  %s", wwwDir())
		return nil
	}
	if len(args) != 2 {
		return fmt.Errorf("pakai: devstack config apache-port|mysql-port <angka> atau mysql-bind <ip>")
	}
	if args[0] == "mysql-bind" {
		if net.ParseIP(args[1]) == nil {
			return fmt.Errorf("bind-address tidak valid: %s (contoh 127.0.0.1 atau 0.0.0.0)", args[1])
		}
		cfg.MySQLBind = args[1]
		if err := saveConfig(cfg); err != nil {
			return err
		}
		if cfg.MySQL != "" {
			_ = generateMyIni()
		}
		infof("mysql-bind sekarang %s. Restart MySQL agar berlaku: devstack restart mysql", args[1])
		if args[1] != "127.0.0.1" && args[1] != "::1" {
			infof("Peringatan: MySQL bisa diakses dari jaringan. Root DevStack tanpa password")
			infof("hanya untuk localhost; buat user berpassword khusus untuk akses jaringan,")
			infof("dan izinkan mysqld.exe di Windows Firewall bila diminta.")
		}
		return nil
	}
	port, err := strconv.Atoi(args[1])
	if err != nil || port < 1 || port > 65535 {
		return fmt.Errorf("port tidak valid: %s", args[1])
	}
	switch args[0] {
	case "apache-port":
		cfg.ApachePort = port
	case "mysql-port":
		cfg.MySQLPort = port
	default:
		return fmt.Errorf("konfigurasi tidak dikenal: %s", args[0])
	}
	if err := saveConfig(cfg); err != nil {
		return err
	}
	if cfg.Apache != "" {
		_ = generateHttpdConf()
	}
	if cfg.MySQL != "" {
		_ = generateMyIni()
		_ = writePMAConfig()
	}
	infof("%s sekarang %d. Restart layanan agar berlaku: devstack restart", args[0], port)
	return nil
}

func cmdOpen(args []string) error {
	cfg := loadConfig()
	url := fmt.Sprintf("http://localhost:%d/", cfg.ApachePort)
	if len(args) > 0 && (args[0] == "phpmyadmin" || args[0] == "pma") {
		url += "phpmyadmin/"
	}
	infof("Membuka %s", url)
	switch runtime.GOOS {
	case "windows":
		return exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
	case "darwin":
		return exec.Command("open", url).Start()
	default:
		return exec.Command("xdg-open", url).Start()
	}
}

func cmdUpgrade() error {
	cfg := loadConfig()
	if cfg.PHPActive != "" {
		if err := cmdPHP([]string{"upgrade"}); err != nil {
			return err
		}
	}
	if err := cmdApache([]string{"upgrade"}); err != nil {
		return err
	}
	if err := installPMA(true); err != nil {
		return err
	}
	if isRunning("apache") {
		return restartService("apache")
	}
	return nil
}

func cmdDoctor() error {
	cfg := loadConfig()
	check := func(ok bool, label, hint string) {
		if ok {
			infof("[OK] %s", label)
		} else {
			infof("[!!] %s -- %s", label, hint)
		}
	}
	infof("DevStack doctor - %s", rootDir())
	check(exists(rootDir()), "folder DevStack ada", "jalankan devstack install")
	check(cfg.Apache != "" && exists(filepath.Join(apacheDir(cfg.Apache), "bin", "httpd.exe")),
		"Apache terpasang ("+orDash(cfg.Apache)+")", "devstack apache install")
	check(cfg.PHPActive != "" && exists(filepath.Join(phpDir(cfg.PHPActive), "php.exe")),
		"PHP aktif ("+orDash(cfg.PHPActive)+")", "devstack php install 8.4 lalu devstack php use 8.4")
	if cfg.PHPActive != "" {
		check(exists(filepath.Join(phpDir(cfg.PHPActive), "php8apache2_4.dll")),
			"php8apache2_4.dll ada (build Thread Safe)", "pasang ulang PHP lewat devstack php install")
		check(exists(filepath.Join(phpIniDir(cfg.PHPActive), "php.ini")),
			"php.ini ada di "+phpIniDir(cfg.PHPActive), "devstack php use "+cfg.PHPActive)
	}
	check(cfg.MySQL != "" && exists(filepath.Join(mysqlDir(cfg.MySQL), "bin", "mysqld.exe")),
		"MySQL terpasang ("+orDash(cfg.MySQL)+")", "devstack mysql install")
	check(exists(filepath.Join(dataDir(), "mysql")), "data MySQL terinisialisasi",
		"devstack mysql install")
	check(exists(filepath.Join(pmaDir(), "index.php")),
		"phpMyAdmin terpasang ("+orDash(pmaInstalledVersion())+")", "devstack pma install")

	apacheBusy := portListening(cfg.ApachePort)
	mysqlBusy := portListening(cfg.MySQLPort)
	if isRunning("apache") {
		check(true, fmt.Sprintf("Apache jalan di port %d", cfg.ApachePort), "")
	} else {
		check(!apacheBusy, fmt.Sprintf("port Apache %d bebas", cfg.ApachePort),
			"dipakai program lain; devstack config apache-port 8080")
	}
	if isRunning("mysql") {
		check(true, fmt.Sprintf("MySQL jalan di port %d", cfg.MySQLPort), "")
	} else {
		check(!mysqlBusy, fmt.Sprintf("port MySQL %d bebas", cfg.MySQLPort),
			"dipakai program lain; devstack config mysql-port 3307")
	}
	if cfg.Apache != "" && runtime.GOOS == "windows" {
		httpd := filepath.Join(apacheDir(cfg.Apache), "bin", "httpd.exe")
		out, err := exec.Command(httpd, "-t", "-f", httpdConfPath(), "-d", apacheDir(cfg.Apache)).CombinedOutput()
		check(err == nil, "konfigurasi Apache valid", tailLines(string(out), 5))
	}
	infof("")
	infof("Kalau Apache/MySQL gagal start tanpa pesan jelas, biasanya kurang")
	infof("Microsoft Visual C++ Redistributable 2015-2022 (x64). Pasang dari")
	infof("https://aka.ms/vs/17/release/vc_redist.x64.exe lalu coba lagi.")
	return nil
}
