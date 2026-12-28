package models

import (
	"strings"

	"gorm.io/gorm"
)

type PpeSize struct {
	ID   uint   `gorm:"primaryKey"`
	Name string `json:"name"`
	Key  string `json:"-" gorm:"uniqueIndex"`
}

func FindOrCreatePpeSize(tx *gorm.DB, name string) (PpeSize, error) {
	var size PpeSize
	err := tx.Where(PpeSize{Key: strings.ToLower(name)}).Attrs(PpeSize{Name: name}).FirstOrCreate(&size).Error
	return size, err
}

func InitPpeSizes(db *gorm.DB) error {
	if err := db.AutoMigrate(&PpeSize{}); err != nil {
		return err
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var names []string
		if err := tx.Model(&Ppe{}).Where("size_id IS NULL AND size <> ''").Distinct().Pluck("size", &names).Error; err != nil {
			return err
		}
		for _, name := range names {
			clean := strings.Join(strings.Fields(name), " ")
			if clean == "" {
				continue
			}
			size, err := FindOrCreatePpeSize(tx, clean)
			if err != nil {
				return err
			}
			if err := tx.Model(&Ppe{}).Where("size_id IS NULL AND size = ?", name).Updates(map[string]any{"size_id": size.ID, "size": size.Name}).Error; err != nil {
				return err
			}
		}
		return nil
	})
}
