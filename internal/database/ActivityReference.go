// --------- новый код chat: выбранные записи справочников в журнале действий
package database

import (
	"slices"

	"gorm.io/gorm"
)

func activityTableColumns(tx *gorm.DB) (map[string][]string, error) {
	var rows []struct{ TableName, ColumnName string }
	err := tx.Raw(`SELECT t.name AS table_name, c.name AS column_name
		FROM main.sqlite_schema AS t, pragma_table_info(t.name, 'main') AS c
		WHERE t.type = 'table'`).Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	schema := make(map[string][]string)
	for _, row := range rows {
		schema[row.TableName] = append(schema[row.TableName], row.ColumnName)
	}
	return schema, nil
}

func activityValueSQL(col string, field ActivityField, schema map[string][]string) string {
	// новый код chat: журнал сохраняет читаемое содержимое снимков документов.
	if value := documentActivitySQL(col, field.Format, schema); value != "" {
		return value
	}
	if field.Reference == "" {
		return activityFieldSQL(col, field.Format)
	}
	columns := schema[field.Reference]
	if !slices.Contains(columns, "id") {
		return "NULL"
	}
	// Все выражения строятся из перечисленных бизнес-полей. Если справочник
	// или подпись отсутствуют, числовой ключ никогда не подставляется.
	value := func(column string) string {
		if !slices.Contains(columns, column) {
			return "NULL"
		}
		return "nullif(trim(r." + sqlIdentifier(column) + "), '')"
	}
	label := value("name")
	switch field.Reference {
	case "employee_cards":
		label = activityFullNameSQL("r.", columns)
		if label == "" {
			return "NULL"
		}
	case "users":
		label = value("login")
		employees := schema["employee_cards"]
		fullName := activityFullNameSQL("e.", employees)
		if slices.Contains(columns, "employee_card_id") && slices.Contains(employees, "id") && fullName != "" {
			label = "coalesce((SELECT " + fullName + " FROM main.employee_cards AS e WHERE e.id = r.employee_card_id), " + label + ")"
		}
	case "agreements":
		label = "coalesce(" + value("short_name") + ", " + label + ", " + value("number") + ")"
	case "agreement_work_positions":
		label = "coalesce(" + value("number") + ", " + label + ")"
	case "category_employee_documents":
		label = value("category_name")
	case "manager_cards":
		label = value("full_name")
	case "tasks":
		label = value("message")
	}
	table := "main." + sqlIdentifier(field.Reference)
	if field.Format == "reference_list" {
		// В старых табелях встречается пустой список и NULL. Удалённые карточки
		// без сохранённого имени пропускаются.
		return "(SELECT group_concat(person, ', ') FROM (SELECT " + label + " AS person " +
			"FROM json_each(CASE WHEN json_valid(" + col + ") THEN " + col + " END) AS j " +
			"JOIN " + table + " AS r ON r.id = j.value WHERE j.type = 'integer' ORDER BY j.key))"
	}
	return "(SELECT " + label + " FROM " + table + " AS r WHERE r.id = " + col + ")"
}

// --------- конец нового кода chat
