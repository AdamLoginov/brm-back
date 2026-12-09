// --------- новый код chat: журнал сохраняется в транзакции предметной записи
package database

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"time"

	"project/internal/models"

	"gorm.io/gorm"
)

// WithActivityJournal объединяет все изменения обработчика одной записью журнала.
// Значение run сообщает об успехе операции, у которой могло не быть изменений.
func WithActivityJournal(db *gorm.DB, record models.ActivityLog, run func(scoped *gorm.DB) bool) error {
	return WithActivityCapture(db, ActivityTables(), func(scoped *gorm.DB) (err error) {
		if record.CreatedAt.IsZero() {
			record.CreatedAt = db.NowFunc()
		}
		const insertHeader = `INSERT INTO activity_logs(created_at,user_id,user_login,action,object,access_scope)
			SELECT created_at,user_id,user_login,action,object,access_scope FROM _brm_activity_request WHERE log_id IS NULL`
		err = scoped.Transaction(func(tx *gorm.DB) error {
			if err := tx.Exec(`CREATE TEMP TABLE _brm_activity_request
				(log_id INTEGER, created_at DATETIME, user_id INTEGER, user_login TEXT, action TEXT, object TEXT, access_scope TEXT)`).Error; err != nil {
				return err
			}
			if err := tx.Exec(`INSERT INTO temp._brm_activity_request(created_at,user_id,user_login,action,object,access_scope)
				VALUES(?,?,?,?,?,?)`, record.CreatedAt, record.UserID, record.UserLogin, record.Action, record.Object, record.AccessScope).Error; err != nil {
				return err
			}
			// И заголовок, и его временный log_id откатываются вместе с первой
			// изменённой строкой. Следующая транзакция увидит только сохранённый ID.
			return tx.Exec(`CREATE TEMP TRIGGER _brm_activity_persist AFTER INSERT ON temp._brm_audit_rows BEGIN
				` + insertHeader + `;
				UPDATE _brm_activity_request SET log_id = last_insert_rowid() WHERE log_id IS NULL;
				INSERT INTO activity_changes(activity_log_id,object,action,fields)
					SELECT log_id, NEW.object, NEW.action, NEW.fields FROM _brm_activity_request;
				DELETE FROM _brm_audit_rows WHERE rowid = NEW.rowid;
			END`).Error
		})
		if err != nil {
			return err
		}
		defer func() {
			// Даже при панике и отменённом запросе соединение не может передать
			// следующему запросу автора или триггер завершившейся операции.
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			cleanErr := scoped.WithContext(ctx).Exec(`DROP TRIGGER temp._brm_activity_persist;
				DROP TABLE temp._brm_activity_request`).Error
			if cleanErr != nil {
				if conn, ok := scoped.Statement.ConnPool.(*sql.Conn); ok {
					_ = conn.Raw(func(any) error { return driver.ErrBadConn })
				}
				err = errors.Join(err, cleanErr)
			}
		}()
		if run(scoped) {
			return scoped.Exec(insertHeader).Error
		}
		return nil
	})
}

// --------- конец нового кода chat
