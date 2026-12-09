// новый код chat: BRM-2, ограничение БД защищает также одновременные запросы.
package database

import "gorm.io/gorm"

func MigrateAgreementOffice(db *gorm.DB) error {
	return db.Transaction(func(tx *gorm.DB) error {
		if !tx.Migrator().HasColumn("agreements", "is_office") {
			if err := tx.Exec("ALTER TABLE agreements ADD COLUMN is_office numeric NOT NULL DEFAULT 0").Error; err != nil {
				return err
			}
		}
		return tx.Exec("CREATE UNIQUE INDEX IF NOT EXISTS agreements_single_office ON agreements(is_office) WHERE is_office=1 AND deleted_at IS NULL").Error
	})
}
