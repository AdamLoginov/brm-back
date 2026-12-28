package handlers

import (
	"net/http"
	"project/internal/models"
	"testing"
)

func TestMtrMaterialsSeparateFromConsumables(t *testing.T) {
	db := consumableTestDB(t)
	if err := db.AutoMigrate(&models.MtrMaterial{}, &models.MtrMaterialCategory{}); err != nil {
		t.Fatal(err)
	}
	material := func(h http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			r.Pattern = "POST /api/mtr-materials"
			h(w, r)
		}
	}
	category := `{"name":"Крепёж"}`
	item := `{"name":"Болт","added_date":"2026-12-28","quantity":5,"category_id":1}`
	callConsumable(t, SaveConsumableCategory, "", category, 200)
	callConsumable(t, SaveConsumable, "", item, 200)
	callConsumable(t, material(SaveConsumableCategory), "", category, 200)
	callConsumable(t, material(SaveConsumable), "", item, 200)
	callConsumable(t, material(DeleteConsumableCategory), "1", "", 409)
	callConsumable(t, material(DeleteConsumable), "1", "", 200)
	callConsumable(t, material(DeleteConsumableCategory), "1", "", 200)
	if err := db.First(&models.Consumable{}, 1).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.First(&models.ConsumableCategory{}, 1).Error; err != nil {
		t.Fatal(err)
	}
}
