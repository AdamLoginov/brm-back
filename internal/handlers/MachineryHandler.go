package handlers

import (
	"encoding/json"
	"errors"
	"net/http"
	"project/internal/access"
	"project/internal/database"
	"project/internal/models"
	"strings"
	"unicode/utf8"

	"gorm.io/gorm"
)

func Machinery(w http.ResponseWriter, r *http.Request) {
	db := database.DB.WithContext(r.Context())
	rights, restricted := access.From(r.Context())
	scope := func(q *gorm.DB) *gorm.DB {
		if restricted {
			return q.Where("(agreement_id IS NULL OR agreement_id IN ?)", rights.IDs("tools"))
		}
		return q
	}
	reply := func(value any, err error) {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			http.Error(w, "Техника или договор не найдены", 404)
		} else if err != nil {
			http.Error(w, "Не удалось обработать данные спецтехники", 500)
		} else {
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(value)
		}
	}
	if r.Method == http.MethodGet {
		rows := []models.Machinery{}
		query := scope(db)
		if raw := r.URL.Query().Get("agreement_id"); raw != "" {
			id, err := consumableID(raw)
			if err != nil {
				http.Error(w, "Некорректный договор", 400)
				return
			}
			query = query.Where("agreement_id = ?", id)
		}
		err := query.Order("name, number, id").Find(&rows).Error
		reply(rows, err)
		return
	}
	var id uint
	if r.Method != http.MethodPost {
		var err error
		id, err = consumableID(r.PathValue("id"))
		if err != nil {
			http.Error(w, "Некорректный номер записи", 400)
			return
		}
	}
	if r.Method == http.MethodDelete {
		res := scope(db).Delete(&models.Machinery{}, id)
		if res.Error == nil && res.RowsAffected == 0 {
			http.Error(w, "Техника не найдена", 404)
			return
		}
		reply(true, res.Error)
		return
	}
	var input struct {
		Name        string `json:"name"`
		Number      string `json:"number"`
		Condition   string `json:"condition"`
		AgreementID *uint  `json:"agreement_id"`
		Location    string `json:"location"`
		Comment     string `json:"comment"`
	}
	if !decodeConsumable(w, r, &input) {
		return
	}
	row := models.Machinery{Name: strings.TrimSpace(input.Name), Number: strings.TrimSpace(input.Number),
		Location: strings.TrimSpace(input.Location), Comment: strings.TrimSpace(input.Comment),
		AgreementID: input.AgreementID, Condition: input.Condition}
	if row.Name == "" || utf8.RuneCountInString(row.Name) > 255 || utf8.RuneCountInString(row.Number) > 100 ||
		utf8.RuneCountInString(row.Location) > 255 || utf8.RuneCountInString(row.Comment) > 2000 ||
		(row.Condition != "good" && row.Condition != "issues" && row.Condition != "broken") {
		http.Error(w, "Проверьте наименование, состояние и длину полей", 400)
		return
	}
	if row.AgreementID != nil && restricted && !rights.Allows(*row.AgreementID, "tools") {
		http.Error(w, "Нет доступа к договору", 403)
		return
	}
	err := db.Transaction(func(tx *gorm.DB) error {
		if row.AgreementID != nil {
			if err := tx.First(&models.Agreement{}, *row.AgreementID).Error; err != nil {
				return err
			}
		}
		if id == 0 {
			return tx.Create(&row).Error
		}
		res := scope(tx).Model(&models.Machinery{}).Where("id = ?", id).
			Select("Name", "Number", "Location", "Condition", "Comment", "AgreementID").Updates(&row)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return gorm.ErrRecordNotFound
		}
		return tx.First(&row, id).Error
	})
	reply(row, err)
}
