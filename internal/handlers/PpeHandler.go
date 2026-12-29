// --------- новый код chat: учёт СИЗ с точной денежной суммой и ответственным
package handlers

import (
	"encoding/json"
	"errors"
	"gorm.io/gorm"
	"io"
	"log"
	"net/http"
	"project/internal/database"
	"project/internal/models"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

var ppePricePattern = regexp.MustCompile(`^[0-9]+([.,][0-9]{1,2})?$`)
var errPpeInput = errors.New("Некорректные данные СИЗ")
var errPpeDismissed = errors.New("Уволенного сотрудника нельзя назначить ответственным")

func ppeID(value string) (uint, error) {
	id, err := strconv.ParseUint(value, 10, 32)
	if err != nil || id == 0 {
		return 0, errPpeInput
	}
	return uint(id), nil
}
func ppePrice(value string) (int64, error) {
	value = strings.TrimSpace(value)
	if !ppePricePattern.MatchString(value) {
		return 0, errPpeInput
	}
	parts := strings.Split(strings.ReplaceAll(value, ",", "."), ".")
	cents := "00"
	if len(parts) == 2 {
		cents = parts[1]
		if len(cents) == 1 {
			cents += "0"
		}
	}
	result, err := strconv.ParseInt(strings.TrimLeft(parts[0]+cents, "0"), 10, 64)
	if strings.Trim(parts[0]+cents, "0") == "" {
		return 0, nil
	}
	if err != nil || result > 9007199254740991 {
		return 0, errPpeInput
	}
	return result, nil
}
func ppeResponse(w http.ResponseWriter, result any, err error) {
	if err != nil {
		switch {
		case errors.Is(err, gorm.ErrRecordNotFound):
			http.Error(w, "СИЗ, договор или сотрудник не найдены", 404)
		case errors.Is(err, errPpeInput), errors.Is(err, errPpeDismissed):
			http.Error(w, err.Error(), 400)
		default:
			log.Println("[Ppe]", err)
			http.Error(w, "Не удалось обработать СИЗ", 500)
		}
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(result)
}
func ListPpe(w http.ResponseWriter, r *http.Request) {
	rows := []models.Ppe{}
	query := database.DB.Preload("EmployeeCard").Preload("PpeCategory")
	if r.PathValue("id") != "" {
		id, err := ppeID(r.PathValue("id"))
		if err != nil {
			ppeResponse(w, nil, err)
			return
		}
		query = query.Where("agreement_id = ?", id)
	}
	err := query.Order("name, id").Find(&rows).Error
	ppeResponse(w, rows, err)
}
func SavePpe(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Name           string `json:"name"`
		Size           string `json:"size"`
		SizeID         *uint  `json:"size_id"`
		CategoryID     *uint  `json:"category_id"`
		Used           *bool  `json:"used"`
		Quantity       *int64 `json:"quantity"`
		Category       string `json:"category"`
		Price          string `json:"price"`
		AgreementID    uint   `json:"agreement_id"`
		EmployeeCardID *uint  `json:"employee_card_id"`
		IssueDate      *string `json:"issue_date"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64*1024))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&input) != nil || decoder.Decode(&struct{}{}) != io.EOF {
		http.Error(w, "Некорректные данные СИЗ", 400)
		return
	}
	input.Name = strings.TrimSpace(input.Name)
	input.Size = strings.Join(strings.Fields(input.Size), " ")
	if input.Quantity != nil && (*input.Quantity < 1 || *input.Quantity > 9007199254740991) {
		http.Error(w, "Количество должно быть целым числом больше нуля", 400)
		return
	}
	price, err := ppePrice(input.Price)
	if err != nil {
		http.Error(w, "Цена должна быть неотрицательной суммой до копеек", 400)
		return
	}
	if input.Name == "" || utf8.RuneCountInString(input.Name) > 500 || utf8.RuneCountInString(input.Size) > 100 || input.AgreementID == 0 {
		http.Error(w, "Укажите наименование (до 500 символов), договор и размер не длиннее 100 символов", 400)
		return
	}
	switch input.Category {
	case "summer", "winter", "demiseason":
	default:
		http.Error(w, "Выберите сезон", 400)
		return
	}
	var id uint
	if r.PathValue("id") != "" {
		id, err = ppeID(r.PathValue("id"))
		if err != nil {
			ppeResponse(w, nil, err)
			return
		}
	}
	if input.EmployeeCardID != nil && *input.EmployeeCardID == 0 {
		input.EmployeeCardID = nil
	}
	employeeProfileMutex.Lock()
	defer employeeProfileMutex.Unlock()
	var row models.Ppe
	err = database.ForRequest(r).Transaction(func(tx *gorm.DB) error {
		if id != 0 {
			if err := tx.First(&row, id).Error; err != nil {
				return err
			}
		}
		if err := tx.First(&models.Agreement{}, input.AgreementID).Error; err != nil {
			return err
		}
		if input.EmployeeCardID != nil {
			var employee models.EmployeeCard
			if err := tx.First(&employee, *input.EmployeeCardID).Error; err != nil {
				return err
			}
			if employee.Status {
				return errPpeDismissed
			}
		}
		if input.CategoryID != nil {
			if err := tx.First(&models.PpeCategory{}, *input.CategoryID).Error; err != nil {
				return err
			}
		}
		row.CategoryID = input.CategoryID
		row.SizeID, row.Size = nil, ""
		if input.SizeID != nil || input.Size != "" {
			var size models.PpeSize
			var sizeErr error
			if input.SizeID != nil {
				sizeErr = tx.First(&size, *input.SizeID).Error
			} else {
				size, sizeErr = models.FindOrCreatePpeSize(tx, input.Size)
			}
			if sizeErr != nil {
				return sizeErr
			}
			row.SizeID, row.Size = &size.ID, size.Name
		}
		if input.Used != nil {
			row.Used = *input.Used
		}
		if input.Quantity != nil {
			row.Quantity = *input.Quantity
		}
		row.Name, row.Category = input.Name, input.Category
		if input.EmployeeCardID == nil {
			row.IssueDate = ""
		} else if input.IssueDate != nil && *input.IssueDate != "" {
			if _, err := time.Parse(time.DateOnly, *input.IssueDate); err != nil {
				return errPpeInput
			}
			row.IssueDate = *input.IssueDate
		} else if row.EmployeeCardID == nil || *row.EmployeeCardID != *input.EmployeeCardID {
			row.IssueDate = time.Now().Format(time.DateOnly)
		}
		row.PriceKopecks, row.AgreementID, row.EmployeeCardID = price, input.AgreementID, input.EmployeeCardID
		return tx.Omit("EmployeeCard").Save(&row).Error
	})
	ppeResponse(w, row, err)
}
func AssignPpe(w http.ResponseWriter, r *http.Request) {
	id, err := ppeID(r.PathValue("id"))
	var input struct {
		EmployeeID uint   `json:"employee_card_id"`
		IssueDate  string `json:"issue_date"`
	}
	if err != nil || json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&input) != nil || input.EmployeeID == 0 {
		ppeResponse(w, nil, errPpeInput)
		return
	}
	if input.IssueDate == "" {
		input.IssueDate = time.Now().Format(time.DateOnly)
	}
	if _, err := time.Parse(time.DateOnly, input.IssueDate); err != nil {
		http.Error(w, "Проверьте дату выдачи", 400)
		return
	}
	employeeProfileMutex.Lock()
	defer employeeProfileMutex.Unlock()
	conflict := errors.New("СИЗ уже закреплено или удалено. Обновите список")
	err = database.ForRequest(r).Transaction(func(tx *gorm.DB) error {
		var employee models.EmployeeCard
		if err := tx.First(&employee, input.EmployeeID).Error; err != nil {
			return err
		}
		if employee.Status {
			return errPpeDismissed
		}
		res := tx.Model(&models.Ppe{}).Where("id = ? AND employee_card_id IS NULL", id).Updates(map[string]any{"employee_card_id": employee.ID, "issue_date": input.IssueDate})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict
		}
		return nil
	})
	if errors.Is(err, conflict) {
		http.Error(w, err.Error(), 409)
		return
	}
	ppeResponse(w, map[string]bool{"assigned": err == nil}, err)
}

func DeletePpe(w http.ResponseWriter, r *http.Request) {
	id, err := ppeID(r.PathValue("id"))
	if err != nil {
		ppeResponse(w, nil, err)
		return
	}
	employeeProfileMutex.Lock()
	defer employeeProfileMutex.Unlock()
	result := database.ForRequest(r).Delete(&models.Ppe{}, id)
	err = result.Error
	if err == nil && result.RowsAffected == 0 {
		err = gorm.ErrRecordNotFound
	}
	ppeResponse(w, map[string]bool{"deleted": err == nil}, err)
}

// --------- конец нового кода chat
