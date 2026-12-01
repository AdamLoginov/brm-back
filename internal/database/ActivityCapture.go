// --------- новый код chat: изменения SQLite на соединении конкретного запроса
package database

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"
)

type ActivityField struct {
	Name, Label string
	Hidden      bool
	Format      string
}

type ActivityTable struct {
	Name, Label string
	Fields      []ActivityField
}

const approvalPaymentFormat = "approval_payment"

// WithActivityCapture закрепляет соединение за обработчиком. Вложенные транзакции
// работают как обычно: SQLite откатывает записи временных триггеров вместе с данными.
func WithActivityCapture(db *gorm.DB, specs []ActivityTable, run func(scoped *gorm.DB) error) error {
	return db.Connection(func(pinned *gorm.DB) (err error) {
		scoped := pinned.Session(&gorm.Session{NewDB: true})
		if err = prepareActivityCapture(scoped, specs); err != nil {
			return err
		}
		defer func() {
			// HTTP-запрос мог быть отменён; его временные данные всё равно нужно убрать.
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			cleanErr := scoped.WithContext(ctx).Exec(`DELETE FROM temp._brm_audit_active; DELETE FROM temp._brm_audit_rows`).Error
			if cleanErr != nil {
				if conn, ok := pinned.Statement.ConnPool.(*sql.Conn); ok {
					_ = conn.Raw(func(any) error { return driver.ErrBadConn })
				}
				err = errors.Join(err, cleanErr)
			}
		}()
		return run(scoped)
	})
}

func prepareActivityCapture(db *gorm.DB, specs []ActivityTable) error {
	encoded, err := json.Marshal(specs)
	if err != nil {
		return err
	}
	signature := fmt.Sprintf("%x", sha256.Sum256(encoded))
	return db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec(`CREATE TEMP TABLE IF NOT EXISTS _brm_audit_config (schema_version INTEGER, signature TEXT);
			CREATE TEMP TABLE IF NOT EXISTS _brm_audit_active (enabled INTEGER);
			CREATE TEMP TABLE IF NOT EXISTS _brm_audit_rows (object TEXT, action TEXT, fields TEXT)`).Error; err != nil {
			return err
		}
		var version int
		if err := tx.Raw("PRAGMA main.schema_version").Scan(&version).Error; err != nil {
			return err
		}
		var cached int
		if err := tx.Raw("SELECT count(*) FROM temp._brm_audit_config WHERE schema_version = ? AND signature = ?", version, signature).Scan(&cached).Error; err != nil {
			return err
		}
		if cached == 0 {
			if err := installActivityTriggers(tx, specs); err != nil {
				return err
			}
			if err := tx.Exec("DELETE FROM temp._brm_audit_config").Error; err != nil {
				return err
			}
			if err := tx.Exec("INSERT INTO temp._brm_audit_config VALUES (?, ?)", version, signature).Error; err != nil {
				return err
			}
		}
		return tx.Exec("DELETE FROM temp._brm_audit_rows; DELETE FROM temp._brm_audit_active; INSERT INTO temp._brm_audit_active VALUES (1)").Error
	})
}

func sqlIdentifier(value string) string { return `"` + strings.ReplaceAll(value, `"`, `""`) + `"` }
func sqlText(value string) string       { return "'" + strings.ReplaceAll(value, "'", "''") + "'" }

func installActivityTriggers(tx *gorm.DB, specs []ActivityTable) error {
	var names []string
	if err := tx.Raw("SELECT name FROM temp.sqlite_schema WHERE type = 'trigger' AND name GLOB '_brm_audit_tr_*'").Scan(&names).Error; err != nil {
		return err
	}
	for _, name := range names {
		if err := tx.Exec("DROP TRIGGER temp." + sqlIdentifier(name)).Error; err != nil {
			return err
		}
	}
	var employeeColumns []string
	if err := tx.Raw("SELECT name FROM pragma_table_info('employee_cards', 'main') WHERE name IN ('id','surname','name','middle_name')").Scan(&employeeColumns).Error; err != nil {
		return err
	}
	for _, table := range specs {
		var columns []string
		if err := tx.Raw("SELECT name FROM pragma_table_info(?, 'main')", table.Name).Scan(&columns).Error; err != nil {
			return err
		}
		if len(columns) == 0 {
			continue
		}
		present := make(map[string]bool, len(columns))
		for _, column := range columns {
			present[column] = true
		}
		fields := make([]ActivityField, 0, len(table.Fields))
		for _, field := range table.Fields {
			if present[field.Name] {
				fields = append(fields, field)
			}
		}
		table.Fields = fields
		id := "rowid"
		if present["id"] {
			id = "id"
		}
		add := func(event, action, condition string) error {
			name := "_brm_audit_tr_" + table.Name + "_" + event + "_" + action
			stmt := "CREATE TEMP TRIGGER " + sqlIdentifier(name) + " AFTER " + event + " ON main." + sqlIdentifier(table.Name) +
				" WHEN EXISTS(SELECT 1 FROM _brm_audit_active) AND (" + condition + ") BEGIN " +
				activityInsertSQL(table, id, action, employeeColumns) + "; END"
			return tx.Exec(stmt).Error
		}
		liveNew, liveOld := "1", "1"
		if present["deleted_at"] {
			liveNew, liveOld = "NEW.deleted_at IS NULL", "OLD.deleted_at IS NULL"
			if err := add("UPDATE", "delete", liveOld+" AND NOT ("+liveNew+")"); err != nil {
				return err
			}
			if err := add("UPDATE", "create", liveNew+" AND NOT ("+liveOld+")"); err != nil {
				return err
			}
		}
		if err := add("INSERT", "create", liveNew); err != nil {
			return err
		}
		if err := add("DELETE", "delete", liveOld); err != nil {
			return err
		}
		if len(fields) > 0 {
			if err := add("UPDATE", "update", liveNew+" AND "+liveOld); err != nil {
				return err
			}
		}
	}
	return nil
}

func activityInsertSQL(table ActivityTable, id, action string, employeeColumns []string) string {
	prefix := "NEW."
	if action == "delete" {
		prefix = "OLD."
	}
	record := activityObjectSQL(table, id, prefix, employeeColumns)
	projections := make([]string, 0, len(table.Fields))
	for _, field := range table.Fields {
		col := sqlIdentifier(field.Name)
		before, after := "NULL", "NULL"
		if !field.Hidden {
			if action != "create" {
				before = activityFieldSQL("OLD."+col, field.Format)
			}
			if action != "delete" {
				after = activityFieldSQL("NEW."+col, field.Format)
			}
		}
		item := "SELECT json_object('label'," + sqlText(field.Label) + ",'before'," + before +
			",'after'," + after + ",'hidden',json('" + strconv.FormatBool(field.Hidden) + "')) AS item"
		if action == "update" {
			oldValue, newValue := "OLD."+col, "NEW."+col
			if field.Format == approvalPaymentFormat {
				oldValue, newValue = before, after
			}
			item += " WHERE " + oldValue + " IS NOT " + newValue
		}
		projections = append(projections, item)
	}
	fields := "'[]'"
	if len(projections) > 0 {
		fields = "(SELECT json_group_array(json(item)) FROM (" + strings.Join(projections, " UNION ALL ") + "))"
	}
	stmt := "INSERT INTO _brm_audit_rows(object, action, fields) SELECT " + record + ", " + sqlText(action) + ", changes FROM (SELECT " + fields + " AS changes)"
	if action == "update" {
		stmt += " WHERE changes <> '[]'"
	}
	return stmt
}

func activityFieldSQL(col, format string) string {
	var display string
	switch format {
	case approvalPaymentFormat:
		// В разделённых старых согласованиях верхний итог относится ко всему
		// табелю. У единственной строки берём выплату именно этому сотруднику.
		// Из снимка возвращается только целое число копеек в пределах int64.
		return "(SELECT " + activityFieldSQL("kopecks", "kopecks") + `
			FROM (SELECT CASE WHEN json_type(doc, path) = 'integer'
				AND typeof(json_extract(doc, path)) = 'integer' THEN json_extract(doc, path) END AS kopecks
			FROM (SELECT doc, CASE json_array_length(doc, '$.accruals') WHEN 1 THEN '$.accruals[0].payment_kopecks'
				ELSE '$.total_payment_kopecks' END AS path
			FROM (SELECT CASE WHEN json_valid(` + col + ") THEN " + col + " END AS doc))))"
	case "bool":
		display = "CASE WHEN " + col + " THEN 'Да' ELSE 'Нет' END"
	case "kopecks", "money", "hundredths", "thousandths":
		scale, pattern := "100", "%02d"
		if format == "thousandths" {
			scale, pattern = "1000", "%03d"
		}
		// Только целочисленная арифметика, в том числе для сумм больше 2^53.
		display = "(CASE WHEN " + col + " < 0 THEN '-' ELSE '' END) || abs(" + col + " / " + scale + ") || ',' || printf('" + pattern + "',abs(" + col + " % " + scale + "))"
		if format == "money" || format == "kopecks" {
			display += " || ' ₽'"
		}
	default:
		return "CAST(" + col + " AS TEXT)"
	}
	return "CASE WHEN " + col + " IS NULL THEN NULL ELSE " + display + " END"
}

// --------- конец нового кода chat
