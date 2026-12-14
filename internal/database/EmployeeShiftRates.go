package database

import "gorm.io/gorm"

// Фиксируем ставки существующих табелей один раз. В следующих табелях ставка
// назначается в момент включения сотрудника, в том числе при копировании списка.
func migrateEmployeeShiftRates(db *gorm.DB) error {
	return db.Transaction(func(tx *gorm.DB) error {
		return tx.Exec(`
UPDATE time_sheet_months SET employee_shift_rates = (
 SELECT json_group_object(e.id, coalesce(e.salary_rate,'0'))
 FROM timesheet_month_employees j JOIN employee_cards e ON e.id=j.employee_card_id
 WHERE j.time_sheet_month_id=time_sheet_months.id
) WHERE employee_shift_rates IS NULL OR employee_shift_rates='null';
CREATE TRIGGER IF NOT EXISTS brm_initial_employee_shift_rate AFTER INSERT ON timesheet_month_employees
BEGIN
 UPDATE time_sheet_months
 SET employee_shift_rates=json_set(coalesce(nullif(employee_shift_rates,'null'),'{}'), '$."'||NEW.employee_card_id||'"', coalesce((
   SELECT json_extract(prev.employee_shift_rates,'$."'||NEW.employee_card_id||'"')
   FROM time_sheet_months prev
   WHERE prev.agreement_id=time_sheet_months.agreement_id AND prev.deleted_at IS NULL
     AND (prev.year,prev.month)<(time_sheet_months.year,time_sheet_months.month)
     AND json_extract(prev.employee_shift_rates,'$."'||NEW.employee_card_id||'"') IS NOT NULL
   ORDER BY prev.year DESC,prev.month DESC,prev.id DESC LIMIT 1
 ),(SELECT salary_rate FROM employee_cards WHERE id=NEW.employee_card_id),'0'))
 WHERE id=NEW.time_sheet_month_id AND json_extract(employee_shift_rates,'$."'||NEW.employee_card_id||'"') IS NULL;
END;`).Error
	})
}
