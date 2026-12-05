// новый код chat: переход со старого склада с сохранением идентификаторов карточек
package database

import (
	"project/internal/models"
	"testing"
)

func TestWarehouseOwnershipMigration(t *testing.T) {
	db := activityTestDB(t)
	if err := db.Exec(`CREATE TABLE warehouse_materials(id integer primary key, workshop_id integer, name text, name_key text);
		CREATE UNIQUE INDEX warehouse_material_name ON warehouse_materials(workshop_id,name_key);
		INSERT INTO warehouse_materials VALUES(42,1,'Труба','труба')`).Error; err != nil {
		t.Fatal(err)
	}
	if err := migrateWarehouseOwnership(db); err != nil {
		t.Fatal(err)
	}
	var customer models.WarehouseMaterial
	if err := db.First(&customer, 42).Error; err != nil || customer.IsContractor {
		t.Fatal(customer, err)
	}
	other := customer
	other.ID, other.IsContractor = 0, true
	if err := db.Create(&other).Error; err != nil {
		t.Fatal(err)
	}
	if err := migrateWarehouseOwnership(db); err != nil {
		t.Fatal(err)
	}
	other.ID = 0
	if err := db.Create(&other).Error; err == nil {
		t.Fatal("Разрешён дубликат материала подрядчика")
	}
}
