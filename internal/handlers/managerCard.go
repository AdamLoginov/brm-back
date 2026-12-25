package handlers

import (
	"encoding/json"
	"errors"
	"gorm.io/gorm"
	"net/http"
	"project/internal/database"
	"project/internal/models"
	"strings"
)

func GetAllManageCard(w http.ResponseWriter, r *http.Request) {
	var managerCard []models.ManagerCard

	if err := database.DB.Find(&managerCard).Error; err != nil {
		http.Error(w, "Не удалось найти карточку менеджера", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(managerCard)
}

func CreateManagerCrad(w http.ResponseWriter, r *http.Request) {
	var managerCard models.ManagerCard

	if err := json.NewDecoder(r.Body).Decode(&managerCard); err != nil {
		http.Error(w, "Ошибка в полученных данных", http.StatusInternalServerError)
		return
	}

	tx := database.ForRequest(r).Begin()
	if tx.Error != nil {
		http.Error(w, "Ошибка инициализации транзакции", http.StatusInternalServerError)
		return
	}
	defer tx.Rollback()

	var supplier models.Suplers
	if managerCard.SupplierID == 0 || tx.First(&supplier, managerCard.SupplierID).Error != nil {
		http.Error(w, "Поставщик не найден", http.StatusNotFound)
		return
	}
	if supplier.Marketplace {
		http.Error(w, "У маркетплейса нельзя создать карточку менеджера", http.StatusConflict)
		return
	}
	if err := tx.Omit("Suplers").Create(&managerCard).Error; err != nil {
		http.Error(w, "Не удалось найти карточку менеджера", http.StatusInternalServerError)
		return
	}

	dialog := models.Dialog{
		ManagerCardID: managerCard.ID,
		EmailTo:       managerCard.Email,
	}
	if err := tx.Create(&dialog).Error; err != nil {
		http.Error(w, "Не удалось создать диалог", http.StatusInternalServerError)
		return
	}

	err := tx.Model(&models.Email{}).
		Where("email_to = ? OR email_from = ?", managerCard.Email, managerCard.Email).
		Updates(map[string]interface{}{"dialog_id": dialog.ID}).Error

	if err != nil {
		http.Error(w, "Ошибка при привязке существующих писем к диалогу", http.StatusInternalServerError)
		return
	}

	if err := tx.Commit().Error; err != nil {
		http.Error(w, "Не удалось зафиксировать изменения в БД", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(models.Response{Message: "Карточка менеджера успешно создан!"})
}

// новый код chat: изменяем контакт только внутри его компании.
func UpdateSupplierManager(w http.ResponseWriter, r *http.Request) {
	var input struct {
		FullName string `json:"full_name"`
		Position string `json:"position"`
		Email    string `json:"email"`
		Phone    string `json:"phone_number"`
		Comment  string `json:"comment"`
	}
	if !workDecode(w, r, &input) {
		return
	}
	if strings.TrimSpace(input.FullName) == "" {
		http.Error(w, "Укажите ФИО", 400)
		return
	}
	err := database.ForRequest(r).Transaction(func(tx *gorm.DB) error {
		var manager models.ManagerCard
		if err := tx.Where("id = ? AND supplier_id = ?", r.PathValue("managerId"), r.PathValue("id")).First(&manager).Error; err != nil {
			return err
		}
		email := strings.TrimSpace(input.Email)
		if manager.Email != email {
			if err := tx.Model(&models.Dialog{}).Where("manager_card_id = ?", manager.ID).Update("email_to", email).Error; err != nil {
				return err
			}
		}
		return tx.Model(&manager).Updates(map[string]any{"full_name": strings.TrimSpace(input.FullName), "email": email, "phone_number": strings.TrimSpace(input.Phone), "position": strings.TrimSpace(input.Position), "comment": strings.TrimSpace(input.Comment)}).Error
	})
	if errors.Is(err, gorm.ErrRecordNotFound) {
		http.Error(w, "Менеджер не найден", 404)
		return
	}
	if err != nil {
		http.Error(w, "Не удалось сохранить менеджера", 500)
		return
	}
	w.WriteHeader(204)
}

func DeleteManagerCard(w http.ResponseWriter, r *http.Request) {
	var manageCardID = r.PathValue("id")

	if err := database.ForRequest(r).Delete(&models.ManagerCard{}, manageCardID).Error; err != nil {
		http.Error(w, "Не удалось найти карточку менеджера", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(models.Response{Message: "Карточка менеджера успешно удалена!"})
}
