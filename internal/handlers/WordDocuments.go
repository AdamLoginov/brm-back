package handlers

import (
	"bytes"
	"encoding/json"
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
	if r.Method == http.MethodPost && r.PathValue("id") != "" {
		copyWordDocument(w, r, db, user)
		return
	}
	var row models.WordDocument
	if r.Method != http.MethodPost {
		own := db.Where("author_id = ?", user)
		if r.PathValue("id") == "" {
			var rows []models.WordDocument
			if own.Omit("FormState").Order("id DESC").Find(&rows).Error != nil {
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
			err := db.Transaction(func(tx *gorm.DB) error {
				result := tx.Unscoped().Where("author_id = ? AND updated_at = ?", user, row.UpdatedAt).Delete(&row)
				if result.Error != nil || result.RowsAffected != 1 {
					return gorm.ErrRecordNotFound
				}
				return setWordPhotos(tx, row.ID, nil)
			})
			if err != nil {
				http.Error(w, "Не удалось удалить документ", 409)
				return
			}
			collectWordFile(db, row.SourceWordID, true)
			collectWordFile(db, row.WordID, false)
			w.WriteHeader(http.StatusNoContent)
			return
		case http.MethodGet, http.MethodHead:
			if r.PathValue("slot") != "" {
				serveWordPhoto(w, r, db, row)
				return
			}
			if strings.HasSuffix(r.URL.Path, "/edit") {
				workJSON(w, map[string]any{"item": row, "state": json.RawMessage(nullIfEmpty(row.FormState))})
				return
			}
			if strings.HasSuffix(r.URL.Path, "/source") {
				if row.SourceWordID == 0 || row.FormState == "" {
					http.NotFound(w, r)
					return
				}
				row.WordID = row.SourceWordID
			}
			if row.WordID == 0 {
				http.Error(w, "Для сборки документа откройте форму скачивания", 409)
				return
			}
			downloadWordDocument(w, r, db, row)
			return
		}
	}
	saveWordDocument(w, r, db, user, row)
}

func copyWordDocument(w http.ResponseWriter, r *http.Request, db *gorm.DB, user uint) {
	id, err := strconv.ParseUint(r.PathValue("id"), 10, 64)
	if err != nil || id == 0 {
		http.NotFound(w, r)
		return
	}
	var result models.WordDocument
	err = db.Transaction(func(tx *gorm.DB) error {
		var source models.WordDocument
		if err := tx.Where("author_id = ?", user).First(&source, id).Error; err != nil {
			return err
		}
		const suffix = " (копия)"
		name := []rune(source.Name)
		if limit := 150 - len([]rune(suffix)); len(name) > limit {
			name = name[:limit]
		}
		result = models.WordDocument{
			AuthorID: user, Name: strings.TrimSpace(string(name)) + suffix,
			Template: source.Template, SourceWordID: source.SourceWordID,
			WordID: source.WordID, FormState: source.FormState,
		}
		if err := tx.Create(&result).Error; err != nil {
			return err
		}
		var links []models.WordPhotoLink
		if err := tx.Where("document_id = ?", source.ID).Find(&links).Error; err != nil {
			return err
		}
		if len(links) == 0 {
			return nil
		}
		for i := range links {
			links[i].DocumentID = result.ID
		}
		return tx.Create(&links).Error
	})
	if errors.Is(err, gorm.ErrRecordNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		http.Error(w, "Не удалось создать копию документа", 500)
		return
	}
	workJSON(w, result)
}

func nullIfEmpty(state string) string {
	if state == "" {
		return "null"
	}
	return state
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
	r.Body = http.MaxBytesReader(w, r.Body, limit+(5<<20))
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
	if editing && row.WordID != 0 {
		saveLegacyWord(w, r, db, row, version)
		return
	}
	state := r.PostFormValue("state")
	var meta struct {
		Version  int                  `json:"version"`
		Photos   []string             `json:"photos"`
		Values   map[string]string    `json:"values"`
		Template *models.WordTemplate `json:"template"`
	}
	if len(state) > 4<<20 || json.Unmarshal([]byte(state), &meta) != nil || meta.Version != 2 || meta.Values == nil || meta.Template == nil || len(r.MultipartForm.File["word"]) != 0 {
		http.Error(w, "Обновите страницу и проверьте данные документа", 400)
		return
	}
	images, err := readWordPhotos(r, len(meta.Photos))
	if err != nil {
		http.Error(w, "Проверьте фотографии документа", 400)
		return
	}
	row.FormState = state
	err = db.Transaction(func(tx *gorm.DB) error {
		if editing {
			if !row.UpdatedAt.Equal(version) {
				return gorm.ErrRecordNotFound
			}
			result := tx.Model(&row).Where("author_id = ? AND updated_at = ?", user, row.UpdatedAt).
				Select("Name", "FormState", "UpdatedAt").Updates(&row)
			if result.Error != nil || result.RowsAffected != 1 {
				return gorm.ErrRecordNotFound
			}
		} else {
			var template models.WordTemplate
			if err := tx.First(&template, id).Error; err != nil {
				return err
			}
			if !template.UpdatedAt.Equal(version) || template.WordID == 0 {
				return gorm.ErrRecordNotFound
			}
			row.Template, row.SourceWordID = template.Name, template.WordID
			if err := tx.Create(&row).Error; err != nil {
				return err
			}
		}
		return setWordPhotos(tx, row.ID, images)
	})
	if errors.Is(err, gorm.ErrRecordNotFound) {
		http.Error(w, "Документ или шаблон изменён. Обновите страницу.", 409)
		return
	}
	if err != nil {
		http.Error(w, "Не удалось сохранить документ", 500)
		return
	}
	workJSON(w, row)
}

// Only pre-existing standalone files support manual DOCX replacement.
func saveLegacyWord(w http.ResponseWriter, r *http.Request, db *gorm.DB, row models.WordDocument, version time.Time) {
	previous, source := row.WordID, row.SourceWordID
	batch := &service.FileStorageBatch{}
	defer batch.Close()
	file, header, err := r.FormFile("word")
	if err != nil && !errors.Is(err, http.ErrMissingFile) {
		http.Error(w, "Не удалось прочитать файл", 400)
		return
	}
	var data []byte
	if file != nil {
		defer file.Close()
		if header.Size > 32<<20 {
			http.Error(w, "Размер документа превышает 32 МБ", 413)
			return
		}
		data, err = io.ReadAll(file)
		if err != nil || service.CheckWordTemplate(data) != nil {
			http.Error(w, "Проверьте файл DOCX", 422)
			return
		}
		row.SourceWordID, row.FormState = 0, ""
	}
	err = db.Transaction(func(tx *gorm.DB) error {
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
		result := tx.Model(&row).Where("author_id = ? AND updated_at = ?", row.AuthorID, row.UpdatedAt).
			Select("Name", "WordID", "SourceWordID", "FormState", "UpdatedAt").Updates(&row)
		if result.Error != nil || result.RowsAffected != 1 {
			return gorm.ErrRecordNotFound
		}
		return nil
	})
	if err != nil {
		http.Error(w, "Не удалось изменить документ. Обновите список и повторите попытку.", 409)
		return
	}
	batch.Commit()
	if previous != row.WordID {
		collectWordFile(db, previous, false)
		collectWordFile(db, source, true)
	}
	workJSON(w, row)
}
