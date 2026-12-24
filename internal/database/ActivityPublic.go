// --------- новый код chat: пользовательские сведения из журнала, включая прежние записи
package database

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
	"time"

	"project/internal/models"
)

// Эти вспомогательные строки создаются вместе с операцией в основном разделе сайта.
var privateActivityTables = map[string]bool{
	"stored_files": true, "work_order_days": true, "notifications": true,
	"salary_alimony_employee_histories": true, "salary_approval_batches": true, "employee_balances": true,
}

var privateActivityColumns = map[string]bool{
	"password": true, "in_reply_to": true, "file_size": true, "mime_type": true, "mime": true,
	"quantity_hundredths": true, "hours_not_specified": true,
	"hidden_employee_ids": true, "daily_allowance_disabled_ids": true,
}

type publicActivityTable struct {
	name            string
	label           string
	fields          map[string]ActivityField
	employeeCaption bool
}

func publicActivityTables() map[string]publicActivityTable {
	tables := make(map[string]publicActivityTable)
	for _, spec := range ActivityTables() {
		if privateActivityTables[spec.Name] {
			continue
		}
		table := publicActivityTable{name: spec.Name, label: spec.Label, fields: make(map[string]ActivityField)}
		if spec.Name == "employee_cards" {
			table.label = "Сотрудник"
		}
		for _, field := range spec.Fields {
			if field.Name == "employee_card_id" {
				table.employeeCaption = true
			}
			// Старое значение связи было номером строки. Новая подпись справочника
			// появляется только у значения, уже преобразованного в название.
			reference := field.Reference != ""
			if field.Hidden || strings.Contains(field.Label, "№") ||
				!reference && field.Format != "change_only" && (privateActivityColumns[field.Name] || strings.HasSuffix(field.Name, "_id") || strings.HasSuffix(field.Name, "_ids")) {
				continue
			}
			table.fields[field.Label] = field
		}
		tables[spec.Label] = table
	}
	return tables
}

var activityPublicTables = publicActivityTables()
var fallbackEmployeeCaption = regexp.MustCompile(`(^| · )Карточка сотрудника № [0-9]+(?:$| · ([0-9]{2}\.[0-9]{2}\.[0-9]{4})$)`)

func publicActivityObject(raw string) (publicActivityTable, string, bool) {
	entity, remainder, found := strings.Cut(raw, " № ")
	table, ok := activityPublicTables[entity]
	if !found || !ok {
		return publicActivityTable{}, "", false
	}
	id, caption, _ := strings.Cut(remainder, " · ")
	if _, err := strconv.ParseUint(id, 10, 64); err != nil {
		return publicActivityTable{}, "", false
	}
	// В старых заголовках при отсутствии ФИО вместо него писали внутренний номер карточки.
	// Номер позиции, заказа или другого объекта внутри его названия оставляем целиком.
	if table.employeeCaption {
		caption = strings.TrimSuffix(fallbackEmployeeCaption.ReplaceAllString(caption, "${1}${2}"), " · ")
	}
	if caption == "" {
		return table, table.label, true
	}
	return table, table.label + " " + caption, true
}

// PublicActivityHeading принимает только заголовки операций HTTP, составленные из шаблонов маршрутов.
// В пользовательских названиях и значениях эта обработка номеров не используется.
var routeActivityID = regexp.MustCompile(` № (?:[0-9]+|—)`)
var publicRouteHeadings = map[string]bool{
	"Удаление уведомления": true, "Отметка о прочтении уведомления": true, "Отметка о прочтении всех уведомлений": true,
	"Копия документа Word": true, "Настройки шаблона Word": true, "Платёжный календарь": true,
	"Перечень работ": true, "Группа работ в книге": true, "Ставка за смену в табеле": true,
	"Задача": true, "Статус задачи": true, "Работа в книге наряд-заданий": true,
	"Импорт журнала в книгу": true, "Смена книги наряд-заданий": true, "Поступление материала": true,
	"Контакт": true, "Специализация сотрудника": true, "Группа категорий документов": true,
	"Группа категории документов": true, "Документ сотрудника": true, "Контакт поставщика": true,
	"Материал": true, "Импорт материалов из Excel": true, "Категория поставщиков": true, "Оплата заказа": true,
	"Закрепление сотрудника за договором": true, "Запись табеля": true, "Записи табеля": true,
	"Список сотрудников в табеле": true, "Список сотрудников для суточных": true, "Статус штрафа": true,
	"Статус долга": true, "Статус премии": true, "Статус возмещения расхода": true, "Платёж по договору": true,
	"Черновики выплат по табелю": true, "Согласования сотрудников по табелю": true, "Согласование начислений по табелю": true,
	"Средство индивидуальной защиты": true, "Отметка о прочтении письма": true, "Диалог": true,
}

func PublicActivityHeading(raw string) string {
	heading, _, _ := strings.Cut(raw, " · договор № ")
	heading = strings.TrimSuffix(routeActivityID.ReplaceAllString(heading, ""), ", запись")
	if table, ok := activityPublicTables[heading]; ok {
		return table.label
	}
	if publicRouteHeadings[heading] {
		return heading
	}
	if date, ok := strings.CutPrefix(heading, "Выдачи суточных за "); ok {
		if _, err := time.Parse("02.01.2006", date); err == nil {
			return heading
		}
	}
	return ""
}

var publicActivityOptions = map[string]map[string]string{
	"expenses.account":        {"none": "Не указан", "employee": "Личный", "company": "Компании"},
	"salary_debts.side":       {"employee": "Сотрудник", "company": "Компания"},
	"salary_penalties.status": {"active": "Актуален", "closed": "Закрыт", "forgiven": "Прощён"},
	"ppes.category":           {"summer": "Летняя", "winter": "Зимняя", "demiseason": "Демисезонная"},
	"payments.flag":           {"advance": "Аванс", "bonus": "Премия", "fine": "Штраф"},
}

func publicActivityValue(table string, field ActivityField, value *string) *string {
	if field.Format == "change_only" && value != nil && *value != "Изменено" {
		return nil
	}
	if value == nil || strings.TrimSpace(*value) == "" {
		return nil
	}
	if options := publicActivityOptions[table+"."+field.Name]; options != nil {
		label, found := options[*value]
		if !found {
			return nil
		}
		return &label
	}
	switch field.Name {
	case "phones", "emails":
		var values []string
		if json.Unmarshal([]byte(*value), &values) != nil || len(values) == 0 {
			return nil
		}
		display := strings.Join(values, ", ")
		return &display
	case "statement_signers":
		var signers models.WorkshopStatementSigners
		if json.Unmarshal([]byte(*value), &signers) != nil {
			return nil
		}
		parts := make([]string, 0, len(signers.Signers)+1)
		name := func(s models.StatementSigner) string {
			return strings.Trim(strings.TrimSpace(s.Position)+" — "+strings.TrimSpace(s.Name), " —")
		}
		if approver := name(signers.Approver); approver != "" {
			parts = append(parts, "Утверждает — "+approver)
		}
		for _, signer := range signers.Signers {
			if text := name(signer); text != "" {
				parts = append(parts, text)
			}
		}
		if len(parts) == 0 {
			return nil
		}
		display := strings.Join(parts, "\n")
		return &display
	}
	return value
}

func PublicActivityChange(change models.ActivityChange) (models.ActivityChange, bool) {
	table, object, known := publicActivityObject(change.Object)
	if !known || (change.Action != "create" && change.Action != "update" && change.Action != "delete") {
		return models.ActivityChange{}, false
	}
	change.Object = object
	fields := make([]models.ActivityFieldChange, 0, len(change.Fields))
	for _, field := range change.Fields {
		spec, ok := table.fields[field.Label]
		if !ok || field.Hidden {
			continue
		}
		field.Before = publicActivityValue(table.name, spec, field.Before)
		field.After = publicActivityValue(table.name, spec, field.After)
		// В полной записи или при переключении статуса известно, какие поля показывала форма.
		var condition, expected string
		switch table.name + "." + spec.Name {
		case "employee_cards.employment_order_number", "employee_cards.employment_order_date", "employee_cards.monthly_salary_kopecks":
			condition, expected = "Устроен официально", "Да"
		case "employee_cards.dismissal_date":
			condition, expected = "Сотрудник уволен", "Да"
		case "expenses.is_reimbursed":
			condition, expected = "Счёт", "employee"
		}
		if condition != "" {
			confirmed := false
			for _, control := range change.Fields {
				if control.Label == condition && !control.Hidden {
					confirmed = true
					if control.Before == nil || *control.Before != expected {
						field.Before = nil
					}
					if control.After == nil || *control.After != expected {
						field.After = nil
					}
					break
				}
			}
			if !confirmed {
				continue // Для старого частичного изменения состояние переключателя неизвестно.
			}
		}
		if field.Before == nil && field.After == nil || field.Before != nil && field.After != nil && *field.Before == *field.After {
			continue
		}
		fields = append(fields, field)
	}
	change.Fields = fields
	return change, len(fields) > 0
}

// --------- конец нового кода chat
