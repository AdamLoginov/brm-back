package handlers

import (
	"encoding/json"
	"errors"
	"fmt"
	"project/internal/models"
	"slices"
	"strconv"
	"strings"

	"gorm.io/gorm"
)

type stockRefs struct {
	Category string
	IDs      []uint
}

var errStockUndo = errors.New("Не удалось однозначно определить записи МТР. Проверьте историю поступления")
var errConfirmStock = errors.New("Подтвердите удаление связанных записей МТР")

// Старые поступления не хранили ID. Используем только создание в журнале
// конкретного заказа, с уникальным названием позиции и точным числом карточек.
func legacyStockIDs(tx *gorm.DB, item models.OrderMaterial, label string) ([]uint, error) {
	var count int64
	if err := tx.Unscoped().Model(&models.OrderMaterial{}).Where("order_id = ? AND category = ? AND item_name = ?", item.OrderID, item.Category, item.ItemName).Count(&count).Error; err != nil {
		return nil, err
	}
	if count != 1 {
		return nil, errStockUndo
	}
	var objects []string
	err := tx.Table("activity_changes AS c").Joins("JOIN activity_logs AS l ON l.id = c.activity_log_id").
		Where("l.object = ? AND c.action = ?", fmt.Sprintf("Статус заказа № %d", item.OrderID), "create").
		Pluck("c.object", &objects).Error
	if err != nil {
		return nil, err
	}
	var ids []uint
	for _, obj := range objects {
		tail, ok := strings.CutPrefix(obj, label+" № ")
		id, name, found := strings.Cut(tail, " · ")
		if !ok || !found || name != item.ItemName {
			continue
		}
		n, err := strconv.ParseUint(id, 10, 32)
		if err != nil || n == 0 {
			return nil, errStockUndo
		}
		ids = append(ids, uint(n))
	}
	want := int(item.Quanity)
	if item.Category == "Материалы" || item.Category == "Расходники" {
		want = 1
	}
	if want < 1 || len(ids) != want {
		return nil, errStockUndo
	}
	return ids, nil
}

func undoOrderStock(tx *gorm.DB, order models.Order, keep, confirmed []uint) error {
	var items []models.OrderMaterial
	q := tx.Where("order_id = ? AND mtr_posted = ?", order.ID, true)
	if len(keep) > 0 {
		q = q.Where("id NOT IN ?", keep)
	}
	if err := q.Find(&items).Error; err != nil {
		return err
	}
	for _, item := range items {
		if !slices.Contains(confirmed, item.ID) {
			return errConfirmStock
		}
		refs := stockRefs{Category: item.Category}
		if item.StockRefs != "" && json.Unmarshal([]byte(item.StockRefs), &refs) != nil {
			return errStockUndo
		}
		var model any
		var label string
		switch refs.Category {
		case "Инструменты":
			model, label = &models.Tool{}, "Инструмент"
		case "СИЗ":
			model, label = &models.Ppe{}, "СИЗ"
		case "Спецтехника":
			model, label = &models.Machinery{}, "Спецтехника"
		case "Расходники":
			model, label = &models.Consumable{}, "Расходник"
		case "Материалы":
			model, label = &models.MtrMaterial{}, "Материал МТР"
		default:
			return errStockUndo
		}
		if item.StockRefs == "" {
			ids, err := legacyStockIDs(tx, item, label)
			if err != nil {
				return err
			}
			refs.IDs = ids
		}
		if len(refs.IDs) == 0 {
			return errStockUndo
		}
		for batch := range slices.Chunk(refs.IDs, 200) {
			var linked int64
			if err := tx.Unscoped().Model(model).Where("id IN ? AND agreement_id = ?", batch, order.AgreementID).Count(&linked).Error; err != nil {
				return err
			}
			if linked != int64(len(batch)) {
				return errStockUndo
			}
			if err := tx.Where("agreement_id = ? AND id IN ?", order.AgreementID, batch).Delete(model).Error; err != nil {
				return err
			}
		}
		if err := tx.Model(&item).Updates(map[string]any{"mtr_posted": false, "stock_refs": ""}).Error; err != nil {
			return err
		}
	}
	return nil
}
