// новый код chat: прежние сценарии маршрутов запускаются как существующий пользователь после миграции.
package app

import (
	"project/internal/access"
	"project/internal/database"
	"project/internal/models"
	"testing"
)

func prepareAccessRouterTest(t *testing.T) {
	t.Helper()
	db := database.DB
	if err := db.AutoMigrate(&models.User{}, &models.Agreement{}, &models.ActivityLog{}, &models.ActivityChange{}, &models.Order{}, &models.Dialog{}, &models.Email{}, &models.Attachment{}); err != nil {
		t.Fatal(err)
	}
	var count int64
	db.Model(&models.User{}).Count(&count)
	if count == 0 && t.Name() != "TestActivityLogRoutes" {
		if err := db.Create(&models.User{Login: "legacy-test"}).Error; err != nil {
			t.Fatal(err)
		}
	}
	if db.Migrator().HasTable(&models.Tool{}) {
		var ids []uint
		db.Model(&models.Tool{}).Distinct().Pluck("agreement_id", &ids)
		for _, id := range ids {
			if id == 0 {
				continue
			}
			var a models.Agreement
			if db.First(&a, id).Error != nil {
				a.ID = id
				a.Name = "Договор теста"
				if err := db.Create(&a).Error; err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	if err := access.Migrate(db); err != nil {
		t.Fatal(err)
	}
}
