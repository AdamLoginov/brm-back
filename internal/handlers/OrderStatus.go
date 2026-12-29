package handlers

import (
	"encoding/json"
	"errors"
	"gorm.io/gorm"
	"net/http"
	"project/internal/database"
	"project/internal/middleware"
	"project/internal/models"
	"slices"
	"strconv"
	"time"
)

var errPartialReceipt = errors.New("Для частичной приёмки укажите целое количество меньше остатка в оплаченном заказе маркетплейса")

func ChangeOrderStatus(w http.ResponseWriter, r *http.Request) {
	changeOrderStatus(w, r, middleware.CurrentUserID(r))
}

func changeOrderStatus(w http.ResponseWriter, r *http.Request, userID uint) {
	var input struct {
		Cents     int64     `json:"cents"`
		Status    string    `json:"status"`
		UpdatedAt time.Time `json:"updated_at"`
		Amounts   map[uint]float64 `json:"amounts"`
		ItemID    uint      `json:"item_id"`
		Quantity  float64   `json:"quantity"`
		KeepParts bool      `json:"keep_partial"`
		Received  []uint    `json:"received_ids"`
		RemoveMTR []uint    `json:"remove_mtr_ids"`
	}
	remove := r.Method == http.MethodDelete
	id, err := strconv.ParseUint(r.PathValue("id"), 10, 32)
	if err != nil || id == 0 || json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&input) != nil ||
		(!remove && input.Status != "batch" && input.Status != "partial" && input.Status != "missing" && input.Status != "waiting" && input.Status != "cancelled" && !(input.Status == "received" && input.Received != nil)) {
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
		if !remove && (input.Status == "partial" || input.Status == "batch") {
			if input.Status == "partial" {
				input.Amounts = map[uint]float64{input.ItemID: input.Quantity}
			}
			if !order.IsPaid || order.Cancelled || order.SupplierID == nil || len(input.Amounts) == 0 {
				return errPartialReceipt
			}
			var supplier models.Suplers
			if tx.Select("marketplace").First(&supplier, *order.SupplierID).Error != nil || !supplier.Marketplace {
				return errPartialReceipt
			}
			lock := tx.Model(&order).Where("updated_at = ?", order.UpdatedAt).Update("updated_at", time.Now())
			if lock.Error != nil {
				return lock.Error
			}
			if lock.RowsAffected != 1 {
				return errPaymentChanged
			}
			ids := make([]uint, 0, len(input.Amounts))
			for id, qty := range input.Amounts {
				if id == 0 || qty <= 0 {
					return errPartialReceipt
				}
				ids = append(ids, id)
			}
			return postOrderStock(tx, order, ids, input.Amounts)
		}
		var keep []uint
		var incoming []uint
		if !remove && input.Status == "received" {
			keep = input.Received
			if len(input.Amounts) > 0 {
				var supplier models.Suplers
				if order.SupplierID == nil || tx.Select("marketplace").First(&supplier, *order.SupplierID).Error != nil || !supplier.Marketplace {
					return errPartialReceipt
				}
				for id, qty := range input.Amounts {
					if id == 0 || qty <= 0 || slices.Contains(input.Received, id) {
						return errPartialReceipt
					}
					incoming = append(incoming, id)
				}
				keep = append(keep, incoming...)
			}
			if input.KeepParts {
				var parts []uint
				if err := tx.Model(&models.OrderMaterial{}).Where("order_id = ? AND received = ? AND received_qty > 0", order.ID, false).Pluck("id", &parts).Error; err != nil {
					return err
				}
				keep = append(keep, parts...)
			}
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
			if len(input.Received) > 0 || len(incoming) > 0 {
				if !order.IsPaid {
					payment := orderPayment{Cents: input.Cents, UpdatedAt: order.UpdatedAt}
					if _, err := recordOrderPayment(tx, order.ID, userID, payment); err != nil {
						return err
					}
				}
			}
			if len(incoming) > 0 {
				if err := postOrderStock(tx, order, incoming, input.Amounts); err != nil {
					return err
				}
			}
			if len(input.Received) > 0 {
				if err := postOrderStock(tx, order, input.Received, nil); err != nil {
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
			rest := tx.Model(&models.OrderMaterial{}).Where("order_id = ? AND (received = ? OR received_qty > 0)", order.ID, true)
			if len(keep) > 0 {
				rest = rest.Where("id NOT IN ?", keep)
			}
			return rest.Updates(map[string]any{"received": false, "received_qty": 0}).Error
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
		if err := tx.Model(&models.OrderMaterial{}).Where("order_id = ? AND (received = ? OR received_qty > 0)", order.ID, true).Updates(map[string]any{"received": false, "received_qty": 0}).Error; err != nil {
			return err
		}
		cancelled := input.Status == "cancelled"
		return tx.Model(&order).Updates(map[string]any{
			"cancelled": cancelled, "is_paid": false, "status": input.Status == "missing" || (cancelled && order.Status),
		}).Error
	})
	if errors.Is(err, errPartialReceipt) {
		http.Error(w, err.Error(), 422)
		return
	}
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
