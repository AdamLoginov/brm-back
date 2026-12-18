package service

import (
	"crypto/rand"
	"errors"
	"strings"

	"gorm.io/gorm"
	"project/internal/models"
)

// новый код chat: заменяем только копии для ведомостей, книгу сохраняем дословно.
func loadReportBook(tx *gorm.DB, agreement, id uint) (WorkBookDetail, error) {
	book, err := LoadWorkBook(tx, agreement, id)
	if err == nil {
		projectReportTasks(tx, &book)
	}
	return book, err
}

// При совпадении единиц автоматический объём всегда берётся из книги.
// До появления признака ручного ввода ненулевые значения задавались вручную.
func refreshReportVolume(task *models.WorkOrderTask) {
	if task.LabelID == 0 || task.ReportVolumeManual || (task.ReportVolume != nil && *task.ReportVolume != 0) {
		return
	}
	task.ReportVolume = nil
	if task.UnitID != task.ReportUnit {
		task.ReportVolume = new(int64)
	}
}

func projectReportTasks(tx *gorm.DB, book *WorkBookDetail) {
	if !tx.Migrator().HasTable(&models.WorkLabel{}) {
		return
	}
	for i := range book.Shifts {
		shift := &book.Shifts[i]
		var tasks []WorkTaskDetail
		for _, t := range shift.Tasks {
			if t.Accounted || t.LabelID == 0 {
				continue
			}
			t.Name, t.UnitID = t.ReportName, t.ReportUnit
			if t.ReportVolume != nil {
				t.QuantityThousandths = t.ReportVolume
				t.QuantityHundredths = *t.ReportVolume / 10
			}
			tasks = append(tasks, t)
		}
		shift.Tasks = tasks
	}
}

type LabelEdit struct {
	TargetTaskID uint
	TargetGroup string
	ID, UnitID, BookID uint
	Name string
	Tasks []uint
	Volume *int64
	Detach, Propagate bool
}

// новый код chat: суммы по местам применения для взвешенного среднего.
type LabelPlace struct {
	SourceNames []string `gorm:"serializer:json" json:",omitempty"`
	Year, Month, Entries, Excluded, KnownHours int
	LabelID, ShopID, BlockID, PositionID uint
	Shop, Block, Position string
	Hours, Volume int64
}

type LabelUsage struct {
	models.WorkLabel
	Positions string `gorm:"-"`
	Places []LabelPlace `gorm:"-"`
}

func WorkLabels(db *gorm.DB, agreement uint) ([]LabelUsage, error) {
	rows := []LabelUsage{}
	if err := db.Model(&models.WorkLabel{}).Where("agreement_id = ?", agreement).Order("name").Find(&rows).Error; err != nil {
		return nil, err
	}
	var places []LabelPlace
	err := db.Raw(`WITH usage AS (
		SELECT t.label_id, s.workshop_id shop_id, w.name shop,
			coalesce(p.block_id,t.block_id) block_id, b.name block,
			t.position_id, p.number || ' · ' || p.name position,
			k.year, k.month, t.accounted, t.name source_name,
			CASE WHEN NOT t.accounted AND NOT t.hours_not_specified THEN t.hours_hundredths END hours,
			CASE WHEN NOT t.accounted AND t.report_unit=l.unit_id THEN
				CASE WHEN t.report_volume_manual OR t.report_volume<>0 THEN t.report_volume
				     WHEN t.unit_id=t.report_unit THEN coalesce(t.quantity_thousandths,t.quantity_hundredths*10)
				     ELSE 0 END
			END volume
		FROM work_order_tasks t JOIN work_labels l ON l.id=t.label_id
		JOIN work_order_shifts s ON s.id=t.shift_id
		JOIN work_order_days d ON d.id=s.day_id
		JOIN work_order_books k ON k.id=d.book_id AND k.agreement_id=l.agreement_id
		JOIN agreement_workshops w ON w.id=s.workshop_id
		LEFT JOIN agreement_work_positions p ON p.id=t.position_id
		LEFT JOIN agreement_work_blocks b ON b.id=coalesce(p.block_id,t.block_id)
		WHERE l.agreement_id=? AND s.agreement_id=?)
		SELECT label_id,shop_id,shop,block_id,block,position_id,position,year,month,
			-- Исходные названия остаются привязаны к месту и месяцу книги.
			json_group_array(DISTINCT source_name) source_names,
			-- Каждая строка книги считается один раз, включая неучтённые работы.
			count(*) entries, sum(CASE WHEN accounted THEN 1 ELSE 0 END) excluded,
			count(hours) known_hours, coalesce(sum(hours),0) hours, coalesce(sum(volume),0) volume
		FROM usage GROUP BY label_id,shop_id,block_id,position_id,year,month
		ORDER BY shop,block,position,label_id,shop_id,block_id,position_id,year DESC,month DESC`, agreement, agreement).Scan(&places).Error
	if err != nil {
		return nil, err
	}
	index := make(map[uint]*LabelUsage)
	for i := range rows {
		index[rows[i].ID] = &rows[i]
	}
	for _, place := range places {
		row := index[place.LabelID]
		if row == nil {
			continue
		}
		// В списке мест одна позиция встречается один раз за все месяцы.
		prev := row.Places
		row.Places = append(row.Places, place)
		if len(prev) > 0 {
			last := prev[len(prev)-1]
			if last.ShopID == place.ShopID && last.BlockID == place.BlockID && last.PositionID == place.PositionID {
				continue
			}
		}
		name := place.Position
		if name == "" {
			name = place.Block
		}
		if name == "" {
			name = place.Shop
		}
		if row.Positions != "" {
			row.Positions += ", "
		}
		row.Positions += name
	}
	return rows, nil
}

func SaveWorkLabel(db *gorm.DB, agreement uint, in LabelEdit) error {
	return db.Transaction(func(tx *gorm.DB) error {
		name := strings.Join(strings.Fields(in.Name), " ")
		if in.TargetTaskID != 0 && (in.Detach || in.ID != 0 || len(in.Tasks) == 0) {
			return errors.New("Выберите работу и записи книги")
		}
		if !in.Detach && in.TargetTaskID == 0 && (name == "" || len(name) > 2000) {
			return errors.New("Укажите общее наименование")
		}
		if in.UnitID != 0 {
			if err := tx.First(&models.MeasurementUnit{}, in.UnitID).Error; err != nil {
				return err
			}
		}
		var label models.WorkLabel
		if in.ID != 0 {
			if len(in.Tasks) != 0 {
				return errors.New("Создайте отдельную работу из выбранных записей")
			}
			if err := tx.Where("agreement_id = ?", agreement).First(&label, in.ID).Error; err != nil {
				return err
			}
			if len(in.Tasks) == 0 {
				if in.Propagate {
					if label.UnitID != in.UnitID {
						return errors.New("Для смены единицы в существующих группах задайте объём в разделе «Работы»")
					}
					if err := tx.Model(&models.WorkOrderTask{}).Where("label_id = ?", label.ID).Update("report_name", name).Error; err != nil {
						return err
					}
				}
				return tx.Model(&label).Updates(map[string]any{"name": name, "key": strings.ToLower(name), "unit_id": in.UnitID}).Error
			}
		} else if !in.Detach && in.TargetTaskID == 0 {
			var err error
			label, err = models.LabelFor(tx, agreement, name, in.UnitID)
			if err != nil {
				return err
			}
		}
		if len(in.Tasks) == 0 {
			return nil
		}
		var tasks []struct {
			models.WorkOrderTask
			WorkshopID uint
		}
		if err := tx.Raw(`SELECT t.*, s.workshop_id FROM work_order_tasks t
			JOIN work_order_shifts s ON s.id=t.shift_id JOIN work_order_days d ON d.id=s.day_id
			JOIN work_order_books b ON b.id=d.book_id WHERE b.agreement_id=? AND b.id=? AND t.id IN ?
			ORDER BY d.date,s.number,t.id`, agreement, in.BookID, in.Tasks).Scan(&tasks).Error; err != nil {
			return err
		}
		if len(tasks) != len(in.Tasks) {
			return errors.New("Состав работ изменился, обновите страницу")
		}
		// Одно создание — одна группа, даже при совпадении названия и единицы.
		group := ""
		if in.TargetTaskID != 0 {
			// Берём снимок выбранной работы, в том числе у старых групп без идентификатора.
			var target models.WorkOrderTask
			first := tasks[0]
			err := tx.Table("work_order_tasks AS t").Select("t.*").
				Joins("JOIN work_order_shifts s ON s.id=t.shift_id JOIN work_order_days d ON d.id=s.day_id").
				Where("s.agreement_id=? AND d.book_id=? AND s.workshop_id=?", agreement, in.BookID, first.WorkshopID).
				Where("t.id=? AND t.position_id=? AND t.block_id=?", in.TargetTaskID, first.PositionID, first.BlockID).
				Where("t.label_id<>0 AND NOT t.accounted AND coalesce(t.report_group,'')=?", in.TargetGroup).
				Take(&target).Error
			if err != nil {
				return errors.New("Выбранная работа недоступна или изменилась. Обновите страницу")
			}
			label.ID, label.Name, label.UnitID = target.LabelID, target.ReportName, target.ReportUnit
			group = target.ReportGroup
		} else if !in.Detach {
			group = rand.Text()
		}
		n := int64(len(tasks))
		for i, t := range tasks {
			first := tasks[0]
			if t.WorkshopID != first.WorkshopID || t.PositionID != first.PositionID || t.BlockID != first.BlockID {
				return errors.New("Выберите записи одной позиции или блока")
			}
			if !in.Detach && (t.Accounted || t.LabelID != 0) {
				return errors.New("Работа уже распределена или не учтена")
			}
			var volume *int64
			if !in.Detach && in.Volume != nil {
				if *in.Volume < 0 {
					return errors.New("Проверьте объём")
				}
				// Распределяем ручной итог по строкам для выборки части месяца.
				part := *in.Volume / n
				if int64(i) < *in.Volume % n {
					part++
				}
				volume = &part
			} else if !in.Detach && t.UnitID != label.UnitID {
				// Без ручного пересчёта не складываем разные единицы. В книге объём сохраняется.
				volume = new(int64)
			}
			if err := tx.Model(&t.WorkOrderTask).Updates(map[string]any{"label_id": label.ID, "report_group": group,
				"report_name": label.Name, "report_unit": label.UnitID, "report_volume": volume,
				"report_volume_manual": !in.Detach && in.Volume != nil}).Error; err != nil {
				return err
			}
		}
		return nil
	})
}
