package handlers

import (
	"encoding/json"
	"gorm.io/gorm"
	"net/http"
	"project/internal/database"
	"project/internal/models"
	"strconv"
	"time"
)

func ChangeOrderStatus(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Status    string    `json:"status"`
		UpdatedAt time.Time `json:"updated_at"`
	}
	remove := r.Method == http.MethodDelete
	id, err := strconv.ParseUint(r.PathValue("id"), 10, 32)
	if err != nil || id == 0 || json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&input) != nil || (!remove && input.Status != "missing" && input.Status != "waiting") {
		http.Error(w, "Проверьте параметры заказа", 400)
		return
	}
	err = database.ForRequest(r).Transaction(func(tx *gorm.DB) error {
		var order models.Order
		if err := tx.First(&order, id).Error; err != nil {
			return err
		}
		if !order.UpdatedAt.Equal(input.UpdatedAt) {
			return errPaymentChanged
		}
		if remove || order.IsPaid {
			if err := tx.Where("order_id = ? AND agreement_id = ?", order.ID, order.AgreementID).Delete(&models.Expenses{}).Error; err != nil {
				return err
			}
		}
		if remove {
			if err := tx.Where("order_id = ?", order.ID).Delete(&models.OrderMaterial{}).Error; err != nil {
				return err
			}
			return tx.Delete(&order).Error
		}
		return tx.Model(&order).Updates(map[string]any{"is_paid": false, "status": input.Status == "missing"}).Error
	})
	if err == errPaymentChanged {
		http.Error(w, "Заказ изменён. Обновите список заказов", 409)
		return
	}
	if err != nil {
		http.Error(w, "Не удалось изменить заказ", 500)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
