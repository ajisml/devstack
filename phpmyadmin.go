package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const pmaLatestURL = "https://www.phpmyadmin.net/downloads/phpMyAdmin-latest-all-languages.zip"

func pmaInstalledVersion() string {
	// Versi dibaca dari nama folder asal yang disimpan saat install.
	b, err := os.ReadFile(filepath.Join(pmaDir(), ".devstack-version"))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func installPMA(force bool) error {
	if exists(filepath.Join(pmaDir(), "index.php")) && !force {
		infof("phpMyAdmin %s sudah terpasang.", pmaInstalledVersion())
		return writePMAConfig()
	}
	infof("Mengunduh phpMyAdmin terbaru...")
	zipPath, err := downloadFile(pmaLatestURL, "phpMyAdmin-latest-all-languages.zip", "")
	if err != nil {
		return err
	}
	staging := filepath.Join(tmpDir(), "pma-staging")
	_ = os.RemoveAll(staging)
	if err := unzip(zipPath, staging, false); err != nil {
		return err
	}
	entries, err := os.ReadDir(staging)
	if err != nil {
		return err
	}
	var srcDir, version string
	for _, e := range entries {
		if e.IsDir() && strings.HasPrefix(e.Name(), "phpMyAdmin-") {
			srcDir = filepath.Join(staging, e.Name())
			version = strings.TrimSuffix(strings.TrimPrefix(e.Name(), "phpMyAdmin-"), "-all-languages")
		}
	}
	if srcDir == "" {
		return fmt.Errorf("folder phpMyAdmin tidak ditemukan di dalam zip")
	}
	_ = os.RemoveAll(pmaDir())
	if err := os.MkdirAll(filepath.Dir(pmaDir()), 0o755); err != nil {
		return err
	}
	if err := os.Rename(srcDir, pmaDir()); err != nil {
		return err
	}
	_ = os.RemoveAll(staging)
	_ = os.WriteFile(filepath.Join(pmaDir(), ".devstack-version"), []byte(version+"\n"), 0o644)
	if err := writePMAConfig(); err != nil {
		return err
	}
	// Regenerasi httpd.conf agar alias /phpmyadmin muncul.
	if loadConfig().Apache != "" {
		if err := generateHttpdConf(); err != nil {
			return err
		}
	}
	infof("phpMyAdmin %s terpasang. Buka http://localhost/phpmyadmin/ (root, password kosong).", version)
	return nil
}

func writePMAConfig() error {
	cfg := loadConfig()
	if cfg.Blowfish == "" {
		cfg.Blowfish = randomHex(16)
		if err := saveConfig(cfg); err != nil {
			return err
		}
	}
	tmp := filepath.Join(pmaDir(), "tmp")
	if err := os.MkdirAll(tmp, 0o755); err != nil {
		return err
	}
	content := fmt.Sprintf(`<?php
// Dibuat otomatis oleh DevStack.
$cfg['blowfish_secret'] = '%s';
$i = 0;
$i++;
$cfg['Servers'][$i]['auth_type'] = 'cookie';
$cfg['Servers'][$i]['host'] = '127.0.0.1';
$cfg['Servers'][$i]['port'] = '%d';
$cfg['Servers'][$i]['compress'] = false;
$cfg['Servers'][$i]['AllowNoPassword'] = true;
$cfg['TempDir'] = '%s';
$cfg['UploadDir'] = '';
$cfg['SaveDir'] = '';
`, cfg.Blowfish, cfg.MySQLPort, slash(tmp))
	return os.WriteFile(filepath.Join(pmaDir(), "config.inc.php"), []byte(content), 0o644)
}

func cmdPMA(args []string) error {
	if len(args) == 0 {
		if v := pmaInstalledVersion(); v != "" {
			infof("phpMyAdmin %s di %s", v, pmaDir())
		} else {
			infof("phpMyAdmin belum terpasang. Jalankan: devstack pma install")
		}
		return nil
	}
	switch args[0] {
	case "install":
		return installPMA(hasFlag(args, "force"))
	case "upgrade":
		return installPMA(true)
	default:
		return fmt.Errorf("sub-perintah pma tidak dikenal: %s (pakai install|upgrade)", args[0])
	}
}
