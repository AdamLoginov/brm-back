package handlers

import (
	"bytes"
	"mime/multipart"
	"net/http/httptest"
	"project/internal/models"
	"strconv"
	"testing"
)

func TestOrderInvoiceUpload(t *testing.T) {
	t.Setenv("UPLOAD_ROOT", t.TempDir())
	db := consumableTestDB(t)
	if err := db.AutoMigrate(&models.StoredFile{}, &models.Attachment{}, &models.Order{}, &models.OrderMaterial{}); err != nil {
		t.Fatal(err)
	}
	o := models.Order{AgreementID: 1, Comment: "Сохранить", Materials: []models.OrderMaterial{{PriceOrder: 12.45}}}
	if err := db.Create(&o).Error; err != nil {
		t.Fatal(err)
	}
	for i, body := range []string{"first", "", "second"} {
		var buf bytes.Buffer
		writer := multipart.NewWriter(&buf)
		part, _ := writer.CreateFormFile("file", "Счёт.pdf")
		part.Write([]byte(body))
		writer.Close()
		r := httptest.NewRequest("POST", "/api/agreements/orders/1/invoice", &buf)
		r.Header.Set("Content-Type", writer.FormDataContentType())
		r.SetPathValue("id", "1")
		w := httptest.NewRecorder()
		UploadOrderInvoice(w, r)
		if (body == "" && w.Code != 400) || (body != "" && w.Code != 204) {
			t.Fatalf("%d: %s", w.Code, w.Body.String())
		}
		var saved models.Order
		if err := db.Preload("Materials").First(&saved).Error; err != nil {
			t.Fatal(err)
		}
		if saved.Status || saved.IsPaid != (i > 0) || saved.AttachmentID == 0 || saved.Comment != o.Comment || saved.Materials[0].PriceOrder != 12.45 {
			t.Fatal("order mismatch")
		}
		get := httptest.NewRequest("GET", "/", nil)
		get.SetPathValue("id", strconv.Itoa(int(saved.AttachmentID)))
		result := httptest.NewRecorder()
		DownloadAttachmenthandler(result, get)
		if body == "" {
			body = "first"
		}
		if result.Body.String() != body {
			t.Fatal(result.Body.String())
		}
		if i == 0 {
			db.Model(&saved).Update("is_paid", true)
		}
	}
}
