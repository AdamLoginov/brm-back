package handlers

import (
	"errors"
	"project/internal/models"

	"gorm.io/gorm"
)

var stockSections = map[string]string{
	"mtr": "Инструменты", "mtr-ppe": "СИЗ", "mtr-materials": "Материалы",
	"mtr-consumables": "Расходники", "mtr-machinery": "Спецтехника",
}

func resolveItemCategory(tx *gorm.DB, item *models.OrderMaterial) error {
	if item.ExpenseCategoryID == 0 {
		return nil // Позиции, созданные до привязки категорий расходов.
	}
	var category models.ExpenseCategory
	if err := tx.First(&category, item.ExpenseCategoryID).Error; err != nil {
		return errors.New("Проверьте категорию расходов товара")
	}
	item.ExpenseCategoryName = category.Name
	switch len(category.MTRSections) {
	case 0:
		item.Category = "Без категории"
	case 1:
		item.Category = stockSections[category.MTRSections[0]]
	default:
		for _, key := range category.MTRSections {
			if stockSections[key] == item.Category {
				return nil
			}
		}
		return errors.New("Уточните раздел МТР в категории товара")
	}
	return nil
}
