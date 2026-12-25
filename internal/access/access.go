// --------- новый код chat: персональный доступ к договорам и разделам (BRM-1).
package access

import (
	"context"
	"encoding/json"
	"fmt"
	"gorm.io/gorm"
	"strings"
)

type journalKey struct{}

func WithJournal(ctx context.Context, rows []Grant) context.Context {
	raw, _ := json.Marshal(rows)
	return context.WithValue(ctx, journalKey{}, string(raw))
}
func Journal(ctx context.Context) string { raw, _ := ctx.Value(journalKey{}).(string); return raw }
func WithUnresolvedJournal(ctx context.Context) context.Context {
	return context.WithValue(ctx, journalKey{}, "")
}

// Старые записи не содержали владельца: они видны только при полном доступе.
func WithFinanceJournal(ctx context.Context) context.Context {
	return context.WithValue(ctx, journalKey{}, "finance")
}
func CanReadJournal(db *gorm.DB, raw string) bool {
	if raw == "finance" {
		p, ok := EmployeeRights(db.Statement.Context)
		if !ok || !p.CalendarView || !p.CalendarBalance { return false }
		raw = ""
	}
	s, restricted := From(db.Statement.Context)
	if !restricted {
		return true
	}
	if raw == "" {
		var ids []uint
		if db.Session(&gorm.Session{NewDB: true}).Table("agreements").Pluck("id", &ids).Error != nil {
			return false
		}
		for _, id := range ids {
			if !s.Allows(id, "") {
				return false
			}
			for _, section := range Sections {
				if !s.Allows(id, section.Key) {
					return false
				}
			}
		}
		return true
	}
	var rows []Grant
	if json.Unmarshal([]byte(raw), &rows) != nil {
		return false
	}
	for _, row := range rows {
		if !s.Allows(row.AgreementID, row.Section) {
			return false
		}
	}
	return true
}

type Section struct {
	Key   string `json:"key"`
	Label string `json:"label"`
}

var Sections = []Section{
	{"work-plan", "План работ"}, {"work-orders", "Книга наряд-заданий"}, {"work-timesheet", "Табель по книге"}, {"work-positions", "Ведомости объёмов"},
	{"warehouse", "Склад"}, {"documents", "Выполнение"}, {"contacts", "Контакты"}, {"files", "Документы договора"}, {"timesheet", "Табель"},
	{"daily-allowance", "Суточные"}, {"accruals", "Начисления"}, {"advances", "Авансы"}, {"alimony", "Алименты"},
	{"bonuses", "Премии"}, {"penalties", "Штрафы"}, {"debts", "Долги"}, {"expenses", "Расходы"},
	{"orders", "Заказы"}, {"estimates", "Сметы"}, {"tools", "Инструменты"}, {"ppe", "СИЗ"}, {"consumables", "Расходники"}, {"payment", "Выплаты"},
}

type EmployeePermissions struct {
	CalendarView bool `gorm:"not null;default:false" json:"calendar_view"`
	CalendarCreate bool `gorm:"not null;default:false" json:"calendar_create"`
	CalendarEdit bool `gorm:"not null;default:false" json:"calendar_edit"`
	CalendarDelete bool `gorm:"not null;default:false" json:"calendar_delete"`
	CalendarPay bool `gorm:"not null;default:false" json:"calendar_pay"`
	CalendarRepeat bool `gorm:"not null;default:false" json:"calendar_repeat"`
	CalendarManage bool `gorm:"not null;default:false" json:"calendar_manage"`
	CalendarBalance bool `gorm:"not null;default:false" json:"calendar_balance"`
	CreateEmployees    bool `gorm:"not null;default:false" json:"-"`
	EditEmployees      bool `gorm:"not null;default:false" json:"edit_employees"`
	DeleteEmployees    bool `gorm:"not null;default:false" json:"-"`
	ManageUsers        bool `gorm:"not null;default:false" json:"manage_users"`
	EditShiftRates     bool `gorm:"not null;default:false" json:"edit_shift_rates"`
	ApprovePayments    bool `gorm:"not null;default:false" json:"approve_payments"`
	ManageAccess       bool `gorm:"not null;default:false" json:"manage_access"`
	ViewEmployees      bool `gorm:"not null;default:false" json:"view_employees"`
	ViewEmployeeSalary bool `gorm:"not null;default:false" json:"view_employee_salary"`
}

func (p EmployeePermissions) CanManageAccess() bool {
	return p.ManageUsers && p.ManageAccess
}

type employeePermissionsKey struct{}

func WithEmployeePermissions(ctx context.Context, p EmployeePermissions) context.Context {
	return context.WithValue(ctx, employeePermissionsKey{}, p)
}
func EmployeeRights(ctx context.Context) (EmployeePermissions, bool) {
	p, ok := ctx.Value(employeePermissionsKey{}).(EmployeePermissions)
	return p, ok
}

type Policy struct {
	EmployeePermissions `gorm:"embedded"`

	UserID  uint `gorm:"primaryKey;autoIncrement:false" json:"user_id"`
	DenyNew bool `gorm:"not null" json:"deny_new"`
}

func (Policy) TableName() string { return "access_policies" }

type Grant struct {
	UserID      uint   `gorm:"primaryKey;autoIncrement:false" json:"-"`
	AgreementID uint   `gorm:"primaryKey;autoIncrement:false" json:"agreement_id"`
	Section     string `gorm:"primaryKey" json:"section"`
}

func (Grant) TableName() string { return "access_grants" }

type Migration struct {
	ID string `gorm:"primaryKey"`
}

func (Migration) TableName() string { return "access_migrations" }

// Migrate выполняется однократно; триггеры делают создание договора и выдачу прав атомарными.
func Migrate(db *gorm.DB) error {
	return db.Transaction(func(tx *gorm.DB) error {
		if err := tx.AutoMigrate(&Policy{}, &Grant{}, &Migration{}); err != nil {
			return err
		}
		var count int64
		if err := tx.Model(&Migration{}).Where("id = ?", "BRM-1").Count(&count).Error; err != nil {
			return err
		}
		keys := []string{"SELECT '' AS section"}
		for _, s := range Sections {
			if s.Key == "work-plan" || s.Key == "files" {
				continue
			} // Отдельный триггер совместим со старыми базами.
			keys = append(keys, "SELECT '"+s.Key+"'")
		}
		values := strings.Join(keys, " UNION ALL ")
		if count == 0 {
			for _, sql := range []string{
				"INSERT INTO access_policies(user_id,deny_new) SELECT id,0 FROM users",
				"INSERT INTO access_grants(user_id,agreement_id,section) SELECT u.id,a.id,s.section FROM users u CROSS JOIN agreements a CROSS JOIN (" + values + ") s WHERE u.deleted_at IS NULL AND a.deleted_at IS NULL",
				"INSERT INTO access_migrations(id) VALUES ('BRM-1')",
			} {
				if err := tx.Exec(sql).Error; err != nil {
					return err
				}
			}
		}
		var filesMigration int64
		if err := tx.Model(&Migration{}).Where("id=?", "agreement-files").Count(&filesMigration).Error; err != nil {
			return err
		}
		if filesMigration == 0 {
			if err := tx.Exec("INSERT OR IGNORE INTO access_grants(user_id,agreement_id,section) SELECT g.user_id,g.agreement_id,'files' FROM access_grants g JOIN access_policies p ON p.user_id=g.user_id WHERE g.section='' AND ((p.manage_users=1 AND p.manage_access=1) OR ?=0)", count).Error; err != nil {
				return err
			}
			if err := tx.Create(&Migration{ID: "agreement-files"}).Error; err != nil {
				return err
			}
		}
		if err := tx.Exec("CREATE TRIGGER IF NOT EXISTS brm_access_files AFTER INSERT ON agreements BEGIN INSERT OR IGNORE INTO access_grants(user_id,agreement_id,section) SELECT p.user_id,NEW.id,'files' FROM access_policies p JOIN users u ON u.id=p.user_id WHERE p.deny_new=0 AND u.deleted_at IS NULL; END").Error; err != nil {
			return err
		}
		// Начальная настройка плана наследует права на книгу один раз.
		var planMigration int64
		if err := tx.Model(&Migration{}).Where("id=?", "work-plan").Count(&planMigration).Error; err != nil {
			return err
		}
		if planMigration == 0 {
			if err := tx.Exec("INSERT OR IGNORE INTO access_grants(user_id,agreement_id,section) SELECT user_id,agreement_id,'work-plan' FROM access_grants WHERE section='work-orders'").Error; err != nil {
				return err
			}
			if err := tx.Create(&Migration{ID: "work-plan"}).Error; err != nil {
				return err
			}
		}
		if err := tx.Exec("CREATE TRIGGER IF NOT EXISTS brm_access_work_plan AFTER INSERT ON agreements BEGIN INSERT OR IGNORE INTO access_grants(user_id,agreement_id,section) SELECT p.user_id,NEW.id,'work-plan' FROM access_policies p JOIN users u ON u.id=p.user_id WHERE p.deny_new=0 AND u.deleted_at IS NULL; END").Error; err != nil {
			return err
		}
		// Первичная выдача кадровых прав не повторяется при перезапуске.
		var initialized int64
		if err := tx.Model(&Migration{}).Where("id=?", "employee-permissions").Count(&initialized).Error; err != nil {
			return err
		}
		if initialized == 0 {
			if err := tx.Exec("UPDATE access_policies SET view_employees=1, view_employee_salary=1").Error; err != nil {
				return err
			}
			if err := tx.Create(&Migration{ID: "employee-permissions"}).Error; err != nil {
				return err
			}
		}
		// Первичная выдача новых действий не перезаписывает последующие настройки.
		if err := tx.Model(&Migration{}).Where("id=?", "employee-actions").Count(&initialized).Error; err != nil {
			return err
		}
		if initialized == 0 {
			if err := tx.Exec("UPDATE access_policies SET create_employees=1,edit_employees=1,delete_employees=1,manage_access=1 WHERE view_employees=1").Error; err != nil {
				return err
			}
			if err := tx.Create(&Migration{ID: "employee-actions"}).Error; err != nil {
				return err
			}
		}
		// Объединяем старые права без выдачи ранее запрещённых действий.
		if err := tx.Model(&Migration{}).Where("id=?", "employee-list-edit").Count(&initialized).Error; err != nil {
			return err
		}
		if initialized == 0 {
			if err := tx.Exec("UPDATE access_policies SET edit_employees=0, manage_access=0 WHERE NOT (view_employees AND create_employees AND edit_employees AND delete_employees)").Error; err != nil {
				return err
			}
			if err := tx.Create(&Migration{ID: "employee-list-edit"}).Error; err != nil {
				return err
			}
		}
		// Первичная выдача управления учётными записями действующим управляющим правами.
		if err := tx.Model(&Migration{}).Where("id=?", "user-list-edit").Count(&initialized).Error; err != nil {
			return err
		}
		if initialized == 0 {
			if err := tx.Exec("UPDATE access_policies SET manage_users=1 WHERE view_employees AND edit_employees AND manage_access").Error; err != nil {
				return err
			}
			if err := tx.Create(&Migration{ID: "user-list-edit"}).Error; err != nil {
				return err
			}
		}
		for _, sql := range []string{
			"CREATE TRIGGER IF NOT EXISTS brm_access_user AFTER INSERT ON users BEGIN INSERT INTO access_policies(user_id,deny_new) VALUES(NEW.id,1); END",
			"CREATE TRIGGER IF NOT EXISTS brm_access_agreement AFTER INSERT ON agreements BEGIN INSERT INTO access_grants(user_id,agreement_id,section) SELECT p.user_id,NEW.id,s.section FROM access_policies p JOIN users u ON u.id=p.user_id CROSS JOIN (" + values + ") s WHERE p.deny_new=0 AND u.deleted_at IS NULL; END",
		} {
			if err := tx.Exec(sql).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

type Snapshot map[uint]map[string]bool

// новый код chat: BRM-3. Маска отключений договора накладывается поверх сохранённых персональных прав.
var groupSections = [][]string{
	{"timesheet", "daily-allowance", "accruals", "advances", "alimony", "penalties", "expenses", "bonuses", "debts", "payment"},
	{"work-plan", "work-orders", "work-timesheet", "work-positions", "warehouse", "documents"},
	{"contacts", "files"}, {"tools", "ppe", "consumables"}, {"orders"}, {"estimates"},
}

func ValidDisabledGroups(mask uint) bool { return mask < 1<<len(groupSections) }

func Effective(db *gorm.DB, user uint) (Snapshot, error) {
	s, err := Load(db, user)
	if err != nil {
		return nil, err
	}
	var disabled []struct {
		ID             uint
		DisabledGroups uint
	}
	if err = db.Table("agreements").Select("id, disabled_groups").Where("disabled_groups <> 0 AND deleted_at IS NULL").Scan(&disabled).Error; err != nil {
		return nil, err
	}
	for _, a := range disabled {
		for i, sections := range groupSections {
			if a.DisabledGroups&(1<<i) != 0 {
				for _, section := range sections {
					delete(s[a.ID], section)
				}
			}
		}
	}
	return s, nil
}

func Load(db *gorm.DB, user uint) (Snapshot, error) {
	rows := []Grant{}
	if err := db.Where("user_id = ?", user).Find(&rows).Error; err != nil {
		return nil, err
	}
	s := Snapshot{}
	for _, g := range rows {
		if s[g.AgreementID] == nil {
			s[g.AgreementID] = map[string]bool{}
		}
		s[g.AgreementID][g.Section] = true
	}
	return s, nil
}
func (s Snapshot) Allows(id uint, section string) bool {
	return s[id][""] && (section == "" || s[id][section])
}
func (s Snapshot) Any(id uint, sections ...string) bool {
	for _, k := range sections {
		if s.Allows(id, k) {
			return true
		}
	}
	return false
}
func (s Snapshot) IDs(section string) []uint {
	ids := []uint{}
	for id := range s {
		if s.Allows(id, section) {
			ids = append(ids, id)
		}
	}
	return ids
}

type contextKey struct{}

func With(ctx context.Context, s Snapshot) context.Context {
	return context.WithValue(ctx, contextKey{}, s)
}
func From(ctx context.Context) (Snapshot, bool) {
	s, ok := ctx.Value(contextKey{}).(Snapshot)
	return s, ok
}

// Scope ограничивает исходные строки до вычисления сводок и статистики.
func Scope(db *gorm.DB, section, column string) *gorm.DB {
	if s, ok := From(db.Statement.Context); ok {
		return db.Where(column+" IN ?", s.IDs(section))
	}
	return db
}
func Valid(key string) bool {
	for _, s := range Sections {
		if s.Key == key {
			return true
		}
	}
	return false
}

type AgreementSetting struct {
	AgreementID uint     `json:"agreement_id"`
	Enabled     bool     `json:"enabled"`
	Sections    []string `json:"sections"`
}
type Settings struct {
	EmployeePermissions *EmployeePermissions `json:"employee_permissions,omitempty"`
	DenyNew             bool                 `json:"deny_new"`
	Agreements          []AgreementSetting   `json:"agreements"`
}

func Save(db *gorm.DB, user uint, input Settings) error {
	return db.Transaction(func(tx *gorm.DB) error {
		// Сначала блокируем запись политик, затем проверяем и заменяем полный набор в этой транзакции.
		updates := map[string]any{"deny_new": input.DenyNew}
		if p := input.EmployeePermissions; p != nil {
			updates["view_employees"] = p.ViewEmployees
			updates["view_employee_salary"] = p.ViewEmployees && p.ViewEmployeeSalary
			updates["edit_employees"] = p.ViewEmployees && p.EditEmployees
			updates["manage_users"] = p.ManageUsers
			updates["edit_shift_rates"] = p.EditShiftRates
			updates["approve_payments"] = p.ApprovePayments
			updates["calendar_view"] = p.CalendarView
			updates["calendar_create"] = p.CalendarCreate
			updates["calendar_edit"] = p.CalendarEdit
			updates["calendar_delete"] = p.CalendarDelete
			updates["calendar_pay"] = p.CalendarPay
			updates["calendar_repeat"] = p.CalendarRepeat
			updates["calendar_manage"] = p.CalendarManage
			updates["calendar_balance"] = p.CalendarBalance
			updates["manage_access"] = p.CanManageAccess()
		}
		result := tx.Model(&Policy{}).Where("user_id = ?", user).Updates(updates)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return fmt.Errorf("Пользователь не найден")
		}
		rows := []Grant{}
		seen := map[uint]bool{}
		for _, a := range input.Agreements {
			if a.AgreementID == 0 || seen[a.AgreementID] {
				return fmt.Errorf("Повторный или некорректный договор")
			}
			seen[a.AgreementID] = true
			var n int64
			if err := tx.Table("agreements").Where("id=? AND deleted_at IS NULL", a.AgreementID).Count(&n).Error; err != nil {
				return err
			}
			if n != 1 {
				return fmt.Errorf("Договор не найден")
			}
			keys := map[string]bool{}
			for _, k := range a.Sections {
				if !Valid(k) || keys[k] {
					return fmt.Errorf("Некорректный раздел")
				}
				keys[k] = true
			}
			if a.Enabled {
				rows = append(rows, Grant{user, a.AgreementID, ""})
				for k := range keys {
					rows = append(rows, Grant{user, a.AgreementID, k})
				}
			}
		}
		// Новые договоры, созданные после открытия формы, сохраняют выданные при создании права.
		ids := []uint{}
		for id := range seen {
			ids = append(ids, id)
		}
		if len(ids) > 0 {
			if err := tx.Where("user_id=? AND agreement_id IN ?", user, ids).Delete(&Grant{}).Error; err != nil {
				return err
			}
		}
		if len(rows) > 0 {
			return tx.CreateInBatches(&rows, 250).Error
		}
		return nil
	})
}

// --------- конец нового кода chat
