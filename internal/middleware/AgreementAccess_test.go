// новый код chat: проекции совместных API и проверка тела независимо от Content-Type.
package middleware

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"project/internal/access"
	"strings"
	"testing"
)

func TestBRM1SharedProjections(t *testing.T) {
	s := access.Snapshot{1: {"": true, "work-timesheet": true, "advances": true}, 2: {"": true, "expenses": true}}
	project := func(path, body string) map[string]any {
		t.Helper()
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", path, nil)
		writeAccessResponse(w, r, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.Write([]byte(body))
		}, s)
		var data map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &data); err != nil {
			t.Fatal(err)
		}
		return data
	}
	book := project("/api/agreements/1/work-orders/books/1", `{"ID":1,"agreement_id":1,"shifts":[{"employees":[{"employee_name":"Иван"}],"tasks":[{"name":"secret task"}]}]}`)
	shift := book["shifts"].([]any)[0].(map[string]any)
	if shift["tasks"] != nil || len(shift["employees"].([]any)) != 1 {
		t.Fatal("wrong report projection", book)
	}
	refs := project("/api/agreements/1/work-references", `{"units":[],"workshops":[{"ID":1,"statement_signers":{"name":"secret"}}],"blocks":[{"name":"secret block"}],"positions":[],"employees":[{"name":"Иван"}]}`)
	if len(refs["blocks"].([]any)) != 0 || refs["workshops"].([]any)[0].(map[string]any)["statement_signers"] != nil {
		t.Fatal("reference leak", refs)
	}
	// Включённый раздел не удаляется из ответа из-за одинакового префикса API табелей.
	s[1]["accruals"] = true
	accrual := project("/api/agreements/1/timesheetmonth/1/accruals", `{"accruals":[{"employee_name":"Иван","amount_kopecks":10000}],"total_kopecks":10000}`)
	if accrual["total_kopecks"] != float64(10000) {
		t.Fatal("shared month route destroyed accruals", accrual)
	}
	card := project("/api/agreements/1", `{"ID":1,"name":"Первый","expenses":[{"agreement_id":1,"name":"secret"}],"orders":[],"tools":[]}`)
	if len(card["expenses"].([]any)) != 0 {
		t.Fatal("closed section in card", card)
	}
}
func TestBRM1BodyCannotSpoofContentType(t *testing.T) {
	for _, contentType := range []string{"", "application/json", "application/x-www-form-urlencoded", "multipart/form-data"} {
		r := httptest.NewRequest("POST", "/api/agreements/timesheet/create", strings.NewReader(`[{"agreement_id":2}]`))
		r.Header.Set("Content-Type", contentType)
		if err := checkAgreementRequest(r, access.Snapshot{1: {"": true, "timesheet": true}}); err == nil {
			t.Fatalf("bypass with %q", contentType)
		}
	}
}
