// --------- новый код chat: API книги и смен
package handlers

import (
	"net/http"
	"project/internal/database"
	"project/internal/models"
	"project/internal/service"
	"strconv"
)

// новый код chat: сохранение всей выбранной группы одной операцией
// новый код chat: перечень и привязка исходных работ.
func WorkLabelsHandler(w http.ResponseWriter, r *http.Request) {
	agreement := workAgreement(w, r)
	if agreement == 0 {
		return
	}
	db := database.ForRequest(r)
	if r.Method == http.MethodGet {
		rows, err := service.WorkLabels(db, agreement)
		if err != nil {
			workError(w, err)
			return
		}
		workJSON(w, rows)
		return
	}
	var edit service.LabelEdit
	if !workDecode(w, r, &edit) {
		return
	}
	if err := service.SaveWorkLabel(db, agreement, edit); err != nil {
		workError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func WorkTaskGroupHandler(w http.ResponseWriter, r *http.Request) {
	agreement := workAgreement(w, r)
	if agreement == 0 {
		return
	}
	var input service.WorkTaskGroupInput
	if !workDecode(w, r, &input) {
		return
	}
	if err := service.UpdateWorkTaskGroup(database.ForRequest(r), agreement, workID(r, "bookId"), input); err != nil {
		workError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func WorkOrderHandler(w http.ResponseWriter, r *http.Request) {
	a := workAgreement(w, r)
	if a == 0 {
		return
	}
	// новый код chat: адресное изменение работы без пересоздания смены
	if r.PathValue("taskId") != "" {
		var input struct {
			Version   int64                  `json:"version"`
			Task      *service.WorkTaskInput `json:"task"`
			Accounted *bool                  `json:"accounted"`
		}
		if !workDecode(w, r, &input) {
			return
		}
		task, version, err := service.UpdateWorkTask(database.ForRequest(r), a, workID(r, "taskId"), input.Version, input.Task, input.Accounted)
		if err != nil {
			workError(w, err)
			return
		}
		workJSON(w, map[string]interface{}{"task": task, "version": version})
		return
	}
	if r.PathValue("action") == "shifts" {
		id := workID(r, "shiftId")
		if (r.Method == "PATCH" || r.Method == "DELETE") && id == 0 {
			http.Error(w, "Не указана смена", 400)
			return
		}
		if r.Method == "DELETE" {
			version, _ := strconv.ParseInt(r.URL.Query().Get("version"), 10, 64)
			if err := service.DeleteWorkShift(database.ForRequest(r), a, id, version); err != nil {
				workError(w, err)
				return
			}
			w.WriteHeader(204)
			return
		}
		var input service.WorkShiftInput
		if !workDecode(w, r, &input) {
			return
		}
		shift, warning, err := service.SaveWorkShift(database.ForRequest(r), a, id, input)
		if err != nil {
			workError(w, err)
			return
		}
		workJSON(w, map[string]interface{}{"shift": shift, "warning": warning})
		return
	}
	if r.Method == "GET" {
		if r.PathValue("bookId") != "" {
			book, err := service.LoadWorkBook(database.ForRequest(r), a, workID(r, "bookId"))
			if err != nil {
				workError(w, err)
				return
			}
			workJSON(w, book)
			return
		}
		rows := []models.WorkOrderBook{}
		if err := database.ForRequest(r).Where("agreement_id = ?", a).Order("year DESC, month DESC").Find(&rows).Error; err != nil {
			workError(w, err)
			return
		}
		workJSON(w, rows)
		return
	}
	var input struct {
		Year  int `json:"year"`
		Month int `json:"month"`
	}
	if !workDecode(w, r, &input) {
		return
	}
	book, err := service.CreateWorkBook(database.ForRequest(r), a, input.Year, input.Month)
	if err != nil {
		workError(w, err)
		return
	}
	workJSON(w, book)
}

// --------- конец нового кода chat
