package handlers

import (
	"encoding/json"
	"errors"
	"net/http"
	"project/internal/database"
	"project/internal/models"
	"strings"
	"unicode/utf8"

	"gorm.io/gorm"
)

func PpeSizes(w http.ResponseWriter, r *http.Request) {
	ppeDirectory[models.PpeSize](w, r, true)
}

func PpeCategories(w http.ResponseWriter, r *http.Request) {
	ppeDirectory[models.PpeCategory](w, r, false)
}

func ppeDirectory[T models.PpeSize | models.PpeCategory](w http.ResponseWriter, r *http.Request, isSize bool) {
	db := database.ForRequest(r)
	if r.Method == http.MethodGet {
		rows := []T{}
		err := db.Find(&rows).Error
		ppeResponse(w, rows, err)
		return
	}
	var input struct{ Name string }
	if r.Method != http.MethodDelete {
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&input) != nil {
			http.Error(w, "Проверьте название", 400)
			return
		}
		input.Name = strings.Join(strings.Fields(input.Name), " ")
		if input.Name == "" || utf8.RuneCountInString(input.Name) > 100 {
			http.Error(w, "Укажите название до 100 символов", 400)
			return
		}
	}
	employeeProfileMutex.Lock()
	defer employeeProfileMutex.Unlock()
	var entry T
	duplicate := errors.New("Такое название уже есть")
	err := db.Transaction(func(tx *gorm.DB) error {
		if r.Method == http.MethodPost {
			return tx.Where("key = ?", strings.ToLower(input.Name)).Attrs(map[string]any{
				"name": input.Name, "key": strings.ToLower(input.Name),
			}).FirstOrCreate(&entry).Error
		}
		id, err := ppeID(r.PathValue("id"))
		if err != nil {
			return err
		}
		if err := tx.First(&entry, id).Error; err != nil {
			return err
		}
		if r.Method == http.MethodDelete {
			column, fields := "category_id", map[string]any{"category_id": nil}
			if isSize {
				column, fields = "size_id", map[string]any{"size_id": nil, "size": ""}
			}
			if err := tx.Unscoped().Model(&models.Ppe{}).Where(column+" = ?", id).Updates(fields).Error; err != nil {
				return err
			}
			return tx.Delete(&entry).Error
		}
		key := strings.ToLower(input.Name)
		var count int64
		if err := tx.Model(&entry).Where("key = ? AND id <> ?", key, id).Count(&count).Error; err != nil {
			return err
		}
		if count > 0 {
			return duplicate
		}
		if err := tx.Model(&entry).Updates(map[string]any{"name": input.Name, "key": key}).Error; err != nil {
			return err
		}
		if isSize {
			return tx.Model(&models.Ppe{}).Where("size_id = ?", id).Update("size", input.Name).Error
		}
		return nil
	})
	if errors.Is(err, duplicate) {
		http.Error(w, err.Error(), 409)
		return
	}
	ppeResponse(w, entry, err)
}
