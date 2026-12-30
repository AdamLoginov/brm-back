package database

import (
	"project/internal/access" // новый код chat: BRM-1
	"project/internal/models"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

var DB *gorm.DB

func InitDB() {
	var err error

	DB, err = gorm.Open(sqlite.Open("test.db"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Warn),
	})

	if err != nil {
		panic("не удалось подключиться к базе данных")
	}

	// новый код chat: заполняем известную дату только при добавлении колонки.
	if DB.Migrator().HasTable(&models.Agreement{}) && !DB.Migrator().HasColumn(&models.Agreement{}, "ContractDate") {
		if err := DB.Transaction(func(tx *gorm.DB) error {
			if err := tx.Migrator().AddColumn(&models.Agreement{}, "ContractDate"); err != nil {
				return err
			}
			return tx.Model(&models.Agreement{}).Where("trim(number) IN ?", []string{"100-10-05/53230", "100-10-05/53230 от 22.06.2026г."}).UpdateColumn("contract_date", "2026-06-22").Error
		}); err != nil {
			panic(err)
		}
	}
	// новый код chat: удаляем только устаревшие суммы алиментов за табель
	if err := migrateEmployeeAlimony(DB); err != nil {
		panic(err)
	}
	if err := DB.AutoMigrate(&models.ActivityLog{}, &models.ActivityChange{}); err != nil { // новый код chat: таблицы журнала до обработки запросов
		panic(err)
	}
	// новый код chat: сначала создаём новое ограничение, затем снимаем старое в той же транзакции.
	if err := migrateWarehouseOwnership(DB); err != nil {
		panic(err)
	}
	DB.AutoMigrate(
		&models.DashboardLayout{},
		&models.TransferAct{}, &models.TransferActLink{}, &models.TransferSignerSettings{}, // новый код chat
		&models.CompletedWorkAct{}, &models.ActSignerSettings{}, // новый код chat
		&models.WorkStatementDocument{},                                                                                       // новый код chat: снимки ведомостей
		&models.MeasurementUnit{}, &models.AgreementWorkshop{}, &models.AgreementWorkBlock{}, &models.AgreementWorkPosition{}, // новый код chat
		&models.WorkPlan{}, &models.WorkOrderBook{}, &models.WorkOrderDay{}, &models.WorkOrderShift{}, &models.WorkOrderGuest{}, &models.WorkOrderEmployee{}, &models.WorkOrderTask{}, // новый код chat
		&models.WarehouseReceipt{}, &models.WorkOrderMaterial{}, // новый код chat
		&models.WordTemplate{},
		&models.Company{},
		&models.FinAccount{}, &models.FinCategory{}, &models.FinPlan{}, &models.FinSeries{},
		&models.FinException{}, &models.FinPayment{}, &models.FinAdjustment{}, &models.FinFile{},
		&models.WordDocument{},
		&models.WordPhoto{},
		&models.WordPhotoLink{},
		&models.StoredFile{}, // новый код chat: реестр файлов
		&models.SystemNotificationRule{},
		&models.Notification{},                         // новый код chat: уведомления задач
		&models.SalaryApprovalBatch{},                  // новый код chat: идемпотентное применение выбора
		&models.SalaryAlimony{},                        // новый код chat: суммы алиментов
		&models.SalaryPaymentDraft{},                   // --------- новый код chat: индивидуальные выплаты и согласования
		&models.SalaryDebt{}, &models.SalaryApproval{}, // новый код chat: долги и согласования
		&models.SalaryBonus{}, // новый код chat: премии за месяц
		&models.Agreement{},
		&models.AgreementContact{}, // новый код chat: контакты контрагента
		&models.EmployeeCard{},
		&models.EmployeeSpecialization{}, // новый код chat: справочник специализаций
		&models.EmployeeBalance{},
		&models.EmployeeDocuments{},
		&models.CategoryEmployeeDocument{},
		&models.EmployeeDocumentGroup{}, // новый код chat
		&models.User{},
		&models.Materials{},
		&models.Suplers{},
		&models.ManagerCard{},
		&models.Estimate{},
		&models.Order{},
		&models.OrderMaterial{},
		&models.Email{},
		&models.Dialog{},
		&models.Attachment{},
		&models.Expenses{},
		&models.ExpenseCategory{}, // новый код chat: общие категории расходов
		&models.Tool{},
		&models.Ppe{},                                      // новый код chat: средства индивидуальной защиты
		&models.AgreementFileCategory{}, &models.AgreementFile{}, &models.AgreementFileVersion{},
		&models.Machinery{},
		&models.Consumable{}, &models.ConsumableCategory{}, // новый код chat: расходники МТР
		&models.MtrMaterial{}, &models.MtrMaterialCategory{},
		&models.TimeSheet{},
		&models.TimeSheetMonth{},
		&models.SalaryAccrual{},         // новый код chat: таблица начислений
		&models.SalaryAdvance{},         // новый код chat: таблица авансов
		&models.SalaryPenalty{},         // новый код chat: таблица штрафов
		&models.DailyAllowanceAccrual{}, // новый код chat: начисления суточных
		&models.DailyAllowancePayment{}, // новый код chat: история выдач суточных
		&models.Payment{},
		&models.Task{}, &models.TaskAttachment{}, // новый код chat
	)
	// новый код chat: BRM-2, единственный офис, без назначения по названию.
	if err := DB.Exec(`
CREATE INDEX IF NOT EXISTS idx_sheet_period ON time_sheet_months(agreement_id,year,month) WHERE deleted_at IS NULL;
CREATE TRIGGER IF NOT EXISTS sheet_period_insert BEFORE INSERT ON time_sheet_months
WHEN NEW.deleted_at IS NULL AND EXISTS (SELECT 1 FROM time_sheet_months WHERE agreement_id=NEW.agreement_id AND year=NEW.year AND month=NEW.month AND deleted_at IS NULL)
BEGIN SELECT RAISE(ABORT,'duplicate_timesheet_period'); END;
CREATE TRIGGER IF NOT EXISTS sheet_period_update BEFORE UPDATE OF month,year,agreement_id,deleted_at ON time_sheet_months
WHEN NEW.deleted_at IS NULL AND (NEW.month IS NOT OLD.month OR NEW.year IS NOT OLD.year OR NEW.agreement_id IS NOT OLD.agreement_id OR OLD.deleted_at IS NOT NULL)
AND EXISTS (SELECT 1 FROM time_sheet_months WHERE id<>OLD.id AND agreement_id=NEW.agreement_id AND year=NEW.year AND month=NEW.month AND deleted_at IS NULL)
BEGIN SELECT RAISE(ABORT,'duplicate_timesheet_period'); END;`).Error; err != nil {
		panic(err)
	}
	if err := migrateOrderExpenseIndex(DB); err != nil {
		panic(err)
	}
	if err := MigrateAgreementOffice(DB); err != nil {
		panic(err)
	}
	if err := models.InitPpeSizes(DB); err != nil {
		panic(err)
	}
	if err := models.InitWorkLabels(DB); err != nil {
		panic(err)
	}
	if err := migrateEmployeeShiftRates(DB); err != nil {
		panic(err)
	}
	// новый код chat: однократное открытие существующих договоров.
	if err := access.Migrate(DB); err != nil {
		panic(err)
	}
	// --------- новый код chat: перенос назначений после обновления схемы
	// новый код chat: старый отпуск заменён отсутствием на объекте; суммы не меняются
	if err := DB.Unscoped().Model(&models.TimeSheet{}).Where("status = ?", "О").UpdateColumn("status", "Н").Error; err != nil {
		panic(err)
	}
	if err := migrateTaskAssignees(DB); err != nil {
		panic(err)
	}
	if err := migrateWorkshopActSigners(DB); err != nil {
		panic(err)
	} // новый код chat
}

// новый код chat: сохраняем общие настройки и не перезаписываем настроенные цеха.
func migrateWorkshopActSigners(db *gorm.DB) error {
	return db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec(`UPDATE agreement_workshops AS w SET act_signers=s.signatures
			FROM act_signer_settings AS s WHERE s.agreement_id=w.agreement_id
			AND coalesce(s.migrated,0)=0 AND w.act_signers IS NULL`).Error; err != nil {
			return err
		}
		return tx.Exec("UPDATE act_signer_settings SET migrated=1 WHERE coalesce(migrated,0)=0").Error
	})
}

// --------- новый код chat: повторный запуск не возвращает снятых участников
func migrateWarehouseOwnership(db *gorm.DB) error {
	return db.Transaction(func(tx *gorm.DB) error {
		if err := tx.AutoMigrate(&models.WarehouseMaterial{}); err != nil {
			return err
		}
		return tx.Exec("DROP INDEX IF EXISTS warehouse_material_name").Error
	})
}

func migrateTaskAssignees(db *gorm.DB) error {
	return db.Exec(`INSERT INTO task_assignees (task_id, user_id)
 SELECT tasks.id, tasks.to_user_id FROM tasks
 WHERE tasks.to_user_id > 0
 AND EXISTS (SELECT 1 FROM users WHERE users.id = tasks.to_user_id)
 AND NOT EXISTS (SELECT 1 FROM task_assignees WHERE task_assignees.task_id = tasks.id)`).Error
}

// --------- конец нового кода chat
