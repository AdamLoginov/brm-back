// --------- новый код chat: поля, видимость которых зависит от состояния формы
package database

import (
	"slices"
	"strings"
)

type activityCondition struct {
	control string
	value   string // фиксированное SQL-значение из условий интерфейса
}

var activityConditions = map[string]map[string]activityCondition{
	"employee_cards": {
		"monthly_salary_kopecks":  {"officially_employed", "1"},
		"employment_order_number": {"officially_employed", "1"},
		"employment_order_date":   {"officially_employed", "1"},
		"dismissal_date":          {"status", "1"},
	},
	"expenses": {"is_reimbursed": {"account", "'employee'"}},
}

func activityVisibleValue(table ActivityTable, field ActivityField, prefix string, schema map[string][]string) string {
	value := activityValueSQL(prefix+sqlIdentifier(field.Name), field, schema)
	condition, conditional := activityConditions[table.Name][field.Name]
	if !conditional {
		return value
	}
	if !slices.Contains(schema[table.Name], condition.control) {
		return "NULL"
	}
	return "CASE WHEN " + prefix + sqlIdentifier(condition.control) + " = " + condition.value + " THEN " + value + " END"
}

// Сохраняем состояние управляющего переключателя в том же снимке, даже когда
// изменилось только зависимое поле. Оно позволяет проверить обе стороны в истории.
func activityUpdateCondition(table ActivityTable, field ActivityField, before, after string) string {
	col := sqlIdentifier(field.Name)
	if field.Format == approvalPaymentFormat || field.Name == "sheet" || field.Name == "snapshot" || field.Name == "sources" || field.Name == "signatures" { // новый код chat: сравнение видимых полей снимка
		return before + " IS NOT " + after
	}
	changed := []string{"OLD." + col + " IS NOT NEW." + col}
	conditions := activityConditions[table.Name]
	if _, conditional := conditions[field.Name]; conditional {
		changed = append(changed, before+" IS NOT "+after)
	}
	for _, other := range table.Fields {
		if conditions[other.Name].control == field.Name {
			dependent := sqlIdentifier(other.Name)
			changed = append(changed, "OLD."+dependent+" IS NOT NEW."+dependent)
		}
	}
	return strings.Join(changed, " OR ")
}

// --------- конец нового кода chat
