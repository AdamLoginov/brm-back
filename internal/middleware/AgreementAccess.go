// --------- новый код chat: серверная проверка договора, раздела и фактического владельца ресурса.
package middleware

import (
	"bytes"
	"encoding/json"
	"errors"
	"gorm.io/gorm"
	"io"
	"net/http"
	"project/internal/access"
	"project/internal/database"
	"strconv"
	"strings"
)

var errAgreementDenied = errors.New("access denied")
var errAgreementInput = errors.New("invalid request")

func accessID(v string) uint { n, _ := strconv.ParseUint(v, 10, 32); return uint(n) }
func accessNumber(v any) uint {
	switch n := v.(type) {
	case float64:
		if n > 0 && n == float64(uint(n)) {
			return uint(n)
		}
	case string:
		return accessID(n)
	}
	return 0
}

// Владелец извлекается из БД, а не из присланного agreement_id.
func resourceAgreement(table string, id uint) (uint, error) {
	var a uint
	column := "agreement_id"
	from := table
	switch table {
	case "agreements":
		column = "id"
	case "work_order_tasks":
		from = "work_order_tasks t JOIN work_order_shifts s ON s.id=t.shift_id"
		column = "s.agreement_id"
	case "work_order_days":
		from = "work_order_days d JOIN work_order_books b ON b.id=d.book_id"
		column = "b.agreement_id"
	case "warehouse_receipts":
		from = "warehouse_receipts x JOIN warehouse_materials m ON m.id=x.material_id"
		column = "m.agreement_id"
	case "work_order_materials":
		from = "work_order_materials x JOIN warehouse_materials m ON m.id=x.material_id"
		column = "m.agreement_id"
	case "materials":
		from = "materials x LEFT JOIN estimates e ON e.id=x.estimate_id"
		column = "coalesce(e.agreement_id,0)"
	case "order_materials":
		from = "order_materials x JOIN orders o ON o.id=x.order_id"
		column = "o.agreement_id"
	case "dialogs":
		from = "dialogs x LEFT JOIN orders o ON o.id=x.order_id"
		column = "coalesce(o.agreement_id,0)"
	case "emails":
		from = "emails x LEFT JOIN dialogs d ON d.id=x.dialog_id LEFT JOIN orders o ON o.id=d.order_id"
		column = "coalesce(o.agreement_id,0)"
	}
	alias := strings.Fields(from)[0]
	if strings.Contains(from, " JOIN ") {
		alias = strings.Fields(from)[1]
	}
	result := database.DB.Table(from).Select(column).Where(alias+".id = ?", id).Scan(&a)
	if result.Error != nil {
		return 0, result.Error
	}
	if result.RowsAffected == 0 {
		return 0, gorm.ErrRecordNotFound
	}
	return a, nil
}
func attachmentAgreements(id uint) ([]uint, error) {
	ids := []uint{}
	err := database.DB.Raw(`SELECT agreement_id FROM orders WHERE attachment_id=?
 UNION SELECT o.agreement_id FROM attachments a JOIN emails e ON e.id=a.email_id JOIN dialogs d ON d.id=e.dialog_id JOIN orders o ON o.id=d.order_id WHERE a.id=?`, id, id).Scan(&ids).Error
	return ids, err
}

func serveWithAgreementAccess(w http.ResponseWriter, r *http.Request, next http.HandlerFunc, user uint) {
	if database.DB == nil {
		http.Error(w, "Не удалось проверить права доступа", 503)
		return
	}
	s, err := access.Effective(database.DB, user) // новый код chat: BRM-3
	if err != nil {
		http.Error(w, "Не удалось проверить права доступа", 503)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	var policy access.Policy
	if err := database.DB.Where("user_id=?", user).Find(&policy).Error; err != nil {
		http.Error(w, "Не удалось проверить доступ", 503)
		return
	}
	path := r.URL.Path
	// Права на операции с учётными записями проверяются отдельно от редактора разрешений.
	switch r.Pattern {
	case "POST /api/users/create", "POST /api/users/update/{id}", "DELETE /api/users/delete/{id}":
		if !policy.ManageUsers {
			http.Error(w, "Нет права изменять список пользователей", http.StatusForbidden)
			return
		}
	}
	if !policy.ViewEmployees && (path == "/api/employeecards" || strings.HasPrefix(path, "/api/employeescard/") || strings.HasPrefix(path, "/api/files/documents/") || strings.HasPrefix(path, "/api/employee-specializations")) {
		http.Error(w, "Доступ к сотрудникам закрыт", 403)
		return
	}
	// Для всех изменений списка сотрудников действует одно право.
	if r.Method != "GET" && r.Method != "HEAD" && (strings.HasPrefix(path, "/api/employeescard/") || strings.HasPrefix(path, "/api/employee-specializations") || strings.HasPrefix(path, "/api/agreements/employee/")) && !(policy.ViewEmployees && policy.EditEmployees) {
		http.Error(w, "Изменение списка сотрудников недоступно", http.StatusForbidden)
		return
	}
	r = r.WithContext(access.WithEmployeePermissions(access.With(r.Context(), s), policy.EmployeePermissions))
	if err = checkAgreementRequest(r, s); err != nil {
		status, message := 503, "Не удалось проверить права доступа"
		switch {
		case errors.Is(err, errAgreementDenied):
			status, message = 403, "Доступ к договору или разделу запрещён"
		case errors.Is(err, errAgreementInput):
			status, message = 400, "Некорректные данные"
		case errors.Is(err, gorm.ErrRecordNotFound):
			status, message = 404, "Запись не найдена в договоре"
		}
		http.Error(w, message, status)
		return
	}
	writeAccessResponse(w, r, next, s)
}

func checkAgreementRequest(r *http.Request, s access.Snapshot) error {
	journal := []access.Grant{}
	defer func() {
		ctx := access.WithJournal(r.Context(), journal)
		// Общая категория может переместить документы нескольких договоров.
		if strings.Contains(r.Pattern, "/files/categories") {
			grants := []access.Grant{}
			for _, id := range s.IDs("files") {
				grants = append(grants, access.Grant{AgreementID: id, Section: "files"})
			}
			ctx = access.WithJournal(ctx, grants)
		}
		if r.URL.Path == "/api/payment-calendar" {
			ctx = access.WithFinanceJournal(ctx)
		}
		// Создание ещё не имеет ID; до разрешения области журнал не раскрывает его чужим договорам.
		if r.URL.Path == "/api/agreements/create" {
			ctx = access.WithUnresolvedJournal(ctx)
		}
		*r = *r.WithContext(ctx)
	}()
	path := strings.TrimPrefix(r.URL.Path, "/api/")
	parts := strings.Split(path, "/")
	id := accessID(r.PathValue("id"))
	section := ""
	agreement := uint(0)
	denied := errAgreementDenied
	check := func(a uint, k string) error {
		if a != 0 && !s.Allows(a, k) {
			return denied
		}
		if a > 0 {
			journal = append(journal, access.Grant{AgreementID: a, Section: k})
		}
		return nil
	}
	resource := func(table string, n uint, k string) error {
		a, e := resourceAgreement(table, n)
		if e != nil {
			return e
		}
		if e = check(a, k); e != nil {
			return e
		}
		if agreement != 0 && a != agreement {
			return gorm.ErrRecordNotFound
		}
		return nil
	}
	// Общая категория удаляется вместе со ссылками расходов: проверяем все затронутые договоры.
	if strings.HasPrefix(path, "expense-categories/") && r.Method == "DELETE" {
		var ids []uint
		if e := database.DB.Table("expenses").Where("category_id=?", id).Distinct().Pluck("agreement_id", &ids).Error; e != nil {
			return e
		}
		for _, a := range ids {
			if e := check(a, "expenses"); e != nil {
				return e
			}
		}
	}
	if path == "dashboard" {
		if e := check(accessID(r.URL.Query().Get("agreement")), ""); e != nil {
			return e
		}
	}
	if parts[0] == "users" || path == "access/me" {
		return nil
	}
	if parts[0] == "agreements" && len(parts) > 1 {
		if a := accessID(parts[1]); a > 0 {
			agreement = a
			if len(parts) > 2 {
				section = parts[2]
			}
			switch section {
			case "work-orders":
				section = "work-orders"
				if strings.HasSuffix(path, "/labels") {
					if !s.Any(a, "work-orders", "work-positions") {
						return denied
					}
					section = ""
				} else if strings.Contains(path, "/acts") || strings.Contains(path, "/transfers") || strings.Contains(path, "/statement-documents") {
					section = "documents"
				} else if strings.Contains(path, "/timesheet/") {
					section = "work-timesheet"
				} else if strings.Contains(path, "/statement") || strings.Contains(path, "/positions/excel") {
					section = "work-positions"
				} else if r.Method == "GET" && !s.Allows(a, section) && (s.Any(a, "work-timesheet", "work-positions") || len(parts) == 3 && s.Allows(a, "documents")) {
					section = ""
				}
			case "work-references":
				if r.Method == "GET" && s.Any(a, "work-orders", "work-timesheet", "work-positions", "warehouse", "documents") {
					section = ""
				} else if (r.PathValue("kind") == "units" || r.PathValue("kind") == "workshops") && s.Allows(a, "warehouse") {
					section = "warehouse"
				} else {
					section = "work-orders"
				}
			case "timesheetmonth":
				section = "timesheet"
				if len(parts) > 4 && parts[4] != "employees" {
					section = "accruals"
					rights, _ := access.EmployeeRights(r.Context())
					if parts[4] == "accruals" && len(parts) > 5 && parts[5] == "rate" && !rights.EditShiftRates {
						return denied
					}
					if (parts[4] == "approval" || parts[4] == "employee-approvals") && !rights.ApprovePayments {
						return denied
					}
				} else if r.Method == "GET" && s.Any(a, "timesheet", "accruals", "advances", "alimony", "bonuses", "penalties", "debts", "daily-allowance") {
					section = ""
				}
			case "employee":
				section = "timesheet"
				if r.Method == "GET" && s.Any(a, "timesheet", "work-orders", "daily-allowance", "expenses", "tools", "ppe", "accruals", "advances", "bonuses", "penalties", "debts", "alimony") {
					section = ""
				}
			case "warehouse":
				if r.Method == "GET" && len(parts) == 3 && s.Any(a, "work-positions", "work-orders") {
					section = ""
				}
			case "mtr-materials":
				section = "consumables"
			case "tools":
				section = "tools"
			}
			if e := check(a, section); e != nil {
				return e
			}
			// Все идентификаторы вложенных ресурсов должны принадлежать договору URL.
			refs := map[string]string{"bookId": "work_order_books", "shiftId": "work_order_shifts", "taskId": "work_order_tasks", "blockId": "agreement_work_blocks", "positionId": "agreement_work_positions", "materialId": "warehouse_materials", "receiptId": "warehouse_receipts", "usageId": "work_order_materials", "monthId": "time_sheet_months", "expenseId": "expenses", "contactId": "agreement_contacts", "advanceId": "salary_advances", "bonusId": "salary_bonuses", "penaltyId": "salary_penalties", "debtId": "salary_debts", "paymentId": "daily_allowance_payments", "actId": "completed_work_acts", "transferId": "transfer_acts", "documentId": "work_statement_documents"}
			for key, table := range refs {
				if raw := r.PathValue(key); raw != "" {
					if e := resource(table, accessID(raw), section); e != nil {
						return e
					}
				}
			}
			if raw := r.URL.Query().Get("month_id"); raw != "" {
				if e := resource("time_sheet_months", accessID(raw), section); e != nil {
					return e
				}
			}
		} else if len(parts) > 2 {
			table := ""
			switch parts[1] {
			case "update", "delete":
				table = "agreements"
			case "orders":
				table = "orders"
				section = "orders"
			case "estimates":
				table = "estimates"
				section = "estimates"
			case "timesheetmonth":
				table = "time_sheet_months"
				section = "timesheet"
			case "timesheet":
				section = "timesheet"
			case "payments":
				section = "payment"
			case "employee":
				table = "employee_cards"
				section = "timesheet"
			}
			if table != "" && id > 0 {
				if table == "time_sheet_months" && r.Method == "GET" {
					a, e := resourceAgreement(table, id)
					if e != nil {
						return e
					}
					if s.Allows(a, "accruals") {
						section = "accruals"
					}
				}
				if e := resource(table, id, section); e != nil {
					return e
				}
			}
			if section == "" && table == "" {
				return denied
			}
		}
	} else {
		table := ""
		switch parts[0] {
		case "order":
			table = "orders"
			section = "orders"
		case "estimates":
			table = "estimates"
			section = "estimates"
		case "expenses":
			table = "expenses"
			section = "expenses"
		case "tools":
			table = "tools"
			section = "tools"
		case "ppe":
			table = "ppes"
			section = "ppe"
		case "mtr-materials":
			table = "mtr_materials"
			section = "consumables"
		case "consumables":
			table = "consumables"
			section = "consumables"
		case "materials":
			table = "materials"
			section = "estimates"
		case "dialogs", "dialog":
			table = "dialogs"
			section = "orders"
		case "emails":
			table = "emails"
			section = "orders"
		}
		if table != "" && id > 0 {
			if e := resource(table, id, section); e != nil {
				return e
			}
		}
		if parts[0] == "attachment" || strings.HasPrefix(path, "files/attachments/") {
			ids, e := attachmentAgreements(id)
			if e != nil {
				return e
			}
			for _, a := range ids {
				if e = check(a, "orders"); e != nil {
					return e
				}
			}
		}
	}
	// Известные JSON-ссылки проверяются и для старых API без договора в URL.
	// Content-Type клиента не позволяет обойти JSON-проверку. Исключения — только реальные формы импорта.
	formEndpoint := path == "emails/create" || strings.Contains(path, "/excel/") || strings.HasSuffix(path, "/estimates/create") || path == "materials/upload/excel" || strings.Contains(path, "/document/")
	if section == "orders" && len(parts) == 4 && parts[0] == "agreements" && parts[1] == "orders" && parts[3] == "invoice" {
		formEndpoint = true
	}
	if section == "files" && (strings.HasSuffix(path, "/upload") || strings.HasSuffix(path, "/versions")) {
		formEndpoint = true
	}
	inspectBody := section != "" || strings.HasPrefix(path, "agreements/") || strings.HasPrefix(path, "employeescard/")
	if inspectBody && !formEndpoint && r.Method != "GET" && r.Method != "HEAD" && r.Body != nil {
		raw, e := io.ReadAll(io.LimitReader(r.Body, 4<<20))
		if e != nil {
			return e
		}
		r.Body = io.NopCloser(bytes.NewReader(raw))
		var input any
		if len(raw) > 0 && json.Unmarshal(raw, &input) != nil {
			return errAgreementInput
		}
		var walk func(any) error
		walk = func(v any) error {
			switch x := v.(type) {
			case []any:
				for _, item := range x {
					if e := walk(item); e != nil {
						return e
					}
				}
			case map[string]any:
				for key, value := range x {
					n := accessNumber(value)
					k := strings.ToLower(key)
					if k == "statement_signers" && agreement > 0 && !s.Allows(agreement, "work-positions") {
						return denied
					}
					if k == "agreement_id" && n > 0 {
						if agreement != 0 && n != agreement {
							return denied
						}
						if e := check(n, section); e != nil {
							return e
						}
					}
					table := ""
					targetSection := section
					switch k {
					case "timesheet_month_id", "time_sheet_month_id", "month_id":
						table = "time_sheet_months"
					case "day_id":
						if strings.Contains(path, "work-orders") {
							table = "work_order_days"
						}
					case "book_id":
						table = "work_order_books"
					case "workshop_id":
						table = "agreement_workshops"
					case "block_id":
						table = "agreement_work_blocks"
					case "position_id":
						table = "agreement_work_positions"
					case "order_id":
						table = "orders"
						targetSection = "orders"
					case "dialog_id":
						table = "dialogs"
						targetSection = "orders"
					case "estimate_id":
						table = "estimates"
						targetSection = "estimates"
					case "materials_order_id":
						table = "order_materials"
						targetSection = "orders"
					case "material_id":
						if strings.Contains(path, "work-orders") {
							table = "warehouse_materials"
						} else if section == "orders" {
							table = "materials"
							targetSection = "estimates"
						}
					case "id":
						if strings.HasPrefix(path, "agreements/timesheet/") {
							table = "time_sheets"
						} else if strings.HasPrefix(path, "agreements/update/") {
							table = "agreements"
						}
					}
					if n > 0 && table != "" {
						if e := resource(table, n, targetSection); e != nil {
							return e
						}
					}
					if (k == "attachment_id" || k == "attachement_id") && n > 0 {
						ids, e := attachmentAgreements(n)
						if e != nil {
							return e
						}
						for _, a := range ids {
							if e = check(a, "orders"); e != nil {
								return e
							}
						}
					}
					if e := walk(value); e != nil {
						return e
					}
				}
			}
			return nil
		}
		if e = walk(input); e != nil {
			return e
		}
	}
	if path == "emails/create" {
		if e := r.ParseMultipartForm(8 << 20); e != nil {
			return e
		}
		if e := resource("dialogs", accessID(r.FormValue("dialog_id")), "orders"); e != nil {
			return e
		}
	}
	return nil
}

// --------- конец нового кода chat
