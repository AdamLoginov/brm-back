// новый код chat: сравнение данных книги с сохранённым представлением документа.
package service

import (
	"encoding/json"
	"errors"
	"fmt"
	"gorm.io/gorm"
	"project/internal/models"
	"strconv"
	"strings"
	"time"
)

type statementSources struct {
	books     map[uint]WorkBookDetail
	positions map[uint]models.AgreementWorkPosition
	blocks    map[uint]models.AgreementWorkBlock
	shops     map[uint]models.AgreementWorkshop
	units     []models.MeasurementUnit
	materials []models.WarehouseMaterial
}

func loadStatementSources(db *gorm.DB, agreement uint) (statementSources, error) {
	src := statementSources{books: map[uint]WorkBookDetail{}, positions: map[uint]models.AgreementWorkPosition{}, blocks: map[uint]models.AgreementWorkBlock{}, shops: map[uint]models.AgreementWorkshop{}}
	var positions []models.AgreementWorkPosition
	var blocks []models.AgreementWorkBlock
	var shops []models.AgreementWorkshop
	for _, dest := range []any{&positions, &blocks, &shops} {
		if err := db.Where("agreement_id = ?", agreement).Find(dest).Error; err != nil {
			return src, err
		}
	}
	for _, p := range positions {
		src.positions[p.ID] = p
	}
	for _, b := range blocks {
		src.blocks[b.ID] = b
	}
	for _, s := range shops {
		src.shops[s.ID] = s
	}
	if err := db.Find(&src.units).Error; err != nil {
		return src, err
	}
	err := db.Where("agreement_id = ?", agreement).Order("name, id").Find(&src.materials).Error
	return src, err
}

func (src *statementSources) status(tx *gorm.DB, doc *models.WorkStatementDocument) (string, error) {
	book, loaded := src.books[doc.BookID]
	if !loaded {
		var err error
		book, err = loadReportBook(tx, doc.AgreementID, doc.BookID)
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return "", err
		}
		src.books[doc.BookID] = book
	}
	if book.ID == 0 {
		return "missing", nil
	}
	var position models.AgreementWorkPosition
	var block models.AgreementWorkBlock
	var shop models.AgreementWorkshop
	switch doc.Kind {
	case "position":
		position = src.positions[doc.SourceID]
		block = src.blocks[position.BlockID]
		shop = src.shops[block.WorkshopID]
	case "block":
		block = src.blocks[doc.SourceID]
		shop = src.shops[block.WorkshopID]
	case "shop":
		shop = src.shops[doc.SourceID]
	default:
		return "", errors.New("Неизвестный вид группы работ")
	}
	if shop.ID == 0 {
		return "missing", nil
	}
	var rows [][]string
	if err := json.Unmarshal([]byte(doc.Sheet), &rows); err != nil {
		return "", err
	}
	cell := func(r, c int) string {
		if r >= len(rows) || c >= len(rows[r]) {
			return ""
		}
		return rows[r][c]
	}
	settings := shop.StatementSigners
	if settings == nil {
		settings = &models.WorkshopStatementSigners{}
	}
	lastDay := time.Date(book.Year, time.Month(book.Month)+1, 0, 0, 0, 0, 0, time.UTC)
	if cell(8, 0) != numberedStatementTitle("ВЕДОМОСТЬ ОБЪЕМОВ РАБОТ от "+lastDay.Format("02.01.2006")+"г.", doc.Number) || cell(9, 0) != statementHeading(position, block, shop) || cell(3, 0) != settings.Approver.Position || cell(4, 0) != settings.Approver.Name {
		return "changed", nil
	}
	lines := statementLines(book, position, block, shop, src.units, src.materials)
	for i, line := range lines {
		r := 13 + i
		quantity, err := strconv.ParseFloat(cell(r, 3), 64)
		if err != nil || quantity != float64(line.quantity)/1000 || cell(r, 0) != fmt.Sprint(line.number) || cell(r, 1) != line.name || cell(r, 2) != line.unit {
			return "changed", nil
		}
		if _, work := line.number.(int); work {
			hours, err := strconv.ParseFloat(strings.ReplaceAll(statementHours(rows[r]), ",", "."), 64)
			if err != nil || hours != float64(line.hours)/100 {
				return "changed", nil
			}
		} else if cell(r, 5) != line.note {
			return "changed", nil
		}
	}
	end := 13 + len(lines)
	if cell(end, 0) != "" {
		return "changed", nil
	}
	for i, signer := range settings.Signers {
		if cell(end+3+i, 1) != signer.Position || cell(end+3+i, 5) != signer.Name {
			return "changed", nil
		}
	}
	for i := end + 3 + len(settings.Signers); i < len(rows); i++ {
		if cell(i, 1) != "" || cell(i, 5) != "" {
			return "changed", nil
		}
	}
	return "current", nil
}
