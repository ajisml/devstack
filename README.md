# DevStack

Stack pengembangan lokal ala Laragon, tapi **CLI saja** — satu file
`devstack.exe` hasil build Go yang mengunduh dan mengelola:

- **Apache 2.4** (build resmi Apache Lounge, Win64)
- **PHP multi-versi** (build resmi php.net, Thread Safe x64 untuk mod_php) —
  pasang banyak versi sekaligus, ganti aktif kapan saja, upgrade patch otomatis
- **MySQL** (ZIP resmi MySQL Community, default 8.4 LTS; bisa 9.7 / 8.0)
- **phpMyAdmin** (terbaru, di `http://localhost/phpmyadmin/`)

Semua komponen portable di satu folder (default `C:\DevStack`), tanpa
Windows Service, tanpa admin. Environment user (PATH, `DEVSTACK_HOME`,
`PHPRC`) diatur otomatis mengikuti versi PHP/MySQL yang aktif.

## Syarat

- Windows 10/11 64-bit
- Microsoft Visual C++ Redistributable 2015–2022 x64
  (https://aka.ms/vs/17/release/vc_redist.x64.exe) — biasanya sudah ada
  kalau pernah pasang Laragon/XAMPP/VS Code.
- Internet untuk unduhan pertama (total ±350–450 MB, MySQL paling besar).

## Install

Dari Git (butuh Go 1.22+ untuk build):

```bat
git clone https://github.com/ajisml/devstack.git
cd devstack
go build -o devstack.exe .
install.bat
```

Update berikutnya tinggal:

```bat
cd devstack
git pull
go build -o C:\DevStack\devstack.exe .
```

Atau tanpa build: unduh zip dari
[GitHub Releases](https://github.com/ajisml/devstack/releases), ekstrak,
lalu jalankan `install.bat` (atau `devstack.exe install`).
Exe disalin ke `C:\DevStack` dan PATH user didaftarkan.
Folder lain: `devstack.exe install --dir D:\DevStack`

1. Buka terminal **baru**, lalu:

```bat
devstack setup
devstack start
```

2. Buka http://localhost dan http://localhost/phpmyadmin/
   (login MySQL: user `root`, password kosong — khusus lokal).

Pilihan saat setup: `devstack setup --php 8.3 --mysql 9.7 --port 8080`

## Perintah

| Perintah | Fungsi |
|---|---|
| `devstack start` / `stop` / `restart` | nyalakan/matikan MySQL + Apache (bisa `start apache` saja) |
| `devstack status` | versi komponen + yang sedang jalan |
| `devstack php list` | PHP terpasang + cabang resmi yang bisa dipasang |
| `devstack php install 8.3` | pasang PHP 8.3 patch terbaru (bisa juga `8.3.36`) |
| `devstack php use 8.3` | jadikan aktif: Apache, PATH, dan PHPRC ikut berubah |
| `devstack php upgrade` | upgrade patch PHP aktif ke terbaru |
| `devstack php remove 8.1.34` | hapus versi yang tidak aktif |
| `devstack apache install` / `upgrade` | pasang/upgrade Apache |
| `devstack mysql install 9.7` | pasang MySQL cabang lain |
| `devstack mysql use 9.7` | ganti MySQL aktif |
| `devstack pma upgrade` | upgrade phpMyAdmin |
| `devstack upgrade` | upgrade PHP aktif + Apache + phpMyAdmin sekaligus |
| `devstack config apache-port 8080` | ganti port Apache |
| `devstack config mysql-port 3307` | ganti port MySQL |
| `devstack config mysql-bind 0.0.0.0` | MySQL bisa diakses dari jaringan lokal (default `127.0.0.1`) |
| `devstack vhost add blog` | virtual host `blog.test` → `www\blog` |
| `devstack env` / `env set` | lihat / terapkan ulang environment |
| `devstack doctor` | cek kesehatan instalasi |
| `devstack open phpmyadmin` | buka phpMyAdmin di browser |
| `devstack uninstall` | bersihkan PATH/env (file & data tidak dihapus) |

## Struktur folder

```
C:\DevStack\
  devstack.exe
  devstack.json        konfigurasi (versi aktif, port)
  www\                 document root http://localhost
  bin\php\php-8.4.27\  tiap versi PHP folder sendiri
  bin\apache\httpd-2.4.66\
  bin\mysql\mysql-8.4.11\
  bin\phpmyadmin\
  data\mysql\          data database
  etc\httpd.conf       konfigurasi Apache (dibuat otomatis)
  etc\php\php-8.4.27\php.ini
  etc\my.ini
  etc\vhosts.conf      virtual host tambahan
  logs\                apache-error.log, mysql-error.log, php-error.log
  cache\               zip hasil unduhan
```

## Catatan

- Ganti versi PHP saat Apache jalan: Apache di-restart otomatis.
- `php.ini` per versi ada di `etc\php\php-<versi>\php.ini` dan tidak
  ditimpa saat upgrade. Ekstensi umum (mysqli, pdo_mysql, curl, gd,
  intl, mbstring, zip, dll.) sudah diaktifkan.
- Port 80/3306 bentrok dengan Laragon/XAMPP yang sedang jalan?
  Matikan dulu, atau ganti port lewat `devstack config`.
- Data MySQL dipakai bersama antar versi MySQL. Naik cabang besar
  (8.4 → 9.7) tidak bisa dibalik; backup dulu folder `data\mysql`.
- Root MySQL tanpa password dan phpMyAdmin hanya boleh diakses dari
  localhost (`Require local`). Untuk akses MySQL dari jaringan lokal:
  `devstack config mysql-bind 0.0.0.0` lalu `devstack restart mysql`,
  buat user berpassword khusus jaringan (root tanpa password tetap
  hanya localhost), dan izinkan `mysqld.exe` di Windows Firewall.
  Edit manual `bind-address` di `etc\my.ini` juga dipertahankan,
  tidak ditimpa saat start.
- Virtual host butuh baris `127.0.0.1 nama.test` di file hosts Windows
  (perintahnya ditampilkan saat `vhost add`).

## Build dari source

Butuh Go 1.22+:

```bat
go build -o devstack.exe .
```

Cross-compile dari Linux/macOS:

```sh
GOOS=windows GOARCH=amd64 go build -o devstack.exe .
```

Installer Inno Setup opsional: `devstack.iss` (build dengan Inno Setup 6).
