package database

import (
	"slices"
	"strings"
)

// --------- новый код chat: узнаваемая подпись объекта на момент действия
func activityFullNameSQL(prefix string, columns []string) string {
	var parts []string
	for _, column := range []string{"surname", "name", "middle_name"} {
		if slices.Contains(columns, column) {
			parts = append(parts, "coalesce(' ' || nullif(trim("+prefix+sqlIdentifier(column)+"), ''), '')")
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return "nullif(trim(" + strings.Join(parts, " || ") + "), '')"
}

func activityObjectSQL(table ActivityTable, id, prefix string, employeeColumns []string) string {
	caption := sqlText(table.Label+" № ") + " || CAST(" + prefix + sqlIdentifier(id) + " AS TEXT)"
	var columns []string
	for _, field := range table.Fields {
		if !field.Hidden {
			columns = append(columns, field.Name)
		}
	}
	col := func(name string) string { return prefix + sqlIdentifier(name) }
	add := func(part string) {
		if part != "" {
			caption += " || coalesce(' · ' || nullif(trim(" + part + "), ''), '')"
		}
	}
	if table.Name == "employee_cards" {
		add(activityFullNameSQL(prefix, columns))
		return caption
	}
	if slices.Contains(columns, "number") {
		add(col("number"))
	}
	for _, key := range []string{"short_name", "name", "full_name", "document_name", "category_name", "original_name", "file_name", "login", "title"} {
		if slices.Contains(columns, key) {
			if key == "short_name" && slices.Contains(columns, "name") {
				add("coalesce(nullif(trim(" + col(key) + "), ''), " + col("name") + ")")
			} else {
				add(col(key))
			}
			break
		}
	}
	var employees []string
	if slices.Contains(columns, "employee_name") {
		employees = append(employees, "nullif(trim("+col("employee_name")+"), '')")
	}
	if slices.Contains(columns, "employee_card_id") {
		employeeID := col("employee_card_id")
		name := activityFullNameSQL("e.", employeeColumns)
		if slices.Contains(employeeColumns, "id") && name != "" {
			employees = append(employees, "(SELECT "+name+" FROM main.employee_cards AS e WHERE e.id = "+employeeID+")")
		}
		employees = append(employees, "'Карточка сотрудника № ' || nullif("+employeeID+", 0)")
	}
	if len(employees) != 0 {
		add("coalesce(" + strings.Join(employees, ", ") + ", NULL)")
	}
	for _, key := range []string{"date", "expense_date"} {
		if slices.Contains(columns, key) {
			value := col(key)
			add("coalesce(strftime('%d.%m.%Y', substr(" + value + ",1,10)), " + value + ")")
			break
		}
	}
	return caption
}

// --------- конец нового кода chat
