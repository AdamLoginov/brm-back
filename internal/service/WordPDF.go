package service

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

type previewEntry struct {
	data []byte
	last time.Time
}

var previewCache = map[[32]byte]previewEntry{}
var previewMu sync.Mutex
var previewSlots = make(chan struct{}, 2)
var previewQueue = make(chan struct{}, 6)

func cachedPreview(key [32]byte, add []byte) []byte {
	previewMu.Lock()
	defer previewMu.Unlock()
	now := time.Now()
	size := len(add)
	for k, item := range previewCache {
		if now.Sub(item.last) > 15*time.Minute {
			delete(previewCache, k)
		} else {
			size += len(item.data)
		}
	}
	if item, ok := previewCache[key]; ok {
		item.last = now
		previewCache[key] = item
		return item.data
	}
	if add == nil {
		return nil
	}
	for size > 64<<20 || len(previewCache) >= 64 {
		var oldest [32]byte
		var last time.Time
		for k, item := range previewCache {
			if last.IsZero() || item.last.Before(last) {
				oldest, last = k, item.last
			}
		}
		size -= len(previewCache[oldest].data)
		delete(previewCache, oldest)
	}
	previewCache[key] = previewEntry{add, now}
	return add
}

// WordPDF принимает проверенный CheckWordTemplate документ. Кеш живёт только в памяти процесса.
func WordPDF(parent context.Context, data []byte) ([]byte, error) {
	bin := os.Getenv("LIBREOFFICE_PATH")
	if bin == "" {
		bin = "soffice"
		if runtime.GOOS == "windows" {
			bin = filepath.Join(os.Getenv("ProgramFiles"), "LibreOffice", "program", "soffice.com")
			if _, err := os.Stat(bin); os.IsNotExist(err) && filepath.IsAbs(os.Getenv("LOCALAPPDATA")) {
				bin = filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "BRM-LibreOffice-26.2.7", "program", "soffice.com")
			}
		}
	}
	bin, err := exec.LookPath(bin)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(bin)
	if err != nil {
		return nil, err
	}
	version, _ := os.ReadFile(filepath.Join(filepath.Dir(bin), "version.ini"))
	key := sha256.Sum256([]byte(fmt.Sprintf("writer_pdf_Export:v1:%s:%d:%d:%x:%x", bin, info.Size(), info.ModTime().UnixNano(), version, sha256.Sum256(data))))
	if hit := cachedPreview(key, nil); hit != nil {
		return hit, nil
	}
	select {
	case previewQueue <- struct{}{}:
		defer func() { <-previewQueue }()
	default:
		return nil, errors.New("preview queue full")
	}
	ctx, cancel := context.WithTimeout(parent, 150*time.Second)
	defer cancel()
	select {
	case previewSlots <- struct{}{}:
		defer func() { <-previewSlots }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if hit := cachedPreview(key, nil); hit != nil {
		return hit, nil
	}
	dir, err := os.MkdirTemp("", "brm-word-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	input := filepath.Join(dir, "preview.docx")
	if err := os.WriteFile(input, data, 0600); err != nil {
		return nil, err
	}
	profileDir := filepath.Join(dir, "profile")
	// Копируем только специально подготовленный пустой профиль. Общий профиль
	// на запись привёл бы к передаче запроса другому процессу soffice.
	seed := os.Getenv("BRM_LO_PROFILE_SEED")
	if seed == "" && runtime.GOOS == "windows" {
		candidate := filepath.Join(filepath.Dir(bin), "..", "brm-clean")
		if _, err := os.Stat(filepath.Join(candidate, "user", "registrymodifications.xcu")); err == nil {
			seed = candidate
		}
	}
	if seed != "" {
		if err := os.CopyFS(profileDir, os.DirFS(seed)); err != nil {
			return nil, err
		}
	}
	profile := filepath.ToSlash(profileDir)
	if runtime.GOOS == "windows" {
		profile = "/" + profile
	}
	uri := url.URL{Scheme: "file", Path: profile}
	cmd := exec.CommandContext(ctx, bin, "-env:UserInstallation="+uri.String(), "--headless", "--norestore", "--nodefault", "--nofirststartwizard", "--convert-to", "pdf:writer_pdf_Export", "--outdir", dir, input)
	cmd.Dir = dir
	if runtime.GOOS == "windows" {
		cmd.Cancel = func() error {
			// soffice.com запускает отдельный soffice.bin с тем же профилем.
			kill, stop := context.WithTimeout(context.Background(), 3*time.Second)
			defer stop()
			if err := exec.CommandContext(kill, "taskkill.exe", "/T", "/F", "/PID", fmt.Sprint(cmd.Process.Pid)).Run(); err != nil {
				return cmd.Process.Kill()
			}
			return nil
		}
	}
	if err := cmd.Run(); err != nil {
		return nil, err
	}
	file, err := os.Open(filepath.Join(dir, "preview.pdf"))
	if err != nil {
		return nil, err
	}
	defer file.Close()
	const limit = 32 << 20
	pdf, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil || len(pdf) > limit || len(pdf) < 5 || !strings.HasPrefix(string(pdf[:5]), "%PDF-") {
		return nil, errors.New("invalid preview PDF")
	}
	return cachedPreview(key, pdf), nil
}
