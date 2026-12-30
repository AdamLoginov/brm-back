package handlers

import (
	"encoding/json"
	"net/http"
	"project/internal/database"
	"project/internal/models"
	"strconv"
	"strings"
	"time"
)

func EditOrder(w http.ResponseWriter, r *http.Request) {
	var request struct {
		models.Order
		Rows []struct {
			models.OrderMaterial
			Price *float64 `json:"price_order"`
		} `json:"materials"`
	}
	id, err := strconv.ParseUint(r.PathValue("id"), 10, 64)
	if err != nil || id == 0 || json.NewDecoder(r.Body).Decode(&request) != nil || len(request.Rows) == 0 {
		http.Error(w, "Проверьте данные заказа", 400)
		return
	}
	input := request.Order
	for _, row := range request.Rows {
		if row.Price != nil {
			row.PriceOrder = *row.Price
		}
		input.Materials = append(input.Materials, row.OrderMaterial)
	}
	tx := database.ForRequest(r).Begin()
	defer tx.Rollback()
	var old models.Order
	if tx.Preload("Materials").Preload("ManagerCard").First(&old, id).Error != nil || input.AgreementID != old.AgreementID {
		http.Error(w, "Заказ не найден", 404)
		return
	}
	if !input.UpdatedAt.IsZero() && !old.UpdatedAt.Equal(input.UpdatedAt) {
		http.Error(w, "Заказ изменён. Обновите список и повторите попытку.", 409)
		return
	}
	rows := input.Materials
	if input.Manual {
		var ok bool
		input, ok = prepareManualOrder(w, tx, input)
		if !ok {
			return
		}
	} else {
		if input.DeliveryDate != "" {
			if _, err := time.Parse("2006-01-02", input.DeliveryDate); err != nil {
				http.Error(w, "Проверьте дату доставки", 400)
				return
			}
		}
		for i, m := range rows {
			var material models.Materials
			if m.MaterialID == nil || *m.MaterialID == 0 || m.Quanity <= 0 || tx.Preload("Estimate").First(&material, *m.MaterialID).Error != nil || (material.EstimateID != 0 && material.Estimate.AgreementID != old.AgreementID) {
				http.Error(w, "Проверьте товары сметы", 400)
				return
			}
			input.Materials[i] = models.OrderMaterial{Model: m.Model, MaterialID: m.MaterialID, Quanity: m.Quanity, DeliveryDate: m.DeliveryDate}
		}
	}
	if err := resolveOrderSupplier(tx, &input); err != nil {
		http.Error(w, "Не удалось определить поставщика", 400)
		return
	}
	changes := map[string]any{"manual": input.Manual, "supplier_id": input.SupplierID, "supplier_name": input.SupplierName, "delivery_date": input.DeliveryDate, "recipient": strings.TrimSpace(input.Recipient), "comment": input.Comment, "message": input.Message}
	changes["marketplace_number"] = input.MarketplaceNumber
	if old.ManagerCardID != nil && (input.SupplierID == nil || old.ManagerCard.SupplierID != *input.SupplierID) {
		changes["manager_card_id"] = nil
	}
	if tx.Model(&old).Updates(changes).Error != nil {
		http.Error(w, "Не удалось обновить заказ", 500)
		return
	}
	categoryChanged := false
	remaining := map[uint]models.OrderMaterial{}
	for _, m := range old.Materials {
		remaining[m.ID] = m
	}
	for i, m := range input.Materials {
		item := models.OrderMaterial{OrderID: old.ID, ItemName: m.ItemName, Unit: m.Unit, Category: m.Category, ProductURL: m.ProductURL, Quanity: m.Quanity, MaterialID: m.MaterialID}
		item.ExpenseCategoryID, item.ExpenseCategoryName = m.ExpenseCategoryID, m.ExpenseCategoryName
		item.PriceOrder, item.DeliveryDate = m.PriceOrder, m.DeliveryDate
		if key := rows[i].ID; key != 0 {
			prev, ok := remaining[key]
			if !ok || old.Manual != input.Manual || (!input.Manual && (prev.MaterialID == nil || *prev.MaterialID != *item.MaterialID)) {
				http.Error(w, "Позиция не принадлежит заказу", 400)
				return
			}
			delete(remaining, key)
			if !input.Manual || request.Rows[i].Price == nil {
				item.PriceOrder = prev.PriceOrder
			}
			if prev.ReceivedQty > 0 && !prev.Received && (prev.Quanity != item.Quanity || prev.Unit != item.Unit || prev.ItemName != item.ItemName || prev.Category != item.Category || prev.ExpenseCategoryID != item.ExpenseCategoryID || old.SupplierID == nil || input.SupplierID == nil || *old.SupplierID != *input.SupplierID) {
				http.Error(w, "Перед изменением позиции отмените частичное получение", 409)
				return
			}
			if (prev.Received || prev.MtrPosted) && (prev.ExpenseCategoryID != item.ExpenseCategoryID || prev.Category != item.Category) {
				http.Error(w, "Перед сменой категории отмените получение этого товара", 409)
				return
			}
			categoryChanged = categoryChanged || prev.ExpenseCategoryID != item.ExpenseCategoryID
			err = tx.Model(&prev).Select("ItemName", "Unit", "Category", "ExpenseCategoryID", "ExpenseCategoryName", "ProductURL", "Quanity", "PriceOrder", "DeliveryDate").Updates(item).Error
		} else {
			err = tx.Omit("Order", "Materials").Create(&item).Error
		}
		if err != nil {
			http.Error(w, "Не удалось сохранить позицию", 500)
			return
		}
	}
	for _, m := range remaining {
		if m.ReceivedQty > 0 && !m.Received {
			http.Error(w, "Перед удалением позиции отмените частичное получение", 409)
			return
		}
		if tx.Delete(&m).Error != nil {
			http.Error(w, "Не удалось убрать позицию", 500)
			return
		}
	}
	if old.IsPaid && categoryChanged {
		if err := redistributePaidOrder(tx, old); err != nil {
			message := "Не удалось перераспределить расходы. Проверьте цены и сумму оплаты заказа."
			if err == errSplitAmount {
				message = err.Error()
			}
			http.Error(w, message, 409)
			return
		}
	}
	if tx.Commit().Error != nil {
		http.Error(w, "Не удалось сохранить заказ", 500)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
