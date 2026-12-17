package handlers

import (
	"archive/zip"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"strconv"
	"strings"
	"time"

	"project/internal/database"
	"project/internal/models"
	"project/internal/service"
)

// Имена из карточки не должны создавать дополнительные уровни внутри архива.
func archivePart(name string) string {
	name = strings.Map(func(r rune) rune {
		if r < 32 || strings.ContainsRune("\\/:*?\"<>|", r) {
			return '_'
		}
		return r
	}, name)
	name = strings.Trim(name, " .")
	if name == "" {
		return "Без названия"
	}
	return name
}

func archiveUnique(name string, used map[string]bool) string {
	ext := path.Ext(name)
	base := strings.TrimSuffix(name, ext)
	for n := 2; used[strings.ToLower(name)]; n++ {
		name = fmt.Sprintf("%s (%d)%s", base, n, ext)
	}
	used[strings.ToLower(name)] = true
	return name
}

func addEmployeeFile(z *zip.Writer, doc models.EmployeeDocuments, name string) error {
	location, err := service.FileLocation(database.DB, doc.StoredFileID, doc.FilePath)
	if err != nil {
		return err
	}
	file, err := os.Open(location)
	if err != nil {
		return err
	}
	defer file.Close()
	entry, err := z.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store, Modified: doc.CreatedAt})
	if err != nil {
		return err
	}
	_, err = io.Copy(entry, file)
	return err
}

// Отдаём только полный ZIP. Временный файл удаляется и при ошибке чтения документа.
func EmployeeDocumentsArchive(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseUint(r.PathValue("id"), 10, 64)
	var card models.EmployeeCard
	if err != nil || id == 0 || database.DB.Select("id", "surname", "name", "middle_name").First(&card, id).Error != nil {
		http.Error(w, "Сотрудник не найден", 404)
		return
	}
	var docs []models.EmployeeDocuments
	if err := database.DB.Preload("CategoryEmployeeDocument.Group").Where("employee_card_id = ?", card.ID).Order("id").Find(&docs).Error; err != nil {
		http.Error(w, "Не удалось получить документы", 500)
		return
	}
	if len(docs) == 0 {
		http.Error(w, "Нет документов для скачивания", 404)
		return
	}
	tmp, err := os.CreateTemp("", "employee-*.zip")
	if err != nil {
		http.Error(w, "Не удалось создать архив", 500)
		return
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	z := zip.NewWriter(tmp)
	folders := map[uint]string{}
	usedFolders, usedFiles := map[string]bool{}, map[string]bool{}
	for _, doc := range docs {
		if r.Context().Err() != nil {
			return
		}
		groupID, folder := uint(0), "Без группы"
		if group := doc.CategoryEmployeeDocument.Group; group != nil {
			groupID, folder = group.ID, group.Name
		}
		if folders[groupID] == "" {
			folders[groupID] = archiveUnique(archivePart(folder), usedFolders)
		}
		entry := archiveUnique(folders[groupID]+"/"+archivePart(doc.FileName), usedFiles)
		if err := addEmployeeFile(z, doc, entry); err != nil {
			http.Error(w, "Не удалось добавить документ в архив", 500)
			return
		}
	}
	if err := z.Close(); err != nil {
		http.Error(w, "Не удалось завершить архив", 500)
		return
	}
	name := "Сотрудник " + strconv.FormatUint(id, 10)
	if card.Surname != nil && strings.TrimSpace(*card.Surname) != "" {
		name = strings.TrimSpace(*card.Surname)
	}
	var initials string
	for _, part := range []*string{&card.Name, card.MiddleName} {
		if part != nil && strings.TrimSpace(*part) != "" {
			initials += "." + strings.ToUpper(string([]rune(strings.TrimSpace(*part))[0]))
		}
	}
	name = strings.TrimSpace(archivePart(name) + " " + strings.TrimPrefix(initials, ".")) + ".zip"
	service.SetFileResponseHeaders(w, name, "application/zip", true)
	http.ServeContent(w, r, name, time.Time{}, tmp)
}
