package handlers

import (
	"encoding/json"
	"gorm.io/gorm"
	"net/http"
	"net/url"
	"project/internal/models"
	"strings"
	"time"
)

func prepareManualOrder(w http.ResponseWriter, tx *gorm.DB, input models.Order) (models.Order, bool) {
	order := models.Order{Manual: true, AgreementID: input.AgreementID, DeliveryDate: input.DeliveryDate, Recipient: strings.TrimSpace(input.Recipient), Comment: strings.TrimSpace(input.Comment), SupplierID: input.SupplierID}
	if order.AgreementID == 0 || len(input.Materials) == 0 {
		http.Error(w, "Укажите договор и товары", 400)
		return order, false
	}
	order.MarketplaceNumber = input.MarketplaceNumber
	if order.DeliveryDate != "" {
		if _, err := time.Parse("2006-01-02", order.DeliveryDate); err != nil {
			http.Error(w, "Проверьте дату доставки", 400)
			return order, false
		}
	}
	order.SupplierName = input.SupplierName
	for _, m := range input.Materials {
		item := models.OrderMaterial{ItemName: strings.TrimSpace(m.ItemName), Unit: strings.TrimSpace(m.Unit), Category: m.Category, Quanity: m.Quanity, ProductURL: strings.TrimSpace(m.ProductURL)}
		if m.PriceOrder < 0 {
			http.Error(w, "Цена не может быть отрицательной", 400)
			return order, false
		}
		item.DeliveryDate = m.DeliveryDate
		item.PriceOrder = m.PriceOrder
		if item.ItemName == "" || item.Unit == "" || item.Quanity <= 0 {
			http.Error(w, "Проверьте наименование, количество и единицу измерения", 400)
			return order, false
		}
		item.ExpenseCategoryID = m.ExpenseCategoryID
		if err := resolveItemCategory(tx, &item); err != nil {
			http.Error(w, err.Error(), 400)
			return order, false
		}
		switch item.Category {
		case "Инструменты", "СИЗ", "Расходники", "Материалы", "Спецтехника", "Без категории":
		default:
			http.Error(w, "Выберите категорию МТР", 400)
			return order, false
		}
		if item.ProductURL != "" {
			u, err := url.Parse(item.ProductURL)
			if err != nil || u.Hostname() == "" || (u.Scheme != "https" && u.Scheme != "http") {
				http.Error(w, "Укажите ссылку HTTP или HTTPS", 400)
				return order, false
			}
		}
		order.Materials = append(order.Materials, item)
	}
	return order, true
}

func createManualOrder(w http.ResponseWriter, tx *gorm.DB, input models.Order) {
	order, ok := prepareManualOrder(w, tx, input)
	if !ok {
		return
	}
	if err := tx.Omit("Agreement", "ManagerCard", "Dialog", "Materials.Materials", "Materials.Order").Create(&order).Error; err != nil || tx.Commit().Error != nil {
		http.Error(w, "Не удалось сохранить заказ", 500)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(models.Response{Message: "Заказ успешно создан!"})
}
