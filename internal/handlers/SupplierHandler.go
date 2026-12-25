package handlers

import (
	"encoding/json"
	"errors"
	"gorm.io/gorm"
	"log"
	"net/http"
	"project/internal/database"
	"project/internal/models"
	"strings"
)

func GetAllSupler(w http.ResponseWriter, r *http.Request) {
	var suplers []models.Suplers

	if err := database.DB.Preload("ManagerCards").Preload("CategorySuppliers").Find(&suplers).Error; err != nil {
		http.Error(w, "Не удалось создать поставщика", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(suplers)
}

func GetDetailSupplier(w http.ResponseWriter, r *http.Request) {
	var idSupler = r.PathValue("id")
	var supler models.Suplers

	if err := database.DB.Preload("ManagerCards").Preload("CategorySuppliers").First(&supler, idSupler).Error; err != nil { // новый код chat: категории в карточке поставщика
		http.Error(w, "Не удалось найти поставщика!", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	history, err := supplierPurchases(r, supler.ID)
	if err != nil {
		http.Error(w, "Не удалось загрузить историю заказов", http.StatusInternalServerError)
		return
	}
	json.NewEncoder(w).Encode(struct {
		models.Suplers
		Orders []supplierPurchase `json:"orders"`
	}{supler, history})
}

func CreateSupler(w http.ResponseWriter, r *http.Request) {
	var category []models.CategorySuppliers

	var input struct {
		Name       string `json:"name"`
		Link       string `json:"link"`
		Marketplace bool `json:"marketplace"`
		CategoryId []uint `json:"category_id"`
	}

	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		log.Println("[ERROR] Ошибка в получении данных при создании компании")
		http.Error(w, "[ERROR] Ошибка в получении данных при создании компании", http.StatusBadRequest)
		return
	}

	if input.Marketplace {
		input.CategoryId = nil
	}
	if err := database.ForRequest(r).Where("id IN ?", input.CategoryId).Find(&category).Error; err != nil {
		log.Println("[ERROR] Ошибка при поиске категорий")
		http.Error(w, "[ERROR] Ошибка при поиске категорий", http.StatusBadRequest)
		return
	}

	if err := database.ForRequest(r).Create(&models.Suplers{
		Name:              input.Name,
		Link:              input.Link,
		Marketplace:       input.Marketplace,
		CategorySuppliers: category,
	}).Error; err != nil {
		log.Println("[ERROR] Ошибка при сохранении данных компании")
		http.Error(w, "[ERROR] Ошибка при сохранении данных компании", http.StatusBadRequest)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(models.Response{Message: "Поставщик успешно создан!"})
}

// func UpdateSupler(w http.ResponseWriter, r *http.Request) {
// 	var idSupler = r.PathValue("id")
// 	var supler models.Suplers
// 	var input struct {
// 		Name           string `json:"name"`
// 		Specialization string `json:"specialization"`
// 		Email          string `json:"email"`
// 	}

// 	if err := database.ForRequest(r).First(&supler, idSupler).Error; err != nil {
// 		http.Error(w, "Не удалось найти поставщика", http.StatusInternalServerError)
// 		return
// 	}

// 	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
// 		http.Error(w, "Не верно введенные данные", http.StatusInternalServerError)
// 		return
// 	}

// 	if err := database.ForRequest(r).Model(&supler).Updates(models.Suplers{
// 		Name:           input.Name,
// 		Specialization: input.Specialization,
// 		Email:          input.Email,
// 	}).Error; err != nil {
// 		http.Error(w, "Ошибка при внессении изменений в базу данных", http.StatusInternalServerError)
// 		return
// 	}

// 	w.Header().Set("Content-Type", "application/json")
// 	json.NewEncoder(w).Encode(models.Response{Message: "Сотрудник успешно удален!"})
// }

// новый код chat: реквизиты компании и выбор категорий сохраняются вместе.
func UpdateSupplier(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Name       string `json:"name"`
		Link       string `json:"link"`
		Marketplace *bool `json:"marketplace"`
		Categories []uint `json:"category_id"`
	}
	if !workDecode(w, r, &input) {
		return
	}
	if strings.TrimSpace(input.Name) == "" {
		http.Error(w, "Укажите название компании", 400)
		return
	}
	err := database.ForRequest(r).Transaction(func(tx *gorm.DB) error {
		var company models.Suplers
		if err := tx.Where("id = ?", r.PathValue("id")).First(&company).Error; err != nil {
			return err
		}
		var categories []models.CategorySuppliers
		marketplace := company.Marketplace
		if input.Marketplace != nil {
			marketplace = *input.Marketplace
		}
		if !marketplace && len(input.Categories) > 0 {
			if err := tx.Where("id IN ?", input.Categories).Find(&categories).Error; err != nil {
				return err
			}
			if len(categories) != len(input.Categories) {
				return gorm.ErrRecordNotFound
			}
		}
		fields := map[string]any{"name": strings.TrimSpace(input.Name), "link": strings.TrimSpace(input.Link)}
		if input.Marketplace != nil {
			fields["marketplace"] = *input.Marketplace
		}
		if err := tx.Model(&company).Updates(fields).Error; err != nil {
			return err
		}
		if marketplace {
			return nil
		}
		return tx.Model(&company).Association("CategorySuppliers").Replace(categories)
	})
	if errors.Is(err, gorm.ErrRecordNotFound) {
		http.Error(w, "Поставщик или категория не найдены", 404)
		return
	}
	if err != nil {
		http.Error(w, "Не удалось сохранить поставщика", 500)
		return
	}
	w.WriteHeader(204)
}

func DeleteSupplierHandler(w http.ResponseWriter, r *http.Request) {
	var idSupler = r.PathValue("id")
	if err := database.ForRequest(r).Delete(&models.Suplers{}, idSupler).Error; err != nil {
		http.Error(w, "Не удалось удалить сотрудника", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(models.Response{Message: "Сотрудник успешно удален!"})
}

// ------------------------------------------------------------------------------------------

func GetAllCategorySupplierHandler(w http.ResponseWriter, r *http.Request) {
	var categoryes []models.CategorySuppliers

	if err := database.DB.Find(&categoryes).Error; err != nil {
		log.Println("[ERROR] Ошибка в получении категорий")
		http.Error(w, "Ошибка в получении категорий", http.StatusBadRequest)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(categoryes)
}

func CreateCategorySupplierHandler(w http.ResponseWriter, r *http.Request) {
	var category models.CategorySuppliers

	if err := json.NewDecoder(r.Body).Decode(&category); err != nil {
		log.Println("[ERROR Ошибка в полученных данных категории]")
		http.Error(w, "Ошибка в получении данных категории", http.StatusBadRequest)
		return
	}

	if err := database.ForRequest(r).Create(&category).Error; err != nil {
		log.Println("[ERROR Ошибка при сохранени данных категории]")
		http.Error(w, "Ошибка при сохранени данных категории", http.StatusBadRequest)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(models.Response{Message: "Успешное создание категории"})
}

func DeleteCategorySupplierHandler(w http.ResponseWriter, r *http.Request) {
	var categoryId = r.PathValue("id")

	if err := database.ForRequest(r).Delete(&models.CategorySuppliers{}, categoryId).Error; err != nil {
		log.Println("[ERROR] Ошибка при удалении категории")
		http.Error(w, "Ошибка при удалении категории", http.StatusBadRequest)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(models.Response{Message: "Категория успешно удалена"})
}
