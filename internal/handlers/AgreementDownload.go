package handlers

import (
	"archive/zip"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"project/internal/models"
	"project/internal/service"
	"strings"
)

func archiveHeaders(w http.ResponseWriter, name, kind string) {
	w.Header().Set("Content-Type", kind)
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, no-store")
}
func (a archiveSession) download(w http.ResponseWriter, r *http.Request, id uint) error {
	number, err := consumableID(r.PathValue("version"))
	if err != nil {
		return invalidArchive
	}
	var stored models.StoredFile
	err = a.db.Model(&models.StoredFile{}).Select("stored_files.*").
		Joins("JOIN agreement_file_versions v ON v.stored_file_id=stored_files.id AND v.deleted_at IS NULL").
		Joins("JOIN agreement_files f ON f.id=v.file_id AND f.deleted_at IS NULL").
		Where("f.agreement_id=? AND f.id=? AND v.number=? AND stored_files.kind=?", a.agreement, id, number, "agreement-file").First(&stored).Error
	if err != nil {
		return err
	}
	path, err := service.StoragePath(stored.StorageKey)
	if err != nil {
		return err
	}
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	archiveHeaders(w, stored.OriginalName, "application/octet-stream")
	http.ServeContent(w, r, stored.OriginalName, stored.CreatedAt, file)
	return nil
}
func (a archiveSession) zip(w http.ResponseWriter, ids []uint) error {
	if len(ids) == 0 {
		return invalidArchive
	}
	var rows []struct {
		Name, Original, StorageKey string
		CategoryID                 uint
	}
	if err := a.rows().Select("agreement_files.name,agreement_files.category_id,s.original_name AS original,s.storage_key").Where("agreement_files.id IN ? AND s.kind=?", ids, "agreement-file").Order("agreement_files.id").Find(&rows).Error; err != nil {
		return err
	}
	if len(rows) != len(ids) {
		return invalidArchive
	}
	var cats []models.AgreementFileCategory
	if err := a.db.Find(&cats).Error; err != nil {
		return err
	}
	byID := map[uint]models.AgreementFileCategory{}
	for _, c := range cats {
		byID[c.ID] = c
	}
	temp, err := os.CreateTemp("", "brm-contract-*.zip")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	defer temp.Close()
	z := zip.NewWriter(temp)
	used := map[string]bool{}
	for _, row := range rows {
		folder := "Без категории/"
		if c, ok := byID[row.CategoryID]; ok {
			folder = service.SafeFilePart(c.Name) + "/"
			if parent, ok := byID[c.ParentID]; ok {
				folder = service.SafeFilePart(parent.Name) + "/" + folder
			}
		}
		ext := filepath.Ext(row.Original)
		stem := row.Name
		if strings.EqualFold(filepath.Ext(stem), ext) {
			stem = strings.TrimSuffix(stem, filepath.Ext(stem))
		}
		base := folder + service.SafeFilePart(stem)
		name := base + ext
		for n := 2; used[strings.ToLower(name)]; n++ {
			name = fmt.Sprintf("%s (%d)%s", base, n, ext)
		}
		used[strings.ToLower(name)] = true
		path, err := service.StoragePath(row.StorageKey)
		if err != nil {
			return err
		}
		dst, err := z.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store})
		if err != nil {
			return err
		}
		src, err := os.Open(path)
		if err != nil {
			return err
		}
		_, err = io.Copy(dst, src)
		src.Close()
		if err != nil {
			return err
		}
	}
	if err = z.Close(); err != nil {
		return err
	}
	if _, err = temp.Seek(0, 0); err != nil {
		return err
	}
	archiveHeaders(w, "Документы договора.zip", "application/zip")
	_, _ = io.Copy(w, temp)
	return nil
}
