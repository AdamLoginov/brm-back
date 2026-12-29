package handlers

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"project/internal/models"
	"time"

	"gorm.io/gorm"
)

var errStockReceipt = errors.New("Не удалось добавить товар в МТР")

// Вызывается после блокировки заказа, в одной транзакции с отметкой получения.
func postOrderStock(tx *gorm.DB, order models.Order, ids []uint) error {
	var items []models.OrderMaterial
	if err := tx.Where("order_id = ? AND id IN ? AND received = ? AND mtr_posted = ?", order.ID, ids, false, false).Find(&items).Error; err != nil {
		return err
	}
	date := time.Now().Format("2006-01-02")
	for _, item := range items {
		if err := resolveItemCategory(tx, &item); err != nil {
			return fmt.Errorf("%w «%s». %v", errStockReceipt, item.ItemName, err)
		}
		if item.Category == "" || item.Category == "Без категории" {
			continue
		}
		q := item.Quanity
		if q <= 0 || q != math.Trunc(q) || q > 9007199254740991 {
			return fmt.Errorf("%w «%s». Укажите целое количество в заказе", errStockReceipt, item.ItemName)
		}
		name, agreement := item.ItemName, order.AgreementID
		var err error
		refs := stockRefs{Category: item.Category}
		switch item.Category {
		case "Расходники", "Материалы":
			row := models.Consumable{Name: name, AgreementID: &agreement, AddedDate: date, Quantity: int64(q)}
			if item.Category == "Материалы" {
				material := models.MtrMaterial(row)
				err = tx.Create(&material).Error
				refs.IDs = []uint{material.ID}
			} else {
				err = tx.Create(&row).Error
				refs.IDs = []uint{row.ID}
			}
		case "Инструменты":
			err = postUnits(tx, models.Tool{Name: name, AgreementID: agreement, Status: "new", UsageStatus: "storage"}, int64(q), &refs)
		case "СИЗ":
			price, priceErr := ppePrice(fmt.Sprintf("%.2f", item.PriceOrder))
			if priceErr != nil {
				return fmt.Errorf("%w «%s». Проверьте цену", errStockReceipt, name)
			}
			err = postUnits(tx, models.Ppe{Name: name, AgreementID: agreement, PriceKopecks: price}, int64(q), &refs)
		case "Спецтехника":
			err = postUnits(tx, models.Machinery{Name: name, AgreementID: &agreement, Condition: "good"}, int64(q), &refs)
		default:
			return fmt.Errorf("%w «%s». Проверьте категорию", errStockReceipt, name)
		}
		if err != nil {
			return err
		}
		data, err := json.Marshal(refs)
		if err != nil {
			return err
		}
		if err := tx.Model(&item).Updates(map[string]any{"mtr_posted": true, "stock_refs": string(data)}).Error; err != nil {
			return err
		}
	}
	return nil
}

func postUnits[T interface{ StockID() uint }](tx *gorm.DB, unit T, count int64, refs *stockRefs) error {
	if count > 10000 {
		return fmt.Errorf("%w. За один раз можно создать до 10 000 карточек на позицию", errStockReceipt)
	}
	for count > 0 {
		rows := make([]T, min(count, 50))
		for i := range rows {
			rows[i] = unit
		}
		if err := tx.Create(&rows).Error; err != nil {
			return err
		}
		for _, row := range rows {
			refs.IDs = append(refs.IDs, row.StockID())
		}
		count -= int64(len(rows))
	}
	return nil
}
