// --------- новый код chat: классификация действий и безопасные подписи журнала
package middleware

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDescribeActivity(t *testing.T) {
	tests := []struct{ pattern, url, action, object string }{
		{"POST /api/word-preview", "/api/word-preview", "", ""},
		{"POST /api/word-documents/{id}/copy", "/api/word-documents/4/copy", "create", "Копия документа Word № 4"},
		{"PATCH /api/word-templates/{id}/actions", "/api/word-templates/8/actions", "update", "Настройки шаблона Word № 8"},
		{"PUT /api/agreements/{id}/work-plan", "/api/agreements/7/work-plan", "update", "План работ · договор № 7"},
		{"POST /api/agreements/{id}/work-orders/labels", "/api/agreements/7/work-orders/labels", "update", "Перечень работ · договор № 7"},
		{"POST /api/employeescard/create", "/api/employeescard/create?login=private", "create", "Карточка сотрудника"},
		{"POST /api/employee-specializations/{id}", "/api/employee-specializations/14", "update", "Специализация № 14"},
		{"PATCH /api/agreements/{id}/warehouse/{materialId}", "/api/agreements/7/warehouse/4", "update", "Материал склада № 4 · договор № 7"},
		{"DELETE /api/agreements/{id}/daily-allowance/payments/by-date/{date}", "/api/agreements/7/daily-allowance/payments/by-date/2026-11-30", "delete", "Выдачи суточных за 30.11.2026 · договор № 7"},
		{"POST /api/agreements/{id}/work-references/{kind}/create", "/api/agreements/7/work-references/positions/create", "create", "Позиция · договор № 7"},
		{"DELETE /api/users/delete/{id}", "/api/users/delete/raw-secret", "delete", "Пользователь № —"},
		{"POST /api/order/{id}/pay", "/api/order/9/pay", "update", "Оплата заказа № 9"},
		{"GET /api/emails/read/{id}", "/api/emails/read/1", "update", "Отметка о прочтении письма № 1"},
		{"POST /api/agreements/{id}/work-orders/books/{bookId}/excel/{excelAction}", "/api/agreements/7/work-orders/books/2/excel/confirm", "update", "Импорт журнала в книгу № 2 · договор № 7"},
		{"POST /api/agreements/{id}/work-orders/books/{bookId}/excel/{excelAction}", "/api/agreements/7/work-orders/books/2/excel/preview", "", ""},
		{"POST /api/agreements/{id}/timesheetmonth/{monthId}/accruals/calculate", "/api/agreements/7/timesheetmonth/4/accruals/calculate", "", ""},
		{"POST /api/session/refresh", "/api/session/refresh", "", ""},
		{"GET /api/dashboard", "/api/dashboard", "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.url, func(t *testing.T) {
			mux := http.NewServeMux()
			mux.HandleFunc(tt.pattern, func(_ http.ResponseWriter, r *http.Request) {
				action, object := describeActivity(r)
				if action != tt.action || object != tt.object {
					t.Errorf("got (%q, %q), want (%q, %q)", action, object, tt.action, tt.object)
				}
			})
			method, _, _ := strings.Cut(tt.pattern, " ")
			w := httptest.NewRecorder()
			mux.ServeHTTP(w, httptest.NewRequest(method, tt.url, nil))
			if w.Code != http.StatusOK {
				t.Fatalf("route returned %d", w.Code)
			}
		})
	}
}

// --------- конец нового кода chat
