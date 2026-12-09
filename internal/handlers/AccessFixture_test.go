// новый код chat: авторизованные тесты обработчиков используют мигрированную схему прав.
package handlers

import (
	"project/internal/access"
	"project/internal/database"
	"project/internal/models"
	"testing"
)

func prepareHandlerAccessTest(t *testing.T) {
	t.Helper()
	db := database.DB
	if err := db.AutoMigrate(&models.User{}, &models.Agreement{}); err != nil {
		t.Fatal(err)
	}
	var count int64
	db.Model(&models.User{}).Count(&count)
	if count == 0 {
		if err := db.Create(&models.User{Login: "test"}).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := access.Migrate(db); err != nil {
		t.Fatal(err)
	}
}
