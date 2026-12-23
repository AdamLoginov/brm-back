// --------- новый код chat: проверки файлового хранилища и миграции
package service

import (
	"errors"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"os"
	"path/filepath"
	"project/internal/models"
	"strings"
	"testing"
)

func storageTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	root := t.TempDir()
	t.Setenv("UPLOAD_ROOT", filepath.Join(root, "uploads"))
	db, err := gorm.Open(sqlite.Open(filepath.Join(root, "test.db")), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	t.Cleanup(func() { sqlDB.Close() })
	if err := db.AutoMigrate(&models.StoredFile{}, &models.EmployeeCard{}, &models.CategoryEmployeeDocument{}, &models.EmployeeDocuments{}, &models.Attachment{}); err != nil {
		t.Fatal(err)
	}
	return db
}
func fixtureEmployee(t *testing.T, db *gorm.DB) (models.EmployeeCard, models.CategoryEmployeeDocument) {
	t.Helper()
	surname := "Иванов"
	employee := models.EmployeeCard{Name: "Иван", Surname: &surname}
	category := models.CategoryEmployeeDocument{CategoryName: "Паспорт"}
	if err := db.Create(&employee).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&category).Error; err != nil {
		t.Fatal(err)
	}
	return employee, category
}

// новый код chat: переименование для нескольких сотрудников, включая откат всей операции.
func TestRenameEmployeeDocumentCategory(t *testing.T) {
	db := storageTestDB(t)
	first, category := fixtureEmployee(t, db)
	second := models.EmployeeCard{Name: "Пётр"}
	if err := db.Create(&second).Error; err != nil {
		t.Fatal(err)
	}
	var docs []*models.EmployeeDocuments
	for _, emp := range []models.EmployeeCard{first, second} {
		batch := &FileStorageBatch{}
		defer batch.Close()
		doc, err := SaveEmployeeDocument(db, batch, emp, category, "пример.pdf", strings.NewReader(emp.Name), 1)
		if err != nil {
			t.Fatal(err)
		}
		batch.Commit()
		docs = append(docs, doc)
	}
	path := docs[1].FilePath
	if err := os.Rename(path, path+".bak"); err != nil {
		t.Fatal(err)
	}
	expiry := true
	if err := RenameEmployeeDocumentCategory(db, category.ID, "Диплом", &expiry); err != nil {
		t.Fatal(err)
	}
	var saved models.CategoryEmployeeDocument
	if err := db.First(&saved, category.ID).Error; err != nil || saved.CategoryName != "Диплом" || !saved.HasExpiry {
		t.Fatal(saved, err)
	}
	// После переименования синхронизация не требует отсутствующий файл.
	batch := &FileStorageBatch{}
	defer batch.Close()
	for _, emp := range []models.EmployeeCard{first, second} {
		if err := SyncEmployeeStorage(db, batch, emp); err != nil {
			t.Fatal(err)
		}
	}
	batch.Commit()
	if err := os.Rename(path+".bak", path); err != nil {
		t.Fatal(err)
	}
	for i, emp := range []models.EmployeeCard{first, second} {
		var doc models.EmployeeDocuments
		if err := db.First(&doc, docs[i].ID).Error; err != nil || doc.CategoryEmployeeDocumentID != category.ID {
			t.Fatal(doc, err)
		}
		location, err := FileLocation(db, doc.StoredFileID, doc.FilePath)
		if err != nil || location != doc.FilePath || location != docs[i].FilePath {
			t.Fatal(location, err)
		}
		content, err := os.ReadFile(location)
		if err != nil || string(content) != emp.Name {
			t.Fatal(string(content), err)
		}
	}
}

func TestStoragePathsAndRollback(t *testing.T) {
	db := storageTestDB(t)
	for _, key := range []string{"../escape", "../../etc/passwd", "..\\escape", ""} {
		if _, err := StoragePath(key); err == nil {
			t.Fatalf("accepted %q", key)
		}
	}
	if got := SafeOriginalName("../../Паспорт:Иванов.pdf"); got != "Паспорт_Иванов.pdf" {
		t.Fatal(got)
	}
	employee, category := fixtureEmployee(t, db)
	batch := &FileStorageBatch{}
	var doc *models.EmployeeDocuments
	err := db.Transaction(func(tx *gorm.DB) error {
		var err error
		doc, err = SaveEmployeeDocument(tx, batch, employee, category, "Паспорт.pdf", strings.NewReader("%PDF-test"), 7)
		if err != nil {
			return err
		}
		return errors.New("rollback")
	})
	batch.Close()
	if err == nil || doc == nil {
		t.Fatal("expected rollback after save", err)
	}
	if _, err := os.Stat(doc.FilePath); !os.IsNotExist(err) {
		t.Fatal("file survived rollback", err)
	}
	var count int64
	db.Model(&models.StoredFile{}).Count(&count)
	if count != 0 {
		t.Fatal("metadata survived rollback")
	}
}

// новый код chat: смена категории сохраняет ссылку и содержимое, коллизия откатывается.
func TestChangeEmployeeDocumentCategory(t *testing.T) {
	db := storageTestDB(t)
	employee, category := fixtureEmployee(t, db)
	photo := models.CategoryEmployeeDocument{CategoryName: "Фото"}
	if err := db.Create(&photo).Error; err != nil {
		t.Fatal(err)
	}
	batch := &FileStorageBatch{}
	defer batch.Close()
	doc, err := UploadEmployeeDocument(db, batch, employee, category, "пример.pdf", strings.NewReader("document"), 1, true)
	if err != nil {
		t.Fatal(err)
	}
	batch.Commit()
	old := doc.FilePath
	if err := db.First(doc, doc.ID).Error; err != nil || !doc.Caution {
		t.Fatal("caution flag missing after upload", err)
	}
	off := false
	if err := UpdateEmployeeDocument(db, doc.ID, category.ID, 1, &off); err != nil {
		t.Fatal(err)
	}
	if err := db.First(doc, doc.ID).Error; err != nil || doc.Caution || doc.FilePath != old {
		t.Fatal("caution change failed", err)
	}
	target, err := StoragePath(EmployeeDocumentKey(employee, photo, *doc))
	if err != nil {
		t.Fatal(err)
	}
	if err = os.MkdirAll(filepath.Dir(target), 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(target, []byte("existing"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = ChangeEmployeeDocumentCategory(db, doc.ID, photo.ID, 1); err == nil {
		t.Fatal("expected collision")
	}
	var saved models.EmployeeDocuments
	if err = db.First(&saved, doc.ID).Error; err != nil || saved.CategoryEmployeeDocumentID != category.ID {
		t.Fatal(saved, err)
	}
	if err = os.Remove(target); err != nil {
		t.Fatal(err)
	}
	if err = ChangeEmployeeDocumentCategory(db, doc.ID, photo.ID, 1); err != nil {
		t.Fatal(err)
	}
	if err = db.First(&saved, doc.ID).Error; err != nil || saved.CategoryEmployeeDocumentID != photo.ID || saved.FilePath != target {
		t.Fatal(saved, err)
	}
	path, err := FileLocation(db, saved.StoredFileID, saved.FilePath)
	if err != nil || path != target {
		t.Fatal(path, err)
	}
	content, err := os.ReadFile(path)
	if err != nil || string(content) != "document" {
		t.Fatal(string(content), err)
	}
	if _, err = os.Stat(old); !os.IsNotExist(err) {
		t.Fatal("old path still exists", err)
	}
}
func TestStorageRenameAndCollision(t *testing.T) {
	db := storageTestDB(t)
	employee, category := fixtureEmployee(t, db)
	batch := &FileStorageBatch{}
	defer batch.Close()
	var doc *models.EmployeeDocuments
	if err := db.Transaction(func(tx *gorm.DB) error {
		var err error
		doc, err = SaveEmployeeDocument(tx, batch, employee, category, "Паспорт.pdf", strings.NewReader("%PDF-test"), 7)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	batch.Commit()
	oldPath := doc.FilePath
	surname := "Петров"
	employee.Surname = &surname
	rename := &FileStorageBatch{}
	defer rename.Close()
	if err := db.Transaction(func(tx *gorm.DB) error { return SyncEmployeeStorage(tx, rename, employee) }); err != nil {
		t.Fatal(err)
	}
	rename.Commit()
	db.First(doc, doc.ID)
	if !strings.Contains(doc.FilePath, "Петров") {
		t.Fatal(doc.FilePath)
	}
	for _, path := range []string{oldPath, doc.FilePath} {
		if _, err := os.Stat(path); err != nil {
			t.Fatal(err)
		}
	}
	var stored models.StoredFile
	db.First(&stored, *doc.StoredFileID)
	if stored.UploadedBy != 7 || len(stored.SHA256) != 64 {
		t.Fatal(stored)
	}
	if err := os.WriteFile(doc.FilePath, []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	surname = "Сидоров"
	employee.Surname = &surname
	failed := &FileStorageBatch{}
	defer failed.Close()
	if err := db.Transaction(func(tx *gorm.DB) error { return SyncEmployeeStorage(tx, failed, employee) }); err == nil {
		t.Fatal("changed file accepted")
	}
}
func TestMigrationPreviewApplyIdempotentAndMissing(t *testing.T) {
	db := storageTestDB(t)
	employee, category := fixtureEmployee(t, db)
	path := filepath.Join(UploadRoot(), "documents", "old.pdf")
	os.MkdirAll(filepath.Dir(path), 0700)
	os.WriteFile(path, []byte("%PDF-legacy"), 0600)
	doc := models.EmployeeDocuments{EmployeeCardID: employee.ID, CategoryEmployeeDocumentID: category.ID, FileName: "Старый паспорт.pdf", FilePath: path}
	if err := db.Create(&doc).Error; err != nil {
		t.Fatal(err)
	}
	missing := models.EmployeeDocuments{EmployeeCardID: employee.ID, FileName: "Нет.pdf", FilePath: filepath.Join(UploadRoot(), "missing.pdf")}
	db.Create(&missing)
	rows, err := MigrateStoredFiles(db, false)
	if err != nil || len(rows) != 2 || rows[0].Status != "ready" || rows[1].Status != "missing" {
		t.Fatal(rows, err)
	}
	var count int64
	db.Model(&models.StoredFile{}).Count(&count)
	if count != 0 {
		t.Fatal("preview mutated DB")
	}
	rows, err = MigrateStoredFiles(db, true)
	if err != nil || rows[0].Status != "migrated" {
		t.Fatal(rows, err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal("original removed", err)
	}
	db.First(&doc, doc.ID)
	resolved, err := FileLocation(db, doc.StoredFileID, doc.FilePath)
	if err != nil || !strings.Contains(resolved, "Иванов") {
		t.Fatal(resolved, err)
	}
	rows, err = MigrateStoredFiles(db, true)
	if err != nil || rows[0].Status != "already_migrated" {
		t.Fatal(rows, err)
	}
	db.Model(&models.StoredFile{}).Count(&count)
	if count != 1 {
		t.Fatal("duplicate metadata")
	}
}

// --------- конец нового кода chat
