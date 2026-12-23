package handlers

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"project/internal/models"
	"project/internal/service"
	"strconv"

	"gorm.io/gorm"
)

// Only remove an immutable version after its last current reference is gone.
// A stored file ID is never supplied by the browser.
func collectWordFile(db *gorm.DB, id uint, template bool) {
	if id == 0 {
		return
	}
	err := db.Transaction(func(tx *gorm.DB) error {
		kind, folder, column := "word_document", "word-documents", "word_id"
		var count int64
		if template {
			kind, folder, column = "word_template", "word-templates", "source_word_id"
			if err := tx.Model(&models.WordTemplate{}).Where("word_id = ?", id).Count(&count).Error; err != nil || count > 0 {
				return err
			}
		}
		if err := tx.Model(&models.WordDocument{}).Where(column+" = ?", id).Count(&count).Error; err != nil || count > 0 {
			return err
		}
		var file models.StoredFile
		key := fmt.Sprintf("%s/%d.docx", folder, id)
		if err := tx.Where("kind = ? AND storage_key = ?", kind, key).First(&file, id).Error; err != nil {
			return err
		}
		path, err := service.StoragePath(key)
		if err != nil {
			return err
		}
		if template {
			if err := tx.Unscoped().Where("word_id = ? AND deleted_at IS NOT NULL", id).Delete(&models.WordTemplate{}).Error; err != nil {
				return err
			}
		}
		if err := tx.Unscoped().Delete(&file).Error; err != nil {
			return err
		}
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	})
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		log.Printf("word file %d cleanup: %v", id, err)
	}
}

func readWordPhotos(r *http.Request, count int) ([]models.WordPhoto, error) {
	files := r.MultipartForm.File["photos"]
	if len(files) != count || count > 100 {
		return nil, errors.New("проверьте количество фотографий")
	}
	photos := make([]models.WordPhoto, count)
	for i, header := range files {
		if header.Size > 10<<20 {
			return nil, errors.New("фото больше 10 МБ")
		}
		file, err := header.Open()
		if err != nil {
			return nil, err
		}
		data, err := io.ReadAll(file)
		file.Close()
		if err != nil {
			return nil, err
		}
		switch http.DetectContentType(data) {
		case "image/png", "image/jpeg", "image/webp":
		default:
			return nil, errors.New("ожидается PNG, JPEG или WebP")
		}
		photos[i] = models.WordPhoto{Digest: fmt.Sprintf("%x", sha256.Sum256(data)), Data: data}
	}
	return photos, nil
}

func setWordPhotos(tx *gorm.DB, id uint, images []models.WordPhoto) error {
	var previous []uint
	if err := tx.Model(&models.WordPhotoLink{}).Where("document_id = ?", id).Pluck("photo_id", &previous).Error; err != nil {
		return err
	}
	if err := tx.Where("document_id = ?", id).Delete(&models.WordPhotoLink{}).Error; err != nil {
		return err
	}
	for i, photo := range images {
		var stored models.WordPhoto
		if err := tx.Select("id").Where("digest = ?", photo.Digest).First(&stored).Error; errors.Is(err, gorm.ErrRecordNotFound) {
			if err := tx.Create(&photo).Error; err != nil {
				return err
			}
			stored.ID = photo.ID
		} else if err != nil {
			return err
		}
		if err := tx.Create(&models.WordPhotoLink{DocumentID: id, Slot: i, PhotoID: stored.ID}).Error; err != nil {
			return err
		}
	}
	if len(previous) == 0 {
		return nil
	}
	used := tx.Model(&models.WordPhotoLink{}).Select("photo_id")
	return tx.Where("id IN ? AND id NOT IN (?)", previous, used).Delete(&models.WordPhoto{}).Error
}

func serveWordPhoto(w http.ResponseWriter, r *http.Request, db *gorm.DB, row models.WordDocument) {
	slot, err := strconv.Atoi(r.PathValue("slot"))
	var image models.WordPhoto
	link := db.Model(&models.WordPhotoLink{}).Select("photo_id").Where("document_id = ? AND slot = ?", row.ID, slot)
	if err != nil || slot < 0 || db.Where("id IN (?)", link).First(&image).Error != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", http.DetectContentType(image.Data))
	w.Write(image.Data)
}
