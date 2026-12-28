package handlers

import (
	"encoding/json"
	"errors"
	"fmt"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"math"
	"net/http"
	"project/internal/database"
	"project/internal/middleware"
	"project/internal/models"
	"project/internal/service"
	"strconv"
	"time"
)

type orderPayment struct {
	Cents     int64     `json:"cents"`
	UpdatedAt time.Time `json:"updated_at"`
}

var errPaymentAmount = errors.New("Проверьте сумму оплаты")
var errPaymentChanged = errors.New("Заказ изменён или нет счёта. Обновите список заказов")
var errPaymentEmployee = errors.New("К вашей учётной записи не привязана действующая карточка сотрудника")

func PayOrder(w http.ResponseWriter, r *http.Request) {
	var input orderPayment
	id, err := strconv.ParseUint(r.PathValue("id"), 10, 32)
	if err != nil || id == 0 || json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&input) != nil {
		http.Error(w, "Проверьте параметры оплаты", 400)
		return
	}
	updated, err := recordOrderPayment(database.ForRequest(r), uint(id), middleware.CurrentUserID(r), input)
	switch {
	case errors.Is(err, errPaymentAmount), errors.Is(err, errPaymentChanged), errors.Is(err, errPaymentEmployee):
		http.Error(w, err.Error(), 409)
	case err != nil:
		http.Error(w, "Не удалось записать расход и подтвердить оплату", 500)
	default:
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"UpdatedAt": updated})
	}
}

func recordOrderPayment(db *gorm.DB, id, userID uint, input orderPayment) (time.Time, error) {
	var order models.Order
	err := db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Preload("Materials").First(&order, id).Error; err != nil {
			return err
		}
		if order.IsPaid {
			return nil
		}
		if !input.UpdatedAt.Equal(order.UpdatedAt) {
			return errPaymentChanged
		}
		var user models.User
		if userID == 0 || tx.Select("id", "employee_card_id").First(&user, userID).Error != nil || user.EmployeeCardID == 0 {
			return errPaymentEmployee
		}
		var employee models.EmployeeCard
		if tx.Select("id").First(&employee, user.EmployeeCardID).Error != nil {
			return errPaymentEmployee
		}
		var known int64
		complete := len(order.Materials) > 0
		for _, item := range order.Materials {
			if item.PriceOrder <= 0 || item.Quanity <= 0 {
				complete = false
				continue
			}
			unit, err := service.ExpenseKopecks(item.PriceOrder)
			if err != nil {
				return errPaymentAmount
			}
			line := math.Round(float64(unit) * item.Quanity)
			if line > float64(1<<53-1-known) {
				return errPaymentAmount
			}
			known += int64(line)
		}
		price := float64(input.Cents) / 100
		if cents, err := service.ExpenseKopecks(price); err != nil || cents != input.Cents || input.Cents <= 0 || input.Cents < known || (complete && input.Cents != known) {
			return errPaymentAmount
		}
		update := tx.Model(&order).Where("is_paid = ? AND updated_at = ?", false, order.UpdatedAt).Updates(map[string]any{"is_paid": true, "status": false, "cancelled": false})
		if update.Error != nil {
			return update.Error
		}
		if update.RowsAffected != 1 {
			return errPaymentChanged
		}
		category := models.ExpenseCategory{Name: "Заказ", NameKey: "заказ"}
		if err := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "name_key"}}, DoNothing: true}).Create(&category).Error; err != nil {
			return err
		}
		if err := tx.Where("name_key = ?", "заказ").First(&category).Error; err != nil {
			return err
		}
		expense := models.Expenses{OrderID: &order.ID, AgreementId: order.AgreementID, EmployeeCardId: user.EmployeeCardID, Account: "company", Price: price, CategoryID: &category.ID, ExpenseDate: time.Now().Format("2006-01-02"), Name: fmt.Sprintf("Заказ № %d от %s", order.ID, order.CreatedAt.Local().Format("02.01.2006"))}
		return tx.Omit(clause.Associations).Create(&expense).Error
	})
	return order.UpdatedAt, err
}
