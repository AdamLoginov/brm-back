// новый код chat: сохранённые документы доступны только в своём договоре.
package handlers

import (
	"encoding/json"
	"mime"
	"net/http"
	"project/internal/database"
	"project/internal/models"
	"project/internal/service"
	"strings"
)

// новый код chat: Excel одного цеха или архив исходных документов договора.
func WorkStatementExportHandler(w http.ResponseWriter, r *http.Request) {
	a := workAgreement(w, r)
	if a == 0 {
		return
	}
	mode := r.URL.Query().Get("mode")
	shop := r.URL.Query().Get("shop")
	if mode != "zip" && (mode != "excel" || shop == "") {
		http.Error(w, "Выберите формат выгрузки и цех", 400)
		return
	}
	data, err := service.ExportSavedStatements(database.ForRequest(r), a, shop, mode == "zip")
	if err != nil {
		workError(w, err)
		return
	}
	if mode == "zip" {
		w.Header().Set("Content-Type", "application/zip")
	} else {
		w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	}
	w.Header().Set("Content-Disposition", "attachment")
	w.Write(data)
}

func WorkStatementDocumentHandler(w http.ResponseWriter, r *http.Request) {
	a := workAgreement(w, r)
	if a == 0 {
		return
	}
	db := database.ForRequest(r)
	id := workID(r, "documentId")
	if r.PathValue("documentId") != "" && id == 0 {
		http.Error(w, "Некорректный номер документа", 400)
		return
	}
	query := db.Where("agreement_id = ?", a)
	doc := models.WorkStatementDocument{ID: id, AgreementID: a}
	var err error
	switch {
	case strings.HasSuffix(r.Pattern, "/create-all"):
		var input struct {
			BookID uint   `json:"book_id"`
			Number uint32 `json:"number"` // новый код chat
		}
		if !workDecode(w, r, &input) {
			return
		}
		if input.BookID == 0 {
			http.Error(w, "Выберите месячную книгу", 400)
			return
		}
		if input.Number == 0 {
			http.Error(w, "Введите начальный номер ведомости", 400)
			return
		}
		var result service.StatementBatchResult
		result, err = service.CreateBookStatements(db, a, input.BookID, uint(input.Number))
		if err == nil {
			workJSON(w, result)
			return
		}
	case strings.HasSuffix(r.Pattern, "/refresh-all") || (id == 0 && r.Method == "GET" && r.URL.Query().Get("status") == "1"):
		var list []models.WorkStatementDocument
		var updated int
		list, updated, err = service.ListStatementSources(db, a, r.Method == "POST")
		if err == nil {
			err = service.AttachStatementActs(db, a, list)
		} // новый код chat
		if err == nil {
			workJSON(w, map[string]any{"items": list, "updated": updated})
			return
		}
	case r.Method == "POST":
		if id == 0 {
			var input struct {
				BookID   uint   `json:"book_id"`
				Kind     string `json:"kind"`
				SourceID uint   `json:"source_id"`
				Number   uint32 `json:"number"` // новый код chat
			}
			if !workDecode(w, r, &input) {
				return
			}
			if input.Number == 0 {
				http.Error(w, "Введите номер ведомости", 400)
				return
			}
			doc.Number = uint(input.Number)
			doc.BookID, doc.Kind, doc.SourceID = input.BookID, input.Kind, input.SourceID
		}
		err = service.SaveStatementDocument(db, &doc, id != 0)
		if err == nil {
			workJSON(w, doc)
			return
		}
	case r.Method == "PUT": // новый код chat: изменение номера сохранённого снимка
		var input struct {
			Number uint32 `json:"number"`
		}
		if !workDecode(w, r, &input) {
			return
		}
		err = service.RenumberStatement(db, a, id, uint(input.Number))
		if err == nil {
			w.WriteHeader(http.StatusNoContent)
			return
		}
	case r.Method == "DELETE":
		result := query.Delete(&models.WorkStatementDocument{}, id)
		err = result.Error
		if err == nil {
			if result.RowsAffected == 0 {
				http.NotFound(w, r)
				return
			}
			w.WriteHeader(204)
			return
		}
	case id == 0:
		list := []models.WorkStatementDocument{}
		// новый код chat: полные листы нужны только для списка с итогами.
		withStats := r.URL.Query().Get("stats") == "1"
		fields := []string{"workbook"}
		if !withStats {
			fields = append(fields, "sheet")
		}
		err = query.Omit(fields...).Order("id DESC").Find(&list).Error
		if err == nil {
			err = service.AttachStatementActs(db, a, list)
		}
		if err == nil && withStats {
			for i := range list {
				list[i].Stats, err = service.StatementStatistics(list[i].Sheet)
				if err != nil {
					break
				}
			}
		}
		if err == nil {
			workJSON(w, list)
			return
		}
	case strings.HasSuffix(r.Pattern, "/excel"):
		err = query.Omit("sheet").First(&doc, id).Error
		var filename string
		if err == nil {
			filename, err = service.StatementDownloadName(db, doc) // новый код chat
		}
		if err == nil {
			doc.Workbook, err = service.StatementDownloadBytes(doc.Workbook) // новый код chat
		}
		if err == nil {
			w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
			w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": filename}))
			w.Header().Add("Access-Control-Expose-Headers", "Content-Disposition")
			w.Write(doc.Workbook)
			return
		}
	default:
		err = query.First(&doc, id).Error // новый код chat: геометрия листа из сохранённого файла
		if err == nil {
			var status string
			status, err = service.StatementSourceStatus(db, &doc)
			if err == nil {
				workJSON(w, map[string]any{"document": doc, "rows": json.RawMessage(doc.Sheet), "status": status,
					"print_last_row": service.StatementPrintLastRow(doc.Workbook)}) // новый код chat
				return
			}
		}
	}
	workError(w, err)
}
