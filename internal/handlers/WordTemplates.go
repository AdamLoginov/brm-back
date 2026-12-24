package handlers

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"path/filepath"
	"project/internal/database"
	"project/internal/middleware"
	"project/internal/models"
	"project/internal/service"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"
)

var wordMarkKey = regexp.MustCompile(`^(signature|stamp)[0-9]*$`)
func readWordMarks(raw json.RawMessage, row *models.WordTemplate) bool {
	if len(raw) == 0 {
		return true
	}
	var marks map[string]models.WordMark
	if json.Unmarshal(raw, &marks) != nil {
		return false
	}
	for kind, m := range marks {
		if !wordMarkKey.MatchString(kind) ||
			m.XFrom > m.XTo || m.YFrom > m.YTo ||
			m.AngleFrom < -180 || m.AngleTo > 180 || m.AngleFrom > m.AngleTo {
			return false
		}
	}
	row.Marks = marks
	return true
}

var wordTableKey = regexp.MustCompile(`(?i)^[тt][0-9]+\.[0-9]+$`)
var wordDateKey = regexp.MustCompile(`(?i)^д[0-9]+\.[123]$`)

var wordNameAction = regexp.MustCompile(`^employee\.(full_name|surname|name|middle_name|initials)\.(genitive|dative|accusative|instrumental|prepositional)$`)

func validWordActions(actions map[string]string) bool {
	if len(actions) > 1000 {
		return false
	}
	for name, action := range actions {
		if name == "" || name != strings.TrimSpace(name) || len(name) > 1024 || strings.ContainsAny(name, "{}\r\n") {
			return false
		}
		if strings.HasPrefix(name, "photo:") {
			if len(name) == len("photo:") || (action != "employee.photo" && action != "system.photo") {
				return false
			}
			continue
		}
		switch action {
		case "system.parts_numeric_full", "system.parts_numeric_short", "system.parts_words_full", "system.parts_words_short":
			if !wordDateKey.MatchString(name) {
				return false
			}
		case "system.row_number":
			if !wordTableKey.MatchString(name) {
				return false
			}
		case "user.full_name", "user.surname", "user.name", "user.middle_name":
			actions[name] = "employee." + strings.TrimPrefix(action, "user.")
		case "user.input":
			actions[name] = "system.input"
		case "system.date", "system.input",
			"employee.full_name", "employee.surname", "employee.name",
			"employee.middle_name", "employee.initials", "employee.date_of_birth",
			"employee.place_of_residence", "employee.marital_status", "employee.phone",
			"employee.phones", "employee.email", "employee.pasport_serial",
			"employee.pasport_number", "employee.snils", "employee.profession",
			"employee.specializations", "employee.experience", "employee.education",
			"employee.status", "employee.start_date", "employee.dismissal_date",
			"employee.officially_employed", "employee.employment_order_number", "employee.employment_order_date",
			"employee.is_itr", "employee.agreement_name", "employee.agreement_number",
			"employee.salary_rate", "employee.monthly_salary_kopecks", "employee.has_alimony",
			"employee.clothing_size", "employee.shoe_size", "employee.height_cm":
		default:
			if !wordNameAction.MatchString(action) {
				return false
			}
		}
	}
	return true
}

// Подписи хранятся по исходным ключам Word. Старые шаблоны могут быть без подписей.
func validWordFieldNames(names, actions map[string]string) bool {
	for key, label := range names {
		// В старых шаблонах подписи были и у пользовательских действий.
		if strings.HasPrefix(actions[key], "employee.") {
			delete(names, key)
			continue
		}
		label = strings.TrimSpace(label)
		if actions[key] == "" || label == "" || utf8.RuneCountInString(label) > 120 || strings.ContainsAny(label, "{}\r\n") {
			return false
		}
		names[key] = label
	}
	return true
}

func WordPreview(w http.ResponseWriter, r *http.Request) {
	if middleware.CurrentUserID(r) == 0 {
		http.Error(w, "Требуется авторизация", http.StatusUnauthorized)
		return
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 32<<20))
	if err != nil {
		http.Error(w, "Не удалось принять DOCX до 32 МБ", http.StatusRequestEntityTooLarge)
		return
	}
	if err := service.CheckWordTemplate(data); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	pdf, err := service.WordPDF(r.Context(), data)
	if err != nil {
		http.Error(w, "Не удалось подготовить PDF. Проверьте LibreOffice на сервере.", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Cache-Control", "private, no-store")
	w.Write(pdf)
}

// Все авторизованные пользователи могут управлять общими шаблонами.
func WordTemplates(w http.ResponseWriter, r *http.Request) {
	serveTemplates(w, r, database.ForRequest(r), middleware.CurrentUserID(r))
}

func serveTemplates(w http.ResponseWriter, r *http.Request, db *gorm.DB, user uint) {
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if user == 0 {
		http.Error(w, "Требуется вход", 401)
		return
	}
	reply := func(data any) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(data)
	}
	var row models.WordTemplate
	if raw := r.PathValue("id"); raw != "" {
		id, err := strconv.ParseUint(raw, 10, 64)
		if err != nil || id == 0 || db.First(&row, uint(id)).Error != nil {
			http.Error(w, "Шаблон не найден", 404)
			return
		}
	}
	if r.Method == "GET" || r.Method == "HEAD" {
		if row.ID == 0 {
			var rows []models.WordTemplate
			if db.Order("id DESC").Find(&rows).Error != nil {
				http.Error(w, "Не удалось загрузить шаблоны", 500)
				return
			}
			reply(map[string]any{"items": rows, "user": user})
			return
		}
		switch r.PathValue("file") {
		case "":
			reply(map[string]any{"item": row, "user": user})
			return
		case "word":
			w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.wordprocessingml.document")
			w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": row.Original}))
		default:
			http.NotFound(w, r)
			return
		}
		path, err := service.FileLocation(db, &row.WordID, "")
		if err != nil {
			http.Error(w, "Файл не найден", 404)
			return
		}
		http.ServeFile(w, r, path)
		return
	}
	if r.Method == "PATCH" {
		var input struct {
			Actions    map[string]string `json:"actions"`
			FieldNames map[string]string `json:"field_names"`
			Marks      json.RawMessage   `json:"marks"`
			Version    time.Time         `json:"version"`
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 2<<20)).Decode(&input) != nil || input.Actions == nil || !validWordActions(input.Actions) {
			http.Error(w, "Проверьте назначенные действия", 400)
			return
		}
		if !row.UpdatedAt.Equal(input.Version) {
			http.Error(w, "Шаблон уже изменён. Обновите страницу", 409)
			return
		}
		if !validWordFieldNames(input.FieldNames, input.Actions) {
			http.Error(w, "Проверьте наименования полей", 400)
			return
		}
		if !readWordMarks(input.Marks, &row) {
			http.Error(w, "Проверьте параметры подписи и печати", 400)
			return
		}
		row.Actions, row.FieldNames = input.Actions, input.FieldNames
		result := db.Model(&row).Where("updated_at = ?", row.UpdatedAt).Select("actions", "field_names", "marks").Updates(&row)
		if result.Error != nil || result.RowsAffected != 1 {
			http.Error(w, "Не удалось обновить действия. Обновите страницу", 409)
			return
		}
		reply(row)
		return
	}
	if r.Method == "DELETE" {
		result := db.Where("id = ? AND word_id = ?", row.ID, row.WordID).Delete(&models.WordTemplate{})
		if result.Error != nil || result.RowsAffected != 1 {
			http.Error(w, "Не удалось удалить шаблон", 409)
			return
		}
		collectWordFile(db, row.WordID, true)
		w.WriteHeader(204)
		return
	}
	const limit = 16 << 20
	r.Body = http.MaxBytesReader(w, r.Body, limit+(1<<20))
	if err := r.ParseMultipartForm(2 << 20); err != nil {
		http.Error(w, "Проверьте размер и формат файла", 400)
		return
	}
	defer r.MultipartForm.RemoveAll()
	file, header, err := r.FormFile("word")
	if err != nil {
		http.Error(w, "Выберите файл DOCX", 400)
		return
	}
	defer file.Close()
	if !strings.EqualFold(filepath.Ext(header.Filename), ".docx") || header.Size > limit {
		http.Error(w, "Разрешён DOCX размером до 16 МБ", 400)
		return
	}
	doc, err := io.ReadAll(file)
	if err != nil {
		http.Error(w, "Ошибка чтения файла", 400)
		return
	}
	if err := service.CheckWordTemplate(doc); err != nil {
		http.Error(w, err.Error(), 422)
		return
	}
	name := strings.TrimSpace(r.FormValue("name"))
	if name == "" || len([]rune(name)) > 200 {
		http.Error(w, "Укажите наименование до 200 символов", 400)
		return
	}
	if raw := r.FormValue("actions"); raw != "" {
		var actions map[string]string
		if json.Unmarshal([]byte(raw), &actions) != nil || actions == nil || !validWordActions(actions) {
			http.Error(w, "Проверьте назначенные действия", 400)
			return
		}
		row.Actions = actions
	}
	if raw := r.FormValue("field_names"); raw != "" {
		var names map[string]string
		if json.Unmarshal([]byte(raw), &names) != nil || !validWordFieldNames(names, row.Actions) {
			http.Error(w, "Проверьте наименования полей", 400)
			return
		}
		row.FieldNames = names
	}
	if !readWordMarks(json.RawMessage(r.FormValue("marks")), &row) {
		http.Error(w, "Проверьте параметры подписи и печати", 400)
		return
	}
	batch := &service.FileStorageBatch{}
	defer batch.Close()
	previousWord := row.WordID
	err = db.Transaction(func(tx *gorm.DB) error {
		if row.ID == 0 {
			var author models.User
			if err := tx.Select("login").First(&author, user).Error; err != nil {
				return err
			}
			row.AuthorID, row.Author = user, author.Login
		}
		word, err := batch.Save(tx, bytes.NewReader(doc), header.Filename, "word_template", user, func(id uint) string {
			return fmt.Sprintf("word-templates/%d.docx", id)
		})
		if err != nil {
			return err
		}
		old := row.WordID
		row.Name, row.Original, row.WordID = name, header.Filename, word.ID
		if row.ID == 0 {
			return tx.Create(&row).Error
		}
		result := tx.Model(&row).Where("word_id = ?", old).Select("name", "original", "word_id", "actions", "field_names", "marks").Updates(&row)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return errors.New("шаблон уже изменён")
		}
		return nil
	})
	if err != nil {
		http.Error(w, "Не удалось сохранить шаблон. Обновите список и повторите попытку", 409)
		return
	}
	batch.Commit()
	collectWordFile(db, previousWord, true)
	reply(row)
}
