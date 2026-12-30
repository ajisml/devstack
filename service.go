package main

import (
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

func pidFile(service string) string {
	switch service {
	case "apache":
		return filepath.Join(logsDir(), "httpd.pid")
	case "mysql":
		return filepath.Join(logsDir(), "mysql.pid")
	}
	return ""
}

func readPID(service string) int {
	b, err := os.ReadFile(pidFile(service))
	if err != nil {
		return 0
	}
	pid, _ := strconv.Atoi(strings.TrimSpace(string(b)))
	return pid
}

func isRunning(service string) bool {
	pid := readPID(service)
	return pid > 0 && processAlive(pid)
}

func portListening(port int) bool {
	conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), 400*time.Millisecond)
	if err != nil {
		return false
	}
	conn.Close()
	return true
}

func waitPort(port int, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if portListening(port) {
			return true
		}
		time.Sleep(300 * time.Millisecond)
	}
	return portListening(port)
}

func startDetached(name string, args ...string) (int, error) {
	cmd := exec.Command(name, args...)
	detachProcess(cmd)
	devnull, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err == nil {
		cmd.Stdout = devnull
		cmd.Stderr = devnull
		defer devnull.Close()
	}
	if err := cmd.Start(); err != nil {
		return 0, err
	}
	pid := cmd.Process.Pid
	// Lepas dari proses induk supaya tetap jalan setelah CLI keluar.
	_ = cmd.Process.Release()
	return pid, nil
}

func startService(service string) error {
	cfg := loadConfig()
	switch service {
	case "apache":
		if cfg.Apache == "" {
			return fmt.Errorf("Apache belum terpasang. Jalankan: devstack setup")
		}
		if isRunning("apache") {
			infof("Apache sudah jalan (http://localhost:%d).", cfg.ApachePort)
			return nil
		}
		if portListening(cfg.ApachePort) {
			return fmt.Errorf("port %d sudah dipakai program lain (Laragon/XAMPP/IIS?). "+
				"Matikan dulu, atau ganti port: devstack config apache-port 8080", cfg.ApachePort)
		}
		if err := generateHttpdConf(); err != nil {
			return err
		}
		httpd := filepath.Join(apacheDir(cfg.Apache), "bin", "httpd.exe")
		// Tes konfigurasi dulu supaya error-nya jelas.
		test := exec.Command(httpd, "-t", "-f", httpdConfPath(), "-d", apacheDir(cfg.Apache))
		if out, err := test.CombinedOutput(); err != nil {
			return fmt.Errorf("konfigurasi Apache error:\n%s", tailLines(string(out), 10))
		}
		pid, err := startDetached(httpd, "-f", httpdConfPath(), "-d", apacheDir(cfg.Apache))
		if err != nil {
			return err
		}
		_ = pid // httpd menulis PidFile sendiri
		if !waitPort(cfg.ApachePort, 15*time.Second) {
			return fmt.Errorf("Apache tidak kunjung jalan; cek log: %s",
				filepath.Join(logsDir(), "apache-error.log"))
		}
		infof("Apache %s + PHP %s jalan di http://localhost:%d",
			cfg.Apache, cfg.PHPActive, cfg.ApachePort)
		return nil
	case "mysql":
		if cfg.MySQL == "" {
			if cached, _ := filepath.Glob(filepath.Join(cacheDir(), "mysql-*-winx64.zip")); len(cached) > 0 {
				return fmt.Errorf("setup belum selesai (zip MySQL sudah terunduh di cache). " +
					"Jalankan devstack setup lagi, tidak akan mengunduh ulang")
			}
			return fmt.Errorf("MySQL belum terpasang. Jalankan: devstack setup")
		}
		if isRunning("mysql") || portListening(cfg.MySQLPort) {
			if isRunning("mysql") {
				infof("MySQL sudah jalan di port %d.", cfg.MySQLPort)
				return nil
			}
			return fmt.Errorf("port %d sudah dipakai program lain (MySQL Laragon/XAMPP?). "+
				"Matikan dulu, atau ganti port: devstack config mysql-port 3307", cfg.MySQLPort)
		}
		if err := generateMyIni(); err != nil {
			return err
		}
		if err := initMySQLData(); err != nil {
			return err
		}
		mysqld := filepath.Join(mysqlDir(cfg.MySQL), "bin", "mysqld.exe")
		if _, err := startDetached(mysqld, "--defaults-file="+myIniPath()); err != nil {
			return err
		}
		if !waitPort(cfg.MySQLPort, 60*time.Second) {
			return fmt.Errorf("MySQL tidak kunjung jalan; cek log: %s",
				filepath.Join(logsDir(), "mysql-error.log"))
		}
		infof("MySQL %s jalan di %s:%d (root, tanpa password).", cfg.MySQL, mysqlBind(cfg), cfg.MySQLPort)
		return nil
	}
	return fmt.Errorf("layanan tidak dikenal: %s (pakai apache|mysql|all)", service)
}

func stopService(service string) error {
	cfg := loadConfig()
	switch service {
	case "apache":
		pid := readPID("apache")
		if pid == 0 || !processAlive(pid) {
			infof("Apache tidak sedang jalan.")
			return nil
		}
		if err := killProcess(pid); err != nil {
			return err
		}
		infof("Apache berhenti.")
		return nil
	case "mysql":
		if !isRunning("mysql") && !portListening(cfg.MySQLPort) {
			infof("MySQL tidak sedang jalan.")
			return nil
		}
		// Shutdown bersih lewat mysqladmin; bila gagal, bunuh prosesnya.
		mysqladmin := filepath.Join(mysqlDir(cfg.MySQL), "bin", "mysqladmin.exe")
		cmd := exec.Command(mysqladmin, "-u", "root",
			fmt.Sprintf("--port=%d", cfg.MySQLPort), "-h", "127.0.0.1", "shutdown")
		if err := cmd.Run(); err != nil {
			if pid := readPID("mysql"); pid > 0 {
				if kerr := killProcess(pid); kerr != nil {
					return kerr
				}
			} else {
				return fmt.Errorf("gagal mematikan MySQL: %v", err)
			}
		}
		deadline := time.Now().Add(20 * time.Second)
		for portListening(cfg.MySQLPort) && time.Now().Before(deadline) {
			time.Sleep(300 * time.Millisecond)
		}
		infof("MySQL berhenti.")
		return nil
	}
	return fmt.Errorf("layanan tidak dikenal: %s (pakai apache|mysql|all)", service)
}

func restartService(service string) error {
	if err := stopService(service); err != nil {
		return err
	}
	time.Sleep(500 * time.Millisecond)
	return startService(service)
}

func servicesFromArg(args []string) []string {
	pos := positional(args)
	if len(pos) == 0 || pos[0] == "all" {
		return []string{"mysql", "apache"}
	}
	return []string{pos[0]}
}

func cmdStart(args []string) error {
	for _, s := range servicesFromArg(args) {
		if err := startService(s); err != nil {
			return err
		}
	}
	cfg := loadConfig()
	infof("")
	infof("  Website     http://localhost:%d", cfg.ApachePort)
	infof("  phpMyAdmin  http://localhost:%d/phpmyadmin/", cfg.ApachePort)
	infof("  Folder www  %s", wwwDir())
	return nil
}

func cmdStop(args []string) error {
	services := servicesFromArg(args)
	// Matikan Apache dulu baru MySQL bila "all".
	if len(services) == 2 {
		services = []string{"apache", "mysql"}
	}
	for _, s := range services {
		if err := stopService(s); err != nil {
			return err
		}
	}
	return nil
}

func cmdRestart(args []string) error {
	if err := cmdStop(args); err != nil {
		return err
	}
	time.Sleep(500 * time.Millisecond)
	return cmdStart(args)
}

func cmdStatus() error {
	cfg := loadConfig()
	apacheState := "berhenti"
	if isRunning("apache") {
		apacheState = fmt.Sprintf("jalan (PID %d, http://localhost:%d)", readPID("apache"), cfg.ApachePort)
	}
	mysqlState := "berhenti"
	if isRunning("mysql") {
		mysqlState = fmt.Sprintf("jalan (PID %d, %s:%d)", readPID("mysql"), mysqlBind(cfg), cfg.MySQLPort)
	}
	infof("DevStack %s di %s", appVersion, rootDir())
	infof("  Apache      %s  [%s]", orDash(cfg.Apache), apacheState)
	infof("  PHP aktif   %s  (terpasang: %s)", orDash(cfg.PHPActive),
		strings.Join(installedPHPVersions(), ", "))
	infof("  MySQL       %s  [%s]", orDash(cfg.MySQL), mysqlState)
	infof("  phpMyAdmin  %s", orDash(pmaInstalledVersion()))
	return nil
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}
