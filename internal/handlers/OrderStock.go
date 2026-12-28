package handlers

import (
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
		if item.Category == "" || item.Category == "Без категории" {
			continue
		}
		q := item.Quanity
		if q <= 0 || q != math.Trunc(q) || q > 9007199254740991 {
			return fmt.Errorf("%w «%s». Укажите целое количество в заказе", errStockReceipt, item.ItemName)
		}
		name, agreement := item.ItemName, order.AgreementID
		var err error
		switch item.Category {
		case "Расходники", "Материалы":
			row := models.Consumable{Name: name, AgreementID: &agreement, AddedDate: date, Quantity: int64(q)}
			if item.Category == "Материалы" {
				material := models.MtrMaterial(row)
				err = tx.Create(&material).Error
			} else {
				err = tx.Create(&row).Error
			}
		case "Инструменты":
			err = postUnits(tx, models.Tool{Name: name, AgreementID: agreement, Status: "new", UsageStatus: "storage"}, int64(q))
		case "СИЗ":
			price, priceErr := ppePrice(fmt.Sprintf("%.2f", item.PriceOrder))
			if priceErr != nil {
				return fmt.Errorf("%w «%s». Проверьте цену", errStockReceipt, name)
			}
			err = postUnits(tx, models.Ppe{Name: name, AgreementID: agreement, PriceKopecks: price}, int64(q))
		case "Спецтехника":
			err = postUnits(tx, models.Machinery{Name: name, AgreementID: &agreement, Condition: "good"}, int64(q))
		default:
			return fmt.Errorf("%w «%s». Проверьте категорию", errStockReceipt, name)
		}
		if err != nil {
			return err
		}
		if err := tx.Model(&item).Update("mtr_posted", true).Error; err != nil {
			return err
		}
	}
	return nil
}

func postUnits[T any](tx *gorm.DB, unit T, count int64) error {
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
		count -= int64(len(rows))
	}
	return nil
}
