package handlers

import (
	"encoding/json"
	"net/http"
	"strconv"

	"project/internal/access"
	"project/internal/database"
)

// История месячных ставок из табелей, доступных пользователю.
func EmployeeShiftRateHistory(w http.ResponseWriter, r *http.Request) {
	rights, ok := access.EmployeeRights(r.Context())
	scope, scoped := access.From(r.Context())
	if !ok || !scoped || !rights.ViewEmployees || !rights.ViewEmployeeSalary {
		http.Error(w, "Просмотр ставок недоступен", http.StatusForbidden)
		return
	}
	id, err := strconv.ParseUint(r.PathValue("id"), 10, 32)
	if err != nil || id == 0 {
		http.Error(w, "Некорректный сотрудник", http.StatusBadRequest)
		return
	}
	type entry struct {
		Month     uint   `json:"month"`
		Year      uint   `json:"year"`
		Agreement string `json:"agreement"`
		Rate      string `json:"rate"`
	}
	rows := []entry{}
	path := `$."` + strconv.FormatUint(id, 10) + `"`
	err = database.ForRequest(r).Raw(`
SELECT m.month, m.year, coalesce(nullif(a.short_name,''),a.name) AS agreement,
       json_extract(m.employee_shift_rates, ?) AS rate
FROM timesheet_month_employees j
JOIN time_sheet_months m ON m.id=j.time_sheet_month_id AND m.deleted_at IS NULL
JOIN agreements a ON a.id=m.agreement_id AND a.deleted_at IS NULL
JOIN employee_cards e ON e.id=j.employee_card_id AND e.deleted_at IS NULL
WHERE e.id=? AND a.id IN ? AND json_extract(m.employee_shift_rates, ?) IS NOT NULL
ORDER BY m.year DESC, m.month DESC, (a.id=e.agreement_id) DESC, m.id DESC`,
		path, id, scope.IDs("accruals"), path).Scan(&rows).Error
	if err != nil {
		http.Error(w, "Не удалось получить историю ставок", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(rows)
}
