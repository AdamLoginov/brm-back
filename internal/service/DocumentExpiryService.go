package service

import (
	"errors"
	"fmt"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"log"
	"project/internal/models"
	"time"
)

var ErrDocumentExpiry = errors.New("Укажите дату окончания действия документа")

func documentExpiry(category models.CategoryEmployeeDocument, values []string) (string, error) {
	if !category.HasExpiry {
		return "", nil
	}
	if len(values) == 0 {
		return "", ErrDocumentExpiry
	}
	date, err := time.Parse(time.DateOnly, values[0])
	if err != nil || date.Year() < 1 {
		return "", ErrDocumentExpiry
	}
	return values[0], nil
}

// Новый код chat: пропущенная во время остановки проверка выполняется при запуске.
func RunDocumentExpiryReminders(db *gorm.DB) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		if err := checkDocumentExpiry(db, time.Now()); err != nil {
			log.Printf("Сроки документов: %v", err)
		}
		<-ticker.C
	}
}

// Общий список получателей. Сохраняем исходный ключ для совместимости с уже выбранными пользователями.
const SystemNotificationsKey = "employee_document_expiry"

func SystemNotificationRecipients(db *gorm.DB) (models.SystemNotificationRule, error) {
	rule := models.SystemNotificationRule{Kind: SystemNotificationsKey}
	err := db.First(&rule, "kind = ?", SystemNotificationsKey).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		rule.AllUsers = true
		err = nil
	}
	return rule, err
}

func checkDocumentExpiry(db *gorm.DB, now time.Time) error {
	var docs []models.EmployeeDocuments
	cutoff := now.In(taskTimeZone).AddDate(0, 0, 7).Format(time.DateOnly)
	if err := db.Where("expires_on > '' AND expires_on <= ? AND COALESCE(reminded_for,'') <> expires_on", cutoff).Find(&docs).Error; err != nil {
		return err
	}
	for _, doc := range docs {
		err := db.Transaction(func(tx *gorm.DB) error {
			var users []models.User
			rule, err := SystemNotificationRecipients(tx)
			if err != nil {
				return err
			}
			query := tx.Select("id").Order("id")
			if !rule.AllUsers {
				if len(rule.UserIDs) == 0 {
					return nil
				}
				query = query.Where("id IN ?", rule.UserIDs)
			}
			if err := query.Find(&users).Error; err != nil {
				return err
			}
			if len(users) == 0 {
				return nil
			}
			result := tx.Model(&doc).Where("expires_on = ? AND COALESCE(reminded_for,'') <> expires_on", doc.ExpiresOn).Update("reminded_for", doc.ExpiresOn)
			if result.Error != nil || result.RowsAffected == 0 {
				return result.Error
			}
			var employee models.EmployeeCard
			if err := tx.First(&employee, doc.EmployeeCardID).Error; err != nil {
				if errors.Is(err, gorm.ErrRecordNotFound) {
					return nil
				}
				return err
			}
			var category models.CategoryEmployeeDocument
			if err := tx.First(&category, doc.CategoryEmployeeDocumentID).Error; err != nil {
				if errors.Is(err, gorm.ErrRecordNotFound) {
					return nil
				}
				return err
			}
			date, err := time.Parse(time.DateOnly, doc.ExpiresOn)
			if err != nil {
				return err
			}
			task := models.Task{Message: fmt.Sprintf("У сотрудника %s истекает срок документа «%s». Действителен до %s.", dailyEmployeeName(employee), category.CategoryName, date.Format("02.01.2006")), DueDate: doc.ExpiresOn, Priority: 1, ToUserID: users[0].ID}
			if err := tx.Omit(clause.Associations, "FromUserID").Create(&task).Error; err != nil {
				return err
			}
			if err := saveTaskUsers(tx, &task, users); err != nil {
				return err
			}
			for _, user := range users {
				if err := notifyTask(tx, task, models.User{Login: "Система"}, user.ID, "assigned"); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}
