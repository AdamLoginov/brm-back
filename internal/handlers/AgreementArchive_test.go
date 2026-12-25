package handlers

import (
	"archive/zip"
	"bytes"
	"fmt"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"io"
	"mime/multipart"
	"net/http/httptest"
	"project/internal/models"
	"strings"
	"testing"
)

func TestAgreementArchiveLifecycle(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("UPLOAD_ROOT", dir)
	open := func() *gorm.DB {
		db, err := gorm.Open(sqlite.Open(dir+"/test.sqlite"), &gorm.Config{})
		if err != nil {
			t.Fatal(err)
		}
		if err = db.AutoMigrate(&models.AgreementFileCategory{}, &models.AgreementFile{}, &models.AgreementFileVersion{}, &models.StoredFile{}, &models.User{}); err != nil {
			t.Fatal(err)
		}
		return db
	}
	a := archiveSession{open(), 1, 1, true}
	a.db.Create(&models.User{Login: "test"})
	call := func(method, path, body string, want int) []byte {
		t.Helper()
		var b bytes.Buffer
		r := httptest.NewRequest(method, "/api/agreements/1/files"+path, nil)
		if strings.HasPrefix(path, "/1/") {
			r.SetPathValue("fileId", "1")
		}
		if strings.HasSuffix(path, "/download") {
			r.SetPathValue("version", "3")
		}
		if path == "/categories/2" {
			r.SetPathValue("folderId", "2")
		}
		if method == "POST" && (path == "/upload" || path == "/1/versions") {
			writer := multipart.NewWriter(&b)
			writer.WriteField("name", "Test.txt")
			writer.WriteField("category", "2")
			if body == "copy" {
				writer.WriteField("separate", "1")
				body = "one"
			}
			part, _ := writer.CreateFormFile("file", "Test.txt")
			fmt.Fprint(part, body)
			writer.Close()
			r.Header.Set("Content-Type", writer.FormDataContentType())
		} else {
			b.WriteString(body)
		}
		r.Body = io.NopCloser(&b)
		w := httptest.NewRecorder()
		archiveServe(w, r, a)
		if w.Code != want {
			t.Fatalf("%s %s: %d %s", method, path, w.Code, w.Body.String())
		}
		return w.Body.Bytes()
	}
	call("POST", "/categories", `{"Name":"Root"}`, 200)
	call("POST", "/categories", `{"Name":"root"}`, 400)
	call("POST", "/categories", `{"Name":"Docs","ParentID":1}`, 200)
	call("POST", "/categories", `{"Name":"Third","ParentID":2}`, 400)
	call("POST", "/upload", "one", 200)
	call("POST", "/upload", "one", 409)
	call("POST", "/upload", "two", 409)
	call("POST", "/upload", "copy", 200)
	call("POST", "/1/versions", "two", 200)
	call("POST", "/1/restore", `{"Version":1}`, 200)
	db, _ := a.db.DB()
	db.Close()
	a.db = open()
	db, _ = a.db.DB()
	defer db.Close()
	if s := string(call("GET", "/1/versions/3/download", "", 200)); s != "one" {
		t.Fatal(s)
	}
	if s := string(call("GET", "", "", 200)); !strings.Contains(s, `"Author":"test"`) || !strings.Contains(s, `"Version":3`) {
		t.Fatal(s)
	}
	if s := string(call("GET", "/1/versions", "", 200)); !strings.Contains(s, `"Number":2`) {
		t.Fatal(s)
	}
	data := call("POST", "/zip", `{"IDs":[1,2]}`, 200)
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil || len(z.File) != 2 || z.File[1].Name != "Root/Docs/Test (2).txt" {
		t.Fatal(err, z)
	}
	a.agreement = 2
	call("GET", "/1/versions/3/download", "", 404)
	call("POST", "/move", `{"IDs":[1]}`, 404)
	call("POST", "/zip", `{"IDs":[1]}`, 400)
	a.agreement = 1
	call("POST", "/move", `{"IDs":[1],"CategoryID":1}`, 200)
	call("DELETE", "/categories/2", `{"Count":1,"Contracts":1}`, 200)
	call("POST", "/delete", `{"IDs":[1,2]}`, 200)
	call("GET", "/1/versions/3/download", "", 404)
}
