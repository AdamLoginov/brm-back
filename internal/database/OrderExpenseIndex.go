package database

import "gorm.io/gorm"

// AutoMigrate создаёт частичный индекс, но не удаляет старый индекс по всем расходам.
func migrateOrderExpenseIndex(db *gorm.DB) error {
	return db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("CREATE UNIQUE INDEX IF NOT EXISTS idx_order_expense_part ON expenses(order_id, order_part) WHERE deleted_at IS NULL").Error; err != nil {
			return err
		}
		if err := tx.Exec("DROP INDEX IF EXISTS idx_active_order_expense").Error; err != nil {
			return err
		}
		return tx.Exec("DROP INDEX IF EXISTS idx_expenses_order_id").Error
	})
}
