// новый код chat: старые настройки копируются только в существующие цеха своего договора.
package database

import (
	"testing"

	"project/internal/models"
)

func TestWorkshopActSignersMigration(t *testing.T) {
	db := activityTestDB(t)
	if err := db.AutoMigrate(&models.ActSignerSettings{}, &models.AgreementWorkshop{}); err != nil {
		t.Fatal(err)
	}
	legacy := models.ActSignerSettings{AgreementID: 1, Signatures: models.ActSignatures{Passed: []models.StatementSigner{{Name: "Иванов"}}}}
	if err := db.Create(&legacy).Error; err != nil {
		t.Fatal(err)
	}
	shops := []models.AgreementWorkshop{{AgreementID: 1, NameKey: "1"}, {AgreementID: 1, NameKey: "2"}, {AgreementID: 2, NameKey: "1"}}
	if err := db.Create(&shops).Error; err != nil {
		t.Fatal(err)
	}
	if err := migrateWorkshopActSigners(db); err != nil {
		t.Fatal(err)
	}
	for i, shop := range shops {
		var saved models.AgreementWorkshop
		if err := db.First(&saved, shop.ID).Error; err != nil {
			t.Fatal(err)
		}
		if i < 2 && (saved.ActSigners == nil || len(saved.ActSigners.Passed) != 1 || saved.ActSigners.Passed[0].Name != "Иванов") {
			t.Fatal(saved)
		}
		if i == 2 && saved.ActSigners != nil {
			t.Fatal("Подписи из другого договора")
		}
	}
	if err := db.Model(&shops[0]).UpdateColumn("act_signers", nil).Error; err != nil {
		t.Fatal(err)
	}
	if err := migrateWorkshopActSigners(db); err != nil {
		t.Fatal(err)
	}
	var saved models.AgreementWorkshop
	if err := db.First(&saved, shops[0].ID).Error; err != nil || saved.ActSigners != nil {
		t.Fatal(saved, err)
	}
}
