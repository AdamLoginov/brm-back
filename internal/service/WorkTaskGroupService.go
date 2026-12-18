// --------- новый код chat: групповая правка исходных работ ведомости
package service

import (
	"errors"
	"gorm.io/gorm"
	"project/internal/models"
	"strings"
)

type WorkTaskGroupRow struct {
	ID       uint   `json:"id"`
	ShiftID  uint   `json:"shift_id"`
	Version  int64  `json:"version"`
	Quantity *int64 `json:"quantity_thousandths"` // новый код chat: результат распределения
	Hours    *int64 `json:"hours_hundredths"`
	Material *int64 `json:"material_quantity"` // новый код chat: целевой расход на работу
}
type WorkTaskGroupInput struct {
	// Редактор общей работы меняет только снимок для ведомости.
	Report *WorkGroupReport `json:"report"`
	LabelID uint `json:"label_id"`
	Rows   []WorkTaskGroupRow `json:"rows"`
	Name   *string            `json:"name"`
	UnitID *uint              `json:"unit_id"`
	// новый код chat: обе привязки меняются вместе, ноль снимает привязку.
	Location   *WorkTaskGroupLocation `json:"location"`
	MaterialID uint                   `json:"material_id"`
	Accounted  *bool                  `json:"accounted"`
}
type WorkGroupReport struct {
	Group     string `json:"group"`
	Volume    *int64 `json:"volume"`
	Automatic bool   `json:"automatic"`
}

type WorkTaskGroupLocation struct {
	BlockID    uint `json:"block_id"`
	PositionID uint `json:"position_id"`
}

func UpdateWorkTaskGroup(db *gorm.DB, agreement, book uint, input WorkTaskGroupInput) error {
	updates := map[string]any{}
	if report := input.Report; report != nil {
		if input.LabelID == 0 || input.Name == nil || input.UnitID == nil {
			return errors.New("Укажите общую работу и единицу измерения")
		}
		if report.Volume != nil && (*report.Volume < 0 || *report.Volume >= 1e12 || report.Automatic) {
			return errors.New("Проверьте объём общей работы")
		}
	}
	if input.Accounted != nil {
		updates["accounted"] = *input.Accounted
	}
	if input.Name != nil {
		name := strings.TrimSpace(*input.Name)
		if name == "" || len(name) > 2000 {
			return errors.New("Укажите наименование работы (до 2000 байт)")
		}
		updates["name"] = name
	}
	if input.UnitID != nil {
		updates["unit_id"] = *input.UnitID
	}
	if len(input.Rows) == 0 {
		return errors.New("Выберите работы и укажите изменения")
	}
	return WorkTransaction(db, agreement, func(tx *gorm.DB) error {
		// новый код chat: целевой блок должен принадлежать цеху каждой выбранной смены.
		var targetBlock models.AgreementWorkBlock
		var material models.WarehouseMaterial
		if input.MaterialID != 0 {
			if err := tx.Where("agreement_id = ?", agreement).First(&material, input.MaterialID).Error; err != nil {
				return err
			}
		}
		if location := input.Location; location != nil {
			blockID := location.BlockID
			if location.PositionID != 0 {
				var position models.AgreementWorkPosition
				if err := tx.Where("agreement_id = ?", agreement).First(&position, location.PositionID).Error; err != nil {
					return err
				}
				if blockID != 0 && blockID != position.BlockID {
					return errors.New("Позиция не принадлежит выбранному блоку")
				}
				blockID = position.BlockID
			}
			if blockID != 0 {
				if err := tx.Where("agreement_id = ?", agreement).First(&targetBlock, blockID).Error; err != nil {
					return err
				}
			}
			updates["block_id"], updates["position_id"] = blockID, location.PositionID
		}
		if input.UnitID != nil && *input.UnitID != 0 {
			if err := tx.First(&models.MeasurementUnit{}, *input.UnitID).Error; err != nil {
				return err
			}
		}
		versions := map[uint]int64{}
		// В объединённой работе меняем общее название без перезаписи текста смены.
		if input.LabelID != 0 && (input.Name != nil || input.UnitID != nil) {
			if input.Name == nil || input.UnitID == nil {
				return errors.New("Передайте наименование и единицу общей работы")
			}
			label, err := models.LabelFor(tx, agreement, *input.Name, *input.UnitID)
			if err != nil {
				return err
			}
			delete(updates, "name")
			delete(updates, "unit_id")
			updates["label_id"], updates["report_name"], updates["report_unit"] = label.ID, label.Name, label.UnitID
		}
		seen := map[uint]bool{}
		hasChanges := false
		for i, row := range input.Rows {
			if row.ID == 0 || seen[row.ID] {
				return errors.New("Некорректный список работ")
			}
			seen[row.ID] = true
			var source models.WorkOrderTask
			if input.LabelID != 0 {
				if err := tx.Where("id = ? AND shift_id = ? AND label_id = ? AND NOT accounted", row.ID, row.ShiftID, input.LabelID).First(&source).Error; err != nil {
					return errors.New("Состав группы изменился. Обновите страницу")
				}
			}
			if v, ok := versions[row.ShiftID]; ok {
				if v != row.Version {
					return errors.New("Несовпадение версий смены")
				}
			} else {
				days := tx.Model(&models.WorkOrderDay{}).Select("id").Where("book_id = ?", book)
				query := tx.Model(&models.WorkOrderShift{}).Where("id = ? AND agreement_id = ? AND day_id IN (?) AND version = ?", row.ShiftID, agreement, days, row.Version)
				if targetBlock.ID != 0 {
					query = query.Where("workshop_id = ?", targetBlock.WorkshopID)
				}
				if material.ID != 0 {
					query = query.Where("workshop_id = ?", material.WorkshopID)
				}
				result := query.Update("version", gorm.Expr("version + 1"))
				if result.Error != nil {
					return result.Error
				}
				if result.RowsAffected != 1 {
					return errors.New("Смена изменилась. Обновите ведомость и повторите")
				}
				versions[row.ShiftID] = row.Version
			}
			// новый код chat: сохраняем показанные в предпросмотре значения каждой работы.
			fields := make(map[string]any, len(updates)+4)
			for key, value := range updates {
				fields[key] = value
			}
			if report := input.Report; report != nil {
				if source.ReportGroup != report.Group || row.Quantity != nil {
					return errors.New("Состав группы изменился. Обновите страницу")
				}
				// При простом переименовании сохраняем прежние объёмы каждой даты.
				if report.Volume != nil {
					n := int64(len(input.Rows))
					part := *report.Volume / n
					if int64(i) < *report.Volume%n {
						part++
					}
					fields["report_volume"] = part
					fields["report_volume_manual"] = true
				} else if report.Automatic || source.ReportUnit != *input.UnitID {
					fields["report_volume_manual"] = false
					fields["report_volume"] = nil
					if source.UnitID != *input.UnitID {
						fields["report_volume"] = 0
					}
				}
			}
			if row.Quantity != nil {
				if *row.Quantity < 0 || *row.Quantity >= 1e12 {
					return errors.New("Недопустимый объём")
				}
				// Распределение записывает доли в книгу. Другие единицы не пересчитываем без коэффициента.
				if input.LabelID != 0 && source.UnitID != 0 && source.UnitID != source.ReportUnit {
					fields["report_volume"] = *row.Quantity
					fields["report_volume_manual"] = true
				} else {
					if input.LabelID != 0 {
						fields["report_volume"], fields["report_volume_manual"] = nil, false
						if source.UnitID == 0 {
							fields["unit_id"] = source.ReportUnit
						}
					}
					fields["quantity_thousandths"], fields["quantity_hundredths"] = *row.Quantity, *row.Quantity/10
				}
			}
			if row.Hours != nil {
				if *row.Hours%50 != 0 { // новый код chat: шаг группового распределения — полчаса
					return errors.New("Введите часы с шагом 0,5")
				}
				if *row.Hours < 0 || *row.Hours >= 1e11 {
					return errors.New("Недопустимые часы")
				}
				fields["hours_hundredths"], fields["hours_not_specified"] = *row.Hours, false
			}
			if row.Material != nil {
				if material.ID == 0 || *row.Material < 0 || *row.Material >= 1e12 {
					return errors.New("Недопустимый расход материала")
				}
				if err := tx.Select("id").Where("shift_id = ?", row.ShiftID).First(&models.WorkOrderTask{}, row.ID).Error; err != nil {
					return err
				}
				if err := tx.Where("task_id = ? AND material_id = ?", row.ID, material.ID).Delete(&models.WorkOrderMaterial{}).Error; err != nil {
					return err
				}
				if *row.Material > 0 {
					if err := tx.Create(&models.WorkOrderMaterial{TaskID: row.ID, MaterialID: material.ID, QuantityThousandths: *row.Material}).Error; err != nil {
						return err
					}
				}
				hasChanges = true
			}
			if len(fields) == 0 {
				if err := tx.Select("id").Where("shift_id = ?", row.ShiftID).First(&models.WorkOrderTask{}, row.ID).Error; err != nil {
					return err
				}
				continue
			}
			hasChanges = true
			result := tx.Model(&models.WorkOrderTask{}).Where("id = ? AND shift_id = ?", row.ID, row.ShiftID).Updates(fields)
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 1 {
				return errors.New("Работа больше не входит в смену. Обновите ведомость")
			}
		}
		if !hasChanges {
			return errors.New("Не указаны изменения работы")
		}
		if material.ID != 0 {
			balance, err := WarehouseBalance(tx, material.ID)
			if err != nil {
				return err
			}
			if balance < 0 {
				return errors.New("На складе недостаточно материала")
			}
		}
		return nil
	})
}

// --------- конец нового кода chat
