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

func TestWordNameCases(t *testing.T) {
	for action, want := range map[string]bool{
		"employee.full_name.dative": true, "employee.initials.genitive": true,
		"employee.name": true, "employee.phone.genitive": false, "employee.name.other": false,
	} {
		if validWordActions(map[string]string{"1": action}) != want {
			t.Errorf("unexpected validation for %s", action)
		}
	}
}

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
	if err := db.AutoMigrate(&models.WordTemplate{}, &models.WordDocument{}, &models.WordPhoto{}, &models.WordPhotoLink{}, &models.StoredFile{}, &models.User{}); err != nil {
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
	marks := map[string]any{"signature": mark, "stamp": mark, "stamp1": mark, "stamp2": mark, "signature2": mark}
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
	update(0, map[string]string{}, 401)
	marks["stampX"] = mark
	update(1, map[string]string{}, 400)
	delete(marks, "stampX")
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
		stored.Marks["stamp1"].AngleTo != 15 || stored.Marks["stamp2"].XTo != 2 || stored.Marks["signature2"].YFrom != -1 ||
		stored.Marks["signature"].YFrom != -1 || stored.Marks["stamp"].AngleTo != 15 {
		t.Fatal(stored, err)
	}
	item.UpdatedAt = stored.UpdatedAt
	if stored.FieldNames["6"] != "Дата удостоверения" || len(stored.FieldNames) != 1 {
		t.Fatal(stored.FieldNames)
	}
	names = map[string]string{}
	update(2, map[string]string{}, 200)
	var cleared models.WordTemplate
	if err := db.First(&cleared, item.ID).Error; err != nil || len(cleared.Actions) != 0 || len(cleared.FieldNames) != 0 || cleared.WordID != stored.WordID {
		t.Fatal(cleared, err)
	}
	if !bytes.Equal(call("GET", "/"+id+"/word", id, "word", 2, 200).Body.Bytes(), doc) {
		t.Fatal("файлы изменились")
	}
	call("GET", "", "", "", 1, 200)
	call("GET", "/"+id, id, "", 1, 200)
	call("DELETE", "/"+id, id, "", 0, 401)
	call("PUT", "/"+id, id, "", 0, 401)
	doc = []byte("replacement")
	call("PUT", "/"+id, id, "", 1, 422)
	path, err := service.FileLocation(db, &stored.WordID, "")
	if err != nil {
		t.Fatal(err)
	}
	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	snapshot := models.WordDocument{AuthorID: 1, SourceWordID: stored.WordID, FormState: `{"version":2}`}
	if err := db.Create(&snapshot).Error; err != nil {
		t.Fatal(err)
	}
	doc = wordSample("replacement")
	call("PUT", "/"+id, id, "", 2, 200)
	if !bytes.Equal(call("GET", "/"+id+"/word", id, "word", 1, 200).Body.Bytes(), doc) {
		t.Fatal("замена")
	}
	call("DELETE", "/"+id, id, "", 2, 204)
	call("GET", "/"+id+"/word", id, "word", 1, 404)
	request := func(method, suffix string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "/api/word-documents/"+fmt.Sprint(snapshot.ID)+suffix, nil)
		req.SetPathValue("id", fmt.Sprint(snapshot.ID))
		res := httptest.NewRecorder()
		serveDocuments(res, req, db, 1)
		return res
	}
	if !bytes.Equal(request("GET", "/source").Body.Bytes(), original) {
		t.Fatal("template replaced in an existing document")
	}
	if request("DELETE", "").Code != 204 {
		t.Fatal("delete old version")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("old template was not released")
	}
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
	if err := db.AutoMigrate(&models.WordPhoto{}, &models.WordPhotoLink{}, &models.WordTemplate{}, &models.WordDocument{}, &models.StoredFile{}, &models.User{}); err != nil {
		t.Fatal(err)
	}
	original := wordSample("{{1}}")
	batch := &service.FileStorageBatch{}
	defer batch.Close()
	source, err := batch.Save(db, bytes.NewReader(original), "source.docx", "word_template", 1, func(id uint) string {
		return fmt.Sprintf("word-templates/%d.docx", id)
	})
	if err != nil {
		t.Fatal(err)
	}
	batch.Commit()
	template := models.WordTemplate{Name: "Высота", AuthorID: 1, WordID: source.ID}
	if err := db.Create(&template).Error; err != nil {
		t.Fatal(err)
	}
	photo := []byte("\x89PNG\r\n\x1a\nversion1")
	const state = `{"version":2,"photos":["photo:1"],"values":{"1":"example"},"template":{}}`
	sourcePath, err := service.StoragePath(source.StorageKey)
	if err != nil {
		t.Fatal(err)
	}
	create := func(version string, status int) {
		t.Helper()
		var body bytes.Buffer
		form := multipart.NewWriter(&body)
		file, _ := form.CreateFormFile("photos", "photo.png")
		file.Write(photo)
		form.WriteField("template_id", fmt.Sprint(template.ID))
		form.WriteField("version", version)
		form.WriteField("name", "Копия")
		form.WriteField("state", state)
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
	var count int64
	db.Model(&models.WordPhoto{}).Count(&count)
	if count != 1 {
		t.Fatal("duplicate photos")
	}
	db.Model(&models.StoredFile{}).Where("kind = ?", "word_document").Count(&count)
	if count != 0 {
		t.Fatal("unexpected generated docx")
	}
	db.Model(&template).Update("name", "Другой")
	create(version, 409)
	remove := httptest.NewRequest("DELETE", "/api/word-templates/"+fmt.Sprint(template.ID), nil)
	remove.SetPathValue("id", fmt.Sprint(template.ID))
	res := httptest.NewRecorder()
	serveTemplates(res, remove, db, 1)
	if res.Code != 204 || db.Model(&models.WordTemplate{}).Count(&count).Error != nil || count != 0 {
		t.Fatal("template still visible")
	}
	create(version, 409)
	duplicate := func(user, sourceID uint) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", "/api/word-documents/"+fmt.Sprint(sourceID)+"/copy", nil)
		req.SetPathValue("id", fmt.Sprint(sourceID))
		res := httptest.NewRecorder()
		serveDocuments(res, req, db, user)
		return res
	}
	var first models.WordDocument
	if err := db.First(&first).Error; err != nil || duplicate(2, first.ID).Code != 404 || duplicate(1, first.ID).Code != 200 {
		t.Fatal("copy after template deletion failed", err)
	}
	get := func(user uint, id string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", "/api/word-documents", nil)
		req.SetPathValue("id", id)
		res := httptest.NewRecorder()
		serveDocuments(res, req, db, user)
		return res
	}
	var rows []models.WordDocument
	if json.Unmarshal(get(1, "").Body.Bytes(), &rows) != nil || len(rows) != 2 || rows[0].Template != "Высота" {
		t.Fatal(rows)
	}
	id := fmt.Sprint(rows[0].ID)
	if rows[0].Name != "Копия (копия)" || rows[1].Name != "Копия" || rows[0].ID == rows[1].ID {
		t.Fatal("copy name or identity", rows)
	}
	editor := func(user uint, suffix string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", "/api/word-documents/"+id+"/"+suffix, nil)
		if suffix == "photos/0" {
			req.SetPathValue("slot", "0")
		}
		req.SetPathValue("id", id)
		res := httptest.NewRecorder()
		serveDocuments(res, req, db, user)
		return res
	}
	if editor(2, "photos/0").Code != 404 || !bytes.Equal(editor(1, "photos/0").Body.Bytes(), photo) || editor(2, "edit").Code != 404 || editor(2, "source").Code != 404 ||
		!bytes.Equal(editor(1, "source").Body.Bytes(), original) ||
		!bytes.Contains(editor(1, "edit").Body.Bytes(), []byte("example")) ||
		bytes.Contains(get(1, "").Body.Bytes(), []byte("example")) {
		t.Fatal("document state access")
	}
	change := func(method string, user uint, file []byte) int {
		var body bytes.Buffer
		form := multipart.NewWriter(&body)
		form.WriteField("name", "Updated")
		form.WriteField("version", rows[0].UpdatedAt.Format("2006-01-02T15:04:05.999999999Z07:00"))
		if file != nil {
			form.WriteField("state", state)
			part, err := form.CreateFormFile("photos", "updated.png")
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
	if change("PUT", 2, photo) != 404 || change("DELETE", 2, nil) != 404 {
		t.Fatal("foreign document access")
	}
	updated := append(append([]byte{}, photo...), 2)
	if change("PUT", 1, updated) != 200 || !bytes.Equal(editor(1, "photos/0").Body.Bytes(), updated) {
		t.Fatal("update failed")
	}
	if change("DELETE", 1, nil) != 204 || get(1, id).Code != 404 {
		t.Fatal("delete failed")
	}
	id = fmt.Sprint(rows[1].ID)
	if !bytes.Equal(editor(1, "photos/0").Body.Bytes(), photo) || !bytes.Equal(editor(1, "source").Body.Bytes(), original) {
		t.Fatal("old versions lost")
	}
	if change("DELETE", 1, nil) != 204 {
		t.Fatal("last delete failed")
	}
	if _, err := os.Stat(sourcePath); !os.IsNotExist(err) {
		t.Fatal("unused template remains on disk")
	}
	for _, model := range []any{&models.WordPhoto{}, &models.WordPhotoLink{}, &models.WordTemplate{}, &models.WordDocument{}, &models.StoredFile{}} {
		if err := db.Unscoped().Model(model).Count(&count).Error; err != nil || count != 0 {
			t.Fatalf("orphaned %T: %d %v", model, count, err)
		}
	}

	// Documents saved before form snapshots remain standalone Word files.
	legacy := wordSample("Legacy")
	oldBatch := &service.FileStorageBatch{}
	defer oldBatch.Close()
	file, err := oldBatch.Save(db, bytes.NewReader(legacy), "old.docx", "word_document", 1, func(id uint) string {
		return fmt.Sprintf("word-documents/%d.docx", id)
	})
	if err != nil {
		t.Fatal(err)
	}
	oldBatch.Commit()
	old := models.WordDocument{AuthorID: 1, WordID: file.ID, Name: "Legacy"}
	if err := db.Create(&old).Error; err != nil {
		t.Fatal(err)
	}
	id, rows[0] = fmt.Sprint(old.ID), old
	var legacyCopy models.WordDocument
	if err := json.Unmarshal(duplicate(1, old.ID).Body.Bytes(), &legacyCopy); err != nil || legacyCopy.Name != "Legacy (копия)" {
		t.Fatal("legacy copy failed", err)
	}
	if change("PUT", 1, nil) != 200 || !bytes.Equal(editor(1, "word").Body.Bytes(), legacy) || editor(2, "word").Code != 404 {
		t.Fatal("legacy download or rename failed")
	}
	if change("DELETE", 1, nil) != 204 || editor(1, "word").Code != 404 {
		t.Fatal("legacy delete failed")
	}
	id = fmt.Sprint(legacyCopy.ID)
	if !bytes.Equal(editor(1, "word").Body.Bytes(), legacy) {
		t.Fatal("legacy copy lost its file")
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
