package handlers

import (
	"project/internal/models"

	"gorm.io/gorm"
)

type ppeGroupEdit struct {
	Free        int64   `json:"quantity"`
	Previous    int64   `json:"previous_free"`
	Category    string  `json:"category"`
	CategoryID  *uint   `json:"category_id"`
	SizeID      *uint   `json:"size_id"`
	AgreementID *uint   `json:"agreement_id"`
	Price       *string `json:"price"`
	Used        *bool   `json:"used"`
}

func (e ppeGroupEdit) apply(tx *gorm.DB, rows []models.Ppe, ids []uint, name string) error {
	var free, assigned int64
	for _, row := range rows {
		if row.EmployeeCardID == nil {
			free += row.Quantity
		} else {
			assigned += row.Quantity
		}
	}
	if free != e.Previous || e.Free < 0 || (e.Free == 0 && assigned == 0) || e.Free-free > 10000 {
		return errPpeInput
	}
	switch e.Category {
	case "", "summer", "winter", "demiseason":
	default:
		return errPpeInput
	}
	base := rows[0]
	if e.CategoryID != nil {
		if err := tx.First(&models.PpeCategory{}, *e.CategoryID).Error; err != nil {
			return err
		}
	}
	if e.SizeID != nil {
		var size models.PpeSize
		if err := tx.First(&size, *e.SizeID).Error; err != nil {
			return err
		}
		base.Size = size.Name
	} else if base.SizeID != nil {
		base.Size = ""
	}
	base.Name, base.Category, base.CategoryID, base.SizeID = name, e.Category, e.CategoryID, e.SizeID
	fields := map[string]any{"name": name, "category": e.Category, "category_id": e.CategoryID, "size_id": e.SizeID, "size": base.Size}
	if e.AgreementID != nil {
		if err := tx.First(&models.Agreement{}, *e.AgreementID).Error; err != nil {
			return err
		}
		base.AgreementID = *e.AgreementID
		fields["agreement_id"] = base.AgreementID
	}
	if e.Price != nil {
		price, err := ppePrice(*e.Price)
		if err != nil {
			return err
		}
		base.PriceKopecks = price
		fields["price_kopecks"] = price
	}
	if e.Used != nil {
		base.Used = *e.Used
		fields["used"] = base.Used
	}
	if err := tx.Model(&models.Ppe{}).Where("id IN ?", ids).Updates(fields).Error; err != nil {
		return err
	}
	if e.Free > free {
		if e.Price == nil || e.AgreementID == nil || e.Used == nil {
			return errPpeInput
		}
		// Новые единицы выдаются независимо друг от друга.
		base.Model, base.EmployeeCardID, base.IssueDate, base.Quantity = gorm.Model{}, nil, "", 1
		added := make([]models.Ppe, e.Free-free)
		for i := range added {
			added[i] = base
		}
		return tx.CreateInBatches(&added, 50).Error
	}
	var remove []uint
	for _, row := range rows {
		if free <= e.Free || row.EmployeeCardID != nil {
			continue
		}
		if row.Quantity > free-e.Free {
			if err := tx.Model(&row).Update("quantity", row.Quantity-(free-e.Free)).Error; err != nil {
				return err
			}
			break
		}
		remove = append(remove, row.ID)
		free -= row.Quantity
	}
	if len(remove) > 0 {
		return tx.Delete(&models.Ppe{}, remove).Error
	}
	return nil
}
