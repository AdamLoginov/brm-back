// --------- новый код chat: действия журнала по зарегистрированным маршрутам приложения
package middleware

import (
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Ключ — шаблон ServeMux. Содержимое форм, query-параметры и произвольные части URL в журнал не передаются.
var activityRoutes = map[string]struct{ action, object string }{
	"POST /api/word-templates":                       {"create", "Шаблон Word"},
	"PUT /api/word-templates/{id}":                   {"update", "Шаблон Word № {id}"},
	"PATCH /api/word-templates/{id}/actions":         {"update", "Настройки шаблона Word № {id}"},
	"DELETE /api/word-templates/{id}":                {"delete", "Шаблон Word № {id}"},
	"POST /api/word-documents":                       {"create", "Документ Word"},
	"POST /api/word-documents/{id}/copy":             {"create", "Копия документа Word № {id}"},
	"PUT /api/word-documents/{id}":                   {"update", "Документ Word № {id}"},
	"DELETE /api/word-documents/{id}":                {"delete", "Документ Word № {id}"},
	"PUT /api/agreements/{id}/work-plan":             {"update", "План работ"},
	"POST /api/agreements/{id}/work-orders/labels":   {"update", "Перечень работ"},
	"PUT /api/users/{id}/access":                     {"update", "Права пользователя № {id}"},
	"PUT /api/system/notifications":                  {"update", "Настройки уведомлений"},
	"PUT /api/supplier/{id}":                         {"update", "Поставщик № {id}"},
	"PUT /api/supplier/{id}/manager/{managerId}":     {"update", "Контакт поставщика, запись № {managerId}"},
	"PUT /api/employeescard/document/category/{id}/name": {"update", "Категория документов № {id}"},
	"PUT /api/employeescard/document/reclassify/{id}":    {"update", "Документ сотрудника № {id}"},
	"PUT /api/agreements/{id}/timesheetmonth/{monthId}/accruals/rate": {"update", "Ставка за смену в табеле № {monthId}"},
	"PUT /api/company": {"update", "Компания"},
	"POST /api/payment-calendar": {"update", "Платёжный календарь"},
	"POST /api/agreements/{id}/work-orders/acts/{actId}/refresh": {"update","Акт выполненных работ"}, // новый код chat
	"POST /api/agreements/{id}/work-orders/acts/refresh-all": {"update","Акт выполненных работ"},
	// новый код chat: изменения сохранённых документов договора
	"POST /api/agreements/{id}/work-orders/statement-documents": {"create", "Ведомость объёмов работ"},
	"POST /api/agreements/{id}/work-orders/statement-documents/create-all": {"create", "Ведомость объёмов работ"},
	"POST /api/agreements/{id}/work-orders/statement-documents/refresh-all": {"update", "Ведомость объёмов работ"},
	"POST /api/agreements/{id}/work-orders/statement-documents/{documentId}/refresh": {"update", "Ведомость объёмов работ"},
	"PUT /api/agreements/{id}/work-orders/statement-documents/{documentId}/number": {"update", "Ведомость объёмов работ"},
	"DELETE /api/agreements/{id}/work-orders/statement-documents/{documentId}": {"delete", "Ведомость объёмов работ"},
	"POST /api/agreements/{id}/work-orders/acts": {"create", "Акт выполненных работ"},
	"PUT /api/agreements/{id}/work-orders/acts/{actId}": {"update", "Акт выполненных работ"},
	"DELETE /api/agreements/{id}/work-orders/acts/{actId}": {"delete", "Акт выполненных работ"},
	"PUT /api/agreements/{id}/work-orders/acts/signers": {"update", "Подписанты актов выполненных работ"},
	"POST /api/agreements/{id}/work-orders/transfers": {"create", "Акт приёма-передачи"},
	"PUT /api/agreements/{id}/work-orders/transfers/{transferId}": {"update", "Акт приёма-передачи"},
	"POST /api/agreements/{id}/work-orders/transfers/{transferId}/refresh": {"update", "Акт приёма-передачи"},
	"DELETE /api/agreements/{id}/work-orders/transfers/{transferId}": {"delete", "Акт приёма-передачи"},
	"PUT /api/agreements/{id}/work-orders/transfers/signers": {"update", "Подписанты актов приёма-передачи"},
	"PATCH /api/agreements/{id}/work-orders/books/{bookId}/task-group": {"update", "Группа работ в книге № {bookId}"}, // новый код chat
	"PATCH /api/agreements/{id}/work-orders/tasks/{taskId}":                    {"update", "Работа № {taskId} в книге наряд-заданий"},
	"POST /api/agreements/{id}/work-orders/books/{bookId}/excel/{excelAction}": {"update", "Импорт журнала в книгу № {bookId}"},
	"POST /api/agreements/{id}/work-references/{kind}/create":                  {"create", "{kind}"},
	"PATCH /api/agreements/{id}/work-references/{kind}/{referenceId}":          {"update", "{kind} № {referenceId}"},
	"DELETE /api/agreements/{id}/work-references/{kind}/{referenceId}":         {"delete", "{kind} № {referenceId}"},
	"POST /api/agreements/{id}/work-orders/books/create":                       {"create", "Книга наряд-заданий"},
	"POST /api/agreements/{id}/work-orders/shifts/create":                      {"create", "Смена книги наряд-заданий"},
	"PATCH /api/agreements/{id}/work-orders/shifts/{shiftId}":                  {"update", "Смена № {shiftId} книги наряд-заданий"},
	"DELETE /api/agreements/{id}/work-orders/shifts/{shiftId}":                 {"delete", "Смена № {shiftId} книги наряд-заданий"},
	"POST /api/agreements/{id}/warehouse/create":                               {"create", "Материал склада"},
	"PATCH /api/agreements/{id}/warehouse/{materialId}":                        {"update", "Материал склада № {materialId}"},
	"DELETE /api/agreements/{id}/warehouse/{materialId}":                       {"delete", "Материал склада № {materialId}"},
	"POST /api/agreements/{id}/warehouse/{materialId}/receipts/create":         {"create", "Поступление материала № {materialId}"},
	"PATCH /api/agreements/{id}/warehouse/{materialId}/receipts/{receiptId}":   {"update", "Поступление № {receiptId} материала № {materialId}"},
	"DELETE /api/agreements/{id}/warehouse/{materialId}/usages/{usageId}": {"delete", "Списание материала № {materialId}"}, // новый код chat
	"DELETE /api/agreements/{id}/warehouse/{materialId}/receipts/{receiptId}":  {"delete", "Поступление № {receiptId} материала № {materialId}"},
	"POST /api/agreements/{id}/files/upload": {"create", "Загрузка документа"},
	"PATCH /api/agreements/{id}/files/{fileId}": {"update", "Реквизиты документа"},
	"POST /api/agreements/{id}/files/{fileId}/versions": {"create", "Новая версия документа"},
	"POST /api/agreements/{id}/files/{fileId}/restore": {"update", "Восстановление версии"},
	"POST /api/agreements/{id}/files/move": {"update", "Перемещение документов"},
	"POST /api/agreements/{id}/files/delete": {"delete", "Удаление документов"},
	"POST /api/agreements/{id}/files/categories": {"create", "Категория документов"},
	"PUT /api/agreements/{id}/files/categories/{folderId}": {"update", "Категория документов"},
	"DELETE /api/agreements/{id}/files/categories/{folderId}": {"delete", "Категория документов"},
	"POST /api/agreements/{id}/contacts/create":                                {"create", "Контакт договора"},
	"PATCH /api/agreements/{id}/contacts/{contactId}":                          {"update", "Контакт № {contactId}"},
	"DELETE /api/agreements/{id}/contacts/{contactId}":                         {"delete", "Контакт № {contactId}"},
	"POST /api/employee-specializations":                                       {"create", "Специализация сотрудника"},
	"POST /api/employee-specializations/{id}":                                  {"update", "Специализация № {id}"},
	"DELETE /api/employee-specializations/{id}":                                {"delete", "Специализация № {id}"},
	"POST /api/employeescard/document/groups":                                  {"create", "Группа категорий документов"},
	"PUT /api/employeescard/document/groups/{id}":                              {"update", "Группа категорий документов № {id}"},
	"DELETE /api/employeescard/document/groups/{id}/delete":                    {"delete", "Группа категорий документов № {id}"},
	"PUT /api/employeescard/document/category/{id}/group":                      {"update", "Группа категории документов № {id}"},
	"POST /api/employeescard/document/category/create":                         {"create", "Категория документов"},
	"DELETE /api/employeescard/document/category/{id}/delete":                  {"delete", "Категория документов № {id}"},
	"POST /api/employeescard/create":                                           {"create", "Карточка сотрудника"},
	"POST /api/employeescard/{id}/document/create":                             {"create", "Документ сотрудника № {id}"},
	"POST /api/employeescard/{id}/update":                                      {"update", "Карточка сотрудника № {id}"},
	"DELETE /api/employeescard/document/{id}/delete":                           {"delete", "Документ сотрудника, запись № {id}"},
	"DELETE /api/employeescard/delete/{id}":                                    {"delete", "Карточка сотрудника № {id}"},
	"POST /api/users/create":                                                   {"create", "Пользователь"},
	"POST /api/users/update/{id}":                                              {"update", "Пользователь № {id}"},
	"DELETE /api/users/delete/{id}":                                            {"delete", "Пользователь № {id}"},
	"POST /api/materials/create":                                               {"create", "Материал"},
	"DELETE /api/materials/delete/{id}":                                        {"delete", "Материал № {id}"},
	"POST /api/materials/upload/excel":                                         {"update", "Импорт материалов из Excel"},
	"POST /api/suppliers/categoryes/create":                                    {"create", "Категория поставщиков"},
	"DELETE /api/suppliers/categoryes/{id}":                                    {"delete", "Категория поставщиков № {id}"},
	"POST /api/supplier/create":                                                {"create", "Поставщик"},
	"DELETE /api/supplier/delete/{id}":                                         {"delete", "Поставщик № {id}"},
	"POST /api/supplier/{id}/manager/create":                                   {"create", "Контакт поставщика № {id}"},
	"DELETE /api/supplier/manager/delete/{id}":                                 {"delete", "Контакт поставщика, запись № {id}"},
	"POST /api/order/create":                                                   {"create", "Заказ"},
	"POST /api/order/{id}/pay":                                                 {"update", "Оплата заказа № {id}"},
	"PATCH /api/order/{id}/status":                                             {"update", "Статус заказа № {id}"},
	"DELETE /api/order/{id}":                                                   {"delete", "Заказ № {id}"},
	"POST /api/agreements/orders/{id}/update":                                  {"update", "Заказ № {id}"},
	"POST /api/agreements/orders/{id}/invoice":                                 {"update", "Счёт к заказу № {id}"},
	"POST /api/agreements/employee/{id}/update":                                {"update", "Закрепление сотрудника № {id} за договором"},
	"POST /api/agreements/timesheet/create":                                    {"create", "Запись табеля"},
	"POST /api/agreements/timesheet/update":                                    {"update", "Записи табеля"},
	"DELETE /api/agreements/timesheet/delete":                                  {"delete", "Запись табеля"},
	"PUT /api/agreements/{id}/timesheetmonth/{monthId}/employees":              {"update", "Список сотрудников в табеле № {monthId}"},
	"POST /api/agreements/timesheetmonth/create":                               {"create", "Месячный табель"},
	"POST /api/agreements/timesheetmonth/update":                               {"update", "Месячный табель"},
	"DELETE /api/agreements/timesheetmonth/delete/{id}":                        {"delete", "Месячный табель № {id}"},
	"PUT /api/agreements/{id}/daily-allowance/list":                            {"update", "Список сотрудников для суточных"},
	"POST /api/agreements/{id}/daily-allowance/payments":                       {"create", "Выдача суточных"},
	"PUT /api/agreements/{id}/daily-allowance/payments/{paymentId}":            {"update", "Выдача суточных № {paymentId}"},
	"DELETE /api/agreements/{id}/daily-allowance/payments/{paymentId}":         {"delete", "Выдача суточных № {paymentId}"},
	"DELETE /api/agreements/{id}/daily-allowance/payments/by-date/{date}":      {"delete", "Выдачи суточных за {date}"},
	"POST /api/agreements/{id}/alimony/create":                                 {"create", "Алименты"},
	"POST /api/agreements/{id}/alimony/{alimonyId}/update":                     {"update", "Алименты № {alimonyId}"},
	"DELETE /api/agreements/{id}/alimony/{alimonyId}":                          {"delete", "Алименты № {alimonyId}"},
	"POST /api/agreements/{id}/advances/create":                                {"create", "Аванс"},
	"POST /api/agreements/{id}/advances/{advanceId}/update":                    {"update", "Аванс № {advanceId}"},
	"DELETE /api/agreements/{id}/advances/{advanceId}":                         {"delete", "Аванс № {advanceId}"},
	"POST /api/agreements/{id}/penalties/create":                               {"create", "Штраф"},
	"POST /api/agreements/{id}/penalties/{penaltyId}/update":                   {"update", "Штраф № {penaltyId}"},
	"DELETE /api/agreements/{id}/penalties/{penaltyId}":                        {"delete", "Штраф № {penaltyId}"},
	"PATCH /api/agreements/{id}/penalties/{penaltyId}/status":                  {"update", "Статус штрафа № {penaltyId}"},
	"POST /api/agreements/payments/create":                                     {"create", "Платёж по договору"},
	"POST /api/agreements/{id}/estimates/create":                               {"create", "Смета"},
	"DELETE /api/agreements/estimates/{id}":                                    {"delete", "Смета № {id}"},
	"DELETE /api/agreements/delete/{id}":                                       {"delete", "Договор № {id}"},
	"POST /api/agreements/create":                                              {"create", "Договор"},
	"POST /api/agreements/update/{id}":                                         {"update", "Договор № {id}"},
	"POST /api/expense-categories":                                             {"create", "Категория расходов"},
	"PATCH /api/expense-categories/{id}":                                       {"update", "Категория расходов № {id}"},
	"DELETE /api/expense-categories/{id}":                                      {"delete", "Категория расходов № {id}"},
	"POST /api/agreements/{id}/debts/create":                                   {"create", "Долг"},
	"POST /api/agreements/{id}/debts/{debtId}/update":                          {"update", "Долг № {debtId}"},
	"DELETE /api/agreements/{id}/debts/{debtId}":                               {"delete", "Долг № {debtId}"},
	"PATCH /api/agreements/{id}/debts/{debtId}/status":                         {"update", "Статус долга № {debtId}"},
	"POST /api/agreements/{id}/timesheetmonth/{monthId}/payment-draft":         {"update", "Черновики выплат по табелю № {monthId}"},
	"POST /api/agreements/{id}/timesheetmonth/{monthId}/employee-approvals":    {"update", "Согласования сотрудников по табелю № {monthId}"},
	"POST /api/agreements/{id}/timesheetmonth/{monthId}/approval":              {"create", "Согласование начислений по табелю № {monthId}"},
	"DELETE /api/agreements/{id}/timesheetmonth/{monthId}/approval":            {"delete", "Согласование начислений по табелю № {monthId}"},
	"POST /api/agreements/{id}/bonuses/create":                                 {"create", "Премия"},
	"POST /api/agreements/{id}/bonuses/{bonusId}/update":                       {"update", "Премия № {bonusId}"},
	"DELETE /api/agreements/{id}/bonuses/{bonusId}":                            {"delete", "Премия № {bonusId}"},
	"PATCH /api/agreements/{id}/bonuses/{bonusId}/status":                      {"update", "Статус премии № {bonusId}"},
	"PATCH /api/agreements/{id}/expenses/{expenseId}/status":                   {"update", "Статус возмещения расхода № {expenseId}"},
	"POST /api/agreements/{id}/expenses/create":                                {"create", "Расход"},
	"PATCH /api/agreements/{id}/expenses/{expenseId}":                          {"update", "Расход № {expenseId}"},
	"DELETE /api/expenses/delete/{id}":                                         {"delete", "Расход № {id}"},
	"POST /api/tools/create":                                                   {"create", "Инструмент"},
	"PUT /api/tools/{id}":                                                      {"update", "Инструмент № {id}"},
	"DELETE /api/tools/delete/{id}":                                            {"delete", "Инструмент № {id}"},
	"POST /api/ppe":                                                            {"create", "Средство индивидуальной защиты"},
	"PATCH /api/ppe/used":                                                      {"update", "Перевод СИЗ в Б/У"},
	"PATCH /api/ppe/rename":                                                    {"update", "Изменение группы СИЗ"},
	"PATCH /api/ppe/{id}/assign":                                               {"update", "Закрепление СИЗ № {id}"},
	"PUT /api/ppe/{id}":                                                        {"update", "Средство индивидуальной защиты № {id}"},
	"DELETE /api/ppe/{id}":                                                     {"delete", "Средство индивидуальной защиты № {id}"},
	"POST /api/machinery":                                                      {"create", "Спецтехника"},
	"PUT /api/machinery/{id}":                                                  {"update", "Спецтехника № {id}"},
	"DELETE /api/machinery/{id}":                                               {"delete", "Спецтехника № {id}"},
	"POST /api/consumables":                                                    {"create", "Расходник"},
	"POST /api/mtr-materials":                                                {"create", "Материал"},
	"PUT /api/consumables/{id}":                                                {"update", "Расходник № {id}"},
	"PUT /api/mtr-materials/{id}":                                            {"update", "Материал № {id}"},
	"DELETE /api/consumables/{id}":                                             {"delete", "Расходник № {id}"},
	"DELETE /api/mtr-materials/{id}":                                         {"delete", "Материал № {id}"},
	"POST /api/consumable-categories":                                          {"create", "Категория расходников"},
	"POST /api/mtr-material-categories":                                      {"create", "Категория материалов"},
	"PATCH /api/consumable-categories/{id}":                                    {"update", "Категория расходников № {id}"},
	"PATCH /api/mtr-material-categories/{id}":                                {"update", "Категория материалов № {id}"},
	"DELETE /api/consumable-categories/{id}":                                   {"delete", "Категория расходников № {id}"},
	"DELETE /api/mtr-material-categories/{id}":                               {"delete", "Категория материалов № {id}"},
	"POST /api/dialog/create":                                                  {"create", "Диалог"},
	"POST /api/emails/create":                                                  {"create", "Письмо"},
	"GET /api/emails/read/{id}":                                                {"update", "Отметка о прочтении письма № {id}"},
	"POST /api/notifications/read-all":                                         {"update", "Отметка о прочтении всех уведомлений"},
	"DELETE /api/notifications/{id}":                                           {"delete", "Удаление уведомления № {id}"},
	"POST /api/notifications/{id}/read":                                        {"update", "Отметка о прочтении уведомления № {id}"},
	"POST /api/task/success/{id}":                                              {"update", "Статус задачи № {id}"},
	"POST /api/task/create":                                                    {"create", "Задача"},
	"POST /api/task/update":                                                    {"update", "Задача"},
	"DELETE /api/task/delete/{id}":                                             {"delete", "Задача № {id}"},
}

var activityParam = regexp.MustCompile(`\{([A-Za-z]+)\}`)
var activityReferenceNames = map[string]string{
	"workshops": "Цех",
	"blocks":    "Блок",
	"positions": "Позиция",
	"units":     "Единица измерения",
}

func describeActivity(r *http.Request) (action, object string) {
	route, ok := activityRoutes[r.Pattern]
	if !ok {
		return "", ""
	}
	if strings.Contains(r.Pattern, "{excelAction}") && r.PathValue("excelAction") != "confirm" {
		return "", ""
	}
	object = route.object
	if strings.Contains(r.Pattern, "/agreements/{id}/") {
		object += " · договор № {id}"
	}
	object = activityParam.ReplaceAllStringFunc(object, func(placeholder string) string {
		key := placeholder[1 : len(placeholder)-1]
		value := r.PathValue(key)
		switch key {
		case "kind":
			if label, found := activityReferenceNames[value]; found {
				return label
			}
			return "Запись справочника"
		case "date":
			if date, err := time.Parse(time.DateOnly, value); err == nil {
				return date.Format("02.01.2006")
			}
		default:
			if id, err := strconv.ParseUint(value, 10, 64); err == nil && id > 0 {
				return strconv.FormatUint(id, 10)
			}
		}
		return "—"
	})
	return route.action, object
}

// --------- конец нового кода chat
