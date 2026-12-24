// новый код chat: HTML-представление и XLSX фиксируются по одному листу в одной транзакции.
package service

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/xuri/excelize/v2"
	"gorm.io/gorm"
	"project/internal/models"
)

// новый код chat: прежние снимки без номера сохраняют свой заголовок.
func numberedStatementTitle(title string, number uint) string {
	if number == 0 {
		return title
	}
	return strings.Replace(title, " от ", fmt.Sprintf(" № %d от ", number), 1)
}

func statementSnapshot(db *gorm.DB, doc *models.WorkStatementDocument) (*excelize.File, string, string, error) {
	var position, block, shop uint
	switch doc.Kind {
	case "position":
		position = doc.SourceID
	case "block":
		block = doc.SourceID
	case "shop":
		shop = doc.SourceID
	default:
		return nil, "", "", errors.New("Неизвестный вид группы работ")
	}
	file, err := buildWorkOrderStatement(db, doc.AgreementID, doc.BookID, position, block, shop)
	if err != nil {
		return nil, "", "", err
	}
	sheetName := file.GetSheetName(0)
	if doc.Number != 0 {
		title, err := file.GetCellValue(sheetName, "A9")
		if err == nil {
			err = file.SetCellStr(sheetName, "A9", numberedStatementTitle(title, doc.Number))
		}
		if err != nil {
			file.Close()
			return nil, "", "", err
		}
	}
	rows, err := file.GetRows(sheetName)
	if err != nil {
		file.Close()
		return nil, "", "", err
	}
	data, err := json.Marshal(rows)
	if err != nil {
		file.Close()
		return nil, "", "", err
	}
	title := fmt.Sprintf("%s · %s", rows[8][0], rows[9][0])
	return file, string(data), title, nil
}

func SaveStatementDocument(db *gorm.DB, doc *models.WorkStatementDocument, refresh bool) error {
	return WorkTransaction(db, doc.AgreementID, func(tx *gorm.DB) error {
		query := tx.Omit("workbook").Where("agreement_id = ?", doc.AgreementID)
		if refresh {
			if err := query.First(doc, doc.ID).Error; err != nil {
				return err
			}
		} else {
			if doc.SourceID == 0 || doc.BookID == 0 {
				return errors.New("Выберите книгу и группу работ")
			}
			var existing models.WorkStatementDocument
			err := query.Where("book_id = ? AND kind = ? AND source_id = ?", doc.BookID, doc.Kind, doc.SourceID).First(&existing).Error
			if err == nil {
				*doc = existing
				return nil
			}
			if !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			}
			if doc.Number != 0 {
				if err := checkStatementNumber(tx, doc.AgreementID, 0, doc.Number); err != nil {
					return err
				}
			}
		}
		return writeStatementSnapshot(tx, doc, refresh)
	})
}

// новый код chat: проверка под блокировкой договора, общей для создания и перенумерации.
func checkStatementNumber(tx *gorm.DB, agreement, id, number uint) error {
	var other models.WorkStatementDocument
	res := tx.Select("id,title").Where("agreement_id = ? AND number = ? AND id <> ?", agreement, number, id).Limit(1).Find(&other)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected > 0 {
		return fmt.Errorf("Номер %d уже занят: %s", number, other.Title)
	}
	return nil
}

func RenumberStatement(db *gorm.DB, agreement, id, number uint) error {
	if number == 0 {
		return errors.New("Введите положительный номер ведомости")
	}
	return WorkTransaction(db, agreement, func(tx *gorm.DB) error {
		var doc models.WorkStatementDocument
		if err := tx.Where("agreement_id = ?", agreement).First(&doc, id).Error; err != nil {
			return err
		}
		if err := checkStatementNumber(tx, agreement, id, number); err != nil {
			return err
		}
		if doc.Number == number {
			return nil
		}
		var rows [][]string
		if err := json.Unmarshal([]byte(doc.Sheet), &rows); err != nil {
			return err
		}
		if len(rows) < 10 || len(rows[8]) == 0 || len(rows[9]) == 0 {
			return errors.New("В сохранённой ведомости отсутствует заголовок")
		}
		_, date, ok := strings.Cut(rows[8][0], " от ")
		if !ok {
			return errors.New("В заголовке ведомости отсутствует дата")
		}
		title := numberedStatementTitle("ВЕДОМОСТЬ ОБЪЕМОВ РАБОТ от "+date, number)
		file, err := excelize.OpenReader(bytes.NewReader(doc.Workbook))
		if err != nil {
			return err
		}
		defer file.Close()
		if err = file.SetCellStr(file.GetSheetName(0), "A9", title); err != nil {
			return err
		}
		buf, err := file.WriteToBuffer()
		if err != nil {
			return err
		}
		rows[8][0] = title
		sheet, err := json.Marshal(rows)
		if err != nil {
			return err
		}
		return tx.Model(&doc).Updates(map[string]any{"number": number, "sheet": string(sheet), "title": title + " · " + rows[9][0], "workbook": buf.Bytes()}).Error
	})
}

func writeStatementSnapshot(tx *gorm.DB, doc *models.WorkStatementDocument, refresh bool) error {
	file, sheet, title, err := statementSnapshot(tx, doc)
	if err != nil {
		return err
	}
	defer file.Close()
	if !refresh {
		number, err := file.GetCellValue(file.GetSheetName(0), "A14")
		if err != nil {
			return err
		}
		if number != "1" {
			return errors.New("В выбранной группе нет учитываемых работ")
		}
	}
	buf, err := file.WriteToBuffer()
	if err != nil {
		return err
	}
	doc.Workbook, doc.Sheet, doc.Title = buf.Bytes(), sheet, title
	if err := statementLabels(tx, doc); err != nil {
		return err
	}
	return tx.Save(doc).Error
}

// новый код chat: создание недостающих ведомостей одной месячной книги.
type StatementBatchResult struct {
	Created    int  `json:"created"`
	Existing   int  `json:"existing"`
	DocumentID uint `json:"document_id"`
}

func CreateBookStatements(db *gorm.DB, agreement, bookID, firstNumber uint) (StatementBatchResult, error) {
	result := StatementBatchResult{}
	err := WorkTransaction(db, agreement, func(tx *gorm.DB) error {
		book, err := loadReportBook(tx, agreement, bookID)
		if err != nil {
			return err
		}
		type source struct {
			Kind     string
			SourceID uint
		}
		var saved []source
		if err := tx.Model(&models.WorkStatementDocument{}).Select("kind, source_id").Where("agreement_id = ? AND book_id = ?", agreement, bookID).Find(&saved).Error; err != nil {
			return err
		}
		existing := make(map[source]bool, len(saved))
		for _, s := range saved {
			existing[s] = true
		}
		seen := map[source]bool{}
		var numbers []uint
		if err := tx.Model(&models.WorkStatementDocument{}).Where("agreement_id = ? AND number > 0", agreement).Pluck("number", &numbers).Error; err != nil {
			return err
		}
		taken := make(map[uint64]bool, len(numbers))
		for _, n := range numbers {
			taken[uint64(n)] = true
		}
		next := uint64(firstNumber)
		for _, shift := range book.Shifts {
			for _, task := range shift.Tasks {
				if task.Accounted {
					continue
				}
				s := source{"shop", shift.WorkshopID}
				if task.PositionID != 0 {
					s = source{"position", task.PositionID}
				} else if task.BlockID != 0 {
					s = source{"block", task.BlockID}
				}
				if seen[s] {
					continue
				}
				seen[s] = true
				if existing[s] {
					result.Existing++
					continue
				}
				for taken[next] {
					next++
				}
				if next == 0 || next > 4294967295 {
					return errors.New("Нет доступного номера в указанном диапазоне")
				}
				doc := models.WorkStatementDocument{AgreementID: agreement, BookID: bookID, Kind: s.Kind, SourceID: s.SourceID, Number: uint(next)}
				next++
				if err := writeStatementSnapshot(tx, &doc, false); err != nil {
					return err
				}
				if result.Created == 0 {
					result.DocumentID = doc.ID
				}
				result.Created++
			}
		}
		return nil
	})
	if err != nil {
		return StatementBatchResult{}, err
	}
	return result, nil
}

// новый код chat: сведения о группе и месяце, включая ведомости прежнего формата.
func statementLabels(db *gorm.DB, doc *models.WorkStatementDocument) error {
	var labels struct{ WorkshopName, BlockName, PositionLabel, Period string }
	err := db.Raw(`SELECT s.name AS workshop_name, b.name AS block_name,
		p.number || ' · ' || p.name AS position_label, printf('%04d-%02d', k.year,k.month) AS period
		FROM work_order_books k
		LEFT JOIN agreement_work_positions p ON ?='position' AND p.id=? AND p.agreement_id=k.agreement_id
		LEFT JOIN agreement_work_blocks b ON b.id=CASE WHEN ?='block' THEN ? ELSE p.block_id END AND b.agreement_id=k.agreement_id
		LEFT JOIN agreement_workshops s ON s.id=CASE WHEN ?='shop' THEN ? ELSE b.workshop_id END AND s.agreement_id=k.agreement_id
		WHERE k.id=? AND k.agreement_id=?`, doc.Kind, doc.SourceID, doc.Kind, doc.SourceID, doc.Kind, doc.SourceID, doc.BookID, doc.AgreementID).Scan(&labels).Error
	if err != nil {
		return err
	}
	doc.WorkshopName, doc.BlockName, doc.PositionLabel, doc.Period = labels.WorkshopName, labels.BlockName, labels.PositionLabel, labels.Period
	return nil
}

// новый код chat: считаем строки сохранённого листа без открытия файла Excel.
// В старых снимках часы записаны с единицей в E, в новых — числом в F.
func statementHours(row []string) string {
	if len(row) > 4 && strings.HasSuffix(strings.TrimSpace(row[4]), "чел. час") {
		return strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(row[4]), "чел. час"))
	}
	if len(row) > 5 {
		return strings.TrimSpace(row[5])
	}
	if len(row) > 4 {
		return strings.TrimSpace(row[4])
	}
	return ""
}

func StatementStatistics(sheet string) (*models.StatementStatistics, error) {
	var rows [][]string
	if err := json.Unmarshal([]byte(sheet), &rows); err != nil {
		return nil, err
	}
	stats := new(models.StatementStatistics)
	names := map[string]bool{}
	for i := 13; i < len(rows); i++ {
		row := rows[i]
		if len(row) < 2 {
			break
		}
		if strings.Contains(row[0], ".") || (len(row) > 5 && strings.EqualFold(strings.TrimSpace(row[5]), "Материалы заказчика")) {
			name := strings.ToLower(strings.Join(strings.Fields(row[1]), " "))
			if name != "" {
				names[name] = true
			}
			continue
		}
		if _, err := strconv.ParseUint(row[0], 10, 32); err != nil {
			break
		}
		stats.Works++
		if len(row) > 4 {
			hours := statementHours(row)
			if hours != "" && hours != "—" && hours != "-" {
				value, err := strconv.ParseFloat(strings.ReplaceAll(hours, ",", "."), 64)
				if err != nil {
					return nil, fmt.Errorf("Часы работы «%s»: %w", row[1], err)
				}
				stats.Hours += value
			}
		}
	}
	stats.Materials = len(names)
	return stats, nil
}

func ListStatementSources(db *gorm.DB, agreement uint, refresh bool) ([]models.WorkStatementDocument, int, error) {
	list := []models.WorkStatementDocument{}
	updated := 0
	run := func(tx *gorm.DB) error {
		if err := tx.Omit("workbook").Where("agreement_id = ?", agreement).Order("id DESC").Find(&list).Error; err != nil {
			return err
		}
		if len(list) == 0 {
			return nil
		}
		sources, err := loadStatementSources(tx, agreement)
		if err != nil {
			return err
		}
		for i := range list {
			doc := &list[i]
			if doc.WorkshopName == "" {
				if err := statementLabels(tx, doc); err != nil {
					return err
				}
			}
			doc.Status, err = sources.status(tx, doc)
			if err != nil {
				return err
			}
			if refresh && doc.Status == "changed" {
				if err := writeStatementSnapshot(tx, doc, true); err != nil {
					return err
				}
				doc.Status = "current"
				updated++
			}
			doc.Workbook = nil
			doc.Stats, err = StatementStatistics(doc.Sheet)
			if err != nil {
				return err
			}
			doc.Sheet = ""
		}
		return nil
	}
	var err error
	if refresh {
		err = WorkTransaction(db, agreement, run)
	} else {
		err = db.Transaction(run)
	}
	return list, updated, err
}

func StatementSourceStatus(db *gorm.DB, doc *models.WorkStatementDocument) (string, error) {
	var status string
	err := db.Transaction(func(tx *gorm.DB) error {
		sources, err := loadStatementSources(tx, doc.AgreementID)
		if err != nil {
			return err
		}
		status, err = sources.status(tx, doc)
		return err
	})
	return status, err
}
