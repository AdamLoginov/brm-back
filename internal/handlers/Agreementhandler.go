package handlers

import (
	"encoding/json"
	"gorm.io/gorm"
	"gorm.io/gorm/clause" // новый код chat
	"log"
	"net/http"
	"project/internal/access"
	"project/internal/database"
	"project/internal/models"
	"time"
)

func GetAllAgreementHandler(w http.ResponseWriter, r *http.Request) {
	var agreements []models.Agreement

	if err := database.DB.Find(&agreements).Error; err != nil {
		http.Error(w, "Не удалось получить данные", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(agreements)
}

func GetDetailAgreementHandler(w http.ResponseWriter, r *http.Request) {
	var idAgreement = r.PathValue("id")
	var agreement models.Agreement
	if err := database.DB.Preload("Expenses.EmployeeCard").Preload("Order.ManagerCard.Suplers").
		Preload("Order.Materials", func(tx *gorm.DB) *gorm.DB {
			return tx.Select("order_id", "received", "delivery_date")
		}).Preload("Tool").Preload("Estimate").First(&agreement, idAgreement).Error; err != nil {
		http.Error(w, "ошибка в получении договора", http.StatusBadRequest)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(agreement)
}

// новый код chat: пустая дата разрешена, заполненная должна быть календарной.
func validContractDate(w http.ResponseWriter, value string) bool {
	if value != "" {
		if _, err := time.Parse("2006-01-02", value); err != nil {
			http.Error(w, "Проверьте дату заключения договора", http.StatusBadRequest)
			return false
		}
	}
	return true
}

func CreateAgreementHandler(w http.ResponseWriter, r *http.Request) {
	var agreement models.Agreement

	if err := json.NewDecoder(r.Body).Decode(&agreement); err != nil {
		msg := "[Error] Ошибка чтения данных"
		log.Println(msg)
		http.Error(w, msg, http.StatusBadRequest)
		return
	}

	if !validContractDate(w, agreement.ContractDate) {
		return
	} // новый код chat
	// новый код chat: договор создаётся без присланных вложенных записей.
	agreement.ID = 0
	if !access.ValidDisabledGroups(agreement.DisabledGroups) {
		http.Error(w, "Некорректные разделы договора", 400)
		return
	} // новый код chat
	if err := database.ForRequest(r).Omit(clause.Associations).Create(&agreement).Error; err != nil {
		if officeConflict(w, err) {
			return
		} // новый код chat: BRM-2
		msg := "[Error] Ошибка при создании договора"
		log.Println(msg)
		http.Error(w, msg, http.StatusBadRequest)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(models.Response{Message: "Договор успешно создан!"})
}

func UpdateAgreementHandler(w http.ResponseWriter, r *http.Request) {
	// новый код chat: отсутствие поля в старой или параллельно открытой форме сохраняет назначение офиса.
	var input struct {
		models.Agreement
		Office         *bool `json:"is_office"`
		DisabledGroups *uint `json:"disabled_groups"` // новый код chat: старые клиенты сохраняют выбор
	}

	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		msg := "[Error] Ошибка чтения данных"
		log.Println(msg)
		http.Error(w, msg, http.StatusBadRequest)
		return
	}

	agreement := input.Agreement
	if !validContractDate(w, agreement.ContractDate) {
		return
	} // новый код chat
	fields := []string{"Name", "ShortName", "Number", "Customer", "Address", "Price", "DateEnd", "ContractDate", "Status"}
	if input.Office != nil {
		agreement.IsOffice = *input.Office
		fields = append(fields, "IsOffice")
	}
	if input.DisabledGroups != nil {
		if !access.ValidDisabledGroups(*input.DisabledGroups) {
			http.Error(w, "Некорректные разделы договора", 400)
			return
		}
		agreement.DisabledGroups = *input.DisabledGroups
		fields = append(fields, "DisabledGroups")
	}
	if err := database.ForRequest(r).Model(&models.Agreement{}).Where("id = ?", agreement.ID).Select(fields).Updates(agreement).Error; err != nil {
		if officeConflict(w, err) {
			return
		} // новый код chat: BRM-2
		msg := "[Error] Ошибка при обновлении данных договора"
		log.Println(msg)
		http.Error(w, msg, http.StatusBadRequest)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(models.Response{Message: "Договор успешно создан!"})
}

func DeleteAgreementHandler(w http.ResponseWriter, r *http.Request) {
	var idAgreement = r.PathValue("id")

	if err := database.ForRequest(r).Delete(&models.Agreement{}, idAgreement).Error; err != nil {
		http.Error(w, "Не удалось удалить договор!", http.StatusBadRequest)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(models.Response{Message: "Успешно удален договор!"})
}
