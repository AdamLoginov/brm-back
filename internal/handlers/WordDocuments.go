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
		path, err := service.FileLocation(db, &row.WordID, "")
		if err != nil {
			http.Error(w, "Файл не найден", 404)
			return
		}
		w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.wordprocessingml.document")
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": row.Name + ".docx"}))
		http.ServeFile(w, r, path)
		return
	}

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
	if err != nil || id == 0 || dateErr != nil || row.Name == "" || len([]rune(row.Name)) > 150 || strings.ContainsAny(row.Name, "/\\\r\n\x00") {
		http.Error(w, "Проверьте шаблон и название документа", 400)
		return
	}
	file, header, err := r.FormFile("word")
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
