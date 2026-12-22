package handlers

import (
	"bytes"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"os"
	"project/internal/service"
	"sync"

	"github.com/disintegration/imaging"
	_ "golang.org/x/image/webp"
)

const avatarSide = 480

type avatarKey struct {
	path           string
	size, modified int64
}
type avatarPreview struct {
	data       []byte
	mime, name string
}

// Keep previews in memory only. Limit simultaneous full-resolution decodes.
var avatarCache = struct {
	sync.Mutex
	items map[avatarKey]avatarPreview
	order []avatarKey
}{items: make(map[avatarKey]avatarPreview)}
var avatarWorker = make(chan struct{}, 1)

func cachedAvatar(key avatarKey) (avatarPreview, bool) {
	avatarCache.Lock()
	defer avatarCache.Unlock()
	preview, ok := avatarCache.items[key]
	return preview, ok
}

func makeAvatar(file io.ReadSeeker) avatarPreview {
	cfg, format, err := image.DecodeConfig(file)
	if err != nil || (format != "jpeg" && format != "png" && format != "webp") || max(cfg.Width, cfg.Height) <= avatarSide ||
		max(cfg.Width, cfg.Height) > 32768 || int64(cfg.Width)*int64(cfg.Height) > 40000000 {
		return avatarPreview{}
	}
	if _, err = file.Seek(0, io.SeekStart); err != nil {
		return avatarPreview{}
	}
	img, err := imaging.Decode(file, imaging.AutoOrientation(true))
	if err != nil {
		return avatarPreview{}
	}
	thumb := imaging.Fit(img, avatarSide, avatarSide, imaging.Linear)
	var buf bytes.Buffer
	if !thumb.Opaque() {
		if png.Encode(&buf, thumb) != nil {
			return avatarPreview{}
		}
		return avatarPreview{buf.Bytes(), "image/png", "avatar.png"}
	}
	if jpeg.Encode(&buf, thumb, &jpeg.Options{Quality: 85}) != nil {
		return avatarPreview{}
	}
	return avatarPreview{buf.Bytes(), "image/jpeg", "avatar.jpg"}
}

func serveEmployeeAvatar(w http.ResponseWriter, r *http.Request, path string, info os.FileInfo) bool {
	key := avatarKey{path, info.Size(), info.ModTime().UnixNano()}
	preview, ok := cachedAvatar(key)
	if !ok {
		select {
		case avatarWorker <- struct{}{}:
		case <-r.Context().Done():
			return true
		}
		preview, ok = cachedAvatar(key)
		if !ok {
			file, err := os.Open(path)
			if err == nil {
				preview = makeAvatar(file)
				file.Close()
				avatarCache.Lock()
				if len(avatarCache.order) >= 96 {
					delete(avatarCache.items, avatarCache.order[0])
					avatarCache.order = avatarCache.order[1:]
				}
				avatarCache.order = append(avatarCache.order, key)
				avatarCache.items[key] = preview
				avatarCache.Unlock()
			}
		}
		<-avatarWorker
	}
	if len(preview.data) == 0 {
		return false
	}
	service.SetFileResponseHeaders(w, preview.name, preview.mime, false)
	http.ServeContent(w, r, preview.name, info.ModTime(), bytes.NewReader(preview.data))
	return true
}
