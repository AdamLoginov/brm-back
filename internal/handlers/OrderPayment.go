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

var errSplitAmount = errors.New("Для распределения оплаты укажите цены товаров. Пропуски допустимы только в одной категории")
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
	case errors.Is(err, errSplitAmount), errors.Is(err, errPaymentAmount), errors.Is(err, errPaymentChanged), errors.Is(err, errPaymentEmployee):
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
		update := tx.Model(&order).Where("is_paid = ? AND updated_at = ?", false, order.UpdatedAt).Updates(map[string]any{"is_paid": true, "status": false, "cancelled": false})
		if update.Error != nil {
			return update.Error
		}
		if update.RowsAffected != 1 {
			return errPaymentChanged
		}
		date := time.Now().Format("2006-01-02")
		name := fmt.Sprintf("Заказ № %d от %s", order.ID, order.CreatedAt.Local().Format("02.01.2006"))
		return syncOrderExpenses(tx, order, input.Cents, user.EmployeeCardID, date, name, nil)
	})
	return order.UpdatedAt, err
}

func redistributePaidOrder(tx *gorm.DB, order models.Order) error {
	var rows []models.Expenses
	if err := tx.Where("order_id = ? AND agreement_id = ?", order.ID, order.AgreementID).Order("id").Find(&rows).Error; err != nil {
		return err
	}
	if len(rows) == 0 {
		return errPaymentAmount
	}
	var total int64
	for _, row := range rows {
		cents, err := service.ExpenseKopecks(row.Price)
		if err != nil || cents <= 0 || cents > 1<<53-1-total {
			return errPaymentAmount
		}
		total += cents
	}
	var items []models.OrderMaterial
	if err := tx.Where("order_id = ?", order.ID).Find(&items).Error; err != nil {
		return err
	}
	order.Materials = items
	return syncOrderExpenses(tx, order, total, rows[0].EmployeeCardId, rows[0].ExpenseDate, rows[0].Name, rows)
}

func syncOrderExpenses(tx *gorm.DB, order models.Order, paid int64, employeeID uint, date, name string, existing []models.Expenses) error {
	parts := make(map[uint]int64)
	missing := make(map[uint]bool)
	var known int64
	complete := len(order.Materials) > 0
	for _, item := range order.Materials {
		if item.PriceOrder <= 0 || item.Quanity <= 0 {
			missing[item.ExpenseCategoryID] = true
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
		parts[item.ExpenseCategoryID] += int64(line)
	}
	price := float64(paid) / 100
	if cents, err := service.ExpenseKopecks(price); err != nil || cents != paid || paid <= 0 || paid < known || (complete && paid != known) {
		return errPaymentAmount
	}
	if paid > known {
		if len(missing) > 1 {
			return errSplitAmount
		}
		var target uint
		for key := range missing {
			target = key
		}
		parts[target] += paid - known
	}
	if amount := parts[0]; amount > 0 {
		category := models.ExpenseCategory{Name: "Заказ", NameKey: "заказ"}
		if err := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "name_key"}}, DoNothing: true}).Create(&category).Error; err != nil {
			return err
		}
		if err := tx.Where("name_key = ?", "заказ").First(&category).Error; err != nil {
			return err
		}
		delete(parts, 0)
		parts[category.ID] += amount
	}
	for _, row := range existing {
		amount := parts[row.OrderPart]
		if amount == 0 {
			if err := tx.Delete(&row).Error; err != nil {
				return err
			}
			continue
		}
		if err := tx.Model(&row).Updates(map[string]any{"price": float64(amount) / 100, "category_id": row.OrderPart}).Error; err != nil {
			return err
		}
		delete(parts, row.OrderPart)
	}
	for categoryID, amount := range parts {
		if amount == 0 {
			continue
		}
		if err := tx.First(&models.ExpenseCategory{}, categoryID).Error; err != nil {
			return errPaymentChanged
		}
		expense := models.Expenses{
			OrderID: &order.ID, OrderPart: categoryID, AgreementId: order.AgreementID,
			EmployeeCardId: employeeID, Account: "company", Price: float64(amount) / 100,
			CategoryID: &categoryID, ExpenseDate: date, Name: name,
		}
		if err := tx.Omit(clause.Associations).Create(&expense).Error; err != nil {
			return err
		}
	}
	return nil
}
