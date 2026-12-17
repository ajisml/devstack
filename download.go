package main

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

var httpClient = &http.Client{Timeout: 30 * time.Minute}

func httpGet(url string) ([]byte, error) {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) DevStack/"+appVersion)
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET %s -> HTTP %d", url, resp.StatusCode)
	}
	return io.ReadAll(resp.Body)
}

// httpExists mengecek keberadaan URL dengan HEAD (tanpa mengunduh isi).
func httpExists(url string) bool {
	req, err := http.NewRequest(http.MethodHead, url, nil)
	if err != nil {
		return false
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) DevStack/"+appVersion)
	resp, err := httpClient.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}

// downloadFile mengunduh url ke cacheDir dengan progress, lalu memverifikasi
// sha256 bila diberikan. Mengembalikan path file hasil unduhan.
func downloadFile(url, filename, wantSHA256 string) (string, error) {
	if err := os.MkdirAll(cacheDir(), 0o755); err != nil {
		return "", err
	}
	dst := filepath.Join(cacheDir(), filename)
	if exists(dst) {
		if wantSHA256 != "" {
			if sum, err := fileSHA256(dst); err == nil && strings.EqualFold(sum, wantSHA256) {
				infof("  memakai cache %s (sha256 cocok, tidak unduh ulang)", filename)
				return dst, nil
			}
		} else if !strings.Contains(filename, "latest") && zipReadable(dst) {
			// File berversi (mis. mysql-8.4.11-winx64.zip) aman dipakai ulang
			// supaya setup yang terputus tidak mengunduh ratusan MB lagi.
			infof("  memakai cache %s (tidak unduh ulang)", filename)
			return dst, nil
		}
	}
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) DevStack/"+appVersion)
	resp, err := httpClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("unduh %s -> HTTP %d", url, resp.StatusCode)
	}
	tmp := dst + ".part"
	f, err := os.Create(tmp)
	if err != nil {
		return "", err
	}
	total := resp.ContentLength
	var done int64
	buf := make([]byte, 256*1024)
	lastPrint := time.Now()
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := f.Write(buf[:n]); werr != nil {
				f.Close()
				_ = os.Remove(tmp)
				return "", werr
			}
			done += int64(n)
			if time.Since(lastPrint) > 500*time.Millisecond {
				lastPrint = time.Now()
				if total > 0 {
					fmt.Printf("\r  %s  %.1f / %.1f MB (%d%%)   ", filename,
						float64(done)/1048576, float64(total)/1048576, done*100/total)
				} else {
					fmt.Printf("\r  %s  %.1f MB   ", filename, float64(done)/1048576)
				}
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			f.Close()
			_ = os.Remove(tmp)
			return "", rerr
		}
	}
	if err := f.Close(); err != nil {
		return "", err
	}
	fmt.Printf("\r  %s  %.1f MB selesai.            \n", filename, float64(done)/1048576)
	if wantSHA256 != "" {
		sum, err := fileSHA256(tmp)
		if err != nil {
			return "", err
		}
		if !strings.EqualFold(sum, wantSHA256) {
			_ = os.Remove(tmp)
			return "", fmt.Errorf("sha256 %s tidak cocok (dapat %s)", filename, sum)
		}
		infof("  sha256 terverifikasi.")
	}
	if err := os.Rename(tmp, dst); err != nil {
		return "", err
	}
	return dst, nil
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// zipReadable memastikan file cache adalah zip utuh (direktori pusat terbaca).
func zipReadable(path string) bool {
	r, err := zip.OpenReader(path)
	if err != nil {
		return false
	}
	defer r.Close()
	return len(r.File) > 0
}

// unzip mengekstrak zipPath ke destDir. Bila stripTop true, satu folder
// teratas di dalam zip dibuang (mis. Apache24/, mysql-8.4.11-winx64/).
func unzip(zipPath, destDir string, stripTop bool) error {
	r, err := zip.OpenReader(zipPath)
	if err != nil {
		return err
	}
	defer r.Close()
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return err
	}
	destClean := filepath.Clean(destDir)
	total := len(r.File)
	for i, entry := range r.File {
		if i%200 == 0 || i == total-1 {
			fmt.Printf("\r  mengekstrak %d/%d file (%d%%)   ", i+1, total, (i+1)*100/total)
		}
		name := entry.Name
		if stripTop {
			if i := strings.Index(name, "/"); i >= 0 {
				name = name[i+1:]
			} else {
				continue
			}
			if name == "" {
				continue
			}
		}
		target := filepath.Join(destDir, filepath.FromSlash(name))
		if !strings.HasPrefix(filepath.Clean(target), destClean+string(os.PathSeparator)) &&
			filepath.Clean(target) != destClean {
			return fmt.Errorf("entri zip tidak aman: %s", entry.Name)
		}
		if entry.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		rc, err := entry.Open()
		if err != nil {
			return err
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, entry.Mode())
		if err != nil {
			rc.Close()
			return err
		}
		_, copyErr := io.Copy(out, rc)
		closeErr := out.Close()
		rc.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			return closeErr
		}
	}
	fmt.Printf("\r  ekstrak selesai: %d file.            \n", total)
	return nil
}
