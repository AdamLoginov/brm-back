package handlers

import (
	"encoding/json"
	"errors"
	"gorm.io/gorm"
	"net/http"
	"project/internal/database"
	"project/internal/middleware"
	"project/internal/models"
	"strconv"
	"time"
)

func ChangeOrderStatus(w http.ResponseWriter, r *http.Request) {
	changeOrderStatus(w, r, middleware.CurrentUserID(r))
}

func changeOrderStatus(w http.ResponseWriter, r *http.Request, userID uint) {
	var input struct {
		Cents     int64     `json:"cents"`
		Status    string    `json:"status"`
		UpdatedAt time.Time `json:"updated_at"`
		Received  []uint    `json:"received_ids"`
		RemoveMTR []uint    `json:"remove_mtr_ids"`
	}
	remove := r.Method == http.MethodDelete
	id, err := strconv.ParseUint(r.PathValue("id"), 10, 32)
	if err != nil || id == 0 || json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&input) != nil ||
		(!remove && input.Status != "missing" && input.Status != "waiting" && input.Status != "cancelled" && !(input.Status == "received" && input.Received != nil)) {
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
		var keep []uint
		if !remove && input.Status == "received" {
			keep = input.Received
		}
		if err := undoOrderStock(tx, order, keep, input.RemoveMTR); err != nil {
			return err
		}
		if !remove && input.Status == "received" {
			// Приёмка, оплата и приход МТР выполняются в одной транзакции.
			lock := tx.Model(&order).Where("updated_at = ?", order.UpdatedAt).Update("updated_at", time.Now())
			if lock.Error != nil {
				return lock.Error
			}
			if lock.RowsAffected != 1 {
				return errPaymentChanged
			}
			if len(input.Received) > 0 {
				if !order.IsPaid {
					payment := orderPayment{Cents: input.Cents, UpdatedAt: order.UpdatedAt}
					if _, err := recordOrderPayment(tx, order.ID, userID, payment); err != nil {
						return err
					}
				}
				if err := postOrderStock(tx, order, input.Received); err != nil {
					return err
				}
				result := tx.Model(&models.OrderMaterial{}).Where("order_id = ? AND id IN ?", order.ID, input.Received).Update("received", true)
				if result.Error != nil {
					return result.Error
				}
				if result.RowsAffected != int64(len(input.Received)) {
					return errPaymentChanged
				}
			}
			rest := tx.Model(&models.OrderMaterial{}).Where("order_id = ? AND received = ?", order.ID, true)
			if len(input.Received) > 0 {
				rest = rest.Where("id NOT IN ?", input.Received)
			}
			return rest.Update("received", false).Error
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
		if err := tx.Model(&models.OrderMaterial{}).Where("order_id = ? AND received = ?", order.ID, true).Update("received", false).Error; err != nil {
			return err
		}
		cancelled := input.Status == "cancelled"
		return tx.Model(&order).Updates(map[string]any{
			"cancelled": cancelled, "is_paid": false, "status": input.Status == "missing" || (cancelled && order.Status),
		}).Error
	})
	if errors.Is(err, errSplitAmount) || errors.Is(err, errStockReceipt) || errors.Is(err, errPaymentEmployee) || errors.Is(err, errPaymentAmount) || errors.Is(err, errStockUndo) || errors.Is(err, errConfirmStock) {
		http.Error(w, err.Error(), http.StatusUnprocessableEntity)
		return
	}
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
