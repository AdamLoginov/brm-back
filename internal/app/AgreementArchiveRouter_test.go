package app

import (
	"bytes"
	"fmt"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"mime/multipart"
	"net/http/httptest"
	"path/filepath"
	"project/internal/config"
	"project/internal/database"
	"project/internal/handlers"
	"project/internal/models"
	"strings"
	"testing"
)

func TestAgreementArchiveRoutes(t *testing.T) {
	t.Setenv("UPLOAD_ROOT", t.TempDir())
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "archive.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	prev, key := database.DB, config.JWTKey
	database.DB, config.JWTKey = db, []byte("archive-test")
	t.Cleanup(func() { database.DB, config.JWTKey = prev, key; conn, _ := db.DB(); conn.Close() })
	prepareAccessRouterTest(t)
	if err = db.AutoMigrate(&models.AgreementFileCategory{}, &models.AgreementFile{}, &models.AgreementFileVersion{}, &models.StoredFile{}); err != nil {
		t.Fatal(err)
	}
	db.Create(&models.Agreement{Name: "Первый"})
	db.Create(&models.Agreement{Name: "Второй"})
	db.Exec("DELETE FROM access_grants WHERE agreement_id=2 AND section='files'")
	router := NewRouter()
	token, err := handlers.GenerateToken(1, "legacy-test")
	if err != nil {
		t.Fatal(err)
	}
	call := func(method, path, body string, want int) string {
		t.Helper()
		r := httptest.NewRequest(method, "/api/agreements/"+path, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+token)
		if strings.HasSuffix(path, "upload") {
			var b bytes.Buffer
			writer := multipart.NewWriter(&b)
			writer.WriteField("name", "Test.txt")
			p, _ := writer.CreateFormFile("file", "Test.txt")
			p.Write([]byte("test"))
			writer.Close()
			r = httptest.NewRequest(method, "/api/agreements/"+path, &b)
			r.Header.Set("Authorization", "Bearer "+token)
			r.Header.Set("Content-Type", writer.FormDataContentType())
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %d: %s", path, w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	call("POST", "1/files/upload", "", 200)
	call("GET", "2/files", "", 403)
	call("GET", "2/files/1/versions/1/download", "", 403)
	call("PATCH", "1/files/1", `{"Name":"Edited.txt"}`, 200)
	if data := call("GET", "1/files", "", 200); !strings.Contains(data, "Edited.txt") {
		t.Fatal(data)
	}
	if data := call("GET", "1/files/1/versions/1/download", "", 200); data != "test" {
		t.Fatal(data)
	}
	var logs []models.ActivityLog
	if err = db.Find(&logs).Error; err != nil || len(logs) < 2 {
		t.Fatalf("logs: %v %+v", err, logs)
	}
	var changes []models.ActivityChange
	db.Find(&changes)
	if !strings.Contains(fmt.Sprint(changes), "Edited.txt") {
		t.Fatalf("missing edit: %+v", changes)
	}
}
