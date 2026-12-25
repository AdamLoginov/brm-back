package handlers

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"gorm.io/gorm"
	"net/http"
	"project/internal/access"
	"project/internal/database"
	"project/internal/middleware"
	"project/internal/models"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

type archiveError string

func (e archiveError) Error() string { return string(e) }

const invalidArchive = archiveError("Проверьте реквизиты документа и категорию")

var archiveLock sync.Mutex

type archiveRequest struct {
	CategoryID, ParentID, Version uint
	IDs                               []uint
	Priority                          int
	Name, DocumentDate, Comment       string
	Count, Contracts                  int
}
type archiveSession struct {
	db              *gorm.DB
	agreement, user uint
	manage          bool
}
type archiveRow struct {
	models.AgreementFile
	Uploaded         time.Time
	Author, Original string
	Size             int64
}

func (a archiveSession) rows() *gorm.DB {
	return a.db.Model(&models.AgreementFile{}).Where("agreement_files.agreement_id = ?", a.agreement).
		Select("agreement_files.*, v.created_at AS uploaded, u.login AS author, s.original_name AS original, s.size").
		Joins("JOIN agreement_file_versions v ON v.file_id=agreement_files.id AND v.number=agreement_files.version AND v.deleted_at IS NULL").
		Joins("JOIN stored_files s ON s.id=v.stored_file_id AND s.deleted_at IS NULL").
		Joins("LEFT JOIN users u ON u.id=v.author_id")
}
func (a archiveSession) files() *gorm.DB { return a.db.Where("agreement_id = ?", a.agreement) }
func (a archiveSession) category(id uint) error {
	if id == 0 {
		return nil
	}
	return a.db.First(&models.AgreementFileCategory{}, id).Error
}
func (a archiveSession) list() (any, error) {
	rows := []archiveRow{}
	if err := a.rows().Order("v.created_at DESC, agreement_files.id DESC").Find(&rows).Error; err != nil {
		return nil, err
	}
	cats := []models.AgreementFileCategory{}
	if err := a.db.Order("priority,id").Find(&cats).Error; err != nil {
		return nil, err
	}
	counts := []struct {
		CategoryID       uint
		Count, Contracts int
	}{}
	if a.manage {
		if err := a.db.Model(&models.AgreementFile{}).Select("category_id,count(*) AS count,count(distinct agreement_id) AS contracts").Group("category_id").Scan(&counts).Error; err != nil {
			return nil, err
		}
	}
	return map[string]any{"rows": rows, "categories": cats, "manage": a.manage, "counts": counts, "extensions": archiveExtensions}, nil
}
func (a archiveSession) versions(id uint) (any, error) {
	var f models.AgreementFile
	if err := a.files().First(&f, id).Error; err != nil {
		return nil, err
	}
	rows := []struct {
		Number                    uint
		Comment, Author, Original string
		Size                      int64
		Uploaded                  time.Time
	}{}
	err := a.db.Model(&models.AgreementFileVersion{}).Select("agreement_file_versions.number,agreement_file_versions.comment,agreement_file_versions.created_at AS uploaded,u.login AS author,s.original_name AS original,s.size").Joins("JOIN stored_files s ON s.id=agreement_file_versions.stored_file_id").Joins("LEFT JOIN users u ON u.id=agreement_file_versions.author_id").Where("file_id=?", id).Order("number DESC").Scan(&rows).Error
	return rows, err
}
func (in *archiveRequest) validate() error {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || utf8.RuneCountInString(in.Name) > 255 || utf8.RuneCountInString(in.Comment) > 4000 {
		return invalidArchive
	}
	if in.DocumentDate != "" {
		if _, err := time.Parse("2006-01-02", in.DocumentDate); err != nil {
			return invalidArchive
		}
	}
	return nil
}
func (a archiveSession) change(action string, id uint, in archiveRequest) error {
	if id != 0 {
		in.IDs = []uint{id}
	}
	if len(in.IDs) == 0 {
		return invalidArchive
	}
	var files []models.AgreementFile
	if err := a.files().Where("id IN ?", in.IDs).Find(&files).Error; err != nil {
		return err
	}
	if len(files) != len(in.IDs) {
		return gorm.ErrRecordNotFound
	}
	if action == "move" || action == "edit" {
		if err := a.category(in.CategoryID); err != nil {
			return err
		}
	}
	for _, f := range files {
		switch action {
		case "delete":
			if err := a.db.Delete(&f).Error; err != nil {
				return err
			}
			continue
		case "move":
			f.CategoryID = in.CategoryID
		case "edit":
			if err := in.validate(); err != nil {
				return err
			}
			f.Name, f.Comment, f.CategoryID, f.DocumentDate = in.Name, in.Comment, in.CategoryID, in.DocumentDate
		case "restore":
			var old models.AgreementFileVersion
			if err := a.db.Where("file_id=? AND number=?", id, in.Version).First(&old).Error; err != nil {
				return err
			}
			f.Version++
			if err := a.db.Create(&models.AgreementFileVersion{FileID: id, Number: f.Version, AuthorID: a.user, StoredFileID: old.StoredFileID, Comment: "Восстановлена версия " + fmt.Sprint(in.Version)}).Error; err != nil {
				return err
			}
		default:
			return invalidArchive
		}
		if err := a.db.Save(&f).Error; err != nil {
			return err
		}
	}
	return nil
}
func AgreementArchive(w http.ResponseWriter, r *http.Request) {
	user := middleware.CurrentUserID(r)
	agreement, err := consumableID(r.PathValue("id"))
	rights, ok := access.From(r.Context())
	if err != nil || user == 0 || !ok || !rights.Allows(agreement, "files") {
		http.Error(w, "Нет доступа к архиву", 403)
		return
	}
	db := database.ForRequest(r).WithContext(r.Context())
	if err = db.First(&models.Agreement{}, agreement).Error; err != nil {
		http.Error(w, "Договор не найден", 404)
		return
	}
	p, _ := access.EmployeeRights(r.Context())
	a := archiveSession{db, agreement, user, p.CanManageAccess()}
	if a.manage {
		var n int64
		a.manage = db.Model(&models.AgreementFile{}).Where("agreement_id NOT IN ?", rights.IDs("files")).Count(&n).Error == nil && n == 0
	}
	archiveServe(w, r, a)
}
func decodeArchive(w http.ResponseWriter, r *http.Request, in *archiveRequest) bool {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20))
	decoder.DisallowUnknownFields()
	if decoder.Decode(in) != nil || decoder.Decode(&struct{}{}) != io.EOF {
		http.Error(w, "Некорректные данные запроса", 400)
		return false
	}
	return true
}

func archiveServe(w http.ResponseWriter, r *http.Request, a archiveSession) {
	action := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
	var id uint
	var err error
	if raw := r.PathValue("fileId"); raw != "" {
		id, err = consumableID(raw)
		if err != nil {
			http.Error(w, "Неверный документ", 400)
			return
		}
		if r.Method == "PATCH" {
			action = "edit"
		}
	}
	var result any = true
	switch {
	case r.Method == "GET" && action == "files":
		result, err = a.list()
	case r.Method == "GET" && action == "versions":
		result, err = a.versions(id)
	case r.Method == "GET" && action == "download":
		err = a.download(w, r, id)
		if err == nil {
			return
		}
	case action == "upload" || action == "versions":
		result, err = a.upload(w, r, id)
	default:
		var in archiveRequest
		if !decodeArchive(w, r, &in) {
			return
		}
		if action == "zip" {
			err = a.zip(w, in.IDs)
			if err == nil {
				return
			}
			break
		}
		archiveLock.Lock()
		defer archiveLock.Unlock()
		err = a.db.Transaction(func(tx *gorm.DB) error {
			a.db = tx
			if action == "categories" || r.PathValue("folderId") != "" {
				if !a.manage {
					return archiveError("Нет права управления общими категориями")
				}
				return a.folder(r, in)
			}
			return a.change(action, id, in)
		})
	}
	var bad archiveError
	switch {
	case errors.Is(err, gorm.ErrRecordNotFound):
		http.Error(w, "Запись не найдена", 404)
	case errors.As(err, &bad):
		http.Error(w, bad.Error(), 400)
	case errors.Is(err, errArchiveDuplicate):
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(409)
		json.NewEncoder(w).Encode(result)
	case err != nil:
		http.Error(w, "Не удалось обработать документ", 500)
	default:
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(result)
	}
}
