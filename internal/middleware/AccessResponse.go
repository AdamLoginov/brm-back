// --------- новый код chat: проекции совместных API без данных закрытых разделов.
package middleware

import (
	"bytes"
	"encoding/json"
	"net/http"
	"project/internal/access"
	"strings"
)

type accessResponse struct {
	http.ResponseWriter
	body     bytes.Buffer
	status   int
	buffered bool
}

func (w *accessResponse) WriteHeader(status int) {
	w.status = status
	w.buffered = strings.Contains(w.Header().Get("Content-Type"), "application/json")
	if !w.buffered {
		w.ResponseWriter.WriteHeader(status)
	}
}
func (w *accessResponse) Write(p []byte) (int, error) {
	if w.status == 0 {
		w.WriteHeader(200)
	}
	if w.buffered {
		return w.body.Write(p)
	}
	return w.ResponseWriter.Write(p)
}
func (w *accessResponse) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func writeAccessResponse(w http.ResponseWriter, r *http.Request, next http.HandlerFunc, s access.Snapshot) {
	out := &accessResponse{ResponseWriter: w}
	next(out, r)
	if !out.buffered {
		return
	}
	var value any
	if out.status >= 200 && out.status < 300 && json.Unmarshal(out.body.Bytes(), &value) == nil {
		path := strings.TrimPrefix(r.URL.Path, "/api/")
		root := ""
		agreement := uint(0)
		p := strings.Split(path, "/")
		if rights, ok := access.EmployeeRights(r.Context()); ok && (!rights.ViewEmployees || !rights.ViewEmployeeSalary) {
			projectEmployeeCards(value, rights)
		}
		if p[0] == "users" || path == "access/me" {
			w.WriteHeader(out.status)
			json.NewEncoder(w).Encode(value)
			return
		}
		switch p[0] {
		case "agreements":
			if len(p) == 1 {
				root = "agreement"
			} else if a := accessID(p[1]); a > 0 {
				agreement = a
				if len(p) == 2 {
					root = "agreement"
				} else {
					root = p[2]
				}
			} else if len(p) > 2 && p[1] == "orders" {
				root = "orders"
			}
		case "mtr-materials":
			root = "consumables"
		case "tools", "ppe", "consumables", "materials", "emails", "dialogs", "estimates":
			root = p[0]
		}
		if root == "mtr-materials" {
			root = "consumables"
		}
		filterKind := root
		if root == "work-orders" || (root == "warehouse" && !s.Allows(agreement, "warehouse")) {
			filterKind = ""
		}
		value = filterAccessJSON(value, filterKind, agreement, s)
		if agreement > 0 && root == "work-references" {
			if refs, ok := value.(map[string]any); ok {
				if !s.Any(agreement, "work-orders", "work-positions") {
					refs["blocks"] = []any{}
					refs["positions"] = []any{}
				}
				if !s.Any(agreement, "work-orders", "work-timesheet") {
					refs["employees"] = []any{}
				}
				if !s.Any(agreement, "work-positions", "documents") {
					if shops, ok := refs["workshops"].([]any); ok {
						for _, v := range shops {
							if shop, ok := v.(map[string]any); ok {
								delete(shop, "statement_signers")
								delete(shop, "act_signers")
							}
						}
					}
				}
			}
		}
		// Общая книга обслуживает три экрана; каждому оставляем только его данные.
		if agreement > 0 && strings.Contains(path, "/work-orders/books/") && !s.Allows(agreement, "work-orders") {
			if book, ok := value.(map[string]any); ok {
				if shifts, ok := book["shifts"].([]any); ok {
					for _, v := range shifts {
						if shift, ok := v.(map[string]any); ok {
							if !s.Allows(agreement, "work-timesheet") {
								delete(shift, "employees")
							}
							if !s.Allows(agreement, "work-positions") {
								delete(shift, "tasks")
							}
						}
					}
				}
			}
		}
		if agreement > 0 && root == "timesheetmonth" && len(p) == 3 && !s.Allows(agreement, "timesheet") {
			var trim func(any)
			trim = func(v any) {
				switch x := v.(type) {
				case []any:
					for _, item := range x {
						trim(item)
					}
				case map[string]any:
					for k := range x {
						if k != "ID" && k != "month" && k != "year" && k != "agreement_id" {
							delete(x, k)
						}
					}
				}
			}
			trim(value)
		}
		if agreement > 0 && root == "warehouse" && !s.Allows(agreement, "warehouse") {
			if rows, ok := value.([]any); ok {
				for _, v := range rows {
					if row, ok := v.(map[string]any); ok {
						for k := range row {
							switch k {
							case "ID", "agreement_id", "workshop_id", "name", "unit_id", "is_contractor", "nomenclature_number", "unit_price_kopecks":
							default:
								delete(row, k)
							}
						}
					}
				}
			}
		}
		w.Header().Del("Content-Length")
		w.WriteHeader(out.status)
		json.NewEncoder(w).Encode(value)
		return
	}
	w.WriteHeader(out.status)
	w.Write(out.body.Bytes())
}

// Сокращаем только кадровые карточки, включая вложенные в ответы других разделов.
func projectEmployeeCards(value any, rights access.EmployeePermissions) {
	switch v := value.(type) {
	case []any:
		for _, x := range v {
			projectEmployeeCards(x, rights)
		}
	case map[string]any:
		if _, card := v["pasport_number"]; card {
			delete(v, "salary_rate")
			delete(v, "monthly_salary_kopecks")
			if !rights.ViewEmployees {
				for k := range v {
					switch k {
					case "ID", "name", "surname", "middle_name", "status", "agreement_id", "dismissal_date", "is_itr":
					default:
						delete(v, k)
					}
				}
			}
		}
		for _, x := range v {
			projectEmployeeCards(x, rights)
		}
	}
}
func filterAccessJSON(v any, kind string, a uint, s access.Snapshot) any {
	switch x := v.(type) {
	case []any:
		rows := []any{}
		for _, item := range x {
			if clean := filterAccessJSON(item, kind, a, s); clean != nil {
				rows = append(rows, clean)
			}
		}
		return rows
	case map[string]any:
		section := kind
		switch kind {
		case "agreement", "Agreement":
			a = accessNumber(x["ID"])
			section = ""
		case "employee_card", "employees", "EmployeeCard":
			section = ""
		case "estimate", "Estimate", "estimates":
			section = "estimates"
		case "orders", "order", "Order", "order_materials", "dialogs", "dialog", "emails", "attachments":
			section = "orders"
		case "materials":
			section = "estimates"
		case "time_sheets":
			section = "timesheet"
		case "salary_accruals":
			section = "accruals"
		}
		if own := accessNumber(x["agreement_id"]); own > 0 && kind != "employee_card" && kind != "employees" && kind != "EmployeeCard" {
			a = own
		}
		if (kind == "agreement" || kind == "Agreement") && a > 0 && !s.Allows(a, "") {
			return nil
		}
		if access.Valid(section) && a > 0 && !s.Allows(a, section) {
			return nil
		}
		table := ""
		switch kind {
		case "materials":
			table = "materials"
		case "emails":
			table = "emails"
		case "dialogs", "dialog":
			table = "dialogs"
		case "order_materials":
			table = "order_materials"
		}
		if table != "" {
			if id := accessNumber(x["ID"]); id > 0 {
				owner, e := resourceAgreement(table, id)
				if e != nil {
					return nil
				}
				if owner > 0 && !s.Allows(owner, section) {
					return nil
				}
			}
		}
		if kind == "attachments" {
			if id := accessNumber(x["ID"]); id > 0 {
				ids, e := attachmentAgreements(id)
				if e != nil {
					return nil
				}
				for _, owner := range ids {
					if !s.Allows(owner, "orders") {
						return nil
					}
				}
			}
		}
		// Заказ использует название и единицу материала; стоимость сметы остаётся в разделе смет.
		if kind == "order-source-material" {
			if id := accessNumber(x["ID"]); id > 0 {
				owner, e := resourceAgreement("materials", id)
				if e != nil {
					return nil
				}
				if owner > 0 && !s.Allows(owner, "estimates") {
					for key := range x {
						if key != "ID" && key != "Name" && key != "TypeUnit" {
							delete(x, key)
						}
					}
				}
			}
		}
		for k, item := range x {
			child := ""
			if access.Valid(k) {
				child = k
			}
			switch k {
			case "agreement", "Agreement":
				child = "agreement"
			case "estimate", "Estimate":
				child = "estimates"
			case "alimonies":
				child = "alimony"
			case "Dialog":
				child = "dialog"
			case "order_materials":
				child = "order_materials"
			case "materials":
				if kind == "orders" || kind == "order" || kind == "Order" {
					child = "order_materials"
				} else if kind == "order_materials" {
					child = "order-source-material"
				}
			case "orders", "order", "Order":
				child = "orders"
			case "tools", "expenses", "salary_accruals", "time_sheets", "emails", "attachments", "dialog", "dialogs", "employee_card", "employees", "EmployeeCard":
				child = k
			}
			// Материалы нарядов — часть наряда; связь со сметой отдельно фильтруется выше.
			x[k] = filterAccessJSON(item, child, a, s)
		}
		return x
	}
	return v
}

// --------- конец нового кода chat
