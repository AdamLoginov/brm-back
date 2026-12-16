package models

import (
	"strings"
	"time"

	"gorm.io/gorm"
)

// новый код chat: одинаковые названия внутри договора используют один справочник.
func LabelFor(tx *gorm.DB, agreement uint, name string, unit uint) (WorkLabel, error) {
	label := WorkLabel{AgreementID: agreement, Name: strings.Join(strings.Fields(name), " "), UnitID: unit}
	label.Key = strings.ToLower(label.Name)
	err := tx.Where("agreement_id = ? AND key = ? AND unit_id = ?", agreement, label.Key, unit).FirstOrCreate(&label).Error
	return label, err
}

// Таблица создаётся вместе с переносом. Повторный запуск не вернёт отвязанные записи.
func InitWorkLabels(db *gorm.DB) error {
	if db.Migrator().HasTable(&WorkLabel{}) {
		return nil
	}
	return db.Transaction(func(tx *gorm.DB) error {
		if err := tx.AutoMigrate(&WorkLabel{}); err != nil {
			return err
		}
		now := time.Now()
		var rows []struct {
			WorkOrderTask
			AgreementID uint
		}
		if err := tx.Raw(`SELECT t.*, b.agreement_id FROM work_order_tasks t
			JOIN work_order_shifts s ON s.id=t.shift_id JOIN work_order_days d ON d.id=s.day_id
			JOIN work_order_books b ON b.id=d.book_id WHERE NOT t.accounted AND b.year*100+b.month < ?
			ORDER BY t.id`, now.Year()*100+int(now.Month())).Scan(&rows).Error; err != nil {
			return err
		}
		for _, row := range rows {
			label, err := LabelFor(tx, row.AgreementID, row.Name, row.UnitID)
			if err != nil {
				return err
			}
			if err := tx.Model(&row.WorkOrderTask).Updates(map[string]any{
				"label_id": label.ID, "report_name": label.Name, "report_unit": label.UnitID,
			}).Error; err != nil {
				return err
			}
		}
		return nil
	})
}
