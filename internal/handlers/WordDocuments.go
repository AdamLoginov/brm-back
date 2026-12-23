package handlers

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"project/internal/database"
	"project/internal/middleware"
	"project/internal/models"
	"project/internal/service"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"
)

func WordDocuments(w http.ResponseWriter, r *http.Request) {
	serveDocuments(w, r, database.ForRequest(r), middleware.CurrentUserID(r))
}

func serveDocuments(w http.ResponseWriter, r *http.Request, db *gorm.DB, user uint) {
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if user == 0 {
		http.Error(w, "Требуется вход", 401)
		return
	}
	var row models.WordDocument
	if r.Method != http.MethodPost {
		own := db.Where("author_id = ?", user)
		if r.PathValue("id") == "" {
			var rows []models.WordDocument
			if own.Order("id DESC").Find(&rows).Error != nil {
				http.Error(w, "Не удалось получить документы", 500)
				return
			}
			workJSON(w, rows)
			return
		}
		id, err := strconv.ParseUint(r.PathValue("id"), 10, 64)
		if err != nil || id == 0 || own.First(&row, id).Error != nil {
			http.NotFound(w, r)
			return
		}
		switch r.Method {
		case http.MethodDelete:
			result := db.Where("author_id = ?", user).Delete(&row)
			if result.Error != nil || result.RowsAffected != 1 {
				http.Error(w, "Не удалось удалить документ", 409)
				return
			}
			w.WriteHeader(http.StatusNoContent)
			return
		case http.MethodGet:
			downloadWordDocument(w, r, db, row)
			return
		}
	}
	saveWordDocument(w, r, db, user, row)
}

func downloadWordDocument(w http.ResponseWriter, r *http.Request, db *gorm.DB, row models.WordDocument) {
	path, err := service.FileLocation(db, &row.WordID, "")
	if err != nil {
		http.Error(w, "Файл не найден", 404)
		return
	}
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.wordprocessingml.document")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": row.Name + ".docx"}))
	http.ServeFile(w, r, path)
}

func saveWordDocument(w http.ResponseWriter, r *http.Request, db *gorm.DB, user uint, row models.WordDocument) {
	const limit = 32 << 20
	r.Body = http.MaxBytesReader(w, r.Body, limit+(1<<20))
	if err := r.ParseMultipartForm(2 << 20); err != nil {
		http.Error(w, "Проверьте размер документа (до 32 МБ)", 400)
		return
	}
	defer r.MultipartForm.RemoveAll()
	id, err := strconv.ParseUint(r.FormValue("template_id"), 10, 64)
	version, dateErr := time.Parse(time.RFC3339Nano, r.FormValue("version"))
	row.Name = strings.TrimSpace(r.FormValue("name"))
	row.AuthorID = user
	editing := r.Method == http.MethodPut
	if (!editing && (err != nil || id == 0)) || dateErr != nil || row.Name == "" || len([]rune(row.Name)) > 150 || strings.ContainsAny(row.Name, "/\\\r\n\x00") {
		http.Error(w, "Проверьте шаблон и название документа", 400)
		return
	}
	file, header, err := r.FormFile("word")
	if editing && errors.Is(err, http.ErrMissingFile) {
		updateWordDocument(w, db, &row, version, nil)
		return
	}
	if err != nil {
		http.Error(w, "Не передан документ", 400)
		return
	}
	defer file.Close()
	if header.Size > limit {
		http.Error(w, "Размер документа превышает 32 МБ", 413)
		return
	}
	data, err := io.ReadAll(file)
	if err != nil {
		http.Error(w, "Не удалось прочитать документ", 400)
		return
	}
	if err = service.CheckWordTemplate(data); err != nil {
		http.Error(w, err.Error(), 422)
		return
	}
	if editing {
		updateWordDocument(w, db, &row, version, data)
		return
	}
	batch := &service.FileStorageBatch{}
	defer batch.Close()
	stale := errors.New("шаблон изменён")
	err = db.Transaction(func(tx *gorm.DB) error {
		var template models.WordTemplate
		if err := tx.First(&template, id).Error; err != nil {
			return err
		}
		if !template.UpdatedAt.Equal(version) {
			return stale
		}
		word, err := batch.Save(tx, bytes.NewReader(data), row.Name+".docx", "word_document", user, func(id uint) string {
			return fmt.Sprintf("word-documents/%d.docx", id)
		})
		if err != nil {
			return err
		}
		row.Template, row.WordID = template.Name, word.ID
		return tx.Create(&row).Error
	})
	if errors.Is(err, stale) || errors.Is(err, gorm.ErrRecordNotFound) {
		http.Error(w, "Шаблон изменён или удалён. Откройте форму заново.", 409)
		return
	}
	if err != nil {
		http.Error(w, "Не удалось сохранить документ", 500)
		return
	}
	batch.Commit()
	workJSON(w, row)
}

func updateWordDocument(w http.ResponseWriter, db *gorm.DB, row *models.WordDocument, version time.Time, data []byte) {
	batch := &service.FileStorageBatch{}
	defer batch.Close()
	err := db.Transaction(func(tx *gorm.DB) error {
		if !row.UpdatedAt.Equal(version) {
			return gorm.ErrRecordNotFound
		}
		if data != nil {
			word, err := batch.Save(tx, bytes.NewReader(data), row.Name+".docx", "word_document", row.AuthorID, func(id uint) string {
				return fmt.Sprintf("word-documents/%d.docx", id)
			})
			if err != nil {
				return err
			}
			row.WordID = word.ID
		}
		result := tx.Model(row).Where("author_id = ? AND updated_at = ?", row.AuthorID, row.UpdatedAt).
			Select("Name", "WordID", "UpdatedAt").Updates(row)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return gorm.ErrRecordNotFound
		}
		return tx.First(row, row.ID).Error
	})
	if err != nil {
		http.Error(w, "Не удалось изменить документ. Обновите список и повторите попытку.", 409)
		return
	}
	batch.Commit()
	workJSON(w, row)
}
