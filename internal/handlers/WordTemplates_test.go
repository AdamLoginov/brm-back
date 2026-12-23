package handlers

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http/httptest"
	"os"
	"path/filepath"
	"project/internal/models"
	"project/internal/service"
	"testing"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestWordTemplates(t *testing.T) {
	if !validWordActions(map[string]string{"д1.1": "system.parts_numeric_full", "д2.2": "system.parts_words_short", "д2.3": "system.parts_words_full", "Д3.1": "system.parts_numeric_short"}) ||
		validWordActions(map[string]string{"д1.4": "system.parts_numeric_short"}) {
		t.Fatal("invalid date part validation")
	}
	root := t.TempDir()
	t.Setenv("UPLOAD_ROOT", filepath.Join(root, "files"))
	db, err := gorm.Open(sqlite.Open(filepath.Join(root, "test.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sql, _ := db.DB()
	defer sql.Close()
	if err := db.AutoMigrate(&models.WordTemplate{}, &models.StoredFile{}, &models.User{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&models.User{Login: "test"}).Error; err != nil {
		t.Fatal(err)
	}
	doc := []byte("неверный файл")
	call := func(method, path, id, file string, user uint, status int) *httptest.ResponseRecorder {
		t.Helper()
		var body bytes.Buffer
		form := multipart.NewWriter(&body)
		word, _ := form.CreateFormFile("word", "Ш Высота.docx")
		word.Write(doc)
		form.WriteField("name", "Высота")
		form.WriteField("field_names", `{"6":"Дата выдачи"}`)
		form.WriteField("actions", `{"6":"system.date"}`)
		form.Close()
		req := httptest.NewRequest(method, "/api/word-templates"+path, &body)
		req.Header.Set("Content-Type", form.FormDataContentType())
		req.SetPathValue("id", id)
		req.SetPathValue("file", file)
		w := httptest.NewRecorder()
		serveTemplates(w, req, db, user)
		if w.Code != status {
			t.Fatalf("%s %s: %d %.150s", method, path, w.Code, w.Body.String())
		}
		return w
	}
	call("POST", "", "", "", 1, 422)
	doc = wordSample("{{6}} {{6}} {{2}}")
	call("GET", "", "", "", 0, 401)
	if sample := os.Getenv("BRM_TEST_DOCX"); sample != "" {
		doc, err = os.ReadFile(sample)
		if err != nil {
			t.Fatal(err)
		}
		if err = service.CheckWordTemplate(doc); err != nil {
			t.Fatal(err)
		}
	}
	w := call("POST", "", "", "", 1, 200)
	var count int64
	if err := db.Model(&models.StoredFile{}).Count(&count).Error; err != nil || count != 1 {
		t.Fatal("Ждали только оригинал DOCX", count, err)
	}
	var item models.WordTemplate
	if json.Unmarshal(w.Body.Bytes(), &item) != nil || item.ID == 0 {
		t.Fatal(w.Body.String())
	}
	id := fmt.Sprint(item.ID)
	if item.Actions["6"] != "system.date" || item.FieldNames["6"] != "Дата выдачи" {
		t.Fatal(item.Actions)
	}
	names := map[string]string{}
	mark := map[string]any{"xFrom": -2, "xTo": 2, "yFrom": -1, "yTo": 1, "angleFrom": -15, "angleTo": 15}
	marks := map[string]any{"signature": mark, "stamp": mark}
	update := func(user uint, actions map[string]string, status int) {
		t.Helper()
		body, _ := json.Marshal(map[string]any{"version": item.UpdatedAt, "actions": actions, "field_names": names, "marks": marks})
		req := httptest.NewRequest("PATCH", "/api/word-templates/"+id+"/actions", bytes.NewReader(body))
		req.SetPathValue("id", id)
		res := httptest.NewRecorder()
		serveTemplates(res, req, db, user)
		if res.Code != status {
			t.Fatal(res.Code, res.Body.String())
		}
	}
	update(2, map[string]string{}, 403)
	update(1, map[string]string{"photo:10": "system.input"}, 400)
	update(1, map[string]string{"10": "employee.photo"}, 400)
	mark["angleFrom"] = 16
	update(1, map[string]string{}, 400)
	mark["angleFrom"] = -15
	mark["yFrom"] = 2
	update(1, map[string]string{}, 400)
	mark["yFrom"] = -1
	mark["xTo"] = -3
	update(1, map[string]string{}, 400)
	mark["xTo"] = 2
	update(1, map[string]string{"2": "user.password"}, 400)
	update(1, map[string]string{"2": "system.row_number"}, 400)
	names["6"] = "   "
	update(1, map[string]string{"6": "system.date"}, 400)
	names["6"] = " Дата удостоверения "
	names["2"] = "Старая подпись пользователя"
	update(1, map[string]string{"т1.1": "system.row_number", "2": "user.surname", "6": "system.date", "7": "system.input", "8": "user.input", "photo:10": "employee.photo", "photo:11": "system.photo"}, 200)
	update(1, map[string]string{}, 409)
	var stored models.WordTemplate
	if err := db.First(&stored, item.ID).Error; err != nil || stored.Actions["2"] != "employee.surname" || stored.Actions["6"] != "system.date" ||
		stored.Actions["т1.1"] != "system.row_number" ||
		stored.Actions["7"] != "system.input" || stored.Actions["8"] != "system.input" ||
		stored.Actions["photo:10"] != "employee.photo" || stored.Actions["photo:11"] != "system.photo" ||
		stored.Marks["signature"].AngleFrom != -15 || stored.Marks["stamp"].XTo != 2 ||
		stored.Marks["signature"].YFrom != -1 || stored.Marks["stamp"].AngleTo != 15 {
		t.Fatal(stored, err)
	}
	item.UpdatedAt = stored.UpdatedAt
	if stored.FieldNames["6"] != "Дата удостоверения" || len(stored.FieldNames) != 1 {
		t.Fatal(stored.FieldNames)
	}
	names = map[string]string{}
	update(1, map[string]string{}, 200)
	var cleared models.WordTemplate
	if err := db.First(&cleared, item.ID).Error; err != nil || len(cleared.Actions) != 0 || len(cleared.FieldNames) != 0 || cleared.WordID != stored.WordID {
		t.Fatal(cleared, err)
	}
	if !bytes.Equal(call("GET", "/"+id+"/word", id, "word", 2, 200).Body.Bytes(), doc) {
		t.Fatal("файлы изменились")
	}
	call("GET", "", "", "", 1, 200)
	call("GET", "/"+id, id, "", 1, 200)
	call("DELETE", "/"+id, id, "", 2, 403)
	call("PUT", "/"+id, id, "", 2, 403)
	doc = []byte("replacement")
	call("PUT", "/"+id, id, "", 1, 422)
	doc = wordSample("replacement")
	call("PUT", "/"+id, id, "", 1, 200)
	if !bytes.Equal(call("GET", "/"+id+"/word", id, "word", 1, 200).Body.Bytes(), doc) {
		t.Fatal("замена")
	}
	call("DELETE", "/"+id, id, "", 1, 204)
	call("GET", "/"+id+"/word", id, "word", 1, 404)
}

func TestWordDocumentSnapshot(t *testing.T) {
	root := t.TempDir()
	t.Setenv("UPLOAD_ROOT", filepath.Join(root, "files"))
	db, err := gorm.Open(sqlite.Open(filepath.Join(root, "docs.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sql, _ := db.DB()
	defer sql.Close()
	if err := db.AutoMigrate(&models.WordTemplate{}, &models.WordDocument{}, &models.StoredFile{}, &models.User{}); err != nil {
		t.Fatal(err)
	}
	template := models.WordTemplate{Name: "Высота", AuthorID: 1}
	if err := db.Create(&template).Error; err != nil {
		t.Fatal(err)
	}
	doc := wordSample("Иванов 01.02.2026")
	create := func(version string, status int) {
		t.Helper()
		var body bytes.Buffer
		form := multipart.NewWriter(&body)
		file, _ := form.CreateFormFile("word", "copy.docx")
		file.Write(doc)
		form.WriteField("template_id", fmt.Sprint(template.ID))
		form.WriteField("version", version)
		form.WriteField("name", "Копия")
		form.Close()
		req := httptest.NewRequest("POST", "/api/word-documents", &body)
		req.Header.Set("Content-Type", form.FormDataContentType())
		res := httptest.NewRecorder()
		serveDocuments(res, req, db, 1)
		if res.Code != status {
			t.Fatal(res.Code, res.Body.String())
		}
	}
	version := template.UpdatedAt.Format("2006-01-02T15:04:05.999999999Z07:00")
	create(version, 200)
	db.Model(&template).Update("name", "Другой")
	create(version, 409)
	db.Delete(&template)
	create(version, 409)
	get := func(user uint, id string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", "/api/word-documents", nil)
		req.SetPathValue("id", id)
		res := httptest.NewRecorder()
		serveDocuments(res, req, db, user)
		return res
	}
	var rows []models.WordDocument
	if json.Unmarshal(get(1, "").Body.Bytes(), &rows) != nil || len(rows) != 1 || rows[0].Template != "Высота" {
		t.Fatal(rows)
	}
	id := fmt.Sprint(rows[0].ID)
	change := func(method string, user uint, file []byte) int {
		var body bytes.Buffer
		form := multipart.NewWriter(&body)
		form.WriteField("name", "Updated")
		form.WriteField("version", rows[0].UpdatedAt.Format("2006-01-02T15:04:05.999999999Z07:00"))
		if file != nil {
			part, err := form.CreateFormFile("word", "updated.docx")
			if err != nil {
				t.Fatal(err)
			}
			part.Write(file)
		}
		form.Close()
		req := httptest.NewRequest(method, "/api/word-documents/"+id, &body)
		req.Header.Set("Content-Type", form.FormDataContentType())
		req.SetPathValue("id", id)
		res := httptest.NewRecorder()
		serveDocuments(res, req, db, user)
		if res.Code == 200 {
			if err := json.Unmarshal(res.Body.Bytes(), &rows[0]); err != nil {
				t.Fatal(err)
			}
		}
		return res.Code
	}
	if !bytes.Equal(get(1, id).Body.Bytes(), doc) || get(2, id).Code != 404 || get(0, id).Code != 401 || get(2, "").Body.String() != "[]\n" {
		t.Fatal("Проверьте сохранность копии и доступ")
	}
	if change("PUT", 2, nil) != 404 || change("DELETE", 2, nil) != 404 {
		t.Fatal("foreign document access")
	}
	if change("PUT", 1, nil) != 200 || rows[0].Name != "Updated" || !bytes.Equal(get(1, id).Body.Bytes(), doc) {
		t.Fatal("rename failed")
	}
	updated := wordSample("Updated")
	if change("PUT", 1, updated) != 200 || !bytes.Equal(get(1, id).Body.Bytes(), updated) {
		t.Fatal("replacement failed")
	}
	if change("DELETE", 1, nil) != 204 || get(1, id).Code != 404 {
		t.Fatal("delete failed")
	}
}

func wordSample(text string) []byte {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	content, _ := z.Create("[Content_Types].xml")
	content.Write([]byte(`<Types><Override ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/></Types>`))
	main, _ := z.Create("word/document.xml")
	fmt.Fprintf(main, "<document>%s</document>", text)
	z.Close()
	return b.Bytes()
}

func TestWordPackage(t *testing.T) {
	for _, extra := range []string{"", "word/vbaProject.bin", "word/_rels/document.xml.rels"} {
		var b bytes.Buffer
		z := zip.NewWriter(&b)
		for name, xml := range map[string]string{
			"[Content_Types].xml": `<Types><Override ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/></Types>`,
			"word/document.xml":   "<document/>",
			extra:                 `<Relationship TargetMode="External" Target="https://example.com"/>`,
		} {
			if name != "" {
				w, _ := z.Create(name)
				w.Write([]byte(xml))
			}
		}
		z.Close()
		if (service.CheckWordTemplate(b.Bytes()) == nil) != (extra == "") {
			t.Fatal(extra)
		}
	}
}
